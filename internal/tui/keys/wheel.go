package keys

import "time"

// WheelBurst is the longest gap between two wheel events of one burst.
const WheelBurst = 150 * time.Millisecond

// WheelMaxFactor bounds the acceleration: a burst scrolls at most this many
// times tui.scroll_speed rows per event.
const WheelMaxFactor = 3

// WheelStep returns the number of rows to scroll for the wheel event received
// at now, and the position n of that event in its burst. prev is the time of
// the previous wheel event (the zero time for none) and count its position in
// its burst.
//
// With accel off every event scrolls speed rows (Requirement 21.95). With accel
// on, the n-th event of a burst scrolls min(n, 3*speed) rows, so the first
// event scrolls 1 row. A burst continues while events come less than 150 ms
// apart; after a longer gap the next event is the first of a new burst
// (Requirement 21.94). speed below 1 counts as 1.
func WheelStep(prev, now time.Time, count, speed int, accel bool) (rows, n int) {
	speed = max(speed, 1)
	n = 1
	if !prev.IsZero() && count > 0 {
		if gap := now.Sub(prev); gap >= 0 && gap < WheelBurst {
			n = count + 1
		}
	}
	if !accel {
		return speed, n
	}
	return min(n, WheelMaxFactor*speed), n
}
