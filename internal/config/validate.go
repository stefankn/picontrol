package config

import (
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/stefankn/picontrol/internal/hw/cpufan"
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
		v.add("server.listen", "must be host:port, such as :8080")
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
	v.check(slices.Contains(OLEDRotations, o.Rotation), "oled.rotation", "must be 0, 90, 180 or 270")
	v.rangeInt("oled.sleep_timeout_s", o.SleepTimeoutS, 0, 3600)
	v.check(o.ScrollIntervalS >= 1, "oled.scroll_interval_s", "must be at least 1")
	v.check(len(o.Pages) > 0, "oled.pages", "must list at least one page")
	for i, p := range o.Pages {
		path := fmt.Sprintf("oled.pages[%d]", i)
		if !slices.Contains(OLEDPages, p) {
			v.add(path, "must be one of "+strings.Join(OLEDPages, ", "))
		} else if slices.Index(o.Pages, p) < i {
			v.add(path, "is listed twice")
		}
	}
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
