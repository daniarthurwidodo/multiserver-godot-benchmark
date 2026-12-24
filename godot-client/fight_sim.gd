class_name FightSim
# Deterministic 2D fighter for two players. Integers only (1 unit = 1/256 m, SPEC section 2).
# The state is one flat array, so a save is a copy and a hash is a walk over the array.
# Layout: [frames_done, then for slot 0 and slot 1: x, y, vy, health, attack_timer].

const PLAYERS := 2
const FRAMES_DONE := 0
const FIELD_X := 0
const FIELD_Y := 1
const FIELD_VY := 2
const FIELD_HEALTH := 3
const FIELD_ATTACK_TIMER := 4
const FIELDS_PER_FIGHTER := 5
const STATE_SIZE := 1 + PLAYERS * FIELDS_PER_FIGHTER

const BUTTON_LEFT := 1
const BUTTON_RIGHT := 2
const BUTTON_JUMP := 4
const BUTTON_ATTACK := 8

const ARENA_WIDTH := 3072
const START_X := [768, 2304]
const START_JITTER := 256
const MOVE_SPEED := 16
const JUMP_SPEED := 40
const GRAVITY := 3
const MAX_HEALTH := 100
const ATTACK_FRAMES := 20
const ATTACK_HIT_TIMER := 12
const ATTACK_REACH := 384
const ATTACK_HEIGHT := 256
const ATTACK_DAMAGE := 10
const MATCH_FRAMES := 600

const XORSHIFT_SEED := 2463534242
const FNV_OFFSET := 2166136261
const FNV_PRIME := 16777619
const U32_MASK := 0xFFFFFFFF
const BYTE_MASK := 0xFF
const BITS_PER_BYTE := 8
const BYTES_PER_U32 := 4

var state := PackedInt64Array()


func _init() -> void:
	state.resize(STATE_SIZE)


# The seed is the start value of xorshift32. It only sets the start positions.
func reset(seed: int) -> void:
	var random := seed & U32_MASK
	if random == 0:
		random = XORSHIFT_SEED
	state.fill(0)
	for slot in PLAYERS:
		random = next_random(random)
		var offset: int = random % START_JITTER
		_write(slot, FIELD_X, START_X[slot] + offset if slot == 0 else START_X[slot] - offset)
		_write(slot, FIELD_HEALTH, MAX_HEALTH)


func step(buttons_slot0: int, buttons_slot1: int) -> void:
	var buttons := [buttons_slot0, buttons_slot1]
	for slot in PLAYERS:
		_apply_buttons(slot, buttons[slot])
		_integrate(slot)
	var damage := [_hit_damage(0), _hit_damage(1)]
	for slot in PLAYERS:
		var health: int = _read(slot, FIELD_HEALTH)
		_write(slot, FIELD_HEALTH, maxi(0, health - damage[PLAYERS - 1 - slot]))
		_write(slot, FIELD_ATTACK_TIMER, maxi(0, _read(slot, FIELD_ATTACK_TIMER) - 1))
	state[FRAMES_DONE] += 1


func save() -> PackedInt64Array:
	return state.duplicate()


func load_state(saved: PackedInt64Array) -> void:
	state = saved.duplicate()


func frames_done() -> int:
	return state[FRAMES_DONE]


func is_over() -> bool:
	return is_over_state(state)


func fighter_value(slot: int, field: int) -> int:
	return _read(slot, field)


static func is_over_state(saved: PackedInt64Array) -> bool:
	var health0: int = saved[_index(0, FIELD_HEALTH)]
	var health1: int = saved[_index(1, FIELD_HEALTH)]
	return health0 == 0 or health1 == 0 or saved[FRAMES_DONE] >= MATCH_FRAMES


# More health wins. A tie goes to slot 0.
static func winner_of(saved: PackedInt64Array) -> int:
	return 0 if saved[_index(0, FIELD_HEALTH)] >= saved[_index(1, FIELD_HEALTH)] else 1


# FNV-1a 32 over every state value as u32 little-endian, in array order.
static func hash_of(saved: PackedInt64Array) -> int:
	var bytes := PackedByteArray()
	for value in saved:
		for byte_index in BYTES_PER_U32:
			bytes.append((value >> (BITS_PER_BYTE * byte_index)) & BYTE_MASK)
	return fnv1a(bytes)


static func fnv1a(bytes: PackedByteArray) -> int:
	var hash := FNV_OFFSET
	for byte in bytes:
		hash = ((hash ^ byte) * FNV_PRIME) & U32_MASK
	return hash


static func next_random(value: int) -> int:
	value = (value ^ (value << 13)) & U32_MASK
	value = value ^ (value >> 17)
	return (value ^ (value << 5)) & U32_MASK


static func _index(slot: int, field: int) -> int:
	return 1 + slot * FIELDS_PER_FIGHTER + field


func _read(slot: int, field: int) -> int:
	return state[_index(slot, field)]


func _write(slot: int, field: int, value: int) -> void:
	state[_index(slot, field)] = value


func _apply_buttons(slot: int, buttons: int) -> void:
	var direction := int(buttons & BUTTON_RIGHT != 0) - int(buttons & BUTTON_LEFT != 0)
	_write(slot, FIELD_X, clampi(_read(slot, FIELD_X) + direction * MOVE_SPEED, 0, ARENA_WIDTH))
	if buttons & BUTTON_JUMP != 0 and _read(slot, FIELD_Y) == 0:
		_write(slot, FIELD_VY, JUMP_SPEED)
	if buttons & BUTTON_ATTACK != 0 and _read(slot, FIELD_ATTACK_TIMER) == 0:
		_write(slot, FIELD_ATTACK_TIMER, ATTACK_FRAMES)


func _integrate(slot: int) -> void:
	var height: int = _read(slot, FIELD_Y) + _read(slot, FIELD_VY)
	if height <= 0:
		_write(slot, FIELD_Y, 0)
		_write(slot, FIELD_VY, 0)
		return
	_write(slot, FIELD_Y, height)
	_write(slot, FIELD_VY, _read(slot, FIELD_VY) - GRAVITY)


# Damage that the attack of this slot does to the other fighter in this frame.
func _hit_damage(slot: int) -> int:
	if _read(slot, FIELD_ATTACK_TIMER) != ATTACK_HIT_TIMER:
		return 0
	var other := PLAYERS - 1 - slot
	var distance_x := absi(_read(slot, FIELD_X) - _read(other, FIELD_X))
	var distance_y := absi(_read(slot, FIELD_Y) - _read(other, FIELD_Y))
	return ATTACK_DAMAGE if distance_x <= ATTACK_REACH and distance_y <= ATTACK_HEIGHT else 0
