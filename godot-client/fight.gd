extends Control
# Fighting client scene (scenario ID 3). Native build: UDP or WebSocket. Web build: WebSocket only.
# Options: --host= --port= --transport=udp|ws --auto=a|b --debug-loss=<percent> after `--` (native),
# or ?host=...&port=...&auto=a|b in the page URL (web).
# Keys: arrow left and right move, arrow up jumps, Z attacks.

const DEFAULT_HOST := "127.0.0.1"
const DEFAULT_PORT := "9001"
const WEB_STATE_SCRIPT := "window.__fightState = %s"
const WEB_STATE_EVERY_FRAMES := 10
const TRANSPORT_LABELS := {FightLinks.TRANSPORT_UDP: "UDP (native only)", FightLinks.TRANSPORT_WS: "WebSocket"}
const KEY_BUTTONS := {
	KEY_LEFT: FightSim.BUTTON_LEFT,
	KEY_RIGHT: FightSim.BUTTON_RIGHT,
	KEY_UP: FightSim.BUTTON_JUMP,
	KEY_Z: FightSim.BUTTON_ATTACK,
}
const SLOT_COLORS := [Color(0.25, 0.55, 1.0), Color(1.0, 0.4, 0.3)]
const BACKGROUND_COLOR := Color(0.1, 0.11, 0.14)
const GROUND_COLOR := Color(0.35, 0.35, 0.4)
const BAR_BACK_COLOR := Color(0.25, 0.25, 0.25)
const ATTACK_COLOR := Color(1.0, 0.9, 0.3)
const TEXT_COLOR := Color(1, 1, 1)
const VIEW_SIZE := Vector2(960, 540)
const GROUND_Y := 420.0
const PIXELS_PER_METER := 80.0
const UNITS_PER_METER := 256.0
const FIGHTER_SIZE := Vector2(40, 80)
const ATTACK_ARM_HEIGHT := 12.0
const ATTACK_ARM_TOP_RATIO := 0.3
const MENU_TOP := 140.0
const STATUS_TOP_OFFSET := 30.0
const OVERLAY_TOP_RATIO := 0.5
const BAR_SIZE := Vector2(360, 24)
const BAR_MARGIN := 40.0
const BAR_TOP := 24.0
const STATUS_FONT_SIZE := 20
const OVERLAY_FONT_SIZE := 36
const MENU_WIDTH := 360.0
const DEFAULT_FONT_SIZE := 16

var net: FightNet
var auto_script := ""
var frame_count := 0
var menu: VBoxContainer
var host_edit: LineEdit
var port_edit: LineEdit
var transport_picker: OptionButton
var status_label: Label


func _ready() -> void:
	_build_menu()
	_build_status_label()
	auto_script = FightArgs.read("auto", "")
	if FightBot.is_script(auto_script):
		_start_match()


func _process(_delta: float) -> void:
	if net != null:
		net.update(Time.get_ticks_usec())
		status_label.text = _status_text()
		_publish_web_state()
	frame_count += 1
	queue_redraw()


func _draw() -> void:
	draw_rect(Rect2(Vector2.ZERO, VIEW_SIZE), BACKGROUND_COLOR)
	draw_rect(Rect2(0, GROUND_Y, VIEW_SIZE.x, VIEW_SIZE.y - GROUND_Y), GROUND_COLOR)
	if net == null or net.phase == FightNet.PHASE_IDLE or net.slot < 0:
		return
	for slot in FightSim.PLAYERS:
		_draw_fighter(slot)
		_draw_health_bar(slot)
	if net.rollback.is_finished:
		_draw_overlay_text(_finish_text())


func _draw_fighter(slot: int) -> void:
	var sim := net.rollback.sim
	var left := sim.fighter_value(slot, FightSim.FIELD_X) * PIXELS_PER_METER / UNITS_PER_METER
	var lift := sim.fighter_value(slot, FightSim.FIELD_Y) * PIXELS_PER_METER / UNITS_PER_METER
	var body := Rect2(left, GROUND_Y - lift - FIGHTER_SIZE.y, FIGHTER_SIZE.x, FIGHTER_SIZE.y)
	draw_rect(body, SLOT_COLORS[slot])
	var is_attacking := sim.fighter_value(slot, FightSim.FIELD_ATTACK_TIMER) > 0
	if is_attacking:
		var other_left := sim.fighter_value(1 - slot, FightSim.FIELD_X)
		var direction := 1.0 if other_left >= sim.fighter_value(slot, FightSim.FIELD_X) else -1.0
		var arm_x := body.end.x if direction > 0 else body.position.x - FIGHTER_SIZE.x
		draw_rect(Rect2(arm_x, body.position.y + FIGHTER_SIZE.y * ATTACK_ARM_TOP_RATIO, FIGHTER_SIZE.x, ATTACK_ARM_HEIGHT), ATTACK_COLOR)


