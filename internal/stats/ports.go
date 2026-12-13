package stats

import (
	"bufio"
	"cmp"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// How sure a port's owner is.
const (
	// MatchExact: the kernel gave the socket's cgroup (TCP, over sock_diag).
	MatchExact = "exact"
	// MatchLikely: a UDP socket (or TCP, when sock_diag fails) whose owner
	// is inferred: a TCP listener on the same port with the same UID, or
	// the one unit or container all processes of a non-root UID run in.
	MatchLikely = "likely"
	// MatchNone: only the UID is known.
	MatchNone = "none"
)

// Port is a port the Pi listens on, with the sockets of one owner on it
// joined: such as sshd's on 0.0.0.0 and on ::.
type Port struct {
	Protocol string // "tcp" or "udp"
	Port     uint16
	// Addresses are the local addresses, IPv4 first, such as "0.0.0.0",
	// "::" or "127.0.0.1".
	Addresses []string
	// DualStack is true when a socket on "::" also takes IPv4. Only
	// sock_diag tells that, so it's false for UDP.
	DualStack bool
	UID       int
	User      string // "" when the UID has no name
	// Unit is the systemd unit, Container the first 12 hex digits of a
	// Docker or Podman container's ID. Either or both are "".
	Unit, Container string
	// Processes are the names of the owner's processes, of the socket's UID
	// when it has some, sorted.
	Processes []string
	Match     string
}

// Ports lists the listening ports and finds who owns them, without the
// right to look into other users' /proc/<pid>/fd: TCP sockets come with
// their cgroup from sock_diag; UDP only from /proc/net/udp, with the UID.
type Ports struct {
	root string
	// For tests.
	now   func() time.Time
	diag  func() ([]socket, error)
	users userNames

	mu       sync.Mutex
	list     []Port
	listAt   time.Time
	diagWarn bool
}

// socket is one socket, from sock_diag or /proc/net.
type socket struct {
	proto     string // "tcp" or "udp"
	state     uint8  // the kernel's TCP state: tcpListen, tcpEstablished, ...
	addr      netip.Addr
	port      uint16
	remote    netip.AddrPort // of a connection
	uid       int
	inode     uint64
	cgroupID  uint64 // 0 when unknown
	dualStack bool
	// rxBytes and txBytes come from tcp_info, when haveBytes.
	rxBytes, txBytes uint64
	haveBytes        bool
}

// maxProcessNames caps Port.Processes.
const maxProcessNames = 8

// NewPorts returns a Ports that reads root/proc and root/sys/fs/cgroup.
// Only for root "/" it asks the kernel over sock_diag.
func NewPorts(root string) *Ports {
	p := &Ports{
		root:  root,
		now:   time.Now,
		users: newUserNames(),
	}
	if root == "/" {
		p.diag = func() ([]socket, error) { return diagTCP(1<<tcpListen, 0) }
	}
	return p
}

// List returns the listening ports, by port number. A list less than a
// second old is returned again.
func (p *Ports) List() ([]Port, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.listAt.IsZero() && p.now().Sub(p.listAt) < cacheFor {
		return slices.Clone(p.list), nil
	}
	socks, err := p.sockets()
	if err != nil {
		return nil, err
	}
	procs := readOwners(p.root)
	list := p.join(socks, procs)
	p.list, p.listAt = list, p.now()
	return slices.Clone(list), nil
}

// sockets reads the listening TCP sockets, from sock_diag when it works,
// and the unconnected UDP sockets.
func (p *Ports) sockets() ([]socket, error) {
	var socks []socket
	var err error
	if p.diag != nil {
		if socks, err = p.diag(); err != nil {
			socks = nil
			if !p.diagWarn {
				slog.Warn("reading the TCP sockets from /proc/net instead", "err", err)
				p.diagWarn = true
			}
		}
	}
	if p.diag == nil || err != nil {
		for _, f := range []string{"tcp", "tcp6"} {
			s, err := readProcNet(filepath.Join(p.root, "proc/net", f), "tcp", stateListen)
			if err != nil {
				return nil, err
			}
			socks = append(socks, s...)
		}
	}
	for _, f := range []string{"udp", "udp6"} {
		s, err := readProcNet(filepath.Join(p.root, "proc/net", f), "udp", stateClose)
		if err != nil {
			return nil, err
		}
		socks = append(socks, s...)
	}
	return socks, nil
}

// The st column of /proc/net/tcp and udp: a listening TCP socket, and an
// unconnected UDP one (ss -l shows them as UNCONN).
const (
	stateListen = 0x0A
	stateClose  = 0x07
)

// readProcNet reads the sockets in one state from /proc/net/tcp, tcp6, udp
// or udp6. A missing file (no IPv6) is no error. The st column has the
// kernel's TCP states.
func readProcNet(file, proto string, state uint64) ([]socket, error) {
	f, err := os.Open(file)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var socks []socket
	sc := bufio.NewScanner(f)
	sc.Scan() // the header
	for sc.Scan() {
		// sl local_address rem_address st tx:rx tr:when retrnsmt uid timeout inode
		fl := strings.Fields(sc.Text())
		if len(fl) < 10 {
			continue
		}
		if st, err := strconv.ParseUint(fl[3], 16, 8); err != nil || st != state {
			continue
		}
		addr, port, err := parseHexAddrPort(fl[1])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		raddr, rport, err := parseHexAddrPort(fl[2])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		uid, err1 := strconv.Atoi(fl[7])
		inode, err2 := strconv.ParseUint(fl[9], 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%s: bad line %q", file, sc.Text())
		}
		socks = append(socks, socket{proto: proto, state: uint8(state), addr: addr, port: port, remote: netip.AddrPortFrom(raddr, rport), uid: uid, inode: inode})
	}
	return socks, sc.Err()
}

// parseHexAddrPort parses "0100007F:0277", 127.0.0.1:631. The kernel
// prints the address as 32-bit words in the CPU's byte order, little-endian
// on the Pi; the port is a plain number.
func parseHexAddrPort(s string) (netip.Addr, uint16, error) {
	a, p, ok := strings.Cut(s, ":")
	if !ok {
		return netip.Addr{}, 0, fmt.Errorf("bad address %q", s)
	}
	addr, err := parseHexAddr(a)
	if err != nil {
		return netip.Addr{}, 0, err
	}
	port, err := strconv.ParseUint(p, 16, 16)
	if err != nil {
		return netip.Addr{}, 0, fmt.Errorf("bad port %q", s)
	}
	return addr, uint16(port), nil
}

// parseHexAddr parses an address of /proc/net/tcp or /proc/net/route:
// 32-bit words in the CPU's byte order, little-endian on the Pi.
func parseHexAddr(s string) (netip.Addr, error) {
	b, err := hex.DecodeString(s)
	if err != nil || (len(b) != 4 && len(b) != 16) {
		return netip.Addr{}, fmt.Errorf("bad address %q", s)
	}
	for i := 0; i < len(b); i += 4 {
		slices.Reverse(b[i : i+4])
	}
	addr, _ := netip.AddrFromSlice(b)
	return addr, nil
}

// owners is what the walk of /proc tells about the cgroups and UIDs.
type owners struct {
	// byID maps a cgroup ID, the inode of its directory, to its path.
	byID map[uint64]string
	// names maps a cgroup path and a UID to that UID's process names in it.
	names map[string]map[int][]string
	// byUID maps a UID to the cgroup paths of its processes.
	byUID map[int][]string
}

// readOwners walks root/proc for each process's UID, cgroup and name.
func readOwners(root string) owners {
	o := owners{byID: map[uint64]string{}, names: map[string]map[int][]string{}, byUID: map[int][]string{}}
	procDir := filepath.Join(root, "proc")
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return o
	}
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(procDir, e.Name())
		uid, err := readUID(filepath.Join(dir, "status"))
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "cgroup"))
		if err != nil {
			continue
		}
		cg := cgroupPath(data)
		if cg == "" || cg == "/" {
			// The root cgroup: kernel threads, nobody's unit.
			continue
		}
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(string(comm))
		if len(name) == 15 {
			if _, argv0 := readCmdline(filepath.Join(dir, "cmdline")); strings.HasPrefix(path.Base(argv0), name) {
				name = path.Base(argv0)
			}
		}
		if o.names[cg] == nil {
			o.names[cg] = map[int][]string{}
			if fi, err := os.Stat(filepath.Join(root, "sys/fs/cgroup", cg)); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					o.byID[uint64(st.Ino)] = cg
				}
			}
		}
		if !slices.Contains(o.names[cg][uid], name) {
			o.names[cg][uid] = append(o.names[cg][uid], name)
		}
		if !slices.Contains(o.byUID[uid], cg) {
			o.byUID[uid] = append(o.byUID[uid], cg)
		}
	}
	return o
}

