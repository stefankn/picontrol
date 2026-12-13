package web

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// NetworkInfo is the answer of GET /api/network.
type NetworkInfo struct {
	Time       time.Time      `json:"time"`
	Interfaces []NetInterface `json:"interfaces"`
	Gateways   []Gateway      `json:"gateways"`
	DNS        []string       `json:"dns"`
}

// NetInterface is a network interface.
type NetInterface struct {
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	Physical  bool         `json:"physical"`
	State     string       `json:"state"`
	Carrier   bool         `json:"carrier"`
	SpeedMbps *int         `json:"speed_mbps"`
	Duplex    *string      `json:"duplex"`
	MTU       int          `json:"mtu"`
	MAC       *string      `json:"mac"`
	Addresses []NetAddress `json:"addresses"`
	RX        NetCounters  `json:"rx"`
	TX        NetCounters  `json:"tx"`
	WiFi      *WiFi        `json:"wifi"`
}

// NetAddress is an address of an interface.
type NetAddress struct {
	Addr      string `json:"addr"`
	PrefixLen int    `json:"prefix_len"`
	Scope     string `json:"scope"`
}

// NetCounters are an interface's totals since boot.
type NetCounters struct {
	Bytes   uint64 `json:"bytes"`
	Packets uint64 `json:"packets"`
	Errors  uint64 `json:"errors"`
	Dropped uint64 `json:"dropped"`
}

// WiFi is a Wi-Fi link's signal.
type WiFi struct {
	SignalDBm int `json:"signal_dbm"`
}

// Gateway is a default route's next hop.
type Gateway struct {
	Interface string `json:"interface"`
	Addr      string `json:"addr"`
}

func (s *Server) network(w http.ResponseWriter, r *http.Request) {
	if s.Network == nil {
		writeError(w, http.StatusNotFound, "no network information")
		return
	}
	n, err := s.Network()
	if err != nil {
		slog.Error("reading the network interfaces", "err", err)
		writeError(w, http.StatusInternalServerError, "reading the network interfaces: "+err.Error())
		return
	}
	ans := NetworkInfo{Time: time.Now(), Interfaces: []NetInterface{}, Gateways: []Gateway{}, DNS: []string{}}
	for _, ifc := range n.Interfaces {
		out := NetInterface{
			Name:      ifc.Name,
			Kind:      ifc.Kind,
			Physical:  ifc.Physical,
			State:     ifc.State,
			Carrier:   ifc.Carrier,
			Duplex:    nonEmpty(ifc.Duplex),
			MTU:       ifc.MTU,
			MAC:       nonEmpty(ifc.MAC),
			Addresses: []NetAddress{},
			RX:        NetCounters(ifc.RX),
			TX:        NetCounters(ifc.TX),
		}
		if ifc.SpeedMbps > 0 {
			out.SpeedMbps = &ifc.SpeedMbps
		}
		for _, a := range ifc.Addresses {
			out.Addresses = append(out.Addresses, NetAddress{Addr: a.Prefix.Addr().String(), PrefixLen: a.Prefix.Bits(), Scope: a.Scope})
		}
		if ifc.WiFi != nil {
			out.WiFi = &WiFi{SignalDBm: ifc.WiFi.SignalDBm}
		}
		ans.Interfaces = append(ans.Interfaces, out)
	}
	for _, g := range n.Gateways {
		ans.Gateways = append(ans.Gateways, Gateway{Interface: g.Interface, Addr: g.Addr.String()})
	}
	ans.DNS = append(ans.DNS, n.DNS...)
	writeJSON(w, http.StatusOK, ans)
}

// NetworkReader reads the interfaces, gateways and DNS servers, such as
// stats.ReadNetwork.
type NetworkReader func() (stats.Network, error)
