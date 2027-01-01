// Command figure1 runs the evaluation plan's Figure 1 (accuracy-memory
// tradeoff): every eval/policy strategy, swept across a range of memory
// budgets, against a synthetic trace, and writes the scored result table as
// CSV.
//
// Real-trace support (CAIDA or otherwise) is deliberately not wired in yet
// -- eval/trace.Trace and this command's flags are shaped so a real loader
// can slot in as another trace.Generate-shaped constructor without
// changing anything downstream (eval/policy, eval/metrics, eval/harness all
// operate on *trace.Trace, never on how it was built).
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/froot-netsys/self-mending/integration/eval/harness"
	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

func main() {
	var (
		out             = flag.String("out", "figure1.csv", "output CSV path")
		numSeries       = flag.Int("series", 1, "number of synthetic series (Figure 1 uses one)")
		numValues       = flag.Int("values", 100_000, "Zipf key-universe size per series")
		durationMS      = flag.Int64("duration", 32_000, "trace duration, ms (16 default tumbling windows)")
		pointsPerWindow = flag.Int("points-per-window", 1_000_000, "total real observations across all series in each tumbling window")
		windowMS        = flag.Int64("window", 2000, "tumbling window size, ms")
		row             = flag.Int("row", 5, "sketch hash rows")
		k               = flag.Int("k", 5, "top-k size")
		heavyHitters    = flag.Int("heavy-hitters", 128, "per-window Self-MeNDing/fixed/true-error HH heap capacity")
		frequencyKeys   = flag.Int("frequency-query-keys", 1000, "deterministic random keys from the value universe used for general frequency accuracy")
		frequencySeed   = flag.Uint64("frequency-query-seed", 1, "random frequency-query key seed shared by all policies")
		screamTheta     = flag.Float64("scream-theta", 10, "fixed occurrence threshold for SCREAM's separate HH task")
		hhPrecision     = flag.Float64("hh-precision-target", 0.9, "shared achieved HH precision objective; SCREAM also uses it as its native controller target")
		imc21Delta      = flag.Float64("imc21-delta", 0.05, "failure probability for the IMC21 posterior batch error bound")
		seed            = flag.Int64("seed", 1, "synthetic trace RNG seed")
		skewLo          = flag.Float64("skew-lo", 0.5, "lower Zipf skew bound across series")
		skewHi          = flag.Float64("skew-hi", 2.0, "upper Zipf skew bound across series")
		budgetsFlag     = flag.String("budgets", "14,28,56,110,218", "comma-separated shared maximum widths derived from the relative-error targets")
		relTargetsFlag  = flag.String("relative-error-targets", "0.2,0.1,0.05,0.025,0.0125", "comma-separated relative-error targets corresponding to -budgets")
		queryWindows    = flag.String("query-windows", "1,4,16", "comma-separated query-range sizes, in consecutive windows")
	)
	flag.Parse()
	if *numSeries != 1 {
		fmt.Fprintln(os.Stderr, "figure1: -series must be 1 so memory and accuracy describe the same series")
		os.Exit(2)
	}
	if *windowMS <= 0 || *durationMS <= 0 || (*durationMS+*windowMS-1) / *windowMS > 16 {
		fmt.Fprintln(os.Stderr, "figure1: duration must contain between 1 and 16 tumbling windows")
		os.Exit(2)
	}

	budgets, err := parseBudgets(*budgetsFlag, *relTargetsFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "figure1:", err)
		os.Exit(1)
	}
	qw, err := parseInts(*queryWindows)
	if err != nil {
		fmt.Fprintln(os.Stderr, "figure1:", err)
		os.Exit(1)
	}

	tr, domains := syntheticTrace(*numSeries, *numValues, *durationMS, *windowMS, *pointsPerWindow, *seed, *skewLo, *skewHi)

	cfg := harness.Config{
		Trace:              tr,
		Domains:            domains,
		WindowMS:           *windowMS,
		Row:                *row,
		K:                  *k,
		HeavyHitters:       *heavyHitters,
		FrequencyQueryKeys: *frequencyKeys,
		FrequencyQuerySeed: *frequencySeed,
		HHPrecisionTarget:  *hhPrecision,
		ScreamHHThreshold:  *screamTheta,
		IMC21Delta:         *imc21Delta,
		QueryWindowCounts:  qw,
	}

	rows, err := harness.RunFigure1(cfg, budgets)
	if err != nil {
		fmt.Fprintln(os.Stderr, "figure1: run failed:", err)
		os.Exit(1)
	}

	if err := writeCSV(*out, rows); err != nil {
		fmt.Fprintln(os.Stderr, "figure1: write failed:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "figure1: wrote %d rows to %s\n", len(rows), *out)
}

// syntheticTrace builds the Figure 1 Zipf trace. The supported one-series
// configuration uses the midpoint of [skewLo, skewHi] for both phases, i.e. a
// stationary Zipf distribution (1.25 under the defaults).
func syntheticTrace(numSeries, numValues int, durationMS, windowMS int64, pointsPerWindow int, seed int64, skewLo, skewHi float64) (*trace.Trace, map[string]int) {
	specs := make([]trace.SeriesSpec, numSeries)
	domains := make(map[string]int, numSeries)
	half := durationMS / 2
	for i := 0; i < numSeries; i++ {
		id := fmt.Sprintf("s%d", i)
		frac := 0.5
		if numSeries > 1 {
			frac = float64(i) / float64(numSeries-1)
		}
		skewA := skewLo + frac*(skewHi-skewLo)
		skewB := skewHi - frac*(skewHi-skewLo) // the mirrored skew, so every series still sees a real change
		seriesPoints := pointsPerWindow / numSeries
		if i < pointsPerWindow%numSeries {
			seriesPoints++
		}
		specs[i] = trace.SeriesSpec{
			ID: id, NumValues: numValues, PointsPerWindow: seriesPoints, WindowMS: windowMS,
			Phases: []trace.SkewPhase{
				{Duration: half, Skew: skewA},
				{Duration: durationMS - half, Skew: skewB},
			},
		}
		domains[id] = numValues
	}
	tr := trace.Generate(trace.GenConfig{Series: specs, Duration: durationMS, Seed: seed})
	return tr, domains
}

func writeCSV(path string, rows []harness.Row) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"policy", "task", "budget", "relative_error_target", "hh_precision_target", "series", "query_windows", "query_end_window",
		"total_count", "freq_error", "freq_relative_error", "topk_error", "topk_relative_error", "topk_precision", "topk_recall",
		"hh_precision", "hh_recall",
		"estimated_hh_precision", "has_estimated_hh_precision",
		"estimated_error_bound", "has_estimated_error_bound",
		"actual_error_bound", "error_bound_coverage", "has_error_bound_evaluation", "imc21_delta",
		"total_memory", "peak_memory", "candidate_entries", "peak_candidate_entries",
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		rec := []string{
			r.Policy, r.Task, r.Budget,
			strconv.FormatFloat(r.RelativeErrorTarget, 'g', -1, 64),
			strconv.FormatFloat(r.HHPrecisionTarget, 'g', -1, 64),
			r.Series, strconv.Itoa(r.QueryWindows), strconv.Itoa(r.QueryEndWindow),
			strconv.FormatFloat(r.TotalCount, 'g', -1, 64),
			strconv.FormatFloat(r.FreqError, 'g', -1, 64),
			strconv.FormatFloat(r.FreqRelativeError, 'g', -1, 64),
			strconv.FormatFloat(r.TopKError, 'g', -1, 64),
			strconv.FormatFloat(r.TopKRelativeError, 'g', -1, 64),
			strconv.FormatFloat(r.TopKPrecision, 'g', -1, 64),
			strconv.FormatFloat(r.TopKRecall, 'g', -1, 64),
			strconv.FormatFloat(r.HHPrecision, 'g', -1, 64),
			strconv.FormatFloat(r.HHRecall, 'g', -1, 64),
			strconv.FormatFloat(r.EstimatedHHPrecision, 'g', -1, 64),
			strconv.FormatBool(r.HasEstimatedHHPrecision),
			strconv.FormatFloat(r.EstimatedErrorBound, 'g', -1, 64),
			strconv.FormatBool(r.HasEstimatedErrorBound),
			strconv.FormatFloat(r.ActualErrorBound, 'g', -1, 64),
			strconv.FormatFloat(r.ErrorBoundCoverage, 'g', -1, 64),
			strconv.FormatBool(r.HasErrorBoundEvaluation),
			strconv.FormatFloat(r.IMC21Delta, 'g', -1, 64),
			strconv.FormatFloat(r.TotalMemory, 'g', -1, 64),
			strconv.FormatFloat(r.PeakMemory, 'g', -1, 64),
			strconv.FormatFloat(r.CandidateEntries, 'g', -1, 64),
			strconv.FormatFloat(r.PeakCandidateEntries, 'g', -1, 64),
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	return w.Error()
}

func parseBudgets(s, targets string) ([]harness.BudgetLevel, error) {
	ints, err := parseInts(s)
	if err != nil {
		return nil, err
	}
	rels, err := parseFloats(targets)
	if err != nil {
		return nil, err
	}
	if len(ints) != len(rels) {
		return nil, fmt.Errorf("-budgets has %d values but -relative-error-targets has %d", len(ints), len(rels))
	}
	out := make([]harness.BudgetLevel, len(ints))
	for i, v := range ints {
		if rels[i] <= 0 || rels[i] >= 1 {
			return nil, fmt.Errorf("relative-error target %v must be in (0,1)", rels[i])
		}
		out[i] = harness.BudgetLevel{Name: strconv.Itoa(v), Col: v, RelativeErrorTarget: rels[i]}
	}
	return out, nil
}

func parseFloats(s string) ([]float64, error) {
	var out []float64
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if i > start {
				v, err := strconv.ParseFloat(s[start:i], 64)
				if err != nil {
					return nil, fmt.Errorf("parsing %q: %w", s[start:i], err)
				}
				out = append(out, v)
			}
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no values parsed from %q", s)
	}
	return out, nil
}

func parseInts(s string) ([]int, error) {
	var out []int
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if i > start {
				v, err := strconv.Atoi(s[start:i])
				if err != nil {
					return nil, fmt.Errorf("parsing %q: %w", s[start:i], err)
				}
				out = append(out, v)
			}
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no values parsed from %q", s)
	}
	return out, nil
}
