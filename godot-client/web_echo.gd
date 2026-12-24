extends Control
# Web build echo test: join -> welcome -> 20 pings over WebSocket.
# The page URL gives the server: index.html?ws=ws://127.0.0.1:21071/ws
# State goes to window.__echoState as a JSON string, so Playwright can read it.

const PHASE_CONNECTING := "connecting"
const PHASE_JOINED := "joined"
const PHASE_PINGING := "pinging"
const PHASE_DONE := "done"
const PHASE_ERROR := "error"
const WS_QUERY_SCRIPT := "new URLSearchParams(window.location.search).get('ws')"
const PUBLISH_SCRIPT := "window.__echoState = %s"
const PING_COUNT := 20
const PING_INTERVAL_USEC := 50_000
const PING_PAYLOAD_BYTES := 32
const TIMEOUT_USEC := 5_000_000

var socket := WebSocketPeer.new()
var state := {"phase": PHASE_CONNECTING, "pings_ok": 0, "rtt_us": [], "error": ""}

@onready var label: Label = $Label


func _ready() -> void:
	publish()
	if not OS.has_feature("web"):
		fail("web_echo only runs in a web build")
		return
	var url = JavaScriptBridge.eval(WS_QUERY_SCRIPT)
	if url == null or str(url).is_empty():
		fail("missing ?ws=ws://host:port/ws in the page URL")
		return
	socket.connect_to_url(str(url))
	await run(str(url))


func run(url: String) -> void:
	if not await wait_for_open(url):
		return
	socket.send(ProtocolCodec.encode_join(Time.get_ticks_usec()), WebSocketPeer.WRITE_MODE_BINARY)
	var welcome := await wait_for_packet(ProtocolCodec.TYPE_WELCOME)
	if welcome.is_empty():
		return
	set_phase(PHASE_JOINED)
	await send_pings(welcome.session)


func send_pings(session: int) -> void:
	set_phase(PHASE_PINGING)
	var payload := PackedByteArray()
	payload.resize(PING_PAYLOAD_BYTES)
	for seq in range(2, 2 + PING_COUNT):
		var sent_at := Time.get_ticks_usec()
		socket.send(ProtocolCodec.encode_ping(session, seq, sent_at, payload), WebSocketPeer.WRITE_MODE_BINARY)
		var pong := await wait_for_packet(ProtocolCodec.TYPE_PING)
		if pong.is_empty():
			return
		if pong.client_time != sent_at or pong.payload != payload:
			fail("ping %d reply does not match the request" % seq)
			return
		state.rtt_us.append(Time.get_ticks_usec() - sent_at)
		state.pings_ok += 1
		publish()
		while Time.get_ticks_usec() - sent_at < PING_INTERVAL_USEC:
			await get_tree().process_frame
	set_phase(PHASE_DONE)


func wait_for_open(url: String) -> bool:
	var deadline := Time.get_ticks_usec() + TIMEOUT_USEC
	while Time.get_ticks_usec() < deadline:
		socket.poll()
		var ready_state := socket.get_ready_state()
		if ready_state == WebSocketPeer.STATE_OPEN:
			return true
		if ready_state == WebSocketPeer.STATE_CLOSED:
			fail("cannot connect to %s (close code %d)" % [url, socket.get_close_code()])
			return false
		await get_tree().process_frame
	fail("connect to %s timed out" % url)
	return false


func wait_for_packet(type: int) -> Dictionary:
	var deadline := Time.get_ticks_usec() + TIMEOUT_USEC
	while Time.get_ticks_usec() < deadline:
		socket.poll()
		if socket.get_ready_state() != WebSocketPeer.STATE_OPEN:
			fail("connection closed (close code %d)" % socket.get_close_code())
			return {}
		while socket.get_available_packet_count() > 0:
			var packet := ProtocolCodec.decode(socket.get_packet())
			if not packet.is_empty() and packet.type == type:
				return packet
		await get_tree().process_frame
	fail("timeout while waiting for packet type %d" % type)
	return {}


func set_phase(phase: String) -> void:
	state.phase = phase
	publish()


func fail(message: String) -> void:
	state.error = message
	set_phase(PHASE_ERROR)


func publish() -> void:
	var json := JSON.stringify(state)
	label.text = json
	if OS.has_feature("web"):
		JavaScriptBridge.eval(PUBLISH_SCRIPT % JSON.stringify(json))
