package config

import (
	"errors"
	"slices"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("Default() is invalid: %v", err)
	}
}

func TestValidateRejects(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(*Config)
		paths []string
	}{
		{"trips not increasing", func(c *Config) { c.Fan.TripsC = [4]float64{50, 60, 60, 75} }, []string{"fan.trips_c[2]"}},
		{"trip too high", func(c *Config) { c.Fan.TripsC[3] = 95 }, []string{"fan.trips_c[3]"}},
		{"trip too low", func(c *Config) { c.Fan.TripsC[0] = 20 }, []string{"fan.trips_c[0]"}},
		{"case fan mode", func(c *Config) { c.Fan.CaseFanMode = 5 }, []string{"fan.case_fan_mode"}},
		{"rotation", func(c *Config) { c.OLED.Rotation = 45 }, []string{"oled.rotation"}},
		{"portrait rotation", func(c *Config) { c.OLED.Rotation = 90 }, []string{"oled.rotation"}},
		{"colour", func(c *Config) { c.LEDs.Color = "blue" }, []string{"leds.color"}},
		{"style", func(c *Config) { c.LEDs.Style = "strobe" }, []string{"leds.style"}},
		{"brightness", func(c *Config) { c.LEDs.Brightness = 101 }, []string{"leds.brightness"}},
		{"duplicate page", func(c *Config) { c.OLED.Pages = []string{"mix", "ips", "mix"} }, []string{"oled.pages[2]"}},
		{"unknown page", func(c *Config) { c.OLED.Pages = []string{"weather"} }, []string{"oled.pages[0]"}},
		{"no pages", func(c *Config) { c.OLED.Pages = nil }, []string{"oled.pages"}},
		{"positions not a permutation", func(c *Config) { c.LEDs.Positions = []int{0, 1, 1, 3} }, []string{"leds.positions"}},
		{"positions wrong length", func(c *Config) { c.LEDs.Positions = []int{0, 1} }, []string{"leds.positions"}},
		{"unknown action", func(c *Config) { c.Button.Actions["click"] = "explode" }, []string{"button.actions.click"}},
		{"unknown gesture", func(c *Config) { c.Button.Actions["triple_click"] = "none" }, []string{"button.actions.triple_click"}},
		{"listen", func(c *Config) { c.Server.Listen = "8080" }, []string{"server.listen"}},
		{"pin", func(c *Config) { c.Fan.CaseFanPin = 40 }, []string{"fan.case_fan_pin"}},
		{"i2c address", func(c *Config) { c.OLED.Address = 0x80 }, []string{"oled.address"}},
		{"temperature unit", func(c *Config) { c.TemperatureUnit = "K" }, []string{"temperature_unit"}},
		{"several", func(c *Config) { c.OLED.Rotation = 1; c.LEDs.Speed = -1 }, []string{"leds.speed", "oled.rotation"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Default()
			tt.edit(&c)
			err := c.Validate()
			var verrs ValidationErrors
			if !errors.As(err, &verrs) {
				t.Fatalf("Validate() = %v, want ValidationErrors", err)
			}
			var got []string
			for _, f := range verrs {
				got = append(got, f.Path)
			}
			if !slices.Equal(got, tt.paths) {
				t.Errorf("paths = %v, want %v", got, tt.paths)
			}
		})
	}
}

func TestValidPositions(t *testing.T) {
	c := Default()
	c.LEDs.Positions = []int{3, 2, 1, 0}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCloneSharesNothing(t *testing.T) {
	a := Default()
	on := true
	a.Hardware.FanLED = &on
	a.LEDs.Positions = []int{0, 1, 2, 3}

	b := a.Clone()
	*b.Hardware.FanLED = false
	b.LEDs.Positions[0] = 9
	b.OLED.Pages[0] = "disk"
	b.Button.Actions["click"] = "none"

	if !*a.Hardware.FanLED || a.LEDs.Positions[0] != 0 || a.OLED.Pages[0] != "mix" || a.Button.Actions["click"] != "oled_next" {
		t.Errorf("changing the clone changed the original: %+v", a)
	}
}

func TestMergeKnownKeepsUnknownKeys(t *testing.T) {
	raw := map[string]any{
		"extra": "x",
		"leds":  map[string]any{"color": "#000000", "legacy": 1},
		"fan":   "not an object",
	}
	known := map[string]any{
		"leds": map[string]any{"color": "#ffffff"},
		"fan":  map[string]any{"case_fan_mode": 2},
	}
	got := mergeKnown(raw, known)

	if got["extra"] != "x" {
		t.Errorf("top-level unknown key lost: %v", got)
	}
	leds := got["leds"].(map[string]any)
	if leds["color"] != "#ffffff" || leds["legacy"] != 1 {
		t.Errorf("leds = %v", leds)
	}
	if _, ok := got["fan"].(map[string]any); !ok {
		t.Errorf("known object didn't replace a non-object: %v", got["fan"])
	}
	if raw["leds"].(map[string]any)["color"] != "#000000" {
		t.Error("mergeKnown modified raw")
	}
}
