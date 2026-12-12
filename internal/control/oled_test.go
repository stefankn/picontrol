package control

import (
	"bytes"
	"context"
	"errors"
	"image"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
)

// fakeDisplay records what the OLED controller does to the panel.
type fakeDisplay struct {
	mu       sync.Mutex
	last     *image.Gray
	shows    int
	on       bool
	rotation int
	closed   bool
}

func (d *fakeDisplay) Show(img *image.Gray) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return errors.New("closed")
	}
	d.last, d.shows = img, d.shows+1
	return nil
}
func (d *fakeDisplay) SetRotation(r int) { d.mu.Lock(); d.rotation = r; d.mu.Unlock() }
func (d *fakeDisplay) On() error         { d.mu.Lock(); d.on = true; d.mu.Unlock(); return nil }
func (d *fakeDisplay) Off() error        { d.mu.Lock(); d.on = false; d.mu.Unlock(); return nil }
func (d *fakeDisplay) Close() error      { d.mu.Lock(); d.closed = true; d.mu.Unlock(); return nil }

func (d *fakeDisplay) state() (last *image.Gray, on, closed bool, rotation int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.last, d.on, d.closed, d.rotation
}

// A snapshot without IPs or disks, so every page looks the same at any t.
func fixedSnapshot() oled.Snapshot {
	s := oled.Unknown()
	s.CPUPercent, s.TempC = 7, 45
	return s
}

func page(name string) *image.Gray {
	return oled.Render(name, fixedSnapshot(), oled.Options{Scroll: 3 * time.Second}, 0)
}

func blankImage(img *image.Gray) bool {
	return img != nil && !bytes.ContainsFunc(img.Pix, func(r rune) bool { return r != 0 })
}

type oledRig struct {
	t       *testing.T
	store   *config.Store
	o       *OLED
	mu      sync.Mutex
	disps   []*fakeDisplay
	openErr error
	cancel  context.CancelFunc
	done    chan struct{}
}

func newOLEDRig(t *testing.T, edit func(*config.OLED)) *oledRig {
	t.Helper()
	store, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &oledRig{t: t, store: store}
	r.update(func(c *config.OLED) {
		c.Pages = []string{"performance", "disk", "mix"}
		c.SleepTimeoutS = 0
		if edit != nil {
			edit(c)
		}
	})
	r.o = &OLED{
		Open: func(bus, addr int) (Display, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.openErr != nil {
				return nil, r.openErr
			}
			d := &fakeDisplay{on: true} // the init sequence switches it on
			r.disps = append(r.disps, d)
			return d, nil
		},
		Sample:        fixedSnapshot,
		Tick:          2 * time.Millisecond,
		RetryInterval: 5 * time.Millisecond,
	}
	return r
}

func (r *oledRig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	go func() { r.o.Run(ctx, r.store); close(r.done) }()
	r.t.Cleanup(r.stop)
}

func (r *oledRig) stop() {
	if r.cancel != nil {
		r.cancel()
		<-r.done
		r.cancel = nil
	}
}

func (r *oledRig) update(edit func(*config.OLED)) {
	r.t.Helper()
	if _, err := r.store.Update(func(c *config.Config) error { edit(&c.OLED); return nil }); err != nil {
		r.t.Fatal(err)
	}
}

func (r *oledRig) display(i int) *fakeDisplay {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < len(r.disps) {
		return r.disps[i]
	}
	return nil
}

func (r *oledRig) waitFor(what string, cond func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	r.t.Fatal("timed out waiting for " + what)
}

// waitPage waits until display 0 shows the page.
func (r *oledRig) waitPage(name string) {
	r.t.Helper()
	want := page(name)
	r.waitFor("page "+name, func() bool {
		d := r.display(0)
		if d == nil {
			return false
		}
		last, _, _, _ := d.state()
		return last != nil && bytes.Equal(last.Pix, want.Pix)
	})
}

func TestOLEDPaging(t *testing.T) {
	r := newOLEDRig(t, nil)
	r.start()
	r.waitPage("performance")
	time.Sleep(20 * time.Millisecond) // pages don't move by themselves
	r.waitPage("performance")

	r.o.Next()
	r.waitPage("disk")
	r.o.Next()
	r.waitPage("mix")
	r.o.Next() // wraps around
	r.waitPage("performance")
	r.o.Prev() // and back
	r.waitPage("mix")
}

