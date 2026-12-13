package control

import (
	"context"
	"image"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/cpufan"
	"github.com/stefankn/picontrol/internal/hw/ssd1306"
	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/stats"
)

// Display is the OLED panel, such as *ssd1306.Display.
type Display interface {
	Show(*image.Gray) error
	SetRotation(degrees int)
	On() error
	Off() error
	Close() error
}

// oledSettings is the part of the config the OLED uses.
type oledSettings struct {
	Enable     bool
	Rotation   int
	Sleep      time.Duration // 0: never
	Scroll     time.Duration
	Pages      []string
	Custom     map[string]config.OLEDCustomPage
	Bus, Addr  int
	Fahrenheit bool
}

type oledEvent int

const (
	eventNext oledEvent = iota
	eventPrev
	eventWake
	eventShutdown
)

// OLED shows the configured pages on the display, as SunFounder does
// (docs/research.md, "OLED display"): pages change only through Next and Prev,
// which the power button calls; the display sleeps after the configured
// timeout and wakes through Next or Wake. ShowShutdown puts up the power
// off screen until the next event.
type OLED struct {
	Open   func(bus, addr int) (Display, error)
	Sample func() oled.Snapshot
	// Vars are the variables custom pages show; nil for none.
	Vars *oled.Vars
	// Tick is how often the page is redrawn, and how often Sample is
	// called.
	Tick time.Duration
	// FrameTick is how often a page with moving text is redrawn.
	FrameTick     time.Duration
	RetryInterval time.Duration

	eventsOnce sync.Once
	events     chan oledEvent
}

// NewOLED returns an OLED on the real I2C display, redrawn every second,
// or 10 times a second while text scrolls.
func NewOLED(sample func() oled.Snapshot) *OLED {
	return &OLED{
		Open: func(bus, addr int) (Display, error) {
			d, err := ssd1306.Open(bus, addr)
			if err != nil {
				return nil, err
			}
			return d, nil
		},
		Sample:        sample,
		Tick:          time.Second,
		FrameTick:     100 * time.Millisecond,
		RetryInterval: 10 * time.Second,
	}
}

// Next wakes the display if it sleeps, else shows the next page.
func (o *OLED) Next() { o.send(eventNext) }

// Prev shows the previous page; it does nothing while the display sleeps.
func (o *OLED) Prev() { o.send(eventPrev) }

// Wake wakes the display, or keeps it awake, without changing the page.
// It also takes down the power off screen.
func (o *OLED) Wake() { o.send(eventWake) }

// ShowShutdown wakes the display and shows the power off screen instead of
// the page, without sleeping, until Next, Prev or Wake.
func (o *OLED) ShowShutdown() { o.send(eventShutdown) }

func (o *OLED) send(e oledEvent) {
	select {
	case o.eventChan() <- e:
	default: // a burst of presses; dropping one is fine
	}
}

// eventChan returns the buffered channel from Next, Prev and Wake to Run,
// so events sent before Run starts are kept.
func (o *OLED) eventChan() chan oledEvent {
	o.eventsOnce.Do(func() { o.events = make(chan oledEvent, 8) })
	return o.events
}

// Run drives the display until ctx is done, following the config in store.
// When it returns, the display is blank, off and released.
func (o *OLED) Run(ctx context.Context, store *config.Store) {
	events := o.eventChan()
	cfgs := config.Watch(ctx, store, func(c config.Config) oledSettings {
		return oledSettings{
			Enable:     c.OLED.Enable,
			Rotation:   c.OLED.Rotation,
			Sleep:      time.Duration(c.OLED.SleepTimeoutS) * time.Second,
			Scroll:     time.Duration(c.OLED.ScrollIntervalS) * time.Second,
			Pages:      slices.Clone(c.OLED.Pages),
			Custom:     c.OLED.CustomPages, // c is a copy already
			Bus:        c.OLED.I2CBus,
			Addr:       c.OLED.Address,
			Fahrenheit: c.TemperatureUnit == "F",
		}
	})
	r := oledRunner{o: o, cfg: <-cfgs}
	defer r.close()

	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		r.step(time.Now())
		timer.Reset(r.wait(time.Now()))
		select {
		case <-ctx.Done():
			return
		case cfg, ok := <-cfgs:
			if !ok {
				return
			}
			r.apply(cfg, time.Now())
		case e := <-events:
			r.event(e, time.Now())
		case <-timer.C:
		}
	}
}

