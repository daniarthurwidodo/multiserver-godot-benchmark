local json = require("dkjson")
local support = require("support")
local metrics = require("protocol.metrics")
local sampler = require("protocol.sampler")

local tests = {}

local FIELDS = {
  "ts_ms", "interval_ms", "source", "lang", "scenario", "clients", "packets_in", "packets_out", "bytes_in",
  "bytes_out", "fanout_in", "desyncs", "errors", "disconnects", "cpu_usec", "mem_bytes", "mem_source", "heap_bytes",
  "gc_count", "gc_pause_max_us", "gc_pause_total_us",
}

local function fake_sampler(source)
  return {
    sample = function()
      return { cpu_usec = 7, mem_bytes = 4096, mem_source = source or "process", heap_bytes = 100,
        gc_count = 0, gc_pause_max_us = 0, gc_pause_total_us = 0 }
    end,
  }
end

local function new_collector(clock_values)
  local index = 0
  local clock = function()
    index = index + 1
    return clock_values[index] or clock_values[#clock_values]
  end
  return metrics.new_collector({ lang = "lua", scenario = "echo" }, { clock = clock, sampler = fake_sampler() })
end

function tests.flush_returns_interval_values_and_resets_counters()
  local collector = new_collector({ 1000, 2000, 3500 })
  collector:add_clients(2)
  collector:add_packet_in(40)
  collector:add_packet_in(60)
  collector:add_packet_out(31)
  collector:add_error()
  collector:add_disconnect()
  collector:record_proc(12)
  local first = collector:flush()
  support.equal(first.interval_ms, 1000, "interval")
  support.equal(first.packets_in, 2, "packets in")
  support.equal(first.bytes_in, 100, "bytes in")
  support.equal(first.packets_out, 1, "packets out")
  support.equal(first.errors, 1, "errors")
  support.equal(first.disconnects, 1, "disconnects")
  support.equal(first.clients, 2, "clients")
  local second = collector:flush()
  support.equal(second.packets_in, 0, "counters reset")
  support.equal(second.clients, 2, "gauge stays")
  support.equal(second.proc_us_json, nil, "empty histogram is not written")
end

function tests.encoded_line_has_every_field_of_the_spec()
  local collector = new_collector({ 1700000000123, 1700000001123 })
  collector:record_proc(40)
  local decoded = json.decode(metrics.encode_line(collector:flush()))
  for _, name in ipairs(FIELDS) do support.truthy(decoded[name] ~= nil, "missing field " .. name) end
  support.equal(decoded.source, "server", "source")
  support.equal(decoded.ts_ms, 1700000001123, "ts_ms")
  support.equal(decoded.proc_us.max, 40, "proc max")
  support.equal(decoded.proc_us.b[1][1], 40, "proc bucket")
  support.equal(decoded.gc_count, 0, "gc count")
end

function tests.writer_appends_one_json_line_for_each_write()
  local path = os.tmpname()
  local writer = assert(metrics.open_writer(path))
  local collector = new_collector({ 1000, 2000, 3000 })
  assert(writer:write(collector:flush()))
  assert(writer:write(collector:flush()))
  writer:close()
  local count = 0
  for line in support.read_file(path):gmatch("[^\n]+") do
    count = count + 1
    support.truthy(json.decode(line), "line is not JSON")
  end
  support.equal(count, 2, "line count")
  os.remove(path)
end

function tests.writer_reports_a_path_that_cannot_open()
  local writer, err = metrics.open_writer("/nonexistent-folder/metrics.jsonl")
  support.equal(writer, nil, "writer")
  support.truthy(err, "error text")
end

function tests.sampler_reads_cgroup_files_when_they_exist()
  local directory = os.tmpname()
  os.remove(directory)
  assert(os.execute("mkdir " .. directory))
  local function write(name, text)
    local file = assert(io.open(directory .. "/" .. name, "w"))
    file:write(text)
    file:close()
  end
  write("cpu.stat", "usage_usec 5000\nuser_usec 3000\n")
  write("memory.current", "123456\n")
  local reader = sampler.new(directory)
  write("cpu.stat", "usage_usec 8000\nuser_usec 3000\n")
  local sample = reader:sample()
  support.equal(sample.cpu_usec, 3000, "cpu delta")
  support.equal(sample.mem_bytes, 123456, "memory")
  support.equal(sample.mem_source, "cgroup", "memory source")
  os.execute("rm " .. directory .. "/cpu.stat " .. directory .. "/memory.current && rmdir " .. directory)
end

function tests.sampler_falls_back_to_process_values()
  local sample = sampler.new("/nonexistent-cgroup"):sample()
  support.equal(sample.mem_source, "process", "memory source")
  support.truthy(sample.mem_bytes > 0, "memory")
  support.truthy(sample.heap_bytes > 0, "heap")
  support.equal(sample.gc_pause_total_us, 0, "gc pause")
end

return tests