func TestOLEDSleepAndWake(t *testing.T) {
	r := newOLEDRig(t, func(c *config.OLED) { c.SleepTimeoutS = 1 })
	r.start()
	r.waitPage("performance")
	d := r.display(0)

	r.waitFor("sleep", func() bool { last, on, _, _ := d.state(); return !on && blankImage(last) })

	r.o.Prev() // ignored while asleep
	time.Sleep(20 * time.Millisecond)
	if last, on, _, _ := d.state(); on || !blankImage(last) {
		t.Fatal("Prev woke the display")
	}

	r.o.Next() // wakes on the same page, without moving on
	r.waitFor("wake", func() bool { _, on, _, _ := d.state(); return on })
	r.waitPage("performance")
	r.o.Next() // now it moves on
	r.waitPage("disk")
}

func TestOLEDWakesWhenSleepTurnedOff(t *testing.T) {
	r := newOLEDRig(t, func(c *config.OLED) { c.SleepTimeoutS = 1 })
	r.start()
	r.waitPage("performance")
	d := r.display(0)
	r.waitFor("sleep", func() bool { _, on, _, _ := d.state(); return !on })

	r.update(func(c *config.OLED) { c.SleepTimeoutS = 0 })
	r.waitFor("wake", func() bool { _, on, _, _ := d.state(); return on })
	r.waitPage("performance")
}

func TestOLEDNoSleepWithZeroTimeout(t *testing.T) {
	r := newOLEDRig(t, nil)
	r.start()
	r.waitPage("performance")
	time.Sleep(50 * time.Millisecond)
	if _, on, _, _ := r.display(0).state(); !on {
		t.Error("display slept with sleep_timeout_s 0")
	}
}

func TestOLEDConfigChanges(t *testing.T) {
	r := newOLEDRig(t, nil)
	r.start()
	r.waitPage("performance")

	r.update(func(c *config.OLED) { c.Rotation = 180 })
	r.waitFor("rotation", func() bool { _, _, _, rot := r.display(0).state(); return rot == 180 })

	r.update(func(c *config.OLED) { c.Pages = []string{"disk"} })
	r.waitPage("disk")

	r.update(func(c *config.OLED) { c.Enable = false })
	r.waitFor("close", func() bool { _, _, closed, _ := r.display(0).state(); return closed })
	if last, on, _, _ := r.display(0).state(); on || !blankImage(last) {
		t.Errorf("disabled: on %v, blank %v; want off and blank", on, blankImage(last))
	}

	r.update(func(c *config.OLED) { c.Enable = true })
	r.waitFor("reopen", func() bool { return r.display(1) != nil })
}

func TestOLEDCustomPage(t *testing.T) {
	home := func(text string) map[string]config.OLEDCustomPage {
		return map[string]config.OLEDCustomPage{"home": {Elements: []config.OLEDElement{
			{Type: "text", X: 0, Y: 10, Size: 14, Text: text},
		}}}
	}
	waitHome := func(r *oledRig, text string) {
		t.Helper()
		opt := oled.Options{Scroll: 3 * time.Second, Custom: home(text)}
		want := oled.Render("custom:home", fixedSnapshot(), opt, 0)
		r.waitFor("custom page with "+text, func() bool {
			d := r.display(0)
			if d == nil {
				return false
			}
			last, on, _, _ := d.state()
			return on && last != nil && bytes.Equal(last.Pix, want.Pix)
		})
	}

	r := newOLEDRig(t, func(c *config.OLED) {
		c.CustomPages = home("CPU {cpu}")
		c.Pages = []string{"mix", "custom:home"}
		c.SleepTimeoutS = 1
	})
	r.start()
	r.waitPage("mix")
	r.o.Next()
	waitHome(r, "CPU {cpu}")

	d := r.display(0)
	r.waitFor("sleep", func() bool { last, on, _, _ := d.state(); return !on && blankImage(last) })
	// Editing the shown page wakes the display, on that page.
	r.update(func(c *config.OLED) { c.CustomPages = home("Edited") })
	waitHome(r, "Edited")
}

