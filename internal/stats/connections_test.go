package stats

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"testing"
	"time"
)

// newConnRig returns the port rig's /proc with a Connections on it.
func newConnRig(t *testing.T) (*portRig, *Connections) {
	r := newPortRig(t)
	c := NewConnections(r.root)
	c.now = func() time.Time { return r.now }
	c.users.lookup = r.p.users.lookup
	c.ownAddrs = func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("192.168.0.222"), netip.MustParseAddr("127.0.0.1")}
	}
	return r, c
}

func conns(t *testing.T, c *Connections) []Connection {
	t.Helper()
	list, err := c.List()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestConnectionsFromProc(t *testing.T) {
	_, c := newConnRig(t)
	list := conns(t, c)
	// The SSH session in piTCP; the TIME_WAIT line is no connection.
	if len(list) != 1 {
		t.Fatalf("got %+v", list)
	}
	got := list[0]
	if got.Direction != DirIn || got.Remote != "192.168.0.134" || got.Port != 22 || got.Count != 1 ||
		got.User != "root" || got.Match != MatchNone || got.Bytes || !math.IsNaN(got.RxBps) {
		t.Errorf("got %+v", got)
	}
}

func TestConnectionsFromDiag(t *testing.T) {
	r, c := newConnRig(t)
	ssh := r.cgroupID("/system.slice/ssh.service")
	pihole := r.cgroupID("/system.slice/pihole-FTL.service")
	ap := netip.MustParseAddrPort
	listen := func(addr string, port uint16, cg uint64) socket {
		return socket{proto: "tcp", state: tcpListen, addr: netip.MustParseAddr(addr), port: port, cgroupID: cg}
	}
	conn := func(local, remote string, uid int, inode, cg, rx, tx uint64) socket {
		l := ap(local)
		return socket{proto: "tcp", state: tcpEstablished, addr: l.Addr(), port: l.Port(), remote: ap(remote),
			uid: uid, inode: inode, cgroupID: cg, rxBytes: rx, txBytes: tx, haveBytes: true}
	}
	socks := []socket{
		listen("0.0.0.0", 22, ssh),
		listen("::", 8080, pihole),
		listen("192.168.0.222", 9000, 0),
		listen("127.0.0.1", 53, pihole),
		// Two SSH sessions from one computer.
		conn("192.168.0.222:22", "192.168.0.134:51000", 0, 1, ssh, 1000, 20000),
		conn("192.168.0.222:22", "192.168.0.134:51002", 0, 2, ssh, 500, 4000),
		// A browser on Pi-hole's dual-stack listener, as the kernel gives it.
		conn("[::ffff:192.168.0.222]:8080", "[::ffff:192.168.0.134]:52000", 995, 3, pihole, 3000, 90000),
		// A listener on one address.
		conn("192.168.0.222:9000", "192.168.0.5:40000", 1000, 4, 0, 10, 10),
		// Out, by a UID with no unit.
		conn("192.168.0.222:48888", "192.168.0.250:25520", 65499, 5, 0, 100, 100),
		// Both ends of a DNS query over TCP, and one to the Pi's own address.
		conn("127.0.0.1:53", "127.0.0.1:41000", 995, 6, pihole, 0, 0),
		conn("127.0.0.1:41000", "127.0.0.1:53", 0, 7, 0, 0, 0),
		conn("192.168.0.222:42000", "192.168.0.222:9000", 1000, 8, 0, 0, 0),
	}
	c.diag = func() ([]socket, error) { return socks, nil }

	byKey := func(list []Connection) map[string]Connection {
		m := map[string]Connection{}
		for _, x := range list {
			k := fmt.Sprintf("%s %s %d", x.Direction, netip.AddrPortFrom(netip.MustParseAddr(x.Remote), x.Port), x.UID)
			if _, dup := m[k]; dup {
				t.Errorf("%s twice", k)
			}
			m[k] = x
		}
		return m
	}
	m := byKey(conns(t, c))
	if len(m) != 7 {
		t.Errorf("got %d groups: %v", len(m), m)
	}
	if s := m["in 192.168.0.134:22 0"]; s.Count != 2 || s.Unit != "ssh.service" || s.Match != MatchExact ||
		s.RxBytes != 1500 || s.TxBytes != 24000 || !s.Bytes || !math.IsNaN(s.RxBps) {
		t.Errorf("ssh: %+v", s)
	}
	if s := m["in 192.168.0.134:8080 995"]; s.Unit != "pihole-FTL.service" || s.User != "pihole" {
		t.Errorf("pihole: %+v", s)
	}
	if s := m["in 192.168.0.5:9000 1000"]; s.Count != 1 {
		t.Errorf("one address's listener: %+v", s)
	}
	if s := m["out 192.168.0.250:25520 65499"]; s.Match != MatchNone || s.UID != 65499 {
		t.Errorf("out: %+v", s)
	}
	// The DNS server's end and the client's: both by the service's port.
	for _, k := range []string{"local 127.0.0.1:53 995", "local 127.0.0.1:53 0", "local 192.168.0.222:9000 1000"} {
		if _, ok := m[k]; !ok {
			t.Errorf("no %s", k)
		}
	}

	// Two seconds later: the first SSH session sent 50 kB, the second
	// ended, and a new one started.
	r.now = r.now.Add(2 * time.Second)
	socks[4].txBytes += 50_000
	socks[5] = conn("192.168.0.222:22", "192.168.0.134:51004", 0, 9, ssh, 0, 0)
	socks[6].rxBytes += 1000
	m = byKey(conns(t, c))
	if s := m["in 192.168.0.134:22 0"]; s.Count != 2 || s.RxBps != 0 || s.TxBps != 200_000 {
		t.Errorf("ssh rate: %+v", s)
	}
	if s := m["in 192.168.0.134:8080 995"]; s.RxBps != 4000 || s.TxBps != 0 {
		t.Errorf("pihole rate: %+v", s)
	}
	if list := conns(t, c); list[0].Unit != "ssh.service" {
		t.Errorf("the busiest isn't first: %+v", list)
	}
}

func TestConnectionsCache(t *testing.T) {
	r, c := newConnRig(t)
	n := 0
	c.diag = func() ([]socket, error) { n++; return nil, nil }
	conns(t, c)
	r.now = r.now.Add(500 * time.Millisecond)
	conns(t, c)
	if n != 1 {
		t.Errorf("asked the kernel %d times in a second", n)
	}
}

func TestConnectionsDiagFails(t *testing.T) {
	_, c := newConnRig(t)
	c.diag = func() ([]socket, error) { return nil, errors.New("no netlink") }
	if list := conns(t, c); len(list) != 1 || list[0].Port != 22 {
		t.Errorf("no fallback to /proc/net: %+v", list)
	}
}
