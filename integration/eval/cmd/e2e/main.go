// e2e is the end-to-end harness: it replays a trace (MAWI pcaps
// or a cache request trace) into one patched-Prometheus process per arm
// (exact, fixed-width Count-Min, self-mending), one at a time. Each arm gets
// a fast preload phase, then a live phase paced to the wall clock during
// which the threshold heavy-hitter query (P6) runs; answers are scored
// against the in-process oracle. Each query range W in -ranges is queried
// at every window boundary (-query-cadence rule). See eval/README.md.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/e2e"
	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

type options struct {
	labelMode                         pcapanomaly.LabelMode
	flush, window, queryStep          time.Duration
	ranges                            []time.Duration // query ranges W, ascending
	cadence                           string          // cadenceRule or cadenceInterval
	slotInterval                      time.Duration   // wall time between a range's query slots
	speedup                           float64
	theta                             float64 // per-window threshold theta_1m (P6)
	initCol, writeConcurrency, retain int
	subSketches                       int
	cols                              map[e2e.Arm]int        // fixed-CMS arms' widths
	runs                              map[e2e.Arm]e2e.SMSpec // self-mending arms' runs
	exactQueries                      bool
	runID                             string
}

const (
	// cadenceRule queries like a recording rule: at every window boundary,
	// one query per range W, evaluated at the boundary.
	cadenceRule = "rule"
	// cadenceInterval queries every -query-interval of wall time plus every
	// window boundary, one query per range W at each slot, each evaluated
	// at the latest window boundary at or before its slot.
	cadenceInterval = "interval"
)

