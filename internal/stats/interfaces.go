package stats

import (
	"bufio"
	"cmp"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The kinds of network interface.
const (
	KindEthernet = "ethernet"
	KindWiFi     = "wifi"
	KindVPN      = "vpn"    // WireGuard
	KindBridge   = "bridge" // such as docker0
	KindVeth     = "veth"   // a container's link to a bridge
	KindVirtual  = "virtual"
)

// Network is the interfaces, the default gateways and the DNS servers.
type Network struct {
	Interfaces []Interface
	Gateways   []Gateway
	// DNS are the nameservers of /etc/resolv.conf, as written there, such
	// as "192.168.0.1" or "fe80::1%eth0".
	DNS []string
}

// Interface is one network interface. The loopback is left out.
type Interface struct {
	Name string
	Kind string
	// Physical is true for a device of the Pi (eth0, wlan0), false for
	// those of the kernel's making (bridges, WireGuard, veth).
	Physical bool
	// State is the operstate: "up", "down", "dormant", "unknown" (as
	// WireGuard's), and others.
	State   string
	Carrier bool
	// SpeedMbps and Duplex ("full", "half") are only given for physical
	// links that report them: bridges and veths make up a speed.
	SpeedMbps int
	Duplex    string
	MTU       int
	MAC       string // "" when there is none, as for WireGuard
	Addresses []Address
	RX, TX    Counters
	// WiFi is the signal, from /proc/net/wireless; nil for other kinds and
	// for Wi-Fi that isn't connected.
	WiFi *WiFi
}

// Address is an address of an interface.
type Address struct {
	Prefix netip.Prefix
	// Scope is "global" (including private addresses), "link" for
	// link-local addresses, or "host".
	Scope string
}

// Counters are an interface's totals since boot, from statistics/.
type Counters struct {
	Bytes, Packets, Errors, Dropped uint64
}

// WiFi is a wireless link's signal.
type WiFi struct {
	SignalDBm int
}

// Gateway is a default route's next hop.
type Gateway struct {
	Interface string
	Addr      netip.Addr
}

// ReadNetwork reads the interfaces from root/sys/class/net and root/proc,
// and their addresses from addrs, such as InterfaceAddrs.
func ReadNetwork(root string, addrs func() (map[string][]netip.Prefix, error)) (Network, error) {
	netDir := filepath.Join(root, "sys/class/net")
	entries, err := os.ReadDir(netDir)
	if err != nil {
		return Network{}, err
	}
	byName, err := addrs()
	if err != nil {
		return Network{}, err
	}
	signals := readWireless(filepath.Join(root, "proc/net/wireless"))
	n := Network{Interfaces: []Interface{}}
	for _, e := range entries {
		ifc, ok := readInterface(filepath.Join(netDir, e.Name()))
		if !ok {
			continue
		}
		for _, p := range byName[ifc.Name] {
			ifc.Addresses = append(ifc.Addresses, Address{Prefix: p, Scope: scope(p.Addr())})
		}
		slices.SortStableFunc(ifc.Addresses, func(a, b Address) int {
			return cmp.Or(cmp.Compare(a.Prefix.Addr().BitLen(), b.Prefix.Addr().BitLen()), cmp.Compare(scopeRank(a.Scope), scopeRank(b.Scope)))
		})
		if ifc.Kind == KindWiFi {
			if dbm, ok := signals[ifc.Name]; ok {
				ifc.WiFi = &WiFi{SignalDBm: dbm}
			}
		}
		n.Interfaces = append(n.Interfaces, ifc)
	}
	slices.SortFunc(n.Interfaces, func(a, b Interface) int {
		return cmp.Or(cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), strings.Compare(a.Name, b.Name))
	})
	n.Gateways = append(readRoute(filepath.Join(root, "proc/net/route")), readIPv6Route(filepath.Join(root, "proc/net/ipv6_route"))...)
	n.DNS = readResolvConf(filepath.Join(root, "etc/resolv.conf"))
	return n, nil
}

// InterfaceAddrs returns each interface's addresses, from the kernel.
func InterfaceAddrs() (map[string][]netip.Prefix, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	m := map[string][]netip.Prefix{}
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok {
				continue
			}
			bits, _ := ipnet.Mask.Size()
			m[ifc.Name] = append(m[ifc.Name], netip.PrefixFrom(addr.Unmap(), bits))
		}
	}
	return m, nil
}

// readInterface reads /sys/class/net/<name>. ok is false for the loopback
// and for an interface gone since the directory was listed.
func readInterface(dir string) (Interface, bool) {
	name := filepath.Base(dir)
	read := func(f string) string {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		return strings.TrimSpace(string(b))
	}
	num := func(f string) int {
		n, _ := strconv.Atoi(read(f))
		return n
	}
	kind, physical, ok := classify(dir)
	if !ok {
		return Interface{}, false
	}
	ifc := Interface{
		Name:     name,
		Kind:     kind,
		Physical: physical,
		State:    read("operstate"),
		Carrier:  read("carrier") == "1",
		MTU:      num("mtu"),
		MAC:      read("address"),
	}
	if physical {
		if s := num("speed"); s > 0 {
			ifc.SpeedMbps = s
		}
		if d := read("duplex"); d == "full" || d == "half" {
			ifc.Duplex = d
		}
	}
	stat := func(f string) uint64 {
		n, _ := strconv.ParseUint(read("statistics/"+f), 10, 64)
		return n
	}
	ifc.RX = Counters{stat("rx_bytes"), stat("rx_packets"), stat("rx_errors"), stat("rx_dropped")}
	ifc.TX = Counters{stat("tx_bytes"), stat("tx_packets"), stat("tx_errors"), stat("tx_dropped")}
	return ifc, true
}

