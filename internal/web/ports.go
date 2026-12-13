package web

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// PortList is the answer of GET /api/ports.
type PortList struct {
	Time  time.Time `json:"time"`
	Ports []Port    `json:"ports"`
}

// Port is a port the Pi listens on, with its owner.
type Port struct {
	Protocol  string   `json:"protocol"`
	Port      uint16   `json:"port"`
	Addresses []string `json:"addresses"`
	DualStack bool     `json:"dual_stack"`
	UID       int      `json:"uid"`
	// User is null when the Pi has no name for the UID.
	User      *string `json:"user"`
	Unit      *string `json:"unit"`
	Container *string `json:"container"`
	// ContainerName is the container's name, when picontrol may ask
	// Docker.
	ContainerName *string  `json:"container_name"`
	Processes     []string `json:"processes"`
	// Match is how sure the owner is: stats.MatchExact, MatchLikely or
	// MatchNone.
	Match string `json:"match"`
}

func (s *Server) ports(w http.ResponseWriter, r *http.Request) {
	if s.Ports == nil {
		writeError(w, http.StatusNotFound, "no port list")
		return
	}
	list, err := s.Ports()
	if err != nil {
		slog.Error("reading the ports", "err", err)
		writeError(w, http.StatusInternalServerError, "reading the ports: "+err.Error())
		return
	}
	names, published := s.containerNames(), s.published()
	ans := PortList{Time: time.Now(), Ports: make([]Port, len(list))}
	for i, p := range list {
		procs := p.Processes
		if procs == nil {
			procs = []string{}
		}
		if id := publishedOwner(published, p.Protocol, p.Port, p.Unit, p.Container); id != "" {
			p.Container = id
		}
		ans.Ports[i] = Port{
			Protocol:      p.Protocol,
			Port:          p.Port,
			Addresses:     p.Addresses,
			DualStack:     p.DualStack,
			UID:           p.UID,
			User:          nonEmpty(p.User),
			Unit:          nonEmpty(p.Unit),
			Container:     nonEmpty(p.Container),
			ContainerName: nonEmpty(names[p.Container]),
			Processes:     procs,
			Match:         p.Match,
		}
	}
	writeJSON(w, http.StatusOK, ans)
}

// PortLister lists the listening ports, such as (*stats.Ports).List.
type PortLister func() ([]stats.Port, error)
