package history

import (
	"math"
	"testing"
)

func times(s []Sample) []int64 {
	out := make([]int64, len(s))
	for i := range s {
		out[i] = s[i].Time
	}
	return out
}

func TestRingEmpty(t *testing.T) {
	r := NewRing()
	if got := r.Range(math.MinInt64, math.MaxInt64); got == nil || len(got) != 0 {
		t.Errorf("empty ring: got %v, want an empty slice", got)
	}
}

func TestRingRange(t *testing.T) {
	r := NewRing()
	for i := int64(1); i <= 10; i++ {
		r.Add(Unknown(i))
	}
	got := times(r.Range(3, 5))
	if len(got) != 3 || got[0] != 3 || got[2] != 5 {
		t.Errorf("Range(3, 5) = %v, want [3 4 5]", got)
	}
	if got := r.Range(11, 20); len(got) != 0 {
		t.Errorf("Range past the end = %v, want none", times(got))
	}
}

func TestRingWraps(t *testing.T) {
	r := NewRing()
	n := int64(Capacity + 100)
	for i := int64(1); i <= n; i++ {
		r.Add(Unknown(i))
	}
	got := times(r.Range(math.MinInt64, math.MaxInt64))
	if len(got) != Capacity {
		t.Fatalf("len = %d, want %d", len(got), Capacity)
	}
	if got[0] != 101 || got[len(got)-1] != n {
		t.Errorf("oldest %d, newest %d; want 101 and %d", got[0], got[len(got)-1], n)
	}
	for i := 1; i < len(got); i++ {
		if got[i] != got[i-1]+1 {
			t.Fatalf("not in order at %d: %d after %d", i, got[i], got[i-1])
		}
	}
}

func TestRangeCopies(t *testing.T) {
	r := NewRing()
	r.Add(Unknown(1))
	got := r.Range(0, 2)
	got[0].Time = 99
	if r.Range(0, 2)[0].Time != 1 {
		t.Error("Range shares memory with the ring")
	}
}

func TestUnknown(t *testing.T) {
	s := Unknown(7)
	if s.Time != 7 || !math.IsNaN(float64(s.TempC)) || !math.IsNaN(float64(s.NetRx)) || !math.IsNaN(float64(s.NetTx)) || s.RPM != -1 {
		t.Errorf("Unknown(7) = %+v", s)
	}
}
