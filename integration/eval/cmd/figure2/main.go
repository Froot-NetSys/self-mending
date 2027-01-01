// Command figure2 runs the evaluation plan's Figure 2 (multi-window query
// performance): every eval/query baseline, swept across the plan's three axes
// -- number of queried windows, number of queried keys, and the difference
// between the widths of the queried CMSs -- and writes the measured result
// table as CSV.
//
// The plan's fourth named baseline, "Uniform CMS merge," has no flag and no
// row of its own: it is the width-difference = 0 condition, so include 0 in
// -width-diffs (the default does) and read the rows where uniform=true. See
// eval/query's package doc for why it is a sweep condition rather than a fifth
// merge implementation.
//
// Pass -latency-mode=e2e (default) for total query latency, or
// -latency-mode=phases to append the library's internal merge phases and final
// query-computation cost to the CSV.
//
// # The optional backend comparison (-backends)
//
// Everything above compares in-process Go mechanisms with zero I/O. Passing
// -backends additionally measures the OTHER path a deployment picks between:
// exact evaluation by a real Prometheus and a real VictoriaMetrics over HTTP. It writes its own CSV (-backends-out) because those are wall-clock
// system numbers -- network, serialisation and a different storage engine --
// not algorithm costs, and belong on their own axis. See eval/query/backend's
// package doc.
//
// It is opt-in and off by default because it needs two containers running
// locally (eval/backends/run.sh starts them); a plain `go run ./eval/cmd/figure2`
// needs no Docker and is unchanged. Pass -in-process=false to run ONLY the
// backend comparison.
//
// # The optional accuracy check (-accuracy-check)
//
// Everything above is a LATENCY measurement. -accuracy-check adds a separate,
// untimed verification pass to both halves, answering a question a reader of
// those latency numbers is entitled to ask: did these queries actually return
// correct answers? It adds columns to both CSVs:
//
//   - true_total, and how far each answer landed above it. Ground truth comes
//     from replaying the same deterministic Zipf stream the sketches were
//     filled from and the backends were written from. A Count-Min sketch never
//     undershoots, so every overestimate percentage must be >= 0; a negative
//     one is a bug.
//   - unseen_error, self-mending's own self-measured collision-noise
//     diagnostic. Every insert probes the sibling sub-sketch at the inserted
//     key's positions and accumulates whatever mass is there -- a live estimate
//     of the sketch's own noise floor, with no ground truth involved. On the
//     backend CSV these columns are prefixed smi_, because Prometheus and
//     VictoriaMetrics have no such concept: they are what self-mending's own
//     diagnostic says about the workload those backends were queried over.
//
// It is OFF BY DEFAULT, which is the whole reason it is a flag. Turn it ON to
// verify the queried keys came back right. Leave it OFF for the numbers that go
// in the paper: the accuracy pass builds ground-truth maps and, on the backend
// side, whole extra sketches, and none of that may cost a latency measurement
// anything. When off, no accuracy column is written, no ground truth is built,
// and neither timed loop is even aware the flag exists -- a flag-off run is
// bit-for-bit the run it would have been without this feature.
//
// This is NOT Figure 1. Figure 1 owns the accuracy-memory tradeoff -- four
// sizing policies across many memory budgets on a realistic trace, scored with
// FreqError, TopKError, precision and recall. This is a debug signal riding on
// Figure 2's own single-configuration synthetic workload, and its numbers are
// not comparable to Figure 1's. See eval/query's Accuracy doc.
package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/query"
	"github.com/froot-netsys/self-mending/integration/eval/query/backend"
	sm "github.com/froot-netsys/self-mending"
)

