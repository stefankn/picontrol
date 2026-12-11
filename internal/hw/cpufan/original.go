package cpufan

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// OriginalFile is the name of the file, in picontrol's state directory,
// that keeps the trip points as the kernel set them at boot.
const OriginalFile = "original-trips.json"

// original is the content of OriginalFile.
type original struct {
	// BootID tells whether the trips were saved during the current boot.
	// Trips reset at each boot, so only then are the live values
	// picontrol's own rather than the kernel's.
	BootID string `json:"boot_id"`
	Zone   string `json:"zone"`
	// TripsMC maps a trip point's index to its temperature in millidegrees.
	TripsMC map[string]int `json:"trips_mc"`
}

// SaveOriginal records the zone's active trip points in statePath, unless
// they were already recorded during this boot. Call it before the first
// SetCurve, so the file holds the kernel's values and not picontrol's.
// root is the filesystem root that holds /proc.
func (f *Fan) SaveOriginal(root, statePath string) error {
	bootID, err := sysfs.ReadString(filepath.Join(root, "proc/sys/kernel/random/boot_id"))
	if err != nil {
		return fmt.Errorf("read boot id: %w", err)
	}
	if saved, err := readOriginal(statePath); err == nil && saved.BootID == bootID {
		return nil
	}

	active, err := f.ActiveTrips()
	if err != nil {
		return err
	}
	o := original{BootID: bootID, Zone: f.Zone(), TripsMC: map[string]int{}}
	for _, t := range active {
		o.TripsMC[strconv.Itoa(t.Index)] = int(math.Round(t.TempC * 1000))
	}
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(statePath, append(data, '\n'))
}

// RestoreOriginal writes the trip points saved by SaveOriginal back to the
// zone. It returns an error matching os.ErrNotExist when nothing was saved.
func (f *Fan) RestoreOriginal(statePath string) error {
	o, err := readOriginal(statePath)
	if err != nil {
		return err
	}
	if o.Zone != f.Zone() {
		return fmt.Errorf("%s holds trips of %s, but the CPU zone is %s", statePath, o.Zone, f.Zone())
	}
	want := make(map[int]int, len(o.TripsMC))
	for k, v := range o.TripsMC {
		i, err := strconv.Atoi(k)
		if err != nil {
			return fmt.Errorf("%s: bad trip index %q", statePath, k)
		}
		want[i] = v
	}
	if len(want) == 0 {
		return fmt.Errorf("%s holds no trip points", statePath)
	}
	return f.writeTrips(want)
}

func readOriginal(path string) (original, error) {
	var o original
	data, err := os.ReadFile(path)
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return o, fmt.Errorf("%s: %w", path, err)
	}
	return o, nil
}

// writeAtomic writes a temporary file next to path and renames it over
// path, so a crash never leaves half a file.
func writeAtomic(path string, data []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
