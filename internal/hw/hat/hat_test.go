package hat

import (
	"os"
	"path/filepath"
	"testing"
)

func fakeHAT(t *testing.T, id, ver string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "proc/device-tree/hat")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]string{"product_id": id, "product_ver": ver} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFirstRevision(t *testing.T) {
	// The owner's Pi.
	info, err := Detect(fakeHAT(t, "0x0132\x00", "0x000a\x00"))
	if err != nil {
		t.Fatal(err)
	}
	want := Info{Found: true, ProductID: 306, ProductVer: 10, PartNumber: "0306V10"}
	if info != want {
		t.Errorf("Detect() = %+v, want %+v", info, want)
	}
	if info.HasFanLED() || info.HasVibrationSwitch() {
		t.Error("V10 has no fan LED or vibration switch")
	}
}

func TestLaterRevision(t *testing.T) {
	info, err := Detect(fakeHAT(t, "0x0132\x00", "0x000b\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if info.PartNumber != "0306V11" || !info.HasFanLED() || !info.HasVibrationSwitch() {
		t.Errorf("Detect() = %+v", info)
	}
}

func TestOtherProduct(t *testing.T) {
	info, err := Detect(fakeHAT(t, "0x0134\x00", "0x000b\x00"))
	if err != nil {
		t.Fatal(err)
	}
	if info.HasFanLED() {
		t.Error("a non-Pironman 5 HAT must not enable the fan LED")
	}
}

func TestNoHAT(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "proc/device-tree/chosen"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{root, t.TempDir()} { // no hat node; no device tree at all
		info, err := Detect(r)
		if err != nil || info.Found || info.HasFanLED() {
			t.Errorf("Detect() = %+v, %v", info, err)
		}
	}
}

func TestGarbage(t *testing.T) {
	if _, err := Detect(fakeHAT(t, "pironman", "0x000a\x00")); err == nil {
		t.Error("Detect accepted a bad product_id")
	}
}
