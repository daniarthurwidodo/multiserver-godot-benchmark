-- WebSocket transport on one TCP port. GET /ws upgrades, GET /healthz answers 200.
-- Each connection is one peer. It reads binary frames only.
local uv = require("luv")
local address = require("transport.address")
local base64 = require("transport.base64")
local frame = require("transport.frame")
local sha1 = require("transport.sha1")
local constants = require("protocol.constants")
local log = require("protocol.log")

local WS_PATH = "/ws"
local HEALTH_PATH = "/healthz"
local HANDSHAKE_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
local WS_VERSION = "13"
local KEY_TEXT_BYTES = 24
local KIND = "ws"
local LISTEN_BACKLOG = 1024
local MAX_HEADER_BYTES = 8192
local HEADER_END = "\r\n\r\n"
local MAX_FRAME_BYTES = constants.MAX_PACKET_BYTES + 1
local MAX_WRITE_QUEUE_BYTES = 4 * 1024 * 1024
local HEADER_TIMEOUT_MS = 10000
local IDLE_TIMEOUT_MS = 30000
local SWEEP_INTERVAL_MS = 1000
local NEXT_TICK_MS = 0

local STATE = { HTTP = "http", OPEN = "open", CLOSING = "closing", CLOSED = "closed" }
local OPCODE = frame.OPCODE

local HTTP_STATUS = {
  [200] = "OK", [400] = "Bad Request", [404] = "Not Found", [405] = "Method Not Allowed",
  [426] = "Upgrade Required", [431] = "Request Header Fields Too Large",
}

local ws = {}

