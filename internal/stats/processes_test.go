package stats

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// procRig is a fake /proc with a clock that List's waits move on.
type procRig struct {
	t     *testing.T
	root  string
	now   time.Time
	slept time.Duration
	p     *Processes
}

func newProcRig(t *testing.T) *procRig {
	r := &procRig{t: t, root: t.TempDir(), now: time.Unix(1_700_000_000, 0)}
	r.p = NewProcesses(r.root)
	r.p.now = func() time.Time { return r.now }
	r.p.sleep = func(d time.Duration) { r.slept += d; r.now = r.now.Add(d) }
	r.p.pageSize = 16384
	r.p.users.lookup = func(uid int) (string, error) {
		switch uid {
		case 0:
			return "root", nil
		case 1000:
			return "stefan", nil
		}
		return "", errors.New("unknown user")
	}
	write(t, r.root, "proc/meminfo", "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n")
	r.total(0)
	return r
}

// total writes /proc/stat with this many ticks in all.
func (r *procRig) total(ticks int) {
	write(r.t, r.root, "proc/stat", fmt.Sprintf("cpu  %d 0 0 0 0 0 0 0 0 0\nbtime 1699990000\n", ticks))
}

// proc writes a process. cpu is utime; start its start time in ticks.
func (r *procRig) proc(pid int, comm string, ppid int, flags uint64, cpu, start int, uid int, cmdline, cgroup string) {
	dir := fmt.Sprintf("proc/%d/", pid)
	write(r.t, r.root, dir+"stat", fmt.Sprintf("%d (%s) S %d 1 1 0 -1 %d 0 0 0 0 %d 0 0 0 20 5 3 0 %d 0 0\n", pid, comm, ppid, flags, cpu, start))
	write(r.t, r.root, dir+"status", fmt.Sprintf("Name:\t%s\nUid:\t%d\t%d\t%d\t%d\n", comm, uid, uid, uid, uid))
	write(r.t, r.root, dir+"statm", "1000 100 50 1 0 80 0\n")
	if cmdline != "" {
		write(r.t, r.root, dir+"cmdline", cmdline)
	}
	write(r.t, r.root, dir+"cgroup", cgroup)
}

func (r *procRig) list() map[int]Process {
	r.t.Helper()
	list, err := r.p.List()
	if err != nil {
		r.t.Fatal(err)
	}
	m := map[int]Process{}
	for _, p := range list {
		m[p.PID] = p
	}
	return m
}

