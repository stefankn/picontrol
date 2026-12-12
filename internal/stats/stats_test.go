package stats

import (
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCPU(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/stat", "cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 8 0 0\n")
	c := NewCPU(root)
	// Since boot: 200 busy of 1000.
	if p, err := c.Percent(); err != nil || p != 20 {
		t.Errorf("first Percent() = %v, %v; want 20", p, err)
	}
	// +300 busy, +100 idle, +100 iowait: 300 of 500.
	write(t, root, "proc/stat", "cpu  300 0 200 800 200 0 0 0 0 0\n")
	if p, err := c.Percent(); err != nil || p != 60 {
		t.Errorf("Percent() = %v, %v; want 60", p, err)
	}
	if p, err := c.Percent(); err != nil || p != 0 {
		t.Errorf("no change: Percent() = %v, %v; want 0", p, err)
	}
}

func TestMemory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/meminfo", "MemTotal:        8000000 kB\nMemFree:         1000000 kB\nMemAvailable:    6000000 kB\n")
	m, err := ReadMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	if m.Total != 8000000*1024 || m.Used != 2000000*1024 || m.Percent != 25 {
		t.Errorf("ReadMemory = %+v", m)
	}
}

func TestIPs(t *testing.T) {
	addr := func(s string) net.Addr {
		ip, n, _ := net.ParseCIDR(s)
		n.IP = ip
		return n
	}
	var got []IP
	got = append(got, ipsOf("wlan0", []net.Addr{addr("192.168.1.20/24"), addr("fe80::1/64")})...)
	got = append(got, ipsOf("lo", []net.Addr{addr("127.0.0.1/8")})...)
	got = append(got, ipsOf("docker0", []net.Addr{addr("172.17.0.1/16")})...)
	got = append(got, ipsOf("eth0", []net.Addr{addr("192.168.1.10/24")})...)
	got = append(got, ipsOf("enx001122", []net.Addr{addr("10.0.0.5/8")})...)
	sortIPs(got)
	want := []IP{
		{"enx001122", "10.0.0.5", false},
		{"eth0", "192.168.1.10", false},
		{"wlan0", "192.168.1.20", true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("IPs = %+v\nwant  %+v", got, want)
	}
}

func TestDisks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/mounts", `/dev/nvme0n1p2 / ext4 rw 0 0
devtmpfs /dev devtmpfs rw 0 0
tmpfs /run tmpfs rw 0 0
/dev/nvme0n1p1 /boot/firmware vfat rw 0 0
/dev/mmcblk0p2 /mnt/sd ext4 rw 0 0
/dev/sda1 /media/usb vfat rw 0 0
/dev/sda1 /media/usb-again vfat rw 0 0
/dev/loop0 /snap/core squashfs ro 0 0
`)
	const gb = 1 << 30
	sizes := map[string][3]uint64{ // total, free, avail
		"/":                {100 * gb, 60 * gb, 55 * gb},
		"/boot/firmware":   {1 * gb, 1 * gb, 1 * gb},
		"/mnt/sd":          {32 * gb, 16 * gb, 16 * gb},
		"/media/usb":       {8 * gb, 2 * gb, 2 * gb},
		"/media/usb-again": {8 * gb, 2 * gb, 2 * gb},
	}
	orig := statfs
	t.Cleanup(func() { statfs = orig })
	statfs = func(p string) (uint64, uint64, uint64, error) {
		s, ok := sizes[p]
		if !ok {
			t.Errorf("statfs(%q) not expected", p)
		}
		return s[0], s[1], s[2], nil
	}

	got, err := Disks(root)
	if err != nil {
		t.Fatal(err)
	}
	type short struct {
		Name, Kind string
		Root       bool
		TotalGB    uint64
		UsedGB     uint64
		Percent    float64
	}
	var gotShort []short
	for _, d := range got {
		gotShort = append(gotShort, short{d.Name, d.Kind, d.Root, d.Total / gb, d.Used / gb, math.Round(d.Percent*10) / 10})
	}
	want := []short{
		{"nvme0n1", "nvme", true, 101, 40, 41.7}, // 40 / (40 + 55 + 1 on /boot/firmware)
		{"mmcblk0", "sd", false, 32, 16, 50},
		{"sda", "usb", false, 8, 6, 75},
	}
	if !slices.Equal(gotShort, want) {
		t.Errorf("Disks = %+v\nwant    %+v", gotShort, want)
	}
}

func TestUptime(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proc/uptime", "93784.52 350000.10\n")
	if d, err := ReadUptime(root); err != nil || d != 93784520*time.Millisecond {
		t.Errorf("ReadUptime = %v, %v", d, err)
	}
	write(t, root, "proc/uptime", "\n")
	if _, err := ReadUptime(root); err == nil {
		t.Error("empty file: no error")
	}
}
