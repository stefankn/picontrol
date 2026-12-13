package web

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stefankn/picontrol/internal/stats"
)

func TestConnectionsRoute(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("GET", "/api/connections", ""); code != 404 {
		t.Errorf("without a lister: %d %s; want 404", code, body)
	}

	r.srv.Connections = func() ([]stats.Connection, error) {
		return []stats.Connection{
			{Direction: stats.DirIn, Remote: "192.168.0.134", Port: 22, Count: 2, User: "root", Unit: "ssh.service", Processes: []string{"sshd"},
				Match: stats.MatchExact, RxBytes: 1500, TxBytes: 74000, Bytes: true, RxBps: 0.4, TxBps: 200000},
			{Direction: stats.DirOut, Remote: "fd00::5", Port: 443, Count: 1, UID: 65499, Match: stats.MatchNone, RxBps: math.NaN(), TxBps: math.NaN()},
		}, nil
	}
	code, body := r.do("GET", "/api/connections", "")
	var got ConnectionList
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET: %d %s", code, body)
	}
	if len(got.Connections) != 2 {
		t.Fatalf("%d connections; want 2", len(got.Connections))
	}
	ssh, out := got.Connections[0], got.Connections[1]
	if ssh.Direction != "in" || ssh.Count != 2 || *ssh.Unit != "ssh.service" || *ssh.TxBytes != 74000 || *ssh.RxBps != 0 || *ssh.TxBps != 200000 {
		t.Errorf("ssh: %+v", ssh)
	}
	if out.RxBytes != nil || out.RxBps != nil || out.User != nil || out.Processes == nil {
		t.Errorf("out: %+v", out)
	}

	r.srv.Connections = func() ([]stats.Connection, error) { return nil, errors.New("no /proc/net") }
	if code, body := r.do("GET", "/api/connections", ""); code != 500 || !strings.Contains(body, "no /proc/net") {
		t.Errorf("failing lister: %d %s; want 500", code, body)
	}
}
