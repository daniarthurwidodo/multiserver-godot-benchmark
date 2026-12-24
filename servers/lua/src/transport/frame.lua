-- WebSocket frames (RFC 6455) for the server side.
-- The parser accepts only what the SPEC needs: masked binary frames, ping, pong and close.
-- A text frame is an invalid packet: the sink counts it and the connection stays open.
-- The parser fails on fragments and on frames above the payload limit.
local ffi = require("ffi")
local bit = require("bit")

local BYTES = ffi.typeof("const uint8_t*")
local WORDS = ffi.typeof("uint32_t*")

local FIN_BIT = 0x80
local MASK_BIT = 0x80
local RESERVED_BITS = 0x70
local OPCODE_BITS = 0x0F
local LENGTH_BITS = 0x7F
local LENGTH_16_MARKER = 126
local LENGTH_64_MARKER = 127
local MAX_CONTROL_PAYLOAD = 125
local MASK_KEY_BYTES = 4
local WORD_BYTES = 4
local BITS_PER_BYTE = 8
local BYTE_MASK = 0xFF
local MIN_HEADER_BYTES = 2
local LENGTH_16_HEADER_BYTES = 4
local LENGTH_64_HEADER_BYTES = 10
local TWO_POW_8, TWO_POW_16, TWO_POW_24 = 256, 65536, 16777216
local HEADER_CACHE_LIMIT = 2048
local SCRATCH_BYTES = 2048

local frame = {}

frame.OPCODE = { CONTINUATION = 0, TEXT = 1, BINARY = 2, CLOSE = 8, PING = 9, PONG = 10 }
frame.CLOSE_CODE = { NORMAL = 1000, PROTOCOL_ERROR = 1002, UNSUPPORTED_DATA = 1003, MESSAGE_TOO_BIG = 1009 }
local OPCODE = frame.OPCODE
local CLOSE_CODE = frame.CLOSE_CODE

local KNOWN_OPCODES = {
  [OPCODE.CONTINUATION] = true, [OPCODE.TEXT] = true, [OPCODE.BINARY] = true,
  [OPCODE.CLOSE] = true, [OPCODE.PING] = true, [OPCODE.PONG] = true,
}

local header_cache = {}

-- Header of an unmasked server frame with FIN set.
function frame.encode_header(opcode, length)
  local cache_key = opcode * TWO_POW_24 + length
  local cached = length < HEADER_CACHE_LIMIT and header_cache[cache_key]
  if cached then return cached end
  local first = string.char(FIN_BIT + opcode)
  local header
  if length < LENGTH_16_MARKER then
    header = first .. string.char(length)
  elseif length < TWO_POW_16 then
    header = first .. string.char(LENGTH_16_MARKER, math.floor(length / TWO_POW_8), length % TWO_POW_8)
  else
    header = first .. string.char(LENGTH_64_MARKER, 0, 0, 0, 0,
      math.floor(length / TWO_POW_24) % TWO_POW_8, math.floor(length / TWO_POW_16) % TWO_POW_8,
      math.floor(length / TWO_POW_8) % TWO_POW_8, length % TWO_POW_8)
  end
  if length < HEADER_CACHE_LIMIT then header_cache[cache_key] = header end
  return header
end

