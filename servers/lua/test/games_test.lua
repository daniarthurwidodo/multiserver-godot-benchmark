local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local games = require("games")
local matchmaking = require("matchmaking")

local tests = {}

local PING = constants.TYPE.PING

local function new_output()
  local output = { sent = {}, rejected = {} }
  function output:send(player, packet, recv_at)
    self.sent[#self.sent + 1] = { player = player, payload = packet.payload, time = packet.client_time_lo, recv_at = recv_at }
  end
  function output:reject(player, reason) self.rejected[#self.rejected + 1] = { player = player, reason = reason } end
  return output
end

local function ping(payload, client_time)
  local packet = codec.new_packet()
  packet.type = PING
  packet.payload = payload
  packet.client_time_lo = client_time or 5
  return packet
end

function tests.echo_sends_the_ping_back_to_the_sender_only()
  local output = new_output()
  local echo = games.new_echo(output)
  echo:on_packet(7, ping("abcd", 99), 123)
  support.equal(#output.sent, 1, "one reply")
  support.equal(output.sent[1].player, 7, "player")
  support.equal(output.sent[1].payload, "abcd", "payload")
  support.equal(output.sent[1].time, 99, "client time")
  support.equal(output.sent[1].recv_at, 123, "arrival time")
end

function tests.echo_ignores_other_message_types()
  local output = new_output()
  local packet = ping("abcd")
  packet.type = constants.TYPE.INPUT
  games.new_echo(output):on_packet(7, packet, 1)
  support.equal(#output.sent, 0, "no reply")
end

function tests.room_sends_one_copy_to_each_member_in_join_order_including_the_sender()
  local output = new_output()
  local room = games.new_room(output)
  for _, player in ipairs({ 30, 10, 20 }) do room:on_join(player) end
  room:on_packet(10, ping("\10\0\0\0xyz"), 9)
  support.equal(#output.sent, 3, "three copies")
  support.equal(output.sent[1].player, 30, "first member")
  support.equal(output.sent[2].player, 10, "sender is included")
  support.equal(output.sent[3].player, 20, "last member")
  support.equal(output.sent[3].payload, "\10\0\0\0xyz", "payload")
end

function tests.room_drops_a_short_payload_and_counts_one_error()
  local output = new_output()
  local room = games.new_room(output)
  room:on_join(1)
  room:on_packet(1, ping("abc"), 1)
  room:on_packet(1, ping(""), 1)
  support.equal(#output.sent, 0, "no copy")
  support.equal(#output.rejected, 2, "two rejects")
  room:on_packet(1, ping("abcd"), 1)
  support.equal(#output.sent, 1, "four bytes pass")
end

function tests.room_does_not_send_to_a_member_that_left()
  local output = new_output()
  local room = games.new_room(output)
  for player = 1, 3 do room:on_join(player) end
  room:on_leave(2)
  room:on_packet(1, ping("abcd"), 1)
  support.equal(#output.sent, 2, "two copies")
  support.equal(output.sent[2].player, 3, "second copy goes to player 3")
end

local function new_matchmaker(players_per_match)
  local created = {}
  local factory = function()
    local output = new_output()
    local room = games.new_room(output)
    created[#created + 1] = { room = room, output = output }
    return room
  end
  return matchmaking.new(factory, players_per_match, support.new_collector()), created
end

function tests.matchmaking_opens_a_new_room_when_the_first_is_full()
  local matchmaker, created = new_matchmaker(2)
  for player = 1, 3 do matchmaker:on_join(player) end
  support.equal(#created, 2, "two rooms")
  matchmaker:on_packet(1, ping("abcd"), 1)
  support.equal(#created[1].output.sent, 2, "room one members")
  support.equal(#created[2].output.sent, 0, "room two gets nothing")
end

function tests.matchmaking_does_not_reuse_a_place_after_a_player_leaves()
  local matchmaker, created = new_matchmaker(2)
  matchmaker:on_join(1)
  matchmaker:on_join(2)
  matchmaker:on_leave(1)
  matchmaker:on_join(3)
  support.equal(#created, 2, "third player opens a new room")
end

function tests.matchmaking_ends_an_empty_room_and_drops_packets_of_unknown_players()
  local collector = support.new_collector()
  local matchmaker = matchmaking.new(function() return games.new_room(new_output()) end, 2, collector)
  matchmaker:on_join(1)
  matchmaker:on_leave(1)
  matchmaker:on_join(2)
  matchmaker:on_packet(99, ping("abcd"), 1)
  support.equal(collector.errors, 1, "unknown player counted")
end

return tests
