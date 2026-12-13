package web

import (
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// ProcessList is the answer of GET /api/processes.
type ProcessList struct {
	Time time.Time `json:"time"`
	// Total and Threads count the processes listed and their threads.
	Total     int       `json:"total"`
	Threads   int       `json:"threads"`
	Processes []Process `json:"processes"`
}

// Process is one process. Kernel threads aren't listed.
type Process struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	Name    string `json:"name"`
	Cmdline string `json:"cmdline"`
	UID     int    `json:"uid"`
	// User is null when the Pi has no name for the UID.
	User    *string   `json:"user"`
	State   string    `json:"state"`
	Threads int       `json:"threads"`
	Nice    int       `json:"nice"`
	Start   time.Time `json:"start"`
	// CPUPercent is the share of all cores, so all processes add up to the
	// status's cpu_percent.
	CPUPercent float64 `json:"cpu_percent"`
	RSS        uint64  `json:"rss"`
	MemPercent float64 `json:"mem_percent"`
	Unit       *string `json:"unit"`
	Container  *string `json:"container"`
	// ContainerName is the container's name, when picontrol may ask
	// Docker.
	ContainerName *string `json:"container_name"`
}

func (s *Server) processes(w http.ResponseWriter, r *http.Request) {
	if s.Processes == nil {
		writeError(w, http.StatusNotFound, "no process list")
		return
	}
	list, err := s.Processes()
	if err != nil {
		slog.Error("reading the processes", "err", err)
		writeError(w, http.StatusInternalServerError, "reading the processes: "+err.Error())
		return
	}
	names := s.containerNames()
	ans := ProcessList{Time: time.Now(), Total: len(list), Processes: make([]Process, len(list))}
	for i, p := range list {
		ans.Threads += p.Threads
		ans.Processes[i] = Process{
			PID:           p.PID,
			PPID:          p.PPID,
			Name:          p.Name,
			Cmdline:       p.Cmdline,
			UID:           p.UID,
			User:          nonEmpty(p.User),
			State:         p.State,
			Threads:       p.Threads,
			Nice:          p.Nice,
			Start:         p.Start,
			CPUPercent:    round1(p.CPUPercent),
			RSS:           p.RSS,
			MemPercent:    round1(p.MemPercent),
			Unit:          nonEmpty(p.Unit),
			Container:     nonEmpty(p.Container),
			ContainerName: nonEmpty(names[p.Container]),
		}
	}
	writeJSON(w, http.StatusOK, ans)
}

// ProcessLister lists processes, such as (*stats.Processes).List.
type ProcessLister func() ([]stats.Process, error)

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }
