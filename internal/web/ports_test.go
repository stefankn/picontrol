package web

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stefankn/picontrol/internal/stats"
)

func TestPortsRoute(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("GET", "/api/ports", ""); code != 404 {
		t.Errorf("without a lister: %d %s; want 404", code, body)
	}

	r.srv.Ports = func() ([]stats.Port, error) {
		return []stats.Port{
			{Protocol: "tcp", Port: 22, Addresses: []string{"0.0.0.0", "::"}, User: "root", Unit: "ssh.service", Processes: []string{"sshd"}, Match: stats.MatchExact},
			{Protocol: "tcp", Port: 8081, Addresses: []string{"::"}, DualStack: true, UID: 986, Container: "0123456789ab", Match: stats.MatchLikely},
			{Protocol: "udp", Port: 546, Addresses: []string{"fe80::a632:78de:69e6:c677"}, User: "root", Match: stats.MatchNone},
		}, nil
	}
	code, body := r.do("GET", "/api/ports", "")
	var got PortList
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET: %d %s", code, body)
	}
	if len(got.Ports) != 3 {
		t.Fatalf("%d ports; want 3", len(got.Ports))
	}
	ssh, web, dhcp := got.Ports[0], got.Ports[1], got.Ports[2]
	if *ssh.User != "root" || *ssh.Unit != "ssh.service" || ssh.Container != nil || ssh.Match != "exact" || len(ssh.Addresses) != 2 {
		t.Errorf("ssh: %+v", ssh)
	}
	if web.User != nil || web.Unit != nil || *web.Container != "0123456789ab" || !web.DualStack {
		t.Errorf("8081: %+v", web)
	}
	if dhcp.Processes == nil || dhcp.Match != "none" {
		t.Errorf("546: %+v", dhcp)
	}
	if !strings.Contains(body, `"processes":[]`) {
		t.Errorf("no processes isn't []: %s", body)
	}

	r.srv.Ports = func() ([]stats.Port, error) { return nil, errors.New("no /proc/net") }
	if code, body := r.do("GET", "/api/ports", ""); code != 500 || !strings.Contains(body, "no /proc/net") {
		t.Errorf("failing lister: %d %s; want 500", code, body)
	}
}
