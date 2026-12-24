class_name FightNet
extends RefCounted
# One fighting client: link, reliability, rollback and the messages of SPEC "Fighting flow".
# The scene and the headless bot use this class. Call update() each rendered frame.

const PHASE_IDLE := "idle"
const PHASE_CONNECTING := "connecting"
const PHASE_JOINING := "joining"
const PHASE_WAITING := "waiting for the opponent"
const PHASE_PLAYING := "playing"
const PHASE_DONE := "done"
const PHASE_ERROR := "error"

const TICK_USEC := 16_667
const MAX_TICKS_PER_UPDATE := 5
const JOIN_INTERVAL_USEC := 1_000_000
const KEEP_ALIVE_USEC := 10_000_000
const NO_REPLY_TIMEOUT_USEC := 10_000_000
const RESULT_STATUS_SAME := 0
const NO_RESULT := -1
const USEC_PER_MSEC := 1000

var phase := PHASE_IDLE
var error := ""
var slot := -1
var session := 0
var loss_percent := 0
var ping_usec := 0
var checksum_events := 0
var desync_events := 0
var result_status := NO_RESULT
var result_reply := {}
var input_source := Callable()
var rollback := RollbackSession.new()
var log_lines: Array[String] = []
var _link: FightLinks.Link
var _reliability: Reliability
var _sender := InputSender.new()
var _handlers := {}
var _event_handlers := {}
var _now_usec := 0
var _next_tick_usec := 0
var _last_join_usec := 0
var _last_sent_usec := 0
var _phase_usec := 0
var _result_sent_usec := 0
var _is_waiting := false


func _init() -> void:
	_handlers = {
		ProtocolCodec.TYPE_WELCOME: _on_welcome,
		ProtocolCodec.TYPE_INPUT: _on_input,
		ProtocolCodec.TYPE_EVENT: _on_event,
		ProtocolCodec.TYPE_RESULT: _on_result,
	}
	_event_handlers = {
		ProtocolCodec.EVENT_MATCH_START: _on_match_start,
		ProtocolCodec.EVENT_DESYNC: _on_desync,
		ProtocolCodec.EVENT_ACK: _on_ack,
	}


func start(host: String, port: int, transport: String) -> void:
	_now_usec = Time.get_ticks_usec()
	_last_join_usec = _now_usec - JOIN_INTERVAL_USEC
	_last_sent_usec = _now_usec
	_link = FightLinks.create(transport, host, port)
	_link.loss_percent = loss_percent if transport == FightLinks.TRANSPORT_UDP else 0
	_reliability = Reliability.new(transport == FightLinks.TRANSPORT_UDP)
	_log("connect %s %s:%d loss=%d%%" % [transport, host, port, _link.loss_percent])
	_set_phase(PHASE_CONNECTING)


func is_active() -> bool:
	return phase != PHASE_IDLE and phase != PHASE_DONE and phase != PHASE_ERROR


func desync_count() -> int:
	return desync_events + (1 if result_status != NO_RESULT and result_status != RESULT_STATUS_SAME else 0)


func ping_ms() -> float:
	return float(ping_usec) / USEC_PER_MSEC


func update(now_usec: int) -> void:
	if not is_active():
		return
	_now_usec = now_usec
	_link.poll()
	if _link.is_failed():
		_fail("connection failed or closed")
		return
	if not _link.is_open():
		_check_timeout(NO_REPLY_TIMEOUT_USEC, "cannot connect")
		return
	_send_handshake()
	_read_packets()
	_service_reliability()
	_run_ticks()
	_check_timeouts()


func close() -> void:
	if _link != null:
		_link.close()


func _send_handshake() -> void:
	if phase == PHASE_CONNECTING:
		_set_phase(PHASE_JOINING)
	if phase == PHASE_JOINING and _now_usec - _last_join_usec >= JOIN_INTERVAL_USEC:
		_last_join_usec = _now_usec
		_send(ProtocolCodec.TYPE_JOIN, PackedByteArray([ProtocolCodec.SCENARIO_FIGHTING]), false)
	if phase == PHASE_WAITING and _now_usec - _last_sent_usec >= KEEP_ALIVE_USEC:
		_send(ProtocolCodec.TYPE_PING, PackedByteArray(), false)


func _read_packets() -> void:
	while true:
		var bytes := _link.receive()
		if bytes.is_empty():
			return
		var packet := ProtocolCodec.decode(bytes)
		if not packet.is_empty():
			_on_packet(packet)


func _on_packet(packet: Dictionary) -> void:
	if session == 0 and packet.session != 0:
		session = packet.session
		_reliability.session = session
		if phase == PHASE_JOINING:
			_set_phase(PHASE_WAITING)
	if not _reliability.on_receive(packet, _now_usec):
		return
	var handler: Callable = _handlers.get(packet.type, Callable())
	if handler.is_valid():
		handler.call(packet)


