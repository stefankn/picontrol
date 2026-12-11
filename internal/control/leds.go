package control

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/hw/ws2812"
)

// LEDsConfig is the LED section of the config, parsed.
type LEDsConfig struct {
	Enable     bool
	Color      ws2812.RGB
	Brightness int // 0–100
	Style      string
	Speed      int // 0–100
	Count      int
	// Order is the physical order of the LEDs, used by flow and rainbow.
	Order  []int
	Device string
}

// ParseLEDs turns the validated config section into an LEDsConfig.
func ParseLEDs(c config.LEDs) LEDsConfig {
	order := slices.Clone(c.Positions)
	if len(order) == 0 {
		order = make([]int, c.Count)
		for i := range order {
			order[i] = i
		}
	}
	return LEDsConfig{
		Enable:     c.Enable,
		Color:      parseColor(c.Color),
		Brightness: c.Brightness,
		Style:      c.Style,
		Speed:      c.Speed,
		Count:      c.Count,
		Order:      order,
		Device:     c.SPIDevice,
	}
}

// parseColor reads "#rrggbb"; the config has already checked the format.
func parseColor(s string) ws2812.RGB {
	n, _ := strconv.ParseUint(s[1:], 16, 32)
	return ws2812.RGB{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}
}

// The effects follow SunFounder's timing (docs/research.md, "RGB LEDs"):
// speed 0–100 maps linearly onto the time per frame, and one cycle has a
// fixed number of frames.
type effect struct {
	slow, fast float64 // seconds per frame at speed 0 and 100
	frames     int     // frames per cycle; 0 means the LED count
}

var effects = map[string]effect{
	"breathing":       {0.1, 0.001, 200},
	"flow":            {0.5, 0.1, 0},
	"flow_reverse":    {0.5, 0.1, 0},
	"rainbow":         {0.1, 0.005, 360},
	"rainbow_reverse": {0.1, 0.005, 360},
	"hue_cycle":       {0.1, 0.005, 360},
}

// frame returns the frame number within the cycle at time t.
func (e effect) frame(speed, count int, t time.Duration) int {
	perFrame := e.slow + (e.fast-e.slow)*float64(speed)/100
	n := e.frames
	if n == 0 {
		n = count
	}
	return int(t.Seconds()/perFrame) % n
}

// Frame returns the LED colours t after the effect started. LED i of the
// result is the i-th LED in the chain.
// The web UI's preview (web/src/lib/ledPreview.ts) is a port of it: change
// both together.
func Frame(c LEDsConfig, t time.Duration) []ws2812.RGB {
	out := make([]ws2812.RGB, c.Count)
	b := float64(c.Brightness) / 100
	e, animated := effects[c.Style]
	if !animated { // solid, and any unknown style
		fill(out, scale(c.Color, b))
		return out
	}
	k := e.frame(c.Speed, c.Count, t)
	order := c.Order
	if c.Style == "flow_reverse" || c.Style == "rainbow_reverse" {
		order = slices.Clone(order)
		slices.Reverse(order)
	}

	switch c.Style {
	case "breathing":
		// A linear ramp up over 100 frames and down over the next 100.
		level := k
		if k > 100 {
			level = 200 - k
		}
		fill(out, scale(c.Color, b*float64(level)/100))
	case "flow", "flow_reverse":
		out[order[k]] = scale(c.Color, b)
	case "rainbow", "rainbow_reverse":
		for i, led := range order {
			out[led] = hsv(float64(i*360)/float64(c.Count)+float64(k), b)
		}
	case "hue_cycle":
		fill(out, hsv(float64(k), b))
	}
	return out
}

// Animated reports whether the style changes over time; solid doesn't.
func Animated(style string) bool {
	_, ok := effects[style]
	return ok
}

func fill(out []ws2812.RGB, c ws2812.RGB) {
	for i := range out {
		out[i] = c
	}
}

// scale multiplies each channel by f (0–1), truncating as SunFounder does.
func scale(c ws2812.RGB, f float64) ws2812.RGB {
	return ws2812.RGB{R: uint8(float64(c.R) * f), G: uint8(float64(c.G) * f), B: uint8(float64(c.B) * f)}
}

// hsv converts a hue in degrees, at full saturation and value v (0–1).
func hsv(h, v float64) ws2812.RGB {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	sector := int(h / 60)
	f := h/60 - float64(sector)
	up, down := f, 1-f
	var r, g, b float64
	switch sector {
	case 0:
		r, g, b = 1, up, 0
	case 1:
		r, g, b = down, 1, 0
	case 2:
		r, g, b = 0, 1, up
	case 3:
		r, g, b = 0, down, 1
	case 4:
		r, g, b = up, 0, 1
	default:
		r, g, b = 1, 0, down
	}
	return ws2812.RGB{R: uint8(r * v * 255), G: uint8(g * v * 255), B: uint8(b * v * 255)}
}

