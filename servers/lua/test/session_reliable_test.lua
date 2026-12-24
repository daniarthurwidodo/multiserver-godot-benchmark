local ffi = require("ffi")
local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local session = require("session")

local tests = {}

local TYPE = constants.TYPE
local EVENT = constants.EVENT
local RELIABLE = constants.FLAG_RELIABLE
local FIGHTING = constants.SCENARIO.FIGHTING
local NANOS_PER_MS = 1e6

local function wire_packet(fields)
  local packet = codec.new_packet()
  for name, value in pairs(fields) do packet[name] = value end
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  return ffi.string(buffer, assert(codec.encode(buffer, packet)))
end

local function new_fixture(scenario)
  local fixture = { collector = support.new_collector(), delivered = {}, clock = { now = 1000 * NANOS_PER_MS } }
  fixture.manager = session.new(scenario or FIGHTING, fixture.collector, {
    clock = function() return fixture.clock.now end,
  })
  fixture.manager:set_listener({
    on_join = function() end,
    on_leave = function() end,
    on_packet = function(_, player, packet) fixture.delivered[#fixture.delivered + 1] = { player = player, type = packet.type } end,
  })
  function fixture.receive(peer, wire)
    fixture.manager:on_packet(peer, ffi.cast("const uint8_t*", wire), #wire, fixture.clock.now)
  end
  function fixture.advance(milliseconds) fixture.clock.now = fixture.clock.now + milliseconds * NANOS_PER_MS end
  return fixture
end

local function join(fixture, peer)
  fixture.receive(peer, wire_packet({ type = TYPE.JOIN, payload = string.char(FIGHTING), seq = 1 }))
  return codec.decode_string(peer.sent[#peer.sent])
end

local function send_reliable_event(fixture, session_id, seq, payload)
  fixture.receive(fixture.peer, wire_packet({
    type = TYPE.EVENT, flags = RELIABLE, session = session_id, seq = seq, payload = payload or "\2",
  }))
end

local function decoded_sent(peer)
  local packets = {}
  for index, wire in ipairs(peer.sent) do packets[index] = codec.decode_string(wire) end
  return packets
end

function tests.welcome_of_a_udp_session_carries_seq_and_ack_fields()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local welcome = join(fixture, peer)
  support.equal(welcome.seq, 1, "seq")
  support.equal(welcome.ack, 0, "ack is 0 before the first packet arrives... except the join itself")
end

function tests.duplicate_packet_counts_as_nothing()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  local before = fixture.collector.packets_in
  send_reliable_event(fixture, id, 10)
  send_reliable_event(fixture, id, 10)
  support.equal(fixture.collector.packets_in, before + 1, "the second copy is not counted in packets_in")
  support.equal(fixture.collector.errors, 0, "and it is not an error")
  support.equal(#fixture.delivered, 1, "the game saw the packet once")
end

function tests.ack_events_never_reach_the_game()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  fixture.receive(peer, wire_packet({ type = TYPE.EVENT, session = id, seq = 2, payload = string.char(EVENT.ACK) }))
  fixture.receive(peer, wire_packet({
    type = TYPE.EVENT, session = id, seq = 3, payload = string.char(EVENT.ACK) .. codec.u32_bytes(99),
  }))
  support.equal(#fixture.delivered, 0, "no packet reached the game")
  support.equal(fixture.collector.errors, 0, "both lengths are valid")
  fixture.receive(peer, wire_packet({ type = TYPE.EVENT, session = id, seq = 4, payload = string.char(EVENT.ACK, 1, 2) }))
  support.equal(fixture.collector.errors, 1, "another length is one error")
  support.equal(#fixture.delivered, 0, "and the game still saw nothing")
end

function tests.five_byte_ack_event_releases_the_seq_from_the_resend_queue()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  fixture.manager:send(id, { type = TYPE.EVENT, flags = RELIABLE, payload = "\1", client_time_lo = 0, client_time_hi = 0, ack = 0, ack_bits = 0, seq = 0, session = 0, version = 1, server_proc_us = 0 }, 0)
  local sent_seq = decoded_sent(peer)[2].seq
  fixture.receive(peer, wire_packet({
    type = TYPE.EVENT, session = id, seq = 2, payload = string.char(EVENT.ACK) .. codec.u32_bytes(sent_seq),
  }))
  fixture.advance(150)
  fixture.manager:poll_reliable()
  support.equal(#peer.sent, 2, "no resend after the release")
end

function tests.reliable_packet_is_resent_with_the_same_seq_and_counts_in_packets_out()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  local packet = codec.new_packet()
  packet.type, packet.flags, packet.payload = TYPE.EVENT, RELIABLE, "\1"
  fixture.manager:send(id, packet, 0)
  local out_before = fixture.collector.packets_out
  fixture.advance(100)
  fixture.manager:poll_reliable()
  local sent = decoded_sent(peer)
  support.equal(#sent, 3, "welcome, first send and one resend")
  support.equal(sent[3].seq, sent[2].seq, "same seq")
  support.equal(fixture.collector.packets_out, out_before + 1, "the resend counts")
end

function tests.session_ends_after_20_resends_without_ack_and_counts_the_disconnect()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  local packet = codec.new_packet()
  packet.type, packet.flags, packet.payload = TYPE.EVENT, RELIABLE, "\1"
  fixture.manager:send(id, packet, 0)
  for _ = 1, 21 do
    fixture.advance(100)
    fixture.manager:poll_reliable()
  end
  support.equal(fixture.manager:session_count(), 0, "session removed")
  support.equal(fixture.collector.disconnects, 1, "one disconnect")
  support.equal(#peer.sent, 2 + constants.RETRANSMIT_ATTEMPTS, "welcome, first send and 20 resends")
end

function tests.ack_event_goes_out_20_ms_after_a_reliable_packet_when_nothing_else_was_sent()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  send_reliable_event(fixture, id, 10)
  fixture.advance(19)
  fixture.manager:poll_reliable()
  support.equal(#peer.sent, 1, "nothing at 19 ms")
  fixture.advance(1)
  fixture.manager:poll_reliable()
  local last = decoded_sent(peer)[2]
  support.equal(last.type, TYPE.EVENT, "event")
  support.equal(last.flags, 0, "not reliable")
  support.equal(last.payload, string.char(EVENT.ACK), "one byte payload")
  support.equal(last.ack, 10, "ack names the packet")
end

function tests.explicit_ack_event_names_a_seq_that_ack_bits_cannot_reach()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.peer = peer
  local id = join(fixture, peer).session
  send_reliable_event(fixture, id, 100)
  send_reliable_event(fixture, id, 50)
  fixture.manager:poll_reliable()
  local explicit = decoded_sent(peer)[2]
  support.equal(explicit.payload, string.char(EVENT.ACK) .. codec.u32_bytes(50), "kind and seq")
  support.equal(explicit.flags, 0, "not reliable")
end

function tests.websocket_session_skips_the_reliability_layer()
  local fixture = new_fixture()
  local peer = support.new_peer("ws")
  fixture.peer = peer
  local id = join(fixture, peer).session
  local packet = codec.new_packet()
  packet.type, packet.flags, packet.payload = TYPE.EVENT, RELIABLE, "\1"
  fixture.manager:send(id, packet, 0)
  fixture.advance(2000)
  fixture.manager:poll_reliable()
  local sent = decoded_sent(peer)
  support.equal(#sent, 2, "no resend and no ack event")
  support.equal(sent[2].ack, 0, "ack stays 0")
  support.equal(sent[2].ack_bits, 0, "ack_bits stays 0")
  send_reliable_event(fixture, id, 1)
  send_reliable_event(fixture, id, 1)
  support.equal(#fixture.delivered, 2, "no duplicate check on WebSocket")
end

function tests.echo_packets_stay_without_ack_fields()
  local fixture = new_fixture(constants.SCENARIO.ECHO)
  local peer = support.new_peer()
  fixture.peer = peer
  fixture.receive(peer, wire_packet({ type = TYPE.JOIN, payload = string.char(1), seq = 5 }))
  local welcome = codec.decode_string(peer.sent[1])
  support.equal(welcome.ack, 0, "ack")
  support.equal(welcome.ack_bits, 0, "ack_bits")
  support.equal(fixture.manager.uses_reliability, false, "layer is off")
end

return tests
