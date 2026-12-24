local support = require("support")
local flags = require("app.flags")

local tests = {}

function tests.flags_use_defaults()
  local config = assert(flags.parse({}))
  support.equal(config.lang, "lua", "lang")
  support.equal(config.scenario, "echo", "scenario")
  support.equal(config.udp, ":9000", "udp")
  support.equal(config.ws, ":9001", "ws")
  support.equal(config.metrics, "server-metrics.jsonl", "metrics")
  support.equal(config["log-level"], "info", "log level")
end

function tests.flags_read_single_dash_values()
  local config = assert(flags.parse({
    "-scenario", "room", "-udp", ":9000", "-ws=:9001", "-metrics", "/metrics/server.jsonl", "-log-level", "debug",
  }))
  support.equal(config.scenario, "room", "scenario")
  support.equal(config.ws, ":9001", "ws with equals sign")
  support.equal(config.metrics, "/metrics/server.jsonl", "metrics")
  support.equal(config["log-level"], "debug", "log level")
end

function tests.flags_reject_unknown_flags_and_missing_values()
  support.equal(flags.parse({ "-nope", "1" }), nil, "unknown flag")
  support.equal(flags.parse({ "-scenario" }), nil, "missing value")
  support.equal(flags.parse({ "room" }), nil, "bare argument")
end

return tests
