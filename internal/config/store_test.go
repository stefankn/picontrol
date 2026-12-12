package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func tempPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "config.json")
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLoadMissingFileWritesDefaults(t *testing.T) {
	path := tempPath(t)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Get(), Default()) {
		t.Errorf("Get() = %+v, want defaults", s.Get())
	}

	// The written file loads back to the same config.
	s2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s2.Get(), Default()) {
		t.Errorf("reloaded = %+v, want defaults", s2.Get())
	}
}

func TestLoadPartialFileUsesDefaults(t *testing.T) {
	path := tempPath(t)
	writeFile(t, path, `{"leds": {"color": "#ff0000"}, "button": {"actions": {"click": "none"}}}`)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	want := Default()
	want.LEDs.Color = "#ff0000"
	want.Button.Actions["click"] = "none"
	if got := s.Get(); !reflect.DeepEqual(got, want) {
		t.Errorf("Get() = %+v\nwant %+v", got, want)
	}
}

func TestLoadInvalidFile(t *testing.T) {
	path := tempPath(t)
	writeFile(t, path, `{"fan": {"trips_c": [50, 60, 67.5, 95]}}`)
	_, err := Load(path)
	var verrs ValidationErrors
	if !errors.As(err, &verrs) || verrs[0].Path != "fan.trips_c[3]" {
		t.Fatalf("Load() = %v, want an error for fan.trips_c[3]", err)
	}
}

func TestLoadBrokenJSON(t *testing.T) {
	path := tempPath(t)
	writeFile(t, path, `{"fan": `)
	if _, err := Load(path); err == nil {
		t.Fatal("Load() succeeded on broken JSON")
	}
}

func TestUnknownKeysSurviveUpdate(t *testing.T) {
	path := tempPath(t)
	writeFile(t, path, `{"future": {"a": 12345678901234567890}, "oled": {"legacy": "x", "rotation": 0}}`)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(func(c *Config) error { c.OLED.Rotation = 180; return nil }); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "12345678901234567890") {
		t.Errorf("unknown number not kept exactly:\n%s", data)
	}
	m := readJSON(t, path)
	oled := m["oled"].(map[string]any)
	if oled["legacy"] != "x" || oled["rotation"] != 180.0 {
		t.Errorf("oled = %v", oled)
	}
	if _, ok := m["leds"]; !ok {
		t.Error("known sections missing from the saved file")
	}
}

func TestFailedUpdateChangesNothing(t *testing.T) {
	path := tempPath(t)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Update(func(c *Config) error { c.LEDs.Brightness = 500; return nil })
	var verrs ValidationErrors
	if !errors.As(err, &verrs) {
		t.Fatalf("Update() = %v, want ValidationErrors", err)
	}

	boom := errors.New("boom")
	if _, err := s.Update(func(c *Config) error { c.LEDs.Brightness = 10; return boom }); !errors.Is(err, boom) {
		t.Fatalf("Update() = %v, want %v", err, boom)
	}

	if !reflect.DeepEqual(s.Get(), Default()) {
		t.Errorf("Get() changed: %+v", s.Get())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("file changed")
	}
}

