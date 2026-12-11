package control

import (
	"slices"
	"testing"
	"time"
)

func TestGestures(t *testing.T) {
	const ms = time.Millisecond
	// Each step is an action at a time in ms: "down", "up", "fire" (called
	// at the deadline, which must be at that time) or "reset". want lists
	// the gestures reported over the whole sequence.
	type step struct {
		at     time.Duration
		action string
	}
	for _, tc := range []struct {
		name  string
		steps []step
		want  []string
	}{
		{"click",
			[]step{{0, "down"}, {100, "up"}, {350, "fire"}},
			[]string{"click"}},
		{"double click",
			[]step{{0, "down"}, {100, "up"}, {200, "down"}, {300, "up"}},
			[]string{"double_click"}},
		{"two slow clicks",
			[]step{{0, "down"}, {100, "up"}, {350, "fire"}, {400, "down"}, {500, "up"}, {750, "fire"}},
			[]string{"click", "click"}},
		{"second press just too late",
			[]step{{0, "down"}, {100, "up"}, {350, "fire"}, {350, "down"}, {400, "up"}, {650, "fire"}},
			[]string{"click", "click"}},
		{"long press",
			[]step{{0, "down"}, {2000, "fire"}, {2500, "up"}},
			[]string{"long_press", "long_press_released"}},
		{"very long press",
			[]step{{0, "down"}, {2000, "fire"}, {9000, "up"}},
			[]string{"long_press", "long_press_released"}},
		{"release before the timer fired",
			[]step{{0, "down"}, {2100, "up"}},
			[]string{"long_press", "long_press_released"}},
		{"double click held long",
			[]step{{0, "down"}, {100, "up"}, {200, "down"}, {2200, "fire"}, {2300, "up"}},
			[]string{"long_press", "long_press_released"}},
		{"reset drops a pending click",
			[]step{{0, "down"}, {100, "up"}, {150, "reset"}},
			nil},
		{"reset drops a press",
			[]step{{0, "down"}, {150, "reset"}, {300, "up"}},
			nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			g := NewGestures()
			var got []string
			for _, s := range tc.steps {
				now := start.Add(s.at * ms)
				switch s.action {
				case "down":
					g.Press(now)
				case "up":
					got = append(got, g.Release(now)...)
				case "reset":
					g.Reset()
				case "fire":
					d, ok := g.Deadline()
					if !ok || !d.Equal(now) {
						t.Fatalf("at %v: deadline %v, %v; want %v", s.at*ms, d.Sub(start), ok, s.at*ms)
					}
					if early := g.Fire(now.Add(-ms)); early != nil {
						t.Fatalf("at %v: Fire 1 ms early gave %v", s.at*ms, early)
					}
					got = append(got, g.Fire(now)...)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
			if d, ok := g.Deadline(); ok {
				t.Errorf("deadline still pending at %v", d.Sub(start))
			}
		})
	}
}
