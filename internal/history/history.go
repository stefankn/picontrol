// Package history keeps the last hour of status samples in memory, for the
// charts in the web UI. It is lost on restart.
package history

import (
	"math"
	"sync"
)

// Capacity is how many samples a Ring holds: one hour at one a second.
const Capacity = 3600

// Sample is one status sample. Values that couldn't be read are NaN for the
// floats and -1 for the integers.
type Sample struct {
	Time     int64   // unix seconds
	TempC    float32 // CPU temperature in °C
	CPU      float32 // CPU use in percent
	Mem      float32 // memory use in percent
	FanStep  int8    // the CPU fan's step
	RPM      int32   // the CPU fan's speed
	CaseFans int8    // 1 on, 0 off
	// NetRx and NetTx are the traffic of the Pi's own interfaces in bits
	// per second.
	NetRx, NetTx float32
}

// Unknown returns a Sample at time t with every value unknown.
func Unknown(t int64) Sample {
	nan := float32(math.NaN())
	return Sample{Time: t, TempC: nan, CPU: nan, Mem: nan, FanStep: -1, RPM: -1, CaseFans: -1, NetRx: nan, NetTx: nan}
}

// Ring holds the newest Capacity samples. It is safe for concurrent use.
type Ring struct {
	mu   sync.Mutex
	buf  []Sample
	next int // where the next sample goes once buf is full
}

// NewRing returns an empty Ring.
func NewRing() *Ring {
	return &Ring{buf: make([]Sample, 0, Capacity)}
}

// Add appends s, dropping the oldest sample when the ring is full.
func (r *Ring) Add(s Sample) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buf) < Capacity {
		r.buf = append(r.buf, s)
		return
	}
	r.buf[r.next] = s
	r.next = (r.next + 1) % Capacity
}

// Range returns a copy of the samples with from <= Time <= to, oldest first.
func (r *Ring) Range(from, to int64) []Sample {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Sample{}
	for i := range r.buf {
		s := r.buf[(r.next+i)%len(r.buf)]
		if s.Time >= from && s.Time <= to {
			out = append(out, s)
		}
	}
	return out
}
