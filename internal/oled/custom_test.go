package oled

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/config"
)

type el = config.OLEDElement

func page(els ...el) map[string]config.OLEDCustomPage {
	return map[string]config.OLEDCustomPage{"p": {Elements: els}}
}

func text(x, y, size int, align, s string) el {
	return el{Type: "text", X: x, Y: y, Size: size, Align: align, Text: s}
}

func TestCustomPages(t *testing.T) {
	scroll := 3 * time.Second
	placeholders1 := page(
		text(0, 0, 12, "", "{cpu} {temp} {mem}"),
		text(0, 16, 12, "", "{mem_used}"),
		text(0, 32, 12, "", "fan {fan_rpm}"),
		text(0, 48, 12, "", "{ip}"),
	)
	placeholders2 := page(
		text(0, 0, 12, "", "{hostname} {uptime}"),
		text(0, 16, 12, "", "{date} {time}"),
		text(0, 32, 12, "", "{disk}"),
		text(0, 48, 12, "", "{disk:sda} {{x}}"),
	)
	traffic := page(
		text(0, 0, 14, "", "↓{net_rx} ↑{net_tx}"),
		text(0, 22, 12, "", "wg0 {net_rx:wg0}"),
		text(0, 40, 12, "", "eth9 {net_tx:eth9}"),
	)
	nowPlaying := page(
		text(0, 0, 10, "", "NOW PLAYING"),
		el{Type: "line", X: 0, Y: 14, X2: 127, Y2: 14},
		text(0, 22, 14, "", "{var:artist}"),
		text(0, 44, 12, "", "{var:title}"),
	)
	for _, tc := range []struct {
		name  string
		pages map[string]config.OLEDCustomPage
		s     Snapshot
		opt   Options
		t     time.Duration
	}{
		{"custom-elements", page(
			el{Type: "icon", X: 0, Y: 0, Icon: "cpu"},
			text(28, 6, 14, "", "{cpu}"),
			el{Type: "line", X: 0, Y: 27, X2: 127, Y2: 27},
			el{Type: "line", X: 70, Y: 0, X2: 127, Y2: 24},
			el{Type: "bar", X: 0, Y: 32, W: 128, H: 8, Value: "mem"},
			el{Type: "bar", X: 0, Y: 42, W: 128, H: 8, Value: "disk:sda"},
			el{Type: "rect", X: 0, Y: 54, W: 60, H: 10},
			el{Type: "rect", X: 68, Y: 54, W: 60, H: 10, Fill: true},
		), sample(), Options{Scroll: scroll}, 0},
		{"custom-align", page(
			el{Type: "line", X: 64, Y: 0, X2: 64, Y2: 63},
			text(64, 0, 10, "left", "Left"),
			text(64, 20, 14, "center", "Centre"),
			text(64, 44, 18, "right", "Right"),
		), sample(), Options{Scroll: scroll}, 0},
		{"custom-clipped", page(
			text(40, 40, 32, "", "Overflow"),
			el{Type: "icon", X: 120, Y: 56, Icon: "fan"},
		), sample(), Options{Scroll: scroll}, 0},
		{"custom-vars", nowPlaying, sample(), Options{Scroll: scroll}, 0},
		{"custom-vars-unset", nowPlaying, Unknown(), Options{Scroll: scroll}, 0},
		{"custom-placeholders-1", placeholders1, sample(), Options{Scroll: scroll}, 0},
		{"custom-placeholders-1-fahrenheit-second-ip", placeholders1, sample(), Options{Scroll: scroll, Fahrenheit: true}, scroll},
		{"custom-placeholders-2", placeholders2, sample(), Options{Scroll: scroll}, 0},
		{"custom-placeholders-1-unknown", placeholders1, Unknown(), Options{Scroll: scroll}, 0},
		{"custom-placeholders-2-unknown", placeholders2, Unknown(), Options{Scroll: scroll}, 0},
		{"custom-traffic", traffic, sample(), Options{}, 0},
		{"custom-traffic-unknown", traffic, Unknown(), Options{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opt.Custom = tc.pages
			golden(t, tc.name, ASCII(Render("custom:p", tc.s, tc.opt, tc.t)))
		})
	}
}

func TestMissingCustomPageIsBlank(t *testing.T) {
	if strings.Contains(ASCII(Render("custom:gone", sample(), Options{}, 0)), "#") {
		t.Error("a missing custom page drew something")
	}
}

