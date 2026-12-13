package oled

import (
	"flag"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

const gib = 1 << 30

func sample() Snapshot {
	return Snapshot{
		CPUPercent: 12.4,
		TempC:      47.6,
		Memory:     stats.Memory{Total: 8 * gib, Used: 2 * gib, Percent: 25.2},
		HaveMemory: true,
		FanRPM:     2950,
		IPs: []stats.IP{
			{Interface: "eth0", Addr: "192.168.178.42"},
			{Interface: "eth1", Addr: "10.0.0.5"},
			{Interface: "enx0", Addr: "172.16.254.10"},
			{Interface: "wlan0", Addr: "192.168.178.43", WiFi: true},
		},
		Disks: []stats.Disk{
			{Name: "nvme0n1", Kind: "nvme", Root: true, Total: 238 * gib, Used: 41 * gib, Percent: 18},
			{Name: "mmcblk0", Kind: "sd", Total: 58 * gib, Used: 52 * gib, Percent: 94},
			{Name: "sda", Kind: "usb", Total: 1900 * gib, Used: 600 * gib, Percent: 33},
		},
		Hostname: "radio-pi",
		Uptime:   76*time.Hour + 12*time.Minute,
		Now:      time.Date(2026, 12, 12, 9, 5, 0, 0, time.UTC),
		Vars:     map[string]string{"artist": "Daft Punk", "title": "Something About Us"},
		Net: []stats.Rate{
			{Interface: "eth0", Kind: stats.KindEthernet, Physical: true, RxBps: 12.3e6, TxBps: 850e3},
			{Interface: "wlan0", Kind: stats.KindWiFi, Physical: true, RxBps: 0, TxBps: 2400},
			{Interface: "wg0", Kind: stats.KindVPN, RxBps: 96e3, TxBps: 240e3},
		},
		Containers: &stats.ContainerCounts{Running: 2, Total: 3, Unhealthy: 1},
	}
}

func TestPages(t *testing.T) {
	scroll := 3 * time.Second
	none := sample()
	none.IPs, none.Disks = nil, nil
	moreDisks := sample()
	moreDisks.Disks = append(moreDisks.Disks, stats.Disk{Name: "sdb", Kind: "usb", Total: 32 * gib, Used: 1 * gib, Percent: 3})

	for _, tc := range []struct {
		name, page string
		s          Snapshot
		opt        Options
		t          time.Duration
	}{
		{"mix", "mix", sample(), Options{Scroll: scroll}, 0},
		{"mix-second-ip", "mix", sample(), Options{Scroll: scroll}, scroll},
		{"mix-disconnected-fahrenheit", "mix", none, Options{Scroll: scroll, Fahrenheit: true}, 0},
		{"mix-unknown", "mix", Unknown(), Options{Scroll: scroll}, 0},
		{"performance", "performance", sample(), Options{Scroll: scroll}, 0},
		{"performance-fahrenheit", "performance", sample(), Options{Scroll: scroll, Fahrenheit: true}, 0},
		{"performance-unknown", "performance", Unknown(), Options{Scroll: scroll}, 0},
		{"ips", "ips", sample(), Options{Scroll: scroll}, 0},
		{"ips-second-group", "ips", sample(), Options{Scroll: scroll}, scroll},
		{"ips-disconnected", "ips", none, Options{Scroll: scroll}, 0},
		{"disk", "disk", sample(), Options{Scroll: scroll}, 0},
		{"disk-second-group", "disk", moreDisks, Options{Scroll: scroll}, scroll},
		{"disk-none", "disk", none, Options{Scroll: scroll}, 0},
		{"traffic", "traffic", sample(), Options{}, 0},
		{"traffic-unknown", "traffic", Unknown(), Options{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			golden(t, tc.name, ASCII(Render(tc.page, tc.s, tc.opt, tc.t)))
		})
	}
}

func TestPowerOff(t *testing.T) {
	golden(t, "power-off", ASCII(PowerOff()))
}

// golden compares got with testdata/<name>.txt, or rewrites that file with
// -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".txt")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from %s (run with -update to accept):\n%s", name, path, got)
	}
}

func TestFormats(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{percent(12.5), "13%"},
		{percent(104), "100%"},
		{percent(math.NaN()), "--"},
		{temperature(47.6, false), "48°C"},
		{temperature(47.6, true), "118°F"},
		{temperature(math.NaN(), true), "--"},
		{sizes(2*gib, 8*gib), "2.0/8.0 GB"},
		{sizes(600*gib, 1900*gib), "0.6/1.9 TB"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestRenderIsTwoTone(t *testing.T) {
	img := Render("mix", sample(), Options{Scroll: time.Second}, 0)
	for _, v := range img.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("pixel value %d; want only 0 and 255", v)
		}
	}
	if !strings.Contains(ASCII(img), "#") {
		t.Error("mix page is empty")
	}
}
