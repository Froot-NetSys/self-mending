package pcapanomaly

import (
	"math"
	"sort"
	"time"
)

// WindowProfile is exact ground truth for one tumbling window. It is also the
// in-process equivalent of sum by(src_ip)(sum_over_time(...)); a real
// Prometheus run must reproduce TopK rather than being silently treated as it.
type WindowProfile struct {
	Start       time.Time
	End         time.Time
	Packets     uint64
	Bytes       uint64
	Cardinality int
	Top1Share   float64
	HHI         float64
	TopK        []SourceBytes
}

type SourceBytes struct {
	SourceIP string
	Bytes    uint64
}

// Profiler incrementally creates exact, epoch-aligned tumbling-window truth.
type Profiler struct {
	window time.Duration
	k      int
	cur    time.Time
	counts map[string]uint64
	pkts   uint64
	bytes  uint64
}

func NewProfiler(window time.Duration, k int) *Profiler {
	return &Profiler{window: window, k: k}
}

// Add returns completed windows. Gaps are represented by empty windows so
// query-range alignment is not accidentally changed by idle traffic.
func (p *Profiler) Add(e Event) []WindowProfile {
	start := e.Timestamp.Truncate(p.window)
	if p.counts == nil {
		p.cur, p.counts = start, make(map[string]uint64)
	}
	var out []WindowProfile
	for start.After(p.cur) {
		out = append(out, p.finish())
		p.cur = p.cur.Add(p.window)
		p.counts = make(map[string]uint64)
		p.pkts, p.bytes = 0, 0
	}
	p.counts[e.SourceIP] += e.Bytes
	p.pkts++
	p.bytes += e.Bytes
	return out
}

func (p *Profiler) Flush() (WindowProfile, bool) {
	if p.counts == nil {
		return WindowProfile{}, false
	}
	return p.finish(), true
}

func (p *Profiler) finish() WindowProfile {
	all := make([]SourceBytes, 0, len(p.counts))
	var squares float64
	for ip, n := range p.counts {
		all = append(all, SourceBytes{ip, n})
		if p.bytes > 0 {
			share := float64(n) / float64(p.bytes)
			squares += share * share
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Bytes != all[j].Bytes {
			return all[i].Bytes > all[j].Bytes
		}
		return all[i].SourceIP < all[j].SourceIP
	})
	top := all
	if p.k >= 0 && len(top) > p.k {
		top = top[:p.k]
	}
	share := 0.0
	if len(all) > 0 && p.bytes > 0 {
		share = float64(all[0].Bytes) / float64(p.bytes)
	}
	if math.IsNaN(squares) {
		squares = 0
	}
	return WindowProfile{p.cur, p.cur.Add(p.window), p.pkts, p.bytes, len(all), share, squares, top}
}
