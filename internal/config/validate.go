package config

import (
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/stefankn/picontrol/internal/hw/cpufan"
	"github.com/stefankn/picontrol/internal/hw/ssd1306"
)

// FieldError is one invalid value. Path names the field, such as
// "fan.trips_c[2]".
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationErrors lists every invalid value in a config.
type ValidationErrors []FieldError

func (e ValidationErrors) Error() string {
	parts := make([]string, len(e))
	for i, f := range e {
		parts[i] = f.Path + ": " + f.Message
	}
	return "invalid config: " + strings.Join(parts, "; ")
}

const maxPin = 27

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Validate checks every value. It returns nil or a ValidationErrors.
func (c Config) Validate() error {
	var v validator

	v.oneOf("temperature_unit", c.TemperatureUnit, TemperatureUnits)

	if _, _, err := net.SplitHostPort(c.Server.Listen); err != nil {
		v.add("server.listen", "must be host:port, such as :8081")
	}

	h := c.Hardware
	v.check(h.GPIOChipLabel != "", "hardware.gpio_chip_label", "must not be empty")
	v.pin("hardware.fan_led_pin", h.FanLEDPin)
	v.pin("hardware.vibration_pin", h.VibrationPin)

	f := c.Fan
	for i, t := range f.TripsC {
		path := fmt.Sprintf("fan.trips_c[%d]", i)
		if t < cpufan.MinTripC || t > cpufan.MaxTripC {
			v.add(path, fmt.Sprintf("must be between %d and %d °C", cpufan.MinTripC, cpufan.MaxTripC))
		} else if i > 0 && t <= f.TripsC[i-1] {
			v.add(path, "must be higher than the previous trip")
		}
	}
	v.rangeInt("fan.case_fan_mode", f.CaseFanMode, 0, 4)
	v.pin("fan.case_fan_pin", f.CaseFanPin)

	l := c.LEDs
	v.check(colorRE.MatchString(l.Color), "leds.color", "must be #rrggbb")
	v.rangeInt("leds.brightness", l.Brightness, 0, 100)
	v.oneOf("leds.style", l.Style, LEDStyles)
	v.rangeInt("leds.speed", l.Speed, 0, 100)
	v.check(l.Count >= 1, "leds.count", "must be at least 1")
	if len(l.Positions) > 0 && !isPermutation(l.Positions, l.Count) {
		v.add("leds.positions", fmt.Sprintf("must be empty or list each of 0 to %d once", l.Count-1))
	}
	v.check(l.SPIDevice != "", "leds.spi_device", "must not be empty")

	o := c.OLED
	v.check(slices.Contains(OLEDRotations, o.Rotation), "oled.rotation", "must be 0 or 180")
	v.rangeInt("oled.sleep_timeout_s", o.SleepTimeoutS, 0, 3600)
	v.check(o.ScrollIntervalS >= 1, "oled.scroll_interval_s", "must be at least 1")
	v.check(len(o.Pages) > 0, "oled.pages", "must list at least one page")
	for i, p := range o.Pages {
		path := fmt.Sprintf("oled.pages[%d]", i)
		name, custom := strings.CutPrefix(p, OLEDCustomPrefix)
		switch _, found := o.CustomPages[name]; {
		case custom && !found:
			v.add(path, "names a custom page that doesn't exist")
		case !custom && !slices.Contains(OLEDPages, p):
			v.add(path, "must be one of "+strings.Join(OLEDPages, ", ")+", or "+OLEDCustomPrefix+"<name>")
		case slices.Index(o.Pages, p) < i:
			v.add(path, "is listed twice")
		}
	}
	v.customPages(o.CustomPages)
	v.check(o.I2CBus >= 0, "oled.i2c_bus", "must not be negative")
	v.check(o.Address >= 0x03 && o.Address <= 0x77, "oled.address", "must be a 7-bit I2C address (3 to 119)")

	b := c.Button
	v.check(b.DeviceName != "", "button.device_name", "must not be empty")
	for _, g := range slices.Sorted(maps.Keys(b.Actions)) {
		path := "button.actions." + g
		if !slices.Contains(ButtonGestures, g) {
			v.add(path, "unknown gesture; must be one of "+strings.Join(ButtonGestures, ", "))
			continue
		}
		v.oneOf(path, b.Actions[g], ButtonActions)
	}

	if len(v.errs) == 0 {
		return nil
	}
	return v.errs
}

// Limits for custom pages.
const (
	MaxCustomPages   = 16
	MaxPageElements  = 32
	MaxTextLength    = 128
	MinTextSize      = 8
	MaxTextSize      = 32
	minBarSide       = 3
	customPageNameRE = `^[a-z0-9][a-z0-9_-]{0,31}$`
)

var pageNameRE = regexp.MustCompile(customPageNameRE)

