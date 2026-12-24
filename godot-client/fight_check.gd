extends SceneTree
# Headless bot: plays one fighting match with scripted inputs and prints one RESULT line.
# Usage: godot --headless --path godot-client --script res://fight_check.gd -- --host=127.0.0.1 --port=21000 --transport=udp --slot-script=a
# Options: --debug-loss=<percent> (UDP only), --timeout-s=<seconds>.

const DEFAULT_HOST := "127.0.0.1"
const DEFAULT_PORT := "9000"
const DEFAULT_TIMEOUT_S := "60"
const MAX_FPS := 240
const USEC_PER_SECOND := 1_000_000
const EXIT_FAILURE := 1


func _initialize() -> void:
	Engine.max_fps = MAX_FPS
	var script_name := FightArgs.read("slot-script", FightBot.SCRIPT_A)
	var transport := FightArgs.read("transport", FightLinks.TRANSPORT_UDP)
	if not FightBot.is_script(script_name) or not [FightLinks.TRANSPORT_UDP, FightLinks.TRANSPORT_WS].has(transport):
		fail("bad --slot-script or --transport")
		return
	var net := FightNet.new()
	net.loss_percent = int(FightArgs.read("debug-loss", "0"))
	net.input_source = func(frame: int) -> int: return FightBot.buttons(script_name, net.slot, frame)
	net.start(FightArgs.read("host", DEFAULT_HOST), int(FightArgs.read("port", DEFAULT_PORT)), transport)
	await play(net, int(FightArgs.read("timeout-s", DEFAULT_TIMEOUT_S)) * USEC_PER_SECOND)


func play(net: FightNet, timeout_usec: int) -> void:
	var deadline := Time.get_ticks_usec() + timeout_usec
	while net.is_active() and Time.get_ticks_usec() < deadline:
		net.update(Time.get_ticks_usec())
		await process_frame
	net.close()
	if net.phase != FightNet.PHASE_DONE:
		fail(net.error if net.phase == FightNet.PHASE_ERROR else "timeout in phase '%s'" % net.phase)
		return
	report(net)


func report(net: FightNet) -> void:
	var is_ok := net.result_status == FightNet.RESULT_STATUS_SAME and net.desync_count() == 0
	print("RESULT ok=%s winner=%d frames=%d rollbacks=%d desyncs=%d checksum_events=%d stalls=%d max_depth=%d health=%d/%d" % [
		is_ok, net.result_reply.winner, net.rollback.final_frame() + 1, net.rollback.rollbacks,
		net.desync_count(), net.checksum_events, net.rollback.stalls, net.rollback.max_depth,
		health_of(net, 0), health_of(net, 1)])
	quit(0 if is_ok else EXIT_FAILURE)


func fail(message: String) -> void:
	print("RESULT ok=false error=%s" % message)
	quit(EXIT_FAILURE)


func health_of(net: FightNet, slot: int) -> int:
	return net.rollback.final_state[1 + slot * FightSim.FIELDS_PER_FIGHTER + FightSim.FIELD_HEALTH]
