package web

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// ContainerList is the answer of GET /api/containers.
type ContainerList struct {
	Time time.Time `json:"time"`
	// Access is stats.DockerAbsent, DockerDenied, DockerOK or DockerError;
	// Containers is empty unless it is DockerOK.
	Access     string      `json:"access"`
	Containers []Container `json:"containers"`
}

// Container is a Docker container, as stats.Container.
type Container struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	Image         string             `json:"image"`
	Project       *string            `json:"project"`
	Service       *string            `json:"service"`
	State         string             `json:"state"`
	Health        *string            `json:"health"`
	ExitCode      int                `json:"exit_code"`
	RestartCount  int                `json:"restart_count"`
	RestartPolicy string             `json:"restart_policy"`
	Created       time.Time          `json:"created"`
	Started       *time.Time         `json:"started"`
	Finished      *time.Time         `json:"finished"`
	NetworkMode   string             `json:"network_mode"`
	Ports         []ContainerPort    `json:"ports"`
	Networks      []ContainerNetwork `json:"networks"`
	// Stats is null unless the container runs.
	Stats *ContainerStats `json:"stats"`
}

// ContainerPort is a port a container exposes.
type ContainerPort struct {
	Protocol string  `json:"protocol"`
	Private  uint16  `json:"private"`
	Public   *uint16 `json:"public"`
	IP       *string `json:"ip"`
}

// ContainerNetwork is a network a container is attached to.
type ContainerNetwork struct {
	Name string  `json:"name"`
	IPv4 *string `json:"ipv4"`
	IPv6 *string `json:"ipv6"`
}

// ContainerStats are a running container's figures; null when unknown.
type ContainerStats struct {
	CPUPercent  *float64 `json:"cpu_percent"`
	Memory      *uint64  `json:"memory"`
	MemPercent  *float64 `json:"mem_percent"`
	MemoryLimit *uint64  `json:"memory_limit"`
	PIDs        *int     `json:"pids"`
	ReadBytes   *uint64  `json:"read_bytes"`
	WriteBytes  *uint64  `json:"write_bytes"`
	ReadBps     *float64 `json:"read_bytes_per_s"`
	WriteBps    *float64 `json:"write_bytes_per_s"`
	RxBytes     *uint64  `json:"rx_bytes"`
	TxBytes     *uint64  `json:"tx_bytes"`
	RxBps       *float64 `json:"rx_bps"`
	TxBps       *float64 `json:"tx_bps"`
}

// DockerInfo is what the API uses of the Docker Engine, such as
// *stats.Docker.
type DockerInfo interface {
	// Access is stats.DockerAbsent, DockerDenied, DockerOK or DockerError.
	Access() string
	// Names maps 12 hex digits of a container's ID to its name.
	Names() map[string]string
	// Published maps "tcp/8080" to the 12 hex digits of the container
	// that publishes the port.
	Published() map[string]string
}

// ContainerLister lists the containers, such as (*stats.Containers).List.
type ContainerLister func() ([]stats.Container, error)

// dockerAccess is the access state, DockerAbsent without a DockerInfo.
func (s *Server) dockerAccess() string {
	if s.Docker == nil {
		return stats.DockerAbsent
	}
	return s.Docker.Access()
}

// containerNames returns the containers' names, nil without access.
func (s *Server) containerNames() map[string]string {
	if s.Docker == nil || s.Docker.Access() != stats.DockerOK {
		return nil
	}
	return s.Docker.Names()
}

// published returns the ports the containers publish, nil without access.
func (s *Server) published() map[string]string {
	if s.Docker == nil || s.Docker.Access() != stats.DockerOK {
		return nil
	}
	return s.Docker.Published()
}

func (s *Server) containers(w http.ResponseWriter, r *http.Request) {
	ans := ContainerList{Time: time.Now(), Access: s.dockerAccess(), Containers: []Container{}}
	if ans.Access != stats.DockerOK || s.Containers == nil {
		writeJSON(w, http.StatusOK, ans)
		return
	}
	list, err := s.Containers()
	if err != nil {
		slog.Error("listing the containers", "err", err)
		writeError(w, http.StatusInternalServerError, "listing the containers: "+err.Error())
		return
	}
	for _, c := range list {
		ans.Containers = append(ans.Containers, container(c))
	}
	writeJSON(w, http.StatusOK, ans)
}

func container(c stats.Container) Container {
	out := Container{
		ID:            c.ID,
		Name:          c.Name,
		Image:         c.Image,
		Project:       nonEmpty(c.Project),
		Service:       nonEmpty(c.Service),
		State:         c.State,
		Health:        nonEmpty(c.Health),
		ExitCode:      c.ExitCode,
		RestartCount:  c.RestartCount,
		RestartPolicy: c.RestartPolicy,
		Created:       c.Created,
		Started:       nonZero(c.Started),
		Finished:      nonZero(c.Finished),
		NetworkMode:   c.NetworkMode,
		Ports:         make([]ContainerPort, len(c.Ports)),
		Networks:      make([]ContainerNetwork, len(c.Networks)),
	}
	for i, p := range c.Ports {
		out.Ports[i] = ContainerPort{Protocol: p.Protocol, Private: p.Private, IP: nonEmpty(p.IP)}
		if p.Public != 0 {
			out.Ports[i].Public = &p.Public
		}
	}
	for i, n := range c.Networks {
		out.Networks[i] = ContainerNetwork{Name: n.Name, IPv4: nonEmpty(n.IPv4), IPv6: nonEmpty(n.IPv6)}
	}
	if st := c.Stats; st != nil {
		out.Stats = &ContainerStats{
			CPUPercent:  round1p(st.CPUPercent),
			Memory:      st.Memory,
			MemPercent:  round1p(st.MemPercent),
			MemoryLimit: st.MemoryLimit,
			PIDs:        st.PIDs,
			ReadBytes:   st.ReadBytes,
			WriteBytes:  st.WriteBytes,
			ReadBps:     wholep(st.ReadBps),
			WriteBps:    wholep(st.WriteBps),
			RxBytes:     st.RxBytes,
			TxBytes:     st.TxBytes,
			RxBps:       wholep(st.RxBps),
			TxBps:       wholep(st.TxBps),
		}
	}
	return out
}

func nonZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func round1p(f *float64) *float64 {
	if f == nil {
		return nil
	}
	v := round1(*f)
	return &v
}

func wholep(f *float64) *float64 {
	if f == nil {
		return nil
	}
	return whole(*f)
}

// publishedOwner returns the container behind a port that docker-proxy, in
// docker.service, listens on for it; "" for other ports.
func publishedOwner(published map[string]string, protocol string, port uint16, unit, container string) string {
	if container != "" || unit != "docker.service" || published == nil {
		return ""
	}
	return published[protocol+"/"+strconv.Itoa(int(port))]
}
