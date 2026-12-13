package stats

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Process is one process, as top shows it. Kernel threads are left out.
type Process struct {
	PID, PPID int
	// Name is the kernel's comm, or the program's file name when comm is
	// that name cut to 15 bytes.
	Name string
	// Cmdline is the command line with spaces between the arguments; ""
	// when it can't be read.
	Cmdline string
	UID     int
	// User is the user's name, or "" when /etc/passwd doesn't know the UID,
	// as for users of containers.
	User    string
	State   string // R, S, D, Z, T, I, ...
	Threads int
	Nice    int
	Start   time.Time
	// CPUPercent is the share of all cores, 0–100, since the previous list.
	CPUPercent float64
	RSS        uint64 // resident memory in bytes
	MemPercent float64
	// Unit is the systemd unit, such as "mariadb.service", and Container
	// the first 12 hex digits of a Docker or Podman container's ID. Either
	// or both are "".
	Unit, Container string
}

// Processes lists processes and measures their CPU use between lists.
type Processes struct {
	root string
	// For tests.
	now        func() time.Time
	sleep      func(time.Duration)
	lookupUser func(uid int) (string, error)
	pageSize   uint64

	mu        sync.Mutex
	prev      map[int]procTicks // by PID
	prevTotal uint64
	prevAt    time.Time
	list      []Process
	listAt    time.Time
	users     map[int]string
	bootTime  time.Time
}

type procTicks struct{ start, cpu uint64 }

const (
	// cacheFor is how long a list is given out again, so that several
	// browsers share one walk of /proc.
	cacheFor = time.Second
	// baselineAge is the oldest previous reading CPU use is measured
	// against; an older one is taken again, baselineWait before the list.
	baselineAge  = 10 * time.Second
	baselineWait = 500 * time.Millisecond
	// userHZ is the unit of the times in /proc/<pid>/stat: 100 a second on
	// arm64 and every other architecture Linux runs on the Pi.
	userHZ = 100
	// pfKthread is PF_KTHREAD in the flags of /proc/<pid>/stat.
	pfKthread = 0x00200000
	// maxCmdline caps the command line kept per process.
	maxCmdline = 4096
)

// NewProcesses returns a Processes that reads root/proc and root/etc/passwd
// through os/user (only for root "/").
func NewProcesses(root string) *Processes {
	return &Processes{
		root:  root,
		now:   time.Now,
		sleep: time.Sleep,
		lookupUser: func(uid int) (string, error) {
			u, err := user.LookupId(strconv.Itoa(uid))
			if err != nil {
				return "", err
			}
			return u.Username, nil
		},
		pageSize: uint64(os.Getpagesize()),
	}
}

// List returns the processes, busiest first. CPU use is measured since the
// previous call; when that was more than 10 s ago, List takes a reading and
// waits half a second for the next. A list less than a second old is
// returned again.
func (p *Processes) List() ([]Process, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !p.listAt.IsZero() && now.Sub(p.listAt) < cacheFor {
		return slices.Clone(p.list), nil
	}
	if p.prevAt.IsZero() || now.Sub(p.prevAt) > baselineAge {
		if _, err := p.read(false); err != nil {
			return nil, err
		}
		p.sleep(baselineWait)
	}
	list, err := p.read(true)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Process) int {
		return cmp.Or(cmp.Compare(b.CPUPercent, a.CPUPercent), cmp.Compare(b.RSS, a.RSS), cmp.Compare(a.PID, b.PID))
	})
	p.list, p.listAt = list, p.now()
	return slices.Clone(list), nil
}

// read walks /proc and keeps the CPU times for the next read. With full
// false it reads only the times and returns no list.
func (p *Processes) read(full bool) ([]Process, error) {
	procDir := filepath.Join(p.root, "proc")
	_, total, err := readCPUStat(filepath.Join(procDir, "stat"))
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil, err
	}
	var memTotal uint64
	if full {
		if p.bootTime.IsZero() {
			if p.bootTime, err = readBootTime(filepath.Join(procDir, "stat")); err != nil {
				return nil, err
			}
		}
		if m, err := ReadMemory(p.root); err == nil {
			memTotal = m.Total
		}
	}
	dTotal := total - min(p.prevTotal, total)
	ticks := make(map[int]procTicks, len(entries))
	var list []Process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(procDir, e.Name())
		st, err := readProcStat(filepath.Join(dir, "stat"))
		if err != nil || st.kernelThread() || pid == 2 {
			// Gone since ReadDir, or a kernel thread.
			continue
		}
		ticks[pid] = procTicks{start: st.start, cpu: st.cpu}
		if !full {
			continue
		}
		pr := Process{
			PID:     pid,
			PPID:    st.ppid,
			Name:    st.comm,
			State:   st.state,
			Threads: st.threads,
			Nice:    st.nice,
			Start:   p.bootTime.Add(time.Duration(st.start) * time.Second / userHZ),
		}
		if uid, err := readUID(filepath.Join(dir, "status")); err == nil {
			pr.UID = uid
			pr.User = p.userName(uid)
		} else {
			continue // gone
		}
		if pages, err := readRSSPages(filepath.Join(dir, "statm")); err == nil {
			pr.RSS = pages * p.pageSize
		}
		if memTotal > 0 {
			pr.MemPercent = 100 * float64(pr.RSS) / float64(memTotal)
		}
		var argv0 string
		pr.Cmdline, argv0 = readCmdline(filepath.Join(dir, "cmdline"))
		if len(pr.Name) == 15 && strings.HasPrefix(path.Base(argv0), pr.Name) {
			pr.Name = path.Base(argv0)
		}
		if data, err := os.ReadFile(filepath.Join(dir, "cgroup")); err == nil {
			pr.Unit, pr.Container = parseCgroup(data)
		}
		// A PID not seen before, or seen with another start time, is a
		// process started since the last reading: all its time is new.
		prev := p.prev[pid]
		if prev.start != st.start {
			prev = procTicks{}
		}
		if dTotal > 0 && st.cpu > prev.cpu {
			pr.CPUPercent = min(100, 100*float64(st.cpu-prev.cpu)/float64(dTotal))
		}
		list = append(list, pr)
	}
	p.prev, p.prevTotal, p.prevAt = ticks, total, p.now()
	return list, nil
}

