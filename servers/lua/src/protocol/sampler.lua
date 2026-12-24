-- CPU, memory and heap values for the metrics line. See protocol/SPEC.md section 6.
local uv = require("luv")

local DEFAULT_CGROUP_DIR = "/sys/fs/cgroup"
local CPU_STAT_FILE = "cpu.stat"
local MEMORY_FILE = "memory.current"
local CPU_KEY = "usage_usec"
local BYTES_PER_KB = 1024
local MICROS_PER_SECOND = 1e6

local sampler = {
  SOURCE_CGROUP = "cgroup",
  SOURCE_PROCESS = "process",
}

local Sampler = {}
Sampler.__index = Sampler

local function read_file(path)
  local file = io.open(path, "r")
  if not file then return nil end
  local content = file:read("*a")
  file:close()
  return content
end

local function read_cgroup_cpu_usec(directory)
  local content = read_file(directory .. "/" .. CPU_STAT_FILE)
  if not content then return nil end
  return tonumber(content:match("\n?" .. CPU_KEY .. " (%d+)"))
end

local function read_cgroup_memory(directory)
  local content = read_file(directory .. "/" .. MEMORY_FILE)
  return content and tonumber(content:match("^%s*(%d+)"))
end

local function read_process_cpu_usec()
  local usage = uv.getrusage()
  if not usage then return nil end
  local function micros(time) return time.sec * MICROS_PER_SECOND + time.usec end
  return micros(usage.utime) + micros(usage.stime)
end

-- cgroup_dir is the folder with the cgroup v2 files. A server in a container uses it.
function sampler.new(cgroup_dir)
  local self = setmetatable({ cgroup_dir = cgroup_dir or DEFAULT_CGROUP_DIR, last_cpu_usec = 0 }, Sampler)
  self:sample()
  return self
end

function Sampler:read_cpu_usec()
  return read_cgroup_cpu_usec(self.cgroup_dir) or read_process_cpu_usec() or 0
end

function Sampler:read_memory()
  local cgroup_bytes = read_cgroup_memory(self.cgroup_dir)
  if cgroup_bytes then return cgroup_bytes, sampler.SOURCE_CGROUP end
  return uv.resident_set_memory(), sampler.SOURCE_PROCESS
end

-- LuaJIT has no GC pause counters: the GC fields stay 0. heap_bytes counts the Lua heap only.
function Sampler:sample()
  local total_cpu = self:read_cpu_usec()
  local cpu_usec = math.max(total_cpu - self.last_cpu_usec, 0)
  self.last_cpu_usec = total_cpu
  local mem_bytes, mem_source = self:read_memory()
  return {
    cpu_usec = cpu_usec,
    mem_bytes = mem_bytes,
    mem_source = mem_source,
    heap_bytes = math.floor(collectgarbage("count") * BYTES_PER_KB),
    gc_count = 0,
    gc_pause_max_us = 0,
    gc_pause_total_us = 0,
  }
end

return sampler
