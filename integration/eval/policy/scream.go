package policy

import (
	"sort"
	"strconv"
	"sync"

	"github.com/froot-netsys/self-mending/baselines/scream"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// ScreamConfig configures the SCREAM-inspired sizing baseline (eval plan
// Figure 1, "Only for Top-K cases"): each of the trace's series plays the
// role of one fixed-threshold SCREAM heavy-hitter task.
//
// Every series gets its OWN scream.WindowPolicy. There is no memory sharing,
// admission, dropping, or competition between series in this evaluation.
//
// This does not reuse RunSelfMending's driver: even with per-series
// budgets, SCREAM's accuracy signal, admission control, and step-size
// bookkeeping are baselines/scream's own machinery, not an sm.AdaptPolicy
// TumblingWindowManager could host. It also does not reuse self-mending's
// own sketch -- scream.CountMinSketch is used throughout, matching
// baselines/scream's own stated design (see its doc.go: "the whole point
// of a baseline is to be a different system").
type ScreamConfig struct {
	WindowMS     int64
	Row          int
	InitialWidth int
	K            int     // top-k query size only; SCREAM adaptation does not consume it
	HHThreshold  float64 // fixed theta for SCREAM Equation 5; must be reported by evaluations
	Policy       scream.WindowPolicyConfig
}

// RunScream drives one scream.WindowPolicy per series, one tumbling window
// (SCREAM epoch) at a time, and returns a queryable Result. The legacy domains
// argument is retained for call-site compatibility but never enumerated;
// SCREAM's own threshold-crossing registry supplies its candidates.
//
// Nothing in one series' controller touches another's state. Each closed
// window's Equation 5 precision determines only that series' next width.
func RunScream(tr *trace.Trace, cfg ScreamConfig, _ map[string]int) (Result, error) {
	numWindows := int64(0)
	if cfg.WindowMS > 0 && tr.Duration > 0 {
		numWindows = (tr.Duration + cfg.WindowMS - 1) / cfg.WindowMS
	}

	mem := newMemoryTracker(cfg.Row, int(numWindows)) // no eviction: this driver retains every window for later querying (see doc)
	candidateMem := newMemoryTracker(1, int(numWindows))
	windows := make(map[string][]*scream.CountMinSketch, len(tr.Series))
	candidates := make(map[string][]map[string]struct{}, len(tr.Series))
	precisions := make(map[string][]float64, len(tr.Series))

	var wg sync.WaitGroup
	var resultMu sync.Mutex
	errCh := make(chan error, len(tr.Series))
	for _, series := range tr.SeriesIDs() {
		series := series
		wg.Add(1)
		go func() {
			defer wg.Done()
			controller := scream.NewWindowPolicy(cfg.Policy)
			width := cfg.InitialWidth
			if width <= 0 {
				width = cfg.Policy.MinWidth
			}
			for w := int64(0); w < numWindows; w++ {
				mint, maxt := trace.WindowRange(w, cfg.WindowMS)
				sk, err := scream.NewCountMinSketch(cfg.Row, width, evaluationSeed)
				if err != nil {
					errCh <- err
					return
				}
				windowCandidates := make(map[string]struct{})
				for _, samp := range samplesInWindow(tr.Series[series], mint, maxt) {
					key := formatValue(samp.Value)
					sk.Add(key, 1)
					if sk.Estimate(key) > cfg.HHThreshold {
						windowCandidates[key] = struct{}{}
					}
				}
				resultMu.Lock()
				windows[series] = append(windows[series], sk)
				candidates[series] = append(candidates[series], windowCandidates)
				resultMu.Unlock()
				mem.record(series, w, width)
				candidateMem.record(series, w, len(windowCandidates))
				precision := hhPrecision(sk, windowCandidates, cfg.HHThreshold)
				resultMu.Lock()
				precisions[series] = append(precisions[series], precision)
				resultMu.Unlock()
				width = controller.NextWidth(width, precision)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return nil, err
	}

	return &screamResult{windows: windows, candidates: candidates, precisions: precisions, mem: mem, candidateMem: candidateMem, windowMS: cfg.WindowMS}, nil
}

// samplesInWindow returns the subset of a series' (time-ordered) samples
// falling in [mint, maxt).
func samplesInWindow(samples []trace.Sample, mint, maxt int64) []trace.Sample {
	lo := sort.Search(len(samples), func(i int) bool { return samples[i].T >= mint })
	hi := sort.Search(len(samples), func(i int) bool { return samples[i].T >= maxt })
	return samples[lo:hi]
}

// hhPrecision supplies Equation 5 with the complete detected set above the
// fixed task threshold. The threshold never depends on sketch estimates.
func hhPrecision(sk *scream.CountMinSketch, candidates map[string]struct{}, threshold float64) float64 {
	type candidate struct {
		value, estimate float64
	}
	cands := make([]candidate, 0, len(candidates))
	for key := range candidates {
		if est := sk.Estimate(key); est > 0 {
			v, err := strconv.ParseFloat(key, 64)
			if err == nil {
				cands = append(cands, candidate{v, est})
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].estimate > cands[j].estimate })

	detected := make([]string, 0, len(cands))
	for _, c := range cands {
		if c.estimate <= threshold {
			continue
		}
		detected = append(detected, formatValue(c.value))
	}
	return scream.EstimateHHPrecision(sk, detected, threshold)
}

type screamResult struct {
	windows      map[string][]*scream.CountMinSketch // per series, index = window index
	candidates   map[string][]map[string]struct{}
	precisions   map[string][]float64
	mem          *memoryTracker
	candidateMem *memoryTracker
	windowMS     int64
}

// windowsInRange returns series' retained window sketches overlapping
// [mint, maxt).
func (r *screamResult) windowsInRange(series string, mint, maxt int64) []*scream.CountMinSketch {
	all := r.windows[series]
	if len(all) == 0 {
		return nil
	}
	lo := trace.WindowIndex(mint, r.windowMS)
	hi := trace.WindowIndex(maxt-1, r.windowMS)
	if lo < 0 {
		lo = 0
	}
	if hi >= int64(len(all)) {
		hi = int64(len(all)) - 1
	}
	var out []*scream.CountMinSketch
	for idx := lo; idx <= hi; idx++ {
		if sk := all[idx]; sk != nil {
			out = append(out, sk)
		}
	}
	return out
}

func (r *screamResult) Estimate(series string, value float64, mint, maxt int64) (float64, bool) {
	got, ok := r.EstimateMany(series, []float64{value}, mint, maxt)
	return got[value], ok
}

func (r *screamResult) EstimateMany(series string, values []float64, mint, maxt int64) (map[float64]float64, bool) {
	sketches := r.windowsInRange(series, mint, maxt)
	if len(sketches) == 0 {
		return nil, false
	}
	out := make(map[float64]float64, len(values))
	for _, value := range values {
		est, err := scream.Merge(sketches, formatValue(value))
		if err != nil {
			return nil, false
		}
		out[value] = est
	}
	return out, true
}

func (r *screamResult) TopK(series string, k int, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, k, 0, mint, maxt)
}

func (r *screamResult) HeavyHitters(series string, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	return r.rankCandidates(series, -1, theta, mint, maxt)
}

func (r *screamResult) rankCandidates(series string, k int, theta float64, mint, maxt int64) ([]trace.ValueCount, bool) {
	sketches := r.windowsInRange(series, mint, maxt)
	if len(sketches) == 0 {
		return nil, false
	}
	keys := make(map[string]struct{})
	lo := trace.WindowIndex(mint, r.windowMS)
	hi := trace.WindowIndex(maxt-1, r.windowMS)
	for idx := lo; idx <= hi && idx < int64(len(r.candidates[series])); idx++ {
		if idx < 0 {
			continue
		}
		for key := range r.candidates[series][idx] {
			keys[key] = struct{}{}
		}
	}
	out := make([]trace.ValueCount, 0, len(keys))
	for key := range keys {
		est, err := scream.Merge(sketches, key)
		if err != nil || est <= theta {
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

func (r *screamResult) Memory() (total, peak float64) { return r.mem.stats() }
func (r *screamResult) MemoryInRange(series string, mint, maxt int64) float64 {
	if maxt <= mint {
		return 0
	}
	return r.mem.inWindowRange(series, trace.WindowIndex(mint, r.windowMS), trace.WindowIndex(maxt-1, r.windowMS)+1)
}
func (r *screamResult) CandidateMemory() (total, peak float64) { return r.candidateMem.stats() }
func (r *screamResult) EstimatedHHPrecision(series string, mint, maxt int64) (float64, bool) {
	lo := trace.WindowIndex(mint, r.windowMS)
	hi := trace.WindowIndex(maxt-1, r.windowMS)
	if lo != hi || lo < 0 || lo >= int64(len(r.precisions[series])) {
		return 0, false
	}
	return r.precisions[series][lo], true
}

func (r *screamResult) EstimatedErrorBound(string, int64, int64) (float64, bool) {
	return 0, false
}

func (r *screamResult) Close() error { return nil } // no pooled resources to release (see doc.go)
