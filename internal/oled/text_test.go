package oled

import (
	"image"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
)

func TestScrollOffset(t *testing.T) {
	const cycle = 125 // 5 s of running at 25 px/s
	sec := func(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }
	for _, tc := range []struct {
		since time.Duration
		want  int
	}{
		{0, 0},
		{sec(1.9), 0},     // the first pause
		{sec(2), 0},       // starts running
		{sec(3), 25},      // 1 s in
		{sec(6.96), 124},  // nearly round
		{sec(7), 0},       // back at the start: the pause again
		{sec(8.9), 0},     // still pausing
		{sec(10), 25},     // the second run
		{-time.Second, 0}, // before the start
	} {
		if got := scrollOffset(tc.since, cycle); got != tc.want {
			t.Errorf("scrollOffset(%v) = %d, want %d", tc.since, got, tc.want)
		}
	}
}

func TestTextBox(t *testing.T) {
	for _, tc := range []struct {
		e    el
		want image.Rectangle
	}{
		{el{X: 10}, image.Rect(10, 0, 128, 64)},
		{el{X: 10, Align: "left"}, image.Rect(10, 0, 128, 64)},
		{el{X: 100, Align: "right"}, image.Rect(0, 0, 100, 64)},
		{el{X: 64, Align: "center"}, image.Rect(0, 0, 128, 64)},
		{el{X: 30, Align: "center"}, image.Rect(0, 0, 60, 64)},
		{el{X: 100, Align: "center"}, image.Rect(72, 0, 128, 64)},
		{el{X: 24, W: 80, Align: "right"}, image.Rect(24, 0, 104, 64)},
	} {
		if got := textBox(tc.e); got != tc.want {
			t.Errorf("textBox(%+v) = %v, want %v", tc.e, got, tc.want)
		}
	}
}

func TestMotion(t *testing.T) {
	m := NewMotion()
	if got := m.since("p", 0, "A", 5*time.Second); got != 0 {
		t.Errorf("first draw: %v", got)
	}
	if got := m.since("p", 0, "A", 8*time.Second); got != 3*time.Second {
		t.Errorf("same text: %v", got)
	}
	if got := m.since("p", 1, "A", 8*time.Second); got != 0 {
		t.Errorf("another element: %v", got)
	}
	if got := m.since("p", 0, "B", 9*time.Second); got != 0 {
		t.Errorf("new text: %v", got)
	}
	if got := m.since("p", 0, "B", time.Second); got != 0 {
		t.Errorf("page shown again: %v", got)
	}
	if got := m.since("p", 0, "B", 2*time.Second); got != time.Second {
		t.Errorf("after the page was shown again: %v", got)
	}
	var none *Motion
	if got := none.since("p", 0, "A", 4*time.Second); got != 4*time.Second {
		t.Errorf("nil Motion: %v", got)
	}
}

func TestScrollingPages(t *testing.T) {
	const title = "Something About Us (Love Theme)"
	scrolling := page(text(0, 20, 14, "", title))
	scrolling["p"].Elements[0].Overflow = "scroll"
	cycle := textWidth(14, title) + scrollGap
	// Where the text's end, the gap and its start are all on screen.
	wrapAt := scrollPause + time.Duration(cycle-60)*time.Second/scrollSpeed

	short := page(text(64, 20, 14, "center", "Short"))
	short["p"].Elements[0].Overflow = "scroll"

	box := page(
		el{Type: "icon", X: 0, Y: 0, Icon: "fan"},
		el{Type: "text", X: 26, Y: 6, W: 102, Size: 14, Text: title, Overflow: "scroll"},
		el{Type: "text", X: 26, Y: 30, W: 102, Size: 12, Align: "center", Text: "centre"},
		el{Type: "text", X: 26, Y: 48, W: 60, Size: 12, Align: "right", Text: "clipped on the left"},
	)
	shrink := page(
		el{Type: "text", X: 64, Y: 0, Size: 16, Align: "center", Text: "radio-pi.local", Overflow: "shrink"},
		el{Type: "text", X: 0, Y: 30, Size: 16, Text: "a much too long line to fit at all", Overflow: "shrink"},
	)

	for _, tc := range []struct {
		name   string
		pages  map[string]config.OLEDCustomPage
		t      time.Duration
		moving bool
	}{
		{"custom-scroll-start", scrolling, 0, true},
		{"custom-scroll-mid", scrolling, scrollPause + 2*time.Second, true},
		{"custom-scroll-wrap", scrolling, wrapAt, true},
		{"custom-scroll-fits", short, 5 * time.Second, false},
		{"custom-box", box, scrollPause + time.Second, true},
		{"custom-shrink", shrink, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, moving := RenderFrame("custom:p", sample(), Options{Scroll: time.Second, Custom: tc.pages}, tc.t)
			if moving != tc.moving {
				t.Errorf("moving = %v, want %v", moving, tc.moving)
			}
			golden(t, tc.name, ASCII(img))
		})
	}
}

func TestScrollRestartsOnNewText(t *testing.T) {
	pages := page(el{Type: "text", X: 0, Y: 20, Size: 14, Text: "{var:title}", Overflow: "scroll"})
	opt := Options{Scroll: time.Second, Custom: pages, Motion: NewMotion()}
	s := sample()
	s.Vars = map[string]string{"title": "The first song with a long title"}
	start := Render("custom:p", s, opt, 0)
	if later := Render("custom:p", s, opt, 4*time.Second); ASCII(later) == ASCII(start) {
		t.Fatal("the title didn't scroll")
	}
	s.Vars = map[string]string{"title": "The second song, also with a long title"}
	got := Render("custom:p", s, opt, 5*time.Second)
	want := Render("custom:p", s, Options{Scroll: time.Second, Custom: pages}, 0)
	if ASCII(got) != ASCII(want) {
		t.Error("a new title didn't start from the beginning")
	}
}
