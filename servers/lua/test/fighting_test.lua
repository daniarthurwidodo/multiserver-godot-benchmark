local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local games = require("games")
local matchmaking = require("matchmaking")

local tests = {}

local TYPE = constants.TYPE
local EVENT = constants.EVENT
local RELIABLE = constants.FLAG_RELIABLE

local function new_output()
  local output = { sent = {}, rejected = {} }
  function output:send(player, packet, recv_at)
    self.sent[#self.sent + 1] = {
      player = player, type = packet.type, flags = packet.flags, payload = packet.payload,
      time_lo = packet.client_time_lo, recv_at = recv_at,
    }
  end
  function output:reject(player, reason) self.rejected[#self.rejected + 1] = { player = player, reason = reason } end
  return output
end

local function new_match(match_id)
  local output, collector = new_output(), support.new_collector()
  local game = games.new_fighting(output, collector, match_id or 1)
  game:on_join(10)
  game:on_join(20)
  return game, output, collector
end

local function packet_of(message_type, payload, time_lo)
  local packet = codec.new_packet()
  packet.type, packet.payload, packet.client_time_lo = message_type, payload, time_lo or 7
  return packet
end

local function checksum(frame, hash)
  return packet_of(TYPE.EVENT, string.char(EVENT.CHECKSUM) .. codec.u32_bytes(frame) .. codec.u32_bytes(hash))
end

local function result(winner, frame, hash)
  return packet_of(TYPE.RESULT, string.char(winner) .. codec.u32_bytes(frame) .. codec.u32_bytes(hash))
end

local function input(frame, count)
  return packet_of(TYPE.INPUT, codec.u32_bytes(frame) .. string.char(count) .. string.rep("\1\0", count))
end

function tests.second_player_starts_the_match_with_slots_and_seed()
  local _, output = new_match(5)
  support.equal(#output.sent, 2, "two match_start events")
  local expected_seed = require("bit").bxor(5, 2463534242) % 4294967296
  for slot = 0, 1 do
    local sent = output.sent[slot + 1]
    support.equal(sent.player, slot == 0 and 10 or 20, "receiver")
    support.equal(sent.flags, RELIABLE, "reliable")
    support.equal(sent.type, TYPE.EVENT, "event")
    support.equal(sent.payload:byte(1), EVENT.MATCH_START, "kind")
    support.equal(sent.payload:byte(2), slot, "slot")
    support.equal(codec.read_u32(sent.payload, 3), expected_seed, "seed")
  end
end

function tests.first_player_alone_gets_no_match_start()
  local output = new_output()
  games.new_fighting(output, support.new_collector(), 1):on_join(10)
  support.equal(#output.sent, 0, "nothing sent")
end

function tests.input_goes_unchanged_to_the_other_player_only()
  local game, output = new_match()
  local before = #output.sent
  local packet = input(100, 3)
  game:on_packet(10, packet, 55)
  support.equal(#output.sent, before + 1, "one relay")
  local relayed = output.sent[#output.sent]
  support.equal(relayed.player, 20, "other player")
  support.equal(relayed.payload, packet.payload, "payload unchanged")
  support.equal(relayed.type, TYPE.INPUT, "type")
  support.equal(relayed.flags, 0, "unreliable")
  support.equal(relayed.time_lo, 7, "client_time copied")
  support.equal(relayed.recv_at, 55, "arrival time")
  game:on_packet(20, input(100, 1), 56)
  support.equal(output.sent[#output.sent].player, 10, "and back")
end

function tests.invalid_input_is_dropped_with_one_error()
  local game, output = new_match()
  local before = #output.sent
  local bad_payloads = {
    "", "123456", codec.u32_bytes(1) .. "\0\1\0", codec.u32_bytes(1) .. "\5" .. string.rep("\0", 10),
    codec.u32_bytes(1) .. "\2" .. "\1\0", codec.u32_bytes(1) .. "\1" .. "\1\0\0",
  }
  for _, payload in ipairs(bad_payloads) do game:on_packet(10, packet_of(TYPE.INPUT, payload), 1) end
  support.equal(#output.rejected, #bad_payloads, "one reject each")
  support.equal(#output.sent, before, "nothing relayed")
  game:on_packet(10, input(1, 4), 1)
  support.equal(#output.sent, before + 1, "four buttons are valid")
end

function tests.equal_checksums_are_forgotten_and_different_ones_make_one_desync()
  local game, output, collector = new_match()
  local before = #output.sent
  game:on_packet(10, checksum(59, 111), 1)
  game:on_packet(20, checksum(59, 111), 1)
  support.equal(collector.desyncs, 0, "equal")
  game:on_packet(20, checksum(119, 5), 1)
  game:on_packet(10, checksum(119, 6), 9)
  support.equal(collector.desyncs, 1, "different")
  support.equal(#output.sent, before + 2, "desync to both players")
  for index = 1, 2 do
    local sent = output.sent[before + index]
    support.equal(sent.flags, RELIABLE, "reliable")
    support.equal(sent.payload:byte(1), EVENT.DESYNC, "kind")
    support.equal(codec.read_u32(sent.payload, 2), 119, "frame")
    support.equal(sent.time_lo, 7, "client_time copied")
  end
  game:on_packet(10, checksum(119, 6), 9)
  game:on_packet(20, checksum(119, 5), 9)
  support.equal(collector.desyncs, 2, "the frame was forgotten, so a new pair compares again")
end

function tests.same_player_checksum_twice_keeps_the_first_and_compares_nothing()
  local game, _, collector = new_match()
  game:on_packet(10, checksum(59, 1), 1)
  game:on_packet(10, checksum(59, 2), 1)
  game:on_packet(20, checksum(59, 1), 1)
  support.equal(collector.desyncs, 0, "first hash was kept")
end

function tests.waiting_list_holds_8_frames_and_drops_the_oldest()
  local game, _, collector = new_match()
  for frame = 1, 9 do game:on_packet(10, checksum(frame, 1), 1) end
  game:on_packet(20, checksum(1, 99), 1)
  support.equal(collector.desyncs, 0, "frame 1 was dropped: nothing to compare")
  game:on_packet(20, checksum(3, 99), 1)
  support.equal(collector.desyncs, 1, "frame 3 is still waiting")
  game:on_packet(20, checksum(2, 99), 1)
  support.equal(collector.desyncs, 1, "frame 2 was dropped by the new frame 1")
end

function tests.malformed_events_and_results_count_one_error_each()
  local game, output = new_match()
  game:on_packet(10, packet_of(TYPE.EVENT, ""), 1)
  game:on_packet(10, packet_of(TYPE.EVENT, string.char(EVENT.MATCH_START, 0, 0, 0, 0, 0)), 1)
  game:on_packet(10, packet_of(TYPE.EVENT, string.char(99)), 1)
  game:on_packet(10, packet_of(TYPE.EVENT, string.char(EVENT.CHECKSUM, 1, 2)), 1)
  game:on_packet(10, packet_of(TYPE.RESULT, "short"), 1)
  support.equal(#output.rejected, 5, "five errors")
  game:on_packet(10, packet_of(TYPE.EVENT, string.char(EVENT.ACK)), 1)
  support.equal(#output.rejected, 5, "an ack event is not an error")
end

function tests.equal_results_get_status_same_and_the_first_players_fields()
  local game, output, collector = new_match()
  local before = #output.sent
  game:on_packet(20, result(1, 600, 77), 1)
  support.equal(#output.sent, before, "one result waits")
  game:on_packet(10, result(1, 600, 77), 1)
  support.equal(#output.sent, before + 2, "reply to both")
  local reply = output.sent[before + 1]
  support.equal(reply.type, TYPE.RESULT, "type")
  support.equal(reply.flags, RELIABLE, "reliable")
  support.equal(reply.payload:byte(1), 0, "status same")
  support.equal(reply.payload:sub(2), result(1, 600, 77).payload, "the first player's fields")
  support.equal(collector.desyncs, 0, "no desync")
end

function tests.different_results_get_status_different_and_count_one_desync()
  local game, output, collector = new_match()
  local before = #output.sent
  game:on_packet(10, result(0, 600, 77), 1)
  game:on_packet(20, result(1, 600, 78), 1)
  local reply = output.sent[before + 1]
  support.equal(reply.payload:byte(1), 1, "status different")
  support.equal(reply.payload:sub(2), result(0, 600, 77).payload, "fields of the first player that sent")
  support.equal(collector.desyncs, 1, "one desync")
  game:on_packet(10, result(0, 600, 77), 1)
  support.equal(#output.sent, before + 2, "the result is sent once")
end

function tests.a_player_that_left_gets_nothing_more()
  local game, output = new_match()
  game:on_leave(20)
  local before = #output.sent
  game:on_packet(10, input(1, 1), 1)
  game:on_packet(10, checksum(59, 1), 1)
  support.equal(#output.sent, before, "no relay to a player that left")
  game:on_packet(99, input(1, 1), 1)
  support.equal(#output.sent, before, "a stranger is ignored")
end

function tests.matchmaking_puts_two_players_in_each_match_with_counting_ids()
  local collector = support.new_collector()
  local outputs, match_count = {}, 0
  local factory = function()
    match_count = match_count + 1
    outputs[match_count] = new_output()
    return games.new_fighting(outputs[match_count], collector, match_count)
  end
  local matchmaker = matchmaking.new(factory, 2, collector)
  for player = 1, 5 do matchmaker:on_join(player) end
  support.equal(match_count, 3, "three matches")
  support.equal(#outputs[1].sent, 2, "match 1 started")
  support.equal(#outputs[2].sent, 2, "match 2 started")
  support.equal(#outputs[3].sent, 0, "match 3 waits for its second player")
  support.equal(codec.read_u32(outputs[2].sent[1].payload, 3), require("bit").bxor(2, 2463534242) % 4294967296, "seed of match 2")
  matchmaker:on_leave(1)
  matchmaker:on_join(6)
  support.equal(#outputs[3].sent, 2, "a leaving player does not free its place")
end

return tests
