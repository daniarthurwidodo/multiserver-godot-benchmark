class_name ProtocolCodec
# Packet codec for protocol/SPEC.md: 31-byte little-endian header + payload.

const HEADER_BYTES := 31
const PROTOCOL_VERSION := 1
const TYPE_JOIN := 1
const TYPE_WELCOME := 2
const TYPE_PING := 6
const SCENARIO_ECHO := 1
const CLIENT_TIME_OFFSET := 19


static func encode(type: int, session: int, seq: int, client_time: int, payload: PackedByteArray) -> PackedByteArray:
	var buffer := StreamPeerBuffer.new()
	buffer.big_endian = false
	buffer.put_u8(PROTOCOL_VERSION)
	buffer.put_u8(type)
	buffer.put_u8(0) # flags
	buffer.put_u32(session)
	buffer.put_u32(seq)
	buffer.put_u32(0) # ack
	buffer.put_u32(0) # ack_bits
	buffer.put_u64(client_time)
	buffer.put_u32(0) # server_proc_us
	buffer.put_data(payload)
	return buffer.data_array


static func encode_join(client_time: int) -> PackedByteArray:
	return encode(TYPE_JOIN, 0, 1, client_time, PackedByteArray([SCENARIO_ECHO]))


static func encode_ping(session: int, seq: int, client_time: int, payload: PackedByteArray) -> PackedByteArray:
	return encode(TYPE_PING, session, seq, client_time, payload)


static func decode(bytes: PackedByteArray) -> Dictionary:
	if bytes.size() < HEADER_BYTES:
		return {}
	var buffer := StreamPeerBuffer.new()
	buffer.big_endian = false
	buffer.data_array = bytes
	var packet := {}
	packet.version = buffer.get_u8()
	packet.type = buffer.get_u8()
	packet.flags = buffer.get_u8()
	packet.session = buffer.get_u32()
	packet.seq = buffer.get_u32()
	buffer.seek(CLIENT_TIME_OFFSET)
	packet.client_time = buffer.get_u64()
	packet.server_proc_us = buffer.get_u32()
	packet.payload = bytes.slice(HEADER_BYTES)
	return packet
