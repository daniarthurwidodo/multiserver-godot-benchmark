local json = require("dkjson")
local support = require("support")
local codec = require("protocol.codec")
local constants = require("protocol.constants")
local ffi = require("ffi")

local tests = {}

local function load_json(name)
  local decoded, _, err = json.decode(support.read_file(support.protocol_dir .. "/" .. name))
  assert(decoded, err)
  return decoded
end

-- Convert a decimal u64 text to two u32 halves with 16-bit limbs. No float ever holds the u64.
local function u64_halves(text)
  local limbs = { 0, 0, 0, 0 }
  for digit in text:gmatch("%d") do
    local carry = tonumber(digit)
    for index = 1, 4 do
      local value = limbs[index] * 10 + carry
      limbs[index], carry = value % 65536, math.floor(value / 65536)
    end
  end
  return limbs[1] + limbs[2] * 65536, limbs[3] + limbs[4] * 65536
end

local PACKET_FIELDS = { "version", "flags", "session", "seq", "ack", "ack_bits", "server_proc_us" }

local function expected_packet(vector_packet)
  local packet = codec.new_packet()
  for _, name in ipairs(PACKET_FIELDS) do
    packet[name] = vector_packet[name]
  end
  packet.type = constants.TYPE[vector_packet.type:upper()]
  packet.client_time_lo, packet.client_time_hi = u64_halves(vector_packet.client_time)
  packet.payload = support.hex_to_bytes(vector_packet.payload_hex)
  return packet
end

function tests.vectors_decode_and_encode_every_valid_packet()
  local vectors = load_json("vectors/packets.json")
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  local valid_count = 0
  for _, vector in ipairs(vectors) do
    if vector.valid then
      valid_count = valid_count + 1
      local wire = support.hex_to_bytes(vector.hex)
      local decoded, err = codec.decode_string(wire)
      support.truthy(decoded, vector.name .. " does not decode: " .. tostring(err))
      local want = expected_packet(vector.packet)
      for _, field in ipairs({ "version", "flags", "session", "seq", "ack", "ack_bits",
        "client_time_lo", "client_time_hi", "server_proc_us", "payload" }) do
        support.equal(decoded[field], want[field], vector.name .. " field " .. field)
      end
      local length = assert(codec.encode(buffer, want))
      support.equal(support.bytes_to_hex(ffi.string(buffer, length)), vector.hex, vector.name .. " encoded")
    end
  end
  support.truthy(valid_count >= 9, "too few valid vectors")
end

function tests.vectors_reject_every_invalid_packet_with_the_named_error()
  local vectors = load_json("vectors/packets.json")
  local invalid_count = 0
  for _, vector in ipairs(vectors) do
    if not vector.valid then
      invalid_count = invalid_count + 1
      local decoded, err = codec.decode_string(support.hex_to_bytes(vector.hex))
      support.equal(decoded, nil, vector.name .. " must not decode")
      support.equal(err, vector.error, vector.name .. " error")
    end
  end
  support.truthy(invalid_count >= 10, "too few invalid vectors")
end

function tests.large_client_time_keeps_every_bit()
  local lo, hi = u64_halves("18446744073709551615")
  support.equal(lo, 4294967295, "low half")
  support.equal(hi, 4294967295, "high half")
  local packet = codec.new_packet()
  packet.type = constants.TYPE.PING
  packet.client_time_lo, packet.client_time_hi = u64_halves("9007199254740993")
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  local length = assert(codec.encode(buffer, packet))
  local decoded = assert(codec.decode(buffer, length, codec.new_packet()))
  support.equal(decoded.client_time_lo, 1, "low half of 2^53+1")
  support.equal(decoded.client_time_hi, 2097152, "high half of 2^53+1")
end

-- Regression: LuaJIT 2.1 on arm64 wrote the u32 fields of a packed struct at the wrong offset once the loop was hot.
function tests.hot_loop_keeps_every_field_exact()
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES)
  local packet, decoded = codec.new_packet(), codec.new_packet()
  packet.type = constants.TYPE.PING
  for index = 1, 20000 do
    packet.session, packet.seq = index % 7 + 1, index
    packet.ack, packet.ack_bits = (index * 3) % 4294967296, (index * 977) % 4294967296
    packet.client_time_lo, packet.client_time_hi = index % 100, 4294967295 - index
    packet.payload = string.char(index % 256)
    local length = assert(codec.encode(buffer, packet))
    assert(codec.decode(buffer, length, decoded))
    for _, field in ipairs({ "session", "seq", "ack", "ack_bits", "client_time_lo", "client_time_hi", "payload" }) do
      if decoded[field] ~= packet[field] then error("field " .. field .. " is wrong at round " .. index) end
    end
  end
end

function tests.encode_rejects_a_payload_that_does_not_fit()
  local packet = codec.new_packet()
  packet.type = constants.TYPE.PING
  packet.payload = string.rep("x", constants.MAX_PAYLOAD_BYTES + 1)
  local buffer = ffi.new("uint8_t[?]", constants.MAX_PACKET_BYTES + 100)
  local length, err = codec.encode(buffer, packet)
  support.equal(length, nil, "length")
  support.equal(err, codec.ERR.TOO_LARGE, "error")
end

function tests.constants_match_constants_json()
  local file = load_json("constants.json")
  support.equal(constants.VERSION, file.protocol_version, "version")
  support.equal(constants.HEADER_BYTES, file.header_bytes, "header bytes")
  support.equal(constants.MAX_PACKET_BYTES, file.max_packet_bytes, "max packet bytes")
  support.equal(constants.MAX_PAYLOAD_BYTES, file.max_packet_bytes - file.header_bytes, "max payload bytes")
  support.equal(constants.JOIN_PAYLOAD_BYTES, file.join_payload_bytes, "join payload")
  support.equal(constants.WELCOME_PAYLOAD_BYTES, file.welcome_payload_bytes, "welcome payload")
  support.equal(constants.ROOM_SIZE, file.room_size, "room size")
  support.equal(constants.ROOM_SENDER_BYTES, file.room_sender_bytes, "room sender bytes")
  support.equal(constants.HISTOGRAM_SUB_BUCKETS, file.histogram_sub_buckets, "sub buckets")
  support.equal(constants.FLAG_RELIABLE, file.flags.reliable, "reliable flag")
  support.equal(constants.FLAG_FRAGMENT, file.flags.fragment, "fragment flag")
  for name, value in pairs(file.message_types) do support.equal(constants.TYPE[name:upper()], value, "type " .. name) end
  for name, value in pairs(file.scenarios) do support.equal(constants.SCENARIO_BY_NAME[name], value, "scenario " .. name) end
end

return tests
