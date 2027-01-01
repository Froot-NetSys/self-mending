package policy

import (
	"errors"
	"math"
	"sort"
	"strconv"

	sm "github.com/froot-netsys/self-mending"
	"github.com/froot-netsys/self-mending/baselines/scream"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// FixedSizedConfig configures the plain, fixed-width Count-Min Sketch
// baseline. Each series owns one ordinary CMS per tumbling window. Unlike the
// Self-MeNDing runner, this baseline has no split sub-sketches, unseen-error
// state, expandable routing, or adaptation callback.
type FixedSizedConfig struct {
	WindowMS     int64
	Row          int
	Col          int
	Retain       int
	HeavyHitters int
}

type fixedSizedWindow struct {
	sketch     *scream.CountMinSketch
	candidates []string
}

// RunFixedSized builds a genuinely plain CMS baseline. The standard CMS
// implementation lives in baselines/scream, but none of SCREAM's allocator or
// accuracy-controller machinery is used here.
func RunFixedSized(tr *trace.Trace, cfg FixedSizedConfig) (Result, error) {
	if tr == nil {
		return nil, errors.New("fixed-sized: trace is nil")
	}
	if cfg.WindowMS <= 0 || cfg.Row <= 0 || cfg.Col <= 0 {
		return nil, errors.New("fixed-sized: window, row, and col must be positive")
	}

	numWindows := int64(0)
	if tr.Duration > 0 {
		numWindows = (tr.Duration + cfg.WindowMS - 1) / cfg.WindowMS
	}
	retain := cfg.Retain
	if retain < 0 {
		retain = 0
	}
	mem := newMemoryTracker(cfg.Row, retain)
	candidateMem := newMemoryTracker(1, retain)
	windows := make(map[string][]*fixedSizedWindow, len(tr.Series))

	for _, series := range tr.SeriesIDs() {
		seriesWindows := make([]*fixedSizedWindow, numWindows)
		for w := int64(0); w < numWindows; w++ {
			mint, maxt := trace.WindowRange(w, cfg.WindowMS)
			// Use the same standard-CMS implementation and hash seed as SCREAM,
			// so differences between them come from width decisions rather than
			// a favorable collision layout for one baseline.
			sketch, err := scream.NewCountMinSketch(cfg.Row, cfg.Col, evaluationSeed)
			if err != nil {
				return nil, err
			}
			heap := sm.NewTopKHeap(cfg.HeavyHitters)
			for _, sample := range samplesInWindow(tr.Series[series], mint, maxt) {
				key := formatValue(sample.Value)
				sketch.Add(key, 1)
				heap.Offer(key, sketch.Estimate(key))
			}
			snapshot := heap.Snapshot()
			keys := make([]string, len(snapshot))
			for i := range snapshot {
				keys[i] = snapshot[i].Key
			}
			seriesWindows[w] = &fixedSizedWindow{sketch: sketch, candidates: keys}
			mem.record(series, w, cfg.Col)
			candidateMem.record(series, w, len(keys))
		}

		// Match TumblingWindowManager's live depth: Retain closed windows plus
		// the current one. Older windows are no longer queryable.
		keep := retain + 1
		if keep < len(seriesWindows) {
			for i := 0; i < len(seriesWindows)-keep; i++ {
				seriesWindows[i] = nil
			}
		}
		windows[series] = seriesWindows
	}

	return &fixedSizedResult{
		windows: windows, mem: mem, candidateMem: candidateMem,
		windowMS: cfg.WindowMS, rows: cfg.Row,
	}, nil
}

type fixedSizedResult struct {
	windows      map[string][]*fixedSizedWindow
	mem          *memoryTracker
	candidateMem *memoryTracker
	windowMS     int64
	rows         int
}

func (r *fixedSizedResult) windowsInRange(series string, mint, maxt int64) ([]*fixedSizedWindow, bool) {
	all, exists := r.windows[series]
	if !exists || maxt <= mint || len(all) == 0 {
		return nil, false
	}
	lo := trace.WindowIndex(mint, r.windowMS)
	hi := trace.WindowIndex(maxt-1, r.windowMS)
	if lo < 0 || hi >= int64(len(all)) {
		return nil, false
	}
	out := make([]*fixedSizedWindow, 0, hi-lo+1)
	for idx := lo; idx <= hi; idx++ {
		if all[idx] == nil {
			return nil, false
		}
		out = append(out, all[idx])
	}
	return out, len(out) > 0
}

func (r *fixedSizedResult) estimateKey(windows []*fixedSizedWindow, key string) float64 {
	rowTotals := make([]float64, r.rows)
	for _, window := range windows {
		for row, value := range window.sketch.RowEstimates(key) {
			rowTotals[row] += value
		}
	}
	estimate := math.MaxFloat64
	for _, value := range rowTotals {
		if value < estimate {
			estimate = value
		}
	}
	return estimate
}

func (r *fixedSizedResult) Estimate(series string, value float64, mint, maxt int64) (float64, bool) {
	got, ok := r.EstimateMany(series, []float64{value}, mint, maxt)
	return got[value], ok
}

func (r *fixedSizedResult) EstimateMany(series string, values []float64, mint, maxt int64) (map[float64]float64, bool) {
	windows, ok := r.windowsInRange(series, mint, maxt)
	if !ok {
		return nil, false
	}
	out := make(map[float64]float64, len(values))
	for _, value := range values {
		out[value] = r.estimateKey(windows, formatValue(value))
	}
	return out, true
}

func (r *fixedSizedResult) TopK(series string, k int, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, k, 0, mint, maxt)
}

func (r *fixedSizedResult) HeavyHitters(series string, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, -1, theta, mint, maxt)
}

func (r *fixedSizedResult) rankCandidates(series string, k int, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	windows, ok := r.windowsInRange(series, mint, maxt)
	if !ok {
		return nil, false
	}
	keys := make(map[string]struct{})
	for _, window := range windows {
		for _, key := range window.candidates {
			keys[key] = struct{}{}
		}
	}
	out := make([]trace.ValueCount, 0, len(keys))
	for key := range keys {
		estimate := r.estimateKey(windows, key)
		if estimate <= theta {
			continue
		}
		value, err := strconv.ParseFloat(key, 64)
		if err == nil {
			out = append(out, trace.ValueCount{Value: value, Count: uint64(estimate)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	if k >= 0 && len(out) > k {
		out = out[:k]
	}
	return out, true
}

func (r *fixedSizedResult) Memory() (float64, float64) { return r.mem.stats() }
func (r *fixedSizedResult) MemoryInRange(series string, mint, maxt int64) float64 {
	if maxt <= mint {
		return 0
	}
	return r.mem.inWindowRange(series, trace.WindowIndex(mint, r.windowMS), trace.WindowIndex(maxt-1, r.windowMS)+1)
}
func (r *fixedSizedResult) CandidateMemory() (float64, float64) { return r.candidateMem.stats() }
func (r *fixedSizedResult) EstimatedHHPrecision(string, int64, int64) (float64, bool) {
	return 0, false
}
func (r *fixedSizedResult) EstimatedErrorBound(string, int64, int64) (float64, bool) {
	return 0, false
}
func (r *fixedSizedResult) Close() error { return nil }
