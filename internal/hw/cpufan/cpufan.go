// Package cpufan reads the CPU thermal zone and the Raspberry Pi 5's
// pwm-fan cooling device from sysfs.
package cpufan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// ErrNoFan is returned by the fan readings when no pwm-fan is present.
var ErrNoFan = errors.New("no CPU fan")

const (
	zoneType = "cpu-thermal"
	fanType  = "pwm-fan"
)

// Trip is one trip point of the thermal zone.
type Trip struct {
	Index int
	Type  string // "active", "critical", ...
	TempC float64
	HystC float64
}

// Fan gives access to the CPU thermal zone and, if present, the CPU fan.
// The paths are found once by Open; every reading goes to sysfs.
type Fan struct {
	zoneDir string
	// FellBack is true when no zone has type cpu-thermal and thermal_zone0
	// is used instead.
	FellBack bool
	fanDir   string // cooling device; empty when there is no fan
	rpmPath  string // fan1_input; empty when there is no tachometer
}

// Open finds the thermal zone, the pwm-fan cooling device and its
// tachometer under root. Only a missing thermal zone is an error.
func Open(root string) (*Fan, error) {
	thermal := filepath.Join(root, "sys/class/thermal")
	f := &Fan{}

	zones, _ := filepath.Glob(filepath.Join(thermal, "thermal_zone*"))
	sortNumeric(zones, "thermal_zone")
	for _, z := range zones {
		if t, err := sysfs.ReadString(filepath.Join(z, "type")); err == nil && t == zoneType {
			f.zoneDir = z
			break
		}
	}
	if f.zoneDir == "" {
		z := filepath.Join(thermal, "thermal_zone0")
		if _, err := os.Stat(z); err != nil {
			return nil, fmt.Errorf("no thermal zone found in %s", thermal)
		}
		f.zoneDir, f.FellBack = z, true
	}

	platform := filepath.Join(root, "sys/devices/platform/cooling_fan")
	if _, err := os.Stat(platform); err == nil {
		devs, _ := filepath.Glob(filepath.Join(thermal, "cooling_device*"))
		sortNumeric(devs, "cooling_device")
		for _, d := range devs {
			if t, err := sysfs.ReadString(filepath.Join(d, "type")); err == nil && t == fanType {
				f.fanDir = d
				break
			}
		}
		if f.fanDir != "" {
			rpm, _ := filepath.Glob(filepath.Join(platform, "hwmon/hwmon*/fan1_input"))
			if len(rpm) > 0 {
				f.rpmPath = rpm[0]
			}
		}
	}
	return f, nil
}

// Zone returns the thermal zone's directory name, such as "thermal_zone0".
func (f *Fan) Zone() string { return filepath.Base(f.zoneDir) }

// TempC returns the CPU temperature in °C.
func (f *Fan) TempC() (float64, error) {
	m, err := sysfs.ReadInt(filepath.Join(f.zoneDir, "temp"))
	return milli(m), err
}

// Trips returns the zone's trip points in index order.
func (f *Fan) Trips() ([]Trip, error) {
	var trips []Trip
	for i := 0; ; i++ {
		base := filepath.Join(f.zoneDir, fmt.Sprintf("trip_point_%d_", i))
		typ, err := sysfs.ReadString(base + "type")
		if errors.Is(err, os.ErrNotExist) {
			return trips, nil
		}
		if err != nil {
			return nil, err
		}
		temp, err := sysfs.ReadInt(base + "temp")
		if err != nil {
			return nil, err
		}
		// Some kernels have no hyst file for a trip; treat that as 0.
		hyst, err := sysfs.ReadInt(base + "hyst")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		trips = append(trips, Trip{Index: i, Type: typ, TempC: milli(temp), HystC: milli(hyst)})
	}
}

// HasFan reports whether a pwm-fan cooling device was found.
func (f *Fan) HasFan() bool { return f.fanDir != "" }

// CoolingDevice returns the cooling device's directory name, such as
// "cooling_device0", or "" without a fan.
func (f *Fan) CoolingDevice() string {
	if f.fanDir == "" {
		return ""
	}
	return filepath.Base(f.fanDir)
}

// Step returns the fan's current speed step (cur_state).
func (f *Fan) Step() (int, error) { return f.readFan("cur_state") }

// MaxStep returns the fan's highest speed step (max_state).
func (f *Fan) MaxStep() (int, error) { return f.readFan("max_state") }

func (f *Fan) readFan(name string) (int, error) {
	if f.fanDir == "" {
		return 0, ErrNoFan
	}
	return sysfs.ReadInt(filepath.Join(f.fanDir, name))
}

// RPM returns the fan's speed from its tachometer.
func (f *Fan) RPM() (int, error) {
	if f.fanDir == "" {
		return 0, ErrNoFan
	}
	if f.rpmPath == "" {
		return 0, errors.New("no fan tachometer")
	}
	return sysfs.ReadInt(f.rpmPath)
}

func milli(n int) float64 { return float64(n) / 1000 }

// sortNumeric sorts paths like ".../thermal_zone10" by their number, so
// thermal_zone2 comes before thermal_zone10.
func sortNumeric(paths []string, prefix string) {
	num := func(p string) int {
		n, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(p), prefix))
		return n
	}
	sort.Slice(paths, func(i, j int) bool { return num(paths[i]) < num(paths[j]) })
}