local function http_response(status, extra_headers, body)
  return string.format("HTTP/1.1 %d %s\r\n%sContent-Length: %d\r\nConnection: close\r\n\r\n%s",
    status, HTTP_STATUS[status], extra_headers, #body, body)
end

local function parse_request(head)
  local request_line, header_text = head:match("^([^\r\n]*)\r\n(.*)$")
  if not request_line then return nil end
  local method, target = request_line:match("^(%u+) (%S+) HTTP/1%.[01]$")
  if not method then return nil end
  local headers = {}
  for name, value in header_text:gmatch("([^:\r\n]+):[ \t]*([^\r\n]-)[ \t]*\r\n") do
    headers[name:lower()] = value
  end
  return { method = method, path = target:match("^[^?]*"), headers = headers }
end

local function is_upgrade_request(headers)
  local connection = (headers["connection"] or ""):lower()
  return (headers["upgrade"] or ""):lower() == "websocket" and connection:find("upgrade", 1, true) ~= nil
end

local Conn = {}
Conn.__index = Conn

local function new_conn(server, tcp, remote)
  local conn = setmetatable({
    kind = KIND, is_lossy = false, server = server, tcp = tcp, ip = remote.ip, port = remote.port,
    state = STATE.HTTP, head = "", last_read_ms = uv.now(),
  }, Conn)
  conn.parser = frame.new_parser(MAX_FRAME_BYTES, conn)
  return conn
end

function Conn:finish_close()
  if self.state == STATE.CLOSED then return end
  self.state = STATE.CLOSED
  self.parser:stop()
  self.server.conns[self] = nil
  self.tcp:read_stop()
  if not self.tcp:is_closing() then self.tcp:close() end
end

-- Write the last bytes, then close the TCP handle. Pending writes must finish first.
function Conn:close_after(bytes)
  if self.state == STATE.CLOSED or self.state == STATE.CLOSING then return end
  local was_open = self.state == STATE.OPEN
  self.state = STATE.CLOSING
  self.parser:stop()
  if was_open then self.server.handler:on_close(self) end
  local request = bytes and self.tcp:write(bytes, function() self:finish_close() end)
  if not request then self:finish_close() end
end

-- Server side close. The session module calls it: it needs no on_close event.
function Conn:close()
  if self.state == STATE.CLOSED or self.state == STATE.CLOSING then return end
  self:finish_close()
end

function Conn:detach() return self end

-- Send one binary frame that holds a packet. Returns true, or nil and an error text.
function Conn:send(data)
  if self.state ~= STATE.OPEN or self.is_terminating then return nil, "connection is not open" end
  if self.tcp:write_queue_size() > MAX_WRITE_QUEUE_BYTES then
    self:terminate_later()
    return nil, "write queue is full"
  end
  local request, err = self.tcp:write({ frame.encode_header(OPCODE.BINARY, #data), data })
  if not request then return nil, err end
  return true
end

-- End a connection from inside a send. The game may still loop over its players, so wait for the next tick.
function Conn:terminate_later()
  if self.is_terminating then return end
  self.is_terminating = true
  local timer = uv.new_timer()
  timer:start(NEXT_TICK_MS, 0, function()
    timer:close()
    self:close_after(nil)
  end)
end

function Conn:fail_http(status, extra_headers)
  self:close_after(http_response(status, extra_headers or "", ""))
end

function Conn:answer_health()
  self:close_after(http_response(200, "Content-Type: text/plain\r\n", "ok"))
end

function Conn:upgrade(headers, rest)
  local key = headers["sec-websocket-key"]
  if not is_upgrade_request(headers) or not key or #key ~= KEY_TEXT_BYTES then return self:fail_http(400) end
  if headers["sec-websocket-version"] ~= WS_VERSION then
    return self:fail_http(426, "Sec-WebSocket-Version: " .. WS_VERSION .. "\r\n")
  end
  local accept = base64.encode(sha1.digest(key .. HANDSHAKE_GUID))
  self.state = STATE.OPEN
  self.tcp:write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
    .. "Sec-WebSocket-Accept: " .. accept .. "\r\n\r\n")
  if rest ~= "" then self:feed_frames(rest) end
end

function Conn:route(request, rest)
  if request.method ~= "GET" then return self:fail_http(405) end
  if request.path == HEALTH_PATH then return self:answer_health() end
  if request.path == WS_PATH then return self:upgrade(request.headers, rest) end
  return self:fail_http(404)
end

function Conn:read_http(chunk)
  self.head = self.head .. chunk
  local head_end = self.head:find(HEADER_END, 1, true)
  if not head_end then
    if #self.head > MAX_HEADER_BYTES then self:fail_http(431) end
    return
  end
  local request = parse_request(self.head:sub(1, head_end + 1))
  local rest = self.head:sub(head_end + #HEADER_END)
  self.head = ""
  if not request then return self:fail_http(400) end
  self:route(request, rest)
end

function Conn:feed_frames(chunk)
  self.parser:feed(chunk)
end

function Conn:on_read(err, chunk)
  if err or not chunk then return self:close_after(nil) end
  self.recv_at = uv.hrtime()
  self.last_read_ms = uv.now()
  if self.state == STATE.HTTP then return self:read_http(chunk) end
  if self.state == STATE.OPEN then self:feed_frames(chunk) end
end

-- Frame parser events.
function Conn:on_binary(pointer, length)
  self.server.handler:on_packet(self, pointer, length, self.recv_at)
end

function Conn:on_text()
  self.server.handler:on_invalid(self, "text WebSocket frame")
end

function Conn:on_ping(payload)
  self.tcp:write(frame.encode_control(OPCODE.PONG, payload))
end

function Conn:on_close_frame(code)
  self:close_after(frame.encode_close(code))
end

function Conn:on_fail(code, reason)
  self.server.handler:on_invalid(self, reason)
  self:close_after(frame.encode_close(code))
end

local Server = {}
Server.__index = Server

function Server:accept(err)
  if err then
    log.warn("TCP accept failed", "error", err)
    return
  end
  local tcp = uv.new_tcp()
  self.listener:accept(tcp)
  local remote = tcp:getpeername()
  if not remote then
    tcp:close()
    return
  end
  tcp:nodelay(true)
  local conn = new_conn(self, tcp, remote)
  self.conns[conn] = true
  tcp:read_start(function(read_err, chunk)
    local ok, failure = pcall(conn.on_read, conn, read_err, chunk)
    if not ok then
      log.error("WebSocket handler failed", "error", failure, "remote", conn.ip .. ":" .. conn.port)
      conn:close_after(nil)
    end
  end)
end

function Server:sweep_idle()
  local now = uv.now()
  for conn in pairs(self.conns) do
    local limit = conn.state == STATE.HTTP and HEADER_TIMEOUT_MS or IDLE_TIMEOUT_MS
    if now - conn.last_read_ms > limit then conn:close_after(nil) end
  end
end

function Server:local_address()
  return self.listener:getsockname()
end

function Server:close()
  self.sweeper:stop()
  self.sweeper:close()
  self.listener:close()
  for conn in pairs(self.conns) do conn:finish_close() end
end

local function start_listening(listener, handler)
  local server = setmetatable({ listener = listener, handler = handler, conns = {} }, Server)
  local started, err = listener:listen(LISTEN_BACKLOG, function(accept_err) server:accept(accept_err) end)
  if not started then return nil, err end
  server.sweeper = uv.new_timer()
  server.sweeper:start(SWEEP_INTERVAL_MS, SWEEP_INTERVAL_MS, function() server:sweep_idle() end)
  return server
end

-- Returns a server, or nil and an error text. The handler gets on_packet(peer, pointer, length, recv_at),
-- on_invalid(peer, reason) and on_close(peer).
function ws.listen(listen_address, handler)
  local host, port = address.parse(listen_address)
  if not host then return nil, port end
  local listener = uv.new_tcp()
  local bound, err = listener:bind(host, port)
  local server
  if bound then server, err = start_listening(listener, handler) end
  if server then return server end
  listener:close()
  return nil, string.format("listen TCP %s: %s", listen_address, err)
end

return ws