func main() {
	def := query.DefaultWorkloadConfig()
	var (
		out = flag.String("out", "figure2.csv", "output CSV path")

		windowsFlag    = flag.String("windows", "1,2,4,8,16", "comma-separated queried-window counts to sweep")
		keysFlag       = flag.String("keys", "1,8,64,512", "comma-separated queried-key counts to sweep")
		widthDiffsFlag = flag.String("width-diffs", "0,128,512", "comma-separated total-column differences between the narrowest and widest queried CMS; 0 is the plan's uniform-merge condition")

		row          = flag.Int("row", def.Sketch.Row, "sketch hash rows, shared by every window")
		subSketches  = flag.Int("sub-sketches", def.Sketch.NumSubSketches, "sub-sketches per self-mending sketch")
		narrowestCol = flag.Int("narrowest-col", def.Sketch.NarrowestCol, "total width of the narrowest window in a range")
		globalMinCol = flag.Int("global-min-col", def.Sketch.GlobalMinCol, "expandable-index segment size (total across sub-sketches)")

		domain  = flag.Int("domain", def.Domain, "distinct values a window can draw; must be at least the largest -keys entry")
		inserts = flag.Int("inserts", def.InsertsPerWindow, "samples inserted into each window")
		skew    = flag.Float64("skew", def.Skew, "Zipf skew of each window's value distribution; 0 = uniform")
		seed    = flag.Int64("seed", def.Seed, "synthetic workload RNG seed")

		reps   = flag.Int("reps", 20, "timed repetitions per (sweep point, baseline)")
		warmup = flag.Int("warmup", 3, "discarded warm-up repetitions; these pay for the counter-page pool so the first timed merge does not")

		procs       = flag.Int("gomaxprocs", 1, "GOMAXPROCS for the in-process measurement; 0 leaves the runtime default alone (see below for why 1 is the default)")
		latencyMode = flag.String("latency-mode", "e2e", "in-process timing detail: e2e or phases")

		accuracy = flag.Bool("accuracy-check", false, "add the verification side-report to BOTH halves: exact ground truth vs. what the query answered, plus self-mending's own unseen_error diagnostic. Off by default -- it is a debug/verification signal, and the paper's latency numbers are produced with it off. See the CLI doc; this is NOT Figure 1's accuracy-memory tradeoff")

		inProcess   = flag.Bool("in-process", true, "run the in-process baseline sweep (the default Figure 2)")
		backendsArg = flag.String("backends", "", "opt-in backend comparison: comma-separated backends to measure over HTTP, as bare names (prometheus, victoriametrics -- their default URLs) or name=base-url pairs. Empty (the default) skips it entirely, so a plain run needs no Docker")
		backendsOut = flag.String("backends-out", "figure2_backends.csv", "output CSV path for the -backends comparison")

		bWindows   = flag.String("backend-windows", "1,4,16", "comma-separated queried-window counts for the backend comparison; deliberately fewer points than the in-process sweep, since each costs a real HTTP round trip")
		bKeys      = flag.String("backend-keys", "1,64,512", "comma-separated queried-key counts for the backend comparison")
		bReps      = flag.Int("backend-reps", 10, "timed query round trips per (backend, windows, keys); enough for a stable min, which is the reported number")
		bWarmup    = flag.Int("backend-warmup", 2, "discarded warm-up round trips; these pay for TCP setup and the backend's own first-touch caches")
		bMetric    = flag.String("backend-metric", "smi_eval_samples", "metric name the synthetic samples are written under")
		bIntervalM = flag.Int64("backend-sample-interval-ms", 10, "wall-clock spacing between consecutive synthetic samples; maps the in-memory windows onto real time buckets")
		bLag       = flag.Duration("backend-ingest-lag", 120*time.Second, "how far before now the ingested range ends, and so when queries are evaluated; covers VictoriaMetrics' own -search.latencyOffset without retuning either backend")
	)
	flag.Parse()

	if !*inProcess && *backendsArg == "" {
		fail("nothing to do: -in-process=false with no -backends")
	}

	workload := query.WorkloadConfig{
		Sketch: query.SketchConfig{
			Row:            *row,
			NumSubSketches: *subSketches,
			NarrowestCol:   *narrowestCol,
			GlobalMinCol:   *globalMinCol,
			Seed:           def.Sketch.Seed,
			SplitSeed:      def.Sketch.SplitSeed,
		},
		Domain:           *domain,
		InsertsPerWindow: *inserts,
		Skew:             *skew,
		Seed:             *seed,
	}

	if *inProcess {
		mode, err := parseLatencyMode(*latencyMode)
		if err != nil {
			fail("-latency-mode:", err)
		}
		windows, err := parseInts(*windowsFlag)
		if err != nil {
			fail("-windows:", err)
		}
		keys, err := parseInts(*keysFlag)
		if err != nil {
			fail("-keys:", err)
		}
		widthDiffs, err := parseInts(*widthDiffsFlag)
		if err != nil {
			fail("-width-diffs:", err)
		}

		cfg := query.Config{
			Workload:      workload,
			Points:        query.Sweep(windows, keys, widthDiffs),
			Reps:          *reps,
			Warmup:        *warmup,
			AccuracyCheck: *accuracy,
			LatencyMode:   mode,
		}

		// GOMAXPROCS=1 by default is not a performance choice, it is a
		// measurement one. Every baseline here is single-goroutine but
		// allocation-heavy, and on a many-core host the parallel GC's own
		// scheduling was enough to move a sweep point by 2x run to run -- more
		// than the gaps between the baselines being compared, which made the
		// virtual-vs-physical ratio jump around non-monotonically across the
		// sweep. Pinning it produced a clean monotone surface and reproduced
		// self-mending's own in-package phase benchmarks (which pin the same way)
		// to within 5%. Pass -gomaxprocs=0 to measure at the host default anyway,
		// but do not trust small differences if you do.
		//
		// The pin is scoped to this sweep and restored afterwards: the backend
		// comparison below is dominated by a network round trip, not by this
		// process's own allocation, and running its HTTP client on one P would
		// be measuring the harness rather than the backend.
		restore := runtime.GOMAXPROCS(0)
		if *procs > 0 {
			runtime.GOMAXPROCS(*procs)
		}
		rows, err := query.Run(cfg)
		gomaxprocs := runtime.GOMAXPROCS(restore)
		if err != nil {
			fail("run failed:", err)
		}
		if err := writeCSV(*out, rows, *accuracy, mode == sm.QueryLatencyPhases); err != nil {
			fail("write failed:", err)
		}
		fmt.Fprintf(os.Stderr, "figure2: wrote %d rows (%d sweep points, GOMAXPROCS=%d) to %s\n",
			len(rows), len(cfg.Points), gomaxprocs, *out)
	}

	if *backendsArg == "" {
		return
	}

	targets, err := parseTargets(*backendsArg)
	if err != nil {
		fail("-backends:", err)
	}
	bWin, err := parseInts(*bWindows)
	if err != nil {
		fail("-backend-windows:", err)
	}
	bKey, err := parseInts(*bKeys)
	if err != nil {
		fail("-backend-keys:", err)
	}

	bcfg := backend.DefaultConfig()
	bcfg.Workload = workload
	bcfg.Targets = targets
	bcfg.Windows = bWin
	bcfg.Keys = bKey
	bcfg.Reps = *bReps
	bcfg.Warmup = *bWarmup
	bcfg.Metric = *bMetric
	bcfg.SampleIntervalMS = *bIntervalM
	bcfg.IngestLag = *bLag
	bcfg.AccuracyCheck = *accuracy
	bcfg.Log = func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "figure2/backends: "+format+"\n", args...)
	}

	brows, err := backend.Run(context.Background(), bcfg)
	if err != nil {
		fail("backend run failed:", err)
	}
	if err := writeBackendCSV(*backendsOut, brows, *accuracy); err != nil {
		fail("backend write failed:", err)
	}
	fmt.Fprintf(os.Stderr, "figure2: wrote %d backend rows (%d backends x %d points) to %s\n",
		len(brows), len(targets), len(brows)/max(len(targets), 1), *backendsOut)
}

