-- Packet codec for protocol/SPEC.md section 1.
-- A packet is a table. client_time stays two u32 halves, so no u64 is ever converted to a float.
local ffi = require("ffi")
local bit = require("bit")
local constants = require("protocol.constants")

local HEADER_BYTES = constants.HEADER_BYTES
local MAX_PACKET_BYTES = constants.MAX_PACKET_BYTES
local MAX_PAYLOAD_BYTES = constants.MAX_PAYLOAD_BYTES
local TYPE = constants.TYPE
local TYPE_NAMES = constants.TYPE_NAMES
local RESERVED_FLAGS = bit.bnot(constants.ALLOWED_FLAGS)

assert(ffi.abi("le"), "the codec reads the header with native byte order: it needs a little-endian CPU")

-- The 7 u32 fields start at byte 3, so each one has an odd offset. LuaJIT 2.1 on arm64 compiles a 32-bit load or
-- store at such an offset wrong once a loop is hot. The codec moves the 28 bytes with ffi.copy and reads and
-- writes the fields in an aligned scratch array.
local FIELDS_OFFSET = 3
local FIELD_COUNT = 7
local FIELDS_BYTES = FIELD_COUNT * 4
local BYTES = ffi.typeof("const uint8_t*")
local WRITE_BYTES = ffi.typeof("uint8_t*")
local SESSION, SEQ, ACK, ACK_BITS, CLIENT_TIME_LO, CLIENT_TIME_HI, SERVER_PROC_US = 0, 1, 2, 3, 4, 5, 6
local fields = ffi.new("uint32_t[?]", FIELD_COUNT)

local codec = {}

codec.ERR = {
  TOO_SHORT = "too_short",
  TOO_LARGE = "too_large",
  VERSION = "version",
  TYPE = "type",
  FLAGS = "flags",
  PAYLOAD = "payload",
}

codec.ERROR_TEXT = {
  too_short = "packet shorter than header",
  too_large = "packet larger than maximum",
  version = "wrong protocol version",
  type = "unknown message type",
  flags = "reserved flag bit set",
  payload = "payload does not fit message type",
}

local ERR = codec.ERR

function codec.new_packet()
  return {
    version = constants.VERSION, type = 0, flags = 0, session = 0, seq = 0, ack = 0, ack_bits = 0,
    client_time_lo = 0, client_time_hi = 0, server_proc_us = 0, payload = "",
  }
end

local function validate_fields(version, message_type, flags, payload_length)
  if version ~= constants.VERSION then return ERR.VERSION end
  if not TYPE_NAMES[message_type] then return ERR.TYPE end
  if bit.band(flags, RESERVED_FLAGS) ~= 0 then return ERR.FLAGS end
  if payload_length > MAX_PAYLOAD_BYTES then return ERR.TOO_LARGE end
  if message_type == TYPE.JOIN and payload_length ~= constants.JOIN_PAYLOAD_BYTES then return ERR.PAYLOAD end
  if message_type == TYPE.WELCOME and payload_length ~= constants.WELCOME_PAYLOAD_BYTES then return ERR.PAYLOAD end
  return nil
end

-- Decode `length` bytes at the pointer `data` into `packet` (a table from new_packet).
-- Returns packet, or nil and an error code. The payload is a copy: the caller may reuse `data`.
function codec.decode(data, length, packet)
  if length < HEADER_BYTES then return nil, ERR.TOO_SHORT end
  if length > MAX_PACKET_BYTES then return nil, ERR.TOO_LARGE end
  local bytes = ffi.cast(BYTES, data)
  local payload_length = length - HEADER_BYTES
  local err = validate_fields(bytes[0], bytes[1], bytes[2], payload_length)
  if err then return nil, err end
  packet.version, packet.type, packet.flags = bytes[0], bytes[1], bytes[2]
  ffi.copy(fields, bytes + FIELDS_OFFSET, FIELDS_BYTES)
  packet.session = fields[SESSION]
  packet.seq = fields[SEQ]
  packet.ack = fields[ACK]
  packet.ack_bits = fields[ACK_BITS]
  packet.client_time_lo = fields[CLIENT_TIME_LO]
  packet.client_time_hi = fields[CLIENT_TIME_HI]
  packet.server_proc_us = fields[SERVER_PROC_US]
  packet.payload = payload_length == 0 and "" or ffi.string(data + HEADER_BYTES, payload_length)
  return packet
end

-- Read a little-endian u32 from a string. offset starts at 1. The caller checks the length.
function codec.read_u32(text, offset)
  local first, second, third, fourth = text:byte(offset, offset + 3)
  return first + second * 256 + third * 65536 + fourth * 16777216
end

-- The 4 bytes of a u32 in little-endian order. The value is in 0 to 2^32-1.
function codec.u32_bytes(value)
  return string.char(value % 256, math.floor(value / 256) % 256,
    math.floor(value / 65536) % 256, math.floor(value / 16777216) % 256)
end

function codec.decode_string(text, packet)
  return codec.decode(ffi.cast(BYTES, text), #text, packet or codec.new_packet())
end

-- Write the packet into `buffer` (a uint8_t pointer with room for 1,200 bytes).
-- Returns the number of bytes written, or nil and an error code.
function codec.encode(buffer, packet)
  local payload = packet.payload
  local payload_length = #payload
  local err = validate_fields(packet.version, packet.type, packet.flags, payload_length)
  if err then return nil, err end
  local bytes = ffi.cast(WRITE_BYTES, buffer)
  bytes[0], bytes[1], bytes[2] = packet.version, packet.type, packet.flags
  fields[SESSION] = packet.session
  fields[SEQ] = packet.seq
  fields[ACK] = packet.ack
  fields[ACK_BITS] = packet.ack_bits
  fields[CLIENT_TIME_LO] = packet.client_time_lo
  fields[CLIENT_TIME_HI] = packet.client_time_hi
  fields[SERVER_PROC_US] = packet.server_proc_us
  ffi.copy(bytes + FIELDS_OFFSET, fields, FIELDS_BYTES)
  if payload_length > 0 then ffi.copy(buffer + HEADER_BYTES, payload, payload_length) end
  return HEADER_BYTES + payload_length
end

return codec
