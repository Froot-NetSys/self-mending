package pcapanomaly

import (
	"hash/fnv"
	"math"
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

func (o *ExactOracle) Stats(start, end time.Time) RangeStats {
	m := o.aggregate(start, end)
	s := RangeStats{Cardinality: len(m)}
	var max uint64
	for _, n := range m {
		s.Bytes += n
		if n > max {
			max = n
		}
	}
	if s.Bytes > 0 {
		s.Top1Share = float64(max) / float64(s.Bytes)
		for _, n := range m {
			x := float64(n) / float64(s.Bytes)
			s.HHI += x * x
		}
	}
	return s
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

// SampleKeys deterministically samples keys from the actual key universe in
// [start,end). Ranking by a seeded hash makes the selected set independent of
// Go map iteration order and identical for every policy in a comparison.
func (o *ExactOracle) SampleKeys(n int, seed uint64, start, end time.Time) []string {
	sum := o.aggregate(start, end)
	type rankedKey struct {
		key  string
		hash uint64
	}
	ranked := make([]rankedKey, 0, len(sum))
	for key := range sum {
		h := fnv.New64a()
		var seedBytes [8]byte
		for i := range seedBytes {
			seedBytes[i] = byte(seed >> (8 * i))
		}
		_, _ = h.Write(seedBytes[:])
		_, _ = h.Write([]byte(key))
		ranked = append(ranked, rankedKey{key: key, hash: h.Sum64()})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].hash != ranked[j].hash {
			return ranked[i].hash < ranked[j].hash
		}
		return ranked[i].key < ranked[j].key
	})
	if n > 0 && len(ranked) > n {
		ranked = ranked[:n]
	}
	out := make([]string, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].key
	}
	return out
}

// Counts returns exact counts for exactly the supplied query keys.
func (o *ExactOracle) Counts(keys []string, start, end time.Time) []SourceBytes {
	sum := o.aggregate(start, end)
	out := make([]SourceBytes, len(keys))
	for i, key := range keys {
		out[i] = SourceBytes{SourceIP: key, Bytes: sum[key]}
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

func (o *ExactOracle) HeavyHitters(theta uint64, start, end time.Time) map[string]uint64 {
	out := map[string]uint64{}
	for key, n := range o.aggregate(start, end) {
		if n > theta {
			out[key] = n
		}
	}
	return out
}

func ScoreHH(got []HHResult, truth map[string]uint64) (precision, recall, f1 float64) {
	matched := 0
	for _, x := range got {
		if _, ok := truth[x.SourceIP]; ok {
			matched++
		}
	}
	if len(got) > 0 {
		precision = float64(matched) / float64(len(got))
	}
	if len(truth) > 0 {
		recall = float64(matched) / float64(len(truth))
	}
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall)
	}
	return
}

type Accuracy struct{ MeanAbsoluteError, MeanRelativeError, Precision, Recall, F1 float64 }

func ScoreTopK(got []SketchTopK, truth []SourceBytes) Accuracy {
	tm := make(map[string]uint64, len(truth))
	for _, x := range truth {
		tm[x.SourceIP] = x.Bytes
	}
	gm := make(map[string]float64, len(got))
	for _, x := range got {
		gm[x.SourceIP] = x.Bytes
	}
	var abs, rel float64
	for key, n := range tm {
		d := math.Abs(gm[key] - float64(n))
		abs += d
		if n > 0 {
			rel += d / float64(n)
		}
	}
	matched := 0
	for key := range gm {
		if _, ok := tm[key]; ok {
			matched++
		}
	}
	a := Accuracy{}
	if len(tm) > 0 {
		a.MeanAbsoluteError = abs / float64(len(tm))
		a.MeanRelativeError = rel / float64(len(tm))
		a.Recall = float64(matched) / float64(len(tm))
	}
	if len(gm) > 0 {
		a.Precision = float64(matched) / float64(len(gm))
	}
	if a.Precision+a.Recall > 0 {
		a.F1 = 2 * a.Precision * a.Recall / (a.Precision + a.Recall)
	}
	return a
}