// Strip is a chain of LEDs, such as *ws2812.Strip.
type Strip interface {
	Show([]ws2812.RGB) error
	Close() error
}

// LEDs runs the configured effect on the WS2812 LEDs. When they are
// disabled, and when Run returns, the LEDs are dark and the SPI device is
// closed.
type LEDs struct {
	Open func(dev string, count int) (Strip, error)
	// Tick is the time between frames of an animated effect. Solid colours
	// are drawn once a second.
	Tick          time.Duration
	RetryInterval time.Duration
}

// NewLEDs returns LEDs on the real SPI device, at 50 frames a second.
func NewLEDs() *LEDs {
	return &LEDs{
		Open: func(dev string, count int) (Strip, error) {
			s, err := ws2812.Open(dev, count)
			if err != nil {
				return nil, err // not a nil *ws2812.Strip in a non-nil Strip
			}
			return s, nil
		},
		Tick:          20 * time.Millisecond,
		RetryInterval: 10 * time.Second,
	}
}

// Run draws the LEDs until ctx is done, following the config in store.
func (l *LEDs) Run(ctx context.Context, store *config.Store) {
	cfgs := config.Watch(ctx, store, func(c config.Config) LEDsConfig { return ParseLEDs(c.LEDs) })
	r := ledRunner{l: l, cfg: <-cfgs, start: time.Now()}
	defer r.off()

	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		r.step()
		timer.Reset(r.wait())
		select {
		case <-ctx.Done():
			return
		case cfg, ok := <-cfgs:
			if !ok {
				return
			}
			r.apply(cfg)
		case <-timer.C:
		}
	}
}

type ledRunner struct {
	l     *LEDs
	cfg   LEDsConfig
	strip Strip
	start time.Time

	retryAt time.Time
	openErr string
	showErr string
}

func (r *ledRunner) apply(cfg LEDsConfig) {
	old := r.cfg
	// Darken and close with the old count, which the open strip expects.
	if r.strip != nil && (!cfg.Enable || cfg.Device != old.Device || cfg.Count != old.Count) {
		r.off()
	}
	r.cfg = cfg
	if cfg.Style != old.Style {
		r.start = time.Now()
	}
	if cfg.Enable != old.Enable {
		slog.Info("LEDs "+map[bool]string{true: "enabled", false: "disabled"}[cfg.Enable], "style", cfg.Style)
	}
}

// step opens the strip if needed and draws one frame.
func (r *ledRunner) step() {
	if !r.cfg.Enable {
		return
	}
	if r.strip == nil {
		if time.Now().Before(r.retryAt) {
			return
		}
		s, err := r.l.Open(r.cfg.Device, r.cfg.Count)
		if err != nil {
			if err.Error() != r.openErr {
				slog.Warn("opening the LEDs failed; retrying", "device", r.cfg.Device, "err", err, "every", r.l.RetryInterval)
				r.openErr = err.Error()
			}
			r.retryAt = time.Now().Add(r.l.RetryInterval)
			return
		}
		r.strip, r.openErr = s, ""
		slog.Info("LEDs opened", "device", r.cfg.Device, "count", r.cfg.Count, "style", r.cfg.Style)
	}
	if err := r.strip.Show(Frame(r.cfg, time.Since(r.start))); err != nil {
		if err.Error() != r.showErr {
			slog.Warn("writing the LEDs failed", "err", err)
			r.showErr = err.Error()
		}
		return
	}
	r.showErr = ""
}

// wait returns the time until the next step.
func (r *ledRunner) wait() time.Duration {
	switch {
	case !r.cfg.Enable:
		return time.Hour // nothing to do until the config changes
	case r.strip == nil:
		return max(time.Until(r.retryAt), r.l.Tick)
	case Animated(r.cfg.Style):
		return r.l.Tick
	default:
		return time.Second
	}
}

// off darkens the LEDs and closes the device, freeing SPI.
func (r *ledRunner) off() {
	if r.strip == nil {
		return
	}
	if err := r.strip.Show(make([]ws2812.RGB, r.cfg.Count)); err != nil {
		slog.Warn("switching the LEDs off failed", "err", err)
	}
	r.strip.Close()
	r.strip = nil
	r.retryAt = time.Time{}
}
