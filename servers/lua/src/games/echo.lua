-- Echo game: every ping goes back unchanged.
local codec = require("protocol.codec")
local constants = require("protocol.constants")

local PING = constants.TYPE.PING

local Echo = {}
Echo.__index = Echo

local echo = {}

-- output has send(player, packet, recv_at) and reject(player, reason).
function echo.new(output)
  return setmetatable({ output = output, reply = codec.new_packet() }, Echo)
end

function Echo:on_join() end
function Echo:on_leave() end

function Echo:on_packet(player, packet, recv_at)
  if packet.type ~= PING then return end
  local reply = self.reply
  reply.type = PING
  reply.client_time_lo, reply.client_time_hi = packet.client_time_lo, packet.client_time_hi
  reply.payload = packet.payload
  self.output:send(player, reply, recv_at)
end

return echo
