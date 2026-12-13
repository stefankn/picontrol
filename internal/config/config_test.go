package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// withPage adds a custom page to c.
func withPage(c *Config, name string, els ...OLEDElement) {
	c.OLED.CustomPages[name] = OLEDCustomPage{Elements: els}
}

func TestValidCustomPage(t *testing.T) {
	c := Default()
	withPage(&c, "home",
		OLEDElement{Type: "text", X: 64, Size: 14, Align: "center", Text: "{hostname} {{x}} {disk:sda}"},
		OLEDElement{Type: "text", X: 24, Y: 22, W: 104, Size: 14, Text: "{var:artist}", Overflow: "scroll"},
		OLEDElement{Type: "icon", Y: 22, Icon: "cpu_small"},
		OLEDElement{Type: "bar", Y: 52, W: 128, H: 8, Value: "disk:nvme0n1"},
		OLEDElement{Type: "line", Y: 19, X2: 127, Y2: 19},
		OLEDElement{Type: "rect", X: 100, Y: 22, W: 28, H: 42, Fill: true},
	)
	c.OLED.Pages = append(c.OLED.Pages, "custom:home")
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestParseText(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []TextPart
		err  bool
	}{
		{"", nil, false},
		{"plain", []TextPart{{Literal: "plain"}}, false},
		{"CPU {cpu}!", []TextPart{{Literal: "CPU "}, {Name: "cpu"}, {Literal: "!"}}, false},
		{"{temp}{mem}", []TextPart{{Name: "temp"}, {Name: "mem"}}, false},
		{"{{cpu}} }}", []TextPart{{Literal: "{cpu} }"}}, false},
		{"{disk:sda} {disk}", []TextPart{{Name: "disk", Arg: "sda"}, {Literal: " "}, {Name: "disk"}}, false},
		{"{weather}", nil, true},
		{"{cpu", nil, true},
		{"cpu}", nil, true},
		{"{cpu:0}", nil, true},
		{"{disk:}", nil, true},
		{"{net_rx} {net_tx:eth0}", []TextPart{{Name: "net_rx"}, {Literal: " "}, {Name: "net_tx", Arg: "eth0"}}, false},
		{"{net_rx:}", nil, true},
		{"{}", nil, true},
		{"{var:artist} - {var:title_2}", []TextPart{{Name: "var", Arg: "artist"}, {Literal: " - "}, {Name: "var", Arg: "title_2"}}, false},
		{"{var}", nil, true},
		{"{var:}", nil, true},
		{"{var:Artist}", nil, true},
		{"{var:a:b}", nil, true},
	} {
		got, err := ParseText(tc.in)
		if (err != nil) != tc.err || !slices.Equal(got, tc.want) {
			t.Errorf("ParseText(%q) = %v, %v; want %v, error %v", tc.in, got, err, tc.want, tc.err)
		}
	}
}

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
		{"missing custom page", func(c *Config) { c.OLED.Pages = []string{"custom:home"} }, []string{"oled.pages[0]"}},
		{"duplicate custom page", func(c *Config) {
			withPage(c, "home")
			c.OLED.Pages = []string{"custom:home", "custom:home"}
		}, []string{"oled.pages[1]"}},
		{"custom page name", func(c *Config) { withPage(c, "Home Page") }, []string{"oled.custom_pages.Home Page"}},
		{"too many custom pages", func(c *Config) {
			for i := range MaxCustomPages + 1 {
				withPage(c, fmt.Sprint("p", i))
			}
		}, []string{"oled.custom_pages"}},
		{"too many elements", func(c *Config) {
			withPage(c, "home", slices.Repeat([]OLEDElement{{Type: "line"}}, MaxPageElements+1)...)
		}, []string{"oled.custom_pages.home.elements"}},
		{"element type", func(c *Config) { withPage(c, "home", OLEDElement{Type: "circle"}) }, []string{"oled.custom_pages.home.elements[0].type"}},
		{"field of another type", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 14, Icon: "cpu", H: 3})
		}, []string{"oled.custom_pages.home.elements[0].h", "oled.custom_pages.home.elements[0].icon"}},
		{"off screen", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "line", X: 128, Y: -1, X2: 200})
		}, []string{"oled.custom_pages.home.elements[0].x", "oled.custom_pages.home.elements[0].y", "oled.custom_pages.home.elements[0].x2"}},
		{"text size", func(c *Config) { withPage(c, "home", OLEDElement{Type: "text"}) }, []string{"oled.custom_pages.home.elements[0].size"}},
		{"text align", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 12, Align: "middle"})
		}, []string{"oled.custom_pages.home.elements[0].align"}},
		{"unknown placeholder", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 12, Text: "{weather}"})
		}, []string{"oled.custom_pages.home.elements[0].text"}},
		{"text too long", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 12, Text: strings.Repeat("a", MaxTextLength+1)})
		}, []string{"oled.custom_pages.home.elements[0].text"}},
		{"variable name", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 12, Text: "{var:Song Title}"})
		}, []string{"oled.custom_pages.home.elements[0].text"}},
		{"text overflow", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", Size: 12, Overflow: "wrap"})
		}, []string{"oled.custom_pages.home.elements[0].overflow"}},
		{"text box past the edge", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "text", X: 24, Size: 12, W: 105})
		}, []string{"oled.custom_pages.home.elements[0].w"}},
		{"overflow on an icon", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "icon", Icon: "cpu", Overflow: "scroll"})
		}, []string{"oled.custom_pages.home.elements[0].overflow"}},
		{"icon", func(c *Config) { withPage(c, "home", OLEDElement{Type: "icon", Icon: "rocket"}) }, []string{"oled.custom_pages.home.elements[0].icon"}},
		{"bar value", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "bar", W: 10, H: 3, Value: "temp"}, OLEDElement{Type: "bar", W: 10, H: 3, Value: "disk:"})
		}, []string{"oled.custom_pages.home.elements[0].value", "oled.custom_pages.home.elements[1].value"}},
		{"bar too thin", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "bar", W: 10, H: 2, Value: "cpu"})
		}, []string{"oled.custom_pages.home.elements[0].h"}},
		{"rect past the edge", func(c *Config) {
			withPage(c, "home", OLEDElement{Type: "rect", X: 100, Y: 60, W: 29, H: 4})
		}, []string{"oled.custom_pages.home.elements[0].w"}},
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

