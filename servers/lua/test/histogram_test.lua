local json = require("dkjson")
local support = require("support")
local histogram = require("protocol.histogram")

local tests = {}

-- Pairs computed from the formula of SPEC section 4 (value, bucket index).
local KNOWN_INDEXES = {
  { 0, 0 }, { 1, 1 }, { 31, 31 }, { 32, 32 }, { 33, 33 }, { 63, 63 }, { 64, 64 }, { 65, 64 },
  { 100, 82 }, { 1000, 190 }, { 1023, 191 }, { 1024, 192 }, { 99999, 400 }, { 1048576, 512 },
  { 4294967295, 895 },
}

function tests.bucket_index_matches_the_formula()
  for _, pair in ipairs(KNOWN_INDEXES) do
    support.equal(histogram.bucket_index(pair[1]), pair[2], "index of " .. pair[1])
  end
end

function tests.bucket_lower_bound_stays_within_three_percent()
  for _, pair in ipairs(KNOWN_INDEXES) do
    local value, index = pair[1], pair[2]
    local lower = histogram.bucket_lower_bound(index)
    support.truthy(lower <= value, "lower bound above value " .. value)
    support.truthy(value - lower <= value / 32, "bucket too wide at " .. value)
  end
  support.equal(histogram.bucket_lower_bound(histogram.bucket_index(1000)), 992, "lower bound of 1000")
end

function tests.drain_writes_only_used_buckets_and_resets()
  local values = histogram.new()
  for _, value in ipairs({ 5, 5, 1000, 65 }) do values:record(value) end
  local decoded = json.decode(values:drain_json())
  support.equal(decoded.max, 1000, "max")
  support.equal(#decoded.b, 3, "bucket count")
  support.equal(decoded.b[1][1], 5, "first index")
  support.equal(decoded.b[1][2], 2, "first count")
  support.equal(decoded.b[2][1], 64, "second index")
  support.equal(decoded.b[3][1], 190, "third index")
  support.equal(values:drain_json(), nil, "second drain is empty")
end

function tests.record_clamps_values_outside_the_range()
  local values = histogram.new()
  values:record(-5)
  values:record(2 ^ 40)
  local decoded = json.decode(values:drain_json())
  support.equal(decoded.max, 4294967295, "max")
  support.equal(decoded.b[1][1], 0, "negative value goes to bucket 0")
  support.equal(decoded.b[2][1], 895, "large value goes to the last bucket")
end

return tests
