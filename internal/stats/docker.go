package stats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The states of picontrol's access to the Docker Engine.
const (
	// DockerAbsent: there is no socket, so Docker isn't installed or not
	// running.
	DockerAbsent = "absent"
	// DockerDenied: the socket is there, but picontrol's user isn't in its
	// group (docker).
	DockerDenied = "denied"
	// DockerOK: the Engine answers.
	DockerOK = "ok"
	// DockerError: anything else, such as a socket nobody listens on.
	DockerError = "error"
)

const (
	// DockerSocket is where the Docker Engine listens.
	DockerSocket = "/var/run/docker.sock"
	// dockerAPI is the oldest API version Docker 29 accepts. picontrol
	// uses nothing newer.
	dockerAPI = "v1.44"
	// dockerTimeout caps each request.
	dockerTimeout = 2 * time.Second
	// recheckAfter is how long an access state holds before it is checked
	// again; a failed request checks again at once.
	recheckAfter = time.Minute
	// summaryFor is how long a list from containers/json is used again.
	summaryFor = time.Second
)

// Docker is a read-only client of the Docker Engine API over its Unix
// socket. It only ever sends GET requests. Access needs picontrol's user
// in the socket's group, which the user grants by hand.
type Docker struct {
	client *http.Client
	now    func() time.Time

	mu        sync.Mutex
	access    string
	checkedAt time.Time
	summary   []dockerSummary
	summaryAt time.Time
}

// NewDocker returns a client of the Engine at socket, such as
// DockerSocket. It connects only when asked.
func NewDocker(socket string) *Docker {
	dialer := net.Dialer{Timeout: dockerTimeout}
	return &Docker{
		client: &http.Client{
			Timeout: dockerTimeout,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return dialer.DialContext(ctx, "unix", socket)
				},
				MaxIdleConns:    2,
				IdleConnTimeout: 30 * time.Second,
			},
		},
		now: time.Now,
	}
}

// Access returns DockerAbsent, DockerDenied, DockerOK or DockerError. It
// asks the Engine (GET /_ping) at most once a minute, and again after a
// request failed.
func (d *Docker) Access() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.accessLocked()
}

func (d *Docker) accessLocked() string {
	now := d.now()
	if d.access != "" && now.Sub(d.checkedAt) < recheckAfter {
		return d.access
	}
	var pong string
	err := d.get("/_ping", &pong)
	d.access, d.checkedAt = accessOf(err), now
	return d.access
}

// accessOf turns a request's error into an access state.
func accessOf(err error) string {
	switch {
	case err == nil:
		return DockerOK
	case errors.Is(err, fs.ErrNotExist):
		return DockerAbsent
	case errors.Is(err, fs.ErrPermission):
		return DockerDenied
	default:
		return DockerError
	}
}

// failed marks the access for a check before the next request.
func (d *Docker) failed() { d.access = "" }

// get sends GET path and decodes the JSON answer into v; a *string takes
// the body as it is.
func (d *Docker) get(path string, v any) error {
	resp, err := d.client.Get("http://docker/" + dockerAPI + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct{ Message string }
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(body, &e) != nil || e.Message == "" {
			e.Message = strings.TrimSpace(string(body))
		}
		return &apiError{path: path, status: resp.StatusCode, message: e.Message}
	}
	if s, ok := v.(*string); ok {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		*s = string(body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// apiError is an answer of the Engine other than 200 OK.
type apiError struct {
	path    string
	status  int
	message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("docker: GET %s: %d %s", e.path, e.status, e.message)
}

// dockerSummary is what picontrol uses of an entry of GET
// /containers/json.
type dockerSummary struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	Created int64             `json:"Created"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Labels  map[string]string `json:"Labels"`
	Ports   []struct {
		IP          string `json:"IP"`
		PrivatePort uint16 `json:"PrivatePort"`
		PublicPort  uint16 `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
	HostConfig struct {
		NetworkMode string `json:"NetworkMode"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress         string `json:"IPAddress"`
			GlobalIPv6Address string `json:"GlobalIPv6Address"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

// name is the container's name without the leading slash.
func (s dockerSummary) name() string {
	if len(s.Names) == 0 {
		return shortID(s.ID)
	}
	return strings.TrimPrefix(s.Names[0], "/")
}

// health reads the health from the Status text, such as "Up 2 hours
// (healthy)": "starting", "healthy", "unhealthy" or "".
func (s dockerSummary) health() string {
	switch {
	case strings.HasSuffix(s.Status, "(healthy)"):
		return "healthy"
	case strings.HasSuffix(s.Status, "(unhealthy)"):
		return "unhealthy"
	case strings.HasSuffix(s.Status, "(health: starting)"):
		return "starting"
	}
	return ""
}

// dockerInspect is what picontrol uses of GET /containers/{id}/json.
type dockerInspect struct {
	State struct {
		Status     string `json:"Status"`
		Pid        int    `json:"Pid"`
		ExitCode   int    `json:"ExitCode"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	RestartCount int `json:"RestartCount"`
	HostConfig   struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
}

// containers returns GET /containers/json?all=1, at most a second old, or
// an error when access isn't DockerOK.
func (d *Docker) containers() ([]dockerSummary, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if a := d.accessLocked(); a != DockerOK {
		return nil, fmt.Errorf("docker: access %s", a)
	}
	now := d.now()
	if !d.summaryAt.IsZero() && now.Sub(d.summaryAt) < summaryFor {
		return d.summary, nil
	}
	var list []dockerSummary
	if err := d.get("/containers/json?all=1", &list); err != nil {
		d.failed()
		return nil, err
	}
	d.summary, d.summaryAt = list, now
	return list, nil
}

// inspect returns GET /containers/{id}/json.
func (d *Docker) inspect(id string) (dockerInspect, error) {
	var c dockerInspect
	err := d.get("/containers/"+url.PathEscape(id)+"/json", &c)
	if _, answered := errors.AsType[*apiError](err); err != nil && !answered {
		d.mu.Lock()
		d.failed()
		d.mu.Unlock()
	}
	return c, err
}

// Names maps the first 12 hex digits of each container's ID to its name;
// nil without access.
func (d *Docker) Names() map[string]string {
	list, err := d.containers()
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(list))
	for _, c := range list {
		names[shortID(c.ID)] = c.name()
	}
	return names
}

// Published maps the ports the containers publish on the Pi, as
// "tcp/8080", to the first 12 hex digits of the container's ID; nil
// without access. Docker's docker-proxy listens on them in docker.service.
func (d *Docker) Published() map[string]string {
	list, err := d.containers()
	if err != nil {
		return nil
	}
	pub := map[string]string{}
	for _, c := range list {
		for _, p := range c.Ports {
			if p.PublicPort != 0 {
				pub[fmt.Sprintf("%s/%d", p.Type, p.PublicPort)] = shortID(c.ID)
			}
		}
	}
	return pub
}

// ContainerCounts are what the OLED shows of the containers.
type ContainerCounts struct {
	Running, Total, Unhealthy int
}

// Counts counts the containers; ok is false without access.
func (d *Docker) Counts() (c ContainerCounts, ok bool) {
	list, err := d.containers()
	if err != nil {
		return c, false
	}
	for _, s := range list {
		c.Total++
		if s.State == "running" {
			c.Running++
		}
		if s.health() == "unhealthy" {
			c.Unhealthy++
		}
	}
	return c, true
}

func shortID(id string) string { return id[:min(12, len(id))] }
