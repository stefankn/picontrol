package web

import (
	"math"
	"time"

	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/stats"
)

// Status is what the API reports about the hardware and the system, once a
// second. Values that can't be read are null. Temperatures are in °C; the
// UI converts them with the config's temperature_unit.
type Status struct {
	Time         time.Time `json:"time"`
	TemperatureC *float64  `json:"temperature_c"`
	CPUFan       CPUFan    `json:"cpu_fan"`
	CaseFans     CaseFans  `json:"case_fans"`
	CPUPercent   *float64  `json:"cpu_percent"`
	Memory       *Memory   `json:"memory"`
	Disks        []Disk    `json:"disks"`
	IPs          []IP      `json:"ips"`
	Network      []NetRate `json:"network"`
}

// NetRate is an interface's traffic over the last second, in bits per
// second; null before there are two readings.
type NetRate struct {
	Interface string   `json:"interface"`
	Kind      string   `json:"kind"`
	Physical  bool     `json:"physical"`
	RxBps     *float64 `json:"rx_bps"`
	TxBps     *float64 `json:"tx_bps"`
}

// CPUFan is the Pi 5's PWM fan. Present is false without a pwm-fan device.
type CPUFan struct {
	Present bool `json:"present"`
	Step    *int `json:"step"`
	MaxStep *int `json:"max_step"`
	RPM     *int `json:"rpm"`
}

// CaseFans is the case fans' GPIO line. On is null until the line is open.
type CaseFans struct {
	On *bool `json:"on"`
}

// Memory is RAM use in bytes.
type Memory struct {
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Percent float64 `json:"percent"`
}

// Disk is one disk's use in bytes.
type Disk struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"` // "sd", "nvme" or "usb"
	Root    bool    `json:"root"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Percent float64 `json:"percent"`
}

// IP is one IPv4 address of a LAN or Wi-Fi interface.
type IP struct {
	Interface string `json:"interface"`
	Addr      string `json:"addr"`
	WiFi      bool   `json:"wifi"`
}

// StatusSource collects a Status from the drivers. Any of its functions may
// be nil, which leaves its values null.
type StatusSource struct {
	// Sample reads CPU, memory, temperature, fan RPM, IPs and disks, such
	// as control.Sampler.Sample. CPU use is measured between calls.
	Sample func() oled.Snapshot
	// FanStep and FanMaxStep read the CPU fan; nil without a pwm-fan.
	FanStep    func() (int, error)
	FanMaxStep func() (int, error)
	// CaseFans reports the case fans' state, such as control.CaseFans.On.
	CaseFans func() (on, known bool)
	// Traffic measures the interfaces' traffic since its previous call,
	// such as (*stats.Traffic).Read.
	Traffic func(time.Time) []stats.Rate
}

// Collect reads everything once.
func (s StatusSource) Collect() Status {
	st, _ := s.collect()
	return st
}

// collect reads everything once, and also returns the OLED snapshot the
// status was made from (oled.Unknown without Sample).
func (s StatusSource) collect() (Status, oled.Snapshot) {
	st := Status{Time: time.Now(), Disks: []Disk{}, IPs: []IP{}, Network: []NetRate{}}
	snap := oled.Unknown()
	if s.Sample != nil {
		snap = s.Sample()
		st.TemperatureC = number(snap.TempC)
		st.CPUPercent = number(snap.CPUPercent)
		if snap.HaveMemory {
			st.Memory = &Memory{Total: snap.Memory.Total, Used: snap.Memory.Used, Percent: snap.Memory.Percent}
		}
		if snap.FanRPM >= 0 {
			st.CPUFan.RPM = &snap.FanRPM
		}
		for _, d := range snap.Disks {
			st.Disks = append(st.Disks, Disk{Name: d.Name, Kind: d.Kind, Root: d.Root, Total: d.Total, Used: d.Used, Percent: d.Percent})
		}
		for _, ip := range snap.IPs {
			st.IPs = append(st.IPs, IP{Interface: ip.Interface, Addr: ip.Addr, WiFi: ip.WiFi})
		}
	}
	if s.FanStep != nil {
		st.CPUFan.Present = true
		st.CPUFan.Step = read(s.FanStep)
		if s.FanMaxStep != nil {
			st.CPUFan.MaxStep = read(s.FanMaxStep)
		}
	}
	if s.CaseFans != nil {
		if on, known := s.CaseFans(); known {
			st.CaseFans.On = &on
		}
	}
	if s.Traffic != nil {
		for _, r := range s.Traffic(st.Time) {
			st.Network = append(st.Network, NetRate{Interface: r.Interface, Kind: r.Kind, Physical: r.Physical, RxBps: whole(r.RxBps), TxBps: whole(r.TxBps)})
		}
	}
	return st, snap
}

// whole rounds f to a whole number; nil for NaN.
func whole(f float64) *float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	v := math.Round(f)
	return &v
}

func number(f float64) *float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

func read(f func() (int, error)) *int {
	n, err := f()
	if err != nil {
		return nil
	}
	return &n
}
