-- JSON log lines on stderr. Fields: time, level, msg, service, then the key/value pairs of the call.
local uv = require("luv")
local json = require("protocol.json")

local LEVEL_RANK = { debug = 1, info = 2, warn = 3, error = 4 }
local LEVEL_NAME = { "DEBUG", "INFO", "WARN", "ERROR" }
local MAX_LINES_PER_WINDOW = 5
local WINDOW_NS = 1e9
local MICROS_PER_SECOND = 1e6

local log = { service = "lua-server", rank = LEVEL_RANK.info }

local function write_stderr(line)
  io.stderr:write(line)
end

log.sink = write_stderr

-- Returns true, or nil and an error text for an unknown level.
function log.setup(service, level, sink)
  local rank = LEVEL_RANK[level]
  if not rank then return nil, string.format("log level %q: use debug, info, warn or error", tostring(level)) end
  log.service, log.rank = service, rank
  log.sink = sink or write_stderr
  return true
end

local function timestamp()
  local seconds, micros = uv.gettimeofday()
  return os.date("!%Y-%m-%dT%H:%M:%S", seconds) .. string.format(".%06dZ", micros % MICROS_PER_SECOND)
end

local function emit(rank, message, ...)
  if rank < log.rank then return end
  local parts = {
    '{"time":"', timestamp(), '","level":"', LEVEL_NAME[rank], '","msg":', json.quote(message),
    ',"service":', json.quote(log.service),
  }
  for index = 1, select("#", ...), 2 do
    local key, value = select(index, ...)
    parts[#parts + 1] = "," .. json.quote(tostring(key)) .. ":" .. json.scalar(value)
  end
  parts[#parts + 1] = "}\n"
  log.sink(table.concat(parts))
end

function log.debug(message, ...) emit(LEVEL_RANK.debug, message, ...) end
function log.info(message, ...) emit(LEVEL_RANK.info, message, ...) end
function log.warn(message, ...) emit(LEVEL_RANK.warn, message, ...) end
function log.error(message, ...) emit(LEVEL_RANK.error, message, ...) end

-- A limiter lets a hot path log a repeated problem. It passes 5 lines each second.
-- The next line that passes tells how many it dropped.
local Limiter = {}
Limiter.__index = Limiter

function log.new_limiter(clock)
  return setmetatable({ clock = clock or uv.hrtime, window_start = -math.huge, used = 0, suppressed = 0 }, Limiter)
end

function Limiter:take()
  local now = self.clock()
  if now - self.window_start >= WINDOW_NS then
    self.window_start, self.used = now, 0
  end
  if self.used >= MAX_LINES_PER_WINDOW then
    self.suppressed = self.suppressed + 1
    return false
  end
  self.used = self.used + 1
  return true
end

function Limiter:warn(message, ...)
  if not self:take() then return end
  local suppressed = self.suppressed
  self.suppressed = 0
  if suppressed > 0 then
    emit(LEVEL_RANK.warn, message, "suppressed_since_last_log", suppressed, ...)
    return
  end
  emit(LEVEL_RANK.warn, message, ...)
end

return log
