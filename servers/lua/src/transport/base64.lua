-- Base64 encoder (RFC 4648). The WebSocket handshake needs only encoding.
local bit = require("bit")

local ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
local PAD = "="
local GROUP_BYTES = 3
local SIX_BITS = 63

local base64 = {}

local function encode_group(first, second, third)
  local value = first * 65536 + (second or 0) * 256 + (third or 0)
  local indexes = {
    bit.rshift(value, 18), bit.band(bit.rshift(value, 12), SIX_BITS),
    bit.band(bit.rshift(value, 6), SIX_BITS), bit.band(value, SIX_BITS),
  }
  local chars = {}
  for slot, index in ipairs(indexes) do chars[slot] = ALPHABET:sub(index + 1, index + 1) end
  if not second then chars[3] = PAD end
  if not third then chars[4] = PAD end
  return table.concat(chars)
end

function base64.encode(text)
  local groups = {}
  for offset = 1, #text, GROUP_BYTES do
    groups[#groups + 1] = encode_group(text:byte(offset, offset + GROUP_BYTES - 1))
  end
  return table.concat(groups)
end

return base64
