-- Public file of the session module. It owns player sessions and checks every packet before a game sees it.
-- A listener gets on_join(player), on_packet(player, packet, recv_at) and on_leave(player).
local ffi = require("ffi")
local transport = require("transport")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local log = require("protocol.log")
local reliability = require("session.reliability")

local TYPE = constants.TYPE
local EVENT = constants.EVENT
local RELIABLE_SCENARIOS = { [constants.SCENARIO.FIGHTING] = true }
local ACK_EVENT_PAYLOAD = string.char(EVENT.ACK)
local ACK_EVENT_SEQ_BYTES = 4
local NANOS_PER_MICRO = 1000
local NANOS_PER_MS = 1e6
local IDLE_TIMEOUT_NS = 30 * 1000 * NANOS_PER_MS
local MAX_SESSIONS = 200000
local ERR_SESSION_LIMIT = "session limit reached"

local session = { IDLE_TIMEOUT_NS = IDLE_TIMEOUT_NS, MAX_SESSIONS = MAX_SESSIONS }

local Manager = {}
Manager.__index = Manager

local out_buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
local reason_cache = {}

local function invalid_packet_reason(err)
  local reason = reason_cache[err]
  if not reason then
    reason = "invalid packet: " .. codec.ERROR_TEXT[err]
    reason_cache[err] = reason
  end
  return reason
end

local function remote_text(from)
  return from.ip .. ":" .. from.port
end

-- options (optional): max_sessions, clock (returns monotonic nanoseconds).
-- Sessions of a reliable scenario (fighting) on UDP use the reliability layer. Call poll_reliable every 10 ms.
function session.new(scenario, collector, options)
  options = options or {}
  return setmetatable({
    scenario = scenario,
    collector = collector,
    listener = nil,
    max_sessions = options.max_sessions or MAX_SESSIONS,
    clock = options.clock or transport.now,
    rejected = log.new_limiter(),
    by_id = {},
    by_remote = {},
    count = 0,
    next_id = 0,
    incoming = codec.new_packet(),
    welcome = codec.new_packet(),
    ack_event = codec.new_packet(),
    uses_reliability = RELIABLE_SCENARIOS[scenario] == true,
    reliable_sessions = {},
  }, Manager)
end

function Manager:set_listener(listener)
  self.listener = listener
end

local function remotes_of(self, from)
  local remotes = self.by_remote[from.kind]
  if not remotes then
    remotes = {}
    self.by_remote[from.kind] = remotes
  end
  return remotes
end

local function find_by_remote(self, from)
  local ports = remotes_of(self, from)[from.ip]
  return ports and ports[from.port]
end

local function index_remote(self, found)
  local conn = found.conn
  local remotes = remotes_of(self, conn)
  local ports = remotes[conn.ip]
  if not ports then
    ports = {}
    remotes[conn.ip] = ports
  end
  ports[conn.port] = found
end

local function unindex_remote(self, found)
  local conn = found.conn
  local remotes = remotes_of(self, conn)
  local ports = remotes[conn.ip]
  if not ports then return end
  ports[conn.port] = nil
  if next(ports) == nil then remotes[conn.ip] = nil end
end

local function is_same_remote(first, second)
  return first.kind == second.kind and first.ip == second.ip and first.port == second.port
end

-- Count one error and log the reason. Extra fields are key and value pairs.
function Manager:reject_packet(reason, from, ...)
  self.collector:add_error()
  self.rejected:warn("packet rejected", "reason", reason, "remote", remote_text(from), ...)
end

function Manager:on_invalid(from, reason)
  self:reject_packet(reason, from)
end

-- ID 0 means "no session" on the wire. The caller has checked the session limit, so a free ID exists.
local function allocate_id(self)
  repeat
    local candidate = self.next_id + 1
    if candidate > constants.MAX_U32 then candidate = 1 end
    self.next_id = candidate
  until not self.by_id[candidate]
  return self.next_id