func main() {
	pcaps := flag.String("pcap", "", "comma-separated MAWI classic pcaps (or cache request traces, .csv), replayed back to back in order")
	duration := flag.Duration("duration", 0, "optional bound on the concatenated trace, from its first packet")
	armsText := flag.String("arms", "exact,cms_safe_thr,cms_start_thr,self_mending_ewma_thr", "comma-separated arms: exact, cms_safe_thr, cms_start_thr, self_mending_ewma_thr")
	mode := flag.String("labels", string(pcapanomaly.LabelsSourceOnly), "src-only or cache-key: series keyed by the source address (pcaps) or the cache key (cache request trace, .csv); the threshold query groups by that label")
	flush := flag.Duration("flush", 100*time.Millisecond, "flow flush interval: one sample per series per interval")
	window := flag.Duration("window", time.Minute, "sketch tumbling window")
	rangesText := flag.String("ranges", "1m,5m,10m,30m", "comma-separated query ranges W, each a whole number of windows: the threshold query per W")
	queryRange := flag.Duration("range", 0, "single query range W; overrides -ranges when set")
	preload := flag.Duration("preload", 0, "trace time replayed as fast as possible before the live phase; zero uses the shortest range + window")
	speedup := flag.Float64("speedup", 1, "live-phase trace seconds per wall-clock second")
	cadence := flag.String("query-cadence", cadenceRule, "rule: at every window boundary one query per range (like a recording rule); interval: every -query-interval plus every window boundary, one query per range")
	queryInterval := flag.Duration("query-interval", 10*time.Second, "with -query-cadence interval: wall-clock interval between live queries (plus every window boundary)")
	retain := flag.Int("retain", 0, "closed windows the sketch cache retains; zero uses the longest range/window + 2 (what the queries read, plus margin)")
	queryTimeout := flag.Duration("query-timeout", time.Hour, "Prometheus --query.timeout (its 2m default fails exact queries over long ranges); zero keeps the default")
	queryMaxSamples := flag.Int("query-max-samples", 1_000_000_000, "Prometheus --query.max-samples (its 50M default fails exact queries over long ranges); zero keeps the default")
	theta := flag.Float64("theta", 0, "per-window threshold theta_1m: each query over W is sum by (KEY) (sum_over_time(m[W])) > theta x W/window (P6), KEY src_ip or key per -labels, and the arms' threshold_min; required")
	initCol := flag.Int("init-col", 1024, "self-mending arms' topk.init_col: initial sketch width")
	subSketches := flag.Int("sub-sketches", 4, "self-mending arms' topk.sub_sketches")
	smMaxCol := flag.Int("sm-max-col", 0, "self-mending arms' topk.max_col: total-width cap (0: engine default, twice the fixed CMS cap); set it to the fixed cap for equal largest widths")
	colFlags := map[e2e.Arm]*int{}
	for _, a := range []e2e.Arm{e2e.ArmCMSSafeThr, e2e.ArmCMSStartThr} {
		name := strings.TrimSuffix(strings.TrimPrefix(string(a), "cms_"), "_thr")
		colFlags[a] = flag.Int("cms-"+name+"-col", 0, string(a)+" fixed sketch width (from e2e-calibrate); required with that arm")
	}
	runFlags := map[e2e.Arm]*string{}
	for _, a := range []e2e.Arm{e2e.ArmSMEWMAThr} {
		runFlags[a] = flag.String(strings.TrimSuffix(strings.TrimPrefix(string(a), "self_mending_"), "_thr")+"-run", "", string(a)+" run, "+a.Controller()+"[:min=FLOOR][:hold=H][:grow=G][:jump=J][:jumpexp=E]@TARGET_ERROR (from e2e-calibrate); required with that arm")
	}
	exactQueries := flag.Bool("exact-queries", false, "query the exact arm during its live phase too; by default the exact arm runs the preload only (the ingest-throughput baseline), and accuracy is scored against the oracle")
	requeryExact := flag.Bool("requery-exact", false, "with -exact-queries: re-query the exact arm after its live phase at every (evaluation time, range) for the vs_exact_* columns")
	outDir := flag.String("out-dir", "", "run directory: CSV, generated configs, TSDBs and Prometheus logs")
	binary := flag.String("prometheus", "", "patched Prometheus binary; empty builds it from the prometheus/ submodule")
	repo := flag.String("repo", ".", "repository root, for building Prometheus and the default -prometheus-config")
	promConfig := flag.String("prometheus-config", "", "Prometheus config file; empty uses eval/pcap_anomaly_detection/prometheus.yml")
	port := flag.Int("port", 19090, "first arm's port; each further arm uses the next")
	cpus := flag.String("cpus", "", "optional PROMETHEUS:HARNESS taskset CPU lists, e.g. 0-7:8-15")
	runID := flag.String("run-id", "", "run identifier written to every row")
	writeConcurrency := flag.Int("write-concurrency", 1, "concurrent remote-write requests per batch, split by source IP (like remote-write shards)")
	requeryConcurrency := flag.Int("requery-concurrency", 8, "concurrent ground-truth re-queries of the exact arm after its live phase")
	keepTSDB := flag.Bool("keep-tsdb", false, "keep each arm's TSDB after the arm stops (default: delete it to save disk)")
	flag.Parse()

	if *pcaps == "" || *outDir == "" {
		log.Fatal("-pcap and -out-dir are required")
	}
	arms, err := e2e.ParseArms(*armsText)
	if err != nil {
		log.Fatal(err)
	}
	o := options{labelMode: pcapanomaly.LabelMode(*mode), flush: *flush, window: *window, cadence: *cadence, speedup: *speedup, theta: *theta, initCol: *initCol, subSketches: *subSketches, exactQueries: *exactQueries, writeConcurrency: *writeConcurrency, runID: *runID}
	if !o.labelMode.SingleKey() {
		log.Fatal("-labels must be src-only or cache-key: the threshold query groups by that one key label")
	}
	if *queryRange != 0 {
		*rangesText = queryRange.String()
	}
	if o.ranges, err = e2e.ParseRanges(*rangesText, o.window); err != nil || len(o.ranges) == 0 {
		log.Fatalf("-ranges: %v (want at least one whole number of windows)", err)
	}
	if *preload == 0 {
		*preload = o.ranges[0] + o.window
	}
	switch o.cadence {
	case cadenceRule:
		o.queryStep = o.window
	case cadenceInterval:
		o.queryStep = time.Duration(float64(*queryInterval) * o.speedup).Truncate(time.Millisecond)
	default:
		log.Fatalf("-query-cadence must be %s or %s", cadenceRule, cadenceInterval)
	}
	o.slotInterval = time.Duration(float64(min(o.queryStep, o.window)) / o.speedup)
	switch {
	case o.flush <= 0 || o.window <= 0 || o.theta <= 0 || o.initCol <= 0 || o.speedup <= 0 || o.queryStep <= 0 || o.writeConcurrency <= 0:
		log.Fatal("-flush, -window, -theta, -init-col, -speedup, -query-interval and -write-concurrency must be positive")
	case o.window%o.flush != 0:
		log.Fatal("-window must be a whole number of -flush intervals")
	case *preload < o.ranges[0]:
		log.Fatal("-preload must cover at least the shortest query range")
	case e2e.OracleResolution(o.queryStep, o.window)%o.flush != 0:
		log.Fatalf("query step %s (query-interval x speedup) and window %s share no grid of whole flush intervals", o.queryStep, o.window)
	}
	o.cols, o.runs = map[e2e.Arm]int{}, map[e2e.Arm]e2e.SMSpec{}
	for _, a := range arms {
		switch {
		case a.FixedCMS():
			if o.cols[a] = *colFlags[a]; o.cols[a] <= 0 {
				log.Fatalf("arm %s needs its width (its -cms-*-col flag, from e2e-calibrate)", a)
			}
		case a.Controller() != "":
			spec, err := e2e.ParseSMSpec(*runFlags[a])
			if err != nil {
				log.Fatalf("arm %s: %v", a, err)
			}
			if base, _, err := e2e.ParseController(spec.Controller); err != nil || base != a.Controller() {
				log.Fatalf("arm %s needs a %s run, got %q", a, a.Controller(), spec.Controller)
			}
			o.runs[a] = spec
		}
	}
	if *cpus != "" {
		promCPUs, harnessCPUs, ok := strings.Cut(*cpus, ":")
		if !ok || promCPUs == "" || harnessCPUs == "" {
			log.Fatal("-cpus must be PROMETHEUS:HARNESS, e.g. 0-7:8-15")
		}
		*cpus = promCPUs
		if out, err := exec.Command("taskset", "-a", "-cp", harnessCPUs, strconv.Itoa(os.Getpid())).CombinedOutput(); err != nil {
			log.Fatalf("pin harness to CPUs %s: %v: %s", harnessCPUs, err, out)
		}
	}
	if o.runID == "" {
		o.runID = time.Now().UTC().Format("20060102T150405Z")
	}
	runDir := filepath.Join(*outDir, o.runID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if *promConfig == "" {
		*promConfig = filepath.Join(*repo, "eval", "pcap_anomaly_detection", "prometheus.yml")
	}
	if *binary == "" {
		*binary = filepath.Join(runDir, "prometheus")
		if err := buildPrometheus(*repo, *binary); err != nil {
			log.Fatal(err)
		}
	}

	// Scan once: the concatenated timeline and the exact oracle, bucketed on
	// the grid every scheduled timestamp lies on.
	oracle := pcapanomaly.NewExactOracle(o.window) // every evaluation timestamp is on the window grid
	trace, err := e2e.WalkTrace(strings.Split(*pcaps, ","), o.flush, *duration, func(e pcapanomaly.Event) error { oracle.Add(e); return nil })
	if err != nil {
		log.Fatal(err)
	}
	liveStart := e2e.LiveStart(trace.Start, *preload, o.window)
	schedule := e2e.QuerySchedule(liveStart, trace.End, o.queryStep, o.window)
	if len(schedule) == 0 {
		log.Fatalf("trace [%s, %s) has no live phase after a %s preload", trace.Start, trace.End, *preload)
	}
	// A range is queried at a slot only once the trace holds W/window whole
	// windows before the slot's evaluation time.
	schedules := e2e.RangeSchedules(schedule, o.ranges, o.window, e2e.FirstWindowStart(trace.Start, o.window))
	nQueries := 0
	for _, rs := range schedules {
		nQueries += len(rs.Slots)
		log.Printf("range %s: %d queries", rs.Range, len(rs.Slots))
	}
	log.Printf("trace: %d file(s), offsets %v, [%s, %s), %d packets; live from %s, %d slots (%s cadence), %d queries per arm", len(trace.Paths), trace.Offsets, trace.Start.Format(time.RFC3339), trace.End.Format(time.RFC3339), trace.Packets, liveStart.Format(time.RFC3339), len(schedule), o.cadence, nQueries)
	if *retain == 0 {
		*retain = int(e2e.MaxRange(o.ranges)/o.window) + 2
	}
	o.retain = *retain
	evals := e2e.RangeEvals(schedules, o.window)

	ctx := context.Background()
	sketchPaths := map[e2e.Arm]string{}
	for _, arm := range arms {
		if arm == e2e.ArmExact {
			continue
		}
		cfg := e2e.SketchCacheConfig{Metric: o.labelMode.MetricName(), GroupBy: []string{o.labelMode.KeyLabel()}, Window: o.window, Retain: *retain, InitCol: o.armInitCol(arm), Threshold: o.theta}
		if run, ok := o.runs[arm]; ok {
			cfg.TargetError, cfg.SubSketches, cfg.MaxCol = run.TargetError, o.subSketches, *smMaxCol
			if err := cfg.SetController(run.Controller); err != nil {
				log.Fatal(err)
			}
		}
		yaml, err := e2e.SketchCacheYAML(arm, cfg)
		if err != nil {
			log.Fatal(err)
		}
		sketchPaths[arm] = filepath.Join(runDir, string(arm)+"-sketch-cache.yaml")
		if err := os.WriteFile(sketchPaths[arm], []byte(yaml), 0o644); err != nil {
			log.Fatal(err)
		}
		// Start each sketch arm once up front, so a binary that rejects its
		// config fails the run before any replay.
		checkDir := filepath.Join(runDir, "config-check")
		p, err := e2e.StartPrometheus(ctx, arm, e2e.ProcessConfig{Binary: *binary, PromConfig: *promConfig, Dir: checkDir, Port: *port, SketchConfigPath: sketchPaths[arm], CPUs: *cpus, QueryTimeout: *queryTimeout, QueryMaxSamples: *queryMaxSamples})
		if err != nil {
			if arm.FixedCMS() {
				err = fmt.Errorf("%w\nif the log rejects field \"sketch\", the binary predates fixed-CMS mode", err)
			}
			log.Fatal(err)
		}
		p.Stop()
		_ = os.RemoveAll(checkDir)
	}
	// The exact arm runs first; it is re-queried after its live phase for the
	// ground truth every arm is scored against.
	for i, a := range arms {
		if a == e2e.ArmExact {
			arms[0], arms[i] = arms[i], arms[0]
		}
	}
	var truth map[e2e.RangeEval][]pcapanomaly.PrometheusTopK
	var results []armResult
	for i, arm := range arms {
		p, err := e2e.StartPrometheus(ctx, arm, e2e.ProcessConfig{Binary: *binary, PromConfig: *promConfig, Dir: runDir, Port: *port + i, SketchConfigPath: sketchPaths[arm], CPUs: *cpus, QueryTimeout: *queryTimeout, QueryMaxSamples: *queryMaxSamples})
		if err != nil {
			log.Fatal(err)
		}
		r := armResult{arm: arm}
		var resErr error
		run, err := e2e.Run(ctx, p, e2e.RunConfig{Trace: trace, Flush: o.flush, LiveStart: liveStart, Schedules: schedules, Speedup: o.speedup, Window: o.window, Theta: o.theta, Mode: o.labelMode, WriteConcurrency: o.writeConcurrency,
			PreloadOnly:  arm == e2e.ArmExact && !o.exactQueries,
			AfterPreload: func() { r.afterPreload, resErr = pcapanomaly.CollectPrometheusResources(ctx, p.URL, p.DataDir, "") }})
		if err == nil {
			err = resErr
		}
		if err == nil {
			r.afterLive, err = pcapanomaly.CollectPrometheusResources(ctx, p.URL, p.DataDir, "")
		}
		if err == nil && arm == e2e.ArmExact && o.exactQueries && *requeryExact {
			t0 := time.Now()
			truth, err = e2e.QueryAt(ctx, p.URL, o.labelMode, o.theta, o.window, run.Shift, evals, *requeryConcurrency)
			log.Printf("arm exact: re-queried %d (evaluation time, range) pairs for ground truth in %s", len(evals), time.Since(t0).Round(time.Second))
		}
		p.Stop()
		if !*keepTSDB {
			_ = os.RemoveAll(p.DataDir)
		}
		if err != nil {
			log.Fatalf("arm %s: %v", arm, err)
		}
		r.run = run
		results = append(results, r)
		log.Printf("arm %s: preload %d samples (%.0f samples/s), live %d samples in %s, %d live queries", arm, run.Ingest.PreloadSamples, run.Ingest.PreloadSamplesPerSecond(), run.Ingest.LiveSamples, run.Ingest.LiveWall.Round(time.Millisecond), len(run.Queries))
	}

	csvPath := filepath.Join(runDir, "e2e.csv")
	exactByEval := scoreAll(o, results, truth, oracle)
	if err := writeCSV(csvPath, o, results, truth, exactByEval); err != nil {
		log.Fatal(err)
	}
	answersPath := filepath.Join(runDir, "answers.jsonl")
	if err := writeAnswers(answersPath, results, truth, exactByEval); err != nil {
		log.Fatal(err)
	}
	printSummary(o, results)
	fmt.Printf("csv: %s\nanswers: %s\n", csvPath, answersPath)
}

// armInitCol is the arm's topk.init_col; zero for the exact arm.
func (o options) armInitCol(arm e2e.Arm) int {
	switch {
	case arm == e2e.ArmExact:
		return 0
	case arm.FixedCMS():
		return o.cols[arm]
	}
	return o.initCol
}

type armResult struct {
	arm                     e2e.Arm
	run                     e2e.ArmRun
	afterPreload, afterLive pcapanomaly.PrometheusResources
	// vsExact and vsOracle score run.Queries[i]; vsExact[i] is nil when the
	// exact arm has no answer at that timestamp and range.
	vsExact  []*e2e.Score
	vsOracle []e2e.Score
}

// rangeExact is the oracle's answer for one (evaluation time, range).
type rangeExact struct {
	topK  []pcapanomaly.PrometheusTopK
	stats pcapanomaly.RangeStats
}

func keyOf(q e2e.LiveQuery) e2e.RangeEval { return e2e.RangeEval{Eval: q.Eval, Range: q.Range} }

// scoreAll scores every live query once; the CSV and the summary share it.
// The oracle aggregates each (evaluation time, range) once for every arm,
// since a long range sums many windows' maps.
func scoreAll(o options, results []armResult, truth map[e2e.RangeEval][]pcapanomaly.PrometheusTopK, oracle *pcapanomaly.ExactOracle) map[e2e.RangeEval]rangeExact {
	type ref struct{ arm, q int }
	byEval := map[e2e.RangeEval][]ref{}
	var order []e2e.RangeEval
	for i := range results {
		r := &results[i]
		r.vsExact = make([]*e2e.Score, len(r.run.Queries))
		r.vsOracle = make([]e2e.Score, len(r.run.Queries))
		for j, q := range r.run.Queries {
			k := keyOf(q)
			if _, ok := byEval[k]; !ok {
				order = append(order, k)
			}
			byEval[k] = append(byEval[k], ref{i, j})
		}
	}
	out := make(map[e2e.RangeEval]rangeExact, len(order))
	for _, k := range order {
		sums := oracle.Sums(k.Eval.Add(-k.Range), k.Eval)
		exact := e2e.AboveOf(sums, e2e.ThetaW(o.theta, k.Range, o.window))
		ex := rangeExact{topK: exact, stats: pcapanomaly.RangeStats{Cardinality: len(sums)}}
		for _, n := range sums {
			ex.stats.Bytes += n
		}
		out[k] = ex
		for _, rf := range byEval[k] {
			r := &results[rf.arm]
			q := r.run.Queries[rf.q]
			if ref, ok := truth[k]; ok {
				m := make(map[string]float64, len(ref))
				for _, x := range ref {
					m[x.SourceIP] = x.Bytes
				}
				s := e2e.ScoreAnswer(q.Answer.TopK, ref, func(key string) (float64, bool) { v, ok := m[key]; return v, ok })
				r.vsExact[rf.q] = &s
			}
			r.vsOracle[rf.q] = e2e.ScoreAnswer(q.Answer.TopK, exact, func(key string) (float64, bool) { return float64(sums[key]), true })
		}
	}
	return out
}

// answerSource says where an answer came from: the exact arm's engine, the
// sketch cache (its info annotation is present), or a sketch arm whose
// response carries no sketch-cache info -- an engine fallback, or a binary
// that does not report the annotation.
func answerSource(arm e2e.Arm, info e2e.CacheInfo) string {
	switch {
	case arm == e2e.ArmExact:
		return "engine"
	case info.Present:
		return "sketch_cache"
	default:
		return "no_cache_info"
	}
}

// answerHash identifies a returned top-k list (keys and values, in order),
// so equal answers are recognizable in the CSV; answers.jsonl holds the
// lists themselves.
func answerHash(topk []pcapanomaly.PrometheusTopK) string {
	h := sha256.New()
	for _, x := range topk {
		fmt.Fprintf(h, "%s=%s\n", x.SourceIP, strconv.FormatFloat(x.Bytes, 'g', -1, 64))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func writeCSV(path string, o options, results []armResult, truth map[e2e.RangeEval][]pcapanomaly.PrometheusTopK, exact map[e2e.RangeEval]rangeExact) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	scoreCols := func(prefix string) []string {
		return []string{prefix + "_precision", prefix + "_recall", prefix + "_mean_abs_error_bytes", prefix + "_max_abs_error_bytes", prefix + "_mean_rel_error", prefix + "_max_rel_error", prefix + "_mean_signed_error_bytes", prefix + "_scored_keys"}
	}
	header := []string{"run_id", "arm", "label_mode", "query_wall_time", "query_trace_time", "query_eval_time", "eval_snap_ns", "time_shift_ns",
		"range", "window", "flush", "speedup", "query_cadence", "write_concurrency", "retain", "theta_1m", "theta_w", "init_col", "sub_sketches", "controller", "controller_min_cols", "target_error",
		"preload_samples", "preload_wall_ns", "preload_write_ns", "preload_samples_per_second", "live_samples", "live_wall_ns", "live_write_ns",
		"rss_after_preload_bytes", "rss_after_live_bytes", "head_series", "tsdb_disk_bytes",
		"rss_bytes", "sketch_bytes", "sketch_bookkeeping_bytes", "sketch_windows", "window_sketch_bytes",
		"latency_ns", "ingest_lag_ns", "query_late_ns",
		"answer_source", "reported_layer", "reported_unseen_error", "reported_epsilon", "reported_error_envelope", "reported_late_samples_dropped", "warnings",
		"returned_keys", "true_heavy_hitters", "false_positives", "answer_hash", "range_bytes", "cardinality"}
	header = append(append(header, scoreCols("vs_exact")...), scoreCols("vs_oracle")...)
	_ = w.Write(header)
	for _, r := range results {
		in := r.run.Ingest
		for j, q := range r.run.Queries {
			vsExact, vsOracle := r.vsExact[j], r.vsOracle[j]
			ex := exact[keyOf(q)]
			row := []string{o.runID, string(r.arm), string(o.labelMode), q.Wall.UTC().Format(time.RFC3339Nano), q.Trace.UTC().Format(time.RFC3339Nano), q.Eval.Add(r.run.Shift).UTC().Format(time.RFC3339Nano), i64(int64(q.Trace.Sub(q.Eval))), i64(int64(r.run.Shift)),
				q.Range.String(), o.window.String(), o.flush.String(), num(o.speedup), o.cadence, strconv.Itoa(o.writeConcurrency), strconv.Itoa(o.retain), num(o.theta), num(e2e.ThetaW(o.theta, q.Range, o.window)), strconv.Itoa(o.armInitCol(r.arm)), runField(o, r.arm, "sub"), runField(o, r.arm, "controller"), runField(o, r.arm, "floor"), runField(o, r.arm, "te"),
				u(in.PreloadSamples), i64(int64(in.PreloadWall)), i64(int64(in.PreloadWrite)), num(in.PreloadSamplesPerSecond()), u(in.LiveSamples), i64(int64(in.LiveWall)), i64(int64(in.LiveWrite)),
				num(r.afterPreload.ResidentBytes), num(r.afterLive.ResidentBytes), num(r.afterLive.HeadSeries), u(r.afterLive.TSDBDiskBytes),
				optNum(q.Memory.ResidentBytes > 0, q.Memory.ResidentBytes), optNum(q.Memory.Present, q.Memory.SketchBytes), optNum(q.Memory.Present, q.Memory.BookkeepingBytes), optNum(q.Memory.Present, q.Memory.Windows), optNum(q.Memory.Present && q.Memory.Windows > 0, q.Memory.SketchBytes/q.Memory.Windows),
				i64(int64(q.Latency)), i64(int64(q.IngestLag)), i64(int64(q.Late)),
				answerSource(r.arm, q.Info), q.Info.Layer, q.Info.UnseenError, q.Info.Epsilon, q.Info.ErrorEnvelope, q.Info.LateSamplesDropped, strings.Join(q.Answer.Warnings, " | "),
				strconv.Itoa(len(q.Answer.TopK)), strconv.Itoa(len(ex.topK)), strconv.Itoa(falsePositives(q.Answer.TopK, ex.topK)), answerHash(q.Answer.TopK), u(ex.stats.Bytes), strconv.Itoa(ex.stats.Cardinality)}
			if vsExact != nil {
				row = append(row, scoreRow(*vsExact)...)
			} else {
				row = append(row, make([]string, 8)...)
			}
			row = append(row, scoreRow(vsOracle)...)
			_ = w.Write(row)
		}
	}
	w.Flush()
	return w.Error()
}

// answerLine is one answers.jsonl line: a full returned top-k. arm is an
// arm name, "exact_requery" (the exact arm re-queried after its live phase)
// or "oracle"; eval is trace time (unshifted).
type answerLine struct {
	Arm    string        `json:"arm"`
	Range  string        `json:"range"`
	Eval   string        `json:"eval"`
	Source string        `json:"answer_source,omitempty"`
	Unseen string        `json:"reported_unseen_error,omitempty"`
	TopK   []answerEntry `json:"topk"`
}

type answerEntry struct {
	Key   string  `json:"key"`
	Value float64 `json:"value"`
}

func entries(topk []pcapanomaly.PrometheusTopK) []answerEntry {
	out := make([]answerEntry, len(topk))
	for i, x := range topk {
		out[i] = answerEntry{x.SourceIP, x.Bytes}
	}
	return out
}

// writeAnswers writes every live query's full answer, then per (evaluation
// time, range) the exact arm's re-queried answer and the oracle's top-k.
func writeAnswers(path string, results []armResult, truth map[e2e.RangeEval][]pcapanomaly.PrometheusTopK, exact map[e2e.RangeEval]rangeExact) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	bw := bufio.NewWriter(f)
	enc := json.NewEncoder(bw)
	var keys []e2e.RangeEval
	for k := range exact {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if !keys[i].Eval.Equal(keys[j].Eval) {
			return keys[i].Eval.Before(keys[j].Eval)
		}
		return keys[i].Range < keys[j].Range
	})
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	for _, k := range keys {
		if t, ok := truth[k]; ok {
			if err := enc.Encode(answerLine{Arm: "exact_requery", Range: k.Range.String(), Eval: at(k.Eval), TopK: entries(t)}); err != nil {
				return err
			}
		}
		if err := enc.Encode(answerLine{Arm: "oracle", Range: k.Range.String(), Eval: at(k.Eval), TopK: entries(exact[k].topK)}); err != nil {
			return err
		}
	}
	for _, r := range results {
		for _, q := range r.run.Queries {
			if err := enc.Encode(answerLine{Arm: string(r.arm), Range: q.Range.String(), Eval: at(q.Eval), Source: answerSource(r.arm, q.Info), Unseen: q.Info.UnseenError, TopK: entries(q.Answer.TopK)}); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

func scoreRow(s e2e.Score) []string {
	return []string{num(s.Precision), num(s.Recall), num(s.MeanAbsError), num(s.MaxAbsError), num(s.MeanRelativeError), num(s.MaxRelativeError), num(s.MeanSignedError), strconv.Itoa(s.ScoredKeys)}
}

func printSummary(o options, results []armResult) {
	fmt.Printf("%-17s %6s %11s %8s %12s %8s %8s %9s %8s %9s %16s %12s %9s\n", "arm", "range", "preload/s", "rss_MiB", "win_sketch_B", "p50_ms", "p99_ms", "cache", "lag_ms", "late_ms", "overest_oracle_B", "rel_oracle", "precision")
	for _, r := range results {
		for _, w := range o.ranges {
			var lat []time.Duration
			var lag, late time.Duration
			var signed, relOracle, prec, winBytes float64
			var n, nExact, cache, nMem int
			for j, q := range r.run.Queries {
				if q.Range != w {
					continue
				}
				n++
				lat = append(lat, q.Latency)
				lag += q.IngestLag
				late += q.Late
				if q.Info.Present {
					cache++
				}
				if q.Memory.Present && q.Memory.Windows > 0 {
					winBytes += q.Memory.SketchBytes / q.Memory.Windows
					nMem++
				}
				vsOracle := r.vsOracle[j]
				relOracle += vsOracle.MeanRelativeError
				signed += vsOracle.MeanSignedError
				nExact++
				prec += vsOracle.Precision
			}
			if n == 0 {
				continue
			}
			fmt.Printf("%-17s %6s %11.0f %8.1f %12.0f %8.2f %8.2f %4d/%-4d %8.1f %9.1f %16.0f %12.4f %9.3f\n", r.arm, w, r.run.Ingest.PreloadSamplesPerSecond(), r.afterLive.ResidentBytes/(1<<20), div(winBytes, nMem),
				ms(e2e.Percentile(lat, 0.5)), ms(e2e.Percentile(lat, 0.99)), cache, n, ms(lag)/float64(n), ms(late)/float64(n), signed/float64(n), relOracle/float64(n), div(prec, nExact))
		}
	}
	fmt.Println("win_sketch_B: sketch bytes per 1-minute window (sketch_bytes / sketch_windows, mean over the queries);")
	fmt.Println("preload/s: preload samples per second of remote-write time; p50/p99: live query latency; lag: mean ingest lag at query time;")
	fmt.Println("late: mean time a query was sent after its slot; overest_oracle: mean (returned - true) bytes over the returned keys;")
	fmt.Println("rel_oracle: mean relative error of returned values vs the oracle; precision of the returned top-k vs the oracle's")
	for _, r := range results {
		if len(r.run.Queries) == 0 {
			fmt.Printf("%-17s preload only: %.0f samples/s, RSS after preload %.1f MiB\n", r.arm, r.run.Ingest.PreloadSamplesPerSecond(), r.afterPreload.ResidentBytes/(1<<20))
		}
	}
	for _, r := range results {
		if r.arm == e2e.ArmExact {
			continue
		}
		cache := 0
		for _, q := range r.run.Queries {
			if q.Info.Present {
				cache++
			}
		}
		if cache == 0 {
			fmt.Printf("note: arm %s: no answer carried the sketch-cache info (engine fallback, or a binary without the annotation)\n", r.arm)
		}
	}
	for _, r := range results {
		behind, late := 0, 0
		for _, q := range r.run.Queries {
			if q.IngestLag >= q.Range {
				behind++
			}
			if q.Late >= o.slotInterval {
				late++
			}
		}
		if behind > 0 {
			fmt.Printf("note: arm %s: at %d of %d queries ingestion lagged by at least the query range; ingest cannot sustain -speedup %g, and those answers cover a range not yet ingested\n", r.arm, behind, len(r.run.Queries), o.speedup)
		}
		if late > 0 {
			fmt.Printf("note: arm %s: %d of %d queries were sent at least one slot interval (%s) after they were due; queries over that range take longer than the interval\n", r.arm, late, len(r.run.Queries), o.slotInterval)
		}
	}
}

func buildPrometheus(repo, out string) error {
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	for _, c := range []*exec.Cmd{
		exec.Command("./restore_prometheus_patches.sh"),
		exec.Command("go", "build", "-o", abs, "./cmd/prometheus"),
	} {
		c.Dir = repo
		if c.Args[0] == "go" {
			c.Dir = filepath.Join(repo, "prometheus")
		}
		c.Stdout, c.Stderr = os.Stderr, os.Stderr
		log.Printf("build: %s (in %s)", strings.Join(c.Args, " "), c.Dir)
		if err := c.Run(); err != nil {
			return fmt.Errorf("build Prometheus: %w", err)
		}
	}
	return nil
}

func div(a float64, n int) float64 {
	if n == 0 {
		return 0
	}
	return a / float64(n)
}
func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
func num(v float64) string       { return strconv.FormatFloat(v, 'g', 9, 64) }

// optNum formats v, or "" when ok is false (a gauge the arm does not have).
func optNum(ok bool, v float64) string {
	if !ok {
		return ""
	}
	return num(v)
}
func u(v uint64) string  { return strconv.FormatUint(v, 10) }
func i64(v int64) string { return strconv.FormatInt(v, 10) }

// runField is one of a self-mending arm's run parameters as a CSV field
// ("" for other arms): sub (sub-sketches), controller, floor
// (controller_min_cols) or te (target_error).
func runField(o options, arm e2e.Arm, field string) string {
	run, ok := o.runs[arm]
	if !ok {
		return ""
	}
	base, opts, _ := e2e.ParseController(run.Controller)
	switch field {
	case "sub":
		return strconv.Itoa(o.subSketches)
	case "controller": // with its damping options; the floor has its own field
		opts.MinCols = 0
		return base + opts.String()
	case "floor":
		return strconv.Itoa(opts.MinCols)
	}
	return num(run.TargetError)
}

// falsePositives counts the returned keys that are not in ref.
func falsePositives(got, ref []pcapanomaly.PrometheusTopK) int {
	in := make(map[string]bool, len(ref))
	for _, x := range ref {
		in[x.SourceIP] = true
	}
	n := 0
	for _, x := range got {
		if !in[x.SourceIP] {
			n++
		}
	}
	return n
}
