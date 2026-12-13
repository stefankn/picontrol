package control

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// The Sampler measures traffic between its own samples.
func TestSamplerTraffic(t *testing.T) {
	root := t.TempDir()
	dev := filepath.Join(root, "sys/devices/platform/axi/1f00100000.ethernet/net/eth0")
	put := func(f, v string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dev, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dev, f), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("type", "1")
	put("ifindex", "2")
	put("statistics/rx_bytes", "1000")
	put("statistics/tx_bytes", "1000")
	if err := os.MkdirAll(filepath.Join(root, "sys/class/net"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../devices/platform/axi/1f00100000.ethernet/net/eth0", filepath.Join(root, "sys/class/net/eth0")); err != nil {
		t.Fatal(err)
	}

	s := NewSampler(root, nil)
	first := s.Sample().Net
	if len(first) != 1 || first[0].Interface != "eth0" || !first[0].Physical || !math.IsNaN(first[0].RxBps) {
		t.Fatalf("first sample %+v; want eth0, rate unknown", first)
	}
	put("statistics/rx_bytes", "5000")
	second := s.Sample().Net
	if len(second) != 1 || !(second[0].RxBps > 0) || second[0].TxBps != 0 {
		t.Errorf("second sample %+v; want a receive rate and no send rate", second)
	}
}
