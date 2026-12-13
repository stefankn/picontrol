package web

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stefankn/picontrol/internal/stats"
)

func TestNetworkRoute(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("GET", "/api/network", ""); code != 404 {
		t.Errorf("without a reader: %d %s; want 404", code, body)
	}

	pfx := netip.MustParsePrefix
	r.srv.Network = func() (stats.Network, error) {
		return stats.Network{
			Interfaces: []stats.Interface{
				{Name: "eth0", Kind: stats.KindEthernet, Physical: true, State: "up", Carrier: true, SpeedMbps: 1000, Duplex: "full", MTU: 1500,
					MAC: "2c:cf:67:e2:b2:5e", Addresses: []stats.Address{{Prefix: pfx("192.168.0.222/24"), Scope: "global"}, {Prefix: pfx("fe80::1/64"), Scope: "link"}},
					RX: stats.Counters{Bytes: 1 << 40, Packets: 10}, TX: stats.Counters{Bytes: 5, Errors: 1}},
				{Name: "wlan0", Kind: stats.KindWiFi, Physical: true, State: "up", Carrier: true, MTU: 1500, MAC: "2c:cf:67:e2:b2:5f", WiFi: &stats.WiFi{SignalDBm: -52}},
				{Name: "wg0", Kind: stats.KindVPN, State: "unknown", Carrier: true, MTU: 1420},
			},
			Gateways: []stats.Gateway{{Interface: "eth0", Addr: netip.MustParseAddr("fe80::1%eth0")}},
		}, nil
	}
	code, body := r.do("GET", "/api/network", "")
	var got NetworkInfo
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET: %d %s", code, body)
	}
	if len(got.Interfaces) != 3 {
		t.Fatalf("%d interfaces; want 3", len(got.Interfaces))
	}
	eth, wlan, wg := got.Interfaces[0], got.Interfaces[1], got.Interfaces[2]
	if *eth.SpeedMbps != 1000 || *eth.Duplex != "full" || eth.RX.Bytes != 1<<40 || eth.TX.Errors != 1 || eth.WiFi != nil ||
		len(eth.Addresses) != 2 || eth.Addresses[1] != (NetAddress{"fe80::1", 64, "link"}) {
		t.Errorf("eth0: %+v", eth)
	}
	if wlan.SpeedMbps != nil || wlan.WiFi.SignalDBm != -52 {
		t.Errorf("wlan0: %+v", wlan)
	}
	if wg.MAC != nil || wg.Duplex != nil || wg.Addresses == nil {
		t.Errorf("wg0: %+v", wg)
	}
	if len(got.Gateways) != 1 || got.Gateways[0].Addr != "fe80::1%eth0" || got.DNS == nil {
		t.Errorf("gateways %+v, DNS %v", got.Gateways, got.DNS)
	}
	if !strings.Contains(body, `"dns":[]`) {
		t.Errorf("no DNS isn't []: %s", body)
	}

	r.srv.Network = func() (stats.Network, error) { return stats.Network{}, errors.New("no sysfs") }
	if code, body := r.do("GET", "/api/network", ""); code != 500 || !strings.Contains(body, "no sysfs") {
		t.Errorf("failing reader: %d %s; want 500", code, body)
	}
}
