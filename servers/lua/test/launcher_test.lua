local support = require("support")
local launcher = require("app.launcher")
local log = require("protocol.log")

local tests = {}

local SCRIPT = "/app/main.lua"

local function base_config(overrides)
  local config = {
    lang = "lua", scenario = "room", udp = ":9000", ws = ":9100", metrics = "/metrics/server.jsonl",
    ["log-level"] = "info", processes = 4,
  }
  for name, value in pairs(overrides or {}) do config[name] = value end
  return config
end

function tests.plan_gives_each_worker_its_own_ports_and_metrics_file()
  local workers = assert(launcher.plan(base_config(), SCRIPT))
  support.equal(#workers, 4, "worker count")
  local last = workers[4]
  support.equal(last.index, 3, "index")
  support.equal(table.concat(last.args, " "),
    "/app/main.lua -lang lua -scenario room -udp :9003 -ws :9103 -metrics /metrics/server.jsonl.3 "
    .. "-log-level info -processes 1", "arguments of worker 3")
  support.equal(workers[1].args[9], ":9100", "worker 0 ws")
  support.equal(workers[1].health_host, "127.0.0.1", "empty host is probed on the local host")
  support.equal(workers[1].health_port, 9100, "health port")
end

function tests.plan_keeps_the_host_part()
  local workers = assert(launcher.plan(base_config({ udp = "10.0.0.5:9000", ws = "[::1]:9100", processes = 2 }), SCRIPT))
  support.equal(workers[2].args[7], "10.0.0.5:9001", "udp host kept")
  support.equal(workers[2].args[9], "[::1]:9101", "ws host kept")
  support.equal(workers[2].health_host, "::1", "ipv6 probe host")
end

function tests.plan_rejects_a_port_above_65535_and_a_bad_address()
  support.equal(launcher.plan(base_config({ ws = ":65534" }), SCRIPT), nil, "port overflow")
  support.equal(launcher.plan(base_config({ udp = "9000" }), SCRIPT), nil, "no port separator")
end

-- A fake world: spawn records workers, probe answers from a table, timers wait for the test.
local function new_world()
  local world = { spawned = {}, probes = {}, timers = {}, ready = {}, done_code = nil, killed = {} }
  world.deps = {
    spawn = function(args, on_exit)
      local index = tonumber(args[7]:match("(%d+)$")) - 9000
      local handle = { index = index, on_exit = on_exit }
      handle.kill = function(signal) world.killed[#world.killed + 1] = index .. ":" .. signal end
      world.spawned[#world.spawned + 1] = index
      world[index] = handle
      return handle
    end,
    probe = function(_, port, callback) world.probes[#world.probes + 1] = { port = port, callback = callback } end,
    after = function(milliseconds, callback)
      local timer = { milliseconds = milliseconds, callback = callback, is_cancelled = false }
      timer.cancel = function() timer.is_cancelled = true end
      world.timers[#world.timers + 1] = timer
      return timer
    end,
    on_done = function(code) world.done_code = code end,
  }
  return world
end

local function answer_probes(world, is_ready)
  local pending = world.probes
  world.probes = {}
  for _, probe in ipairs(pending) do probe.callback(is_ready) end
end

local function fire_timer(world, milliseconds)
  for _, timer in ipairs(world.timers) do
    if timer.milliseconds == milliseconds and not timer.is_cancelled then
      timer.is_cancelled = true
      timer.callback()
      return
    end
  end
  error("no timer of " .. milliseconds .. " ms")
end

local function start_launcher(world)
  local instance = launcher.new(assert(launcher.plan(base_config(), SCRIPT)), world.deps)
  instance:start()
  return instance
end

function tests.workers_start_from_the_last_and_worker_zero_starts_after_every_health_check()
  local world = new_world()
  start_launcher(world)
  support.equal(table.concat(world.spawned, ","), "3,2,1", "first three workers")
  answer_probes(world, false)
  support.equal(#world.spawned, 3, "not ready: worker 0 waits")
  fire_timer(world, 100)
  fire_timer(world, 100)
  fire_timer(world, 100)
  support.equal(#world.probes, 3, "probes repeat every 100 ms")
  answer_probes(world, true)
  support.equal(table.concat(world.spawned, ","), "3,2,1,0", "worker 0 last")
end

function tests.worker_zero_waits_for_the_slowest_worker()
  local world = new_world()
  start_launcher(world)
  world.probes[1].callback(true)
  world.probes[2].callback(true)
  support.equal(#world.spawned, 3, "two of three are ready")
  world.probes[3].callback(true)
  support.equal(world.spawned[4], 0, "worker 0 starts")
end

function tests.health_timeout_stops_the_workers_and_exits_with_one()
  local world = new_world()
  start_launcher(world)
  local lines = {}
  log.setup("lua-server", "debug", function(line) lines[#lines + 1] = line end)
  fire_timer(world, launcher.HEALTH_TIMEOUT_MS)
  log.setup("lua-server", "error")
  support.equal(#world.killed, 3, "three SIGTERM")
  for index = 1, 3 do world[index].on_exit(0, 15) end
  support.equal(world.done_code, 1, "exit code")
  support.truthy(lines[1]:find('"level":"ERROR"', 1, true), "one ERROR line")
  support.equal(#lines, 1, "line count")
end

function tests.a_worker_that_exits_makes_the_launcher_stop_the_others_and_exit_with_one()
  local world = new_world()
  start_launcher(world)
  answer_probes(world, true)
  local lines = {}
  log.setup("lua-server", "debug", function(line) lines[#lines + 1] = line end)
  world[2].on_exit(137, 0)
  log.setup("lua-server", "error")
  support.equal(#lines, 1, "one ERROR line")
  support.truthy(lines[1]:find('"worker":2', 1, true) and lines[1]:find('"exit_code":137', 1, true), "worker and code named")
  support.equal(#world.killed, 3, "the other three workers get SIGTERM")
  support.equal(world.done_code, nil, "not done before the workers exit")
  for _, index in ipairs({ 0, 1, 3 }) do world[index].on_exit(0, 15) end
  support.equal(world.done_code, 1, "exit code")
end

function tests.shutdown_signal_stops_all_workers_and_exits_with_zero()
  local world = new_world()
  local instance = start_launcher(world)
  answer_probes(world, true)
  instance:request_stop()
  support.equal(#world.killed, 4, "four SIGTERM")
  for index = 0, 3 do world[index].on_exit(0, 15) end
  support.equal(world.done_code, 0, "exit code")
end

function tests.a_worker_that_ignores_sigterm_gets_sigkill_after_five_seconds()
  local world = new_world()
  local instance = start_launcher(world)
  answer_probes(world, true)
  instance:request_stop()
  for index = 0, 2 do world[index].on_exit(0, 15) end
  fire_timer(world, 5000)
  support.equal(world.killed[#world.killed], "3:sigkill", "SIGKILL for the last worker")
  world[3].on_exit(nil, 9)
  support.equal(world.done_code, 0, "exit code")
end

function tests.a_spawn_failure_stops_the_started_workers()
  local world = new_world()
  local real_spawn = world.deps.spawn
  world.deps.spawn = function(args, on_exit)
    if #world.spawned == 1 then return nil, "no such file" end
    return real_spawn(args, on_exit)
  end
  local lines = {}
  log.setup("lua-server", "debug", function(line) lines[#lines + 1] = line end)
  start_launcher(world)
  log.setup("lua-server", "error")
  support.equal(#lines, 1, "one ERROR line")
  support.equal(#world.killed, 1, "the started worker gets SIGTERM")
  world[3].on_exit(0, 15)
  support.equal(world.done_code, 1, "exit code")
end

return tests
