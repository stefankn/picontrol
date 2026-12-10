package sysfs

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadString(t *testing.T) {
	for _, in := range []string{"pwm-fan\n", "pwm-fan\x00", " pwm-fan \n\x00"} {
		got, err := ReadString(write(t, in))
		if err != nil || got != "pwm-fan" {
			t.Errorf("ReadString(%q) = %q, %v", in, got, err)
		}
	}
}

func TestReadInt(t *testing.T) {
	got, err := ReadInt(write(t, "67500\n"))
	if err != nil || got != 67500 {
		t.Errorf("ReadInt = %d, %v", got, err)
	}
	if _, err := ReadInt(write(t, "hot\n")); err == nil {
		t.Error("ReadInt accepted a non-number")
	}
}

func TestReadHexInt(t *testing.T) {
	tests := map[string]int{"0x0132\x00": 306, "0x000a\x00": 10, "0132": 306, "0X000B": 11}
	for in, want := range tests {
		got, err := ReadHexInt(write(t, in))
		if err != nil || got != want {
			t.Errorf("ReadHexInt(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ReadHexInt(write(t, "0xzz")); err == nil {
		t.Error("ReadHexInt accepted garbage")
	}
}

func TestMissingFile(t *testing.T) {
	if _, err := ReadString(filepath.Join(t.TempDir(), "nope")); !os.IsNotExist(err) {
		t.Errorf("err = %v, want not-exist", err)
	}
}
