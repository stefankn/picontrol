package stats

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	bookID = "c1a90ef004c461ee0c38bd4ff98f7ce52ed8c12ad6016ffddc5cbf99b2426d7a"
	dbID   = "c01147f1685f9643a00bbc7b762087593275fe71d9926f7d2589d53756f27400"
	oldID  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// socketDir returns a short directory for Unix sockets: their paths are
// limited to about 100 bytes, which t.TempDir can pass on macOS.
func socketDir(t *testing.T) string {
	dir, err := os.MkdirTemp("", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// fakeEngine serves the parts of the Engine API picontrol asks for, on a
// Unix socket, and returns the socket's path.
func fakeEngine(t *testing.T, summary string, inspect map[string]string) string {
	sock := filepath.Join(socketDir(t), "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1.44/_ping", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "OK") })
	mux.HandleFunc("GET /v1.44/containers/json", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" {
			t.Errorf("containers/json without all=1: %s", r.URL)
		}
		fmt.Fprint(w, summary)
	})
	mux.HandleFunc("GET /v1.44/containers/{id}/json", func(w http.ResponseWriter, r *http.Request) {
		body, ok := inspect[r.PathValue("id")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"No such container"}`)
			return
		}
		fmt.Fprint(w, body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return sock
}

func TestDockerAccess(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	at := func(d *Docker) *Docker { d.now = func() time.Time { return now }; return d }

	if got := at(NewDocker(filepath.Join(socketDir(t), "docker.sock"))).Access(); got != DockerAbsent {
		t.Errorf("no socket: %s; want absent", got)
	}

	plain := filepath.Join(socketDir(t), "docker.sock")
	write(t, filepath.Dir(plain), "docker.sock", "not a socket")
	if got := at(NewDocker(plain)).Access(); got != DockerError {
		t.Errorf("a plain file: %s; want error", got)
	}

	sock := fakeEngine(t, "[]", nil)
	d := at(NewDocker(sock))
	if got := d.Access(); got != DockerOK {
		t.Errorf("served: %s; want ok", got)
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(sock, 0); err != nil {
			t.Fatal(err)
		}
		if got := d.Access(); got != DockerOK {
			t.Errorf("checked again within a minute: %s; want ok, as before", got)
		}
		// A new client: the old one keeps its connection open.
		d = at(NewDocker(sock))
		if got := d.Access(); got != DockerDenied {
			t.Errorf("without permission: %s; want denied", got)
		}
		if d.Names() != nil {
			t.Error("names without access")
		}
	}
}

// containerRig is a fake Engine with a fake /proc and /sys/fs/cgroup.
type containerRig struct {
	t    *testing.T
	root string
	now  time.Time
	c    *Containers
}

func newContainerRig(t *testing.T) *containerRig {
	summary := `[
	  {"Id": "` + bookID + `", "Names": ["/booklore"], "Image": "booklore/booklore:latest", "Created": 1699000000,
	   "State": "running", "Status": "Up 2 hours (healthy)",
	   "Labels": {"com.docker.compose.project": "booklore", "com.docker.compose.service": "booklore"},
	   "Ports": [{"IP": "0.0.0.0", "PrivatePort": 6060, "PublicPort": 6060, "Type": "tcp"},
	             {"IP": "::", "PrivatePort": 6060, "PublicPort": 6060, "Type": "tcp"},
	             {"PrivatePort": 8080, "Type": "tcp"}],
	   "HostConfig": {"NetworkMode": "booklore_default"},
	   "NetworkSettings": {"Networks": {"booklore_default": {"IPAddress": "172.18.0.3", "GlobalIPv6Address": ""}}}},
	  {"Id": "` + dbID + `", "Names": ["/mariadb"], "Image": "mariadb:11", "Created": 1699000000,
	   "State": "running", "Status": "Up 2 hours", "Labels": {},
	   "Ports": [], "HostConfig": {"NetworkMode": "host"}, "NetworkSettings": {"Networks": {"host": {}}}},
	  {"Id": "` + oldID + `", "Names": ["/backup"], "Image": "alpine", "Created": 1698000000,
	   "State": "exited", "Status": "Exited (1) 3 days ago", "Labels": {},
	   "Ports": [], "HostConfig": {"NetworkMode": "bridge"}, "NetworkSettings": {"Networks": {"bridge": {"IPAddress": ""}}}}
	]`
	inspect := map[string]string{
		bookID: `{"State": {"Status": "running", "Pid": 100, "ExitCode": 0, "StartedAt": "2023-11-14T20:00:00.5Z",
		          "FinishedAt": "0001-01-01T00:00:00Z", "Health": {"Status": "healthy"}},
		          "RestartCount": 2, "HostConfig": {"RestartPolicy": {"Name": "unless-stopped"}}}`,
		dbID: `{"State": {"Status": "running", "Pid": 200, "StartedAt": "2023-11-14T20:00:00Z", "FinishedAt": "0001-01-01T00:00:00Z"},
		        "RestartCount": 0, "HostConfig": {"RestartPolicy": {"Name": "always"}}}`,
		oldID: `{"State": {"Status": "exited", "Pid": 0, "ExitCode": 1, "StartedAt": "2023-11-10T08:00:00Z", "FinishedAt": "2023-11-11T08:00:00Z"},
		         "RestartCount": 0, "HostConfig": {"RestartPolicy": {"Name": "no"}}}`,
	}
	r := &containerRig{t: t, root: t.TempDir(), now: time.Unix(1_700_000_000, 0)}
	d := NewDocker(fakeEngine(t, summary, inspect))
	d.now = func() time.Time { return r.now }
	r.c = NewContainers(r.root, d)
	r.c.now = func() time.Time { return r.now }
	r.c.pageSize = 16384

	write(t, r.root, "proc/meminfo", "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n")
	// booklore: no memory controller, two processes, its own network.
	book := "sys/fs/cgroup/system.slice/docker-" + bookID + ".scope/"
	write(t, r.root, "proc/100/cgroup", "0::/system.slice/docker-"+bookID+".scope\n")
	write(t, r.root, book+"pids.current", "26\n")
	write(t, r.root, book+"cgroup.procs", "100\n101\n")
	write(t, r.root, "proc/100/statm", "1000 100 50 1 0 80 0\n")
	write(t, r.root, "proc/101/statm", "1000 50 50 1 0 80 0\n")
	// mariadb: the memory controller with a limit, the host's network.
	db := "sys/fs/cgroup/system.slice/docker-" + dbID + ".scope/"
	write(t, r.root, "proc/200/cgroup", "0::/system.slice/docker-"+dbID+".scope\n")
	write(t, r.root, db+"pids.current", "9\n")
	write(t, r.root, db+"memory.current", "104857600\n")
	write(t, r.root, db+"memory.max", "536870912\n")
	write(t, r.root, db+"io.stat", "")
	write(t, r.root, "proc/200/net/dev", "these are the host's\n")
	r.counters(0, 1_000_000, 1000, 1000)
	return r
}

// counters writes the CPU ticks in all and booklore's counters.
func (r *containerRig) counters(ticks, usec, read, rx int) {
	book := "sys/fs/cgroup/system.slice/docker-" + bookID + ".scope/"
	write(r.t, r.root, "proc/stat", fmt.Sprintf("cpu  %d 0 0 0 0 0 0 0 0 0\n", ticks))
	write(r.t, r.root, book+"cpu.stat", fmt.Sprintf("usage_usec %d\nuser_usec 0\nsystem_usec 0\n", usec))
	write(r.t, r.root, book+"io.stat", fmt.Sprintf("259:0 rbytes=%d wbytes=66048 rios=1557 wios=83 dbytes=0 dios=0\n179:0 rbytes=0 wbytes=0\n", read))
	write(r.t, r.root, "proc/100/net/dev", fmt.Sprintf(`Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:    2023      28    0    0    0     0          0         0     2023      28    0    0    0     0       0          0
  eth0: %d   11118    0    0    0     0          0         0  1879996    8198    0    0    0     0       0          0
`, rx))
}

func TestContainers(t *testing.T) {
	r := newContainerRig(t)
	// The baseline's wait: 4 cores' 100 ticks each pass, booklore uses
	// 10 % of them, reads 500 bytes and receives 1000.
	r.c.sleep = func(d time.Duration) {
		r.now = r.now.Add(d)
		r.counters(400, 1_400_000, 1500, 2000)
	}
	list, err := r.c.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Name != "booklore" || list[1].Name != "mariadb" || list[2].Name != "backup" {
		t.Fatalf("not running and busiest first: %+v", list)
	}
	book, db, old := list[0], list[1], list[2]

	if book.ID != bookID || book.Image != "booklore/booklore:latest" || book.Project != "booklore" || book.Service != "booklore" ||
		book.State != "running" || book.Health != "healthy" || book.RestartCount != 2 || book.RestartPolicy != "unless-stopped" ||
		!book.Started.Equal(time.Date(2023, 11, 14, 20, 0, 0, 5e8, time.UTC)) || !book.Finished.IsZero() || book.NetworkMode != "booklore_default" {
		t.Errorf("booklore: %+v", book)
	}
	if want := []ContainerPort{{Protocol: "tcp", IP: "0.0.0.0", Private: 6060, Public: 6060}, {Protocol: "tcp", Private: 8080}}; fmt.Sprint(book.Ports) != fmt.Sprint(want) {
		t.Errorf("ports %+v; want %+v, published on IPv4 and IPv6 once", book.Ports, want)
	}
	if want := []ContainerNetwork{{Name: "booklore_default", IPv4: "172.18.0.3"}}; fmt.Sprint(book.Networks) != fmt.Sprint(want) {
		t.Errorf("networks %+v", book.Networks)
	}
	st := book.Stats
	if st == nil {
		t.Fatal("booklore: no stats")
	}
	check := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || *got < want-0.001 || *got > want+0.001 {
			t.Errorf("%s: %v; want %v", name, deref(got), want)
		}
	}
	check("CPU", st.CPUPercent, 10)
	check("read rate", st.ReadBps, 1000)
	check("write rate", st.WriteBps, 0)
	check("rx rate", st.RxBps, 16000)
	check("tx rate", st.TxBps, 0)
	check("memory share", st.MemPercent, 100*150*16384/(8192000*1024.0))
	if *st.Memory != 150*16384 || st.MemoryLimit != nil || *st.PIDs != 26 || *st.ReadBytes != 1500 || *st.WriteBytes != 66048 || *st.RxBytes != 2000 || *st.TxBytes != 1879996 {
		t.Errorf("booklore's figures: memory %v limit %v pids %v read %v write %v rx %v tx %v",
			*st.Memory, st.MemoryLimit, *st.PIDs, *st.ReadBytes, *st.WriteBytes, *st.RxBytes, *st.TxBytes)
	}

	if db.Stats == nil || *db.Stats.Memory != 104857600 || *db.Stats.MemoryLimit != 536870912 || *db.Stats.PIDs != 9 {
		t.Errorf("mariadb: %+v", db.Stats)
	}
	if db.Stats.RxBytes != nil || db.Stats.RxBps != nil {
		t.Error("mariadb has the host's network, but has traffic")
	}
	if db.Stats.CPUPercent != nil {
		t.Error("mariadb's cpu.stat is missing, but it has a CPU figure")
	}
	if db.Health != "" || len(db.Ports) != 0 {
		t.Errorf("mariadb: health %q, ports %v", db.Health, db.Ports)
	}

	if old.State != "exited" || old.ExitCode != 1 || old.Stats != nil || old.Finished.IsZero() {
		t.Errorf("backup: %+v", old)
	}

	// Within a second the list is the same; later it is measured since.
	r.now = r.now.Add(500 * time.Millisecond)
	r.counters(800, 1_400_000, 1500, 2000)
	if again, _ := r.c.List(); *again[0].Stats.CPUPercent != 10 {
		t.Error("a list less than a second old isn't given again")
	}
	r.now = r.now.Add(time.Second)
	if later, _ := r.c.List(); *later[0].Stats.CPUPercent != 0 || *later[0].Stats.RxBps != 0 {
		t.Errorf("idle since: CPU %v, rx %v", *later[0].Stats.CPUPercent, *later[0].Stats.RxBps)
	}

	if got := r.c.docker.Names(); got["c1a90ef004c4"] != "booklore" || got["c01147f1685f"] != "mariadb" || len(got) != 3 {
		t.Errorf("names: %v", got)
	}
	if got := r.c.docker.Published(); len(got) != 1 || got["tcp/6060"] != "c1a90ef004c4" {
		t.Errorf("published: %v", got)
	}
	if got, ok := r.c.docker.Counts(); !ok || got != (ContainerCounts{Running: 2, Total: 3}) {
		t.Errorf("counts: %+v %v", got, ok)
	}
}

func TestContainersWithoutAccess(t *testing.T) {
	c := NewContainers(t.TempDir(), NewDocker(filepath.Join(socketDir(t), "docker.sock")))
	if _, err := c.List(); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Errorf("no socket: %v", err)
	}
}

func TestReadNetDev(t *testing.T) {
	root := t.TempDir()
	write(t, root, "dev", "Inter-|\n face |bytes\n    lo: 5 1 0 0 0 0 0 0 5 1 0 0 0 0 0 0\n  eth0: 10 1 0 0 0 0 0 0 20 1 0 0 0 0 0 0\n  eth1: 1 1 0 0 0 0 0 0 2 1 0 0 0 0 0 0\n")
	if rx, tx, err := readNetDev(filepath.Join(root, "dev")); err != nil || rx != 11 || tx != 22 {
		t.Errorf("readNetDev: %d %d %v; want 11 22", rx, tx, err)
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
