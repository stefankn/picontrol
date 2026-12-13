package stats

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// The lines of /proc/net/tcp from the tested Pi, with the header.
const piTCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:0277 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3993853 1 000000007dcd4b30 100 0 0 10 0
   1: 0100007F:14D7 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 8421 1 00000000b996139b 100 0 0 10 5
   2: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000   995        0 5108907 1 00000000221f9e63 100 0 0 10 0
   5: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 7578 1 00000000873d013f 100 0 0 10 0
   6: 00000000:0035 00000000:0000 0A 00000000:00000000 00:00000000 00000000   995        0 5106353 1 000000007fe8b516 100 0 0 10 5
   8: DE00A8C0:0016 8600A8C0:DBA4 01 00000000:00000000 02:00092584 00000000     0        0 5075201 2 00000000cc692a6c 20 4 31 17 17
  11: DE00A8C0:BCF8 FA00A8C0:63B0 06 00000000:00000000 03:00000281 00000000     0        0 0 3 00000000965d52e1
`

const piTCP6 = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 7580 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000001000000:0277 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3993852 1 0000000000000000 100 0 0 10 0
`

const piUDP = `   sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  538: 0100007F:14D7 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 8420 2 00000000b5d994e1 0
  556: 00000000:14E9 00000000:0000 07 00000000:00000000 00:00000000 00000000   104        0 1460 2 00000000d0ec8688 0
  560: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000   995        0 5106352 2 0000000000000000 0
  570: DE00A8C0:9C40 08080808:0035 01 00000000:00000000 00:00000000 00000000  1000        0 9999 2 0000000000000000 0
`

const piUDP6 = `   sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  601: 00000000000000000000000000000000:0035 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000   995        0 5106354 2 0000000000000000 0
`

