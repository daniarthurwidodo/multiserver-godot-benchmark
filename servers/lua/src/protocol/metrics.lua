-- Metrics collector and line writer for protocol/SPEC.md section 4.
local uv = require("luv")
local histogram = require("protocol.histogram")
local json = require("protocol.json")
local sampler = require("protocol.sampler")

local SOURCE_SERVER = "server"
local MS_PER_SECOND = 1000
local US_PER_MS = 1000

local metrics = { SOURCE_SERVER = SOURCE_SERVER }

local Collector = {}
Collector.__index = Collector

local function now_ms()
  local seconds, micros = uv.gettimeofday()
  return seconds * MS_PER_SECOND + math.floor(micros / US_PER_MS)
end

-- labels: lang, scenario. deps (optional): clock (returns Unix ms), sampler (returns a table like Sampler:sample).
function metrics.new_collector(labels, deps)
  deps = deps or {}
  local collector = setmetatable({
    labels = labels,
    clock = deps.clock or now_ms,
    sampler = deps.sampler or sampler.new(),
    clients = 0, packets_in = 0, packets_out = 0, bytes_in = 0, bytes_out = 0,
    desyncs = 0, errors = 0, disconnects = 0,
    proc = histogram.new(),
  }, Collector)
  collector.last_flush_ms = collector.clock()
  return collector
end

function Collector:add_packet_in(byte_count)
  self.packets_in = self.packets_in + 1
  self.bytes_in = self.bytes_in + byte_count
end

function Collector:add_packet_out(byte_count)
  self.packets_out = self.packets_out + 1
  self.bytes_out = self.bytes_out + byte_count
end

function Collector:add_clients(delta) self.clients = self.clients + delta end
function Collector:add_desync() self.desyncs = self.desyncs + 1 end
function Collector:add_error() self.errors = self.errors + 1 end
function Collector:add_disconnect() self.disconnects = self.disconnects + 1 end
function Collector:record_proc(micros) self.proc:record(micros) end

-- Return the values since the previous flush as a table, and reset the counters.
function Collector:flush()
  local now = self.clock()
  local sample = self.sampler:sample()
  local line = {
    ts_ms = now,
    interval_ms = now - self.last_flush_ms,
    source = SOURCE_SERVER,
    lang = self.labels.lang,
    scenario = self.labels.scenario,
    clients = self.clients,
    packets_in = self.packets_in, packets_out = self.packets_out,
    bytes_in = self.bytes_in, bytes_out = self.bytes_out,
    fanout_in = 0,
    desyncs = self.desyncs,
    errors = self.errors,
    disconnects = self.disconnects,
    cpu_usec = sample.cpu_usec,
    mem_bytes = sample.mem_bytes,
    mem_source = sample.mem_source,
    heap_bytes = sample.heap_bytes,
    gc_count = sample.gc_count,
    gc_pause_max_us = sample.gc_pause_max_us,
    gc_pause_total_us = sample.gc_pause_total_us,
    proc_us_json = self.proc:drain_json(),
  }
  self.last_flush_ms = now
  self.packets_in, self.packets_out, self.bytes_in, self.bytes_out = 0, 0, 0, 0
  self.desyncs, self.errors, self.disconnects = 0, 0, 0
  return line
end

local INTEGER_FIELDS = {
  "ts_ms", "interval_ms",
}
local COUNTER_FIELDS = {
  "clients", "packets_in", "packets_out", "bytes_in", "bytes_out", "fanout_in", "desyncs", "errors", "disconnects",
  "cpu_usec", "mem_bytes",
}
local RUNTIME_FIELDS = { "heap_bytes", "gc_count", "gc_pause_max_us", "gc_pause_total_us" }

local function append_integers(parts, line, names)
  for _, name in ipairs(names) do
    parts[#parts + 1] = string.format('"%s":%s', name, json.integer(line[name]))
  end
end

-- Encode a flushed line as one JSON object, with the field order of the Go server.
function metrics.encode_line(line)
  local parts = {}
  append_integers(parts, line, INTEGER_FIELDS)
  parts[#parts + 1] = '"source":' .. json.quote(line.source)
  parts[#parts + 1] = '"lang":' .. json.quote(line.lang)
  parts[#parts + 1] = '"scenario":' .. json.quote(line.scenario)
  append_integers(parts, line, COUNTER_FIELDS)
  parts[#parts + 1] = '"mem_source":' .. json.quote(line.mem_source)
  append_integers(parts, line, RUNTIME_FIELDS)
  if line.proc_us_json then parts[#parts + 1] = '"proc_us":' .. line.proc_us_json end
  return "{" .. table.concat(parts, ",") .. "}"
end

local Writer = {}
Writer.__index = Writer

-- Returns a writer, or nil and an error text.
function metrics.open_writer(path)
  local file, err = io.open(path, "a")
  if not file then return nil, err end
  return setmetatable({ file = file }, Writer)
end

function Writer:write(line)
  local ok, err = self.file:write(metrics.encode_line(line), "\n")
  if not ok then return nil, err end
  return self.file:flush()
end

function Writer:close()
  return self.file:close()
end

return metrics
