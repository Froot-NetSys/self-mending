// Package trace provides the synthetic (and, later, real) multi-series
// traces the evaluation harness (eval/harness) drives every sizing policy
// against, plus the exact ground truth every policy's sketch estimates are
// scored against.
package trace

import (
	"sort"
	"sync"
)

// Sample is one (timestamp, value) observation on a series -- self-mending's
// own (t, val) sample shape, scoped to one series. Value is the thing whose
// frequency distribution is being measured (matching self-mending-
// integration's topk_over_time: "the k sample values that occur most often
// in the range"), not a traffic volume.
type Sample struct {
	T     int64
	Value float64
}

// Trace holds a multi-series measurement trace: each series' own samples,
// already time-ordered (as a real per-series ingest stream would arrive).
type Trace struct {
	Series   map[string][]Sample
	Duration int64 // total span in ms; every sample's T is in [0, Duration)
	truthMu  sync.RWMutex
	truth    map[truthRange]map[float64]uint64
}

type truthRange struct {
	series     string
	mint, maxt int64
}

// SeriesIDs returns the trace's series names, sorted for deterministic
// iteration order across runs.
func (tr *Trace) SeriesIDs() []string {
	ids := make([]string, 0, len(tr.Series))
	for id := range tr.Series {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// TrueCounts returns the exact value->count histogram for series over
// [mint, maxt) -- the ground truth every sizing policy's sketch estimate is
// scored against, computed directly from the trace with no sketch involved.
// Samples within one series are time-ordered, so this binary-searches the
// range instead of scanning the whole series.
func (tr *Trace) TrueCounts(series string, mint, maxt int64) map[float64]uint64 {
	key := truthRange{series: series, mint: mint, maxt: maxt}
	tr.truthMu.RLock()
	cached := tr.truth[key]
	tr.truthMu.RUnlock()
	if cached != nil {
		return cached
	}
	samples := tr.Series[series]
	lo := sort.Search(len(samples), func(i int) bool { return samples[i].T >= mint })
	hi := sort.Search(len(samples), func(i int) bool { return samples[i].T >= maxt })
	counts := make(map[float64]uint64, hi-lo)
	for _, s := range samples[lo:hi] {
		counts[s.Value]++
	}
	tr.truthMu.Lock()
	if tr.truth == nil {
		tr.truth = make(map[truthRange]map[float64]uint64)
	}
	if existing := tr.truth[key]; existing != nil {
		counts = existing
	} else {
		tr.truth[key] = counts
	}
	tr.truthMu.Unlock()
	return counts
}

// TrueTopK returns series' true top-k values over [mint, maxt) by true
// count, highest first, ties broken by value ascending (so it's
// deterministic regardless of map iteration order).
func (tr *Trace) TrueTopK(series string, k int, mint, maxt int64) []ValueCount {
	counts := tr.TrueCounts(series, mint, maxt)
	out := make([]ValueCount, 0, len(counts))
	for v, c := range counts {
		out = append(out, ValueCount{Value: v, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	if len(out) > k {
		out = out[:k]
	}
	return out
}

// ValueCount is one (value, occurrence count) pair -- the common shape both
// ground truth and every policy's own top-k answer share, so metrics can
// compare them directly.
type ValueCount struct {
	Value float64
	Count uint64
}

// WindowIndex floors t onto a tumbling grid of the given width, origin 0 --
// matching self-mending's own window-index convention exactly (see
// tumbling_window.go's WindowedSeries.windowIndex), so query ranges built
// from window indices line up with the windows a sizing policy actually
// opened.
func WindowIndex(t, windowMS int64) int64 {
	idx := t / windowMS
	if t < 0 && t%windowMS != 0 {
		idx--
	}
	return idx
}

// WindowRange returns the [start, end) span of the tumbling window at the
// given index, origin 0.
func WindowRange(index, windowMS int64) (start, end int64) {
	start = index * windowMS
	return start, start + windowMS
}
