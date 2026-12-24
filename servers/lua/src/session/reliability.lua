-- Reliability state of one UDP session (SPEC "Reliability"): seq, ack, ack_bits, duplicate window and resends.
-- All 32-bit values stay unsigned numbers. The 64 bit receive window is two 32-bit words (bit.* gives signed values).
local bit = require("bit")
local constants = require("protocol.constants")

local band, bor, lshift, rshift = bit.band, bit.bor, bit.lshift, bit.rshift

local NANOS_PER_MS = 1e6
local RETRANSMIT_NS = constants.RETRANSMIT_MS * NANOS_PER_MS
local ACK_DELAY_NS = constants.ACK_DELAY_MS * NANOS_PER_MS
local WORD_BITS = 32
local WINDOW_BITS = 64
local ACK_BITS_COUNT = 32
local TWO_POW_32 = constants.TWO_POW_32
local TWO_POW_31 = constants.TWO_POW_31
local RELIABLE = constants.FLAG_RELIABLE

local reliability = { WINDOW_BITS = WINDOW_BITS }

local State = {}
State.__index = State

-- The signed 32-bit value of (first - second) modulo 2^32.
local function signed_difference(first, second)
  local difference = (first - second) % TWO_POW_32
  if difference >= TWO_POW_31 then difference = difference - TWO_POW_32 end
  return difference
end

local function is_reliable(packet)
  return band(packet.flags, RELIABLE) ~= 0
end

-- clock returns monotonic nanoseconds. A test can pass its own clock.
function reliability.new(clock)
  return setmetatable({
    clock = clock,
    next_seq = 0,
    highest = 0,
    window_low = 0,
    window_high = 0,
    is_ack_pending = false,
    last_sent_at = clock(),
    pending = {},
    explicit_acks = {},
  }, State)
end

local function fill_ack(self, packet)
  packet.ack = self.highest
  packet.ack_bits = bor(rshift(self.window_low, 1), lshift(self.window_high, ACK_BITS_COUNT - 1)) % TWO_POW_32
end

local function copy_packet(packet)
  return {
    version = packet.version, type = packet.type, flags = packet.flags, session = packet.session,
    seq = packet.seq, ack = packet.ack, ack_bits = packet.ack_bits,
    client_time_lo = packet.client_time_lo, client_time_hi = packet.client_time_hi,
    server_proc_us = 0, payload = packet.payload,
  }
end

local function mark_sent(self, now)
  self.last_sent_at = now
  self.is_ack_pending = false
end

-- Give the packet its seq and ack fields. A reliable packet stays in the resend queue.
function State:stamp(packet)
  local now = self.clock()
  self.next_seq = (self.next_seq + 1) % TWO_POW_32
  packet.seq = self.next_seq
  fill_ack(self, packet)
  mark_sent(self, now)
  if is_reliable(packet) then
    self.pending[#self.pending + 1] = { packet = copy_packet(packet), last_sent_at = now, resends = 0 }
  end
end

-- True when seq is the ack itself or one of the 32 packets before it that ack_bits marks.
local function covers(ack, ack_bits, seq)
  local behind = (ack - seq) % TWO_POW_32
  if behind == 0 then return true end
  return behind <= ACK_BITS_COUNT and band(rshift(ack_bits, behind - 1), 1) == 1
end

local function acknowledge(self, ack, ack_bits)
  local pending, kept = self.pending, 0
  for index = 1, #pending do
    local entry = pending[index]
    if not covers(ack, ack_bits, entry.packet.seq) then
      kept = kept + 1
      pending[kept] = entry
    end
  end
  for index = #pending, kept + 1, -1 do pending[index] = nil end
end

local function advance_window(self, shift)
  if shift >= WINDOW_BITS then
    self.window_low, self.window_high = 1, 0
    return
  end
  local low, high = self.window_low, self.window_high
  if shift >= WORD_BITS then
    high, low = lshift(low, shift - WORD_BITS), 0
  else
    high, low = bor(lshift(high, shift), rshift(low, WORD_BITS - shift)), lshift(low, shift)
  end
  self.window_low, self.window_high = bor(low, 1), high
end

local function window_mask(age)
  return lshift(1, age % WORD_BITS)
end

local function has_seen(self, age)
  local word = age < WORD_BITS and self.window_low or self.window_high
  return band(word, window_mask(age)) ~= 0
end

local function mark_seen(self, age)
  if age < WORD_BITS then
    self.window_low = bor(self.window_low, window_mask(age))
  else
    self.window_high = bor(self.window_high, window_mask(age))
  end
end

-- Returns false when seq was seen before or is older than the receive window.
local function record(self, seq)
  if seq == 0 then return true end
  if self.highest == 0 then
    self.highest, self.window_low, self.window_high = seq, 1, 0
    return true
  end
  local ahead = signed_difference(seq, self.highest)
  if ahead > 0 then
    advance_window(self, ahead)
    self.highest = seq
    return true
  end
  local age = -ahead
  if age >= WINDOW_BITS or has_seen(self, age) then return false end
  mark_seen(self, age)
  return true
end

-- Read the ack fields and record the seq. Returns false for a duplicate.
function State:on_receive(packet)
  acknowledge(self, packet.ack, packet.ack_bits)
  local reliable = is_reliable(packet)
  if reliable then self.is_ack_pending = true end
  local is_new = record(self, packet.seq)
  if reliable and signed_difference(self.highest, packet.seq) > ACK_BITS_COUNT then
    self.explicit_acks[#self.explicit_acks + 1] = packet.seq
  end
  return is_new
end

-- An explicit ack event calls it: the packet leaves the resend queue.
function State:release(seq)
  local pending = self.pending
  for index = 1, #pending do
    if pending[index].packet.seq == seq then
      table.remove(pending, index)
      return
    end
  end
end

local function collect_resends(self, now)
  local resends = {}
  for _, entry in ipairs(self.pending) do
    if now - entry.last_sent_at >= RETRANSMIT_NS then
      if entry.resends >= constants.RETRANSMIT_ATTEMPTS then return nil end
      entry.resends = entry.resends + 1
      entry.last_sent_at = now
      fill_ack(self, entry.packet)
      resends[#resends + 1] = entry.packet
    end
  end
  return resends
end

-- Returns nil when there is nothing to do. Else returns a table with resends (packets), explicit_acks (seq list),
-- send_ack (true when an ack event is due) and expired (true when a packet used all its resends).
function State:poll()
  local explicit = self.explicit_acks
  if #self.pending == 0 and #explicit == 0 and not self.is_ack_pending then return nil end
  local now = self.clock()
  local resends = collect_resends(self, now)
  if not resends then return { expired = true } end
  self.explicit_acks = {}
  if #resends > 0 then mark_sent(self, now) end
  local send_ack = self.is_ack_pending and now - self.last_sent_at >= ACK_DELAY_NS
  if #resends == 0 and #explicit == 0 and not send_ack then return nil end
  return { resends = resends, explicit_acks = explicit, send_ack = send_ack }
end

function State:pending_count()
  return #self.pending
end

return reliability
