local ffi = require("ffi")
local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local session = require("session")

local tests = {}

local TYPE = constants.TYPE
local ECHO = constants.SCENARIO.ECHO
local NANOS_PER_SECOND = 1e9

local function wire_packet(fields)
  local packet = codec.new_packet()
  for name, value in pairs(fields) do packet[name] = value end
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  local length = assert(codec.encode(buffer, packet))
  return ffi.string(buffer, length)
end

local function join_wire(scenario, client_time_lo)
  return wire_packet({ type = TYPE.JOIN, payload = string.char(scenario), client_time_lo = client_time_lo or 77 })
end

local function new_fixture(options)
  local fixture = { collector = support.new_collector(), events = {}, now = 1 * NANOS_PER_SECOND }
  options = options or {}
  options.clock = function() return fixture.now end
  fixture.manager = session.new(ECHO, fixture.collector, options)
  fixture.manager:set_listener({
    on_join = function(_, player) fixture.events[#fixture.events + 1] = { "join", player } end,
    on_leave = function(_, player) fixture.events[#fixture.events + 1] = { "leave", player } end,
    on_packet = function(_, player, packet) fixture.events[#fixture.events + 1] = { "packet", player, packet.type } end,
  })
  function fixture.receive(peer, wire)
    fixture.manager:on_packet(peer, ffi.cast("const uint8_t*", wire), #wire, fixture.now)
  end
  return fixture
end

local function last_sent(peer)
  return codec.decode_string(peer.sent[#peer.sent])
end

function tests.join_creates_a_session_calls_the_game_then_sends_welcome()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.receive(peer, join_wire(ECHO, 1234))
  support.equal(fixture.events[1][1], "join", "join event first")
  local welcome = last_sent(peer)
  support.equal(welcome.type, TYPE.WELCOME, "welcome type")
  support.equal(welcome.session, fixture.events[1][2], "welcome session")
  support.equal(welcome.client_time_lo, 1234, "client time copied")
  support.truthy(welcome.session > 0, "session above 0")
  support.equal(fixture.collector.clients, 1, "clients")
end

function tests.join_again_from_the_same_address_repeats_the_welcome_without_a_new_session()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.receive(peer, join_wire(ECHO))
  fixture.receive(peer, join_wire(ECHO))
  support.equal(#fixture.events, 1, "one join event")
  support.equal(#peer.sent, 2, "two welcome packets")
  support.equal(codec.decode_string(peer.sent[1]).session, codec.decode_string(peer.sent[2]).session, "same session")
  support.equal(codec.decode_string(peer.sent[2]).seq, 2, "seq grows")
end

function tests.join_for_another_scenario_gets_no_reply_and_counts_an_error()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.receive(peer, join_wire(constants.SCENARIO.ROOM))
  support.equal(#peer.sent, 0, "no reply")
  support.equal(fixture.collector.errors, 1, "errors")
  support.equal(fixture.collector.clients, 0, "clients")
end

function tests.invalid_packet_counts_one_error_and_gets_no_reply()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.receive(peer, "short")
  fixture.receive(peer, string.rep("\0", 40))
  support.equal(fixture.collector.errors, 2, "errors")
  support.equal(#peer.sent, 0, "no reply")
end

function tests.session_packet_reaches_the_listener_only_from_the_join_address()
  local fixture = new_fixture()
  local owner, thief = support.new_peer("udp", "10.0.0.1", 5000), support.new_peer("udp", "10.0.0.2", 5000)
  fixture.receive(owner, join_wire(ECHO))
  local id = last_sent(owner).session
  local ping = wire_packet({ type = TYPE.PING, session = id, payload = "abc" })
  fixture.receive(thief, ping)
  support.equal(#fixture.events, 1, "thief packet is dropped")
  support.equal(fixture.collector.errors, 1, "thief counted")
  fixture.receive(owner, ping)
  support.equal(fixture.events[2][1], "packet", "owner packet delivered")
end

function tests.same_ip_and_port_on_another_transport_is_another_remote()
  local fixture = new_fixture()
  local udp_peer, ws_peer = support.new_peer("udp", "10.0.0.1", 5000), support.new_peer("ws", "10.0.0.1", 5000)
  fixture.receive(udp_peer, join_wire(ECHO))
  fixture.receive(ws_peer, join_wire(ECHO))
  support.truthy(last_sent(udp_peer).session ~= last_sent(ws_peer).session, "two sessions")
end

function tests.packet_for_an_unknown_session_is_dropped()
  local fixture = new_fixture()
  fixture.receive(support.new_peer(), wire_packet({ type = TYPE.PING, session = 99 }))
  support.equal(fixture.collector.errors, 1, "errors")
end

function tests.close_removes_the_session_and_calls_the_game()
  local fixture = new_fixture()
  local peer = support.new_peer("ws")
  fixture.receive(peer, join_wire(ECHO))
  fixture.manager:on_close(peer)
  support.equal(fixture.events[2][1], "leave", "leave event")
  support.equal(fixture.collector.clients, 0, "clients")
  support.equal(fixture.collector.disconnects, 1, "disconnects")
  support.equal(peer.is_closed, true, "connection closed")
  fixture.manager:on_close(peer)
  support.equal(fixture.collector.disconnects, 1, "second close is ignored")
end

function tests.idle_session_is_removed_after_thirty_seconds()
  local fixture = new_fixture()
  local active, idle = support.new_peer("udp", "10.0.0.1", 1), support.new_peer("udp", "10.0.0.1", 2)
  fixture.receive(active, join_wire(ECHO))
  fixture.receive(idle, join_wire(ECHO))
  fixture.now = fixture.now + 20 * NANOS_PER_SECOND
  fixture.receive(active, join_wire(ECHO))
  fixture.now = fixture.now + 15 * NANOS_PER_SECOND
  fixture.manager:remove_idle()
  support.equal(fixture.manager:session_count(), 1, "one session left")
  support.equal(fixture.collector.disconnects, 1, "disconnects")
end

function tests.join_above_the_session_limit_is_rejected()
  local fixture = new_fixture({ max_sessions = 1 })
  fixture.receive(support.new_peer("udp", "10.0.0.1", 1), join_wire(ECHO))
  local second = support.new_peer("udp", "10.0.0.1", 2)
  fixture.receive(second, join_wire(ECHO))
  support.equal(#second.sent, 0, "no welcome")
  support.equal(fixture.collector.errors, 1, "errors")
end

function tests.send_stamps_processing_time_and_counts_the_packet()
  local fixture = new_fixture()
  local peer = support.new_peer()
  fixture.receive(peer, join_wire(ECHO))
  local id = last_sent(peer).session
  local reply = codec.new_packet()
  reply.type = TYPE.PING
  reply.payload = "xyz"
  local arrival = fixture.now
  fixture.now = fixture.now + 250 * 1000
  fixture.manager:send(id, reply, arrival)
  support.equal(last_sent(peer).server_proc_us, 250, "proc us")
  support.equal(fixture.collector.procs[#fixture.collector.procs], 250, "recorded proc")
  support.equal(fixture.collector.packets_out, 2, "packets out")
end

function tests.session_ids_wrap_and_skip_zero_and_ids_in_use()
  local fixture = new_fixture()
  fixture.manager.next_id = constants.MAX_U32 - 1
  fixture.receive(support.new_peer("udp", "10.0.0.1", 1), join_wire(ECHO))
  fixture.receive(support.new_peer("udp", "10.0.0.1", 2), join_wire(ECHO))
  fixture.receive(support.new_peer("udp", "10.0.0.1", 3), join_wire(ECHO))
  local ids = { fixture.events[1][2], fixture.events[2][2], fixture.events[3][2] }
  support.equal(ids[1], constants.MAX_U32, "last id")
  support.equal(ids[2], 1, "wraps to 1, not 0")
  support.equal(ids[3], 2, "next id")
end

return tests
