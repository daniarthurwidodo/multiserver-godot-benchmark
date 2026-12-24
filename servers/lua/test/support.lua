-- Helpers for the unit tests.
local support = {}

support.root = (arg and arg[0] or ""):match("^(.*)/test/[^/]*$") or "."
support.protocol_dir = os.getenv("MPBENCH_PROTOCOL_DIR") or (support.root .. "/../../protocol")

function support.read_file(path)
  local file = assert(io.open(path, "r"))
  local content = file:read("*a")
  file:close()
  return content
end

function support.equal(actual, expected, message)
  if actual ~= expected then
    error(string.format("%s: got %s, want %s", message or "values differ", tostring(actual), tostring(expected)), 2)
  end
end

function support.truthy(value, message)
  if not value then error(message or "value is false", 2) end
end

function support.hex_to_bytes(hex)
  return (hex:gsub("%x%x", function(pair) return string.char(tonumber(pair, 16)) end))
end

function support.bytes_to_hex(bytes)
  return (bytes:gsub(".", function(char) return string.format("%02x", char:byte()) end))
end

-- A fake peer of the transport. It keeps what the server sends.
function support.new_peer(kind, ip, port)
  kind = kind or "udp"
  local peer = { kind = kind, is_lossy = kind == "udp", ip = ip or "10.0.0.1", port = port or 5000, sent = {}, is_closed = false }
  function peer:send(data)
    self.sent[#self.sent + 1] = data
    return true
  end
  function peer:close() self.is_closed = true end
  function peer:detach() return self end
  return peer
end

-- A fake collector. It counts what the modules report.
function support.new_collector()
  local collector = { desyncs = 0, errors = 0, disconnects = 0, clients = 0, packets_in = 0, packets_out = 0, procs = {} }
  function collector:add_error() self.errors = self.errors + 1 end
  function collector:add_desync() self.desyncs = self.desyncs + 1 end
  function collector:add_disconnect() self.disconnects = self.disconnects + 1 end
  function collector:add_clients(delta) self.clients = self.clients + delta end
  function collector:add_packet_in() self.packets_in = self.packets_in + 1 end
  function collector:add_packet_out() self.packets_out = self.packets_out + 1 end
  function collector:record_proc(micros) self.procs[#self.procs + 1] = micros end
  return collector
end

return support
