-- Module boundary check (AC21). It reads every .lua file in src/<module>/ and checks the require calls.
-- A module can require only the modules in its list, and only their public file (the module name).
-- The shared base (protocol.*) and libraries are free. Run: luajit boundary/check.lua
local ALLOWED_MODULES = {
  app = { "transport", "session", "matchmaking", "match", "games" },
  transport = {},
  session = { "transport" },
  matchmaking = { "session", "match" },
  match = {},
  games = { "match" },
}

local check = { ALLOWED_MODULES = ALLOWED_MODULES }

local function contains(list, wanted)
  for _, item in ipairs(list) do
    if item == wanted then return true end
  end
  return false
end

-- Returns a list of problem texts for the source of one file in `module`.
function check.violations(module, source, file_name)
  local problems = {}
  local allowed = ALLOWED_MODULES[module]
  for required in source:gmatch("require%s*%(?%s*[\"']([%w_%.]+)[\"']") do
    local target = required:match("^[^%.]+")
    local is_other_module = ALLOWED_MODULES[target] ~= nil and target ~= module
    if is_other_module and not contains(allowed, target) then
      problems[#problems + 1] = string.format("%s: module %q must not require module %q", file_name, module, target)
    elseif is_other_module and required ~= target then
      problems[#problems + 1] = string.format("%s: require %q reaches inside module %q: use %q", file_name, required, target, target)
    end
  end
  return problems
end

local function list_files(uv, directory)
  local files = {}
  local handle = assert(uv.fs_scandir(directory))
  while true do
    local name, kind = uv.fs_scandir_next(handle)
    if not name then break end
    local path = directory .. "/" .. name
    if kind == "directory" then
      for _, nested in ipairs(list_files(uv, path)) do files[#files + 1] = nested end
    elseif name:match("%.lua$") then
      files[#files + 1] = path
    end
  end
  return files
end

-- Returns all problems of the source tree in src_dir. An unknown folder is a problem too.
function check.check_tree(src_dir)
  local uv = require("luv")
  local problems = {}
  local handle = assert(uv.fs_scandir(src_dir))
  while true do
    local name, kind = uv.fs_scandir_next(handle)
    if not name then break end
    if kind == "directory" and name ~= "protocol" then
      if not ALLOWED_MODULES[name] then problems[#problems + 1] = string.format("module %q is not in the boundary table", name) end
      for _, path in ipairs(list_files(uv, src_dir .. "/" .. name)) do
        local file = assert(io.open(path, "r"))
        local source = file:read("*a")
        file:close()
        for _, problem in ipairs(check.violations(name, source, path)) do problems[#problems + 1] = problem end
      end
    end
  end
  return problems
end

if arg and arg[0] and arg[0]:match("check%.lua$") then
  local root = arg[0]:match("^(.*)/boundary/[^/]*$") or "."
  local problems = check.check_tree(root .. "/src")
  for _, problem in ipairs(problems) do io.stderr:write(problem, "\n") end
  os.exit(#problems == 0 and 0 or 1)
end

return check
