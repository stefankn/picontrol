package oled

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/stats"
)

// icons are the icons a custom page can use, by the names in
// config.OLEDIcons.
var icons = map[string]icon{
	"cpu": iconCPU, "temp": iconTemp, "ram": iconRAM, "fan": iconFan,
	"lan": iconLAN, "wifi": iconWiFi, "error": iconError, "power": iconPower,
	"sd": iconSD, "nvme": iconNVMe, "usb": iconUSB,
	"cpu_small": iconCPUSmall, "temp_small": iconTempSmall, "ram_small": iconRAMSmall,
}

// custom draws the elements of custom page name in order, and returns
// whether any of them moves. The config was validated, so an element it
// can't draw is skipped.
func custom(c canvas, name string, p config.OLEDCustomPage, s Snapshot, opt Options, t time.Duration) (moving bool) {
	for i, e := range p.Elements {
		switch e.Type {
		case "text":
			text := fillText(e.Text, s, opt, t)
			if drawText(c, e, text, opt.Motion.since(name, i, text, t)) {
				moving = true
			}
		case "icon":
			if ic, ok := icons[e.Icon]; ok {
				c.icon(e.X, e.Y, ic)
			}
		case "bar":
			c.bar(e.X, e.Y, e.W, e.H, barValue(e.Value, s))
		case "line":
			c.line(e.X, e.Y, e.X2, e.Y2)
		case "rect":
			if e.Fill {
				c.fillRect(e.X, e.Y, e.W, e.H)
			} else {
				c.outline(e.X, e.Y, e.W, e.H)
			}
		}
	}
	return moving
}

// fillText replaces the placeholders in text with their values.
func fillText(text string, s Snapshot, opt Options, t time.Duration) string {
	parts, err := config.ParseText(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Name == "" {
			b.WriteString(p.Literal)
		} else {
			b.WriteString(value(p, s, opt, t))
		}
	}
	return b.String()
}

// value returns a placeholder's value, or "--" when it isn't known.
func value(p config.TextPart, s Snapshot, opt Options, t time.Duration) string {
	const unknown = "--"
	switch p.Name {
	case "cpu":
		return percent(s.CPUPercent)
	case "temp":
		return temperature(s.TempC, opt.Fahrenheit)
	case "mem":
		return memPercent(s)
	case "mem_used":
		if s.HaveMemory {
			return sizes(s.Memory.Used, s.Memory.Total)
		}
	case "fan_rpm":
		if s.FanRPM >= 0 {
			return fmt.Sprint(s.FanRPM)
		}
	case "ip":
		if len(s.IPs) > 0 {
			return s.IPs[item(t, opt.Scroll, len(s.IPs))].Addr
		}
	case "hostname":
		if s.Hostname != "" {
			return s.Hostname
		}
	case "uptime":
		if s.Uptime >= 0 {
			return uptime(s.Uptime)
		}
	case "time":
		if !s.Now.IsZero() {
			return s.Now.Format("15:04")
		}
	case "date":
		if !s.Now.IsZero() {
			return s.Now.Format("2006-01-02")
		}
	case "disk":
		if d, ok := findDisk(s.Disks, p.Arg); ok {
			return sizes(d.Used, d.Total)
		}
	case "net_rx":
		return bitrate(findRate(s.Net, p.Arg, func(r stats.Rate) float64 { return r.RxBps }))
	case "net_tx":
		return bitrate(findRate(s.Net, p.Arg, func(r stats.Rate) float64 { return r.TxBps }))
	case "containers":
		if c := s.Containers; c != nil {
			return fmt.Sprintf("%d/%d", c.Running, c.Total)
		}
	case "containers_unhealthy":
		if c := s.Containers; c != nil {
			return fmt.Sprint(c.Unhealthy)
		}
	case "var":
		if v := s.Vars[p.Arg]; v != "" {
			return v
		}
	}
	return unknown
}

// barValue returns the percentage a bar shows, NaN when it isn't known.
func barValue(v string, s Snapshot) float64 {
	var disk string
	switch {
	case v == "cpu":
		return s.CPUPercent
	case v == "mem" && s.HaveMemory:
		return s.Memory.Percent
	case v == "disk": // the root disk
	case strings.HasPrefix(v, "disk:"):
		disk = strings.TrimPrefix(v, "disk:")
	default:
		return math.NaN()
	}
	if d, ok := findDisk(s.Disks, disk); ok {
		return d.Percent
	}
	return math.NaN()
}

// findRate returns one rate of the interface called name, or for "" the
// sum of the Pi's own interfaces, which WireGuard's traffic also crosses.
// NaN when unknown.
func findRate(rates []stats.Rate, name string, of func(stats.Rate) float64) float64 {
	sum, n := 0.0, 0
	for _, r := range rates {
		switch {
		case name != "" && r.Interface == name:
			return of(r)
		case name == "" && r.Physical:
			sum += of(r) // NaN stays NaN
			n++
		}
	}
	if n == 0 {
		return math.NaN()
	}
	return sum
}

// findDisk returns the disk called name, or the root disk for "".
func findDisk(disks []stats.Disk, name string) (stats.Disk, bool) {
	for _, d := range disks {
		if (name == "" && d.Root) || (name != "" && d.Name == name) {
			return d, true
		}
	}
	return stats.Disk{}, false
}

// uptime formats d as "5d 3h", "3h 12m" or "12m".
func uptime(d time.Duration) string {
	m := int(d / time.Minute)
	switch h := m / 60; {
	case h >= 24:
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m%60)
	}
	return fmt.Sprintf("%dm", m)
}
