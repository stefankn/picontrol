package oled

import (
	"image"
	"sync"
	"time"

	"github.com/stefankn/picontrol/internal/config"
)

// How scrolling text moves: it waits scrollPause at the start, runs left at
// scrollSpeed until its start is back at the left edge, with scrollGap
// pixels between its end and its start, and waits again.
const (
	scrollPause = 2 * time.Second
	scrollSpeed = 25 // pixels a second
	scrollGap   = 24 // pixels
	// shrinkMin is the smallest size shrink goes to: below it, text breaks
	// up on the 1-bit screen.
	shrinkMin = 10
)

// textBox returns the columns a text element may use. With W, it is X to
// X+W. Without, it is the room the alignment leaves: X to the right edge
// for left, the left edge to X for right, and as far as both sides of X
// allow for center.
func textBox(e config.OLEDElement) image.Rectangle {
	if e.W > 0 {
		return image.Rect(e.X, 0, e.X+e.W, Height)
	}
	switch e.Align {
	case "center":
		m := min(e.X, Width-e.X)
		return image.Rect(e.X-m, 0, e.X+m, Height)
	case "right":
		return image.Rect(0, 0, e.X, Height)
	}
	return image.Rect(e.X, 0, Width, Height)
}

// drawText draws the text of element e, s with its placeholders filled in,
// since after its animation started. It returns whether the text moves:
// a scrolling text that doesn't fit its box.
func drawText(c canvas, e config.OLEDElement, s string, since time.Duration) (moving bool) {
	box := textBox(e)
	size := e.Size
	tw := textWidth(size, s)

	switch e.Overflow {
	case "scroll":
		if tw > box.Dx() {
			x := box.Min.X - scrollOffset(since, tw+scrollGap)
			c.textIn(box, x, e.Y, size, s)
			c.textIn(box, x+tw+scrollGap, e.Y, size, s)
			return true
		}
	case "shrink":
		for size > shrinkMin && tw > box.Dx() {
			size--
			tw = textWidth(size, s)
		}
	}

	// Clipped text without a box of its own draws as it always has, up to
	// the screen's edges.
	clip := box
	if e.W == 0 && (e.Overflow == "" || e.Overflow == "clip") {
		clip = image.Rect(0, 0, Width, Height)
	}
	c.textIn(clip, alignedX(e, box, tw), e.Y, size, s)
	return false
}

// alignedX returns where text tw wide starts.
func alignedX(e config.OLEDElement, box image.Rectangle, tw int) int {
	if e.W == 0 {
		switch e.Align {
		case "center":
			return e.X - tw/2
		case "right":
			return e.X - tw
		}
		return e.X
	}
	switch e.Align {
	case "center":
		return box.Min.X + (box.Dx()-tw)/2
	case "right":
		return box.Max.X - tw
	}
	return box.Min.X
}

// scrollOffset returns how far scrolling text has moved left, since after
// its animation started; cycle is its width plus the gap, the distance
// after which it looks as it did at the start.
func scrollOffset(since time.Duration, cycle int) int {
	if since < 0 || cycle <= 0 {
		return 0
	}
	run := time.Duration(cycle) * time.Second / scrollSpeed
	p := since % (scrollPause + run)
	if p < scrollPause {
		return 0
	}
	return int((p - scrollPause) * scrollSpeed / time.Second)
}

// Motion remembers when each text on a custom page last changed, so that
// scrolling starts again from the beginning for a new text, such as a new
// song, and when the page is shown again. It is safe for several
// goroutines. A nil *Motion starts every text at page time 0.
type Motion struct {
	mu sync.Mutex
	m  map[motionKey]motionEntry
}

type motionKey struct {
	page  string
	index int
}

type motionEntry struct {
	text  string
	start time.Duration // page time when the text was first drawn
}

// NewMotion returns an empty Motion.
func NewMotion() *Motion { return &Motion{m: map[motionKey]motionEntry{}} }

// since returns how long element index of page has shown text at page
// time t.
func (m *Motion) since(page string, index int, text string, t time.Duration) time.Duration {
	if m == nil {
		return t
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := motionKey{page, index}
	e, ok := m.m[k]
	if !ok || e.text != text || t < e.start {
		e = motionEntry{text: text, start: t}
		m.m[k] = e
	}
	return t - e.start
}
