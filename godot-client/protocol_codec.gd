class_name ProtocolCodec
# Packet codec for protocol/SPEC.md: 31-byte little-endian header + payload.
# A packet is a Dictionary with the header field names of the SPEC and `payload`.

const HEADER_BYTES := 31
const MAX_PACKET_BYTES := 1200
const PROTOCOL_VERSION := 1
const TYPE_JOIN := 1
const TYPE_WELCOME := 2
const TYPE_INPUT := 3
const TYPE_SNAPSHOT := 4
const TYPE_EVENT := 5
const TYPE_PING := 6
const TYPE_RESULT := 7
const FLAG_RELIABLE := 1
const SCENARIO_ECHO := 1
const SCENARIO_FIGHTING := 3
const EVENT_MATCH_START := 1
const EVENT_CHECKSUM := 2
const EVENT_DESYNC := 3
const EVENT_ACK := 4
const INPUT_REDUNDANCY_MAX := 4
const CHECKSUM_INTERVAL_FRAMES := 60
const TICK_HZ := 60
const U32_BYTES := 4
const U32_MASK := 0xFFFFFFFF
const INPUT_HEADER_BYTES := 5
const BUTTONS_BYTES := 2
const MATCH_START_BYTES := 6
const DESYNC_BYTES := 5
const ACK_WITH_SEQ_BYTES := 5
const ACK_HEADER_ONLY_BYTES := 1
const RESULT_REPLY_BYTES := 10
const NO_SEQ := -1


static func encode(type: int, session: int, seq: int, client_time: int, payload: PackedByteArray) -> PackedByteArray:
	return encode_packet({"type": type, "session": session, "seq": seq, "client_time": client_time, "payload": payload})


static func encode_packet(packet: Dictionary) -> PackedByteArray:
	var buffer := _new_buffer()
	buffer.put_u8(PROTOCOL_VERSION)
	buffer.put_u8(packet.type)
	buffer.put_u8(packet.get("flags", 0))
	buffer.put_u32(packet.get("session", 0))
	buffer.put_u32(packet.get("seq", 0))
	buffer.put_u32(packet.get("ack", 0))
	buffer.put_u32(packet.get("ack_bits", 0))
	buffer.put_u64(packet.get("client_time", 0))
	buffer.put_u32(packet.get("server_proc_us", 0))
	buffer.put_data(packet.get("payload", PackedByteArray()))
	return buffer.data_array


static func encode_join(client_time: int, scenario: int = SCENARIO_ECHO) -> PackedByteArray:
	return encode(TYPE_JOIN, 0, 1, client_time, PackedByteArray([scenario]))


static func encode_ping(session: int, seq: int, client_time: int, payload: PackedByteArray) -> PackedByteArray:
	return encode(TYPE_PING, session, seq, client_time, payload)


# Returns {} for a packet that the SPEC says to drop (header rules and payload size of join and welcome).
static func decode(bytes: PackedByteArray) -> Dictionary:
	if bytes.size() < HEADER_BYTES or bytes.size() > MAX_PACKET_BYTES:
		return {}
	var buffer := _new_buffer()
	buffer.data_array = bytes
	var packet := {}
	packet.version = buffer.get_u8()
	packet.type = buffer.get_u8()
	packet.flags = buffer.get_u8()
	packet.session = buffer.get_u32()
	packet.seq = buffer.get_u32()
	packet.ack = buffer.get_u32()
	packet.ack_bits = buffer.get_u32()
	packet.client_time = buffer.get_u64()
	packet.server_proc_us = buffer.get_u32()
	packet.payload = bytes.slice(HEADER_BYTES)
	return packet if _is_valid(packet) else {}


static func _is_valid(packet: Dictionary) -> bool:
	if packet.version != PROTOCOL_VERSION or packet.type < TYPE_JOIN or packet.type > TYPE_RESULT:
		return false
	if packet.flags & ~FLAG_RELIABLE != 0:
		return false
	if packet.type == TYPE_JOIN:
		return packet.payload.size() == 1
	return packet.type != TYPE_WELCOME or packet.payload.is_empty()


static func encode_input_payload(frame: int, buttons: Array) -> PackedByteArray:
	var buffer := _new_buffer()
	buffer.put_u32(frame)
	buffer.put_u8(buttons.size())
	for value in buttons:
		buffer.put_u16(value)
	return buffer.data_array


# Returns {frame, buttons} with the buttons of the frames frame-count+1 .. frame, or {} when invalid.
static func decode_input_payload(payload: PackedByteArray) -> Dictionary:
	if payload.size() < INPUT_HEADER_BYTES + BUTTONS_BYTES:
		return {}
	var count := payload[U32_BYTES]
	if count < 1 or count > INPUT_REDUNDANCY_MAX or payload.size() != INPUT_HEADER_BYTES + BUTTONS_BYTES * count:
		return {}
	var buttons: Array[int] = []
	for index in count:
		buttons.append(payload.decode_u16(INPUT_HEADER_BYTES + BUTTONS_BYTES * index))
	return {"frame": payload.decode_u32(0), "buttons": buttons}


static func encode_checksum_payload(frame: int, hash: int) -> PackedByteArray:
	var buffer := _new_buffer()
	buffer.put_u8(EVENT_CHECKSUM)
	buffer.put_u32(frame)
	buffer.put_u32(hash)
	return buffer.data_array


static func encode_ack_payload(seq: int = NO_SEQ) -> PackedByteArray:
	var buffer := _new_buffer()
	buffer.put_u8(EVENT_ACK)
	if seq != NO_SEQ:
		buffer.put_u32(seq)
	return buffer.data_array


static func encode_result_payload(winner: int, frame: int, hash: int) -> PackedByteArray:
	var buffer := _new_buffer()
	buffer.put_u8(winner)
	buffer.put_u32(frame)
	buffer.put_u32(hash)
	return buffer.data_array


# Reads a server event: match_start {kind, slot, seed}, desync {kind, frame}, ack {kind, seq}. Returns {} when invalid.
static func decode_event(payload: PackedByteArray) -> Dictionary:
	if payload.is_empty():
		return {}
	var kind := payload[0]
	if kind == EVENT_MATCH_START and payload.size() == MATCH_START_BYTES:
		return {"kind": kind, "slot": payload[1], "seed": payload.decode_u32(2)}
	if kind == EVENT_DESYNC and payload.size() == DESYNC_BYTES:
		return {"kind": kind, "frame": payload.decode_u32(1)}
	if kind == EVENT_ACK and payload.size() == ACK_HEADER_ONLY_BYTES:
		return {"kind": kind, "seq": NO_SEQ}
	if kind == EVENT_ACK and payload.size() == ACK_WITH_SEQ_BYTES:
		return {"kind": kind, "seq": payload.decode_u32(1)}
	return {}


# Reads the server reply to both results: {status, winner, frame, hash}. Status 0 = same, 1 = different.
static func decode_result_reply(payload: PackedByteArray) -> Dictionary:
	if payload.size() != RESULT_REPLY_BYTES:
		return {}
	return {"status": payload[0], "winner": payload[1], "frame": payload.decode_u32(2), "hash": payload.decode_u32(6)}


static func _new_buffer() -> StreamPeerBuffer:
	var buffer := StreamPeerBuffer.new()
	buffer.big_endian = false
	return buffer