func TestSaveLeavesNoTempFiles(t *testing.T) {
	path := tempPath(t)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := s.Update(func(c *Config) error { c.LEDs.Speed = i; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("directory holds %v, want only config.json", names)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("nothing received")
		panic("unreachable")
	}
}

func expectNothing[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("unexpected value %+v", v)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWatchSendsOnlyItsSection(t *testing.T) {
	s, err := Load(tempPath(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	leds := Watch(ctx, s, func(c Config) LEDs { return c.LEDs })

	if got := receive(t, leds); got.Color != "#0a1aff" {
		t.Errorf("initial colour = %q", got.Color)
	}

	if _, err := s.Update(func(c *Config) error { c.OLED.Rotation = 180; return nil }); err != nil {
		t.Fatal(err)
	}
	expectNothing(t, leds)

	if _, err := s.Update(func(c *Config) error { c.LEDs.Color = "#00ff00"; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, leds); got.Color != "#00ff00" {
		t.Errorf("colour = %q", got.Color)
	}
	expectNothing(t, leds)

	cancel()
	for range leds {
	}
	s.mu.Lock()
	n := len(s.subs)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("%d subscriptions left after cancel", n)
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	s, err := Load(tempPath(t))
	if err != nil {
		t.Fatal(err)
	}
	ch, unsubscribe := s.Subscribe()
	defer unsubscribe()

	done := make(chan struct{})
	go func() {
		for i := range 20 {
			if _, err := s.Update(func(c *Config) error { c.LEDs.Speed = i; return nil }); err != nil {
				t.Error(err)
			}
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Update blocked on a subscriber that doesn't read")
	}

	if got := receive(t, ch); got.LEDs.Speed != 19 {
		t.Errorf("subscriber got speed %d, want the latest, 19", got.LEDs.Speed)
	}
}

func TestGetReturnsACopy(t *testing.T) {
	s, err := Load(tempPath(t))
	if err != nil {
		t.Fatal(err)
	}
	c := s.Get()
	c.OLED.Pages[0] = "disk"
	c.Button.Actions["click"] = "none"
	if got := s.Get(); got.OLED.Pages[0] != "mix" || got.Button.Actions["click"] != "oled_next" {
		t.Error("changing Get()'s result changed the store")
	}
}

func TestPatch(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch string
		edit  func(*Config) // the expected change from the starting config
	}{
		{"nested value", `{"leds": {"color": "#ff0000", "brightness": 80}}`,
			func(c *Config) { c.LEDs.Color, c.LEDs.Brightness = "#ff0000", 80 }},
		{"top-level value", `{"temperature_unit": "F"}`,
			func(c *Config) { c.TemperatureUnit = "F" }},
		{"array replaced whole", `{"oled": {"pages": ["disk"]}}`,
			func(c *Config) { c.OLED.Pages = []string{"disk"} }},
		{"one map entry", `{"button": {"actions": {"click": "none"}}}`,
			func(c *Config) { c.Button.Actions["click"] = "none" }},
		{"null restores a default", `{"oled": {"rotation": null}, "button": {"actions": {"double_click": null}}}`,
			func(c *Config) { c.OLED.Rotation = 0; c.Button.Actions["double_click"] = "oled_prev" }},
		{"pointer set and reset", `{"hardware": {"fan_led": true, "vibration_switch": null}}`,
			func(c *Config) { on := true; c.Hardware.FanLED = &on; c.Hardware.VibrationSwitch = nil }},
		{"empty patch", `{}`, func(*Config) {}},
		{"custom page added", `{"oled": {"pages": ["mix", "custom:home"], "custom_pages": {"home": {"elements": [
				{"type": "text", "x": 0, "y": 0, "size": 14, "text": "{cpu}"}]}}}}`,
			func(c *Config) {
				c.OLED.Pages = []string{"mix", "custom:home"}
				c.OLED.CustomPages["home"] = OLEDCustomPage{Elements: []OLEDElement{{Type: "text", Size: 14, Text: "{cpu}"}}}
			}},
		{"custom page replaced", `{"oled": {"custom_pages": {"old": {"elements": []}}}}`,
			func(c *Config) { c.OLED.CustomPages["old"] = OLEDCustomPage{Elements: []OLEDElement{}} }},
		{"custom page deleted", `{"oled": {"custom_pages": {"old": null}}}`,
			func(c *Config) { delete(c.OLED.CustomPages, "old") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := tempPath(t)
			// Start away from the defaults, so null visibly restores them.
			writeFile(t, path, `{"oled": {"rotation": 180, "custom_pages": {"old": {"elements": [{"type": "icon", "x": 1, "y": 2, "icon": "fan"}]}}},
				"button": {"actions": {"double_click": "none"}}, "hardware": {"vibration_switch": false}}`)
			s, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			want := s.Get()
			tc.edit(&want)

			got, err := s.Patch([]byte(tc.patch))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(s.Get(), want) {
				t.Errorf("got %+v\nwant %+v", got, want)
			}
			s2, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(s2.Get(), want) {
				t.Errorf("saved %+v\nwant %+v", s2.Get(), want)
			}
		})
	}
}

func TestPatchRejects(t *testing.T) {
	for _, tc := range []struct {
		name, patch string
		paths       []string // nil: a plain error, not ValidationErrors
	}{
		{"not JSON", `{"leds":`, nil},
		{"not an object", `[1, 2]`, nil},
		{"null", `null`, nil},
		{"two values", `{} {}`, nil},
		{"unknown keys", `{"led": {}, "leds": {"colour": "#ff0000"}, "button": {"actions": {"triple_click": "none"}}}`,
			[]string{"button.actions.triple_click", "led", "leds.colour"}},
		{"wrong type", `{"leds": {"brightness": "high"}}`, []string{"leds.brightness"}},
		{"fraction for an int", `{"leds": {"brightness": 50.5}}`, []string{"leds.brightness"}},
		{"invalid value", `{"leds": {"brightness": 500}, "oled": {"rotation": 90}}`, []string{"leds.brightness", "oled.rotation"}},
		{"section replaced by a value", `{"leds": 5}`, []string{"leds"}},
		{"unknown keys in a custom page", `{"oled": {"custom_pages": {"home": {"colour": 1, "elements": [
				{"type": "text", "x": 0, "y": 0, "size": 14}, {"type": "text", "x": 0, "y": 0, "szie": 14}]}}}}`,
			[]string{"oled.custom_pages.home.colour", "oled.custom_pages.home.elements[1].szie"}},
		{"invalid custom page", `{"oled": {"custom_pages": {"home": {"elements": [{"type": "text", "x": 0, "y": 0, "size": 40}]}}}}`,
			[]string{"oled.custom_pages.home.elements[0].size"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := tempPath(t)
			s, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			updates, unsubscribe := s.Subscribe()
			defer unsubscribe()
			before, _ := os.ReadFile(path)

			got, err := s.Patch([]byte(tc.patch))
			if err == nil {
				t.Fatal("no error")
			}
			var verrs ValidationErrors
			isValidation := errors.As(err, &verrs)
			if tc.paths == nil && isValidation {
				t.Errorf("err %v; want a plain error", err)
			}
			if tc.paths != nil {
				var paths []string
				for _, f := range verrs {
					paths = append(paths, f.Path)
				}
				if !reflect.DeepEqual(paths, tc.paths) {
					t.Errorf("paths %v, want %v (err %v)", paths, tc.paths, err)
				}
			}
			if !reflect.DeepEqual(got, Default()) || !reflect.DeepEqual(s.Get(), Default()) {
				t.Error("a rejected patch changed the config")
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("a rejected patch changed the file")
			}
			select {
			case <-updates:
				t.Error("subscribers were told about a rejected patch")
			default:
			}
		})
	}
}

func TestPatchKeepsUnknownFileKeysAndNotifies(t *testing.T) {
	path := tempPath(t)
	writeFile(t, path, `{"future": {"x": 1}, "leds": {"later": true}}`)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	updates, unsubscribe := s.Subscribe()
	defer unsubscribe()

	if _, err := s.Patch([]byte(`{"leds": {"speed": 10}}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-updates:
		if c.LEDs.Speed != 10 {
			t.Errorf("subscriber got speed %d, want 10", c.LEDs.Speed)
		}
	case <-time.After(time.Second):
		t.Fatal("no update sent")
	}
	m := readJSON(t, path)
	if _, ok := m["future"]; !ok {
		t.Error("unknown top-level key lost")
	}
	if leds := m["leds"].(map[string]any); leds["later"] != true || leds["speed"] != 10.0 {
		t.Errorf("leds in file = %v", leds)
	}
}
