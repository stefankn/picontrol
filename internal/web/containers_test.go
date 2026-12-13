package web

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// fakeDocker is a DockerInfo with set answers.
type fakeDocker struct {
	access           string
	names, published map[string]string
}

func (f fakeDocker) Access() string               { return f.access }
func (f fakeDocker) Names() map[string]string     { return f.names }
func (f fakeDocker) Published() map[string]string { return f.published }

func ptrTo[T any](v T) *T { return &v }

func TestContainersRoute(t *testing.T) {
	r := newRig(t)
	get := func() ContainerList {
		t.Helper()
		code, body := r.do("GET", "/api/containers", "")
		var got ContainerList
		if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatalf("GET: %d %s", code, body)
		}
		return got
	}
	if got := get(); got.Access != stats.DockerAbsent || got.Containers == nil || len(got.Containers) != 0 {
		t.Errorf("without Docker: %+v", got)
	}
	if code, body := r.do("GET", "/api/info", ""); code != 200 || !strings.Contains(body, `"docker":"absent"`) {
		t.Errorf("info without Docker: %d %s", code, body)
	}

	listed := false
	r.srv.Containers = func() ([]stats.Container, error) {
		listed = true
		return []stats.Container{
			{
				ID: "c1a90ef004c461ee", Name: "booklore", Image: "booklore/booklore:latest", Project: "booklore", Service: "booklore",
				State: "running", Health: "healthy", RestartCount: 2, RestartPolicy: "unless-stopped",
				Created: time.Unix(1_699_000_000, 0), Started: time.Unix(1_700_000_000, 0), NetworkMode: "booklore_default",
				Ports:    []stats.ContainerPort{{Protocol: "tcp", IP: "0.0.0.0", Private: 6060, Public: 6060}, {Protocol: "tcp", Private: 8080}},
				Networks: []stats.ContainerNetwork{{Name: "booklore_default", IPv4: "172.18.0.3"}},
				Stats: &stats.ContainerStats{
					CPUPercent: ptrTo(3.456), Memory: ptrTo[uint64](1 << 28), MemPercent: ptrTo(3.125), PIDs: ptrTo(26),
					ReadBytes: ptrTo[uint64](59893248), WriteBytes: ptrTo[uint64](66048), ReadBps: ptrTo(1000.4), WriteBps: ptrTo(0.0),
					RxBytes: ptrTo[uint64](1098724), TxBytes: ptrTo[uint64](1879996), RxBps: ptrTo(16000.0), TxBps: ptrTo(8000.0),
				},
			},
			{ID: "0123456789abcdef", Name: "backup", Image: "alpine", State: "exited", ExitCode: 1, RestartPolicy: "no", Created: time.Unix(1_698_000_000, 0)},
		}, nil
	}

	r.srv.Docker = fakeDocker{access: stats.DockerDenied}
	if got := get(); got.Access != stats.DockerDenied || len(got.Containers) != 0 || listed {
		t.Errorf("denied: %+v, listed %v", got, listed)
	}
	if _, body := r.do("GET", "/api/info", ""); !strings.Contains(body, `"docker":"denied"`) {
		t.Errorf("info when denied: %s", body)
	}

	r.srv.Docker = fakeDocker{access: stats.DockerOK}
	got := get()
	if got.Access != stats.DockerOK || len(got.Containers) != 2 {
		t.Fatalf("ok: %+v", got)
	}
	book, old := got.Containers[0], got.Containers[1]
	if *book.Project != "booklore" || *book.Health != "healthy" || book.Started == nil || book.Finished != nil ||
		*book.Stats.CPUPercent != 3.5 || *book.Stats.ReadBps != 1000 || book.Stats.MemoryLimit != nil {
		t.Errorf("booklore: %+v %+v", book, *book.Stats)
	}
	if p := book.Ports; *p[0].Public != 6060 || *p[0].IP != "0.0.0.0" || p[1].Public != nil || p[1].IP != nil {
		t.Errorf("ports: %+v", p)
	}
	if old.Stats != nil || old.Project != nil || old.Health != nil || old.Started != nil || old.ExitCode != 1 {
		t.Errorf("backup: %+v", old)
	}

	r.srv.Containers = func() ([]stats.Container, error) { return nil, errors.New("docker went away") }
	if code, body := r.do("GET", "/api/containers", ""); code != 500 || !strings.Contains(body, "docker went away") {
		t.Errorf("failing lister: %d %s; want 500", code, body)
	}
}

func TestContainerNames(t *testing.T) {
	r := newRig(t)
	r.srv.Processes = func() ([]stats.Process, error) {
		return []stats.Process{{PID: 600, Name: "mariadbd", Container: "c01147f1685f"}, {PID: 1, Name: "systemd", Unit: "init.scope"}}, nil
	}
	r.srv.Ports = func() ([]stats.Port, error) {
		return []stats.Port{
			{Protocol: "tcp", Port: 6060, Addresses: []string{"0.0.0.0"}, Unit: "docker.service", Processes: []string{"docker-proxy"}, Match: stats.MatchExact},
			{Protocol: "tcp", Port: 22, Addresses: []string{"0.0.0.0"}, Unit: "ssh.service", Match: stats.MatchExact},
		}, nil
	}
	r.srv.Connections = func() ([]stats.Connection, error) {
		return []stats.Connection{
			{Direction: stats.DirIn, Remote: "192.168.0.134", Port: 6060, Count: 1, Unit: "docker.service", Match: stats.MatchExact},
			{Direction: stats.DirOut, Remote: "1.1.1.1", Port: 6060, Count: 1, Unit: "docker.service", Match: stats.MatchExact},
		}, nil
	}
	docker := fakeDocker{
		access:    stats.DockerOK,
		names:     map[string]string{"c01147f1685f": "mariadb", "c1a90ef004c4": "booklore"},
		published: map[string]string{"tcp/6060": "c1a90ef004c4"},
	}

	for _, access := range []string{stats.DockerDenied, stats.DockerOK} {
		docker.access = access
		r.srv.Docker = docker
		ok := access == stats.DockerOK

		var procs ProcessList
		_, body := r.do("GET", "/api/processes", "")
		json.Unmarshal([]byte(body), &procs)
		if name := procs.Processes[0].ContainerName; (name != nil) != ok || ok && *name != "mariadb" || procs.Processes[1].ContainerName != nil {
			t.Errorf("%s: processes %s", access, body)
		}

		var ports PortList
		_, body = r.do("GET", "/api/ports", "")
		json.Unmarshal([]byte(body), &ports)
		p := ports.Ports[0]
		if ok && (p.Container == nil || *p.Container != "c1a90ef004c4" || *p.ContainerName != "booklore" || *p.Unit != "docker.service") ||
			!ok && (p.Container != nil || p.ContainerName != nil) || ports.Ports[1].Container != nil {
			t.Errorf("%s: ports %s", access, body)
		}

		var conns ConnectionList
		_, body = r.do("GET", "/api/connections", "")
		json.Unmarshal([]byte(body), &conns)
		if in := conns.Connections[0]; ok && (in.ContainerName == nil || *in.ContainerName != "booklore") || !ok && in.Container != nil {
			t.Errorf("%s: incoming %s", access, body)
		}
		if out := conns.Connections[1]; out.Container != nil {
			t.Errorf("%s: an outgoing connection from docker.service is given to a container: %s", access, body)
		}
	}
}
