package stats

import (
	"bufio"
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Container is a Docker container, from the Engine API, with the figures
// of a running one from its cgroup and /proc.
type Container struct {
	// ID is the full ID; Name has no leading slash.
	ID, Name, Image string
	// Project and Service are Docker Compose's, or "".
	Project, Service string
	// State is created, running, paused, restarting, removing, exited or
	// dead; Health is starting, healthy, unhealthy, or "" without a health
	// check.
	State, Health string
	ExitCode      int
	RestartCount  int
	// RestartPolicy is no, always, unless-stopped or on-failure.
	RestartPolicy string
	// Created is always known; Started and Finished are zero before the
	// first start and stop.
	Created, Started, Finished time.Time
	Ports                      []ContainerPort
	Networks                   []ContainerNetwork
	// NetworkMode is the container's network, such as "bridge", "host" or
	// a Compose network's name.
	NetworkMode string
	// Stats are nil unless the container is running and its cgroup can be
	// read.
	Stats *ContainerStats
}

// ContainerPort is a port the container exposes, published on the Pi when
// Public isn't 0.
type ContainerPort struct {
	Protocol        string // tcp, udp or sctp
	IP              string // the Pi's address it is published on, or ""
	Private, Public uint16
}

// ContainerNetwork is a network the container is attached to.
type ContainerNetwork struct {
	Name, IPv4, IPv6 string
}

// ContainerStats are a running container's figures. Each pointer is nil
// when it can't be read; the rates also before there are two readings.
type ContainerStats struct {
	// CPUPercent is the share of all cores, as for Process.
	CPUPercent *float64
	// Memory is memory.current when the kernel has the memory controller,
	// otherwise the resident memory of its processes added up.
	Memory     *uint64
	MemPercent *float64
	// MemoryLimit is memory.max; nil when there is no limit or no memory
	// controller.
	MemoryLimit *uint64
	PIDs        *int
	// ReadBytes and WriteBytes are the disk I/O since the start, from
	// io.stat.
	ReadBytes, WriteBytes *uint64
	ReadBps, WriteBps     *float64 // bytes per second
	// RxBytes and TxBytes are the traffic since the start of the
	// container's own network namespace, from /proc/<pid>/net/dev; nil
	// with the host's network.
	RxBytes, TxBytes *uint64
	RxBps, TxBps     *float64 // bits per second
}

// Containers lists the containers and measures their use between lists.
type Containers struct {
	root   string
	docker *Docker
	// For tests.
	now      func() time.Time
	sleep    func(time.Duration)
	pageSize uint64

	mu        sync.Mutex
	prev      map[string]containerCounters // by ID
	prevTotal uint64
	prevAt    time.Time
	list      []Container
	listAt    time.Time
}

// containerCounters are the counters rates are measured between.
type containerCounters struct {
	pid                      int // the same process, or the counters restarted
	cpuUsec                  uint64
	read, write, rx, tx      uint64
	haveCPU, haveIO, haveNet bool
}

// NewContainers returns a Containers that asks docker and reads root/proc
// and root/sys/fs/cgroup.
func NewContainers(root string, docker *Docker) *Containers {
	return &Containers{
		root:     root,
		docker:   docker,
		now:      time.Now,
		sleep:    time.Sleep,
		pageSize: uint64(os.Getpagesize()),
	}
}

// List returns the containers, the running first and the busiest first
// among them. Use is measured as for Processes.List: since the previous
// list, or over half a second when that was more than 10 s ago. A list
// less than a second old is returned again.
func (c *Containers) List() ([]Container, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if !c.listAt.IsZero() && now.Sub(c.listAt) < cacheFor {
		return slices.Clone(c.list), nil
	}
	if c.prevAt.IsZero() || now.Sub(c.prevAt) > baselineAge {
		if _, err := c.read(); err != nil {
			return nil, err
		}
		c.sleep(baselineWait)
		c.docker.mu.Lock()
		c.docker.summaryAt = time.Time{} // a fresh list after the wait
		c.docker.mu.Unlock()
	}
	list, err := c.read()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Container) int {
		return cmp.Or(
			cmp.Compare(rank(a), rank(b)),
			cmp.Compare(cpuOf(b), cpuOf(a)),
			cmp.Compare(a.Name, b.Name),
		)
	})
	c.list, c.listAt = list, c.now()
	return slices.Clone(list), nil
}

// rank puts running containers first, then those about to run, then the
// others.
func rank(c Container) int {
	switch c.State {
	case "running":
		return 0
	case "restarting", "paused", "created":
		return 1
	}
	return 2
}

func cpuOf(c Container) float64 {
	if c.Stats == nil || c.Stats.CPUPercent == nil {
		return -1
	}
	return *c.Stats.CPUPercent
}

