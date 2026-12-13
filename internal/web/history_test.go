package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stefankn/picontrol/internal/history"
)

func TestHistory(t *testing.T) {
	r := newRig(t)
	var h History
	deadline := time.Now().Add(2 * time.Second)
	for {
		code, body := r.do("GET", "/api/history", "")
		if code != 200 || json.Unmarshal([]byte(body), &h) != nil {
			t.Fatalf("history: %d %s", code, body)
		}
		if len(h.Time) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.Time) == 0 {
		t.Fatal("no samples after 2 s")
	}
	n := len(h.Time)
	if len(h.TemperatureC) != n || len(h.CPUPercent) != n || len(h.MemoryPercent) != n ||
		len(h.FanStep) != n || len(h.FanRPM) != n || len(h.CaseFansOn) != n {
		t.Fatalf("arrays of different lengths: %+v", h)
	}
	if h.IntervalS != 0.01 {
		t.Errorf("interval_s = %v, want 0.01", h.IntervalS)
	}
	// The rig's source: 45.5 °C, 12 % CPU, step 1, case fans on, no
	// memory or RPM.
	if h.TemperatureC[0] == nil || *h.TemperatureC[0] != 45.5 || h.FanStep[0] == nil || *h.FanStep[0] != 1 ||
		h.CaseFansOn[0] == nil || !*h.CaseFansOn[0] || h.MemoryPercent[0] != nil || h.FanRPM[0] != nil {
		t.Errorf("first sample wrong: %+v", h)
	}

	now := time.Now().Unix()
	if code, body := r.do("GET", fmt.Sprintf("/api/history?from=%d&to=%d", now+60, now+120), ""); code != 200 || !strings.Contains(body, `"time":[]`) {
		t.Errorf("future range: %d %s", code, body)
	}
	for _, q := range []string{"from=x", "to=1.5", "from=10&to=5"} {
		if code, body := r.do("GET", "/api/history?"+q, ""); code != 400 {
			t.Errorf("%s: %d %s, want 400", q, code, body)
		}
	}
}

func TestToSampleUnknown(t *testing.T) {
	h := newHistory(nil, 1)
	if h.Time == nil || h.TemperatureC == nil {
		t.Error("empty history should have empty arrays, not null")
	}
	s := toSample(Status{Time: time.Unix(5, 0)})
	h = newHistory([]history.Sample{s}, 1)
	if h.Time[0] != 5 || h.TemperatureC[0] != nil || h.FanStep[0] != nil || h.CaseFansOn[0] != nil {
		t.Errorf("unknown values should be null: %+v", h)
	}
}

func TestToSampleTraffic(t *testing.T) {
	n := func(f float64) *float64 { return &f }
	st := Status{Time: time.Unix(5, 0), Network: []NetRate{
		{Interface: "eth0", Physical: true, RxBps: n(1000), TxBps: n(200)},
		{Interface: "wlan0", Physical: true, RxBps: n(24), TxBps: n(0)},
		{Interface: "wg0", RxBps: n(1e6), TxBps: n(1e6)},
	}}
	s := toSample(st)
	if s.NetRx != 1024 || s.NetTx != 200 {
		t.Errorf("rx %v, tx %v; want the physical interfaces only, 1024 and 200", s.NetRx, s.NetTx)
	}
	h := newHistory([]history.Sample{s}, 1)
	if *h.NetRxBps[0] != 1024 || *h.NetTxBps[0] != 200 {
		t.Errorf("history %v %v", *h.NetRxBps[0], *h.NetTxBps[0])
	}

	// One physical interface unknown: the total is unknown.
	st.Network[1].RxBps = nil
	h = newHistory([]history.Sample{toSample(st)}, 1)
	if h.NetRxBps[0] != nil || h.NetTxBps[0] != nil {
		t.Errorf("with wlan0 unknown: %v %v; want null", h.NetRxBps[0], h.NetTxBps[0])
	}
	// No physical interface: unknown, not 0.
	h = newHistory([]history.Sample{toSample(Status{Time: time.Unix(6, 0), Network: st.Network[2:]})}, 1)
	if h.NetRxBps[0] != nil {
		t.Errorf("without physical interfaces: %v; want null", *h.NetRxBps[0])
	}
}
