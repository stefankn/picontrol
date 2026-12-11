package control

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/ws2812"
)

var red = ws2812.RGB{R: 255}

func ledCfg(style string, mod func(*LEDsConfig)) LEDsConfig {
	c := ParseLEDs(config.Default().LEDs)
	c.Style, c.Color, c.Brightness, c.Speed = style, red, 100, 0
	if mod != nil {
		mod(&c)
	}
	return c
}

func at(frames int, perFrame float64) time.Duration {
	// Half a frame in, so rounding never lands on a frame boundary.
	return time.Duration((float64(frames) + 0.5) * perFrame * float64(time.Second))
}

func TestParseLEDs(t *testing.T) {
	c := config.Default().LEDs
	c.Color = "#0a1aFF"
	got := ParseLEDs(c)
	if got.Color != (ws2812.RGB{R: 0x0a, G: 0x1a, B: 0xff}) {
		t.Errorf("colour = %+v", got.Color)
	}
	if !slices.Equal(got.Order, []int{0, 1, 2, 3}) {
		t.Errorf("default order = %v", got.Order)
	}
	c.Positions = []int{2, 0, 3, 1}
	if got := ParseLEDs(c); !slices.Equal(got.Order, c.Positions) {
		t.Errorf("order = %v, want %v", got.Order, c.Positions)
	}
}

func TestSolid(t *testing.T) {
	c := ledCfg("solid", func(c *LEDsConfig) { c.Color = ws2812.RGB{R: 255, G: 101, B: 3}; c.Brightness = 50 })
	want := ws2812.RGB{R: 127, G: 50, B: 1} // truncated, like int(x * 0.5)
	for i, got := range Frame(c, 5*time.Second) {
		if got != want {
			t.Errorf("LED %d = %+v, want %+v", i, got, want)
		}
	}
	c.Brightness = 0
	for _, got := range Frame(c, 0) {
		if got != (ws2812.RGB{}) {
			t.Errorf("brightness 0 gives %+v", got)
		}
	}
}

func TestBreathing(t *testing.T) {
	for _, speed := range []struct {
		speed    int
		perFrame float64
	}{{0, 0.1}, {100, 0.001}} {
		c := ledCfg("breathing", func(c *LEDsConfig) { c.Speed = speed.speed })
		for _, tc := range []struct {
			frame int
			want  uint8
		}{{0, 0}, {50, 127}, {100, 255}, {150, 127}, {200, 0}} {
			got := Frame(c, at(tc.frame, speed.perFrame))
			if got[0].R != tc.want || got[3] != got[0] {
				t.Errorf("speed %d, frame %d: %+v, want R=%d on all", speed.speed, tc.frame, got, tc.want)
			}
		}
	}
}

func TestFlow(t *testing.T) {
	order := []int{2, 0, 3, 1}
	for _, style := range []string{"flow", "flow_reverse"} {
		c := ledCfg(style, func(c *LEDsConfig) { c.Order = order })
		want := slices.Clone(order)
		if style == "flow_reverse" {
			slices.Reverse(want)
		}
		for k := range 6 { // past one cycle of 4
			got := Frame(c, at(k, 0.5))
			for i, led := range got {
				lit := led != (ws2812.RGB{})
				if lit != (i == want[k%4]) {
					t.Errorf("%s frame %d: %+v, want only LED %d lit", style, k, got, want[k%4])
					break
				}
			}
		}
	}
}

func TestRainbow(t *testing.T) {
	c := ledCfg("rainbow", nil)
	// LED i sits 90° further round the hue circle than LED i-1.
	got := Frame(c, at(0, 0.1))
	want := []ws2812.RGB{hsv(0, 1), hsv(90, 1), hsv(180, 1), hsv(270, 1)}
	if !slices.Equal(got, want) {
		t.Errorf("frame 0 = %+v, want %+v", got, want)
	}
	// 30 frames later everything has moved on by 30°.
	if got, want := Frame(c, at(30, 0.1))[0], hsv(30, 1); got != want {
		t.Errorf("frame 30 LED 0 = %+v, want %+v", got, want)
	}
	rev := Frame(ledCfg("rainbow_reverse", nil), at(0, 0.1))
	if rev[3] != hsv(0, 1) || rev[0] != hsv(270, 1) {
		t.Errorf("rainbow_reverse = %+v", rev)
	}
	c.Order = []int{1, 0, 2, 3}
	if got := Frame(c, at(0, 0.1)); got[1] != hsv(0, 1) || got[0] != hsv(90, 1) {
		t.Errorf("custom order: %+v", got)
	}
}

func TestHueCycle(t *testing.T) {
	c := ledCfg("hue_cycle", func(c *LEDsConfig) { c.Speed = 100; c.Brightness = 50 })
	got := Frame(c, at(120, 0.005))
	for _, led := range got {
		if led != hsv(120, 0.5) {
			t.Fatalf("frame 120 = %+v, want all %+v", got, hsv(120, 0.5))
		}
	}
	if hsv(120, 0.5) != (ws2812.RGB{G: 127}) {
		t.Errorf("hsv(120, 0.5) = %+v", hsv(120, 0.5))
	}
}

