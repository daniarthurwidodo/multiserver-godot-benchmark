local ffi = require("ffi")
local bit = require("bit")
local support = require("support")
local address = require("transport.address")
local base64 = require("transport.base64")
local frame = require("transport.frame")
local sha1 = require("transport.sha1")

local tests = {}

function tests.sha1_matches_known_digests()
  support.equal(sha1.hex(""), "da39a3ee5e6b4b0d3255bfef95601890afd80709", "empty")
  support.equal(sha1.hex("abc"), "a9993e364706816aba3e25717850c26c9cd0d89d", "abc")
  support.equal(sha1.hex("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"),
    "84983e441c3bd26ebaae4aa1f95129e5e54670f1", "two blocks")
  support.equal(sha1.hex(string.rep("a", 1000)), "291e9a6c66994949b57ba5e650361e98fc36b1ba", "1000 bytes")
end

function tests.base64_matches_rfc_4648_vectors()
  local cases = { [""] = "", f = "Zg==", fo = "Zm8=", foo = "Zm9v", foob = "Zm9vYg==", fooba = "Zm9vYmE=", foobar = "Zm9vYmFy" }
  for plain, encoded in pairs(cases) do support.equal(base64.encode(plain), encoded, "encode " .. plain) end
end

function tests.handshake_accept_matches_rfc_6455_example()
  local key = "dGhlIHNhbXBsZSBub25jZQ=="
  local accept = base64.encode(sha1.digest(key .. "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
  support.equal(accept, "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", "accept value")
end

function tests.address_parse_accepts_host_and_port_forms()
  local host, port = address.parse(":9000")
  support.equal(host, "0.0.0.0", "any host")
  support.equal(port, 9000, "port")
  host, port = address.parse("127.0.0.1:9001")
  support.equal(host, "127.0.0.1", "host")
  support.equal(port, 9001, "port")
  host, port = address.parse("[::1]:80")
  support.equal(host, "::1", "ipv6 host")
  support.equal(address.parse("9000"), nil, "no colon")
  support.equal(address.parse(":70000"), nil, "port too large")
end

local function mask_frame(first_byte, payload, key_bytes)
  local key = key_bytes or { 0x11, 0x22, 0x33, 0x44 }
  local length = #payload
  local header = string.char(first_byte)
  if length < 126 then
    header = header .. string.char(128 + length)
  else
    header = header .. string.char(128 + 126, math.floor(length / 256), length % 256)
  end
  local bytes = {}
  for index = 1, length do bytes[index] = string.char(bit.bxor(payload:byte(index), key[(index - 1) % 4 + 1])) end
  return header .. string.char(key[1], key[2], key[3], key[4]) .. table.concat(bytes)
end

local function new_recording_parser()
  local events = {}
  local sink = {}
  function sink:on_binary(pointer, length) events[#events + 1] = { "binary", ffi.string(pointer, length) } end
  function sink:on_text(length) events[#events + 1] = { "text", length } end
  function sink:on_ping(payload) events[#events + 1] = { "ping", payload } end
  function sink:on_close_frame(code) events[#events + 1] = { "close", code } end
  function sink:on_fail(code, reason) events[#events + 1] = { "fail", code, reason } end
  return frame.new_parser(1201, sink), events
end

function tests.parser_unmasks_binary_frames_of_every_length_class()
  for _, size in ipairs({ 0, 1, 3, 4, 5, 64, 125, 126, 1200, 1201 }) do
    local parser, events = new_recording_parser()
    local payload = string.rep("\1\2\3\4\5\6\7", 200):sub(1, size)
    support.truthy(parser:feed(mask_frame(0x82, payload)), "feed size " .. size)
    support.equal(events[1][1], "binary", "event size " .. size)
    support.equal(events[1][2], payload, "payload size " .. size)
  end
end

function tests.parser_joins_a_frame_split_across_chunks_and_reads_two_frames_in_one_chunk()
  local parser, events = new_recording_parser()
  local wire = mask_frame(0x82, "hello world") .. mask_frame(0x82, "second")
  support.truthy(parser:feed(wire:sub(1, 5)), "first chunk")
  support.equal(#events, 0, "no event yet")
  support.truthy(parser:feed(wire:sub(6)), "second chunk")
  support.equal(#events, 2, "two events")
  support.equal(events[1][2], "hello world", "first payload")
  support.equal(events[2][2], "second", "second payload")
end

function tests.parser_handles_ping_close_and_text_frames()
  local parser, events = new_recording_parser()
  support.truthy(parser:feed(mask_frame(0x89, "abc")), "ping")
  support.truthy(parser:feed(mask_frame(0x81, "text")), "text keeps the connection")
  support.truthy(parser:feed(mask_frame(0x88, "\3\232")), "close")
  support.equal(events[1][1], "ping", "ping event")
  support.equal(events[2][1], "text", "text event")
  support.equal(events[2][2], 4, "text length")
  support.equal(events[3][1], "close", "close event")
  support.equal(events[3][2], 1000, "close code")
end

function tests.parser_fails_on_rule_breaks()
  local cases = {
    { "unmasked frame", string.char(0x82, 0x01, 0x00), 1002 },
    { "reserved bit", mask_frame(0xC2, "a"), 1002 },
    { "fragment", mask_frame(0x02, "a"), 1003 },
    { "continuation", mask_frame(0x80, "a"), 1003 },
    { "unknown opcode", mask_frame(0x83, "a"), 1002 },
    { "oversize binary", mask_frame(0x82, string.rep("x", 1202)), 1009 },
    { "oversize text", mask_frame(0x81, string.rep("x", 1202)), 1009 },
    { "long control frame", mask_frame(0x89, string.rep("x", 126)), 1002 },
  }
  for _, case in ipairs(cases) do
    local parser, events = new_recording_parser()
    support.equal(parser:feed(case[2]), false, case[1] .. " result")
    support.equal(events[1][1], "fail", case[1] .. " event")
    support.equal(events[1][2], case[3], case[1] .. " close code")
  end
end

function tests.parser_fails_before_the_oversize_payload_arrives()
  local parser, events = new_recording_parser()
  support.equal(parser:feed(string.char(0x82, 0x80 + 126, 0x10, 0x00)), false, "result")
  support.equal(events[1][2], 1009, "close code")
end

function tests.encode_header_matches_rfc_6455()
  support.equal(support.bytes_to_hex(frame.encode_header(2, 5)), "8205", "short")
  support.equal(support.bytes_to_hex(frame.encode_header(2, 300)), "827e012c", "16 bit length")
  support.equal(support.bytes_to_hex(frame.encode_header(2, 70000)), "827f0000000000011170", "64 bit length")
  support.equal(support.bytes_to_hex(frame.encode_close(1009)), "880203f1", "close frame")
end

return tests
