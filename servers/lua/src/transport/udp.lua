-- UDP transport. One socket reads every datagram. The remote address (IP and port) names the peer.
local ffi = require("ffi")
local uv = require("luv")
local address = require("transport.address")
local log = require("protocol.log")

local BYTES = ffi.typeof("const uint8_t*")
local SOCKET_BUFFER_BYTES = 4 * 1024 * 1024
local WOULD_BLOCK = "EAGAIN"
local KIND = "udp"

local udp = {}

local Peer = {}
Peer.__index = Peer

-- Send one datagram. Returns true, or nil and an error text.
function Peer:send(data)
  local socket = self.socket
  local sent, err, name = socket:try_send(data, self.ip, self.port)
  if sent then return true end
  if name ~= WOULD_BLOCK then return nil, err end
  local request, queue_err = socket:send(data, self.ip, self.port)
  if not request then return nil, queue_err end
  return true
end

function Peer:close() end

-- A UDP peer has no connection. The server reuses one peer table for each datagram.
-- The session module calls detach to get a copy that it can keep.
function Peer:detach()
  return setmetatable({ kind = KIND, is_lossy = true, socket = self.socket, ip = self.ip, port = self.port }, Peer)
end

local Server = {}
Server.__index = Server

local function set_buffer_sizes(socket)
  socket:recv_buffer_size(SOCKET_BUFFER_BYTES)
  socket:send_buffer_size(SOCKET_BUFFER_BYTES)
  local receive_size = socket:recv_buffer_size()
  local send_size = socket:send_buffer_size()
  log.info("UDP socket buffers set", "requested_bytes", SOCKET_BUFFER_BYTES,
    "receive_bytes", receive_size, "send_bytes", send_size)
end

function Server:on_datagram(err, data, remote)
  if err then
    self.read_errors:warn("UDP read failed", "error", err)
    return
  end
  if not data or not remote then return end
  local recv_at = uv.hrtime()
  local peer = self.incoming
  peer.ip, peer.port = remote.ip, remote.port
  self.handler:on_packet(peer, ffi.cast(BYTES, data), #data, recv_at)
end

function Server:local_address()
  return self.socket:getsockname()
end

function Server:close()
  self.socket:recv_stop()
  if not self.socket:is_closing() then self.socket:close() end
end

-- Returns a server, or nil and an error text. The handler gets on_packet(peer, pointer, length, recv_at).
function udp.listen(listen_address, handler)
  local host, port = address.parse(listen_address)
  if not host then return nil, port end
  local socket = uv.new_udp()
  local bound, bind_err = socket:bind(host, port, { reuseaddr = true })
  if not bound then
    socket:close()
    return nil, string.format("bind UDP %s: %s", listen_address, bind_err)
  end
  set_buffer_sizes(socket)
  local server = setmetatable({
    socket = socket,
    handler = handler,
    incoming = setmetatable({ kind = KIND, is_lossy = true, socket = socket, ip = "", port = 0 }, Peer),
    read_errors = log.new_limiter(),
  }, Server)
  socket:recv_start(function(err, data, remote)
    local ok, failure = pcall(server.on_datagram, server, err, data, remote)
    if not ok then server.read_errors:warn("UDP handler failed", "error", failure) end
  end)
  return server
end

return udp