func _on_welcome(packet: Dictionary) -> void:
	ping_usec = _now_usec - packet.client_time


func _on_input(packet: Dictionary) -> void:
	var input := ProtocolCodec.decode_input_payload(packet.payload)
	if not input.is_empty():
		rollback.receive_remote(input.frame, input.buttons)


func _on_event(packet: Dictionary) -> void:
	var event := ProtocolCodec.decode_event(packet.payload)
	var handler: Callable = _event_handlers.get(event.get("kind", 0), Callable())
	if handler.is_valid():
		handler.call(event)


func _on_match_start(event: Dictionary) -> void:
	if phase == PHASE_PLAYING:
		return
	slot = event.slot
	rollback.start(slot, event.seed)
	_next_tick_usec = _now_usec
	_set_phase(PHASE_PLAYING)
	_log("match start slot=%d seed=%d" % [slot, event.seed])


func _on_desync(event: Dictionary) -> void:
	desync_events += 1
	_log("DESYNC reported by the server at frame %d" % event.frame)


func _on_ack(event: Dictionary) -> void:
	if event.seq != ProtocolCodec.NO_SEQ:
		_reliability.release_seq(event.seq, _now_usec)


func _on_result(packet: Dictionary) -> void:
	var reply := ProtocolCodec.decode_result_reply(packet.payload)
	if reply.is_empty() or phase != PHASE_PLAYING:
		return
	result_reply = reply
	result_status = reply.status
	_set_phase(PHASE_DONE)
	_log("result reply status=%d winner=%d frame=%d" % [reply.status, reply.winner, reply.frame])


func _service_reliability() -> void:
	for packet in _reliability.service(_now_usec):
		_transmit(packet)
	if _reliability.is_dead:
		_fail("the server did not ack a reliable packet after %d resends" % Reliability.RETRANSMIT_ATTEMPTS)
	if _reliability.last_rtt_usec > 0:
		ping_usec = _reliability.last_rtt_usec


func _run_ticks() -> void:
	if phase != PHASE_PLAYING:
		return
	_next_tick_usec = maxi(_next_tick_usec, _now_usec - TICK_USEC * MAX_TICKS_PER_UPDATE)
	while _now_usec >= _next_tick_usec and is_active():
		_next_tick_usec += TICK_USEC
		_tick()


func _tick() -> void:
	_is_waiting = not rollback.tick(input_source)
	_send_inputs()
	for checksum in rollback.take_checksums():
		_send(ProtocolCodec.TYPE_EVENT, ProtocolCodec.encode_checksum_payload(checksum.frame, checksum.hash), true)
		checksum_events += 1
	if rollback.is_finished and _result_sent_usec == 0:
		_send_result()


func _send_inputs() -> void:
	for span in _sender.spans(rollback.newest_local_frame, _is_waiting):
		var buttons := rollback.local_buttons_between(span[0], span[1])
		_send(ProtocolCodec.TYPE_INPUT, ProtocolCodec.encode_input_payload(span[1], buttons), false)


func _send_result() -> void:
	var final_state := rollback.final_state
	var payload := ProtocolCodec.encode_result_payload(FightSim.winner_of(final_state), rollback.final_frame(), FightSim.hash_of(final_state))
	_send(ProtocolCodec.TYPE_RESULT, payload, true)
	_result_sent_usec = _now_usec
	_log("match over winner=%d frame=%d rollbacks=%d" % [FightSim.winner_of(final_state), rollback.final_frame(), rollback.rollbacks])


func _send(type: int, payload: PackedByteArray, is_reliable: bool) -> void:
	var packet := {"type": type, "session": session, "client_time": _now_usec, "payload": payload}
	_transmit(_reliability.stamp(packet, is_reliable, _now_usec))


func _transmit(packet: Dictionary) -> void:
	_last_sent_usec = _now_usec
	_link.send(ProtocolCodec.encode_packet(packet))


func _check_timeouts() -> void:
	if phase == PHASE_JOINING:
		_check_timeout(NO_REPLY_TIMEOUT_USEC, "no reply from the server")
	if _result_sent_usec != 0 and phase == PHASE_PLAYING and _now_usec - _result_sent_usec > NO_REPLY_TIMEOUT_USEC:
		_fail("no result reply from the server")


func _check_timeout(limit_usec: int, message: String) -> void:
	if _now_usec - _phase_usec > limit_usec:
		_fail(message)


func _set_phase(new_phase: String) -> void:
	phase = new_phase
	_phase_usec = _now_usec


func _fail(message: String) -> void:
	error = message
	_log("ERROR " + message)
	_set_phase(PHASE_ERROR)


func _log(message: String) -> void:
	log_lines.append(message)
	print("[fight] ", message)
