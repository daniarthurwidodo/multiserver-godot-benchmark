-- Public file of the app module. It reads the configuration and connects all modules.
-- A new scenario needs one entry in SCENARIO_SETUPS and one file in games.
local uv = require("luv")
local games = require("games")
local matchmaking = require("matchmaking")
local session = require("session")
local transport = require("transport")
local constants = require("protocol.constants")
local launcher = require("app.launcher")
local log = require("protocol.log")
local metrics = require("protocol.metrics")

local SCENARIO = constants.SCENARIO
local METRICS_INTERVAL_MS = 1000
local SWEEP_INTERVAL_MS = 1000
local RELIABILITY_POLL_MS = constants.ACK_DELAY_MS / 2
local SHUTDOWN_SIGNALS = { "sigterm", "sigint" }

local app = {}

-- build(parts) makes the game of one match. parts: output, desyncs, match_id.
local SCENARIO_SETUPS = {
  [SCENARIO.ECHO] = { build = function(parts) return games.new_echo(parts.output) end, players_per_match = 1 },
  [SCENARIO.ROOM] = {
    build = function(parts) return games.new_room(parts.output) end,
    players_per_match = constants.ROOM_SIZE,
  },
  [SCENARIO.FIGHTING] = {
    build = function(parts) return games.new_fighting(parts.output, parts.desyncs, parts.match_id) end,
    players_per_match = constants.FIGHTING_PLAYERS,
  },
}

local function require_luajit()
  if not jit then return nil, "this server needs LuaJIT: the global jit is missing" end
  return jit.version
end

local function start_timer(interval_ms, callback)
  local timer = uv.new_timer()
  timer:start(interval_ms, interval_ms, callback)
  return timer
end

local function write_metrics_line(running)
  local ok, err = running.writer:write(running.collector:flush())
  if not ok then log.error("write metrics line failed", "error", err) end
end

-- Close every handle that the app made, so the event loop ends.
local function shutdown(running)
  if running.is_stopping then return end
  running.is_stopping = true
  for _, signal in ipairs(running.signals) do signal:close() end
  running.metrics_timer:close()
  running.sweep_timer:close()
  if running.reliability_timer then running.reliability_timer:close() end
  running.udp_server:close()
  running.ws_server:close()
  write_metrics_line(running)
  running.writer:close()
  log.info("server stopped")
end

local function watch_signals(running)
  running.signals = {}
  for _, name in ipairs(SHUTDOWN_SIGNALS) do
    local signal = uv.new_signal()
    signal:start(name, function()
      log.info("shutdown signal", "signal", name)
      shutdown(running)
    end)
    running.signals[#running.signals + 1] = signal
  end
end

local function listen_all(sessions, config)
  local udp_server, udp_err = transport.listen_udp(config.udp, sessions)
  if not udp_server then return nil, udp_err end
  local ws_server, ws_err = transport.listen_ws(config.ws, sessions)
  if not ws_server then
    udp_server:close()
    return nil, ws_err
  end
  return udp_server, ws_server
end

local function build_sessions(scenario, setup, collector)
  local sessions = session.new(scenario, collector)
  local match_count = 0
  local function factory()
    match_count = match_count + 1
    return setup.build({ output = sessions, desyncs = collector, match_id = match_count })
  end
  sessions:set_listener(matchmaking.new(factory, setup.players_per_match, collector))
  return sessions
end

local function start_running(sessions, collector, config)
  local udp_server, ws_server = listen_all(sessions, config)
  if not udp_server then return nil, ws_server end
  local writer, writer_err = metrics.open_writer(config.metrics)
  if not writer then
    udp_server:close()
    ws_server:close()
    return nil, "open metrics file: " .. tostring(writer_err)
  end
  local running = { collector = collector, writer = writer, udp_server = udp_server, ws_server = ws_server }
  running.metrics_timer = start_timer(METRICS_INTERVAL_MS, function() write_metrics_line(running) end)
  running.sweep_timer = start_timer(SWEEP_INTERVAL_MS, function() sessions:remove_idle() end)
  if sessions.uses_reliability then
    running.reliability_timer = start_timer(RELIABILITY_POLL_MS, function() sessions:poll_reliable() end)
  end
  watch_signals(running)
  return running
end

-- config: lang, scenario, udp, ws, metrics, log-level, processes. script_path starts the workers.
-- Returns true after a clean stop. Returns nil and an error text, or nil alone when the launcher logged the error.
function app.run(config, script_path)
  local runtime_version, runtime_err = require_luajit()
  if not runtime_version then return nil, runtime_err end
  local scenario = constants.SCENARIO_BY_NAME[config.scenario]
  local setup = scenario and SCENARIO_SETUPS[scenario]
  if not setup then
    return nil, string.format("unknown scenario %q: use echo, room or fighting", config.scenario)
  end
  if config.processes > 1 then return launcher.run(config, script_path) end
  log.info("server starting", "lang", config.lang, "scenario", config.scenario, "udp", config.udp,
    "ws", config.ws, "metrics", config.metrics, "luajit", runtime_version, "luv", uv.version_string())
  local collector = metrics.new_collector({ lang = config.lang, scenario = config.scenario })
  local running, err = start_running(build_sessions(scenario, setup, collector), collector, config)
  if not running then return nil, err end
  log.info("server ready", "scenario", config.scenario)
  uv.run()
  return true
end

return app
