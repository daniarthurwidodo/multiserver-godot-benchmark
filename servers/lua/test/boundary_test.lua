local support = require("support")
local check = require("boundary.check")

local tests = {}

function tests.source_tree_follows_the_module_rules()
  local problems = check.check_tree(support.root .. "/src")
  support.equal(#problems, 0, "problems: " .. table.concat(problems, "; "))
end

function tests.a_forbidden_require_fails_the_check()
  local problems = check.violations("games", 'local session = require("session")', "games/bad.lua")
  support.equal(#problems, 1, "problem count")
  problems = check.violations("match", "local t = require 'transport'", "match/bad.lua")
  support.equal(#problems, 1, "single quote form")
  problems = check.violations("transport", 'require("matchmaking")', "transport/bad.lua")
  support.equal(#problems, 1, "transport uses no module")
end

function tests.a_require_inside_another_module_fails_the_check()
  local problems = check.violations("session", 'local ws = require("transport.ws")', "session/bad.lua")
  support.equal(#problems, 1, "problem count")
end

function tests.allowed_requires_pass()
  support.equal(#check.violations("session", 'require("transport")\nrequire("protocol.codec")\nrequire("ffi")', "x"), 0, "session")
  support.equal(#check.violations("transport", 'require("transport.ws")', "x"), 0, "own submodule")
  support.equal(#check.violations("app", 'require("games") require("match")', "x"), 0, "app uses all")
  support.equal(#check.violations("matchmaking", 'require("session") require("match")', "x"), 0, "matchmaking")
end

return tests
