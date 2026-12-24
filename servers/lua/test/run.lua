-- Test runner. Run it from the servers/lua folder: luajit test/run.lua
local root = (arg and arg[0] or ""):match("^(.*)/test/[^/]*$") or "."
package.path = table.concat({
  root .. "/src/?.lua", root .. "/src/?/init.lua", root .. "/test/?.lua", root .. "/?.lua", package.path,
}, ";")

require("protocol.log").setup("lua-server", "error")

local TEST_FILES = {
  "codec_test", "histogram_test", "metrics_test", "log_test", "transport_test",
  "session_test", "reliability_test", "session_reliable_test", "lossy_test", "fighting_test", "games_test", "app_test", "launcher_test", "boundary_test",
}

local passed, failed = 0, 0
for _, file_name in ipairs(TEST_FILES) do
  local tests = require(file_name)
  local names = {}
  for name in pairs(tests) do names[#names + 1] = name end
  table.sort(names)
  for _, name in ipairs(names) do
    local ok, err = pcall(tests[name])
    if ok then
      passed = passed + 1
    else
      failed = failed + 1
      io.stdout:write(string.format("FAIL %s.%s: %s\n", file_name, name, tostring(err)))
    end
  end
end

io.stdout:write(string.format("%d passed, %d failed\n", passed, failed))
os.exit(failed == 0 and 0 or 1)
