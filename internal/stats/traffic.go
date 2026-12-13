package stats

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Rate is an interface's traffic since the previous reading, in bits per
// second; NaN when it isn't known yet.
type Rate struct {
	Interface string
	Kind      string
	Physical  bool
	RxBps     float64
	TxBps     float64
}

// Traffic measures the traffic of the Pi's own interfaces and of WireGuard
// between readings. Bridges and veths are left out: their traffic also
// crosses a physical interface.
type Traffic struct {
	root string

	mu    sync.Mutex
	prev  map[string]reading // by name
	kinds map[string]ifKind  // by name, checked against the ifindex
}

// maxGap is the longest time between readings that gives a rate: after a
// longer one, such as while the OLED slept, an average over the gap would
// mislead.
const maxGap = 5 * time.Second

type reading struct {
	ifindex string
	rx, tx  uint64
	at      time.Time
}

type ifKind struct {
	ifindex  string
	kind     string
	physical bool
}

// NewTraffic returns a Traffic that reads root/sys/class/net.
func NewTraffic(root string) *Traffic {
	return &Traffic{root: root, prev: map[string]reading{}, kinds: map[string]ifKind{}}
}

// Read reads the counters and returns each interface's rates since the
// previous Read; NaN for the first, for an interface new since, for a
// counter that went down (an interface made again), and after more than
// maxGap.
func (t *Traffic) Read(now time.Time) []Rate {
	t.mu.Lock()
	defer t.mu.Unlock()
	netDir := filepath.Join(t.root, "sys/class/net")
	entries, err := os.ReadDir(netDir)
	if err != nil {
		return []Rate{}
	}
	rates := []Rate{}
	seen := map[string]reading{}
	for _, e := range entries {
		dir := filepath.Join(netDir, e.Name())
		read := func(f string) string {
			b, _ := os.ReadFile(filepath.Join(dir, f))
			return strings.TrimSpace(string(b))
		}
		ifindex := read("ifindex")
		k, ok := t.kinds[e.Name()]
		if !ok || k.ifindex != ifindex {
			kind, physical, ok := classify(dir)
			if !ok {
				continue
			}
			k = ifKind{ifindex: ifindex, kind: kind, physical: physical}
			t.kinds[e.Name()] = k
		}
		if !k.physical && k.kind != KindVPN {
			continue
		}
		rx, err1 := strconv.ParseUint(read("statistics/rx_bytes"), 10, 64)
		tx, err2 := strconv.ParseUint(read("statistics/tx_bytes"), 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		cur := reading{ifindex: ifindex, rx: rx, tx: tx, at: now}
		seen[e.Name()] = cur
		r := Rate{Interface: e.Name(), Kind: k.kind, Physical: k.physical, RxBps: math.NaN(), TxBps: math.NaN()}
		prev, ok := t.prev[e.Name()]
		if dt := now.Sub(prev.at).Seconds(); ok && prev.ifindex == ifindex && dt > 0 && dt <= maxGap.Seconds() && rx >= prev.rx && tx >= prev.tx {
			r.RxBps = float64(rx-prev.rx) * 8 / dt
			r.TxBps = float64(tx-prev.tx) * 8 / dt
		}
		rates = append(rates, r)
	}
	t.prev = seen
	for name := range t.kinds {
		if _, ok := seen[name]; !ok {
			if _, err := os.Lstat(filepath.Join(netDir, name)); err != nil {
				delete(t.kinds, name)
			}
		}
	}
	slices.SortFunc(rates, func(a, b Rate) int {
		return cmp.Or(cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), strings.Compare(a.Interface, b.Interface))
	})
	return rates
}
