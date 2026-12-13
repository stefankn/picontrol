package web

import (
	"math"
	"net/http"
	"strconv"

	"github.com/stefankn/picontrol/internal/history"
)

// History is the answer of GET /api/history: the samples in a time range,
// one array per value, all of the same length. Values that couldn't be read
// are null. interval_s is the time between samples; a longer step between
// two times is a gap, such as a restart.
type History struct {
	IntervalS     float64    `json:"interval_s"`
	Time          []int64    `json:"time"`
	TemperatureC  []*float64 `json:"temperature_c"`
	CPUPercent    []*float64 `json:"cpu_percent"`
	MemoryPercent []*float64 `json:"memory_percent"`
	FanStep       []*int     `json:"fan_step"`
	FanRPM        []*int     `json:"fan_rpm"`
	CaseFansOn    []*bool    `json:"case_fans_on"`
	NetRxBps      []*float64 `json:"net_rx_bps"`
	NetTxBps      []*float64 `json:"net_tx_bps"`
}

// toSample turns a status into a history sample.
func toSample(st Status) history.Sample {
	s := history.Unknown(st.Time.Unix())
	if st.TemperatureC != nil {
		s.TempC = float32(*st.TemperatureC)
	}
	if st.CPUPercent != nil {
		s.CPU = float32(*st.CPUPercent)
	}
	if st.Memory != nil {
		s.Mem = float32(st.Memory.Percent)
	}
	if st.CPUFan.Step != nil {
		s.FanStep = int8(*st.CPUFan.Step)
	}
	if st.CPUFan.RPM != nil {
		s.RPM = int32(*st.CPUFan.RPM)
	}
	if st.CaseFans.On != nil {
		s.CaseFans = 0
		if *st.CaseFans.On {
			s.CaseFans = 1
		}
	}
	// The Pi's own interfaces: the traffic of bridges and WireGuard crosses
	// them too. Unknown if any of them is.
	var rx, tx float64
	n := 0
	for _, r := range st.Network {
		if !r.Physical {
			continue
		}
		if r.RxBps == nil || r.TxBps == nil {
			n = 0
			break
		}
		rx, tx, n = rx+*r.RxBps, tx+*r.TxBps, n+1
	}
	if n > 0 {
		s.NetRx, s.NetTx = float32(rx), float32(tx)
	}
	return s
}

// newHistory lays samples out as a History.
func newHistory(samples []history.Sample, interval float64) History {
	n := len(samples)
	h := History{
		IntervalS:     interval,
		Time:          make([]int64, n),
		TemperatureC:  make([]*float64, n),
		CPUPercent:    make([]*float64, n),
		MemoryPercent: make([]*float64, n),
		FanStep:       make([]*int, n),
		FanRPM:        make([]*int, n),
		CaseFansOn:    make([]*bool, n),
		NetRxBps:      make([]*float64, n),
		NetTxBps:      make([]*float64, n),
	}
	for i, s := range samples {
		h.Time[i] = s.Time
		h.TemperatureC[i] = tenths(s.TempC)
		h.CPUPercent[i] = tenths(s.CPU)
		h.MemoryPercent[i] = tenths(s.Mem)
		h.FanStep[i] = known(int(s.FanStep))
		h.FanRPM[i] = known(int(s.RPM))
		if s.CaseFans >= 0 {
			on := s.CaseFans == 1
			h.CaseFansOn[i] = &on
		}
		h.NetRxBps[i] = whole(float64(s.NetRx))
		h.NetTxBps[i] = whole(float64(s.NetTx))
	}
	return h
}

// tenths rounds f to 0.1, which keeps the answer small; nil for NaN.
func tenths(f float32) *float64 {
	if math.IsNaN(float64(f)) {
		return nil
	}
	v := math.Round(float64(f)*10) / 10
	return &v
}

func known(n int) *int {
	if n < 0 {
		return nil
	}
	return &n
}

// history answers GET /api/history?from=&to=, both optional unix seconds.
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	from, ok := unixParam(w, r, "from", math.MinInt64)
	if !ok {
		return
	}
	to, ok := unixParam(w, r, "to", math.MaxInt64)
	if !ok {
		return
	}
	if from > to {
		writeError(w, http.StatusBadRequest, "from is after to")
		return
	}
	writeJSON(w, http.StatusOK, newHistory(s.hub.history.Range(from, to), s.interval().Seconds()))
}

// unixParam reads the query parameter name as unix seconds, or returns def
// when it is missing. It answers 400 and returns false when it isn't a
// number.
func unixParam(w http.ResponseWriter, r *http.Request, name string, def int64) (int64, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, name+" must be unix seconds")
		return 0, false
	}
	return n, true
}
