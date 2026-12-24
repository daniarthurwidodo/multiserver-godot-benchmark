local json = require("dkjson")
local support = require("support")
local log = require("protocol.log")
local json_helpers = require("protocol.json")

local tests = {}

local function capture(level)
  local lines = {}
  assert(log.setup("lua-server", level or "debug", function(line) lines[#lines + 1] = line end))
  return lines
end

function tests.line_is_json_with_the_standard_fields()
  local lines = capture()
  log.warn("packet rejected", "reason", 'bad "quote"\n', "bytes", 12)
  local decoded = json.decode(lines[1])
  support.equal(decoded.level, "WARN", "level")
  support.equal(decoded.msg, "packet rejected", "msg")
  support.equal(decoded.service, "lua-server", "service")
  support.equal(decoded.reason, 'bad "quote"\n', "reason survives escaping")
  support.equal(decoded.bytes, 12, "bytes")
  support.truthy(decoded.time:match("^%d%d%d%d%-%d%d%-%d%dT%d%d:%d%d:%d%d"), "time format")
  log.setup("lua-server", "info")
end

function tests.level_filters_lines()
  local lines = capture("warn")
  log.info("hidden")
  log.debug("hidden")
  log.error("shown")
  support.equal(#lines, 1, "line count")
  log.setup("lua-server", "info")
end

function tests.setup_rejects_an_unknown_level()
  local ok, err = log.setup("lua-server", "loud")
  support.equal(ok, nil, "result")
  support.truthy(err:find("loud", 1, true), "error names the level")
end

function tests.quote_escapes_control_characters()
  support.equal(json_helpers.quote("a\tb\1"), '"a\\tb\\u0001"', "escaped text")
end

function tests.limiter_passes_five_lines_each_second_and_counts_the_rest()
  local lines = capture()
  local now = 0
  local limiter = log.new_limiter(function() return now end)
  for _ = 1, 8 do limiter:warn("rejected", "reason", "x") end
  support.equal(#lines, 5, "lines in the first window")
  now = 2e9
  limiter:warn("rejected", "reason", "x")
  support.equal(#lines, 6, "line in the next window")
  support.equal(json.decode(lines[6]).suppressed_since_last_log, 3, "suppressed count")
  log.setup("lua-server", "info")
end

return tests