// parseTargets reads the -backends list. A bare name resolves to that backend's
// default base URL (the ports eval/backends/run.sh uses); name=url overrides it, which is how a remote or non-default-port
// instance gets measured.
func parseTargets(s string) ([]backend.Target, error) {
	defaults := make(map[string]string, 2)
	for _, t := range backend.DefaultTargets() {
		defaults[t.Name] = t.BaseURL
	}

	var out []backend.Target
	for _, field := range strings.Split(s, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		name, url, hasURL := strings.Cut(field, "=")
		name = strings.TrimSpace(name)
		if !hasURL {
			def, ok := defaults[name]
			if !ok {
				return nil, fmt.Errorf("%q has no default URL; write it as %s=http://host:port", name, name)
			}
			url = def
		}
		out = append(out, backend.Target{Name: name, BaseURL: strings.TrimSuffix(strings.TrimSpace(url), "/")})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no backends parsed from %q", s)
	}
	return out, nil
}

func fail(args ...any) {
	fmt.Fprintln(os.Stderr, append([]any{"figure2:"}, args...)...)
	os.Exit(1)
}

// writeCSV writes the in-process sweep.
//
// The accuracy columns are APPENDED to this same file rather than forked into a
// companion one, and only when -accuracy-check is set. They are per (sweep
// point, baseline), exactly like every column already here, so a separate file
// would mean joining on five keys to recover a row that was never apart in the
// first place; plot.py and any other reader select by column name and ignore
// what they do not ask for. And because the columns are absent -- not blank --
// on a default run, a flag-off CSV is byte-identical to one produced before
// these columns existed, which is the property that makes the flag verifiably
// free rather than merely cheap.
func writeCSV(path string, rows []query.Row, accuracy, phases bool) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"baseline", "plan_baseline",
		"windows", "keys", "width_diff", "uniform",
		"narrowest_col", "widest_col",
		"reps", "merge_ns", "score_ns", "free_ns", "total_ns", "min_total_ns",
		"checksum",
	}
	if phases {
		header = append(header, "clone_ns", "physical_expand_ns", "virtual_expand_ns", "accumulator_ns", "counter_merge_ns", "final_computation_ns")
	}
	if accuracy {
		header = append(header,
			"true_total", "checksum_vs_true_pct", "unseen_error", "unseen_error_ewma")
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		rec := []string{
			r.Baseline, strconv.FormatBool(r.PlanBaseline),
			strconv.Itoa(r.Windows), strconv.Itoa(r.Keys), strconv.Itoa(r.WidthDiff),
			strconv.FormatBool(r.Uniform),
			strconv.Itoa(r.NarrowestCol), strconv.Itoa(r.WidestCol),
			strconv.Itoa(r.Reps),
			strconv.FormatFloat(r.MergeNs, 'g', -1, 64),
			strconv.FormatFloat(r.ScoreNs, 'g', -1, 64),
			strconv.FormatFloat(r.FreeNs, 'g', -1, 64),
			strconv.FormatFloat(r.TotalNs, 'g', -1, 64),
			strconv.FormatFloat(r.MinTotalNs, 'g', -1, 64),
			strconv.FormatFloat(r.Checksum, 'g', -1, 64),
		}
		if phases {
			rec = append(rec,
				strconv.FormatFloat(r.CloneNs, 'g', -1, 64),
				strconv.FormatFloat(r.PhysicalExpandNs, 'g', -1, 64),
				strconv.FormatFloat(r.VirtualExpandNs, 'g', -1, 64),
				strconv.FormatFloat(r.AccumulatorNs, 'g', -1, 64),
				strconv.FormatFloat(r.CounterMergeNs, 'g', -1, 64),
				strconv.FormatFloat(r.ScoreNs, 'g', -1, 64))
		}
		if accuracy {
			rec = append(rec,
				strconv.FormatFloat(r.TrueTotal, 'g', -1, 64),
				strconv.FormatFloat(r.ChecksumVsTruePct, 'g', -1, 64),
				strconv.FormatFloat(r.UnseenError, 'g', -1, 64),
				strconv.FormatFloat(r.UnseenErrorEWMA, 'g', -1, 64))
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	return w.Error()
}

func parseLatencyMode(value string) (sm.QueryLatencyMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "e2e":
		return sm.QueryLatencyEndToEnd, nil
	case "phases":
		return sm.QueryLatencyPhases, nil
	default:
		return sm.QueryLatencyDisabled, fmt.Errorf("must be e2e or phases, got %q", value)
	}
}