func TestValidateCustomPage(t *testing.T) {
	p := OLEDCustomPage{Elements: []OLEDElement{{Type: "text", Size: 12, Text: "ok"}, {Type: "text", Size: 40}}}
	errs := ValidateCustomPage(p, "custom_page")
	if len(errs) != 1 || errs[0].Path != "custom_page.elements[1].size" {
		t.Errorf("errors %v", errs)
	}
	if errs := ValidateCustomPage(OLEDCustomPage{}, "custom_page"); errs != nil {
		t.Errorf("empty page: %v", errs)
	}
}

func TestDecodeCustomPage(t *testing.T) {
	p, err := DecodeCustomPage([]byte(`{"elements": [{"type": "text", "x": 1, "y": 2, "size": 12, "text": "hi"}]}`), "custom_page")
	if err != nil || len(p.Elements) != 1 || p.Elements[0].Text != "hi" || p.Elements[0].X != 1 {
		t.Fatalf("got %+v, %v", p, err)
	}
	for _, tc := range []struct{ in, path string }{
		{`[]`, "custom_page"},
		{`{"elements": [{"type": "text", "szie": 12}]}`, "custom_page.elements[0].szie"},
		{`{"colour": 1}`, "custom_page.colour"},
		{`{"elements": [{"type": "text", "size": "big"}]}`, "custom_page.elements[0].size"},
	} {
		_, err := DecodeCustomPage([]byte(tc.in), "custom_page")
		var verrs ValidationErrors
		if !errors.As(err, &verrs) || len(verrs) != 1 || verrs[0].Path != tc.path {
			t.Errorf("%s: %v; want one error at %s", tc.in, err, tc.path)
		}
	}
}
