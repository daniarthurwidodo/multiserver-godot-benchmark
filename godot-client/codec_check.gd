extends SceneTree
# Headless check: codec against protocol/vectors/packets.json, fighting payloads, constants.json and FNV-1a.
# Usage: godot --headless --path godot-client --script res://codec_check.gd

const VECTORS_PATH := "../protocol/vectors/packets.json"
const CONSTANTS_PATH := "../protocol/constants.json"
const FNV_OF_A := 0xE40C292C
const U64_BASE := 10
const EXIT_FAILURE := 1
const TYPE_NAMES := {"join": 1, "welcome": 2, "input": 3, "snapshot": 4, "event": 5, "ping": 6, "result": 7}

var failures: Array[String] = []


func _initialize() -> void:
	var vector_count := check_vectors()
	check_constants()
	check_payloads()
	check_fnv()
	for failure in failures:
		print("FAIL: ", failure)
	print("RESULT codec ok=%s vectors=%d failures=%d" % [failures.is_empty(), vector_count, failures.size()])
	quit(0 if failures.is_empty() else EXIT_FAILURE)


func expect(is_true: bool, message: String) -> void:
	if not is_true:
		failures.append(message)


func read_json(relative_path: String) -> Variant:
	var path := ProjectSettings.globalize_path("res://").path_join(relative_path)
	return JSON.parse_string(FileAccess.get_file_as_string(path))


# A u64 above the signed range wraps to a negative int, as put_u64 and get_u64 do.
func parse_u64(text: String) -> int:
	var value := 0
	for digit in text:
		value = value * U64_BASE + int(digit)
	return value


func check_vectors() -> int:
	var vectors: Array = read_json(VECTORS_PATH)
	for vector in vectors:
		var bytes: PackedByteArray = vector.hex.hex_decode()
		var packet := ProtocolCodec.decode(bytes)
		if vector.valid:
			check_valid_vector(vector, packet, bytes)
		else:
			expect(packet.is_empty(), "%s: decode must reject (%s)" % [vector.name, vector.get("error", "")])
	return vectors.size()


func check_valid_vector(vector: Dictionary, packet: Dictionary, bytes: PackedByteArray) -> void:
	var expected: Dictionary = vector.packet
	expect(not packet.is_empty(), "%s: decode returned nothing" % vector.name)
	if packet.is_empty():
		return
	expect(packet.type == TYPE_NAMES[expected.type], "%s: type" % vector.name)
	for field in ["flags", "session", "seq", "ack", "ack_bits", "server_proc_us"]:
		expect(packet[field] == int(expected[field]), "%s: %s" % [vector.name, field])
	expect(packet.client_time == parse_u64(expected.client_time), "%s: client_time" % vector.name)
	expect(packet.payload.hex_encode() == expected.payload_hex, "%s: payload" % vector.name)
	expect(ProtocolCodec.encode_packet(packet) == bytes, "%s: encode differs" % vector.name)


func check_constants() -> void:
	var constants: Dictionary = read_json(CONSTANTS_PATH)
	expect(constants.header_bytes == ProtocolCodec.HEADER_BYTES, "header_bytes")
	expect(constants.max_packet_bytes == ProtocolCodec.MAX_PACKET_BYTES, "max_packet_bytes")
	expect(constants.tick_hz == ProtocolCodec.TICK_HZ, "tick_hz")
	expect(constants.input_redundancy_max == ProtocolCodec.INPUT_REDUNDANCY_MAX, "input_redundancy_max")
	expect(constants.checksum_interval_frames == ProtocolCodec.CHECKSUM_INTERVAL_FRAMES, "checksum_interval_frames")
	expect(constants.retransmit_ms * 1000 == Reliability.RETRANSMIT_USEC, "retransmit_ms")
	expect(constants.retransmit_attempts == Reliability.RETRANSMIT_ATTEMPTS, "retransmit_attempts")
	expect(constants.ack_delay_ms * 1000 == Reliability.ACK_DELAY_USEC, "ack_delay_ms")
	expect(int(constants.xorshift32_seed) == FightSim.XORSHIFT_SEED, "xorshift32_seed")
	expect(constants.scenarios.fighting == ProtocolCodec.SCENARIO_FIGHTING, "scenario fighting")
	expect(constants.event_kinds.match_start == ProtocolCodec.EVENT_MATCH_START, "event match_start")
	expect(constants.event_kinds.checksum == ProtocolCodec.EVENT_CHECKSUM, "event checksum")
	expect(constants.event_kinds.desync == ProtocolCodec.EVENT_DESYNC, "event desync")
	expect(constants.event_kinds.ack == ProtocolCodec.EVENT_ACK, "event ack")


func check_payloads() -> void:
	var input := ProtocolCodec.encode_input_payload(70000, [1, 2, 0xFFFF])
	expect(input.hex_encode() == "70110100" + "03" + "0100" + "0200" + "ffff", "input payload bytes " + input.hex_encode())
	var decoded := ProtocolCodec.decode_input_payload(input)
	expect(decoded.frame == 70000 and decoded.buttons == [1, 2, 0xFFFF], "input round trip")
	expect(ProtocolCodec.decode_input_payload(input.slice(0, 6)).is_empty(), "short input rejected")
	expect(ProtocolCodec.decode_input_payload(PackedByteArray([0, 0, 0, 0, 0, 0, 0])).is_empty(), "count 0 rejected")
	expect(ProtocolCodec.decode_input_payload(ProtocolCodec.encode_input_payload(9, [1, 2, 3, 4, 5])).is_empty(), "count 5 rejected")
	expect(ProtocolCodec.encode_checksum_payload(59, 0xAABBCCDD).hex_encode() == "023b000000ddccbbaa", "checksum payload")
	expect(ProtocolCodec.encode_result_payload(1, 599, 7).hex_encode() == "0157020000" + "07000000", "result payload")
	expect(ProtocolCodec.encode_ack_payload().hex_encode() == "04", "ack payload without seq")
	expect(ProtocolCodec.encode_ack_payload(300).hex_encode() == "042c010000", "ack payload with seq")
	expect(ProtocolCodec.decode_event(PackedByteArray([1, 1, 0x78, 0x56, 0x34, 0x12])) == {"kind": 1, "slot": 1, "seed": 0x12345678}, "match_start")
	expect(ProtocolCodec.decode_event(PackedByteArray([3, 59, 0, 0, 0])) == {"kind": 3, "frame": 59}, "desync")
	expect(ProtocolCodec.decode_event(PackedByteArray([4, 1, 2])).is_empty(), "ack with 2 bytes rejected")
	expect(ProtocolCodec.decode_event(PackedByteArray([4, 44, 1, 0, 0])).seq == 300, "ack with seq")
	var reply := ProtocolCodec.decode_result_reply(PackedByteArray([0, 1, 0x57, 2, 0, 0, 7, 0, 0, 0]))
	expect(reply == {"status": 0, "winner": 1, "frame": 599, "hash": 7}, "result reply")


func check_fnv() -> void:
	expect(FightSim.fnv1a("a".to_utf8_buffer()) == FNV_OF_A, "FNV-1a of 'a'")
	expect(FightSim.fnv1a(PackedByteArray()) == FightSim.FNV_OFFSET, "FNV-1a of nothing")
	var random := FightSim.XORSHIFT_SEED
	random = FightSim.next_random(random)
	expect(random == 723471715, "xorshift32 first value %d" % random)