// owner is who a socket belongs to.
type owner struct {
	unit, container string
	names           []string
	match           string
}

// exactOwner finds the owner of a socket that came with its cgroup.
func (o owners) exactOwner(s socket) (owner, bool) {
	cg, ok := o.byID[s.cgroupID]
	if s.cgroupID == 0 || !ok {
		return owner{}, false
	}
	unit, container := unitOf(cg)
	names := o.names[cg][s.uid]
	if len(names) == 0 {
		for _, n := range o.names[cg] {
			names = append(names, n...)
		}
	}
	return owner{unit: unit, container: container, names: names, match: MatchExact}, true
}

// uidOwner finds the one unit or container all processes of a non-root UID
// run in. Root runs too many.
func (o owners) uidOwner(uid int) (owner, bool) {
	if uid == 0 {
		return owner{}, false
	}
	var found owner
	for i, cg := range o.byUID[uid] {
		unit, container := unitOf(cg)
		if unit == "" && container == "" {
			return owner{}, false
		}
		if i > 0 && (unit != found.unit || container != found.container) {
			return owner{}, false
		}
		found.unit, found.container = unit, container
		found.names = append(found.names, o.names[cg][uid]...)
	}
	if found.unit == "" && found.container == "" {
		return owner{}, false
	}
	found.match = MatchLikely
	return found, true
}

