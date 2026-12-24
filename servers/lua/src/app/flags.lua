-- Command line flags in the single-dash style of the Go server: -name value, -name=value, --name value.
local flags = {}

flags.DEFAULTS = {
  lang = "lua",
  scenario = "echo",
  udp = ":9000",
  ws = ":9001",
  metrics = "server-metrics.jsonl",
  ["log-level"] = "info",
}

-- Returns a table with every flag, or nil and an error text.
function flags.parse(args)
  local config = {}
  for name, value in pairs(flags.DEFAULTS) do config[name] = value end
  local index = 1
  while index <= #args do
    local name, inline_value = args[index]:match("^%-%-?([%w%-]+)=(.*)$")
    if not name then name = args[index]:match("^%-%-?([%w%-]+)$") end
    if not name then return nil, string.format("unexpected argument %q", args[index]) end
    if flags.DEFAULTS[name] == nil then return nil, string.format("unknown flag -%s", name) end
    if inline_value then
      config[name] = inline_value
    else
      index = index + 1
      if args[index] == nil then return nil, string.format("flag -%s needs a value", name) end
      config[name] = args[index]
    end
    index = index + 1
  end
  return config
end

return flags
