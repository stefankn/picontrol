package cpufan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// recordWrites swaps writeInt for the test. After each write it checks that
// the active trips are still strictly increasing, and it returns the paths
// written, in order.
func recordWrites(t *testing.T, f *Fan) *[]string {
	t.Helper()
	var written []string
	orig := writeInt
	t.Cleanup(func() { writeInt = orig })
	writeInt = func(path string, n int) error {
		if err := orig(path, n); err != nil {
			return err
		}
		written = append(written, filepath.Base(path))
		trips, err := f.ActiveTrips()
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(trips); i++ {
			if trips[i].TempC <= trips[i-1].TempC {
				t.Errorf("after writing %s: trips out of order: %+v", filepath.Base(path), trips)
			}
		}
		return nil
	}
	return &written
}

func tempsC(t *testing.T, f *Fan) []float64 {
	t.Helper()
	trips, err := f.Trips()
	if err != nil {
		t.Fatal(err)
	}
	var out []float64
	for _, tr := range trips {
		out = append(out, tr.TempC)
	}
	return out
}

func TestSetCurve(t *testing.T) {
	tests := []struct {
		name  string
		curve [4]float64
		// writes lists the trip files written, in order.
		writes []string
	}{
		{"all up", [4]float64{55, 65, 72.5, 80}, []string{"trip_point_4_temp", "trip_point_3_temp", "trip_point_2_temp", "trip_point_1_temp"}},
		{"all down", [4]float64{40, 45, 50, 55}, []string{"trip_point_1_temp", "trip_point_2_temp", "trip_point_3_temp", "trip_point_4_temp"}},
		// 1 goes down, 4 goes up, 2 and 3 keep their values.
		{"mixed", [4]float64{40, 60, 67.5, 85}, []string{"trip_point_4_temp", "trip_point_1_temp"}},
		// Moves every trip past its neighbour's old value.
		{"leapfrog up", [4]float64{70, 80, 85, 90}, []string{"trip_point_4_temp", "trip_point_3_temp", "trip_point_2_temp", "trip_point_1_temp"}},
		{"unchanged", [4]float64{50, 60, 67.5, 75}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Open(fakePi(t))
			if err != nil {
				t.Fatal(err)
			}
			written := recordWrites(t, f)
			if err := f.SetCurve(tc.curve); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*written, tc.writes) {
				t.Errorf("writes = %v, want %v", *written, tc.writes)
			}
			want := append([]float64{110}, tc.curve[:]...)
			if got := tempsC(t, f); !slices.Equal(got, want) {
				t.Errorf("trips = %v, want %v (critical trip untouched)", got, want)
			}
		})
	}
}

func TestSetCurveRejects(t *testing.T) {
	for name, curve := range map[string][4]float64{
		"not increasing":                       {50, 60, 60, 75},
		"too low":                              {20, 60, 67.5, 75},
		"too high":                             {50, 60, 67.5, 95},
		"equal after rounding to millidegrees": {50, 60, 60.0001, 75},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := Open(fakePi(t))
			if err != nil {
				t.Fatal(err)
			}
			written := recordWrites(t, f)
			if err := f.SetCurve(curve); err == nil {
				t.Error("SetCurve accepted the curve")
			}
			if len(*written) != 0 {
				t.Errorf("wrote %v before rejecting", *written)
			}
		})
	}
}

func TestSetCurveShape(t *testing.T) {
	root := fakePi(t)
	writeFiles(t, root, map[string]string{"sys/class/thermal/thermal_zone0/trip_point_4_type": "passive"})
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCurve([4]float64{50, 60, 67.5, 75}); !errors.Is(err, ErrCurveShape) {
		t.Errorf("err = %v, want ErrCurveShape", err)
	}
}

func TestSetCurveReadBack(t *testing.T) {
	f, err := Open(fakePi(t))
	if err != nil {
		t.Fatal(err)
	}
	orig := writeInt
	t.Cleanup(func() { writeInt = orig })
	// A driver that rounds to whole degrees.
	writeInt = func(path string, n int) error { return orig(path, n/1000*1000) }

	if err := f.SetCurve([4]float64{50, 60, 67.6, 75}); err == nil {
		t.Error("SetCurve didn't notice that trip 3 reads back differently")
	}
}

func TestSetCurveMissingTrip(t *testing.T) {
	root := fakePi(t)
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "sys/class/thermal/thermal_zone0/trip_point_4_temp")); err != nil {
		t.Fatal(err)
	}
	// Trips() now fails on the missing temp file, before anything is written.
	if err := f.SetCurve([4]float64{55, 65, 72.5, 80}); err == nil {
		t.Error("SetCurve succeeded without trip_point_4_temp")
	}
}

func TestSaveAndRestoreOriginal(t *testing.T) {
	root := fakePi(t)
	setBoot := func(id string) {
		writeFiles(t, root, map[string]string{"proc/sys/kernel/random/boot_id": id})
	}
	state := filepath.Join(t.TempDir(), "state", OriginalFile)
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	kernel := []float64{110, 50, 60, 67.5, 75}

	setBoot("boot-1")
	if err := f.SaveOriginal(root, state); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCurve([4]float64{40, 45, 50, 55}); err != nil {
		t.Fatal(err)
	}
	// A restart in the same boot must keep the kernel's values.
	if err := f.SaveOriginal(root, state); err != nil {
		t.Fatal(err)
	}
	if err := f.RestoreOriginal(state); err != nil {
		t.Fatal(err)
	}
	if got := tempsC(t, f); !slices.Equal(got, kernel) {
		t.Errorf("after restore: %v, want %v", got, kernel)
	}

	// In a new boot, the live values are the kernel's again: save them anew.
	// Here the "kernel" set different defaults, as config.txt could.
	for i, mc := range map[int]int{1: 45000, 2: 55000, 3: 65000, 4: 72000} {
		if err := sysfs.WriteInt(f.tripPath(i), mc); err != nil {
			t.Fatal(err)
		}
	}
	setBoot("boot-2")
	if err := f.SaveOriginal(root, state); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCurve([4]float64{50, 60, 67.5, 75}); err != nil {
		t.Fatal(err)
	}
	if err := f.RestoreOriginal(state); err != nil {
		t.Fatal(err)
	}
	if got, want := tempsC(t, f), []float64{110, 45, 55, 65, 72}; !slices.Equal(got, want) {
		t.Errorf("after restore in boot 2: %v, want %v", got, want)
	}
}

func TestRestoreWithoutSave(t *testing.T) {
	f, err := Open(fakePi(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.RestoreOriginal(filepath.Join(t.TempDir(), OriginalFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want not-exist", err)
	}
}

func TestGrantTrips(t *testing.T) {
	root := fakePi(t)
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	done, err := f.GrantTrips(os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{1, 2, 3, 4}; !slices.Equal(done, want) {
		t.Errorf("granted %v, want %v", done, want)
	}
	z := filepath.Join(root, "sys/class/thermal/thermal_zone0")
	for i, want := range []os.FileMode{0o644, 0o664, 0o664, 0o664, 0o664} {
		fi, err := os.Stat(filepath.Join(z, fmt.Sprintf("trip_point_%d_temp", i)))
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("trip_point_%d_temp mode %v, want %v", i, got, want)
		}
	}
	for i := range 5 {
		fi, err := os.Stat(filepath.Join(z, fmt.Sprintf("trip_point_%d_hyst", i)))
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != 0o644 {
			t.Errorf("trip_point_%d_hyst mode %v, want 0644", i, got)
		}
	}
}