func _draw_health_bar(slot: int) -> void:
	var health := net.rollback.sim.fighter_value(slot, FightSim.FIELD_HEALTH)
	var left := BAR_MARGIN if slot == 0 else VIEW_SIZE.x - BAR_MARGIN - BAR_SIZE.x
	draw_rect(Rect2(Vector2(left, BAR_TOP), BAR_SIZE), BAR_BACK_COLOR)
	var filled := BAR_SIZE.x * health / FightSim.MAX_HEALTH
	draw_rect(Rect2(Vector2(left, BAR_TOP), Vector2(filled, BAR_SIZE.y)), SLOT_COLORS[slot])


func _draw_overlay_text(text: String) -> void:
	var font := ThemeDB.fallback_font
	draw_string(font, Vector2(BAR_MARGIN, GROUND_Y * OVERLAY_TOP_RATIO), text, HORIZONTAL_ALIGNMENT_CENTER, VIEW_SIZE.x - BAR_MARGIN * 2, OVERLAY_FONT_SIZE, TEXT_COLOR)


func _finish_text() -> String:
	var winner := FightSim.winner_of(net.rollback.final_state)
	var verdict := "waiting for the server"
	if net.result_status != FightNet.NO_RESULT:
		verdict = "server: same result" if net.result_status == FightNet.RESULT_STATUS_SAME else "server: DIFFERENT result"
	return "Winner: slot %d (%s)" % [winner, verdict]


func _status_text() -> String:
	var parts: Array[String] = [net.phase]
	if net.error != "":
		parts.append(net.error)
	if net.phase == FightNet.PHASE_PLAYING or net.phase == FightNet.PHASE_DONE:
		parts.append("slot %d" % net.slot)
		parts.append("frame %d" % net.rollback.sim.frames_done())
	parts.append("ping %.1f ms" % net.ping_ms())
	parts.append("rollbacks %d" % net.rollback.rollbacks)
	parts.append("desyncs %d" % net.desync_count())
	return " | ".join(parts)


func _build_menu() -> void:
	menu = VBoxContainer.new()
	menu.position = (VIEW_SIZE - Vector2(MENU_WIDTH, 0)) / 2 + Vector2(0, MENU_TOP)
	menu.custom_minimum_size = Vector2(MENU_WIDTH, 0)
	add_child(menu)
	host_edit = _add_field("Host", FightArgs.read("host", DEFAULT_HOST))
	port_edit = _add_field("Port", FightArgs.read("port", DEFAULT_PORT))
	transport_picker = _add_transport_picker()
	var start_button := Button.new()
	start_button.text = "Start"
	start_button.pressed.connect(_start_match)
	menu.add_child(start_button)


func _add_field(caption: String, value: String) -> LineEdit:
	var label := Label.new()
	label.text = caption
	menu.add_child(label)
	var edit := LineEdit.new()
	edit.text = value
	menu.add_child(edit)
	return edit


func _add_transport_picker() -> OptionButton:
	var picker := OptionButton.new()
	var transports := [FightLinks.TRANSPORT_WS] if OS.has_feature(FightArgs.WEB_FEATURE) else [FightLinks.TRANSPORT_UDP, FightLinks.TRANSPORT_WS]
	for transport in transports:
		picker.add_item(TRANSPORT_LABELS[transport])
		picker.set_item_metadata(picker.item_count - 1, transport)
	var wanted := FightArgs.read("transport", transports[0])
	picker.select(maxi(0, transports.find(wanted)))
	menu.add_child(picker)
	return picker


func _build_status_label() -> void:
	status_label = Label.new()
	status_label.position = Vector2(BAR_MARGIN, GROUND_Y + STATUS_TOP_OFFSET)
	status_label.add_theme_font_size_override("font_size", STATUS_FONT_SIZE)
	add_child(status_label)


func _start_match() -> void:
	var transport: String = transport_picker.get_item_metadata(transport_picker.selected)
	net = FightNet.new()
	net.loss_percent = int(FightArgs.read("debug-loss", "0"))
	net.input_source = _read_buttons
	net.start(host_edit.text, int(port_edit.text), transport)
	menu.hide()


func _read_buttons(frame: int) -> int:
	if FightBot.is_script(auto_script):
		return FightBot.buttons(auto_script, net.slot, frame)
	var buttons := 0
	for key in KEY_BUTTONS:
		if Input.is_key_pressed(key):
			buttons |= KEY_BUTTONS[key]
	return buttons


func _publish_web_state() -> void:
	if not OS.has_feature(FightArgs.WEB_FEATURE) or frame_count % WEB_STATE_EVERY_FRAMES != 0:
		return
	var state := {
		"phase": net.phase, "error": net.error, "slot": net.slot,
		"frame": net.rollback.sim.frames_done(), "rollbacks": net.rollback.rollbacks,
		"desyncs": net.desync_count(), "checksum_events": net.checksum_events,
		"result_status": net.result_status, "finished": net.rollback.is_finished,
	}
	JavaScriptBridge.eval(WEB_STATE_SCRIPT % JSON.stringify(JSON.stringify(state)))
