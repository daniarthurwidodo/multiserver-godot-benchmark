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

function tests.processes_flag_accepts_one_to_sixty_four()
  support.equal(flags.parse({}).processes, 1, "default")
  support.equal(flags.parse({ "-processes", "4" }).processes, 4, "four")
  support.equal(flags.parse({ "-processes=64" }).processes, 64, "upper limit")
end

function tests.processes_flag_rejects_everything_else()
  for _, text in ipairs({ "0", "65", "-1", "2.5", "abc", "", "1e1", "04x" }) do
    local config, err = flags.parse({ "-processes", text })
    support.equal(config, nil, "result for " .. text)
    support.truthy(err:find("processes", 1, true), "error names the flag for " .. text)
  end
end

return tests