// classify tells an interface's kind and whether it is one of the Pi's own
// devices. ok is false for the loopback and for an interface that is gone.
func classify(dir string) (kind string, physical, ok bool) {
	typ, err := os.ReadFile(filepath.Join(dir, "type"))
	if t := strings.TrimSpace(string(typ)); err != nil || t == "772" { // ARPHRD_LOOPBACK
		return "", false, false
	}
	// /sys/class/net/eth0 links to the device, under /devices/platform/...
	// for the Pi's own; the kernel's are under /devices/virtual/net.
	target, err := os.Readlink(dir)
	physical = err == nil && !strings.Contains(target, "/devices/virtual/")
	name := filepath.Base(dir)
	return kindOf(name, physical, readUevent(filepath.Join(dir, "uevent"))["DEVTYPE"]), physical, true
}

// kindOf tells the kind from the uevent's DEVTYPE: "wlan", "bridge",
// "wireguard"; Ethernet devices and veths have none.
func kindOf(name string, physical bool, devtype string) string {
	switch {
	case devtype == "wlan":
		return KindWiFi
	case devtype == "bridge":
		return KindBridge
	case devtype == "wireguard":
		return KindVPN
	case physical && devtype == "":
		return KindEthernet
	case !physical && strings.HasPrefix(name, "veth"):
		return KindVeth
	}
	return KindVirtual
}

func kindRank(kind string) int {
	return slices.Index([]string{KindEthernet, KindWiFi, KindVPN, KindBridge, KindVirtual, KindVeth}, kind)
}

func scope(a netip.Addr) string {
	switch {
	case a.IsLoopback():
		return "host"
	case a.IsLinkLocalUnicast():
		return "link"
	}
	return "global"
}

func scopeRank(s string) int { return slices.Index([]string{"global", "link", "host"}, s) }

func readUevent(path string) map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for line := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			m[k] = v
		}
	}
	return m
}

// readWireless reads the signal level in dBm of each connected Wi-Fi
// interface from /proc/net/wireless:
//
//	wlan0: 0000   70.  -40.  -256        0      0      0      0      0        0
func readWireless(path string) map[string]int {
	m := map[string]int{}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		fl := strings.Fields(rest)
		if !ok || len(fl) < 3 || strings.Contains(name, "|") {
			continue
		}
		if dbm, err := strconv.ParseFloat(strings.TrimSuffix(fl[2], "."), 64); err == nil {
			m[strings.TrimSpace(name)] = int(dbm)
		}
	}
	return m
}

const rtfGateway = 0x2

// readRoute reads the IPv4 default routes of /proc/net/route.
func readRoute(path string) []Gateway {
	var gws []Gateway
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Scan() // the header
	for sc.Scan() {
		// Iface Destination Gateway Flags RefCnt Use Metric Mask ...
		fl := strings.Fields(sc.Text())
		if len(fl) < 8 || fl[1] != "00000000" || fl[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fl[3], 16, 32)
		if err != nil || flags&rtfGateway == 0 {
			continue
		}
		if addr, err := parseHexAddr(fl[2]); err == nil {
			gws = append(gws, Gateway{Interface: fl[0], Addr: addr})
		}
	}
	return gws
}

// readIPv6Route reads the IPv6 default routes of /proc/net/ipv6_route.
// Its addresses are plain hex, in network order. The kernel's reject
// routes on lo have no gateway flag.
func readIPv6Route(path string) []Gateway {
	var gws []Gateway
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// dest plen src plen nexthop metric refcnt use flags iface
		fl := strings.Fields(sc.Text())
		if len(fl) < 10 || fl[0] != strings.Repeat("0", 32) || fl[1] != "00" {
			continue
		}
		flags, err := strconv.ParseUint(fl[8], 16, 32)
		if err != nil || flags&rtfGateway == 0 {
			continue
		}
		b, err := hex.DecodeString(fl[4])
		if err != nil || len(b) != 16 {
			continue
		}
		addr := netip.AddrFrom16([16]byte(b))
		if addr.IsLinkLocalUnicast() {
			addr = addr.WithZone(fl[9])
		}
		gws = append(gws, Gateway{Interface: fl[9], Addr: addr})
	}
	return gws
}

// readResolvConf returns the nameserver lines of resolv.conf.
func readResolvConf(path string) []string {
	dns := []string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return dns
	}
	for line := range strings.Lines(string(b)) {
		fl := strings.Fields(line)
		if len(fl) >= 2 && fl[0] == "nameserver" {
			dns = append(dns, fl[1])
		}
	}
	return dns
}
