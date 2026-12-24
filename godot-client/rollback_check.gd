extends SceneTree
# Headless check of FightSim, RollbackSession and InputSender without a network.
# Two sessions exchange inputs over a fake link with random delay, reordering and loss.
# Every case must end with the same final state and the same checksums as a plain lockstep run.
# Usage: godot --headless --path godot-client --script res://rollback_check.gd

const MATCH_SEED := 123456789
const TICK_LIMIT := 4000
const EXIT_FAILURE := 1
const LINK_SEED := 77
const PERCENT := 100
# [max delay in ticks, loss percent, ticks that slot 1 starts later]
const CASES := [[0, 0, 0], [6, 0, 0], [6, 30, 0], [14, 10, 5]]

var failures: Array[String] = []
var total_rollbacks := 0
var last_ticks := 0


func _initialize() -> void:
	check_sim_basics()
	var reference := run_lockstep()
	expect(reference.states.size() > ProtocolCodec.CHECKSUM_INTERVAL_FRAMES, "the reference match is too short")
	for case in CASES:
		check_case(case, reference)
	expect(total_rollbacks > 0, "no rollback happened in any case")
	for failure in failures:
		print("FAIL: ", failure)
	print("RESULT rollback ok=%s failures=%d rollbacks=%d reference_frames=%d reference_health=%s" % [failures.is_empty(), failures.size(), total_rollbacks, reference.states.size(), reference.health])
	quit(0 if failures.is_empty() else EXIT_FAILURE)


func expect(is_true: bool, message: String) -> void:
	if not is_true:
		failures.append(message)


func scripted_buttons(script_name: String, slot: int, frame: int) -> int:
	return 0 if frame < RollbackSession.INPUT_DELAY_FRAMES else FightBot.buttons(script_name, slot, frame)


# Plain lockstep run with the same inputs and delay rule. Returns the state after each frame.
func run_lockstep() -> Dictionary:
	var sim := FightSim.new()
	sim.reset(MATCH_SEED)
	var states: Array[PackedInt64Array] = []
	while not sim.is_over():
		var frame := sim.frames_done()
		sim.step(scripted_buttons(FightBot.SCRIPT_A, 0, frame), scripted_buttons(FightBot.SCRIPT_B, 1, frame))
		states.append(sim.save())
	return {"states": states, "health": [sim.fighter_value(0, FightSim.FIELD_HEALTH), sim.fighter_value(1, FightSim.FIELD_HEALTH)]}


func check_sim_basics() -> void:
	var first := FightSim.new()
	var second := FightSim.new()
	first.reset(MATCH_SEED)
	second.reset(MATCH_SEED)
	expect(FightSim.hash_of(first.state) == FightSim.hash_of(second.state), "same seed, different start")
	second.reset(MATCH_SEED + 1)
	expect(FightSim.hash_of(first.state) != FightSim.hash_of(second.state), "different seed, same start")
	var saved := first.save()
	first.step(FightSim.BUTTON_RIGHT, FightSim.BUTTON_LEFT)
	expect(FightSim.hash_of(first.state) != FightSim.hash_of(saved), "a step must change the state")
	first.load_state(saved)
	expect(FightSim.hash_of(first.state) == FightSim.hash_of(saved), "load_state must restore the state")
	check_timeout_and_knockout()


func check_timeout_and_knockout() -> void:
	var idle := FightSim.new()
	idle.reset(MATCH_SEED)
	for frame in FightSim.MATCH_FRAMES:
		idle.step(0, 0)
	expect(idle.is_over() and idle.frames_done() == FightSim.MATCH_FRAMES, "an idle match ends at frame 600")
	expect(FightSim.winner_of(idle.state) == 0, "a tie goes to slot 0")
	var brawl := FightSim.new()
	brawl.reset(MATCH_SEED)
	while not brawl.is_over():
		var gap := brawl.fighter_value(1, FightSim.FIELD_X) - brawl.fighter_value(0, FightSim.FIELD_X)
		brawl.step(FightSim.BUTTON_ATTACK | (FightSim.BUTTON_RIGHT if gap > FightSim.ATTACK_REACH / 2 else 0), 0)
	expect(brawl.frames_done() < FightSim.MATCH_FRAMES, "the hits must end the match before frame 600")
	expect(brawl.fighter_value(1, FightSim.FIELD_HEALTH) == 0 and FightSim.winner_of(brawl.state) == 0, "slot 0 must win by knockout")