func TestOLEDVars(t *testing.T) {
	pages := map[string]config.OLEDCustomPage{"radio": {Elements: []config.OLEDElement{
		{Type: "text", X: 0, Y: 10, Size: 14, Text: "{var:title}"},
	}}}
	vars := oled.NewVars()
	r := newOLEDRig(t, func(c *config.OLED) {
		c.CustomPages = pages
		c.Pages = []string{"custom:radio"}
	})
	r.o.Vars = vars
	r.start()

	for _, title := range []string{"", "First", "Second"} {
		snap := fixedSnapshot()
		if title != "" {
			if err := vars.Patch(map[string]*string{"title": &title}, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
			snap.Vars = map[string]string{"title": title}
		}
		want := oled.Render("custom:radio", snap, oled.Options{Scroll: 3 * time.Second, Custom: pages}, 0)
		r.waitFor("title "+title, func() bool {
			d := r.display(0)
			if d == nil {
				return false
			}
			last, _, _, _ := d.state()
			return last != nil && bytes.Equal(last.Pix, want.Pix)
		})
	}
}

func TestOLEDFrameRate(t *testing.T) {
	long := map[string]config.OLEDCustomPage{"p": {Elements: []config.OLEDElement{
		{Type: "text", X: 0, Y: 10, Size: 14, Text: "A title far too long for the screen", Overflow: "scroll"},
	}}}
	still := map[string]config.OLEDCustomPage{"p": {Elements: []config.OLEDElement{
		{Type: "text", X: 0, Y: 10, Size: 14, Text: "Short", Overflow: "scroll"},
	}}}
	r := newOLEDRig(t, func(c *config.OLED) {
		c.CustomPages = long
		c.Pages = []string{"custom:p"}
	})
	var mu sync.Mutex
	samples := 0
	r.o.Sample = func() oled.Snapshot {
		mu.Lock()
		samples++
		mu.Unlock()
		return fixedSnapshot()
	}
	r.o.Tick, r.o.FrameTick = 200*time.Millisecond, 5*time.Millisecond
	count := func() (shows, sampled int) {
		d := r.display(0)
		d.mu.Lock()
		defer d.mu.Unlock()
		mu.Lock()
		defer mu.Unlock()
		return d.shows, samples
	}
	r.start()
	r.waitFor("open", func() bool { return r.display(0) != nil })

	shows0, samples0 := count()
	time.Sleep(300 * time.Millisecond)
	shows1, samples1 := count()
	if n := shows1 - shows0; n < 15 {
		t.Errorf("scrolling: %d frames in 300 ms; want about 60", n)
	}
	if n := samples1 - samples0; n > 3 {
		t.Errorf("scrolling: %d samples in 300 ms; want at most 2 (one per Tick)", n)
	}

	r.update(func(c *config.OLED) { c.CustomPages = still })
	time.Sleep(50 * time.Millisecond) // the change's own redraw
	shows2, _ := count()
	time.Sleep(300 * time.Millisecond)
	shows3, _ := count()
	if n := shows3 - shows2; n > 3 {
		t.Errorf("not moving: %d frames in 300 ms; want about 1 (one per Tick)", n)
	}
}

func TestOLEDStop(t *testing.T) {
	r := newOLEDRig(t, nil)
	r.start()
	r.waitPage("performance")
	r.stop()
	if last, on, closed, _ := r.display(0).state(); on || !closed || !blankImage(last) {
		t.Errorf("after stop: on %v, closed %v, blank %v", on, closed, blankImage(last))
	}
}

func TestOLEDRetryOpen(t *testing.T) {
	r := newOLEDRig(t, nil)
	r.openErr = errors.New("no such device")
	r.start()
	time.Sleep(20 * time.Millisecond)
	if r.display(0) != nil {
		t.Fatal("opened despite the error")
	}
	r.mu.Lock()
	r.openErr = nil
	r.mu.Unlock()
	r.waitPage("performance")
}

func TestOLEDShutdownScreen(t *testing.T) {
	r := newOLEDRig(t, func(c *config.OLED) { c.SleepTimeoutS = 1 })
	r.start()
	r.waitPage("performance")
	d := r.display(0)
	r.waitFor("sleep", func() bool { _, on, _, _ := d.state(); return !on })

	r.o.ShowShutdown() // wakes the display
	powerOff := oled.PowerOff()
	r.waitFor("power off screen", func() bool {
		last, on, _, _ := d.state()
		return on && last != nil && bytes.Equal(last.Pix, powerOff.Pix)
	})
	time.Sleep(1100 * time.Millisecond) // past the sleep timeout
	if last, on, _, _ := d.state(); !on || !bytes.Equal(last.Pix, powerOff.Pix) {
		t.Fatal("the power off screen went to sleep")
	}

	r.o.Next() // takes it down, on the same page
	r.waitPage("performance")
	r.o.Next()
	r.waitPage("disk")
}
