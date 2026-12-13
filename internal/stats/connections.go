package stats

import (
	"cmp"
	"log/slog"
	"math"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The direction of a connection.
const (
	// DirIn: someone connected to a port the Pi listens on.
	DirIn = "in"
	// DirOut: the Pi connected to another machine.
	DirOut = "out"
	// DirLocal: both ends are on the Pi; each end is listed.
	DirLocal = "local"
)

// Connection is a group of established TCP connections with the same
// direction, remote address, port and owner on the Pi, such as two SSH
// sessions from one computer.
type Connection struct {
	Direction string
	Remote    string // the other end's address
	// Port is the service's port: the Pi's for an incoming connection,
	// the other end's for an outgoing one.
	Port  uint16
	Count int
	UID   int
	User  string // "" when the UID has no name
	// Unit, Container, Processes and Match are as in Port.
	Unit, Container string
	Processes       []string
	Match           string
	// RxBytes and TxBytes are what the connections received and sent
	// since they started, when Bytes; sock_diag tells, /proc/net/tcp not.
	RxBytes, TxBytes uint64
	Bytes            bool
	// RxBps and TxBps are the bits a second since the previous list, NaN
	// for connections that weren't in it.
	RxBps, TxBps float64
}

// Connections lists the established TCP connections, with their owners
// found as for Ports, and measures their traffic between lists.
type Connections struct {
	root string
	// For tests.
	now      func() time.Time
	diag     func() ([]socket, error)
	ownAddrs func() []netip.Addr
	users    userNames

	mu       sync.Mutex
	list     []Connection
	listAt   time.Time
	prev     map[uint64][2]uint64 // received and sent bytes, by inode
	prevAt   time.Time
	diagWarn bool
}

// NewConnections returns a Connections that reads root/proc and
// root/sys/fs/cgroup. Only for root "/" it asks the kernel over sock_diag
// and takes the Pi's own addresses from its interfaces.
func NewConnections(root string) *Connections {
	c := &Connections{
		root:     root,
		now:      time.Now,
		ownAddrs: func() []netip.Addr { return nil },
		users:    newUserNames(),
	}
	if root == "/" {
		c.diag = func() ([]socket, error) {
			return diagTCP(1<<tcpEstablished|1<<tcpListen, 1<<(inetDiagInfo-1))
		}
		c.ownAddrs = func() []netip.Addr {
			m, err := InterfaceAddrs()
			if err != nil {
				return nil
			}
			var addrs []netip.Addr
			for _, prefixes := range m {
				for _, p := range prefixes {
					addrs = append(addrs, p.Addr())
				}
			}
			return addrs
		}
	}
	return c
}

// List returns the connections, the busiest first. A list less than a
// second old is returned again.
func (c *Connections) List() ([]Connection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if !c.listAt.IsZero() && now.Sub(c.listAt) < cacheFor {
		return slices.Clone(c.list), nil
	}
	socks, err := c.sockets()
	if err != nil {
		return nil, err
	}
	list := c.group(socks, readOwners(c.root), now)
	c.list, c.listAt = list, now
	return slices.Clone(list), nil
}

// sockets reads the established and listening TCP sockets, from sock_diag
// when it works.
func (c *Connections) sockets() ([]socket, error) {
	if c.diag != nil {
		socks, err := c.diag()
		if err == nil {
			return socks, nil
		}
		if !c.diagWarn {
			slog.Warn("reading the TCP connections from /proc/net instead", "err", err)
			c.diagWarn = true
		}
	}
	var socks []socket
	for _, f := range []string{"tcp", "tcp6"} {
		for _, st := range []uint64{tcpEstablished, tcpListen} {
			s, err := readProcNet(filepath.Join(c.root, "proc/net", f), "tcp", st)
			if err != nil {
				return nil, err
			}
			socks = append(socks, s...)
		}
	}
	return socks, nil
}

// group finds each connection's direction, owner and rate, and groups them.
func (c *Connections) group(socks []socket, o owners, now time.Time) []Connection {
	type listener struct {
		addr netip.Addr
		port uint16
	}
	listening := map[listener]bool{}
	for _, s := range socks {
		if s.state == tcpListen {
			listening[listener{s.addr.Unmap(), s.port}] = true
		}
	}
	own := map[netip.Addr]bool{}
	for _, a := range c.ownAddrs() {
		own[a.Unmap()] = true
	}
	dt := now.Sub(c.prevAt).Seconds()
	prev := map[uint64][2]uint64{}

	type key struct {
		dir, remote     string
		port            uint16
		uid             int
		unit, container string
		match           string
	}
	type sums struct {
		rx, tx  float64
		known   bool
		started bool // a connection without a rate
	}
	rows := map[key]*Connection{}
	rates := map[key]*sums{}
	var order []key
	for _, s := range socks {
		if s.state != tcpEstablished {
			continue
		}
		local, remote := s.addr.Unmap(), s.remote.Addr().Unmap()
		in := listening[listener{local, s.port}] ||
			listening[listener{netip.IPv4Unspecified(), s.port}] ||
			listening[listener{netip.IPv6Unspecified(), s.port}]
		dir, port := DirOut, s.remote.Port()
		if in {
			dir, port = DirIn, s.port
		}
		if remote.IsLoopback() || own[remote] {
			dir = DirLocal
		}
		ow := o.find(s)
		k := key{dir, remote.String(), port, s.uid, ow.unit, ow.container, ow.match}
		row := rows[k]
		if row == nil {
			row = &Connection{
				Direction: dir, Remote: k.remote, Port: port, UID: s.uid, User: c.users.name(s.uid),
				Unit: ow.unit, Container: ow.container, Match: ow.match, Bytes: true,
			}
			rows[k], rates[k] = row, &sums{}
			order = append(order, k)
		}
		row.Count++
		for _, n := range ow.names {
			if !slices.Contains(row.Processes, n) {
				row.Processes = append(row.Processes, n)
			}
		}
		if !s.haveBytes {
			row.Bytes = false
			continue
		}
		row.RxBytes += s.rxBytes
		row.TxBytes += s.txBytes
		prev[s.inode] = [2]uint64{s.rxBytes, s.txBytes}
		if p, ok := c.prev[s.inode]; ok && dt > 0 && s.rxBytes >= p[0] && s.txBytes >= p[1] {
			r := rates[k]
			r.rx += float64(s.rxBytes-p[0]) * 8 / dt
			r.tx += float64(s.txBytes-p[1]) * 8 / dt
			r.known = true
		}
	}
	c.prev, c.prevAt = prev, now

	list := make([]Connection, 0, len(order))
	for _, k := range order {
		row, r := rows[k], rates[k]
		if !row.Bytes {
			row.RxBytes, row.TxBytes = 0, 0
		}
		row.RxBps, row.TxBps = math.NaN(), math.NaN()
		if r.known {
			row.RxBps, row.TxBps = r.rx, r.tx
		}
		slices.Sort(row.Processes)
		if len(row.Processes) > maxProcessNames {
			row.Processes = row.Processes[:maxProcessNames]
		}
		list = append(list, *row)
	}
	rate := func(c Connection) float64 {
		if math.IsNaN(c.RxBps) {
			return 0
		}
		return c.RxBps + c.TxBps
	}
	slices.SortStableFunc(list, func(a, b Connection) int {
		return cmp.Or(
			-cmp.Compare(rate(a), rate(b)),
			-cmp.Compare(a.RxBytes+a.TxBytes, b.RxBytes+b.TxBytes),
			cmp.Compare(a.Direction, b.Direction),
			netip.MustParseAddr(a.Remote).Compare(netip.MustParseAddr(b.Remote)),
			cmp.Compare(a.Port, b.Port),
		)
	})
	return list
}
