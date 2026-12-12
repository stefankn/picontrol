package web

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/stats"
)

func TestProcessesRoute(t *testing.T) {
	r := newRig(t)
	if code, body := r.do("GET", "/api/processes", ""); code != 404 {
		t.Errorf("without a lister: %d %s; want 404", code, body)
	}

	start := time.Unix(1_700_000_000, 0)
	r.srv.Processes = func() ([]stats.Process, error) {
		return []stats.Process{
			{PID: 500, PPID: 1, Name: "mariadbd", Cmdline: "/usr/sbin/mariadbd", UID: 1000, User: "stefan", State: "S", Threads: 8, Start: start, CPUPercent: 12.345, RSS: 1 << 20, MemPercent: 1.26, Unit: "mariadb.service"},
			{PID: 600, PPID: 590, Name: "ffmpeg", UID: 65499, State: "R", Threads: 2, Nice: -5, Start: start, Container: "0123456789ab"},
		}, nil
	}
	code, body := r.do("GET", "/api/processes", "")
	var got ProcessList
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
		t.Fatalf("GET: %d %s", code, body)
	}
	if got.Total != 2 || got.Threads != 10 || len(got.Processes) != 2 {
		t.Errorf("total %d, threads %d, %d processes", got.Total, got.Threads, len(got.Processes))
	}
	db, ff := got.Processes[0], got.Processes[1]
	if db.CPUPercent != 12.3 || db.MemPercent != 1.3 || *db.User != "stefan" || *db.Unit != "mariadb.service" || db.Container != nil {
		t.Errorf("mariadbd: %+v", db)
	}
	if ff.User != nil || ff.Unit != nil || *ff.Container != "0123456789ab" || ff.Nice != -5 {
		t.Errorf("ffmpeg: %+v", ff)
	}
	if !strings.Contains(body, `"user":null`) {
		t.Errorf("an unknown user isn't null: %s", body)
	}

	r.srv.Processes = func() ([]stats.Process, error) { return nil, errors.New("no /proc") }
	if code, body := r.do("GET", "/api/processes", ""); code != 500 || !strings.Contains(body, "no /proc") {
		t.Errorf("failing lister: %d %s; want 500", code, body)
	}
}
