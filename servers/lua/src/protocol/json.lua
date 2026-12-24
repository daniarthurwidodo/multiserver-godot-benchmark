-- The few JSON helpers that the logger and the metrics writer need.
local json = {}

local ESCAPES = { ['"'] = '\\"', ["\\"] = "\\\\", ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t" }
for code = 0, 31 do
  local char = string.char(code)
  ESCAPES[char] = ESCAPES[char] or string.format("\\u%04x", code)
end

function json.quote(text)
  return '"' .. text:gsub('[%c"\\]', ESCAPES) .. '"'
end

-- Counters and gauges are whole numbers. Write them without an exponent.
function json.integer(value)
  return string.format("%.0f", value)
end

-- Encode one Lua value: string, number, boolean or nil.
function json.scalar(value)
  local kind = type(value)
  if kind == "number" then
    if value == math.floor(value) and math.abs(value) < 2 ^ 53 then return json.integer(value) end
    return string.format("%.17g", value)
  end
  if kind == "boolean" then return tostring(value) end
  if kind == "nil" then return "null" end
  return json.quote(tostring(value))
end

return json