func TestParseHexAddrPort(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"0100007F:0277", "127.0.0.1:631"},
		{"DE00A8C0:0016", "192.168.0.222:22"},
		{"00000000:1F90", "0.0.0.0:8080"},
		{"00000000000000000000000001000000:0277", "[::1]:631"},
		{"000080FE00000000DE7832A677C6E669:0222", "[fe80::a632:78de:69e6:c677]:546"},
	} {
		addr, port, err := parseHexAddrPort(tc.in)
		if got := netip.AddrPortFrom(addr, port).String(); err != nil || got != tc.want {
			t.Errorf("parseHexAddrPort(%q) = %s, %v; want %s", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "0100007F", "0100007:0277", "0100007F:XYZ"} {
		if _, _, err := parseHexAddrPort(bad); err == nil {
			t.Errorf("parseHexAddrPort(%q): no error", bad)
		}
	}
}

// portRig is a fake root with processes, cgroup directories and
// /proc/net, and a clock.
type portRig struct {
	t    *testing.T
	root string
	now  time.Time
	p    *Ports
}

func newPortRig(t *testing.T) *portRig {
	r := &portRig{t: t, root: t.TempDir(), now: time.Unix(1_700_000_000, 0)}
	r.p = NewPorts(r.root)
	r.p.now = func() time.Time { return r.now }
	r.p.users.lookup = func(uid int) (string, error) {
		if name, ok := map[int]string{0: "root", 104: "avahi", 995: "pihole"}[uid]; ok {
			return name, nil
		}
		return "", errors.New("unknown user")
	}
	write(t, r.root, "proc/net/tcp", piTCP)
	write(t, r.root, "proc/net/tcp6", piTCP6)
	write(t, r.root, "proc/net/udp", piUDP)
	write(t, r.root, "proc/net/udp6", piUDP6)
	r.proc(1, "systemd", 0, "/init.scope")
	r.proc(2, "kthreadd", 0, "/")
	r.proc(10, "sshd", 0, "/system.slice/ssh.service")
	r.proc(11, "sshd-session", 0, "/user.slice/user-1000.slice/session-3.scope")
	r.proc(20, "unbound", 0, "/system.slice/unbound.service")
	r.proc(30, "avahi-daemon", 104, "/system.slice/avahi-daemon.service")
	r.proc(40, "pihole-FTL", 995, "/system.slice/pihole-FTL.service")
	r.proc(41, "civetweb-worker", 995, "/system.slice/pihole-FTL.service")
	return r
}

// proc writes a process and makes its cgroup's directory.
func (r *portRig) proc(pid int, comm string, uid int, cgroup string) {
	dir := fmt.Sprintf("proc/%d/", pid)
	write(r.t, r.root, dir+"status", fmt.Sprintf("Name:\t%s\nUid:\t%d\t%d\t%d\t%d\n", comm, uid, uid, uid, uid))
	write(r.t, r.root, dir+"comm", comm+"\n")
	write(r.t, r.root, dir+"cmdline", comm+"\x00")
	write(r.t, r.root, dir+"cgroup", "0::"+cgroup+"\n")
	if err := os.MkdirAll(filepath.Join(r.root, "sys/fs/cgroup", cgroup), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// cgroupID is the inode of a cgroup's directory, as the kernel's ID.
func (r *portRig) cgroupID(cgroup string) uint64 {
	fi, err := os.Stat(filepath.Join(r.root, "sys/fs/cgroup", cgroup))
	if err != nil {
		r.t.Fatal(err)
	}
	return uint64(fi.Sys().(*syscall.Stat_t).Ino)
}

func (r *portRig) list() map[string]Port {
	r.t.Helper()
	list, err := r.p.List()
	if err != nil {
		r.t.Fatal(err)
	}
	m := map[string]Port{}
	for _, p := range list {
		k := fmt.Sprintf("%s/%d/%d", p.Protocol, p.Port, p.UID)
		if _, dup := m[k]; dup {
			r.t.Errorf("%s twice: %+v", k, list)
		}
		m[k] = p
	}
	return m
}

func check(t *testing.T, got map[string]Port, key string, want Port) {
	t.Helper()
	g, ok := got[key]
	if !ok {
		t.Errorf("%s isn't listed", key)
		return
	}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("%s = %+v\nwant %+v", key, g, want)
	}
}

// Without sock_diag, everything comes from /proc/net and the owners are
// inferred.
func TestPortsFromProc(t *testing.T) {
	r := newPortRig(t)
	got := r.list()
	if len(got) != 8 {
		t.Errorf("%d ports; want 8: %v", len(got), got)
	}
	check(t, got, "tcp/22/0", Port{Protocol: "tcp", Port: 22, Addresses: []string{"0.0.0.0", "::"}, UID: 0, User: "root", Match: MatchNone})
	check(t, got, "tcp/631/0", Port{Protocol: "tcp", Port: 631, Addresses: []string{"127.0.0.1", "::1"}, UID: 0, User: "root", Match: MatchNone})
	pihole := []string{"civetweb-worker", "pihole-FTL"}
	check(t, got, "tcp/8080/995", Port{Protocol: "tcp", Port: 8080, Addresses: []string{"0.0.0.0"}, UID: 995, User: "pihole", Unit: "pihole-FTL.service", Processes: pihole, Match: MatchLikely})
	check(t, got, "udp/53/995", Port{Protocol: "udp", Port: 53, Addresses: []string{"0.0.0.0", "::"}, UID: 995, User: "pihole", Unit: "pihole-FTL.service", Processes: pihole, Match: MatchLikely})
	check(t, got, "udp/5353/104", Port{Protocol: "udp", Port: 5353, Addresses: []string{"0.0.0.0"}, UID: 104, User: "avahi", Unit: "avahi-daemon.service", Processes: []string{"avahi-daemon"}, Match: MatchLikely})
	check(t, got, "udp/5335/0", Port{Protocol: "udp", Port: 5335, Addresses: []string{"127.0.0.1"}, UID: 0, User: "root", Match: MatchNone})
	if _, ok := got["udp/40000/1000"]; ok {
		t.Error("a connected UDP socket is listed")
	}
	for k := range got {
		if k == "tcp/48376/0" || k == "tcp/22/0" && len(got[k].Addresses) != 2 {
			t.Errorf("a TCP connection is listed: %+v", got[k])
		}
	}
}

// With sock_diag, TCP sockets come with their cgroups.
func TestPortsFromDiag(t *testing.T) {
	r := newPortRig(t)
	r.proc(50, "nginx", 33, "/system.slice/docker-0123456789abcdef0123456789abcdef.scope")
	calls := 0
	r.p.diag = func() ([]socket, error) {
		calls++
		any4, any6 := netip.IPv4Unspecified(), netip.IPv6Unspecified()
		return []socket{
			{proto: "tcp", addr: any4, port: 22, inode: 7578, cgroupID: r.cgroupID("/system.slice/ssh.service")},
			{proto: "tcp", addr: any6, port: 22, inode: 7580, cgroupID: r.cgroupID("/system.slice/ssh.service")},
			{proto: "tcp", addr: netip.MustParseAddr("127.0.0.1"), port: 5335, inode: 8421, cgroupID: r.cgroupID("/system.slice/unbound.service")},
			{proto: "tcp", addr: any6, port: 8081, uid: 995, dualStack: true, cgroupID: r.cgroupID("/system.slice/pihole-FTL.service")},
			{proto: "tcp", addr: any4, port: 8000, uid: 0, cgroupID: r.cgroupID("/system.slice/docker-0123456789abcdef0123456789abcdef.scope")},
			// A cgroup no process is in any more.
			{proto: "tcp", addr: any4, port: 9000, uid: 104, cgroupID: 1},
		}, nil
	}
	got := r.list()
	check(t, got, "tcp/22/0", Port{Protocol: "tcp", Port: 22, Addresses: []string{"0.0.0.0", "::"}, UID: 0, User: "root", Unit: "ssh.service", Processes: []string{"sshd"}, Match: MatchExact})
	check(t, got, "tcp/8081/995", Port{Protocol: "tcp", Port: 8081, Addresses: []string{"::"}, DualStack: true, UID: 995, User: "pihole", Unit: "pihole-FTL.service", Processes: []string{"civetweb-worker", "pihole-FTL"}, Match: MatchExact})
	// Root has no process in the container: all its processes are named.
	check(t, got, "tcp/8000/0", Port{Protocol: "tcp", Port: 8000, Addresses: []string{"0.0.0.0"}, UID: 0, User: "root", Container: "0123456789ab", Processes: []string{"nginx"}, Match: MatchExact})
	check(t, got, "tcp/9000/104", Port{Protocol: "tcp", Port: 9000, Addresses: []string{"0.0.0.0"}, UID: 104, User: "avahi", Unit: "avahi-daemon.service", Processes: []string{"avahi-daemon"}, Match: MatchLikely})
	// The UDP socket of unbound's TCP port and UID.
	check(t, got, "udp/5335/0", Port{Protocol: "udp", Port: 5335, Addresses: []string{"127.0.0.1"}, UID: 0, User: "root", Unit: "unbound.service", Processes: []string{"unbound"}, Match: MatchLikely})
	if _, ok := got["tcp/631/0"]; ok {
		t.Error("/proc/net/tcp is read although sock_diag works")
	}

	// A second list within a second is the first again.
	r.list()
	if calls != 1 {
		t.Errorf("sock_diag asked %d times in a second; want 1", calls)
	}
	r.now = r.now.Add(time.Second)
	r.list()
	if calls != 2 {
		t.Errorf("sock_diag asked %d times; want 2", calls)
	}
}

func TestPortsDiagFails(t *testing.T) {
	r := newPortRig(t)
	r.p.diag = func() ([]socket, error) { return nil, errors.New("no netlink") }
	got := r.list()
	check(t, got, "tcp/631/0", Port{Protocol: "tcp", Port: 631, Addresses: []string{"127.0.0.1", "::1"}, UID: 0, User: "root", Match: MatchNone})
	if !r.p.diagWarn {
		t.Error("no warning")
	}
}

func TestPortsNoProcNet(t *testing.T) {
	r := newPortRig(t)
	for _, f := range []string{"tcp6", "udp6"} {
		if err := os.Remove(filepath.Join(r.root, "proc/net", f)); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.list(); len(got) != 8 || len(got["tcp/22/0"].Addresses) != 1 {
		t.Errorf("without IPv6: %v; want 8 ports, IPv4 only", got)
	}
	r.now = r.now.Add(time.Second)
	if err := os.Remove(filepath.Join(r.root, "proc/net/tcp")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.List(); err != nil {
		t.Errorf("without /proc/net/tcp: %v", err)
	}
}

// diagMsg builds one SOCK_DIAG_BY_FAMILY message, as the kernel sends it.
func diagMsg(seq uint32, family uint8, addr []byte, port uint16, uid, inode uint32, cgroup uint64, v6only int) []byte {
	ne := binary.NativeEndian
	body := make([]byte, inetDiagMsgLen)
	body[0], body[1] = family, tcpListen
	binary.BigEndian.PutUint16(body[4:], port)
	copy(body[8:], addr)
	ne.PutUint32(body[64:], uid)
	ne.PutUint32(body[68:], inode)
	// INET_DIAG_PAD before the u64, as nla_put_u64_64bit adds one.
	body = append(body, 4, 0, 14, 0)
	attr := make([]byte, 12)
	ne.PutUint16(attr, 12)
	ne.PutUint16(attr[2:], inetDiagCgroupID)
	ne.PutUint64(attr[4:], cgroup)
	body = append(body, attr...)
	if v6only >= 0 {
		// A u8: 5 bytes, padded to 8.
		a := []byte{5, 0, 0, 0, byte(v6only), 0, 0, 0}
		ne.PutUint16(a[2:], inetDiagSkV6Only)
		body = append(body, a...)
	}
	return nlmsg(seq, sockDiagByFamily, body)
}

func nlmsg(seq uint32, typ uint16, body []byte) []byte {
	ne := binary.NativeEndian
	b := make([]byte, nlmsgHdrLen, nlmsgHdrLen+len(body))
	ne.PutUint32(b, uint32(nlmsgHdrLen+len(body)))
	ne.PutUint16(b[4:], typ)
	ne.PutUint16(b[6:], 2) // NLM_F_MULTI
	ne.PutUint32(b[8:], seq)
	return append(b, body...)
}

func TestParseDiag(t *testing.T) {
	req := diagRequest(10, 1<<10|1<<1, 1<<1, 7)
	ne := binary.NativeEndian
	if len(req) != 72 || ne.Uint32(req) != 72 || ne.Uint16(req[4:]) != 20 || ne.Uint16(req[6:]) != 0x301 || ne.Uint32(req[8:]) != 7 ||
		req[16] != 10 || req[17] != 6 || req[18] != 2 || ne.Uint32(req[20:]) != 1<<10|1<<1 {
		t.Errorf("request % x", req)
	}

	var dgram []byte
	dgram = append(dgram, diagMsg(7, 2, []byte{127, 0, 0, 1}, 631, 0, 3993853, 2486, -1)...)
	dgram = append(dgram, diagMsg(6, 2, []byte{10, 0, 0, 1}, 1, 0, 1, 1, -1)...) // an older request's
	dgram = append(dgram, diagMsg(7, 10, make([]byte, 16), 8081, 986, 3241158, 3000, 0)...)
	dgram = append(dgram, diagMsg(7, 10, netip.IPv6Loopback().AsSlice(), 631, 0, 3993852, 2486, 1)...)
	socks, done, err := parseDiag(dgram, 7)
	if err != nil || done {
		t.Fatalf("parseDiag: done %v, %v", done, err)
	}
	want := []socket{
		{proto: "tcp", state: tcpListen, addr: netip.MustParseAddr("127.0.0.1"), port: 631, remote: netip.AddrPortFrom(netip.IPv4Unspecified(), 0), uid: 0, inode: 3993853, cgroupID: 2486},
		{proto: "tcp", state: tcpListen, addr: netip.IPv6Unspecified(), port: 8081, remote: netip.AddrPortFrom(netip.IPv6Unspecified(), 0), uid: 986, inode: 3241158, cgroupID: 3000, dualStack: true},
		{proto: "tcp", state: tcpListen, addr: netip.IPv6Loopback(), port: 631, remote: netip.AddrPortFrom(netip.IPv6Unspecified(), 0), uid: 0, inode: 3993852, cgroupID: 2486},
	}
	if !reflect.DeepEqual(socks, want) {
		t.Errorf("parseDiag = %+v\nwant %+v", socks, want)
	}

	if socks, done, err := parseDiag(nlmsg(7, nlmDone, []byte{0, 0, 0, 0}), 7); len(socks) != 0 || !done || err != nil {
		t.Errorf("NLMSG_DONE: %v, done %v, %v", socks, done, err)
	}
	errMsg := make([]byte, 4)
	eacces := -int32(syscall.EACCES)
	ne.PutUint32(errMsg, uint32(eacces))
	if _, _, err := parseDiag(nlmsg(7, nlmError, errMsg), 7); !errors.Is(err, syscall.EACCES) {
		t.Errorf("NLMSG_ERROR: %v; want EACCES", err)
	}
	if _, _, err := parseDiag([]byte{200, 0, 0, 0, 20, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0}, 7); err == nil {
		t.Error("a message longer than the datagram: no error")
	}
	if _, _, err := parseDiag(nlmsg(7, sockDiagByFamily, make([]byte, 20)), 7); err == nil {
		t.Error("a short socket: no error")
	}
}

// connMsg builds the message of an established connection with a tcp_info
// of infoLen bytes.
func connMsg(local, remote netip.AddrPort, inode uint32, cgroup uint64, infoLen int, rx, tx uint64) []byte {
	ne := binary.NativeEndian
	body := make([]byte, inetDiagMsgLen)
	body[0], body[1] = 2, tcpEstablished
	binary.BigEndian.PutUint16(body[4:], local.Port())
	binary.BigEndian.PutUint16(body[6:], remote.Port())
	copy(body[8:], local.Addr().AsSlice())
	copy(body[24:], remote.Addr().AsSlice())
	ne.PutUint32(body[64:], 0)
	ne.PutUint32(body[68:], inode)
	info := make([]byte, 4+infoLen)
	ne.PutUint16(info, uint16(len(info)))
	ne.PutUint16(info[2:], inetDiagInfo)
	if infoLen >= tcpInfoMinLen {
		ne.PutUint64(info[4+tcpInfoBytesAcked:], tx)
		ne.PutUint64(info[4+tcpInfoBytesReceived:], rx)
	}
	body = append(body, info[:align4(len(info))]...)
	attr := make([]byte, 12)
	ne.PutUint16(attr, 12)
	ne.PutUint16(attr[2:], inetDiagCgroupID)
	ne.PutUint64(attr[4:], cgroup)
	body = append(body, attr...)
	return nlmsg(1, sockDiagByFamily, body)
}

func TestParseDiagConnection(t *testing.T) {
	local := netip.MustParseAddrPort("192.168.0.222:22")
	remote := netip.MustParseAddrPort("192.168.0.134:51234")
	// The Pi's kernel sends 248 bytes of tcp_info; a 4.1 kernel 104.
	socks, _, err := parseDiag(append(connMsg(local, remote, 41, 2486, 248, 5000, 70000), connMsg(local, remote, 42, 2486, 104, 1, 2)...), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []socket{
		{proto: "tcp", state: tcpEstablished, addr: local.Addr(), port: 22, remote: remote, inode: 41, cgroupID: 2486, rxBytes: 5000, txBytes: 70000, haveBytes: true},
		{proto: "tcp", state: tcpEstablished, addr: local.Addr(), port: 22, remote: remote, inode: 42, cgroupID: 2486},
	}
	if !reflect.DeepEqual(socks, want) {
		t.Errorf("parseDiag = %+v\nwant %+v", socks, want)
	}
}