func TestIconsMatchConfig(t *testing.T) {
	if got := slices.Sorted(maps.Keys(icons)); !slices.Equal(got, slices.Sorted(slices.Values(config.OLEDIcons))) {
		t.Errorf("icons %v; config.OLEDIcons %v", got, config.OLEDIcons)
	}
}

func TestPlaceholderValues(t *testing.T) {
	opt := Options{Scroll: time.Second}
	want := map[string]string{
		"cpu": "12%", "temp": "48°C", "mem": "25%", "mem_used": "2.0/8.0 GB", "fan_rpm": "2950",
		"ip": "192.168.178.42", "hostname": "radio-pi", "uptime": "3d 4h", "time": "09:05",
		"date": "2026-12-12", "disk": "41.0/238.0 GB", "var": "Daft Punk",
		// eth0 and wlan0 together, without wg0.
		"net_rx": "12.3 Mb/s", "net_tx": "852 kb/s",
		"containers": "2/3", "containers_unhealthy": "1",
	}
	for _, name := range config.OLEDPlaceholders {
		p := config.TextPart{Name: name}
		if name == "var" {
			p.Arg = "artist"
		}
		if got := value(p, sample(), opt, 0); got != want[name] {
			t.Errorf("{%s} = %q, want %q", name, got, want[name])
		}
		if got := value(p, Unknown(), opt, 0); got != "--" {
			t.Errorf("unknown {%s} = %q, want --", name, got)
		}
	}
	if got := value(config.TextPart{Name: "disk", Arg: "mmcblk0"}, sample(), opt, 0); got != "52.0/58.0 GB" {
		t.Errorf("{disk:mmcblk0} = %q", got)
	}
	if got := value(config.TextPart{Name: "disk", Arg: "sdz"}, sample(), opt, 0); got != "--" {
		t.Errorf("{disk:sdz} = %q", got)
	}
	if got := value(config.TextPart{Name: "var", Arg: "album"}, sample(), opt, 0); got != "--" {
		t.Errorf("unset {var:album} = %q", got)
	}
}

func TestBarValue(t *testing.T) {
	for v, want := range map[string]float64{"cpu": 12.4, "mem": 25.2, "disk": 18, "disk:sda": 33} {
		if got := barValue(v, sample()); got != want {
			t.Errorf("barValue(%q) = %v, want %v", v, got, want)
		}
	}
	for _, v := range []string{"cpu", "mem", "disk", "disk:sda"} {
		if got := barValue(v, Unknown()); got == got { // not NaN
			t.Errorf("unknown barValue(%q) = %v, want NaN", v, got)
		}
	}
}

func TestUptimeFormat(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0m", 59 * time.Second: "0m", 12 * time.Minute: "12m",
		3*time.Hour + 12*time.Minute: "3h 12m", 24 * time.Hour: "1d 0h", 125 * time.Hour: "5d 5h",
	} {
		if got := uptime(d); got != want {
			t.Errorf("uptime(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestTrafficValues(t *testing.T) {
	for _, tc := range []struct {
		bps  float64
		want string
	}{
		{0, "0 b/s"}, {999, "999 b/s"}, {999.6, "1.0 kb/s"}, {850e3, "850 kb/s"}, {12_345_678, "12.3 Mb/s"},
		{99.96e6, "100 Mb/s"}, {1.2e9, "1.2 Gb/s"}, {math.NaN(), "--"},
	} {
		if got := bitrate(tc.bps); got != tc.want {
			t.Errorf("bitrate(%v) = %q; want %q", tc.bps, got, tc.want)
		}
	}
	s := sample()
	for _, tc := range []struct{ text, want string }{
		{"{net_rx:wg0}", "96.0 kb/s"},
		{"{net_tx:eth0}", "850 kb/s"},
		{"{net_rx:eth9}", "--"},
	} {
		if got := fillText(tc.text, s, Options{}, 0); got != tc.want {
			t.Errorf("%s = %q; want %q", tc.text, got, tc.want)
		}
	}
	// One of the Pi's own interfaces unknown: the total is unknown.
	s.Net[1].RxBps = math.NaN()
	if got := fillText("{net_rx}", s, Options{}, 0); got != "--" {
		t.Errorf("with wlan0 unknown: %q; want --", got)
	}
	// Only WireGuard: no total.
	s.Net = s.Net[2:]
	if got := fillText("{net_tx}", s, Options{}, 0); got != "--" {
		t.Errorf("without the Pi's own interfaces: %q; want --", got)
	}
}