type oledRunner struct {
	o       *OLED
	cfg     oledSettings
	display Display

	page      int
	pageStart time.Time // when the page was first shown, for scrolling
	awake     bool
	wokeAt    time.Time // the sleep timeout counts from here
	shutdown  bool      // the power off screen is up
	moving    bool      // the page has scrolling text

	// The last sample, taken at most every Tick: sampling 10 times a
	// second while text scrolls would make the CPU use noisy.
	snap      oled.Snapshot
	sampledAt time.Time
	motion    *oled.Motion

	retryAt time.Time
	openErr string
	showErr string
}

func (r *oledRunner) apply(cfg oledSettings, now time.Time) {
	old := r.cfg
	r.cfg = cfg
	if r.display != nil && (!cfg.Enable || cfg.Bus != old.Bus || cfg.Addr != old.Addr) {
		r.close()
	}
	if r.display != nil && cfg.Rotation != old.Rotation {
		r.display.SetRotation(cfg.Rotation)
	}
	if !slices.Equal(cfg.Pages, old.Pages) {
		if r.page >= len(cfg.Pages) {
			r.page = 0
		}
		r.pageStart = now
		r.wake(now)
	} else if !reflect.DeepEqual(cfg.Custom, old.Custom) {
		r.wake(now) // show the change
	}
	if cfg.Sleep != old.Sleep {
		// Turning sleep off must bring a sleeping display back, and a new
		// timeout counts from now.
		r.wake(now)
	}
	if cfg.Enable != old.Enable {
		slog.Info("OLED " + map[bool]string{true: "enabled", false: "disabled"}[cfg.Enable])
	}
}

func (r *oledRunner) event(e oledEvent, now time.Time) {
	if r.display == nil {
		return
	}
	if e == eventShutdown {
		r.wake(now)
		r.shutdown = true
		return
	}
	if r.shutdown {
		// Back from the power off screen, on the page it covered.
		r.shutdown = false
		r.wake(now)
		return
	}
	switch e {
	case eventNext:
		if !r.awake {
			r.wake(now)
			return
		}
		r.turn(1, now)
	case eventPrev:
		if r.awake {
			r.turn(-1, now)
		}
	case eventWake:
		r.wake(now)
	}
}

func (r *oledRunner) turn(by int, now time.Time) {
	if n := len(r.cfg.Pages); n > 0 {
		r.page = ((r.page+by)%n + n) % n
	}
	r.pageStart, r.wokeAt = now, now
}

// wake switches the display on, or restarts the sleep timeout.
func (r *oledRunner) wake(now time.Time) {
	r.wokeAt = now
	if r.awake || r.display == nil {
		return
	}
	if err := r.display.On(); err != nil {
		slog.Warn("switching the OLED on failed", "err", err)
		return
	}
	r.awake = true
	r.pageStart = now
}

func (r *oledRunner) sleep() {
	r.awake = false
	r.blank()
	if err := r.display.Off(); err != nil {
		slog.Warn("switching the OLED off failed", "err", err)
	}
}

func (r *oledRunner) blank() {
	if err := r.display.Show(image.NewGray(image.Rect(0, 0, ssd1306.Width, ssd1306.Height))); err != nil {
		slog.Warn("clearing the OLED failed", "err", err)
	}
}

// step opens the display if needed, puts it to sleep when its time is up,
// and draws the current page while it is awake.
func (r *oledRunner) step(now time.Time) {
	if !r.cfg.Enable {
		return
	}
	if r.display == nil {
		if now.Before(r.retryAt) {
			return
		}
		d, err := r.o.Open(r.cfg.Bus, r.cfg.Addr)
		if err != nil {
			if err.Error() != r.openErr {
				slog.Warn("opening the OLED failed; retrying", "bus", r.cfg.Bus, "address", r.cfg.Addr, "err", err, "every", r.o.RetryInterval)
				r.openErr = err.Error()
			}
			r.retryAt = now.Add(r.o.RetryInterval)
			return
		}
		r.display, r.openErr, r.awake = d, "", true // the init sequence switches it on
		d.SetRotation(r.cfg.Rotation)
		r.wokeAt, r.pageStart = now, now
		slog.Info("OLED opened", "bus", r.cfg.Bus, "address", r.cfg.Addr, "pages", r.cfg.Pages)
	}
	if r.awake && !r.shutdown && r.cfg.Sleep > 0 && now.Sub(r.wokeAt) >= r.cfg.Sleep {
		r.sleep()
	}
	var img *image.Gray
	r.moving = false
	switch {
	case !r.awake:
		return
	case r.shutdown:
		img = oled.PowerOff()
	case len(r.cfg.Pages) == 0:
		return
	default:
		opt := oled.Options{Fahrenheit: r.cfg.Fahrenheit, Scroll: r.cfg.Scroll, Custom: r.cfg.Custom}
		if r.sampledAt.IsZero() || now.Sub(r.sampledAt) >= r.o.Tick || now.Before(r.sampledAt) {
			r.snap, r.sampledAt = r.o.Sample(), now
		}
		snap := r.snap
		if r.o.Vars != nil {
			snap.Vars = r.o.Vars.Values(now)
		}
		if r.motion == nil {
			r.motion = oled.NewMotion()
		}
		opt.Motion = r.motion
		img, r.moving = oled.RenderFrame(r.cfg.Pages[r.page], snap, opt, now.Sub(r.pageStart))
	}
	if err := r.display.Show(img); err != nil {
		if err.Error() != r.showErr {
			slog.Warn("drawing the OLED failed", "err", err)
			r.showErr = err.Error()
		}
		return
	}
	r.showErr = ""
}

