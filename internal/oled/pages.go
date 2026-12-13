package oled

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/stats"
)

// Snapshot holds the figures the pages show.
type Snapshot struct {
	CPUPercent float64 // NaN when unknown
	TempC      float64 // NaN when unknown
	Memory     stats.Memory
	HaveMemory bool
	FanRPM     int // -1 when unknown
	IPs        []stats.IP
	Disks      []stats.Disk
	Hostname   string            // "" when unknown
	Uptime     time.Duration     // -1 when unknown
	Now        time.Time         // zero when unknown
	Vars       map[string]string // set through the API; see Vars
	// Net is the traffic of the Pi's own interfaces and WireGuard; nil when
	// unknown.
	Net []stats.Rate
	// Containers counts the Docker containers; nil when picontrol may not
	// ask Docker.
	Containers *stats.ContainerCounts
}

// Unknown returns a Snapshot with every figure missing.
func Unknown() Snapshot {
	return Snapshot{CPUPercent: math.NaN(), TempC: math.NaN(), FanRPM: -1, Uptime: -1}
}

// Options are the settings that change how pages look.
type Options struct {
	// Fahrenheit shows temperatures in °F instead of °C.
	Fahrenheit bool
	// Scroll is how long each IP, or group of three IPs or disks, is shown.
	Scroll time.Duration
	// Custom holds the custom pages by name.
	Custom map[string]config.OLEDCustomPage
	// Motion restarts scrolling text when it changes; nil starts it at
	// page time 0.
	Motion *Motion
}

// renderMu serialises Render: font faces keep scratch buffers and may not
// be used by two goroutines at once.
var renderMu sync.Mutex

// Render draws page ("mix", "performance", "ips", "disk", "traffic" or
// "custom:<name>" from opt.Custom) t after it was first shown; t picks
// which IPs or disks are on screen. An unknown page is blank. It is safe to
// call from several goroutines.
func Render(page string, s Snapshot, opt Options, t time.Duration) *image.Gray {
	img, _ := RenderFrame(page, s, opt, t)
	return img
}

// RenderFrame is Render, and also returns whether the page moves: whether
// it has scrolling text that doesn't fit, so that it needs redrawing more
// often than its figures change.
func RenderFrame(page string, s Snapshot, opt Options, t time.Duration) (img *image.Gray, moving bool) {
	renderMu.Lock()
	defer renderMu.Unlock()
	c := newCanvas()
	switch page {
	case "mix":
		mix(c, s, opt, t)
	case "performance":
		performance(c, s, opt)
	case "ips":
		ips(c, s, opt, t)
	case "disk":
		disks(c, s, opt, t)
	case "traffic":
		traffic(c, s)
	default:
		if name, ok := strings.CutPrefix(page, config.OLEDCustomPrefix); ok {
			moving = custom(c, name, opt.Custom[name], s, opt, t)
		}
	}
	return c.finish(), moving
}

// PowerOff draws the screen shown while the power button is held for a
// shutdown. It is safe to call from several goroutines.
func PowerOff() *image.Gray {
	renderMu.Lock()
	defer renderMu.Unlock()
	c := newCanvas()
	centred(c, 8, iconPower, "POWER OFF")
	return c.finish()
}

// mix: three rows of 20 px icons with a value beside each, 2 px apart:
// one IP at a time, CPU use and temperature, RAM use. The icons stand in
// for labels, which don't fit with spacing between the rows.
func mix(c canvas, s Snapshot, opt Options, t time.Duration) {
	if len(s.IPs) == 0 {
		row(c, 0, 0, iconError, "DISCONNECTED")
	} else {
		ip := s.IPs[item(t, opt.Scroll, len(s.IPs))]
		row(c, 0, 0, ipIcon(ip), ip.Addr)
	}
	row(c, 0, 22, iconCPUSmall, percent(s.CPUPercent))
	row(c, 66, 22, iconTempSmall, temperature(s.TempC, opt.Fahrenheit))
	row(c, 0, 44, iconRAMSmall, memPercent(s))
}

// row draws a 20 px icon with 14 px text beside it, centred on the icon.
func row(c canvas, x, y int, ic icon, text string) {
	c.icon(x, y, ic)
	c.text(x+24, y+5, 14, text)
}

// performance: CPU and temperature at the top, RAM with its amount and
// the CPU fan's speed at the bottom.
func performance(c canvas, s Snapshot, opt Options) {
	reading(c, 0, 0, iconCPU, "CPU", percent(s.CPUPercent), 16)
	reading(c, 66, 0, iconTemp, "TEMP", temperature(s.TempC, opt.Fahrenheit), 16)
	reading(c, 0, 28, iconRAM, "RAM", memPercent(s), 14)
	rpm := "--"
	if s.FanRPM >= 0 {
		rpm = fmt.Sprint(s.FanRPM)
	}
	reading(c, 66, 28, iconFan, "FAN", rpm, 14)
	amount := "--"
	if s.HaveMemory {
		amount = sizes(s.Memory.Used, s.Memory.Total)
	}
	c.text(0, 54, 12, amount)
}