class Peer:
	var session := RollbackSession.new()
	var sender := InputSender.new()
	var inbox: Array[Dictionary] = []
	var checksums: Array[Dictionary] = []
	var script_name := ""

	func source(frame: int) -> int:
		return 0 if frame < RollbackSession.INPUT_DELAY_FRAMES else FightBot.buttons(script_name, session.slot, frame)


func check_case(case: Array, reference: Dictionary) -> void:
	var random := RandomNumberGenerator.new()
	random.seed = LINK_SEED + case[0] * PERCENT + case[1]
	var link := {"random": random, "max_delay": case[0], "loss_percent": case[1]}
	var peers := [Peer.new(), Peer.new()]
	peers[0].script_name = FightBot.SCRIPT_A
	peers[1].script_name = FightBot.SCRIPT_B
	for slot in 2:
		peers[slot].session.start(slot, MATCH_SEED)
	var tick := 0
	while tick < TICK_LIMIT and not (peers[0].session.is_finished and peers[1].session.is_finished):
		for slot in 2:
			if tick >= slot * case[2]:
				run_peer_tick(peers[slot], peers[1 - slot], tick, link)
		tick += 1
	last_ticks = tick
	check_peers(case, peers, reference)


func run_peer_tick(peer: Peer, other: Peer, tick: int, link: Dictionary) -> void:
	var remaining: Array[Dictionary] = []
	for message in peer.inbox:
		if message.due_tick <= tick:
			peer.session.receive_remote(message.frame, message.buttons)
		else:
			remaining.append(message)
	peer.inbox = remaining
	var advanced := peer.session.tick(peer.source)
	peer.checksums.append_array(peer.session.take_checksums())
	for span in peer.sender.spans(peer.session.newest_local_frame, not advanced):
		if link.random.randi_range(1, PERCENT) > link.loss_percent:
			var delay: int = link.random.randi_range(0, link.max_delay)
			other.inbox.append({"due_tick": tick + delay, "frame": span[1], "buttons": peer.session.local_buttons_between(span[0], span[1])})


func check_peers(case: Array, peers: Array, reference: Dictionary) -> void:
	var label := "case delay=%d loss=%d offset=%d" % case
	var rollbacks := 0
	for slot in 2:
		var session: RollbackSession = peers[slot].session
		rollbacks += session.rollbacks
		expect(session.is_finished, "%s: slot %d did not finish in %d ticks" % [label, slot, last_ticks])
		expect(session.max_depth <= RollbackSession.MAX_ROLLBACK_FRAMES, "%s: depth %d above the limit" % [label, session.max_depth])
		if not session.is_finished:
			continue
		var final_index := session.final_frame()
		expect(final_index == reference.states.size() - 1, "%s: slot %d final frame %d, want %d" % [label, slot, final_index, reference.states.size() - 1])
		expect(final_index < reference.states.size() and session.final_state == reference.states[final_index], "%s: slot %d final state differs from lockstep" % [label, slot])
		check_checksums("%s slot %d" % [label, slot], peers[slot].checksums, reference)
	total_rollbacks += rollbacks
	print("%s: ticks=%d rollbacks=%d stalls=%d/%d max_depth=%d/%d" % [label, last_ticks, rollbacks, peers[0].session.stalls, peers[1].session.stalls, peers[0].session.max_depth, peers[1].session.max_depth])


func check_checksums(label: String, checksums: Array, reference: Dictionary) -> void:
	expect(checksums.size() == reference.states.size() / ProtocolCodec.CHECKSUM_INTERVAL_FRAMES, "%s sent %d checksums" % [label, checksums.size()])
	for checksum in checksums:
		var expected: int = FightSim.hash_of(reference.states[checksum.frame])
		expect(checksum.hash == expected, "%s checksum of frame %d differs from lockstep" % [label, checksum.frame])
