package web

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

// ConnectionList is the answer of GET /api/connections.
type ConnectionList struct {
	Time        time.Time    `json:"time"`
	Connections []Connection `json:"connections"`
}

// Connection is a group of established TCP connections, as
// stats.Connection.
type Connection struct {
	Direction string  `json:"direction"`
	Remote    string  `json:"remote"`
	Port      uint16  `json:"port"`
	Count     int     `json:"count"`
	UID       int     `json:"uid"`
	User      *string `json:"user"`
	Unit      *string `json:"unit"`
	Container *string `json:"container"`
	// ContainerName is the container's name, when picontrol may ask
	// Docker.
	ContainerName *string  `json:"container_name"`
	Processes     []string `json:"processes"`
	Match         string   `json:"match"`
	// The bytes are null when the kernel didn't tell them, the rates for
	// connections that are new since the previous list.
	RxBytes *uint64  `json:"rx_bytes"`
	TxBytes *uint64  `json:"tx_bytes"`
	RxBps   *float64 `json:"rx_bps"`
	TxBps   *float64 `json:"tx_bps"`
}

func (s *Server) connections(w http.ResponseWriter, r *http.Request) {
	if s.Connections == nil {
		writeError(w, http.StatusNotFound, "no connection list")
		return
	}
	list, err := s.Connections()
	if err != nil {
		slog.Error("reading the connections", "err", err)
		writeError(w, http.StatusInternalServerError, "reading the connections: "+err.Error())
		return
	}
	names, published := s.containerNames(), s.published()
	ans := ConnectionList{Time: time.Now(), Connections: make([]Connection, len(list))}
	for i, c := range list {
		procs := c.Processes
		if procs == nil {
			procs = []string{}
		}
		if c.Direction == stats.DirIn {
			if id := publishedOwner(published, "tcp", c.Port, c.Unit, c.Container); id != "" {
				c.Container = id
			}
		}
		conn := Connection{
			Direction:     c.Direction,
			Remote:        c.Remote,
			Port:          c.Port,
			Count:         c.Count,
			UID:           c.UID,
			User:          nonEmpty(c.User),
			Unit:          nonEmpty(c.Unit),
			Container:     nonEmpty(c.Container),
			ContainerName: nonEmpty(names[c.Container]),
			Processes:     procs,
			Match:         c.Match,
			RxBps:         whole(c.RxBps),
			TxBps:         whole(c.TxBps),
		}
		if c.Bytes {
			conn.RxBytes, conn.TxBytes = &c.RxBytes, &c.TxBytes
		}
		ans.Connections[i] = conn
	}
	writeJSON(w, http.StatusOK, ans)
}

// ConnectionLister lists the TCP connections, such as
// (*stats.Connections).List.
type ConnectionLister func() ([]stats.Connection, error)
