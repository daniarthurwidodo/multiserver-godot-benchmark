local support = require("support")
local reliability = require("session.reliability")
local codec = require("protocol.codec")
local constants = require("protocol.constants")

local tests = {}

local NANOS_PER_MS = 1e6
local RELIABLE = constants.FLAG_RELIABLE

local function new_state()
  local clock = { now = 1000 * NANOS_PER_MS }
  local state = reliability.new(function() return clock.now end)
  return state, clock
end

local function incoming(seq, flags, ack, ack_bits)
  local packet = codec.new_packet()
  packet.seq, packet.flags, packet.ack, packet.ack_bits = seq, flags or 0, ack or 0, ack_bits or 0
  return packet
end

local function outgoing(state, flags)
  local packet = codec.new_packet()
  packet.type, packet.flags = constants.TYPE.EVENT, flags or 0
  packet.payload = "x"
  state:stamp(packet)
  return packet
end

function tests.stamp_numbers_every_packet_from_one()
  local state = new_state()
  support.equal(outgoing(state).seq, 1, "first")
  support.equal(outgoing(state, RELIABLE).seq, 2, "second")
  support.equal(outgoing(state).seq, 3, "third")
  support.equal(state:pending_count(), 1, "only the reliable packet waits")
end

function tests.ack_fields_name_the_received_packets()
  local state = new_state()
  for _, seq in ipairs({ 1, 2, 4 }) do state:on_receive(incoming(seq)) end
  local packet = outgoing(state)
  support.equal(packet.ack, 4, "ack")
  support.equal(packet.ack_bits, 6, "bits for 2 and 1 but not 3")
end

function tests.ack_bits_stays_unsigned_when_bit_31_is_set()
  local state = new_state()
  state:on_receive(incoming(1))
  state:on_receive(incoming(33))
  local packet = outgoing(state)
  support.equal(packet.ack, 33, "ack")
  support.equal(packet.ack_bits, 2147483648, "bit 31 is a positive number")
end

function tests.receive_window_drops_duplicates_and_stops_at_64_packets()
  local state = new_state()
  support.equal(state:on_receive(incoming(100)), true, "first")
  support.equal(state:on_receive(incoming(100)), false, "same seq again")
  support.equal(state:on_receive(incoming(37)), true, "age 63 is inside the window")
  support.equal(state:on_receive(incoming(37)), false, "age 63 again")
  support.equal(state:on_receive(incoming(36)), false, "age 64 is a duplicate")
  support.equal(state:on_receive(incoming(99)), true, "age 1")
  support.equal(state:on_receive(incoming(32)), false, "age 68")
end

function tests.big_jump_clears_the_window()
  local state = new_state()
  state:on_receive(incoming(10))
  state:on_receive(incoming(10 + 64))
  support.equal(state:on_receive(incoming(10)), false, "age 64 after a jump of 64")
  support.equal(state:on_receive(incoming(11)), true, "age 63 was never seen")
  state:on_receive(incoming(1000))
  support.equal(outgoing(state).ack_bits, 0, "no bit after a big jump")
end

function tests.window_follows_a_simple_model_with_random_seqs()
  local state = new_state()
  local seen, highest, seed = {}, 0, 12345
  for _ = 1, 5000 do
    seed = (seed * 1103515245 + 12345) % 2147483648
    local seq = math.max(1, highest + (seed % 90) - 40)
    local expected = not seen[seq] and (highest == 0 or seq > highest or highest - seq < 64)
    if seq == 0 then expected = true end
    support.equal(state:on_receive(incoming(seq)), expected, "seq " .. seq .. " after highest " .. highest)
    if expected then seen[seq] = true end
    highest = math.max(highest, seq)
  end
end

function tests.seq_arithmetic_wraps_at_2_pow_32()
  local state = new_state()
  support.equal(state:on_receive(incoming(4294967294)), true, "before the wrap")
  support.equal(state:on_receive(incoming(2)), true, "after the wrap is newer")
  support.equal(state:on_receive(incoming(4294967295)), true, "between is inside the window")
  support.equal(state:on_receive(incoming(4294967295)), false, "and then a duplicate")
  local packet = outgoing(state)
  support.equal(packet.ack, 2, "ack")
  support.equal(packet.ack_bits, 12, "bits 2 and 3 are seq 4294967295 and 4294967294")
end

function tests.received_ack_clears_the_resend_queue()
  local state = new_state()
  for _ = 1, 4 do outgoing(state, RELIABLE) end
  state:on_receive(incoming(1, 0, 3, 1))
  support.equal(state:pending_count(), 2, "seq 3 and 2 are acked, seq 1 and 4 wait")
  state:on_receive(incoming(2, 0, 4, 7))
  support.equal(state:pending_count(), 0, "everything is acked")
end

function tests.ack_bits_reach_back_only_32_packets()
  local state = new_state()
  outgoing(state, RELIABLE)
  state:on_receive(incoming(1, 0, 34, 0xFFFFFFFF))
  support.equal(state:pending_count(), 1, "seq 1 is 33 behind the ack")
  state:on_receive(incoming(2, 0, 33, 0x80000000))
  support.equal(state:pending_count(), 0, "seq 1 is 32 behind: bit 31")
end

function tests.resend_every_100_ms_keeps_seq_and_restamps_ack_fields()
  local state, clock = new_state()
  local packet = outgoing(state, RELIABLE)
  clock.now = clock.now + 99 * NANOS_PER_MS
  support.equal(state:poll(), nil, "nothing due at 99 ms")
  state:on_receive(incoming(5))
  clock.now = clock.now + 1 * NANOS_PER_MS
  local result = state:poll()
  support.equal(#result.resends, 1, "one resend at 100 ms")
  support.equal(result.resends[1].seq, packet.seq, "same seq")
  support.equal(result.resends[1].ack, 5, "ack is stamped again")
  support.equal(result.resends[1].server_proc_us, 0, "no processing time on a resend")
  clock.now = clock.now + 99 * NANOS_PER_MS
  support.equal(state:poll(), nil, "next resend is 100 ms after the last one")
end

function tests.session_expires_after_20_resends_without_ack()
  local state, clock = new_state()
  outgoing(state, RELIABLE)
  for resend = 1, constants.RETRANSMIT_ATTEMPTS do
    clock.now = clock.now + 100 * NANOS_PER_MS
    local result = state:poll()
    support.equal(#result.resends, 1, "resend " .. resend)
  end
  clock.now = clock.now + 100 * NANOS_PER_MS
  support.equal(state:poll().expired, true, "expired at the 21st due time")
end

function tests.ack_event_is_due_20_ms_after_the_last_send()
  local state, clock = new_state()
  state:on_receive(incoming(1, RELIABLE))
  clock.now = clock.now + 19 * NANOS_PER_MS
  support.equal(state:poll(), nil, "not due at 19 ms")
  clock.now = clock.now + 1 * NANOS_PER_MS
  support.equal(state:poll().send_ack, true, "due at 20 ms")
end

function tests.any_sent_packet_carries_the_ack_and_cancels_the_ack_event()
  local state, clock = new_state()
  state:on_receive(incoming(1, RELIABLE))
  clock.now = clock.now + 15 * NANOS_PER_MS
  outgoing(state)
  clock.now = clock.now + 15 * NANOS_PER_MS
  support.equal(state:poll(), nil, "the packet at 15 ms carried the ack")
end

function tests.unreliable_packet_needs_no_ack_event()
  local state, clock = new_state()
  state:on_receive(incoming(1, 0))
  clock.now = clock.now + 100 * NANOS_PER_MS
  support.equal(state:poll(), nil, "no ack event")
end

function tests.reliable_packet_more_than_32_below_the_highest_gets_an_explicit_ack()
  local state = new_state()
  state:on_receive(incoming(100, 0))
  state:on_receive(incoming(68, RELIABLE))
  support.equal(state:poll(), nil, "32 below: ack_bits names it, no explicit ack")
  support.equal(state:on_receive(incoming(67, RELIABLE)), true, "33 below is new")
  local result = state:poll()
  support.equal(table.concat(result.explicit_acks, ","), "67", "explicit ack for seq 67")
  support.equal(state:on_receive(incoming(67, RELIABLE)), false, "the resend is a duplicate")
  support.equal(table.concat(state:poll().explicit_acks, ","), "67", "explicit ack again for the duplicate")
  support.equal(state:poll(), nil, "explicit acks are sent once")
end

function tests.release_removes_one_packet_from_the_resend_queue()
  local state = new_state()
  local first, second = outgoing(state, RELIABLE), outgoing(state, RELIABLE)
  state:release(second.seq)
  support.equal(state:pending_count(), 1, "one left")
  state:release(first.seq + 100)
  support.equal(state:pending_count(), 1, "unknown seq changes nothing")
end

return tests
