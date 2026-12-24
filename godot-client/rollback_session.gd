class_name RollbackSession
# Rollback netcode for one fighter. No network code here: the caller feeds remote inputs in
# and reads checksums and the final result out.
#
# Input delay: an input that the player gives while frame N runs counts for frame N + INPUT_DELAY_FRAMES.
# Prediction: a missing remote input is the last remote input that is known.
# A remote input that differs from the prediction rolls the game back to the saved state of that
# frame and runs the frames again. The rollback is at most MAX_ROLLBACK_FRAMES deep. When the limit is
# reached, the session waits (stalls) until the remote inputs arrive.

const INPUT_DELAY_FRAMES := 2
const MAX_ROLLBACK_FRAMES := 12
const STATE_RING_FRAMES := 32
const NONE := -1

var sim := FightSim.new()
var slot := 0
var rollbacks := 0
var stalls := 0
var max_depth := 0
var local_inputs := {}
var remote_inputs := {}
var newest_local_frame := INPUT_DELAY_FRAMES - 1
var is_finished := false
var final_state := PackedInt64Array()
var _used_remote := {}
var _states := {}
var _confirmed_frame := NONE
var _verified_frame := NONE
var _rollback_from := NONE
var _last_remote_buttons := 0
var _newest_remote_frame := NONE
var _checksums: Array[Dictionary] = []


func start(own_slot: int, seed: int) -> void:
	slot = own_slot
	sim.reset(seed)
	_states[0] = sim.save()
	for frame in INPUT_DELAY_FRAMES:
		local_inputs[frame] = 0


# Stores the remote buttons of the frames first_frame, first_frame + 1 ... A frame that is known stays as it is.
func receive_remote(last_frame: int, buttons: Array) -> void:
	var first_frame := last_frame - buttons.size() + 1
	for index in buttons.size():
		_note_remote(first_frame + index, buttons[index])


# Runs one tick. Returns true when it simulated a frame. input_source is called with the frame that the new input counts for.
func tick(input_source: Callable) -> bool:
	_resolve_rollback()
	_verify_confirmed_frames()
	if is_finished or sim.is_over():
		return false
	var frame := sim.frames_done()
	if frame - (_confirmed_frame + 1) >= MAX_ROLLBACK_FRAMES:
		stalls += 1
		return false
	newest_local_frame = frame + INPUT_DELAY_FRAMES
	local_inputs[newest_local_frame] = input_source.call(newest_local_frame)
	max_depth = maxi(max_depth, frame - (_confirmed_frame + 1) + 1)
	_simulate_frame(frame)
	return true


# Returns the checksums that became ready ({frame, hash}) and forgets them.
func take_checksums() -> Array[Dictionary]:
	var ready := _checksums
	_checksums = []
	return ready


func local_buttons_between(first_frame: int, last_frame: int) -> Array:
	var buttons := []
	for frame in range(first_frame, last_frame + 1):
		buttons.append(local_inputs[frame])
	return buttons


func final_frame() -> int:
	return final_state[FightSim.FRAMES_DONE] - 1


func _note_remote(frame: int, buttons: int) -> void:
	if frame < 0 or remote_inputs.has(frame):
		return
	remote_inputs[frame] = buttons
	if frame > _newest_remote_frame:
		_newest_remote_frame = frame
		_last_remote_buttons = buttons
	while remote_inputs.has(_confirmed_frame + 1):
		_confirmed_frame += 1
	var is_wrong_guess: bool = frame < sim.frames_done() and _used_remote[frame] != buttons
	if is_wrong_guess and (_rollback_from == NONE or frame < _rollback_from):
		_rollback_from = frame


func _remote_for(frame: int) -> int:
	return remote_inputs.get(frame, _last_remote_buttons)


func _simulate_frame(frame: int) -> void:
	var own: int = local_inputs[frame]
	var remote := _remote_for(frame)
	_used_remote[frame] = remote
	if slot == 0:
		sim.step(own, remote)
	else:
		sim.step(remote, own)
	_states[frame + 1] = sim.save()
	_states.erase(frame + 1 - STATE_RING_FRAMES)


func _resolve_rollback() -> void:
	if _rollback_from == NONE:
		return
	var target := sim.frames_done()
	sim.load_state(_states[_rollback_from])
	for frame in range(_rollback_from, target):
		if sim.is_over():
			break
		_simulate_frame(frame)
	rollbacks += 1
	_rollback_from = NONE


# A frame is verified when both inputs are known and the frame is simulated. Its state is final then.
func _verify_confirmed_frames() -> void:
	var frame := _verified_frame + 1
	while not is_finished and frame <= _confirmed_frame and frame < sim.frames_done():
		var saved: PackedInt64Array = _states[frame + 1]
		if (frame + 1) % ProtocolCodec.CHECKSUM_INTERVAL_FRAMES == 0:
			_checksums.append({"frame": frame, "hash": FightSim.hash_of(saved)})
		if FightSim.is_over_state(saved):
			is_finished = true
			final_state = saved
		_verified_frame = frame
		frame += 1
