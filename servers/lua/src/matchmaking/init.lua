-- Public file of the matchmaking module. It puts players in matches.
-- A leaving player does not free a place. A match with no players ends.
local match = require("match")
local log = require("protocol.log")

local matchmaking = {}

local Matchmaker = {}
Matchmaker.__index = Matchmaker

-- factory() returns the game of one new match. A match closes when it has players_per_match players.
-- The collector counts the packets that matchmaking drops.
function matchmaking.new(factory, players_per_match, collector)
  return setmetatable({
    factory = factory,
    players_per_match = players_per_match,
    collector = collector,
    rooms = {},
    open = nil,
    dropped = log.new_limiter(),
  }, Matchmaker)
end

-- Put the player in the open match, in order of arrival.
function Matchmaker:on_join(player)
  if not self.open then
    self.open = { match = match.start(self.factory()), joined = 0, present = 0 }
  end
  local target = self.open
  target.joined = target.joined + 1
  target.present = target.present + 1
  self.rooms[player] = target
  if target.joined >= self.players_per_match then self.open = nil end
  target.match:join(player)
end

function Matchmaker:drop(reason, player)
  self.collector:add_error()
  self.dropped:warn("packet dropped", "reason", reason, "session", player)
end

function Matchmaker:on_packet(player, packet, recv_at)
  local found = self.rooms[player]
  if not found then return self:drop("player has no match", player) end
  if not found.match:deliver(player, packet, recv_at) then self:drop("match is stopped", player) end
end

function Matchmaker:on_leave(player)
  local found = self.rooms[player]
  if not found then return end
  self.rooms[player] = nil
  found.present = found.present - 1
  found.match:leave(player)
  if found.present > 0 then return end
  if self.open == found then self.open = nil end
  found.match:stop()
end

return matchmaking
