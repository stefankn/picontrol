package stats

import (
	"net"
	"slices"
	"strings"
)

// IP is one IPv4 address of a wired or wireless interface.
type IP struct {
	Interface string
	Addr      string
	WiFi      bool
}

// IPs returns the IPv4 addresses of the LAN (eth*, en*) and Wi-Fi (wlan*,
// wl*) interfaces, LAN first, then by interface name.
func IPs() ([]IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []IP
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		out = append(out, ipsOf(ifc.Name, addrs)...)
	}
	sortIPs(out)
	return out, nil
}

// ipsOf keeps the IPv4 addresses of an interface picontrol shows.
func ipsOf(name string, addrs []net.Addr) []IP {
	wifi := strings.HasPrefix(name, "wl")
	if !wifi && !strings.HasPrefix(name, "eth") && !strings.HasPrefix(name, "en") {
		return nil
	}
	var out []IP
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if v4 := ipnet.IP.To4(); v4 != nil {
			out = append(out, IP{Interface: name, Addr: v4.String(), WiFi: wifi})
		}
	}
	return out
}

func sortIPs(ips []IP) {
	slices.SortStableFunc(ips, func(a, b IP) int {
		if a.WiFi != b.WiFi {
			if a.WiFi {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Interface, b.Interface)
	})
}
