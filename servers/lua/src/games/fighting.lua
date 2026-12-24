-- Fighting game: two players. The server relays inputs and compares checksums and results. It does not simulate.
-- See SPEC "Fighting flow".
local bit = require("bit")
local codec = require("protocol.codec")
local constants = require("protocol.constants")

local TYPE = constants.TYPE
local EVENT = constants.EVENT
local RELIABLE = constants.FLAG_RELIABLE
local PLAYERS = constants.FIGHTING_PLAYERS
local MAX_WAITING_FRAMES = 8
local U32_BYTES = 4
local INPUT_HEADER_BYTES = 5
local BUTTONS_BYTES = 2
local INPUT_MIN_BYTES = INPUT_HEADER_BYTES + BUTTONS_BYTES
local COUNT_OFFSET = 5
local CHECKSUM_BYTES = 1 + 2 * U32_BYTES
local RESULT_BYTES = 1 + 2 * U32_BYTES
local RESULT_SAME = 0
local RESULT_DIFFERENT = 1

local REASON_INVALID_INPUT = "fighting input payload is not valid"
local REASON_INVALID_CHECKSUM = "fighting checksum payload is not valid"
local REASON_INVALID_RESULT = "fighting result payload is not valid"
local REASON_EMPTY_EVENT = "fighting event has no kind byte"
local REASON_UNKNOWN_EVENT = "fighting event kind is not accepted from a client"

local Fighting = {}
Fighting.__index = Fighting

local fighting = {}

local function is_valid_input(payload)
  if #payload < INPUT_MIN_BYTES then return false end
  local count = payload:byte(COUNT_OFFSET)
  if count < 1 or count > constants.INPUT_REDUNDANCY_MAX then return false end
  return #payload == INPUT_HEADER_BYTES + BUTTONS_BYTES * count
end

local function match_start_payload(slot, seed)
  return string.char(EVENT.MATCH_START, slot) .. codec.u32_bytes(seed)
end

local function desync_payload(frame)
  return string.char(EVENT.DESYNC) .. codec.u32_bytes(frame)
end

-- output has send(player, packet, recv_at) and reject(player, reason). desyncs has add_desync().
-- The seed is the match ID XOR the xorshift32 seed.
function fighting.new(output, desyncs, match_id)
  local seed = bit.bxor(match_id, constants.XORSHIFT32_SEED) % constants.TWO_POW_32
  local self = setmetatable({
    output = output, desyncs = desyncs, seed = seed, players = {}, waiting = {}, results = {},
    is_result_sent = false, packet = codec.new_packet(),
  }, Fighting)
  self.type_handlers = { [TYPE.INPUT] = self.on_input, [TYPE.EVENT] = self.on_event, [TYPE.RESULT] = self.on_result }
  self.event_handlers = { [EVENT.CHECKSUM] = self.on_checksum, [EVENT.ACK] = function() end }
  return self
end

function Fighting:on_join(player)
  if #self.players >= PLAYERS then return end
  self.players[#self.players + 1] = { id = player, is_present = true }
  if #self.players == PLAYERS then self:start_match() end
end

function Fighting:start_match()
  for slot = 1, PLAYERS do
    self:prepare(TYPE.EVENT, RELIABLE, match_start_payload(slot - 1, self.seed))
    self:send_prepared(slot, 0)
  end
end

function Fighting:slot_of(player)
  for slot, candidate in ipairs(self.players) do
    if candidate.id == player then return slot end
  end
  return nil
end

function Fighting:on_leave(player)
  local slot = self:slot_of(player)
  if slot then self.players[slot].is_present = false end
end

function Fighting:on_packet(player, packet, recv_at)
  local slot = self:slot_of(player)
  local handler = self.type_handlers[packet.type]
  if not slot or not handler then return end
  handler(self, { slot = slot, player = player, packet = packet, recv_at = recv_at })
end

-- Fill the shared packet. client_time comes from trigger (a decoded packet), or is 0.
function Fighting:prepare(message_type, flags, payload, trigger)
  local packet = self.packet
  packet.type, packet.flags, packet.payload = message_type, flags, payload
  packet.client_time_lo = trigger and trigger.client_time_lo or 0
  packet.client_time_hi = trigger and trigger.client_time_hi or 0
end

-- Send the shared packet to a player that is still in the match.
function Fighting:send_prepared(slot, recv_at)
  local target = self.players[slot]
  if target and target.is_present then self.output:send(target.id, self.packet, recv_at) end
end

function Fighting:broadcast(trigger)
  for slot = 1, PLAYERS do self:send_prepared(slot, trigger.recv_at) end
end

function Fighting:on_input(input)
  if not is_valid_input(input.packet.payload) then
    return self.output:reject(input.player, REASON_INVALID_INPUT)
  end
  self:prepare(TYPE.INPUT, 0, input.packet.payload, input.packet)
  self:send_prepared(PLAYERS + 1 - input.slot, input.recv_at)
end

function Fighting:on_event(event)
  local payload = event.packet.payload
  if #payload == 0 then return self.output:reject(event.player, REASON_EMPTY_EVENT) end
  local handler = self.event_handlers[payload:byte(1)]
  if not handler then return self.output:reject(event.player, REASON_UNKNOWN_EVENT) end
  handler(self, event)
end

function Fighting:find_waiting(frame)
  for index, entry in ipairs(self.waiting) do
    if entry.frame == frame then return index end
  end
  return nil
end

function Fighting:hold_checksum(entry)
  local waiting = self.waiting
  waiting[#waiting + 1] = entry
  if #waiting > MAX_WAITING_FRAMES then table.remove(waiting, 1) end
end

function Fighting:on_checksum(event)
  local payload = event.packet.payload
  if #payload ~= CHECKSUM_BYTES then return self.output:reject(event.player, REASON_INVALID_CHECKSUM) end
  local frame, hash = codec.read_u32(payload, 2), codec.read_u32(payload, 6)
  local index = self:find_waiting(frame)
  if not index then return self:hold_checksum({ frame = frame, hash = hash, slot = event.slot }) end
  local first = self.waiting[index]
  if first.slot == event.slot then return end
  table.remove(self.waiting, index)
  if first.hash ~= hash then
    self.desyncs:add_desync()
    self:prepare(TYPE.EVENT, RELIABLE, desync_payload(frame), event.packet)
    self:broadcast(event)
  end
end

function Fighting:on_result(report)
  local payload = report.packet.payload
  if #payload ~= RESULT_BYTES then return self.output:reject(report.player, REASON_INVALID_RESULT) end
  if not self.results[report.slot] then self.results[report.slot] = payload end
  self:finish_if_complete(report)
end

function Fighting:finish_if_complete(trigger)
  local first, second = self.results[1], self.results[2]
  if not first or not second or self.is_result_sent then return end
  self.is_result_sent = true
  local status = RESULT_SAME
  if first ~= second then
    status = RESULT_DIFFERENT
    self.desyncs:add_desync()
  end
  self:prepare(TYPE.RESULT, RELIABLE, string.char(status) .. first, trigger.packet)
  self:broadcast(trigger)
end

return fighting
