// Package harness orchestrates the evaluation plan's Figure 1 (accuracy-
// memory tradeoff): running every eval/policy strategy across a sweep of
// memory-budget settings against one trace, and scoring each with
// eval/metrics, producing the flat result table the figure itself is
// plotted from.
package harness

import (
	"fmt"

	sm "github.com/froot-netsys/self-mending"
	"github.com/froot-netsys/self-mending/baselines/scream"

	"github.com/froot-netsys/self-mending/integration/eval/metrics"
	"github.com/froot-netsys/self-mending/integration/eval/policy"
	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// PolicyNames are the sizing and posterior-estimation baselines the eval plan
// compares in Figure 1, in a fixed, stable order.
var PolicyNames = []string{"self-mending", "fixed-sized", "true-error", "imc21", "scream"}

// Config holds the trace and the knobs every policy in one Figure 1 run is
// scored under.
type Config struct {
	Trace   *trace.Trace
	Domains map[string]int // each series' value-domain size

	WindowMS     int64
	Row          int // sketch hash rows, shared across every policy
	K            int // top-k size for the generic point-query baselines
	HeavyHitters int // per-window heap capacity for Self-MeNDing-family runners
	// FrequencyQueryKeys controls deterministic uniform point queries from
	// each synthetic series' declared universe. The same keys are used for
	// every policy and budget.
	FrequencyQueryKeys int
	FrequencyQuerySeed uint64

	// HHPrecisionTarget is the shared objective drawn on the threshold-HH
	// comparison. SCREAM uses it as its native Equation 5 controller target;
	// Self-MeNDing retains its native unseen-error controller and is evaluated
	// against the same achieved-precision objective.
	HHPrecisionTarget float64
	ScreamHHThreshold float64
	IMC21Delta        float64 // failure probability for the IMC21 batch bound

	// QueryWindowCounts are how many consecutive tumbling windows each
	// scored query range spans, e.g. [1, 4, 16] -- the evaluation plan's
	// own "query ranges containing different numbers of consecutive
	// windows." Every eligible aligned rolling endpoint is scored.
	QueryWindowCounts []int
}

// retain sizes retention to comfortably exceed the whole trace's window
// count, so every in-trace query range this Config will ever be scored
// over is always fully covered by every self-mending-backed policy (see
// eval/policy/selfmending_test.go's own note on why an under-sized Retain
// silently looks like a correctness bug rather than an uncovered range).
func (c Config) retain() int {
	return int(c.Trace.Duration/c.WindowMS) + 2
}

// BudgetLevel is one point on the accuracy-memory sweep: a shared per-window
// width cap paired with a relative-error target (see runAllPolicies). Actual
// achieved memory -- what
// Figure 1 actually plots on its X axis -- comes from each policy's own
// Result.Memory() after running, not from this nominal value; sweeping Col
// is simply how this harness produces a range of different achieved-memory
// points to plot, matching the eval plan's own "memory should vary" note.
type BudgetLevel struct {
	Name                string
	Col                 int
	RelativeErrorTarget float64
}

// Row is one (policy, budget, series, query range) scored result -- one
// data point of the Figure 1 table.
type Row struct {
	Policy         string
	Task           string
	Budget         string
	Series         string
	QueryWindows   int
	QueryEndWindow int
	metrics.Row
	TotalMemory             float64 // queried series/range counter cells
	PeakMemory              float64 // whole-run retained counter-cell peak
	CandidateEntries        float64
	PeakCandidateEntries    float64
	EstimatedHHPrecision    float64
	HasEstimatedHHPrecision bool
	EstimatedErrorBound     float64
	HasEstimatedErrorBound  bool
	ActualErrorBound        float64
	ErrorBoundCoverage      float64
	HasErrorBoundEvaluation bool
	IMC21Delta              float64
	RelativeErrorTarget     float64
	HHPrecisionTarget       float64
}

// RunFigure1 runs every policy at every budget level against
// cfg.Trace, scoring every series over every configured query-window-count
// at every eligible aligned rolling endpoint, and returns the flat
// result table.
func RunFigure1(cfg Config, budgets []BudgetLevel) ([]Row, error) {
	type budgetResult struct {
		index int
		rows  []Row
		err   error
	}
	ch := make(chan budgetResult, len(budgets))
	for i, b := range budgets {
		go func(i int, b BudgetLevel) {
			rows, err := runBudget(cfg, b)
			ch <- budgetResult{index: i, rows: rows, err: err}
		}(i, b)
	}
	perBudget := make([][]Row, len(budgets))
	var firstErr error
	for range budgets {
		got := <-ch
		if got.err != nil && firstErr == nil {
			firstErr = fmt.Errorf("budget %q: %w", budgets[got.index].Name, got.err)
		}
		perBudget[got.index] = got.rows
	}
	if firstErr != nil {
		return nil, firstErr
	}
	var out []Row
	for _, rows := range perBudget {
		out = append(out, rows...)
	}
	return out, nil
}

func runBudget(cfg Config, b BudgetLevel) ([]Row, error) {
	results, err := runAllPolicies(cfg, b)
	if err != nil {
		return nil, err
	}
	var out []Row
	imc21Delta := cfg.IMC21Delta
	if imc21Delta <= 0 {
		imc21Delta = 0.05
	}
	for _, name := range PolicyNames {
		res := results[name]
		if res == nil {
			continue
		}
		func() {
			defer res.Close()
			_, peak := res.Memory()
			candidates, peakCandidates := res.CandidateMemory()
			for _, series := range cfg.Trace.SeriesIDs() {
				for _, wc := range cfg.QueryWindowCounts {
					for endWindow := wc; int64(endWindow)*cfg.WindowMS <= cfg.Trace.Duration; endWindow++ {
						maxt := int64(endWindow) * cfg.WindowMS
						mint := maxt - int64(wc)*cfg.WindowMS
						queryMemory := res.MemoryInRange(series, mint, maxt)
						estimatedBound, hasEstimatedBound := res.EstimatedErrorBound(series, mint, maxt)
						actualBound, boundCoverage, hasBoundEvaluation := 0.0, 0.0, false
						if hasEstimatedBound {
							actualBound, boundCoverage, hasBoundEvaluation = metrics.ScoreErrorBound(res, cfg.Trace, series, imc21Delta, estimatedBound, mint, maxt)
						}
						var mr metrics.Row
						var ok bool
						if name == "scream" {
							mr, ok = metrics.ScoreTopK(res, cfg.Trace, series, cfg.K, mint, maxt)
						} else {
							queryKeys := cfg.FrequencyQueryKeys
							if queryKeys <= 0 {
								queryKeys = 1000
							}
							mr, ok = metrics.ScoreSampled(res, cfg.Trace, series, cfg.K, cfg.Domains[series], queryKeys, cfg.FrequencyQuerySeed, mint, maxt)
						}
						if ok {
							out = append(out, Row{Policy: name, Task: "top-k", Budget: b.Name, Series: series, QueryWindows: wc, QueryEndWindow: endWindow, Row: mr, TotalMemory: queryMemory, PeakMemory: peak, CandidateEntries: candidates, PeakCandidateEntries: peakCandidates, EstimatedErrorBound: estimatedBound, HasEstimatedErrorBound: hasEstimatedBound, ActualErrorBound: actualBound, ErrorBoundCoverage: boundCoverage, HasErrorBoundEvaluation: hasBoundEvaluation, IMC21Delta: imc21Delta, RelativeErrorTarget: b.RelativeErrorTarget, HHPrecisionTarget: cfg.HHPrecisionTarget})
						}
						if mr, ok := metrics.ScoreThresholdHH(res, cfg.Trace, series, cfg.ScreamHHThreshold, mint, maxt); ok {
							estimated, hasEstimated := res.EstimatedHHPrecision(series, mint, maxt)
							out = append(out, Row{Policy: name, Task: "threshold-hh", Budget: b.Name, Series: series, QueryWindows: wc, QueryEndWindow: endWindow, Row: mr, TotalMemory: queryMemory, PeakMemory: peak, CandidateEntries: candidates, PeakCandidateEntries: peakCandidates, EstimatedHHPrecision: estimated, HasEstimatedHHPrecision: hasEstimated, EstimatedErrorBound: estimatedBound, HasEstimatedErrorBound: hasEstimatedBound, ActualErrorBound: actualBound, ErrorBoundCoverage: boundCoverage, HasErrorBoundEvaluation: hasBoundEvaluation, IMC21Delta: imc21Delta, RelativeErrorTarget: b.RelativeErrorTarget, HHPrecisionTarget: cfg.HHPrecisionTarget})
						}
					}
				}
			}
		}()
	}
	return out, nil
}

func runAllPolicies(cfg Config, b BudgetLevel) (map[string]policy.Result, error) {
	if b.RelativeErrorTarget <= 0 {
		return nil, fmt.Errorf("relative-error target must be positive")
	}
	if cfg.HHPrecisionTarget <= 0 || cfg.HHPrecisionTarget > 1 {
		return nil, fmt.Errorf("HH precision target must be in (0,1]")
	}
	smCfg := policy.SelfMendingConfig{
		WindowMS: cfg.WindowMS, Row: cfg.Row, InitCol: b.Col, MaxCol: b.Col,
		Retain: cfg.retain(), GlobalMinCMSCol: minInt(b.Col, 8), HeavyHitters: cfg.HeavyHitters,
	}

	hhTarget := cfg.HHPrecisionTarget
	screamCfg := policy.ScreamConfig{
		WindowMS: cfg.WindowMS, Row: cfg.Row, InitialWidth: b.Col, K: cfg.K, HHThreshold: cfg.ScreamHHThreshold,
		Policy: scream.WindowPolicyConfig{
			MinWidth: maxInt(cfg.Row, 8), MaxWidth: b.Col,
			AccuracyLow: hhTarget, AccuracyHigh: hhTarget,
			InitialStep: maxInt(1, b.Col/8),
		},
	}
	imc21Delta := cfg.IMC21Delta
	if imc21Delta <= 0 {
		imc21Delta = 0.05
	}
	imc21Cfg := policy.IMC21Config{
		WindowMS: cfg.WindowMS, Row: cfg.Row, Col: b.Col,
		Retain: cfg.retain(), HeavyHitters: cfg.HeavyHitters, Delta: imc21Delta,
	}
	type completed struct {
		name string
		res  policy.Result
		err  error
	}
	jobs := []struct {
		name string
		run  func() (policy.Result, error)
	}{
		{"self-mending", func() (policy.Result, error) {
			return policy.RunSelfMending(cfg.Trace, smCfg, policy.Const(policy.NewRelativeErrorController(b.RelativeErrorTarget, 0.25, 4)), cfg.Domains)
		}},
		{"fixed-sized", func() (policy.Result, error) {
			return policy.RunFixedSized(cfg.Trace, policy.FixedSizedConfig{
				WindowMS: cfg.WindowMS, Row: cfg.Row, Col: b.Col,
				Retain: cfg.retain(), HeavyHitters: cfg.HeavyHitters,
			})
		}},
		{"true-error", func() (policy.Result, error) {
			return policy.RunSelfMending(cfg.Trace, smCfg, func(series string) sm.AdaptPolicy {
				inner := policy.NewRelativeErrorController(b.RelativeErrorTarget, 0.25, 4)
				return policy.NewTrueErrorPolicy(inner, series, cfg.Trace, cfg.WindowMS)
			}, cfg.Domains)
		}},
		{"imc21", func() (policy.Result, error) {
			return policy.RunIMC21(cfg.Trace, imc21Cfg)
		}},
		{"scream", func() (policy.Result, error) {
			return policy.RunScream(cfg.Trace, screamCfg, cfg.Domains)
		}},
	}
	ch := make(chan completed, len(jobs))
	for _, job := range jobs {
		job := job
		go func() {
			res, err := job.run()
			ch <- completed{name: job.name, res: res, err: err}
		}()
	}
	out := make(map[string]policy.Result, len(jobs))
	var firstErr error
	for range jobs {
		done := <-ch
		if done.err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", done.name, done.err)
		}
		if done.res != nil {
			out[done.name] = done.res
		}
	}
	if firstErr != nil {
		for _, res := range out {
			_ = res.Close()
		}
		return nil, firstErr
	}
	return out, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
