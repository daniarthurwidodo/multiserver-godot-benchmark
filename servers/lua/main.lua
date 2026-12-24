-- Command server: the LuaJIT benchmark server. Run it with: luajit main.lua -scenario room -udp :9000 -ws :9001
local script_dir = (arg and arg[0] or ""):match("^(.*)/[^/]*$") or "."
package.path = script_dir .. "/src/?.lua;" .. script_dir .. "/src/?/init.lua;" .. package.path

local uv = require("luv")
local app = require("app")
local flags = require("app.flags")
local log = require("protocol.log")

local SERVICE_NAME = "lua-server"
local EXIT_FAILURE = 1

local function fail(message, err, exit_code)
  log.error(message, "error", err)
  os.exit(exit_code)
end

local config, flag_err = flags.parse(arg)
if not config then
  log.setup(SERVICE_NAME, "info")
  fail("bad flag", flag_err, EXIT_FAILURE)
end

local ok, level_err = log.setup(SERVICE_NAME, config["log-level"])
if not ok then
  log.setup(SERVICE_NAME, "info")
  fail("bad flag", level_err, EXIT_FAILURE)
end

local script_path = uv.fs_realpath(arg[0]) or arg[0]
local ran, run_err = app.run(config, script_path)
if not ran and run_err then log.error("server failed", "error", run_err) end
if not ran then os.exit(EXIT_FAILURE) end
