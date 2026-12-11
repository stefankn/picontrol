package evdev

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// fakeRoot returns a root whose proc/bus/input/devices is testdata/devices.
// Its pwr_button block is the owner's Pi's; the others are made up in the
// same format.
func fakeRoot(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/devices")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "proc/bus/input")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "devices"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFind(t *testing.T) {
	root := fakeRoot(t)
	for name, want := range map[string]string{
		"pwr_button":            "/dev/input/event0",
		"gpio_ir_recv":          "/dev/input/event1",
		"Logitech USB Receiver": "/dev/input/event2", // handlers before eventN
	} {
		got, err := Find(root, name)
		if err != nil || got != want {
			t.Errorf("Find(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	if _, err := Find(root, "pwr"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Find of a partial name: err %v, want ErrNotFound", err)
	}
	if _, err := Find(t.TempDir(), "pwr_button"); err == nil {
		t.Error("Find without the devices file succeeded")
	}
}

func TestDecode(t *testing.T) {
	b := make([]byte, eventSize)
	binary.NativeEndian.PutUint64(b[0:], 1765450000) // seconds, ignored
	binary.NativeEndian.PutUint64(b[8:], 123456)     // microseconds, ignored
	binary.NativeEndian.PutUint16(b[16:], EvKey)
	binary.NativeEndian.PutUint16(b[18:], KeyPower)
	binary.NativeEndian.PutUint32(b[20:], Pressed)
	if got, want := decode(b), (Event{Type: EvKey, Code: KeyPower, Value: Pressed}); got != want {
		t.Errorf("decode = %+v, want %+v", got, want)
	}

	binary.NativeEndian.PutUint32(b[20:], 0xffffffff)
	if got := decode(b).Value; got != -1 {
		t.Errorf("value 0xffffffff decoded as %d, want -1", got)
	}
}