// writeBackendCSV writes the -backends comparison to its own file, in the same
// column style as writeCSV.
//
// There is no width_diff column, and that is a decision rather than an
// omission: sketch width has no analog in how a real TSDB answers a query --
// its cost comes from how many samples and series the range touches, not from a
// counter array's width -- so there is nothing for that axis to vary. There is
// also no merge/score/free split, because an HTTP round trip exposes no phases
// to this side. See eval/query/backend's package doc.
//
// The -accuracy-check columns append here on the same terms as in writeCSV, and
// two of their names carry a `smi_` prefix on purpose: sketch_checksum and the
// two unseen-error columns are NOT anything Prometheus or VictoriaMetrics
// produced. They are self-mending's own in-process numbers for the same
// workload, sitting next to the backends' so the exact-vs-upper-bound
// relationship is legible, and the prefix is there so no one reading the CSV
// alone can mistake them for a backend measurement.
func writeBackendCSV(path string, rows []backend.Row, accuracy bool) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"backend", "windows", "keys", "reps",
		"total_ns", "min_total_ns", "max_total_ns",
		"checksum", "series", "range_seconds", "ingested_samples", "query",
	}
	if accuracy {
		header = append(header,
			"true_total", "smi_sketch_checksum", "smi_sketch_vs_true_pct",
			"smi_unseen_error", "smi_unseen_error_ewma")
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		rec := []string{
			r.Backend, strconv.Itoa(r.Windows), strconv.Itoa(r.Keys), strconv.Itoa(r.Reps),
			strconv.FormatFloat(r.TotalNs, 'g', -1, 64),
			strconv.FormatFloat(r.MinTotalNs, 'g', -1, 64),
			strconv.FormatFloat(r.MaxTotalNs, 'g', -1, 64),
			strconv.FormatFloat(r.Checksum, 'g', -1, 64),
			strconv.Itoa(r.Series),
			strconv.FormatFloat(r.RangeSeconds, 'g', -1, 64),
			strconv.Itoa(r.IngestedSamples),
			r.Query,
		}
		if accuracy {
			rec = append(rec,
				strconv.FormatFloat(r.TrueTotal, 'g', -1, 64),
				strconv.FormatFloat(r.SketchChecksum, 'g', -1, 64),
				strconv.FormatFloat(r.SketchVsTruePct, 'g', -1, 64),
				strconv.FormatFloat(r.UnseenError, 'g', -1, 64),
				strconv.FormatFloat(r.UnseenErrorEWMA, 'g', -1, 64))
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	return w.Error()
}

// parseInts splits a comma-separated list of ints, mirroring the same helper
// in eval/cmd/figure1 (each figure is its own package main, so the two cannot
// share one without a package that exists only to hold it).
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