// wait returns the time until the next step.
func (r *oledRunner) wait(now time.Time) time.Duration {
	switch {
	case !r.cfg.Enable:
		return time.Hour // until the config changes
	case r.display == nil:
		return max(r.retryAt.Sub(now), r.o.Tick)
	case !r.awake:
		return time.Hour // until an event wakes it
	case r.shutdown:
		return time.Hour // until an event takes it down
	}
	tick := r.o.Tick
	if r.moving && r.o.FrameTick > 0 {
		tick = min(tick, r.o.FrameTick)
	}
	if r.cfg.Sleep > 0 {
		return max(min(tick, r.wokeAt.Add(r.cfg.Sleep).Sub(now)), time.Millisecond)
	}
	return tick
}

// close blanks the display, switches it off and releases the bus.
func (r *oledRunner) close() {
	if r.display == nil {
		return
	}
	r.blank()
	if err := r.display.Off(); err != nil {
		slog.Warn("switching the OLED off failed", "err", err)
	}
	r.display.Close()
	r.display, r.awake, r.shutdown = nil, false, false
	r.retryAt = time.Time{}
}

// Sampler collects the OLED's figures. CPU use and network traffic are
// measured between samples; IPs, disks and containers are read at most
// every 5 s.
type Sampler struct {
	root string
	cpu  *stats.CPU
	fan  *cpufan.Fan // nil without a thermal zone

	// hostname is read once: the service's sandbox (ProtectHostname) keeps
	// the name it started with.
	hostname string

	slowAt time.Time
	ips    []stats.IP
	disks  []stats.Disk

	// traffic measures between this Sampler's own samples.
	traffic *stats.Traffic

	// Docker counts the containers, with the IPs and disks; nil leaves
	// them unknown.
	Docker     *stats.Docker
	containers *stats.ContainerCounts
}

// NewSampler reads from root ("/" outside tests); fan may be nil.
func NewSampler(root string, fan *cpufan.Fan) *Sampler {
	host, _ := os.Hostname()
	return &Sampler{root: root, cpu: stats.NewCPU(root), fan: fan, hostname: host, traffic: stats.NewTraffic(root)}
}

// Sample returns the current figures; any that can't be read are missing.
func (s *Sampler) Sample() oled.Snapshot {
	snap := oled.Unknown()
	snap.Hostname, snap.Now = s.hostname, time.Now()
	if d, err := stats.ReadUptime(s.root); err == nil {
		snap.Uptime = d
	}
	if p, err := s.cpu.Percent(); err == nil {
		snap.CPUPercent = p
	}
	if m, err := stats.ReadMemory(s.root); err == nil {
		snap.Memory, snap.HaveMemory = m, true
	}
	if s.fan != nil {
		if t, err := s.fan.TempC(); err == nil {
			snap.TempC = t
		}
		if rpm, err := s.fan.RPM(); err == nil {
			snap.FanRPM = rpm
		}
	}
	if time.Since(s.slowAt) >= 5*time.Second {
		s.slowAt = time.Now()
		if ips, err := stats.IPs(); err == nil {
			s.ips = ips
		}
		if disks, err := stats.Disks(s.root); err == nil {
			s.disks = disks
		}
		s.containers = nil
		if s.Docker != nil {
			if c, ok := s.Docker.Counts(); ok {
				s.containers = &c
			}
		}
	}
	snap.IPs, snap.Disks, snap.Containers = s.ips, s.disks, s.containers
	snap.Net = s.traffic.Read(snap.Now)
	return snap
}
