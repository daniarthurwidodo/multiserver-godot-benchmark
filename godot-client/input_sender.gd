class_name InputSender
# Decides which frames each input packet carries. The newest packet repeats the last 4 frames.
# The SPEC has no ack for input packets. When 4 packets in a row are lost, the other player misses a frame
# for ever and both players wait for each other. The sender cannot see this, but it can see that it waits.
# While it waits, it sends one extra packet each tick. The extra packets walk over the last
# CATCH_UP_WINDOW_FRAMES frames, 4 frames at a time, so the missing frame arrives again.

# The other player misses frames up to MAX_ROLLBACK_FRAMES + INPUT_DELAY_FRAMES behind our newest frame, twice that
# when both wait. The window adds a margin for packets in flight.
const CATCH_UP_WINDOW_FRAMES := 48

var _rotation := 0


# Returns a list of [first_frame, last_frame] spans, at most INPUT_REDUNDANCY_MAX frames each.
func spans(newest_frame: int, is_waiting: bool) -> Array:
	var width := ProtocolCodec.INPUT_REDUNDANCY_MAX
	var list := [[maxi(0, newest_frame - width + 1), newest_frame]]
	if not is_waiting:
		return list
	var window_start := maxi(0, newest_frame - CATCH_UP_WINDOW_FRAMES + 1)
	var first := window_start + (_rotation * width) % (newest_frame - window_start + 1)
	_rotation += 1
	list.append([first, mini(first + width - 1, newest_frame)])
	return list
