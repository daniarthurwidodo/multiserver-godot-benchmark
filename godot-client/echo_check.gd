extends SceneTree
# Headless check: join -> welcome -> 20 pings over UDP and WebSocket.
# Usage: godot --headless --path godot-client --script res://echo_check.gd -- --host=127.0.0.1 --udp-port=19000 --ws-port=19001

const DEFAULT_HOST := "127.0.0.1"
const DEFAULT_UDP_PORT := 19000
const DEFAULT_WS_PORT := 19001
const PING_COUNT := 20
const PING_PAYLOAD := 32
const TIMEOUT_USEC := 3_000_000


class Transport:
	func send(_bytes: PackedByteArray) -> void:
		pass

	func receive() -> PackedByteArray:
		return PackedByteArray()

	func is_ready() -> bool:
		return true


class UdpTransport extends Transport:
	var peer := PacketPeerUDP.new()

	func _init(host: String, port: int) -> void:
		peer.connect_to_host(host, port)

	func send(bytes: PackedByteArray) -> void:
		peer.put_packet(bytes)

	func receive() -> PackedByteArray:
		if peer.get_available_packet_count() == 0:
			return PackedByteArray()
		return peer.get_packet()


class WsTransport extends Transport:
	var socket := WebSocketPeer.new()

	func _init(host: String, port: int) -> void:
		socket.connect_to_url("ws://%s:%d/ws" % [host, port])

	func is_ready() -> bool:
		socket.poll()
		return socket.get_ready_state() == WebSocketPeer.STATE_OPEN

	func send(bytes: PackedByteArray) -> void:
		socket.send(bytes, WebSocketPeer.WRITE_MODE_BINARY)

	func receive() -> PackedByteArray:
		socket.poll()
		if socket.get_available_packet_count() == 0:
			return PackedByteArray()
		return socket.get_packet()


func read_argument(name: String, default_value: String) -> String:
	var prefix := "--%s=" % name
	for argument in OS.get_cmdline_user_args():
		if argument.begins_with(prefix):
			return argument.trim_prefix(prefix)
	return default_value


func wait_for_packet(transport: Transport, type: int) -> Dictionary:
	var deadline := Time.get_ticks_usec() + TIMEOUT_USEC
	while Time.get_ticks_usec() < deadline:
		var packet := ProtocolCodec.decode(transport.receive())
		if not packet.is_empty() and packet.type == type:
			return packet
		await process_frame
	return {}


func join(transport: Transport) -> Dictionary:
	var deadline := Time.get_ticks_usec() + TIMEOUT_USEC
	while not transport.is_ready() and Time.get_ticks_usec() < deadline:
		await process_frame
	transport.send(ProtocolCodec.encode_join(Time.get_ticks_usec()))
	return await wait_for_packet(transport, ProtocolCodec.TYPE_WELCOME)


func run_transport(name: String, transport: Transport) -> bool:
	var welcome := await join(transport)
	if welcome.is_empty():
		print("[%s] FAIL: no welcome" % name)
		return false
	print("[%s] welcome session=%d version=%d" % [name, welcome.session, welcome.version])
	var rtts: Array[int] = []
	var payload := PackedByteArray()
	payload.resize(PING_PAYLOAD)
	for seq in range(2, 2 + PING_COUNT):
		var sent_at := Time.get_ticks_usec()
		transport.send(ProtocolCodec.encode_ping(welcome.session, seq, sent_at, payload))
		var pong := await wait_for_packet(transport, ProtocolCodec.TYPE_PING)
		if pong.is_empty() or pong.client_time != sent_at or pong.payload.size() != PING_PAYLOAD:
			print("[%s] FAIL: bad or missing ping reply seq=%d" % [name, seq])
			return false
		rtts.append(Time.get_ticks_usec() - sent_at)
	rtts.sort()
	print("[%s] %d pings OK rtt_us min=%d median=%d max=%d last_server_proc_us=%d" % [name, PING_COUNT, rtts[0], rtts[PING_COUNT / 2], rtts[-1], welcome.server_proc_us])
	print("[%s] rtt_us all=%s" % [name, rtts])
	return true


func _initialize() -> void:
	var host := read_argument("host", DEFAULT_HOST)
	var udp_port := int(read_argument("udp-port", str(DEFAULT_UDP_PORT)))
	var ws_port := int(read_argument("ws-port", str(DEFAULT_WS_PORT)))
	var udp_ok := await run_transport("udp", UdpTransport.new(host, udp_port))
	var ws_ok := await run_transport("ws", WsTransport.new(host, ws_port))
	print("RESULT udp=%s ws=%s" % [udp_ok, ws_ok])
	quit(0 if udp_ok and ws_ok else 1)
