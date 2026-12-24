-- Public file of the transport module. It moves bytes over UDP and WebSocket. It knows nothing about sessions.
-- A handler gets on_packet(peer, pointer, length, recv_at), on_invalid(peer, reason) and on_close(peer).
-- It must not keep the pointer after the call returns.
-- A peer has kind, is_lossy (true for UDP), ip, port, send(data), close() and detach().
local uv = require("luv")

local transport = {}

-- Monotonic nanoseconds. Use it to stamp the arrival of a packet.
function transport.now()
  return uv.hrtime()
end

transport.listen_udp = require("transport.udp").listen
transport.listen_ws = require("transport.ws").listen

return transport