// userName returns the name of uid, or "", and remembers it.
func (p *Processes) userName(uid int) string {
	if name, ok := p.users[uid]; ok {
		return name
	}
	if p.users == nil {
		p.users = map[int]string{}
	}
	name, err := p.lookupUser(uid)
	if err != nil {
		name = ""
	}
	p.users[uid] = name
	return name
}

// procStat is what List uses of /proc/<pid>/stat.
type procStat struct {
	comm, state   string
	ppid          int
	flags         uint64
	cpu           uint64 // utime + stime, in 1/userHZ s
	nice, threads int
	start         uint64 // since boot, in 1/userHZ s
}

func (s procStat) kernelThread() bool { return s.flags&pfKthread != 0 || s.ppid == 2 }

// readProcStat parses /proc/<pid>/stat. comm is in parentheses and may
// itself contain spaces and parentheses, so the fields start after the
// last ")".
func readProcStat(path string) (procStat, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return procStat{}, err
	}
	open, end := bytes.IndexByte(data, '('), bytes.LastIndexByte(data, ')')
	if open < 0 || end < open {
		return procStat{}, fmt.Errorf("%s: no comm", path)
	}
	// From field 3, state, on: f[0] is field 3.
	f := strings.Fields(string(data[end+1:]))
	if len(f) < 20 {
		return procStat{}, fmt.Errorf("%s: %d fields", path, len(f)+2)
	}
	var errs []error
	num := func(i int) uint64 {
		n, err := strconv.ParseUint(f[i], 10, 64)
		errs = append(errs, err)
		return n
	}
	signed := func(i int) int {
		n, err := strconv.Atoi(f[i])
		errs = append(errs, err)
		return n
	}
	s := procStat{
		comm:    string(data[open+1 : end]),
		state:   f[0],
		ppid:    signed(1),
		flags:   num(6),
		cpu:     num(11) + num(12),
		nice:    signed(16),
		threads: signed(17),
		start:   num(19),
	}
	if err := errors.Join(errs...); err != nil {
		return procStat{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// readUID returns the effective UID from /proc/<pid>/status, the user ps
// shows.
func readUID(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		rest, ok := strings.CutPrefix(s.Text(), "Uid:")
		if !ok {
			continue
		}
		ids := strings.Fields(rest)
		if len(ids) < 2 {
			break
		}
		return strconv.Atoi(ids[1])
	}
	if err := s.Err(); err != nil {
		return 0, err
	}
	return 0, fmt.Errorf("%s: no Uid line", path)
}

// readRSSPages returns the second field of /proc/<pid>/statm.
func readRSSPages(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(string(data))
	if len(f) < 2 {
		return 0, fmt.Errorf("%s: too short", path)
	}
	return strconv.ParseUint(f[1], 10, 64)
}

// readCmdline returns the command line with spaces for the NUL bytes, cut
// to maxCmdline bytes, and its first argument.
func readCmdline(path string) (cmdline, argv0 string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	buf := make([]byte, maxCmdline)
	n, _ := f.Read(buf)
	buf = bytes.TrimRight(buf[:n], "\x00")
	argv0, _, _ = strings.Cut(string(buf), "\x00")
	return strings.TrimSpace(strings.ReplaceAll(string(buf), "\x00", " ")), argv0
}

// parseCgroup finds the systemd unit or the container in /proc/<pid>/cgroup,
// from its cgroup v2 line ("0::/system.slice/mariadb.service").
func parseCgroup(data []byte) (unit, container string) {
	return unitOf(cgroupPath(data))
}

// cgroupPath returns the cgroup v2 path in /proc/<pid>/cgroup, such as
// "/system.slice/mariadb.service", or "".
func cgroupPath(data []byte) string {
	for line := range strings.Lines(string(data)) {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return p
		}
	}
	return ""
}

// unitOf finds the systemd unit or the container in a cgroup path. Either
// or both are "".
func unitOf(cgroup string) (unit, container string) {
	parts := strings.Split(cgroup, "/")
	for i, part := range parts {
		id := ""
		switch {
		case strings.HasPrefix(part, "docker-") && strings.HasSuffix(part, ".scope"):
			id = strings.TrimSuffix(strings.TrimPrefix(part, "docker-"), ".scope")
		case strings.HasPrefix(part, "libpod-") && strings.HasSuffix(part, ".scope") && !strings.HasPrefix(part, "libpod-conmon-"):
			id = strings.TrimSuffix(strings.TrimPrefix(part, "libpod-"), ".scope")
		case part == "docker" && i+1 < len(parts):
			id = parts[i+1]
		case strings.HasSuffix(part, ".service"):
			unit = part
		}
		if isHexID(id) {
			return "", id[:12]
		}
	}
	return unit, ""
}

func isHexID(s string) bool {
	if len(s) < 12 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// readBootTime reads the btime line of /proc/stat.
func readBootTime(path string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(s.Text(), "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return time.Time{}, fmt.Errorf("%s: %w", path, err)
			}
			return time.Unix(n, 0), nil
		}
	}
	if err := s.Err(); err != nil {
		return time.Time{}, err
	}
	return time.Time{}, fmt.Errorf("%s: no btime line", path)
}
