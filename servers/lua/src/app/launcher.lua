-- Several processes (SPEC section 6). The launcher starts workers of the same program and does no network work,
-- except the /healthz poll. Worker i listens on udp + i and ws + i and writes <metrics>.<i>.
local uv = require("luv")
local log = require("protocol.log")

local HEALTH_POLL_MS = 100
local MAX_PORT = 65535
local STOP_TIMEOUT_MS = 5000
local LOCAL_HOST = "127.0.0.1"
local LOCAL_HOST_V6 = "::1"
local ANY_HOSTS = { [""] = LOCAL_HOST, ["0.0.0.0"] = LOCAL_HOST, ["::"] = LOCAL_HOST_V6 }
local WORKER_PROCESSES = "1"
local HEALTH_REQUEST = "GET /healthz HTTP/1.1\r\nHost: launcher\r\nConnection: close\r\n\r\n"
local HEALTH_OK_PREFIX = "HTTP/1.1 200"
local SHUTDOWN_SIGNALS = { "sigterm", "sigint" }
local STATE = { STARTING = "starting", RUNNING = "running", STOPPING = "stopping" }

local launcher = { HEALTH_TIMEOUT_MS = 30000 }

-- Split "host:port". The host can be empty. Returns host, port, or nil and an error text.
local function split_address(text)
  local host, port_text = text:match("^(.*):(%d+)$")
  if not host then return nil, string.format("address %q must look like host:port", text) end
  return host, tonumber(port_text)
end

local function shifted_address(text, index)
  local host, port = split_address(text)
  if not host then return nil, port end
  if port + index > MAX_PORT then
    return nil, string.format("port %d of address %q plus worker %d is above %d", port, text, index, MAX_PORT)
  end
  return string.format("%s:%d", host, port + index), host, port + index
end

local function health_host(ws_host)
  local bare = ws_host:match("^%[(.*)%]$") or ws_host
  return ANY_HOSTS[bare] or bare
end

-- Returns the list of workers (worker 0 first). Each has index, args, health_host and health_port.
-- `script` is the real path of the running program. Returns nil and an error text for a bad address.
function launcher.plan(config, script)
  local workers = {}
  for index = 0, config.processes - 1 do
    local udp, udp_err = shifted_address(config.udp, index)
    if not udp then return nil, udp_err end
    local ws, ws_host, ws_port = shifted_address(config.ws, index)
    if not ws then return nil, ws_host end
    workers[#workers + 1] = {
      index = index,
      args = {
        script, "-lang", config.lang, "-scenario", config.scenario, "-udp", udp, "-ws", ws,
        "-metrics", config.metrics .. "." .. index, "-log-level", config["log-level"],
        "-processes", WORKER_PROCESSES,
      },
      health_host = health_host(ws_host),
      health_port = ws_port,
    }
  end
  return workers
end

local Launcher = {}
Launcher.__index = Launcher

-- deps: spawn(args, on_exit) -> handle with kill(signal), or nil and an error text;
-- probe(host, port, callback(is_ready)); after(ms, fn) -> timer with cancel(); on_done(exit_code).
function launcher.new(workers, deps)
  return setmetatable({
    plan = workers, deps = deps, running = {}, ready_count = 0, state = STATE.STARTING, exit_code = 0,
  }, Launcher)
end

function Launcher:fail(message, worker, ...)
  log.error(message, "worker", worker, ...)
  self.exit_code = 1
  self:begin_stop()
end

function Launcher:spawn_worker(index)
  local handle, err = self.deps.spawn(self.plan[index + 1].args, function(code, signal)
    self:on_worker_exit(index, code, signal)
  end)
  if not handle then return self:fail("worker did not start", index, "error", err) end
  self.running[index] = handle
end

function Launcher:on_worker_exit(index, code, signal)
  self.running[index] = nil
  if self.state ~= STATE.STOPPING then
    self:fail("worker exited", index, "exit_code", code, "signal", signal)
    return
  end
  self:finish_if_all_exited()
end

function Launcher:finish_if_all_exited()
  if self.state ~= STATE.STOPPING or next(self.running) ~= nil or self.is_done then return end
  self.is_done = true
  if self.kill_timer then self.kill_timer.cancel() end
  self.deps.on_done(self.exit_code)
