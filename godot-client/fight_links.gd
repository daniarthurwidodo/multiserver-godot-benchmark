class_name FightLinks
# Transports for the fighting client. One packet is one UDP datagram or one binary WebSocket frame.
# loss_percent drops that share of sent and received packets. It is a debug option for UDP.

const TRANSPORT_UDP := "udp"
const TRANSPORT_WS := "ws"
const WS_URL_FORMAT := "ws://%s:%d/ws"
const PERCENT_SCALE := 100


class Link:
	var loss_percent := 0
	var _random := RandomNumberGenerator.new()

	func _init() -> void:
		_random.randomize()

	func poll() -> void:
		pass

	func is_open() -> bool:
		return true

	func is_failed() -> bool:
		return false

	func send(bytes: PackedByteArray) -> void:
		if not _is_dropped():
			_send_raw(bytes)

	# Returns an empty array when no packet is waiting.
	func receive() -> PackedByteArray:
		while true:
			var bytes := _receive_raw()
			if bytes.is_empty() or not _is_dropped():
				return bytes
		return PackedByteArray()

	func close() -> void:
		pass

	func _is_dropped() -> bool:
		return loss_percent > 0 and _random.randi_range(1, PERCENT_SCALE) <= loss_percent

	func _send_raw(_bytes: PackedByteArray) -> void:
		pass

	func _receive_raw() -> PackedByteArray:
		return PackedByteArray()


class Udp extends Link:
	var _peer := PacketPeerUDP.new()
	var _is_failed := false

	func _init(host: String, port: int) -> void:
		super._init()
		_is_failed = _peer.connect_to_host(host, port) != OK

	func is_failed() -> bool:
		return _is_failed

	func close() -> void:
		_peer.close()

	func _send_raw(bytes: PackedByteArray) -> void:
		_peer.put_packet(bytes)

	func _receive_raw() -> PackedByteArray:
		if _peer.get_available_packet_count() == 0:
			return PackedByteArray()
		return _peer.get_packet()


class Ws extends Link:
	var _socket := WebSocketPeer.new()
	var _is_failed := false

	func _init(host: String, port: int) -> void:
		super._init()
		_is_failed = _socket.connect_to_url(WS_URL_FORMAT % [host, port]) != OK

	func poll() -> void:
		_socket.poll()

	func is_open() -> bool:
		return _socket.get_ready_state() == WebSocketPeer.STATE_OPEN

	func is_failed() -> bool:
		return _is_failed or _socket.get_ready_state() == WebSocketPeer.STATE_CLOSED

	func close() -> void:
		_socket.close()

	func _send_raw(bytes: PackedByteArray) -> void:
		_socket.send(bytes, WebSocketPeer.WRITE_MODE_BINARY)

	func _receive_raw() -> PackedByteArray:
		if _socket.get_available_packet_count() == 0:
			return PackedByteArray()
		return _socket.get_packet()


static func create(transport: String, host: String, port: int) -> Link:
	if transport == TRANSPORT_UDP:
		return Udp.new(host, port)
	return Ws.new(host, port)