// find finds a socket's owner from its cgroup, else from its UID.
func (o owners) find(s socket) owner {
	if own, ok := o.exactOwner(s); ok {
		return own
	}
	if own, ok := o.uidOwner(s.uid); ok {
		return own
	}
	return owner{match: MatchNone}
}

// join finds each socket's owner and joins the sockets of one owner on one
// port.
func (p *Ports) join(socks []socket, o owners) []Port {
	type key struct {
		proto           string
		port            uint16
		uid             int
		unit, container string
		match           string
	}
	// TCP first: UDP sockets look for a TCP listener on their port.
	slices.SortStableFunc(socks, func(a, b socket) int { return cmp.Compare(a.proto, b.proto) })
	tcp := map[[2]int]owner{} // by port and UID
	rows := map[key]*Port{}
	var order []key
	for _, s := range socks {
		own, ok := o.exactOwner(s)
		if !ok && s.proto == "udp" {
			if t, found := tcp[[2]int{int(s.port), s.uid}]; found {
				own, ok = t, true
				own.match = MatchLikely
			}
		}
		if !ok {
			own, ok = o.uidOwner(s.uid)
		}
		if !ok {
			own = owner{match: MatchNone}
		}
		if s.proto == "tcp" && (own.unit != "" || own.container != "") {
			tcp[[2]int{int(s.port), s.uid}] = own
		}
		k := key{s.proto, s.port, s.uid, own.unit, own.container, own.match}
		row := rows[k]
		if row == nil {
			row = &Port{Protocol: s.proto, Port: s.port, UID: s.uid, User: p.users.name(s.uid), Unit: own.unit, Container: own.container, Match: own.match}
			rows[k] = row
			order = append(order, k)
		}
		if a := s.addr.String(); !slices.Contains(row.Addresses, a) {
			row.Addresses = append(row.Addresses, a)
		}
		row.DualStack = row.DualStack || s.dualStack
		for _, n := range own.names {
			if !slices.Contains(row.Processes, n) {
				row.Processes = append(row.Processes, n)
			}
		}
	}
	list := make([]Port, 0, len(order))
	for _, k := range order {
		row := rows[k]
		slices.SortFunc(row.Addresses, func(a, b string) int {
			return netip.MustParseAddr(a).Compare(netip.MustParseAddr(b))
		})
		slices.Sort(row.Processes)
		if len(row.Processes) > maxProcessNames {
			row.Processes = row.Processes[:maxProcessNames]
		}
		list = append(list, *row)
	}
	slices.SortStableFunc(list, func(a, b Port) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.UID, b.UID))
	})
	return list
}

// userNames looks up user names and remembers them.
type userNames struct {
	lookup func(uid int) (string, error)
	cache  map[int]string
}

// newUserNames looks names up in /etc/passwd, through os/user.
func newUserNames() userNames {
	return userNames{lookup: func(uid int) (string, error) {
		u, err := user.LookupId(strconv.Itoa(uid))
		if err != nil {
			return "", err
		}
		return u.Username, nil
	}}
}

// name returns the name of uid, or "".
func (u *userNames) name(uid int) string {
	if name, ok := u.cache[uid]; ok {
		return name
	}
	if u.cache == nil {
		u.cache = map[int]string{}
	}
	name, err := u.lookup(uid)
	if err != nil {
		name = ""
	}
	u.cache[uid] = name
	return name
}