func (v *validator) customPages(pages map[string]OLEDCustomPage) {
	v.check(len(pages) <= MaxCustomPages, "oled.custom_pages", fmt.Sprintf("must have at most %d pages", MaxCustomPages))
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		path := "oled.custom_pages." + name
		if !pageNameRE.MatchString(name) {
			v.add(path, "the name must be 1 to 32 of a-z, 0-9, _ and -, starting with a letter or digit")
		}
		v.page(path, pages[name])
	}
}

// ValidateCustomPage checks one custom page, such as one being edited
// before it is saved. Paths start with prefix: "custom_page" gives
// "custom_page.elements[2].size". It returns nil or the errors.
func ValidateCustomPage(p OLEDCustomPage, prefix string) ValidationErrors {
	var v validator
	v.page(prefix, p)
	return v.errs
}

func (v *validator) page(path string, p OLEDCustomPage) {
	v.check(len(p.Elements) <= MaxPageElements, path+".elements", fmt.Sprintf("must have at most %d elements", MaxPageElements))
	for i, e := range p.Elements {
		v.element(fmt.Sprintf("%s.elements[%d]", path, i), e)
	}
}

// element checks one element of a custom page. Fields its type doesn't use
// must be left out.
func (v *validator) element(path string, e OLEDElement) {
	if !slices.Contains(OLEDElementTypes, e.Type) {
		v.oneOf(path+".type", e.Type, OLEDElementTypes)
		return
	}
	used := map[string][]string{
		"text": {"size", "align", "text", "w", "overflow"},
		"icon": {"icon"},
		"bar":  {"w", "h", "value"},
		"line": {"x2", "y2"},
		"rect": {"w", "h", "fill"},
	}[e.Type]
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"x2", e.X2 != 0}, {"y2", e.Y2 != 0}, {"w", e.W != 0}, {"h", e.H != 0},
		{"size", e.Size != 0}, {"align", e.Align != ""}, {"text", e.Text != ""},
		{"icon", e.Icon != ""}, {"value", e.Value != ""}, {"fill", e.Fill}, {"overflow", e.Overflow != ""},
	} {
		if f.set && !slices.Contains(used, f.name) {
			v.add(path+"."+f.name, "is not used by a "+e.Type+" element")
		}
	}

	v.rangeInt(path+".x", e.X, 0, ssd1306.Width-1)
	v.rangeInt(path+".y", e.Y, 0, ssd1306.Height-1)
	switch e.Type {
	case "text":
		v.rangeInt(path+".size", e.Size, MinTextSize, MaxTextSize)
		v.oneOf(path+".align", e.Align, OLEDTextAligns)
		v.oneOf(path+".overflow", e.Overflow, OLEDTextOverflows)
		if e.W != 0 {
			v.rangeInt(path+".w", e.W, 1, max(ssd1306.Width-e.X, 1))
		}
		if len(e.Text) > MaxTextLength {
			v.add(path+".text", fmt.Sprintf("must be at most %d bytes", MaxTextLength))
		} else if _, err := ParseText(e.Text); err != nil {
			v.add(path+".text", err.Error())
		}
	case "icon":
		v.oneOf(path+".icon", e.Icon, OLEDIcons)
	case "bar":
		v.box(path, e, minBarSide)
		if name, ok := strings.CutPrefix(e.Value, "disk:"); ok {
			v.check(name != "", path+".value", "needs a disk name after the colon, such as disk:sda")
		} else {
			v.check(slices.Contains(OLEDBarValues, e.Value), path+".value", "must be one of "+strings.Join(OLEDBarValues, ", ")+", or disk:<name>")
		}
	case "line":
		v.rangeInt(path+".x2", e.X2, 0, ssd1306.Width-1)
		v.rangeInt(path+".y2", e.Y2, 0, ssd1306.Height-1)
	case "rect":
		v.box(path, e, 1)
	}
}

// box checks that the element's w×h, at least minSide on each side, fits
// on the screen.
func (v *validator) box(path string, e OLEDElement, minSide int) {
	// Past the edge, x or y is already wrong; don't report w or h too.
	v.rangeInt(path+".w", e.W, minSide, max(ssd1306.Width-e.X, minSide))
	v.rangeInt(path+".h", e.H, minSide, max(ssd1306.Height-e.Y, minSide))
}

type validator struct{ errs ValidationErrors }

func (v *validator) add(path, msg string) {
	v.errs = append(v.errs, FieldError{Path: path, Message: msg})
}

func (v *validator) check(ok bool, path, msg string) {
	if !ok {
		v.add(path, msg)
	}
}

func (v *validator) rangeInt(path string, n, lo, hi int) {
	v.check(n >= lo && n <= hi, path, fmt.Sprintf("must be between %d and %d", lo, hi))
}

func (v *validator) pin(path string, n int) {
	v.rangeInt(path, n, 0, maxPin)
}

func (v *validator) oneOf(path, s string, allowed []string) {
	v.check(slices.Contains(allowed, s), path, "must be one of "+strings.Join(allowed, ", "))
}

func isPermutation(p []int, n int) bool {
	if len(p) != n {
		return false
	}
	seen := make([]bool, n)
	for _, x := range p {
		if x < 0 || x >= n || seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}