// read asks the Engine for the containers and reads the running ones'
// figures, keeping the counters for the next read.
func (c *Containers) read() ([]Container, error) {
	summary, err := c.docker.containers()
	if err != nil {
		return nil, err
	}
	procDir := filepath.Join(c.root, "proc")
	_, total, err := readCPUStat(filepath.Join(procDir, "stat"))
	if err != nil {
		return nil, err
	}
	var memTotal uint64
	if m, err := ReadMemory(c.root); err == nil {
		memTotal = m.Total
	}
	now := c.now()
	elapsed := now.Sub(c.prevAt).Seconds()
	dTotal := total - min(c.prevTotal, total)
	counters := make(map[string]containerCounters, len(summary))
	list := make([]Container, 0, len(summary))
	for _, s := range summary {
		ct := fromSummary(s)
		if in, err := c.docker.inspect(s.ID); err == nil {
			ct.addInspect(in)
			if s.State == "running" && in.State.Pid > 0 {
				var now containerCounters
				ct.Stats, now = c.stats(in.State.Pid, ct.NetworkMode, memTotal)
				counters[s.ID] = now
				if prev, ok := c.prev[s.ID]; ok && prev.pid == now.pid && !c.prevAt.IsZero() {
					rates(ct.Stats, prev, now, dTotal, elapsed)
				}
			}
		} else if _, answered := errors.AsType[*apiError](err); !answered {
			return nil, err // the Engine went away
		}
		list = append(list, ct)
	}
	c.prev, c.prevTotal, c.prevAt = counters, total, now
	return list, nil
}

// fromSummary takes what containers/json tells.
func fromSummary(s dockerSummary) Container {
	ct := Container{
		ID:          s.ID,
		Name:        s.name(),
		Image:       s.Image,
		Project:     s.Labels["com.docker.compose.project"],
		Service:     s.Labels["com.docker.compose.service"],
		State:       s.State,
		Health:      s.health(),
		Created:     time.Unix(s.Created, 0),
		NetworkMode: s.HostConfig.NetworkMode,
		Ports:       []ContainerPort{},
		Networks:    []ContainerNetwork{},
	}
	for _, p := range s.Ports {
		ct.Ports = append(ct.Ports, ContainerPort{Protocol: p.Type, IP: p.IP, Private: p.PrivatePort, Public: p.PublicPort})
	}
	// Docker lists a published port once for IPv4 and once for IPv6.
	slices.SortFunc(ct.Ports, func(a, b ContainerPort) int {
		return cmp.Or(cmp.Compare(a.Private, b.Private), cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Public, b.Public), cmp.Compare(a.IP, b.IP))
	})
	ct.Ports = slices.CompactFunc(ct.Ports, func(a, b ContainerPort) bool {
		return a.Private == b.Private && a.Protocol == b.Protocol && a.Public == b.Public && (a.IP == "0.0.0.0" || a.IP == "::") && (b.IP == "0.0.0.0" || b.IP == "::")
	})
	for _, name := range slices.Sorted(maps.Keys(s.NetworkSettings.Networks)) {
		n := s.NetworkSettings.Networks[name]
		ct.Networks = append(ct.Networks, ContainerNetwork{Name: name, IPv4: n.IPAddress, IPv6: n.GlobalIPv6Address})
	}
	return ct
}

// addInspect takes what containers/{id}/json adds.
func (ct *Container) addInspect(in dockerInspect) {
	ct.ExitCode = in.State.ExitCode
	ct.RestartCount = in.RestartCount
	ct.RestartPolicy = in.HostConfig.RestartPolicy.Name
	if in.State.Health != nil {
		ct.Health = in.State.Health.Status
	}
	// The Engine writes "0001-01-01T00:00:00Z" for never.
	if t, err := time.Parse(time.RFC3339Nano, in.State.StartedAt); err == nil && t.Year() > 1 {
		ct.Started = t
	}
	if t, err := time.Parse(time.RFC3339Nano, in.State.FinishedAt); err == nil && t.Year() > 1 {
		ct.Finished = t
	}
}

