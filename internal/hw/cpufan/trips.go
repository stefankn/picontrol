package cpufan

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// The limits of a fan curve temperature, in °C (D5).
const (
	MinTripC = 30
	MaxTripC = 90
)

// CurveSteps is the number of temperatures in a fan curve: one per fan
// step above 0.
const CurveSteps = 4

// ErrCurveShape is returned when the zone doesn't have exactly CurveSteps
// active trip points, so a curve can't be mapped onto it.
var ErrCurveShape = fmt.Errorf("thermal zone does not have %d active trip points", CurveSteps)

// writeInt is swapped in tests to watch or falsify each write.
var writeInt = sysfs.WriteInt

// ActiveTrips returns the zone's trip points of type "active", in index
// order. These are the ones that switch the fan's steps.
func (f *Fan) ActiveTrips() ([]Trip, error) {
	trips, err := f.Trips()
	if err != nil {
		return nil, err
	}
	var active []Trip
	for _, t := range trips {
		if t.Type == "active" {
			active = append(active, t)
		}
	}
	return active, nil
}

// SetCurve writes the fan curve to the zone's active trip points: tempsC[i]
// is the temperature at which the fan goes to step i+1. The values must be
// strictly increasing and between MinTripC and MaxTripC. Other trip points,
// such as the critical one, are never touched.
func (f *Fan) SetCurve(tempsC [CurveSteps]float64) error {
	var mc [CurveSteps]int
	for i, t := range tempsC {
		if math.IsNaN(t) || t < MinTripC || t > MaxTripC {
			return fmt.Errorf("fan curve: %v °C is outside %d to %d °C", t, MinTripC, MaxTripC)
		}
		mc[i] = int(math.Round(t * 1000))
		if i > 0 && mc[i] <= mc[i-1] {
			return fmt.Errorf("fan curve: %v °C is not above %v °C", t, tempsC[i-1])
		}
	}

	active, err := f.ActiveTrips()
	if err != nil {
		return err
	}
	if len(active) != CurveSteps {
		return ErrCurveShape
	}
	want := make(map[int]int, CurveSteps)
	for i, t := range active {
		want[t.Index] = mc[i]
	}
	return f.writeTrips(want)
}

// writeTrips sets trip points (index → millidegrees) and reads them back.
// The order of the writes keeps the trips increasing at every step, so the
// kernel never sees two trips swap places: first the trips that go up, from
// the highest down, then those that go down, from the lowest up. Trips that
// keep their value are not written.
func (f *Fan) writeTrips(want map[int]int) error {
	trips, err := f.Trips()
	if err != nil {
		return err
	}
	byIndex := make(map[int]Trip, len(trips))
	for _, t := range trips {
		byIndex[t.Index] = t
	}
	cur := make(map[int]int, len(want))
	for i := range want {
		t, ok := byIndex[i]
		if !ok || t.Type != "active" {
			return fmt.Errorf("trip point %d is not an active trip of %s", i, f.Zone())
		}
		cur[i] = int(math.Round(t.TempC * 1000))
	}

	write := func(i int) error {
		if err := writeInt(f.tripPath(i), want[i]); err != nil {
			return fmt.Errorf("write trip point %d: %w", i, err)
		}
		return nil
	}
	order := slices.Collect(maps.Keys(want))
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(cur[a], cur[b]) })
	for _, i := range slices.Backward(order) {
		if want[i] > cur[i] {
			if err := write(i); err != nil {
				return err
			}
		}
	}
	for _, i := range order {
		if want[i] < cur[i] {
			if err := write(i); err != nil {
				return err
			}
		}
	}

	var errs []error
	for _, i := range order {
		w := want[i]
		got, err := sysfs.ReadInt(f.tripPath(i))
		if err != nil {
			errs = append(errs, err)
		} else if got != w {
			errs = append(errs, fmt.Errorf("trip point %d reads %d after writing %d", i, got, w))
		}
	}
	return errors.Join(errs...)
}

func (f *Fan) tripPath(i int) string {
	return filepath.Join(f.zoneDir, fmt.Sprintf("trip_point_%d_temp", i))
}

// GrantTrips gives group gid write access to the temperature files of the
// zone's active trip points, so a service that isn't root can set the fan
// curve (D7). Other trip points, such as the critical one, are left as they
// are. sysfs resets the permissions at each boot, so the systemd unit does
// this, as root, before every start. It returns the indexes it changed.
func (f *Fan) GrantTrips(gid int) ([]int, error) {
	active, err := f.ActiveTrips()
	if err != nil {
		return nil, err
	}
	var done []int
	for _, t := range active {
		p := f.tripPath(t.Index)
		if err := os.Chown(p, -1, gid); err != nil {
			return done, err
		}
		if err := os.Chmod(p, 0o664); err != nil {
			return done, err
		}
		done = append(done, t.Index)
	}
	return done, nil
}