function frame.encode_control(opcode, payload)
  return frame.encode_header(opcode, #payload) .. payload
end

function frame.encode_close(code)
  return frame.encode_control(OPCODE.CLOSE, string.char(math.floor(code / TWO_POW_8), code % TWO_POW_8))
end

-- Scratch buffer for one unmasked payload. The sink must not keep it after the call.
local scratch = ffi.new("uint8_t[?]", SCRATCH_BYTES)
local scratch_words = ffi.cast(WORDS, scratch)

local function unmask(data, payload_start, length, key)
  if length == 0 then return end
  ffi.copy(scratch, ffi.cast(BYTES, data) + (payload_start - 1), length)
  local word_count = bit.rshift(length, 2)
  for index = 0, word_count - 1 do
    scratch_words[index] = bit.bxor(scratch_words[index], key)
  end
  for index = word_count * WORD_BYTES, length - 1 do
    local key_byte = bit.band(bit.rshift(key, (index % WORD_BYTES) * BITS_PER_BYTE), BYTE_MASK)
    scratch[index] = bit.bxor(scratch[index], key_byte)
  end
end

local Parser = {}
Parser.__index = Parser

-- sink methods: on_binary(pointer, length), on_text(length), on_ping(payload), on_close_frame(code), on_fail(code, reason).
function frame.new_parser(max_payload, sink)
  assert(max_payload <= SCRATCH_BYTES, "max payload does not fit the scratch buffer")
  return setmetatable({ max_payload = max_payload, sink = sink, pending = nil, failed = false }, Parser)
end

local function read_payload_length(data, position, marker)
  if marker < LENGTH_16_MARKER then return marker, MIN_HEADER_BYTES end
  if marker == LENGTH_16_MARKER then
    local high, low = data:byte(position + 2, position + 3)
    return high * TWO_POW_8 + low, LENGTH_16_HEADER_BYTES
  end
  local b = { data:byte(position + 2, position + 9) }
  if b[1] ~= 0 or b[2] ~= 0 or b[3] ~= 0 or b[4] ~= 0 then return math.huge, LENGTH_64_HEADER_BYTES end
  return b[5] * TWO_POW_24 + b[6] * TWO_POW_16 + b[7] * TWO_POW_8 + b[8], LENGTH_64_HEADER_BYTES
end

local function header_bytes_for(marker)
  if marker < LENGTH_16_MARKER then return MIN_HEADER_BYTES end
  return marker == LENGTH_16_MARKER and LENGTH_16_HEADER_BYTES or LENGTH_64_HEADER_BYTES
end

-- Returns an error code and reason when the frame header breaks a rule, else nil.
local function check_header(parser, first, length, is_masked)
  local opcode, is_final = bit.band(first, OPCODE_BITS), first >= FIN_BIT
  if bit.band(first, RESERVED_BITS) ~= 0 then return CLOSE_CODE.PROTOCOL_ERROR, "reserved bits set" end
  if not KNOWN_OPCODES[opcode] then return CLOSE_CODE.PROTOCOL_ERROR, "unknown opcode" end
  if not is_masked then return CLOSE_CODE.PROTOCOL_ERROR, "client frame is not masked" end
  if opcode >= OPCODE.CLOSE then
    if not is_final or length > MAX_CONTROL_PAYLOAD then
      return CLOSE_CODE.PROTOCOL_ERROR, "bad control frame"
    end
    return nil
  end
  if length > parser.max_payload then return CLOSE_CODE.MESSAGE_TOO_BIG, "frame above the size limit" end
  if opcode == OPCODE.CONTINUATION or not is_final then
    return CLOSE_CODE.UNSUPPORTED_DATA, "fragmented message"
  end
  return nil
end

local function dispatch(parser, opcode, length)
  local sink = parser.sink
  if opcode == OPCODE.BINARY then
    sink:on_binary(scratch, length)
  elseif opcode == OPCODE.TEXT then
    sink:on_text(length)
  elseif opcode == OPCODE.PING then
    sink:on_ping(ffi.string(scratch, length))
  elseif opcode == OPCODE.CLOSE then
    local code = length >= 2 and scratch[0] * TWO_POW_8 + scratch[1] or CLOSE_CODE.NORMAL
    sink:on_close_frame(code)
  end
end

local function fail(parser, code, reason)
  parser.failed = true
  parser.sink:on_fail(code, reason)
end

-- Parse one frame at `position`. Returns the bytes used, 0 when the frame is not complete, or nil after a failure.
local function parse_frame(parser, data, position, length)
  local available = length - position + 1
  if available < MIN_HEADER_BYTES then return 0 end
  local first, second = data:byte(position, position + 1)
  local marker = bit.band(second, LENGTH_BITS)
  local header_size = header_bytes_for(marker)
  if available < header_size then return 0 end
  local payload_length = read_payload_length(data, position, marker)
  local code, reason = check_header(parser, first, payload_length, second >= MASK_BIT)
  if code then return fail(parser, code, reason) end
  local total = header_size + MASK_KEY_BYTES + payload_length
  if available < total then return 0 end
  local key_at = position + header_size
  local b1, b2, b3, b4 = data:byte(key_at, key_at + 3)
  local key = b1 + b2 * TWO_POW_8 + b3 * TWO_POW_16 + b4 * TWO_POW_24
  unmask(data, key_at + MASK_KEY_BYTES, payload_length, key)
  dispatch(parser, bit.band(first, OPCODE_BITS), payload_length)
  return total
end

-- Stop parsing. The sink calls it when it closes the connection.
function Parser:stop()
  self.failed = true
end

-- Feed bytes from the network. Returns false after a failure: the caller must close the connection.
function Parser:feed(chunk)
  if self.failed then return false end
  local data = self.pending and (self.pending .. chunk) or chunk
  self.pending = nil
  local length, position = #data, 1
  while position <= length and not self.failed do
    local used = parse_frame(self, data, position, length)
    if not used then return false end
    if used == 0 then
      self.pending = data:sub(position)
      return true
    end
    position = position + used
  end
  return not self.failed
end

return frame
