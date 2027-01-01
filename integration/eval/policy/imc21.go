package policy

import (
	"errors"
	"math"
	"sort"
	"strconv"

	sm "github.com/froot-netsys/self-mending"
	imc21 "github.com/froot-netsys/self-mending/baselines/imc21"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// IMC21Config configures the fixed-size CMS plus the posterior,
// batch error estimator from Chen et al. (IMC 2021), Algorithm 1.
type IMC21Config struct {
	WindowMS     int64
	Row          int
	Col          int
	Retain       int
	HeavyHitters int
	Delta        float64 // failure probability; confidence is 1-Delta
}

type imc21Window struct {
	sketch     *imc21.CountMinSketch
	candidates []string
}

// RunIMC21 builds one ordinary fixed-width CMS per series/window.
// The error bound itself is computed only when a completed query range is
// requested, from the counter-wise merged batch.
func RunIMC21(tr *trace.Trace, cfg IMC21Config) (Result, error) {
	if tr == nil {
		return nil, errors.New("imc21: trace is nil")
	}
	if cfg.WindowMS <= 0 || cfg.Row <= 0 || cfg.Col <= 0 {
		return nil, errors.New("imc21: window, row, and col must be positive")
	}
	if cfg.Delta <= 0 || cfg.Delta >= 1 || math.IsNaN(cfg.Delta) {
		return nil, errors.New("imc21: delta must be in (0,1)")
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
	windows := make(map[string][]*imc21Window, len(tr.Series))

	for _, series := range tr.SeriesIDs() {
		seriesWindows := make([]*imc21Window, numWindows)
		for window := int64(0); window < numWindows; window++ {
			mint, maxt := trace.WindowRange(window, cfg.WindowMS)
			sketch, err := imc21.NewCountMinSketch(cfg.Row, cfg.Col, evaluationSeed)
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
			seriesWindows[window] = &imc21Window{sketch: sketch, candidates: keys}
			mem.record(series, window, cfg.Col)
			candidateMem.record(series, window, len(keys))
		}
		keep := retain + 1
		if keep < len(seriesWindows) {
			for i := 0; i < len(seriesWindows)-keep; i++ {
				seriesWindows[i] = nil
			}
		}
		windows[series] = seriesWindows
	}

	return &imc21Result{
		windows: windows, mem: mem, candidateMem: candidateMem,
		windowMS: cfg.WindowMS, delta: cfg.Delta,
	}, nil
}

type imc21Result struct {
	windows      map[string][]*imc21Window
	mem          *memoryTracker
	candidateMem *memoryTracker
	windowMS     int64
	delta        float64
}

func (r *imc21Result) windowsInRange(series string, mint, maxt int64) ([]*imc21Window, bool) {
	all, exists := r.windows[series]
	if !exists || maxt <= mint || len(all) == 0 {
		return nil, false
	}
	lo := trace.WindowIndex(mint, r.windowMS)
	hi := trace.WindowIndex(maxt-1, r.windowMS)
	if lo < 0 || hi >= int64(len(all)) {
		return nil, false
	}
	out := make([]*imc21Window, 0, hi-lo+1)
	for index := lo; index <= hi; index++ {
		if all[index] == nil {
			return nil, false
		}
		out = append(out, all[index])
	}
	return out, len(out) > 0
}

func sketchesFromIMC21Windows(windows []*imc21Window) []*imc21.CountMinSketch {
	sketches := make([]*imc21.CountMinSketch, len(windows))
	for i, window := range windows {
		sketches[i] = window.sketch
	}
	return sketches
}

func (r *imc21Result) Estimate(series string, value float64, mint, maxt int64) (float64, bool) {
	got, ok := r.EstimateMany(series, []float64{value}, mint, maxt)
	return got[value], ok
}

func (r *imc21Result) EstimateMany(series string, values []float64, mint, maxt int64) (map[float64]float64, bool) {
	windows, ok := r.windowsInRange(series, mint, maxt)
	if !ok {
		return nil, false
	}
	sketches := sketchesFromIMC21Windows(windows)
	out := make(map[float64]float64, len(values))
	for _, value := range values {
		estimate, err := imc21.BatchEstimate(sketches, formatValue(value))
		if err != nil {
			return nil, false
		}
		out[value] = estimate
	}
	return out, true
}

func (r *imc21Result) TopK(series string, k int, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, k, 0, mint, maxt)
}

func (r *imc21Result) HeavyHitters(series string, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, -1, theta, mint, maxt)
}

func (r *imc21Result) rankCandidates(series string, k int, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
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
	sketches := sketchesFromIMC21Windows(windows)
	out := make([]trace.ValueCount, 0, len(keys))
	for key := range keys {
		estimate, err := imc21.BatchEstimate(sketches, key)
		if err != nil || estimate <= theta {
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

func (r *imc21Result) Memory() (float64, float64) { return r.mem.stats() }
func (r *imc21Result) MemoryInRange(series string, mint, maxt int64) float64 {
	if maxt <= mint {
		return 0
	}
	return r.mem.inWindowRange(series, trace.WindowIndex(mint, r.windowMS), trace.WindowIndex(maxt-1, r.windowMS)+1)
}
func (r *imc21Result) CandidateMemory() (float64, float64) {
	return r.candidateMem.stats()
}
func (r *imc21Result) EstimatedHHPrecision(string, int64, int64) (float64, bool) {
	return 0, false
}
func (r *imc21Result) EstimatedErrorBound(series string, mint, maxt int64) (float64, bool) {
	windows, ok := r.windowsInRange(series, mint, maxt)
	if !ok {
		return 0, false
	}
	bound, err := imc21.BatchErrorBound(sketchesFromIMC21Windows(windows), r.delta)
	return bound, err == nil
}
func (r *imc21Result) Close() error { return nil }
