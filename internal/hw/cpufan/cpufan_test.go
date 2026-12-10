package cpufan

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fakePi builds the owner's Pi's thermal sysfs (docs/research.md), with a
// PCIe cooler at cooling_device0 as on Ubuntu, so the fan is not at index 0.
func fakePi(t *testing.T) string {
	root := t.TempDir()
	z := "sys/class/thermal/thermal_zone0/"
	writeFiles(t, root, map[string]string{
		z + "type": "cpu-thermal",
		z + "temp": "48250",

		z + "trip_point_0_type": "critical", z + "trip_point_0_temp": "110000", z + "trip_point_0_hyst": "0",
		z + "trip_point_1_type": "active", z + "trip_point_1_temp": "50000", z + "trip_point_1_hyst": "5000",
		z + "trip_point_2_type": "active", z + "trip_point_2_temp": "60000", z + "trip_point_2_hyst": "5000",
		z + "trip_point_3_type": "active", z + "trip_point_3_temp": "67500", z + "trip_point_3_hyst": "5000",
		z + "trip_point_4_type": "active", z + "trip_point_4_temp": "75000", z + "trip_point_4_hyst": "5000",

		"sys/class/thermal/cooling_device0/type":      "pcie_link",
		"sys/class/thermal/cooling_device0/cur_state": "2",
		"sys/class/thermal/cooling_device1/type":      "pwm-fan",
		"sys/class/thermal/cooling_device1/cur_state": "1",
		"sys/class/thermal/cooling_device1/max_state": "4",

		"sys/devices/platform/cooling_fan/hwmon/hwmon3/fan1_input": "2950",
	})
	return root
}

func TestOwnersPi(t *testing.T) {
	f, err := Open(fakePi(t))
	if err != nil {
		t.Fatal(err)
	}
	if f.Zone() != "thermal_zone0" || f.FellBack {
		t.Errorf("zone = %s, fell back = %v", f.Zone(), f.FellBack)
	}
	if temp, err := f.TempC(); err != nil || temp != 48.25 {
		t.Errorf("TempC() = %v, %v", temp, err)
	}

	trips, err := f.Trips()
	if err != nil {
		t.Fatal(err)
	}
	want := []Trip{
		{0, "critical", 110, 0},
		{1, "active", 50, 5},
		{2, "active", 60, 5},
		{3, "active", 67.5, 5},
		{4, "active", 75, 5},
	}
	if len(trips) != len(want) {
		t.Fatalf("Trips() = %+v", trips)
	}
	for i := range want {
		if trips[i] != want[i] {
			t.Errorf("trip %d = %+v, want %+v", i, trips[i], want[i])
		}
	}

	if !f.HasFan() || f.CoolingDevice() != "cooling_device1" {
		t.Fatalf("fan = %q, want cooling_device1 (the pwm-fan, not the PCIe cooler)", f.CoolingDevice())
	}
	if s, err := f.Step(); err != nil || s != 1 {
		t.Errorf("Step() = %d, %v", s, err)
	}
	if m, err := f.MaxStep(); err != nil || m != 4 {
		t.Errorf("MaxStep() = %d, %v", m, err)
	}
	if r, err := f.RPM(); err != nil || r != 2950 {
		t.Errorf("RPM() = %d, %v", r, err)
	}
}

func TestNoFan(t *testing.T) {
	root := fakePi(t)
	if err := os.RemoveAll(filepath.Join(root, "sys/devices/platform/cooling_fan")); err != nil {
		t.Fatal(err)
	}
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if f.HasFan() {
		t.Error("HasFan() without cooling_fan platform device")
	}
	for name, read := range map[string]func() (int, error){"Step": f.Step, "MaxStep": f.MaxStep, "RPM": f.RPM} {
		if _, err := read(); !errors.Is(err, ErrNoFan) {
			t.Errorf("%s() err = %v, want ErrNoFan", name, err)
		}
	}
}

func TestNoPWMFanDevice(t *testing.T) {
	root := fakePi(t)
	if err := os.RemoveAll(filepath.Join(root, "sys/class/thermal/cooling_device1")); err != nil {
		t.Fatal(err)
	}
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if f.HasFan() {
		t.Error("the PCIe cooler was taken for the fan")
	}
}

func TestZoneByType(t *testing.T) {
	root := fakePi(t)
	writeFiles(t, root, map[string]string{
		"sys/class/thermal/thermal_zone0/type": "nvme",
		"sys/class/thermal/thermal_zone2/type": "cpu-thermal",
		"sys/class/thermal/thermal_zone2/temp": "51000",
	})
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if f.Zone() != "thermal_zone2" || f.FellBack {
		t.Errorf("zone = %s, fell back = %v", f.Zone(), f.FellBack)
	}
	if trips, err := f.Trips(); err != nil || len(trips) != 0 {
		t.Errorf("Trips() = %v, %v", trips, err)
	}
}

func TestZoneFallback(t *testing.T) {
	root := fakePi(t)
	writeFiles(t, root, map[string]string{"sys/class/thermal/thermal_zone0/type": "soc-thermal"})
	f, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if f.Zone() != "thermal_zone0" || !f.FellBack {
		t.Errorf("zone = %s, fell back = %v", f.Zone(), f.FellBack)
	}
}

func TestNoZone(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil {
		t.Error("Open() succeeded without a thermal zone")
	}
}
