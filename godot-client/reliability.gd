class_name Reliability
# Client side of the UDP reliability rules in protocol/SPEC.md ("Reliability (UDP, from M3)").
# A disabled instance (WebSocket) only counts sequence numbers.
# All times are microseconds. The caller passes the clock, so a test controls the time.

const RETRANSMIT_USEC := 100_000
const RETRANSMIT_ATTEMPTS := 20
const ACK_DELAY_USEC := 20_000
const WINDOW_BITS := 64
const ACK_BITS_WIDTH := 32
const ACK_BITS_MASK := 0xFFFFFFFF

var is_enabled: bool
var is_dead := false
var session := 0
var last_rtt_usec := 0
var _next_seq := 0
var _highest := 0
var _seen_mask := 0
var _pending: Array[Dictionary] = []
var _is_ack_owed := false
var _last_sent_usec := 0
var _explicit_acks: Array[int] = []


func _init(enabled: bool) -> void:
	is_enabled = enabled


# Gives the packet its seq and ack fields. A reliable packet stays in the resend queue until it is acked.
func stamp(packet: Dictionary, is_reliable: bool, now_usec: int) -> Dictionary:
	_next_seq += 1
	packet.seq = _next_seq
	if not is_enabled:
		return packet
	if is_reliable:
		packet.flags = ProtocolCodec.FLAG_RELIABLE
	_fill_ack(packet, now_usec)
	if is_reliable:
		_pending.append({"packet": packet, "sent_usec": now_usec, "first_usec": now_usec, "resends": 0})
	return packet


# Reads the ack fields of a packet from the other side. Returns false for a duplicate.
func on_receive(packet: Dictionary, now_usec: int) -> bool:
	if not is_enabled:
		return true
	_release(packet.ack, packet.ack_bits, now_usec)
	var is_new := _mark_seen(packet.seq)
	if packet.flags & ProtocolCodec.FLAG_RELIABLE != 0:
		_is_ack_owed = true
		if _highest - packet.seq > ACK_BITS_WIDTH:
			_explicit_acks.append(packet.seq)
	return is_new


# An ack event with a seq payload releases one seq.
func release_seq(seq: int, now_usec: int) -> void:
	_release(seq, 0, now_usec)


# Returns the packets to send now: resends, explicit acks and the plain ack event.
# Sets is_dead when a packet used all its resends.
func service(now_usec: int) -> Array[Dictionary]:
	var due: Array[Dictionary] = []
	if not is_enabled or is_dead:
		return due
	_collect_resends(now_usec, due)
	if is_dead:
		return []
	for seq in _explicit_acks:
		due.append(_event_packet(ProtocolCodec.encode_ack_payload(seq), now_usec))
	_explicit_acks.clear()
	if _is_ack_owed and now_usec - _last_sent_usec >= ACK_DELAY_USEC:
		due.append(_event_packet(ProtocolCodec.encode_ack_payload(), now_usec))
	return due


# The seq values that an ack and ack_bits pair names: the ack itself and up to 32 before it.
static func covered_seqs(ack: int, ack_bits: int) -> Array[int]:
	var seqs: Array[int] = []
	if ack == 0:
		return seqs
	seqs.append(ack)
	for index in ACK_BITS_WIDTH:
		if (ack_bits >> index) & 1 == 1 and ack - 1 - index > 0:
			seqs.append(ack - 1 - index)
	return seqs


func _event_packet(payload: PackedByteArray, now_usec: int) -> Dictionary:
	var packet := {"type": ProtocolCodec.TYPE_EVENT, "session": session, "client_time": now_usec, "payload": payload}
	return stamp(packet, false, now_usec)


func _fill_ack(packet: Dictionary, now_usec: int) -> void:
	packet.ack = _highest
	packet.ack_bits = (_seen_mask >> 1) & ACK_BITS_MASK
	_last_sent_usec = now_usec
	_is_ack_owed = false


func _collect_resends(now_usec: int, due: Array[Dictionary]) -> void:
	for entry in _pending:
		if now_usec - entry.sent_usec < RETRANSMIT_USEC:
			continue
		if entry.resends >= RETRANSMIT_ATTEMPTS:
			is_dead = true
			return
		entry.resends += 1
		entry.sent_usec = now_usec
		_fill_ack(entry.packet, now_usec)
		due.append(entry.packet)


func _release(ack: int, ack_bits: int, now_usec: int) -> void:
	var kept: Array[Dictionary] = []
	for entry in _pending:
		if not _is_covered(entry.packet.seq, ack, ack_bits):
			kept.append(entry)
		elif entry.resends == 0:
			last_rtt_usec = now_usec - entry.first_usec
	_pending = kept


func _is_covered(seq: int, ack: int, ack_bits: int) -> bool:
	if seq == ack:
		return true
	if seq > ack or ack - seq > ACK_BITS_WIDTH:
		return false
	return (ack_bits >> (ack - seq - 1)) & 1 == 1


# Records seq in the window of the last 64 seq values. Returns false when it is a duplicate.
func _mark_seen(seq: int) -> bool:
	if seq > _highest:
		var shift := seq - _highest
		_seen_mask = 0 if shift >= WINDOW_BITS else _seen_mask << shift
		_seen_mask |= 1
		_highest = seq
		return true
	var age := _highest - seq
	if age >= WINDOW_BITS or (_seen_mask >> age) & 1 == 1:
		return false
	_seen_mask |= 1 << age
	return true
