package control

import "time"

// The button gestures, as config.ButtonGestures names them.
const (
	GestureClick             = "click"
	GestureDoubleClick       = "double_click"
	GestureLongPress         = "long_press"
	GestureLongPressReleased = "long_press_released"
)

// Gestures turns the presses and releases of one button into gestures,
// with SunFounder's timings (docs/research.md, "Power button"):
//
//   - click: a short press, reported once DoubleClick has passed after the
//     release without another press;
//   - double_click: a second press within DoubleClick of a click's release,
//     reported when it is released;
//   - long_press: the button held for LongPress, reported once while held;
//   - long_press_released: the release after a long press, whatever its
//     length.
//
// It only keeps state: the caller passes the times and, between events,
// calls Fire when Deadline is reached. It is not safe for concurrent use.
type Gestures struct {
	DoubleClick time.Duration
	LongPress   time.Duration

	pressed  bool
	pressAt  time.Time
	longSent bool // long_press was reported for this press
	double   bool // this press is the second of a double click

	clickPending bool
	clickAt      time.Time // when the pending click is reported
}

// NewGestures returns Gestures with SunFounder's timings: 250 ms for a
// double click, 2 s for a long press.
func NewGestures() *Gestures {
	return &Gestures{DoubleClick: 250 * time.Millisecond, LongPress: 2 * time.Second}
}

// Press records the button going down at now.
func (g *Gestures) Press(now time.Time) {
	if g.pressed {
		return
	}
	g.pressed, g.pressAt, g.longSent = true, now, false
	if g.clickPending && now.Before(g.clickAt) {
		g.clickPending, g.double = false, true
	}
}

// Release records the button coming up at now and returns the gestures it
// completes. A long press is reported here too if Fire had not yet seen it,
// so long_press_released never comes without long_press.
func (g *Gestures) Release(now time.Time) []string {
	if !g.pressed {
		return nil
	}
	g.pressed = false
	double := g.double
	g.double = false
	switch {
	case g.longSent:
		return []string{GestureLongPressReleased}
	case now.Sub(g.pressAt) >= g.LongPress:
		g.longSent = true
		return []string{GestureLongPress, GestureLongPressReleased}
	case double:
		return []string{GestureDoubleClick}
	default:
		g.clickPending, g.clickAt = true, now.Add(g.DoubleClick)
		return nil
	}
}

// Deadline returns when Fire next has a gesture to report; ok is false
// when nothing is pending.
func (g *Gestures) Deadline() (t time.Time, ok bool) {
	switch {
	case g.pressed && !g.longSent:
		return g.pressAt.Add(g.LongPress), true
	case g.clickPending:
		return g.clickAt, true
	}
	return time.Time{}, false
}

// Fire returns the gestures that are due at now: a long press still held,
// or a click no second press followed.
func (g *Gestures) Fire(now time.Time) []string {
	switch {
	case g.pressed && !g.longSent && now.Sub(g.pressAt) >= g.LongPress:
		g.longSent = true
		return []string{GestureLongPress}
	case g.clickPending && !now.Before(g.clickAt):
		g.clickPending = false
		return []string{GestureClick}
	}
	return nil
}

// Reset forgets any press in progress and any pending click, as after lost
// events or a reopened device.
func (g *Gestures) Reset() {
	*g = Gestures{DoubleClick: g.DoubleClick, LongPress: g.LongPress}
}