func TestProcesses(t *testing.T) {
	r := newProcRig(t)
	r.proc(1, "systemd", 0, 0, 10, 1, 0, "/sbin/init\x00splash\x00", "0::/init.scope\n")
	r.proc(2, "kthreadd", 0, pfKthread, 0, 1, 0, "", "0::/\n")
	r.proc(3, "kworker/0:0", 2, pfKthread, 50, 2, 0, "", "0::/\n")
	r.proc(400, "my (odd) name", 1, 0, 100, 300, 1000, "./odd\x00", "0::/user.slice/user-1000.slice/session-3.scope\n")
	r.proc(500, "mariadbd", 1, 0, 200, 400, 1000, "/usr/sbin/mariadbd\x00", "0::/system.slice/mariadb.service\n")
	r.proc(600, "ffmpeg", 590, 0, 0, 500, 65499, "ffmpeg\x00-i\x00x\x00",
		"0::/system.slice/docker-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.scope\n")
	r.proc(700, "pironman5-servi", 1, 0, 0, 600, 0, "/opt/pironman5/venv/bin/pironman5-service\x00start\x00", "0::/system.slice/pironman5.service\n")

	// The first list takes a baseline and waits; the ticks move on in
	// between, as the clock does.
	first := true
	r.p.sleep = func(d time.Duration) {
		r.slept += d
		r.now = r.now.Add(d)
		if first {
			first = false
			r.total(1000)
			r.proc(500, "mariadbd", 1, 0, 300, 400, 1000, "/usr/sbin/mariadbd\x00", "0::/system.slice/mariadb.service\n")
		}
	}
	got := r.list()
	if r.slept != baselineWait {
		t.Errorf("first List slept %v; want %v", r.slept, baselineWait)
	}
	if _, ok := got[2]; ok {
		t.Error("kthreadd is listed")
	}
	if _, ok := got[3]; ok {
		t.Error("a kernel thread is listed")
	}
	if len(got) != 5 {
		t.Errorf("%d processes; want 5", len(got))
	}
	db := got[500]
	if db.CPUPercent != 10 || db.User != "stefan" || db.UID != 1000 || db.Unit != "mariadb.service" || db.Container != "" {
		t.Errorf("mariadbd = %+v; want 10 %% CPU, stefan, mariadb.service", db)
	}
	if db.RSS != 100*16384 || db.MemPercent != 100*float64(100*16384)/(8192000*1024) {
		t.Errorf("mariadbd RSS = %d (%v %%)", db.RSS, db.MemPercent)
	}
	if db.PPID != 1 || db.State != "S" || db.Nice != 5 || db.Threads != 3 || db.Cmdline != "/usr/sbin/mariadbd" {
		t.Errorf("mariadbd = %+v", db)
	}
	if want := time.Unix(1699990000+4, 0); !db.Start.Equal(want) {
		t.Errorf("mariadbd started %v; want %v", db.Start, want)
	}
	if odd := got[400]; odd.Name != "my (odd) name" || odd.PPID != 1 || odd.Unit != "" {
		t.Errorf("odd = %+v", odd)
	}
	if ff := got[600]; ff.Container != "0123456789ab" || ff.Unit != "" || ff.User != "" || ff.UID != 65499 || ff.Cmdline != "ffmpeg -i x" {
		t.Errorf("ffmpeg = %+v", ff)
	}
	if pm := got[700]; pm.Name != "pironman5-service" {
		t.Errorf("a cut comm: name %q; want pironman5-service", pm.Name)
	}

	// Within a second: the same list, without reading.
	r.total(2000)
	r.now = r.now.Add(500 * time.Millisecond)
	if again := r.list(); again[500].CPUPercent != 10 {
		t.Errorf("cached list: mariadbd at %v %%", again[500].CPUPercent)
	}

	// Two seconds on: measured against the last reading, without waiting.
	// PID 600 is now another process (start time changed): all of its time
	// counts. PID 400 is gone.
	r.slept = 0
	r.now = r.now.Add(2 * time.Second)
	r.proc(500, "mariadbd", 1, 0, 500, 400, 1000, "/usr/sbin/mariadbd\x00", "0::/system.slice/mariadb.service\n")
	for _, dir := range []string{"proc/400", "proc/600"} {
		if err := os.RemoveAll(filepath.Join(r.root, dir)); err != nil {
			t.Fatal(err)
		}
	}
	r.proc(600, "sh", 1, 0, 50, 5000, 0, "", "0::/\n")
	got = r.list()
	if r.slept != 0 {
		t.Errorf("slept %v with a recent baseline", r.slept)
	}
	if got[500].CPUPercent != 20 || got[600].CPUPercent != 5 || got[600].Cmdline != "" || got[600].Name != "sh" {
		t.Errorf("second list: mariadbd %+v, sh %+v", got[500], got[600])
	}
	if _, ok := got[400]; ok {
		t.Error("a process that exited is listed")
	}
	list, _ := r.p.List()
	if list[0].PID != 500 {
		t.Errorf("first in the list: %d; want the busiest, 500", list[0].PID)
	}
}

func TestParseCgroup(t *testing.T) {
	for _, tc := range []struct{ in, unit, container string }{
		{"0::/system.slice/mariadb.service\n", "mariadb.service", ""},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/foo.service\n", "foo.service", ""},
		{"0::/user.slice/user-1000.slice/session-3.scope\n", "", ""},
		{"0::/system.slice/docker-0123456789abcdef0123456789abcdef.scope\n", "", "0123456789ab"},
		{"0::/docker/fedcba9876543210fedcba9876543210\n", "", "fedcba987654"},
		{"0::/machine.slice/libpod-aaaaaaaaaaaabbbb.scope/container\n", "", "aaaaaaaaaaaa"},
		{"0::/machine.slice/libpod-conmon-aaaaaaaaaaaabbbb.scope\n", "", ""},
		{"12:pids:/\n0::/system.slice/docker.service\n", "docker.service", ""},
		{"", "", ""},
	} {
		unit, container := parseCgroup([]byte(tc.in))
		if unit != tc.unit || container != tc.container {
			t.Errorf("parseCgroup(%q) = %q, %q; want %q, %q", strings.TrimSpace(tc.in), unit, container, tc.unit, tc.container)
		}
	}
}
