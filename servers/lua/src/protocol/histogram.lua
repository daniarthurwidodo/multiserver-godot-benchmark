-- Log-linear histogram of protocol/SPEC.md section 4.
local bit = require("bit")
local constants = require("protocol.constants")
local json = require("protocol.json")

local SUB_BUCKET_BITS = 5
local SUB_BUCKETS = constants.HISTOGRAM_SUB_BUCKETS
local SUB_BUCKET_MASK = SUB_BUCKETS - 1
local VALUE_BITS = 32
local BUCKET_COUNT = SUB_BUCKETS + (VALUE_BITS - SUB_BUCKET_BITS) * SUB_BUCKETS
local rshift, band = bit.rshift, bit.band

local histogram = {}
histogram.BUCKET_COUNT = BUCKET_COUNT

-- Position of the highest set bit of a value in 1 to 2^32-1.
local function highest_bit(value)
  local position = 0
  if rshift(value, 16) ~= 0 then value, position = rshift(value, 16), 16 end
  if rshift(value, 8) ~= 0 then value, position = rshift(value, 8), position + 8 end
  if rshift(value, 4) ~= 0 then value, position = rshift(value, 4), position + 4 end
  if rshift(value, 2) ~= 0 then value, position = rshift(value, 2), position + 2 end
  if rshift(value, 1) ~= 0 then position = position + 1 end
  return position
end

function histogram.bucket_index(value)
  if value < SUB_BUCKETS then return value end
  local shift = highest_bit(value) - SUB_BUCKET_BITS
  return SUB_BUCKETS + shift * SUB_BUCKETS + band(rshift(value, shift), SUB_BUCKET_MASK)
end

function histogram.bucket_lower_bound(index)
  if index < SUB_BUCKETS then return index end
  local shift = math.floor((index - SUB_BUCKETS) / SUB_BUCKETS)
  local sub = (index - SUB_BUCKETS) % SUB_BUCKETS
  return (SUB_BUCKETS + sub) * 2 ^ shift
end

local Histogram = {}
Histogram.__index = Histogram

local function zero_counts()
  local counts = {}
  for slot = 1, BUCKET_COUNT do counts[slot] = 0 end
  return counts
end

function histogram.new()
  return setmetatable({ counts = zero_counts(), max = 0, total = 0 }, Histogram)
end

-- Record a value in microseconds. A value outside 0 to 2^32-1 is clamped.
function Histogram:record(value)
  if value < 0 then value = 0 end
  if value > constants.MAX_U32 then value = constants.MAX_U32 end
  value = math.floor(value)
  local slot = histogram.bucket_index(value) + 1
  self.counts[slot] = self.counts[slot] + 1
  self.total = self.total + 1
  if value > self.max then self.max = value end
end

-- Return the JSON of the values since the last drain and clear them. Return nil when empty.
function Histogram:drain_json()
  if self.total == 0 then return nil end
  local counts, pairs_json = self.counts, {}
  for slot = 1, BUCKET_COUNT do
    local count = counts[slot]
    if count > 0 then
      pairs_json[#pairs_json + 1] = string.format("[%d,%d]", slot - 1, count)
      counts[slot] = 0
    end
  end
  local encoded = string.format('{"max":%s,"b":[%s]}', json.integer(self.max), table.concat(pairs_json, ","))
  self.max, self.total = 0, 0
  return encoded
end

return histogram
