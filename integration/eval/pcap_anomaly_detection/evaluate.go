package pcapanomaly

import (
	"sort"
	"time"
)

type ExactOracle struct {
	window  time.Duration
	windows map[int64]map[string]uint64
}

type RangeStats struct {
	Bytes          uint64
	Cardinality    int
	Top1Share, HHI float64
}

func NewExactOracle(window time.Duration) *ExactOracle {
	return &ExactOracle{window: window, windows: make(map[int64]map[string]uint64)}
}
func (o *ExactOracle) Add(e Event) {
	idx := e.Timestamp.Truncate(o.window).UnixNano()
	m := o.windows[idx]
	if m == nil {
		m = make(map[string]uint64)
		o.windows[idx] = m
	}
	m[e.SourceIP] += e.Bytes
}
func (o *ExactOracle) TopK(k int, start, end time.Time) []SourceBytes {
	sum := o.aggregate(start, end)
	out := make([]SourceBytes, 0, len(sum))
	for key, n := range sum {
		out = append(out, SourceBytes{key, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].SourceIP < out[j].SourceIP
	})
	if len(out) > k {
		out = out[:k]
	}
	return out
}

// Sums returns every source's bytes over the oracle windows overlapping
// [start, end): one aggregation that TopK, Counts and Stats would each
// repeat. The caller owns the map.
func (o *ExactOracle) Sums(start, end time.Time) map[string]uint64 {
	return o.aggregate(start, end)
}

func (o *ExactOracle) aggregate(start, end time.Time) map[string]uint64 {
	sum := make(map[string]uint64)
	for ns, m := range o.windows {
		ws := time.Unix(0, ns)
		if ws.Before(end) && ws.Add(o.window).After(start) {
			for key, n := range m {
				sum[key] += n
			}
		}
	}
	return sum
}

// SourceBytes is one key with its exact byte total.
type SourceBytes struct {
	SourceIP string
	Bytes    uint64
}