// stats reads a running container's figures through its main process.
func (c *Containers) stats(pid int, networkMode string, memTotal uint64) (*ContainerStats, containerCounters) {
	st := &ContainerStats{}
	now := containerCounters{pid: pid}
	procPID := filepath.Join(c.root, "proc", strconv.Itoa(pid))
	data, err := os.ReadFile(filepath.Join(procPID, "cgroup"))
	if cg := cgroupPath(data); err == nil && cg != "" {
		dir := filepath.Join(c.root, "sys/fs/cgroup", cg)
		if usec, err := readKeyed(filepath.Join(dir, "cpu.stat"), "usage_usec"); err == nil {
			now.cpuUsec, now.haveCPU = usec, true
		}
		if n, err := readUint(filepath.Join(dir, "pids.current")); err == nil {
			st.PIDs = ptr(int(n))
		}
		if r, w, err := readIOStat(filepath.Join(dir, "io.stat")); err == nil {
			now.read, now.write, now.haveIO = r, w, true
			st.ReadBytes, st.WriteBytes = ptr(r), ptr(w)
		}
		if mem, err := readUint(filepath.Join(dir, "memory.current")); err == nil {
			st.Memory = ptr(mem)
			if max, err := readUint(filepath.Join(dir, "memory.max")); err == nil {
				st.MemoryLimit = ptr(max) // "max", no limit, doesn't parse
			}
		} else if rss, ok := c.rssOf(dir); ok {
			st.Memory = ptr(rss)
		}
		if st.Memory != nil && memTotal > 0 {
			st.MemPercent = ptr(100 * float64(*st.Memory) / float64(memTotal))
		}
	}
	// With the host's network, or another container's, the counters
	// aren't this container's own.
	if networkMode != "host" && networkMode != "none" && !strings.HasPrefix(networkMode, "container:") {
		if rx, tx, err := readNetDev(filepath.Join(procPID, "net/dev")); err == nil {
			now.rx, now.tx, now.haveNet = rx, tx, true
			st.RxBytes, st.TxBytes = ptr(rx), ptr(tx)
		}
	}
	return st, now
}

// rates fills in the use between two readings of the same process.
func rates(st *ContainerStats, prev, now containerCounters, dTotal uint64, elapsed float64) {
	if prev.haveCPU && now.haveCPU && dTotal > 0 && now.cpuUsec >= prev.cpuUsec {
		// dTotal is in 1/userHZ s summed over all cores.
		share := float64(now.cpuUsec-prev.cpuUsec) / (float64(dTotal) * 1e6 / userHZ)
		st.CPUPercent = ptr(min(100, 100*share))
	}
	if elapsed <= 0 {
		return
	}
	perSec := func(a, b uint64) *float64 {
		if b < a {
			return nil
		}
		return ptr(float64(b-a) / elapsed)
	}
	if prev.haveIO && now.haveIO {
		st.ReadBps, st.WriteBps = perSec(prev.read, now.read), perSec(prev.write, now.write)
	}
	if prev.haveNet && now.haveNet {
		bits := func(v *float64) *float64 {
			if v == nil {
				return nil
			}
			return ptr(*v * 8)
		}
		st.RxBps, st.TxBps = bits(perSec(prev.rx, now.rx)), bits(perSec(prev.tx, now.tx))
	}
}

// rssOf adds up the resident memory of the processes in the cgroup dir
// and the cgroups below it.
func (c *Containers) rssOf(dir string) (uint64, bool) {
	var sum uint64
	found := false
	filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return nil
		}
		data, err := os.ReadFile(filepath.Join(path, "cgroup.procs"))
		if err != nil {
			return nil
		}
		found = true
		for line := range strings.Lines(string(data)) {
			pid := strings.TrimSpace(line)
			if pages, err := readRSSPages(filepath.Join(c.root, "proc", pid, "statm")); err == nil {
				sum += pages * c.pageSize
			}
		}
		return nil
	})
	return sum, found
}

// readUint reads a file holding one number.
func readUint(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
}

// readKeyed reads the value of key in a file of "key value" lines, such as
// cpu.stat.
func readKeyed(path, key string) (uint64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(s.Text(), key+" "); ok {
			return strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		}
	}
	if err := s.Err(); err != nil {
		return 0, err
	}
	return 0, errors.New(path + ": no " + key)
}

// readIOStat adds up rbytes and wbytes over the devices in io.stat, lines
// such as "259:0 rbytes=59893248 wbytes=66048 rios=1557 …". An empty file
// means no I/O yet.
func readIOStat(path string) (read, write uint64, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(string(data)) {
		for _, f := range strings.Fields(line) {
			k, v, ok := strings.Cut(f, "=")
			if !ok {
				continue
			}
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				continue
			}
			switch k {
			case "rbytes":
				read += n
			case "wbytes":
				write += n
			}
		}
	}
	return read, write, nil
}

// readNetDev adds up the bytes received and sent over the interfaces in a
// /proc/<pid>/net/dev, the loopback left out.
func readNetDev(path string) (rx, tx uint64, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(string(data)) {
		name, rest, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) == "lo" {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 16 {
			continue // the two header lines
		}
		r, err1 := strconv.ParseUint(f[0], 10, 64)
		t, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		rx, tx = rx+r, tx+t
	}
	return rx, tx, nil
}

func ptr[T any](v T) *T { return &v }
