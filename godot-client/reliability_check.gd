extends SceneTree
# Headless check of Reliability: a lossy fake link (seeded 5% loss each way, 5 ms delay), duplicates,
# the 5-byte explicit ack and the end of a session when the peer is silent.
# Usage: godot --headless --path godot-client --script res://reliability_check.gd

const LOSS_PERCENT := 5
const LOSS_SEED := 20260101
const DELAY_MS := 5
const RUN_MS := 20_000
const DRAIN_MS := 3_000
const INPUT_EVERY_MS := 16
const RELIABLE_EVERY_MS := 50
const USEC_PER_MS := 1000
const SESSION := 7
const EXIT_FAILURE := 1
const FAR_SEQ_GAP := 40

var failures: Array[String] = []


class Endpoint:
	var reliability := Reliability.new(true)
	var received_ids := {}
	var duplicates_dropped := 0
	var sent_reliable := 0
	var _payload_id := 0

	func _init() -> void:
		reliability.session = SESSION

	func make_reliable(now_usec: int) -> PackedByteArray:
		var payload := ProtocolCodec.encode_checksum_payload(_payload_id, 0)
		_payload_id += 1
		sent_reliable += 1
		return stamp_and_encode(ProtocolCodec.TYPE_EVENT, payload, true, now_usec)

	func stamp_and_encode(type: int, payload: PackedByteArray, is_reliable: bool, now_usec: int) -> PackedByteArray:
		var packet := {"type": type, "session": SESSION, "client_time": now_usec, "payload": payload}
		return ProtocolCodec.encode_packet(reliability.stamp(packet, is_reliable, now_usec))

	func service(now_usec: int) -> Array[PackedByteArray]:
		var wire: Array[PackedByteArray] = []
		for packet in reliability.service(now_usec):
			wire.append(ProtocolCodec.encode_packet(packet))
		return wire

	func deliver(bytes: PackedByteArray, now_usec: int) -> void:
		var packet := ProtocolCodec.decode(bytes)
		if not reliability.on_receive(packet, now_usec):
			duplicates_dropped += 1
			return
		var event := ProtocolCodec.decode_event(packet.payload) if packet.type == ProtocolCodec.TYPE_EVENT else {}
		if event.get("kind") == ProtocolCodec.EVENT_ACK and event.seq != ProtocolCodec.NO_SEQ:
			reliability.release_seq(event.seq, now_usec)
		elif packet.flags & ProtocolCodec.FLAG_RELIABLE != 0:
			var id: int = packet.payload.decode_u32(1)
			received_ids[id] = received_ids.get(id, 0) + 1


func _initialize() -> void:
	check_lossy_link()
	check_duplicates()
	check_explicit_ack()
	check_dead_peer()
	for failure in failures:
		print("FAIL: ", failure)
	print("RESULT reliability ok=%s failures=%d" % [failures.is_empty(), failures.size()])
	quit(0 if failures.is_empty() else EXIT_FAILURE)


func expect(is_true: bool, message: String) -> void:
	if not is_true:
		failures.append(message)


