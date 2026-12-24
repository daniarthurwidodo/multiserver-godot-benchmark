-- SHA-1 (RFC 3174) with LuaJIT bit operations. The WebSocket handshake needs it.
-- bit.* returns signed 32-bit values. bit.tobit wraps every sum to 32 bits.
local bit = require("bit")

local band, bor, bxor, bnot, rol, tobit = bit.band, bit.bor, bit.bxor, bit.bnot, bit.rol, bit.tobit

local BLOCK_BYTES = 64
local LENGTH_BYTES = 8
local ROUND_COUNT = 80
local BITS_PER_BYTE = 8
local INITIAL = { 0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476, 0xC3D2E1F0 }
local ROUND_CONSTANTS = { 0x5A827999, 0x6ED9EBA1, 0x8F1BBCDC, 0xCA62C1D6 }
local ROUNDS_PER_CONSTANT = 20

local sha1 = {}

local function pad(message)
  local zero_count = (BLOCK_BYTES - (#message + 1 + LENGTH_BYTES) % BLOCK_BYTES) % BLOCK_BYTES
  local bit_length = #message * BITS_PER_BYTE
  local high, low = math.floor(bit_length / 2 ^ 32), bit_length % 2 ^ 32
  local function word_bytes(value)
    return string.char(
      math.floor(value / 2 ^ 24) % 256, math.floor(value / 2 ^ 16) % 256, math.floor(value / 2 ^ 8) % 256, value % 256)
  end
  return message .. "\128" .. string.rep("\0", zero_count) .. word_bytes(high) .. word_bytes(low)
end

local function round_function(round, b, c, d)
  if round < 20 then return bor(band(b, c), band(bnot(b), d)) end
  if round < 40 or round >= 60 then return bxor(b, bxor(c, d)) end
  return bor(band(b, c), bor(band(b, d), band(c, d)))
end

local function expand_block(message, offset)
  local words = {}
  for index = 0, 15 do
    local first, second, third, fourth = message:byte(offset + index * 4 + 1, offset + index * 4 + 4)
    words[index] = tobit(first * 2 ^ 24 + second * 2 ^ 16 + third * 2 ^ 8 + fourth)
  end
  for index = 16, ROUND_COUNT - 1 do
    words[index] = rol(bxor(words[index - 3], words[index - 8], words[index - 14], words[index - 16]), 1)
  end
  return words
end

local function process_block(state, words)
  local a, b, c, d, e = state[1], state[2], state[3], state[4], state[5]
  for round = 0, ROUND_COUNT - 1 do
    local constant = ROUND_CONSTANTS[math.floor(round / ROUNDS_PER_CONSTANT) + 1]
    local temp = tobit(rol(a, 5) + round_function(round, b, c, d) + e + constant + words[round])
    a, b, c, d, e = temp, a, rol(b, 30), c, d
  end
  state[1], state[2], state[3] = tobit(state[1] + a), tobit(state[2] + b), tobit(state[3] + c)
  state[4], state[5] = tobit(state[4] + d), tobit(state[5] + e)
end

-- Returns the 20-byte digest as a binary string.
function sha1.digest(message)
  local padded = pad(message)
  local state = { tobit(INITIAL[1]), tobit(INITIAL[2]), tobit(INITIAL[3]), tobit(INITIAL[4]), tobit(INITIAL[5]) }
  for offset = 0, #padded - 1, BLOCK_BYTES do
    process_block(state, expand_block(padded, offset))
  end
  local bytes = {}
  for _, word in ipairs(state) do
    bytes[#bytes + 1] = string.char(
      band(bit.rshift(word, 24), 0xFF), band(bit.rshift(word, 16), 0xFF), band(bit.rshift(word, 8), 0xFF), band(word, 0xFF))
  end
  return table.concat(bytes)
end

function sha1.hex(message)
  return (sha1.digest(message):gsub(".", function(char) return string.format("%02x", char:byte()) end))
end

return sha1
