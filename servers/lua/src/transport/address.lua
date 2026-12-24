-- Parse a listen address such as ":9000", "127.0.0.1:9001" or "[::1]:9001".
local MAX_PORT = 65535
local ANY_HOST = "0.0.0.0"

local address = {}

-- Returns host and port, or nil and an error text.
function address.parse(text)
  if type(text) ~= "string" then return nil, "address must be a string" end
  local host, port_text = text:match("^%[(.*)%]:(%d+)$")
  if not host then host, port_text = text:match("^(.*):(%d+)$") end
  if not host then return nil, string.format("address %q must look like host:port", text) end
  local port = tonumber(port_text)
  if port > MAX_PORT then return nil, string.format("port %d in address %q is too large", port, text) end
  if host == "" then host = ANY_HOST end
  return host, port
end

return address