end

-- Send SIGTERM to every worker. A worker that is still alive after 5 s gets SIGKILL.
function Launcher:begin_stop()
  if self.state == STATE.STOPPING then return end
  self.state = STATE.STOPPING
  if self.deadline_timer then self.deadline_timer.cancel() end
  for _, handle in pairs(self.running) do handle.kill("sigterm") end
  self.kill_timer = self.deps.after(STOP_TIMEOUT_MS, function()
    for _, handle in pairs(self.running) do handle.kill("sigkill") end
  end)
  self:finish_if_all_exited()
end

function Launcher:on_worker_ready()
  self.ready_count = self.ready_count + 1
  if self.ready_count < #self.plan - 1 then return end
  self.deadline_timer.cancel()
  self.state = STATE.RUNNING
  self:spawn_worker(0)
end

function Launcher:poll_health(index)
  local worker = self.plan[index + 1]
  self.deps.probe(worker.health_host, worker.health_port, function(is_ready)
    if self.state ~= STATE.STARTING then return end
    if is_ready then return self:on_worker_ready() end
    self.deps.after(HEALTH_POLL_MS, function()
      if self.state == STATE.STARTING then self:poll_health(index) end
    end)
  end)
end

-- Start workers n-1 down to 1, wait for their /healthz, then start worker 0.
function Launcher:start()
  for index = #self.plan - 1, 1, -1 do
    self:spawn_worker(index)
    if self.state == STATE.STOPPING then return end
  end
  self.deadline_timer = self.deps.after(launcher.HEALTH_TIMEOUT_MS, function()
    if self.state == STATE.STARTING then self:fail("workers did not answer /healthz in time", 0) end
  end)
  for index = #self.plan - 1, 1, -1 do self:poll_health(index) end
end

-- A shutdown signal: stop all workers and exit 0.
function Launcher:request_stop()
  self:begin_stop()
end

local function spawn_process(args, on_exit)
  local handle, err
  handle, err = uv.spawn(uv.exepath(), { args = args, stdio = { 0, 1, 2 } }, function(code, signal)
    handle:close()
    on_exit(code, signal)
  end)
  if not handle then return nil, err end
  return { kill = function(signal) handle:kill(signal) end }
end

local function probe_health(host, port, callback)
  local tcp = uv.new_tcp()
  local is_finished = false
  local function finish(is_ready)
    if is_finished then return end
    is_finished = true
    if not tcp:is_closing() then tcp:close() end
    callback(is_ready)
  end
  local request = tcp:connect(host, port, function(connect_err)
    if connect_err then return finish(false) end
    tcp:write(HEALTH_REQUEST)
    tcp:read_start(function(read_err, chunk)
      finish(not read_err and chunk ~= nil and chunk:sub(1, #HEALTH_OK_PREFIX) == HEALTH_OK_PREFIX)
    end)
  end)
  if not request then finish(false) end
end

local function new_timer(milliseconds, callback)
  local timer = uv.new_timer()
  timer:start(milliseconds, 0, function()
    timer:close()
    callback()
  end)
  return { cancel = function() if not timer:is_closing() then timer:close() end end }
end

-- config: lang, scenario, udp, ws, metrics, log-level, processes (above 1). Returns true after a clean stop.
-- Returns nil after a failure: the launcher has logged the error.
function launcher.run(config, script)
  local workers, plan_err = launcher.plan(config, script)
  if not workers then return nil, plan_err end
  local signals, final_code = {}, 1
  local function on_done(exit_code)
    final_code = exit_code
    for _, signal in ipairs(signals) do signal:close() end
  end
  local instance = launcher.new(workers, {
    spawn = spawn_process, probe = probe_health, after = new_timer, on_done = on_done,
  })
  for _, name in ipairs(SHUTDOWN_SIGNALS) do
    local signal = uv.new_signal()
    signal:start(name, function()
      log.info("shutdown signal", "signal", name)
      instance:request_stop()
    end)
    signals[#signals + 1] = signal
  end
  log.info("launcher starting", "processes", config.processes, "udp", config.udp, "ws", config.ws, "metrics", config.metrics)
  instance:start()
  uv.run()
  return final_code == 0 or nil
end

return launcher
