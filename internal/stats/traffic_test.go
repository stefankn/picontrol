package stats

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestTraffic(t *testing.T) {
	root := t.TempDir()
	dev := func(name, device, uevent, ifindex string) {
		netDev(t, root, name, device, map[string]string{"type": "1", "uevent": uevent, "ifindex": ifindex})
	}
	dev("lo", "devices/virtual/net/lo", "INTERFACE=lo", "1")
	dev("eth0", "devices/platform/axi/1f00100000.ethernet/net/eth0", "INTERFACE=eth0", "2")
	dev("wg0", "devices/virtual/net/wg0", "DEVTYPE=wireguard", "4")
	dev("docker0", "devices/virtual/net/docker0", "DEVTYPE=bridge", "9")
	dev("veth1", "devices/virtual/net/veth1", "INTERFACE=veth1", "10")
	write(t, root, "sys/devices/virtual/net/lo/type", "772\n")
	counters := func(device string, rx, tx uint64) {
		write(t, root, "sys/"+device+"/statistics/rx_bytes", strconv.FormatUint(rx, 10))
		write(t, root, "sys/"+device+"/statistics/tx_bytes", strconv.FormatUint(tx, 10))
	}
	eth, wg := "devices/platform/axi/1f00100000.ethernet/net/eth0", "devices/virtual/net/wg0"
	counters(eth, 1000, 500)
	counters(wg, 0, 0)
	for _, d := range []string{"devices/virtual/net/lo", "devices/virtual/net/docker0", "devices/virtual/net/veth1"} {
		counters(d, 1, 1)
	}

	tr := NewTraffic(root)
	at := time.Unix(1_700_000_000, 0)
	first := tr.Read(at)
	if len(first) != 2 || first[0].Interface != "eth0" || first[1].Interface != "wg0" || !first[0].Physical || first[1].Kind != KindVPN {
		t.Fatalf("first read %+v; want eth0 and wg0", first)
	}
	if !math.IsNaN(first[0].RxBps) || !math.IsNaN(first[0].TxBps) {
		t.Errorf("first rates %+v; want NaN", first[0])
	}

	// 2 s later: eth0 received 250 kB and sent 1 kB.
	counters(eth, 251_000, 1500)
	counters(wg, 4000, 2000)
	got := tr.Read(at.Add(2 * time.Second))
	if r := got[0]; r.RxBps != 1_000_000 || r.TxBps != 4000 {
		t.Errorf("eth0 %+v; want 1 Mb/s and 4 kb/s", r)
	}
	if r := got[1]; r.RxBps != 16000 || r.TxBps != 8000 {
		t.Errorf("wg0 %+v; want 16 and 8 kb/s", r)
	}

	// A counter that went down: the interface was made again.
	counters(eth, 10, 10)
	if r := tr.Read(at.Add(3 * time.Second))[0]; !math.IsNaN(r.RxBps) {
		t.Errorf("after a reset %+v; want NaN", r)
	}
	// The same time again: no interval.
	if r := tr.Read(at.Add(3 * time.Second))[0]; !math.IsNaN(r.RxBps) {
		t.Errorf("no time between reads %+v; want NaN", r)
	}

	// A reading long after the previous: no average over the gap.
	counters(eth, 2000, 2000)
	tr.Read(at.Add(3*time.Second + time.Millisecond))
	counters(eth, 9000, 9000)
	if r := tr.Read(at.Add(10 * time.Second))[0]; !math.IsNaN(r.RxBps) {
		t.Errorf("after a gap of 7 s %+v; want NaN", r)
	}
	at = at.Add(7 * time.Second) // the next read is 1 s after this one

	// wg0 goes, wlan0 comes.
	if err := os.Remove(filepath.Join(root, "sys/class/net/wg0")); err != nil {
		t.Fatal(err)
	}
	wlan := "devices/platform/axi/mmc1/net/wlan0"
	netDev(t, root, "wlan0", wlan, map[string]string{"type": "1", "uevent": "DEVTYPE=wlan", "ifindex": "3"})
	counters(wlan, 0, 0)
	got = tr.Read(at.Add(4 * time.Second))
	if len(got) != 2 || got[0].Interface != "eth0" || got[1].Interface != "wlan0" || got[1].Kind != KindWiFi || !math.IsNaN(got[1].RxBps) {
		t.Errorf("after the change %+v; want eth0 and wlan0, wlan0 unknown", got)
	}
	if got[0].RxBps != 0 {
		t.Errorf("eth0 without traffic %+v; want 0", got[0])
	}
	if _, ok := tr.kinds["wg0"]; ok {
		t.Error("wg0's kind is still cached")
	}

	if got := NewTraffic(t.TempDir()).Read(at); got == nil || len(got) != 0 {
		t.Errorf("no sysfs: %v; want empty", got)
	}
}
