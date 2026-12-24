class_name FightBot
# Scripted inputs for tests and for the `auto` option. The buttons depend on the slot and the frame only,
# so a run is the same each time. Script a and script b differ. Both walk to the other fighter, then attack.
# Script a attacks more often. FORWARD and BACK become left or right by slot, so the fighters meet in any slot.

const SEGMENT_FRAMES := 15
const SCRIPT_A := "a"
const SCRIPT_B := "b"
const FORWARD := 16
const BACK := 32
const JUMP := FightSim.BUTTON_JUMP
const ATTACK := FightSim.BUTTON_ATTACK
const IDLE := 0
const ACTION_MASK := JUMP | ATTACK
const PATTERNS := {
	SCRIPT_A: [FORWARD, FORWARD, FORWARD, ATTACK, ATTACK, ATTACK | JUMP, ATTACK, ATTACK, BACK | ATTACK, ATTACK, FORWARD | ATTACK, ATTACK],
	SCRIPT_B: [FORWARD, FORWARD, IDLE, ATTACK, IDLE, ATTACK | JUMP, IDLE, ATTACK, IDLE, FORWARD | ATTACK, BACK, ATTACK],
}


static func buttons(script_name: String, slot: int, frame: int) -> int:
	var pattern: Array = PATTERNS[script_name]
	var wanted: int = pattern[(frame / SEGMENT_FRAMES) % pattern.size()]
	var forward := FightSim.BUTTON_RIGHT if slot == 0 else FightSim.BUTTON_LEFT
	var back := FightSim.BUTTON_LEFT if slot == 0 else FightSim.BUTTON_RIGHT
	var moves := (forward if wanted & FORWARD != 0 else 0) | (back if wanted & BACK != 0 else 0)
	return (wanted & ACTION_MASK) | moves


static func is_script(script_name: String) -> bool:
	return PATTERNS.has(script_name)