func check_lossy_link() -> void:
	var random := RandomNumberGenerator.new()
	random.seed = LOSS_SEED
	var endpoints := [Endpoint.new(), Endpoint.new()]
	var in_flight: Array[Dictionary] = []
	var lost := 0
	for now_ms in RUN_MS + DRAIN_MS:
		var now_usec: int = now_ms * USEC_PER_MS
		var outgoing := [[], []]
		for side in 2:
			var endpoint: Endpoint = endpoints[side]
			if now_ms < RUN_MS and now_ms % INPUT_EVERY_MS == 0:
				outgoing[side].append(endpoint.stamp_and_encode(ProtocolCodec.TYPE_INPUT, PackedByteArray([1, 0, 0, 0, 1, 0, 0]), false, now_usec))
			if now_ms < RUN_MS and now_ms % RELIABLE_EVERY_MS == 0:
				outgoing[side].append(endpoint.make_reliable(now_usec))
			outgoing[side].append_array(endpoint.service(now_usec))
		for side in 2:
			for bytes in outgoing[side]:
				if random.randi_range(1, 100) <= LOSS_PERCENT:
					lost += 1
				else:
					in_flight.append({"due_ms": now_ms + DELAY_MS, "to": 1 - side, "bytes": bytes})
		var still_flying: Array[Dictionary] = []
		for item in in_flight:
			if item.due_ms <= now_ms:
				endpoints[item.to].deliver(item.bytes, now_usec)
			else:
				still_flying.append(item)
		in_flight = still_flying
	for side in 2:
		check_side(side, endpoints[side], endpoints[1 - side])
	print("lossy link: lost=%d packets, reliable per side=%d, duplicates dropped=%d/%d" % [lost, endpoints[0].sent_reliable, endpoints[0].duplicates_dropped, endpoints[1].duplicates_dropped])
	expect(lost > 0, "the fake link lost nothing")


func check_side(side: int, own: Endpoint, other: Endpoint) -> void:
	expect(not own.reliability.is_dead, "side %d is dead" % side)
	expect(other.received_ids.size() == own.sent_reliable, "side %d: peer got %d of %d reliable messages" % [side, other.received_ids.size(), own.sent_reliable])
	for id in other.received_ids:
		expect(other.received_ids[id] == 1, "side %d: message %d delivered %d times" % [side, id, other.received_ids[id]])


func check_duplicates() -> void:
	var sender := Endpoint.new()
	var receiver := Endpoint.new()
	var first := sender.make_reliable(0)
	receiver.deliver(first, 0)
	receiver.deliver(first, 0)
	expect(receiver.duplicates_dropped == 1 and receiver.received_ids.size() == 1, "a duplicate must be dropped")
	for index in 70:
		receiver.deliver(sender.stamp_and_encode(ProtocolCodec.TYPE_INPUT, PackedByteArray([1, 0, 0, 0, 1, 0, 0]), false, 0), 0)
	receiver.deliver(first, 0)
	expect(receiver.duplicates_dropped == 2, "a packet older than the 64 seq window is a duplicate")


func check_explicit_ack() -> void:
	var sender := Endpoint.new()
	var receiver := Endpoint.new()
	sender.make_reliable(0)
	for index in FAR_SEQ_GAP:
		receiver.deliver(sender.stamp_and_encode(ProtocolCodec.TYPE_INPUT, PackedByteArray([1, 0, 0, 0, 1, 0, 0]), false, 0), 0)
	var resent := sender.service(Reliability.RETRANSMIT_USEC)
	expect(resent.size() == 1, "the lost reliable packet is resent once")
	receiver.deliver(resent[0], Reliability.RETRANSMIT_USEC)
	var replies := receiver.service(Reliability.RETRANSMIT_USEC)
	var explicit_acks := replies.filter(func(bytes): return ProtocolCodec.decode(bytes).payload.size() == ProtocolCodec.ACK_WITH_SEQ_BYTES)
	expect(explicit_acks.size() == 1, "an explicit ack of 5 bytes is sent for a seq more than 32 below the highest")
	for bytes in replies:
		sender.deliver(bytes, Reliability.RETRANSMIT_USEC)
	expect(sender.service(Reliability.RETRANSMIT_USEC * 3).is_empty(), "the explicit ack releases the packet")


func check_dead_peer() -> void:
	var sender := Endpoint.new()
	sender.make_reliable(0)
	var resends := 0
	for step in range(1, Reliability.RETRANSMIT_ATTEMPTS + 3):
		resends += sender.service(step * Reliability.RETRANSMIT_USEC).size()
	expect(resends == Reliability.RETRANSMIT_ATTEMPTS, "exactly %d resends, got %d" % [Reliability.RETRANSMIT_ATTEMPTS, resends])
	expect(sender.reliability.is_dead, "the session is dead after the last resend")
