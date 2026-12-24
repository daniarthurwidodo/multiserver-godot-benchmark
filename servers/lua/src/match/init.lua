-- Public file of the match module. It runs the game of one match.
-- The server has one event loop, so a match calls its game at once and in order. It needs no queue.
-- A game has on_join(player), on_leave(player) and on_packet(player, packet, recv_at).
local match = {}

local Match = {}
Match.__index = Match

function match.start(game)
  return setmetatable({ game = game, is_stopped = false }, Match)
end

function Match:join(player)
  self.game:on_join(player)
end

function Match:leave(player)
  self.game:on_leave(player)
end

-- The game must not keep the packet after the call. Returns false when the match has stopped.
function Match:deliver(player, packet, recv_at)
  if self.is_stopped then return false end
  self.game:on_packet(player, packet, recv_at)
  return true
end

function Match:stop()
  self.is_stopped = true
end

return match