end

local function create_session(self, from, recv_at)
  local created = { id = allocate_id(self), conn = from:detach(), out_seq = 0, last_seen = recv_at }
  if self.uses_reliability and from.is_lossy then
    created.reliable = reliability.new(self.clock)
    self.reliable_sessions[created.id] = created
  end
  self.by_id[created.id] = created
  index_remote(self, created)
  self.count = self.count + 1
  self.collector:add_clients(1)
  log.debug("session created", "session", created.id, "remote", remote_text(from))
  return created
end

-- Returns the session and true when it is new, or the session and false when it exists.
-- Returns nil and an error text at the session limit.
local function find_or_create(self, from, recv_at)
  local existing = find_by_remote(self, from)
  if existing then
    existing.last_seen = recv_at
    return existing, false
  end
  if self.count >= self.max_sessions then return nil, ERR_SESSION_LIMIT end
  return create_session(self, from, recv_at), true
end

function Manager:handle_join(from, packet, recv_at)
  local requested = packet.payload:byte(1)
  if requested ~= self.scenario then
    return self:reject_packet("join for another scenario", from, "got", requested, "want", self.scenario)
  end
  local joined, is_new_or_error = find_or_create(self, from, recv_at)
  if not joined then return self:reject_packet(is_new_or_error, from) end
  if is_new_or_error then self.listener:on_join(joined.id) end
  local welcome = self.welcome
  welcome.type = TYPE.WELCOME
  welcome.client_time_lo, welcome.client_time_hi = packet.client_time_lo, packet.client_time_hi
  self:send_to(joined, welcome, recv_at)
end

local function ack_event_seq(payload)
  return codec.read_u32(payload, 2)
end