func TestHSV(t *testing.T) {
	for h, want := range map[float64]ws2812.RGB{
		0: {R: 255}, 60: {R: 255, G: 255}, 120: {G: 255}, 180: {G: 255, B: 255},
		240: {B: 255}, 300: {R: 255, B: 255}, 360: {R: 255}, 450: {R: 127, G: 255},
	} {
		if got := hsv(h, 1); got != want {
			t.Errorf("hsv(%v) = %+v, want %+v", h, got, want)
		}
	}
}

// fakeStrip records the frames shown.
type fakeStrip struct {
	mu     sync.Mutex
	count  int
	frames [][]ws2812.RGB
	closed bool
}

func (s *fakeStrip) Show(c []ws2812.RGB) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("closed")
	}
	if len(c) != s.count {
		return fmt.Errorf("%d colours for %d LEDs", len(c), s.count)
	}
	s.frames = append(s.frames, slices.Clone(c))
	return nil
}

func (s *fakeStrip) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *fakeStrip) state() (n int, last []ws2812.RGB, closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.frames) > 0 {
		last = s.frames[len(s.frames)-1]
	}
	return len(s.frames), last, s.closed
}

type ledRig struct {
	t       *testing.T
	store   *config.Store
	mu      sync.Mutex
	strips  []*fakeStrip
	openErr error
	cancel  context.CancelFunc
	done    chan struct{}
}

func newLEDRig(t *testing.T, edit func(*config.LEDs)) *ledRig {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &ledRig{t: t, store: store}
	r.update(edit)
	l := &LEDs{
		Open: func(dev string, count int) (Strip, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.openErr != nil {
				return nil, r.openErr
			}
			s := &fakeStrip{count: count}
			r.strips = append(r.strips, s)
			return s, nil
		},
		Tick:          time.Millisecond,
		RetryInterval: 5 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	go func() { l.Run(ctx, store); close(r.done) }()
	t.Cleanup(r.stop)
	return r
}

func (r *ledRig) update(edit func(*config.LEDs)) {
	r.t.Helper()
	if edit == nil {
		return
	}
	if _, err := r.store.Update(func(c *config.Config) error { edit(&c.LEDs); return nil }); err != nil {
		r.t.Fatal(err)
	}
}

func (r *ledRig) stop() {
	if r.cancel != nil {
		r.cancel()
		<-r.done
		r.cancel = nil
	}
}

func (r *ledRig) strip(i int) *fakeStrip {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < len(r.strips) {
		return r.strips[i]
	}
	return nil
}

func (r *ledRig) waitFor(what string, cond func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	r.t.Fatal("timed out waiting for " + what)
}

func dark(c []ws2812.RGB) bool {
	return len(c) > 0 && !slices.ContainsFunc(c, func(x ws2812.RGB) bool { return x != ws2812.RGB{} })
}

func TestLEDsRun(t *testing.T) {
	r := newLEDRig(t, func(c *config.LEDs) { c.Style = "rainbow"; c.Brightness = 100 })
	r.waitFor("frames", func() bool { s := r.strip(0); return s != nil && func() bool { n, _, _ := s.state(); return n > 5 }() })

	// Disabled: one dark frame, then closed.
	r.update(func(c *config.LEDs) { c.Enable = false })
	r.waitFor("close", func() bool { _, _, closed := r.strip(0).state(); return closed })
	if _, last, _ := r.strip(0).state(); !dark(last) {
		t.Errorf("last frame before close = %+v, want dark", last)
	}

	// Enabled again: a new strip.
	r.update(func(c *config.LEDs) { c.Enable = true })
	r.waitFor("reopen", func() bool { return r.strip(1) != nil })

	// A count change: the old strip is darkened with its own count, then a
	// new one is opened with the new count.
	r.update(func(c *config.LEDs) { c.Count = 6; c.Positions = nil })
	r.waitFor("reopen with 6", func() bool { s := r.strip(2); return s != nil && s.count == 6 })
	if _, last, closed := r.strip(1).state(); !closed || !dark(last) || len(last) != 4 {
		t.Errorf("old strip: closed %v, last %+v", closed, last)
	}
	r.waitFor("6-LED frames", func() bool { n, _, _ := r.strip(2).state(); return n > 0 })

	// Stop: dark, then closed.
	r.stop()
	if _, last, closed := r.strip(2).state(); !closed || !dark(last) {
		t.Errorf("after stop: closed %v, last %+v", closed, last)
	}
}

func TestLEDsDisabledNeverOpens(t *testing.T) {
	r := newLEDRig(t, func(c *config.LEDs) { c.Enable = false })
	time.Sleep(20 * time.Millisecond)
	if r.strip(0) != nil {
		t.Error("SPI opened while the LEDs are disabled")
	}
}

func TestLEDsRetryOpen(t *testing.T) {
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	fail := true
	opened := make(chan struct{})
	l := &LEDs{
		Open: func(dev string, count int) (Strip, error) {
			mu.Lock()
			defer mu.Unlock()
			if fail {
				fail = false // succeed on the retry
				return nil, errors.New("no such file")
			}
			close(opened)
			return &fakeStrip{count: count}, nil
		},
		Tick:          time.Millisecond,
		RetryInterval: 5 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { l.Run(ctx, store); close(done) }()
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Error("open not retried")
	}
	cancel()
	<-done
}
