-- Two UDP sessions talk to the server over a fake link with 5% loss in both directions.
-- Each side sends 2000 reliable messages. Every message must arrive exactly once. No session may end.
local ffi = require("ffi")
local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local reliability = require("session.reliability")
local session = require("session")

local tests = {}

local TYPE = constants.TYPE
local RELIABLE = constants.FLAG_RELIABLE
local FIGHTING = constants.SCENARIO.FIGHTING
local NANOS_PER_MS = 1e6
local STEP_MS = 5
local MESSAGES = 2000
local LOSS_PERCENT = 5
local CLIENT_COUNT = 2
local SETTLE_STEPS = 400

-- The first byte is an event kind that is not the ack kind.
local function message_payload(message)
  return string.char(constants.EVENT.CHECKSUM) .. codec.u32_bytes(message)
end

local function new_random(seed)
  local state = seed
  return function(limit)
    state = (state * 1103515245 + 12345) % 2147483648
    return math.floor(state / 65536) % limit
  end
end

local function new_world()
  local log_lines = {}
  require("protocol.log").setup("lua-server", "warn", function(line) log_lines[#log_lines + 1] = line end)
  local world = { log_lines = log_lines, now = 1000 * NANOS_PER_MS, loss_percent = 0, random = new_random(20261224), dropped = 0 }
  world.collector = support.new_collector()
  world.manager = session.new(FIGHTING, world.collector, { clock = function() return world.now end })
  world.received_by_server = {}
  world.manager:set_listener({
    on_join = function() end,
    on_leave = function() end,
    on_packet = function(_, player, packet)
      local counts = world.received_by_server[player]
      local key = packet.payload
      counts[key] = (counts[key] or 0) + 1
    end,
  })
  return world
end

local function is_lost(world)
  if world.random(100) < world.loss_percent then
    world.dropped = world.dropped + 1
    return true
  end
  return false
end

-- A client has a reliability state and its own peer on the fake link.
local function new_client(world, port)
  local client = { peer = support.new_peer("udp", "10.0.0.9", port), state = reliability.new(function() return world.now end),
    inbox = {}, counts = {}, session_id = 0 }
  function client.peer:send(data)
    if not is_lost(world) then client.inbox[#client.inbox + 1] = data end
    return true
  end
  return client
end

local function client_transmit(world, client, packet)
  packet.version, packet.session = constants.VERSION, client.session_id
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  local length = assert(codec.encode(buffer, packet))
  if is_lost(world) then return end
  world.manager:on_packet(client.peer, buffer, length, world.now)
end

local function client_send(world, client, flags, payload)
  local packet = codec.new_packet()
  packet.type, packet.flags, packet.payload = TYPE.EVENT, flags, payload
  client.state:stamp(packet)
  client_transmit(world, client, packet)
end

local function client_receive_all(client)
  local inbox = client.inbox
  client.inbox = {}
  for _, wire in ipairs(inbox) do
    local packet = codec.decode_string(wire)
    if client.session_id ~= 0 and packet.session ~= client.session_id then
      error("wrong session in packet: " .. support.bytes_to_hex(wire))
    end
    client.session_id = packet.session
    local is_new = client.state:on_receive(packet)
    local is_ack_event = packet.type == TYPE.EVENT and packet.payload:byte(1) == constants.EVENT.ACK
    if is_ack_event and #packet.payload == 5 then client.state:release(codec.read_u32(packet.payload, 2)) end
    if is_new and not is_ack_event and packet.flags == RELIABLE then
      client.counts[packet.payload] = (client.counts[packet.payload] or 0) + 1
    end
  end
end

local function client_poll(world, client)
  local result = client.state:poll()
  if not result then return end
  assert(not result.expired, "the client session expired")
  for _, packet in ipairs(result.resends) do client_transmit(world, client, packet) end
  for _, seq in ipairs(result.explicit_acks) do
    client_send(world, client, 0, string.char(constants.EVENT.ACK) .. codec.u32_bytes(seq))
  end
  if result.send_ack then client_send(world, client, 0, string.char(constants.EVENT.ACK)) end
end

local function join_without_loss(world, client)
  local join = codec.new_packet()
  join.type, join.payload = TYPE.JOIN, string.char(FIGHTING)
  client.state:stamp(join)
  client_transmit(world, client, join)
  client_receive_all(client)
end

function tests.two_sessions_deliver_2000_reliable_messages_each_way_exactly_once_under_5_percent_loss()
  local world = new_world()
  local clients = {}
  for index = 1, CLIENT_COUNT do
    clients[index] = new_client(world, 4000 + index)
    join_without_loss(world, clients[index])
    world.received_by_server[clients[index].session_id] = {}
  end
  world.loss_percent = LOSS_PERCENT
  local server_packet = codec.new_packet()
  server_packet.type, server_packet.flags = TYPE.EVENT, RELIABLE
  for message = 1, MESSAGES + SETTLE_STEPS do
    world.now = world.now + STEP_MS * NANOS_PER_MS
    for _, client in ipairs(clients) do
      if message <= MESSAGES then
        client_send(world, client, RELIABLE, message_payload(message))
        server_packet.payload = message_payload(message)
        world.manager:send(client.session_id, server_packet, 0)
      end
      client_receive_all(client)
      client_poll(world, client)
    end
    world.manager:poll_reliable()
  end
  support.truthy(world.dropped > 0.03 * 2 * 2 * MESSAGES, "the link dropped packets")
  support.equal(world.collector.disconnects, 0, "no session ended")
  support.equal(world.collector.errors, 0, "no error: " .. table.concat(world.log_lines, "|", 1, math.min(3, #world.log_lines)))
  for _, client in ipairs(clients) do
    for message = 1, MESSAGES do
      local key = message_payload(message)
      support.equal(client.counts[key], 1, "server message " .. message .. " reached client " .. client.session_id)
      support.equal(world.received_by_server[client.session_id][key], 1, "client message " .. message .. " reached the server")
    end
    support.equal(client.state:pending_count(), 0, "client has no unacked packet")
  end
end

return tests
