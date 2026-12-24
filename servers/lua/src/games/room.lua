-- Room game: every ping goes to every member of the room, including the sender, in join order.
local codec = require("protocol.codec")
local constants = require("protocol.constants")

local PING = constants.TYPE.PING
local ROOM_SENDER_BYTES = constants.ROOM_SENDER_BYTES
local REASON_PAYLOAD_TOO_SHORT = "room ping payload shorter than the sender session"

local Room = {}
Room.__index = Room

local room = {}

function room.new(output)
  return setmetatable({ output = output, members = {}, message = codec.new_packet() }, Room)
end

function Room:on_join(player)
  self.members[#self.members + 1] = player
end

function Room:on_leave(player)
  for index, member in ipairs(self.members) do
    if member == player then
      table.remove(self.members, index)
      return
    end
  end
end

function Room:on_packet(player, packet, recv_at)
  if packet.type ~= PING then return end
  if #packet.payload < ROOM_SENDER_BYTES then
    return self.output:reject(player, REASON_PAYLOAD_TOO_SHORT)
  end
  local message = self.message
  message.type = PING
  message.client_time_lo, message.client_time_hi = packet.client_time_lo, packet.client_time_hi
  message.payload = packet.payload
  local members = self.members
  for index = 1, #members do
    self.output:send(members[index], message, recv_at)
  end
end

return room