-- A client ack event of a UDP session. The game never sees it.
-- The payload is the kind byte alone, or the kind byte and the seq that the server can release.
function Manager:handle_ack_event(found, packet, from)
  if not found.reliable or packet.type ~= TYPE.EVENT or packet.payload:byte(1) ~= EVENT.ACK then return false end
  local seq_bytes = #packet.payload - 1
  if seq_bytes == ACK_EVENT_SEQ_BYTES then
    found.reliable:release(ack_event_seq(packet.payload))
  elseif seq_bytes ~= 0 then
    self:reject_packet("ack event payload is not valid", from, "session", found.id, "bytes", #packet.payload)
  end
  return true
end

function Manager:handle_session_packet(from, packet, recv_at)
  local found = self.by_id[packet.session]
  if not found then
    return self:reject_packet("unknown session", from, "session", packet.session,
      "type", constants.TYPE_NAMES[packet.type])
  end
  if not is_same_remote(found.conn, from) then
    return self:reject_packet("session used from another remote", from, "session", packet.session)
  end
  found.last_seen = recv_at
  if self:handle_ack_event(found, packet, from) then return end
  self.listener:on_packet(found.id, packet, recv_at)
end

-- Read the ack fields of a packet of a reliable session. A duplicate counts as nothing: no packets_in, no error.
function Manager:is_duplicate(from, packet)
  if not self.uses_reliability or packet.type == TYPE.JOIN then return false end
  local found = self.by_id[packet.session]
  if not found or not found.reliable or not is_same_remote(found.conn, from) then return false end
  return not found.reliable:on_receive(packet)
end

-- from is a peer of the transport. data is a pointer that the caller reuses, so decode copies what it needs.
function Manager:on_packet(from, data, length, recv_at)
  local packet, err = codec.decode(data, length, self.incoming)
  if packet and self:is_duplicate(from, packet) then return end
  self.collector:add_packet_in(length)
  if not packet then return self:reject_packet(invalid_packet_reason(err), from, "bytes", length) end
  if packet.type == TYPE.JOIN then return self:handle_join(from, packet, recv_at) end
  self:handle_session_packet(from, packet, recv_at)
end

function Manager:on_close(from)
  local found = find_by_remote(self, from)
  if found and is_same_remote(found.conn, from) then self:remove(found) end
end

local function stamp_processing_time(self, packet, recv_at)
  if recv_at == 0 then
    packet.server_proc_us = 0
    return
  end
  local micros = math.floor((self.clock() - recv_at) / NANOS_PER_MICRO)
  if micros < 0 then micros = 0 end
  packet.server_proc_us = math.min(micros, constants.MAX_U32)
  self.collector:record_proc(micros)
end

-- Encode the packet, send it and count it. A resend uses it too.
function Manager:write(target, packet)
  local length, err = codec.encode(out_buffer, packet)
  local sent
  if length then sent, err = target.conn:send(ffi.string(out_buffer, length)) end
  if not sent then
    self.collector:add_error()
    self.rejected:warn("send failed", "session", target.id, "remote", remote_text(target.conn), "error", err)
    return
  end
  self.collector:add_packet_out(length)
end

local function stamp_sequence(target, packet)
  if target.reliable then
    target.reliable:stamp(packet)
    return
  end
  target.out_seq = (target.out_seq + 1) % constants.TWO_POW_32
  packet.seq = target.out_seq
  packet.ack, packet.ack_bits = 0, 0
end

-- Send a packet to one session. recv_at is the arrival time of the packet that caused it, or 0.
function Manager:send_to(target, packet, recv_at)
  packet.version = constants.VERSION
  packet.session = target.id
  stamp_sequence(target, packet)
  stamp_processing_time(self, packet, recv_at)
  self:write(target, packet)
end

-- PlayerOutput of the games.
function Manager:send(player, packet, recv_at)
  local found = self.by_id[player]
  if found then self:send_to(found, packet, recv_at) end
end

-- PlayerOutput of the games: a game dropped a packet of the player.
function Manager:reject(player, reason)
  self.collector:add_error()
  self.rejected:warn("packet rejected", "reason", reason, "session", player)
end

function Manager:remove(target)
  if self.by_id[target.id] ~= target then return end
  self.by_id[target.id] = nil
  unindex_remote(self, target)
  self.reliable_sessions[target.id] = nil
  self.count = self.count - 1
  self.collector:add_clients(-1)
  self.collector:add_disconnect()
  log.debug("session removed", "session", target.id, "remote", remote_text(target.conn))
  self.listener:on_leave(target.id)
  target.conn:close()
end

-- Remove every session that sent no packet for the idle timeout.
function Manager:remove_idle()
  local cutoff = self.clock() - IDLE_TIMEOUT_NS
  local idle = {}
  for _, candidate in pairs(self.by_id) do
    if candidate.last_seen < cutoff then idle[#idle + 1] = candidate end
  end
  for _, candidate in ipairs(idle) do self:remove(candidate) end
end

local function send_ack_event(self, target, payload)
  local packet = self.ack_event
  packet.type, packet.flags, packet.payload = TYPE.EVENT, 0, payload
  self:send_to(target, packet, 0)
end

-- Resend reliable packets, send ack events and end sessions that got no ack.
function Manager:service(target)
  local result = target.reliable:poll()
  if not result then return end
  if result.expired then
    log.warn("session ended: reliable packet not acknowledged", "session", target.id, "remote", remote_text(target.conn))
    self:remove(target)
    return
  end
  for _, packet in ipairs(result.resends) do self:write(target, packet) end
  for _, seq in ipairs(result.explicit_acks) do
    send_ack_event(self, target, ACK_EVENT_PAYLOAD .. codec.u32_bytes(seq))
  end
  if result.send_ack then send_ack_event(self, target, ACK_EVENT_PAYLOAD) end
end

-- Call it every 10 ms.
function Manager:poll_reliable()
  for _, target in pairs(self.reliable_sessions) do self:service(target) end
end

function Manager:session_count()
  return self.count
end

return session
