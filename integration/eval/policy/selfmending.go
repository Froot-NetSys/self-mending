package policy

import (
	"sort"
	"strconv"
	"sync"

	sm "github.com/froot-netsys/self-mending"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// SelfMendingConfig configures a TumblingWindowManager-backed simulation:
// the shared driver behind Self-MeNDing and the true-error controller, which
// differ only in which sm.AdaptPolicy is plugged in. The plain fixed-sized
// baseline and SCREAM use their own drivers.
type SelfMendingConfig struct {
	WindowMS        int64
	Row             int
	InitCol         int
	MaxCol          int
	Retain          int
	GlobalMinCMSCol int
	HeavyHitters    int
}

// evaluationSeed is shared by every policy. splitSeed is additional state
// intrinsic to Self-MeNDing's two-way routing.
const (
	evaluationSeed       uint64 = 0x9e3779b185ebca77
	selfMendingSplitSeed uint32 = 0xa0761d65
)

// RunSelfMending drives one TumblingWindowManager PER SERIES in tr (not one
// manager shared across all series), inserting each series' samples in its
// own time order, and returns a queryable Result.
//
// One manager per series -- rather than one manager holding every series,
// which self-mending's own map-of-series design would also support just
// fine -- exists because AdaptPolicy carries no series identity
// (WindowStats has no series field: a shared manager applies the exact same
// AdaptPolicy value to every series it holds, uniformly). That is fine for
// Self-MeNDing's own default, but the true-error controller (trueerror.go) is
// bound to one specific series and needs a private manager reference to
// query back into -- so adapt is a per-series factory, and every policy in
// this package goes through the same per-series-manager path for
// consistency rather than special-casing true-error alone.
//
// The legacy domains argument is retained for call-site compatibility, but
// queries intentionally do not enumerate it: each window's TopKHeap supplies
// this runner's own candidates.
func RunSelfMending(tr *trace.Trace, cfg SelfMendingConfig, adapt func(series string) sm.AdaptPolicy, _ map[string]int) (Result, error) {
	mgrs := make(map[string]*sm.TumblingWindowManager, len(tr.Series))
	var mgrsMu sync.Mutex
	mem := newMemoryTracker(cfg.Row, cfg.Retain)
	candidates := newMemoryTracker(1, cfg.Retain)

	var wg sync.WaitGroup
	errCh := make(chan error, len(tr.Series))
	for _, series := range tr.SeriesIDs() {
		series := series
		wg.Add(1)
		go func() {
			defer wg.Done()
			tc := sm.TumblingConfig{
				WindowSize:      cfg.WindowMS,
				Row:             cfg.Row,
				Seed:            evaluationSeed,
				SplitSeed:       selfMendingSplitSeed,
				InitCol:         cfg.InitCol,
				MaxCol:          cfg.MaxCol,
				Retain:          cfg.Retain,
				GlobalMinCMSCol: cfg.GlobalMinCMSCol,
				Adapt:           adapt(series),
				HeavyHitters:    cfg.HeavyHitters,
			}
			mgr, err := sm.NewTumblingWindowManager(tc)
			if err != nil {
				errCh <- err
				return
			}
			// The true-error controller needs to query the very manager it is
			// installed into, from inside its own NextCol callback -- see
			// trueerror.go's doc for why AdaptPolicy's interface leaves no
			// other way to give it one.
			if te, ok := tc.Adapt.(*TrueErrorPolicy); ok {
				te.Bind(mgr)
			}
			mgrsMu.Lock()
			mgrs[series] = mgr
			mgrsMu.Unlock()

			opened := false
			var lastIndex int64
			for _, samp := range tr.Series[series] {
				idx := trace.WindowIndex(samp.T, cfg.WindowMS)
				if err := mgr.Insert(series, samp.T, samp.Value); err != nil {
					errCh <- err
					return
				}
				// Record each window's width exactly once, the first time a
				// sample lands in it -- a window's width never changes after
				// it opens (adaptation only picks the NEXT window's width), so
				// this fully captures the series' width history.
				if !opened || idx != lastIndex {
					if stats, ok := mgr.WindowStatsAt(series, samp.T); ok {
						mem.record(series, stats.Index, stats.Col)
					}
					lastIndex = idx
					opened = true
				}
			}
			for w := int64(0); w*cfg.WindowMS < tr.Duration; w++ {
				if top, ok := mgr.TopKAt(series, cfg.HeavyHitters, w*cfg.WindowMS); ok {
					candidates.record(series, w, len(top))
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		for _, mgr := range mgrs {
			_ = mgr.Free()
		}
		return nil, err
	}

	return &selfMendingResult{mgrs: mgrs, mem: mem, candidates: candidates, heavyHitters: cfg.HeavyHitters, windowMS: cfg.WindowMS}, nil
}

type selfMendingResult struct {
	mgrs         map[string]*sm.TumblingWindowManager
	mem          *memoryTracker
	candidates   *memoryTracker
	heavyHitters int
	windowMS     int64
}

func (r *selfMendingResult) Estimate(series string, value float64, mint, maxt int64) (float64, bool) {
	got, ok := r.EstimateMany(series, []float64{value}, mint, maxt)
	return got[value], ok
}

func (r *selfMendingResult) EstimateMany(series string, values []float64, mint, maxt int64) (map[float64]float64, bool) {
	mgr := r.mgrs[series]
	merged, ok := mergeHalfOpenRange(mgr, series, mint, maxt)
	if !ok || !merged.HasSketch {
		return nil, false
	}
	defer merged.Sketch.FreeCountSketch()
	out := make(map[float64]float64, len(values))
	for _, value := range values {
		out[value] = merged.Sketch.EstimateString(formatValue(value))
	}
	return out, true
}

func (r *selfMendingResult) TopK(series string, k int, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, k, 0, mint, maxt)
}

func (r *selfMendingResult) HeavyHitters(series string, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, -1, theta, mint, maxt)
}

func (r *selfMendingResult) rankCandidates(series string, k int, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	mgr := r.mgrs[series]
	merged, ok := mergeHalfOpenRange(mgr, series, mint, maxt)
	if !ok || !merged.HasSketch {
		return nil, false
	}
	defer merged.Sketch.FreeCountSketch()

	keys := make(map[string]struct{})
	first := trace.WindowIndex(mint, r.windowMS)
	last := trace.WindowIndex(maxt-1, r.windowMS)
	for w := first; w <= last; w++ {
		for _, item := range mustTopKAt(mgr, series, r.heavyHitters, w*r.windowMS) {
			keys[item.Key] = struct{}{}
		}
	}
	out := make([]trace.ValueCount, 0, len(keys))
	for key := range keys {
		est := merged.Sketch.EstimateString(key)
		if est <= theta {
			continue
		}
		v, err := strconv.ParseFloat(key, 64)
		if err == nil {
			out = append(out, trace.ValueCount{Value: v, Count: uint64(est)})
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

// mergeHalfOpenRange adapts this package's [mint, maxt) Result contract to
// self-mending's inclusive [mint, maxt] MergeRange API. In particular, a query
// ending exactly at a tumbling-window boundary must not include the following
// window. Validate the range before subtracting one to avoid underflow and to
// make empty ranges consistently uncovered.
func mergeHalfOpenRange(mgr *sm.TumblingWindowManager, series string, mint, maxt int64) (sm.MergedRange, bool) {
	if mgr == nil || maxt <= mint {
		return sm.MergedRange{}, false
	}
	return mgr.MergeRange(series, mint, maxt-1)
}

func mustTopKAt(mgr *sm.TumblingWindowManager, series string, k int, t int64) []sm.KeyCount {
	top, _ := mgr.TopKAt(series, k, t)
	return top
}

func (r *selfMendingResult) Memory() (total, peak float64) { return r.mem.stats() }
func (r *selfMendingResult) MemoryInRange(series string, mint, maxt int64) float64 {
	if maxt <= mint {
		return 0
	}
	return r.mem.inWindowRange(series, trace.WindowIndex(mint, r.windowMS), trace.WindowIndex(maxt-1, r.windowMS)+1)
}
func (r *selfMendingResult) CandidateMemory() (total, peak float64) { return r.candidates.stats() }
func (r *selfMendingResult) EstimatedHHPrecision(string, int64, int64) (float64, bool) {
	return 0, false
}
func (r *selfMendingResult) EstimatedErrorBound(string, int64, int64) (float64, bool) {
	return 0, false
}

func (r *selfMendingResult) Close() error {
	var firstErr error
	for _, mgr := range r.mgrs {
		if err := mgr.Free(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// formatValue matches self-mending's own defaultKeyFunc exactly
// (strconv.FormatFloat(val, 'g', -1, 64)) -- the key tumbling windows were
// actually built from -- so a value queried here always maps to the cell
// the insert side used.
func formatValue(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Const returns an adapt factory that uses the same AdaptPolicy value for
// every series -- useful when a policy is stateless and doesn't need to know
// which series it sizes.
func Const(p sm.AdaptPolicy) func(string) sm.AdaptPolicy {
	return func(string) sm.AdaptPolicy { return p }
}