// ips: three IPs at a time.
func ips(c canvas, s Snapshot, opt Options, t time.Duration) {
	if len(s.IPs) == 0 {
		centred(c, 8, iconError, "DISCONNECTED")
		return
	}
	for i, ip := range group(s.IPs, t, opt.Scroll) {
		row(c, 0, 22*i, ipIcon(ip), ip.Addr)
	}
}

// disks: three disks at a time, each with its use and a bar.
func disks(c canvas, s Snapshot, opt Options, t time.Duration) {
	if len(s.Disks) == 0 {
		centred(c, 8, iconError, "NO DISKS")
		return
	}
	for i, d := range group(s.Disks, t, opt.Scroll) {
		y := 21 * i
		c.icon(0, y, diskIcon(d))
		c.text(24, y+1, 12, sizes(d.Used, d.Total))
		c.bar(24, y+14, 104, 5, d.Percent)
	}
}

// traffic: what the Pi's own interfaces receive and send, the same total
// as {net_rx} and {net_tx}.
func traffic(c canvas, s Snapshot) {
	rx := findRate(s.Net, "", func(r stats.Rate) float64 { return r.RxBps })
	tx := findRate(s.Net, "", func(r stats.Rate) float64 { return r.TxBps })
	arrowReading(c, 0, "↓", "RECEIVED", bitrate(rx))
	arrowReading(c, 33, "↑", "SENT", bitrate(tx))
}

// arrowReading draws a large arrow, a small label and a value beside it.
func arrowReading(c canvas, y int, arrow, label, value string) {
	c.text(0, y+2, 24, arrow)
	c.text(24, y+1, 10, label)
	c.text(min(24, Width-textWidth(16, value)), y+12, 16, value)
}

// reading draws an icon, a small label and a value beside it. The value is
// moved left if it would run off the screen.
func reading(c canvas, x, y int, ic icon, label, value string, size int) {
	c.icon(x, y, ic)
	c.text(x+27, y+1, 10, label)
	vx := min(x+27, Width-textWidth(size, value))
	c.text(vx, y+12, size, value)
}

// centred draws an icon above a line of text, both centred.
func centred(c canvas, y int, ic icon, text string) {
	c.icon((Width-ic.size)/2, y, ic)
	c.text((Width-textWidth(14, text))/2, y+ic.size+6, 14, text)
}

func ipIcon(ip stats.IP) icon {
	if ip.WiFi {
		return iconWiFi
	}
	return iconLAN
}

func diskIcon(d stats.Disk) icon {
	switch d.Kind {
	case "nvme":
		return iconNVMe
	case "usb":
		return iconUSB
	default:
		return iconSD
	}
}

// item returns which of n items to show at t, moving on every scroll.
func item(t, scroll time.Duration, n int) int {
	if n == 0 || scroll <= 0 {
		return 0
	}
	return int(t/scroll) % n
}

// group returns the three items to show at t.
func group[T any](all []T, t, scroll time.Duration) []T {
	groups := (len(all) + 2) / 3
	start := 3 * item(t, scroll, groups)
	return all[start:min(start+3, len(all))]
}

func percent(p float64) string {
	if math.IsNaN(p) {
		return "--"
	}
	return fmt.Sprintf("%d%%", int(math.Round(min(max(p, 0), 100))))
}

// bitrate formats bits per second in decimal units, as link speeds are:
// "850 kb/s", "12.3 Mb/s"; "--" for NaN.
func bitrate(bps float64) string {
	if math.IsNaN(bps) {
		return "--"
	}
	units := []string{"b/s", "kb/s", "Mb/s", "Gb/s"}
	i := 0
	for bps >= 999.5 && i < len(units)-1 {
		bps /= 1000
		i++
	}
	if i == 0 || bps >= 99.95 {
		return fmt.Sprintf("%.0f %s", bps, units[i])
	}
	return fmt.Sprintf("%.1f %s", bps, units[i])
}

func memPercent(s Snapshot) string {
	if !s.HaveMemory {
		return "--"
	}
	return percent(s.Memory.Percent)
}

func temperature(c float64, fahrenheit bool) string {
	if math.IsNaN(c) {
		return "--"
	}
	if fahrenheit {
		return fmt.Sprintf("%d°F", int(math.Round(c*9/5+32)))
	}
	return fmt.Sprintf("%d°C", int(math.Round(c)))
}

// sizes formats "used/total unit" in GB, or TB from 1024 GB, with one
// decimal: "12.3/58.0 GB". Units are powers of 1024, as `df -h` and `free -h`
// count them.
func sizes(used, total uint64) string {
	const gb = 1 << 30
	unit, div := "GB", float64(gb)
	if total >= 1024*gb {
		unit, div = "TB", 1024*gb
	}
	return fmt.Sprintf("%.1f/%.1f %s", float64(used)/div, float64(total)/div, unit)
}
