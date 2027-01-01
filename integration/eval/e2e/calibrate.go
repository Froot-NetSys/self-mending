package e2e

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/prometheus/model/labels"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// CalibrationConfig is an offline replay of the trace: its single-key
// samples (same flush and labels as the live runs) go into in-process
// sketch caches built from the YAML the harness writes, the query is
// answered at every window end, and each answer is scored against the exact
// oracle. No Prometheus is involved.
type CalibrationConfig struct {
	Paths    []string
	Duration time.Duration // optional bound on the concatenated trace
	Flush    time.Duration
	Window   time.Duration // window = query range
	K        int
	// MinCol is the self-mending caches' init_col when InitCol is 0; MaxCol
	// is the widest fixed width a target search replays.
	MinCol, MaxCol int
	// InitCol is the self-mending caches' init_col; 0 uses MinCol.
	InitCol int
	// ExcludeAfterSplice marks the first that many windows after each
	// capture splice (the traffic jump between concatenated captures) as
	// Excluded.
	ExcludeAfterSplice int
	// StartSpan, if > 0, is the trace's first part (WindowError.Start):
	// the windows ending within StartSpan of the trace start. Zero uses the
	// first capture (the windows before the first splice).
	StartSpan time.Duration
	// DropAnswers keeps only the size of each window's answer, not its
	// keys: a long trace with many windows and low-precision widths
	// otherwise holds millions of returned keys per cache.
	DropAnswers bool
	// SMMaxCol is the self-mending caches' topk.max_col (0: engine
	// default); see SketchCacheConfig.MaxCol.
	SMMaxCol int
	// Theta, if > 0, scores the threshold query (P6) instead of top-k: the
	// caches keep threshold-admitted candidate sets (topk.threshold_min =
	// Theta) and a range of N windows returns every source above N x Theta.
	// HeavyHitters is then unused.
	Theta float64
	// SubSketches is the self-mending caches' topk.sub_sketches (0: engine
	// default).
	SubSketches int
	// Key is the label the queries group by: src-only (default, src_ip) or
	// cache-key (key).
	Key pcapanomaly.LabelMode
	// HeavyHitters, if > 0, builds the caches as the e2e heap arms do
	// (topk.heavy_hitters with this capacity, plus heavy_hitters_ranges):
	// every answer comes from the per-window heaps' candidates. Zero keeps a
	// full key registry.
	HeavyHitters int
	// Ranges, if set, also answers the query over each range W (a whole
	// number of windows) at every window end, from the same caches, into
	// Calibration.Ranges (see RangeResult; ranges.go). The caches then
	// retain max(3, longest W/Window + 2) windows; the per-window outputs
	// do not depend on the retention.
	Ranges []time.Duration
	Dir    string // where the generated YAMLs go
	Logf   func(string, ...any)
}

// WindowError is one window's score.
type WindowError struct {
	End    time.Time // evaluation time (window end), trace time
	Start  bool      // the window lies in the trace's first part (StartSpan)
	Score  Score     // the cache's top-k answer against the oracle
	SubCol int       // the sketch's per-sub-sketch width over the window
	Unseen float64   // the self-mending sketch's reported unseen error (0 for cms)
	// Cols is the window's mean total width, its counters over its rows
	// (the rows of an aligned layout differ), so a fixed CMS of width Cols
	// holds as many counters.
	Cols int
	// WindowSketchBytes is this window's sketch memory: 8 bytes per
	// Count-Min counter of the one window the answer read (the sketch
	// bytes per 1-minute window, the memory metric of every output; 0 for
	// a declined window).
	WindowSketchBytes int64
	// Excluded marks one of the first windows after a capture splice
	// (CalibrationConfig.ExcludeAfterSplice).
	Excluded bool
	// Declined is set when the cache did not answer the window.
	Declined bool
	// TrueHH is the window's exact answer size: k for top-k, the number of
	// sources above the threshold for the threshold query.
	TrueHH int
	// TrueRel scores only the returned keys that are in the exact top-k
	// (true positives): mean and max relative error of their values. FP
	// counts the returned keys outside the exact top-k, FPRel their mean
	// relative error (0 when none, +Inf for a key whose true value is 0).
	TrueRelMean, TrueRelMax float64
	FP                      int
	FPRelMean               float64
	// Epsilon and Envelope are the info annotation's epsilon and
	// error_envelope (TopKStats.Epsilon, and Envelope of the widest
	// returned group).
	Epsilon, Envelope float64
	// Answer is the returned top-k: each key's estimate and true value
	// (nil with CalibrationConfig.DropAnswers). Returned is its size.
	Answer   []KeyValue
	Returned int
}

// KeyValue is one top-k key: Est is the sketch's estimate (0 for the
// exact top-k), True the oracle's value.
type KeyValue struct {
	Key  string  `json:"key"`
	Est  float64 `json:"est,omitempty"`
	True float64 `json:"true"`
}

// SMSpec names a self-mending replay: its topk.controller (empty is the
// engine default) and target_error.
type SMSpec struct {
	Controller  string
	TargetError float64
}

func (s SMSpec) String() string {
	c := s.Controller
	if c == "" {
		c = "default"
	}
	return c + "@" + strconv.FormatFloat(s.TargetError, 'g', -1, 64)
}

// trueRelErrors scores answer against the exact top-k set ref (see
// WindowError.TrueRelMean).
func trueRelErrors(answer []KeyValue, ref map[string]bool) (mean, max float64, fp int, fpMean float64) {
	tp := 0
	for _, a := range answer {
		r := math.Inf(1)
		if a.True > 0 {
			r = math.Abs(a.Est-a.True) / a.True
		}
		if ref[a.Key] {
			tp++
			mean += r
			max = math.Max(max, r)
		} else {
			fp++
			fpMean += r
		}
	}
	if tp > 0 {
		mean /= float64(tp)
	} else {
		mean = math.Inf(1) // no true key returned
	}
	if fp > 0 {
		fpMean /= float64(fp)
	}
	return mean, max, fp, fpMean
}

// Calibration is the outcome of a replay.
type Calibration struct {
	Trace       Trace
	StartEnd    time.Time             // windows ending at or before this lie in the first part
	CMS         map[int][]WindowError // every evaluated width
	SelfMending map[SMSpec][]WindowError
	// ExactTopK is the oracle's top-k per scored window, in window order.
	ExactTopK [][]KeyValue
	// Ranges holds, per replayed cache, its answer over every configured
	// range at every window end with full coverage (CalibrationConfig.Ranges).
	Ranges []RangeRow
}

// prepareCalibration scans the trace into the oracle and lists the whole
// windows' ends.
func prepareCalibration(c CalibrationConfig) (Calibration, *pcapanomaly.ExactOracle, []time.Time, error) {
	logf := c.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	oracle := pcapanomaly.NewExactOracle(c.Window)
	tr, err := WalkTrace(c.Paths, c.Flush, c.Duration, func(e pcapanomaly.Event) error { oracle.Add(e); return nil })
	if err != nil {
		return Calibration{}, nil, nil, err
	}
	cal := Calibration{Trace: tr, StartEnd: tr.End, CMS: map[int][]WindowError{}, SelfMending: map[SMSpec][]WindowError{}}
	if len(tr.FileStarts) > 1 {
		cal.StartEnd = tr.FileStarts[1]
	}
	if c.StartSpan > 0 {
		cal.StartEnd = tr.Start.Add(c.StartSpan)
	}
	var ends []time.Time
	for e := ceilTo(tr.Start, c.Window).Add(c.Window); !e.After(tr.End); e = e.Add(c.Window) {
		ends = append(ends, e)
	}
	if len(ends) == 0 {
		return cal, nil, nil, fmt.Errorf("trace [%s, %s) holds no whole window", tr.Start, tr.End)
	}
	for _, w := range c.Ranges {
		if w <= 0 || w%c.Window != 0 {
			return cal, nil, nil, fmt.Errorf("query range %s is not a whole number of %s windows", w, c.Window)
		}
	}
	logf("calibration: %d windows, first part ends at %s", len(ends), cal.StartEnd.Format(time.RFC3339))

	return cal, oracle, ends, nil
}

func dedupe(cols []int, done map[int][]WindowError) []int {
	seen := map[int]bool{}
	var out []int
	for _, col := range cols {
		if _, ok := done[col]; !ok && !seen[col] {
			seen[col] = true
			out = append(out, col)
		}
	}
	return out
}

type calibrationCache struct {
	cache  *sketchcache.Cache
	col    int    // > 0 for a fixed CMS
	sm     SMSpec // otherwise
	scores []WindowError
	ranges []RangeResult
}

// calibrationRetain is the closed windows a calibration cache retains: the
// 1-window query's window plus margin.
const calibrationRetain = 3

// replay inserts the trace into one cache per width and per self-mending
// target, scoring each at every window end.
func (cal *Calibration) replay(c CalibrationConfig, oracle *pcapanomaly.ExactOracle, ends []time.Time, cols []int, sms []SMSpec) error {
	var caches []*calibrationCache
	newCache := func(name string, arm Arm, cfg SketchCacheConfig) (*sketchcache.Cache, error) {
		yaml, err := SketchCacheYAML(arm, cfg)
		if err != nil {
			return nil, err
		}
		path := filepath.Join(c.Dir, "calibrate-"+name+".yaml")
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			return nil, err
		}
		sc, err := sketchcache.LoadYAML(path)
		if err != nil {
			return nil, err
		}
		return sketchcache.New(sc)
	}
	label := c.Key.KeyLabel()
	base := SketchCacheConfig{Metric: c.Key.MetricName(), GroupBy: []string{label}, Window: c.Window, Retain: max(calibrationRetain, int(MaxRange(c.Ranges)/c.Window)+2)}
	cmsArm, smArm := ArmCMS, ArmSelfMending
	base.SubSketches, base.MaxCol = c.SubSketches, c.SMMaxCol
	switch {
	case c.Theta > 0:
		cmsArm, smArm, base.Threshold = ArmCMSSafeThr, ArmSMEWMAThr, c.Theta
	case c.HeavyHitters > 0:
		cmsArm, smArm, base.HeavyHitters = ArmCMSSafeHeap, ArmSelfMendingHeap, c.HeavyHitters
	}
	hq := hhQuery{K: c.K, Theta: c.Theta, Metric: c.Key.MetricName(), Label: label}
	for _, col := range cols {
		cfg := base
		cfg.InitCol = col
		sc, err := newCache("cms-"+strconv.Itoa(col), cmsArm, cfg)
		if err != nil {
			return fmt.Errorf("cms width %d: %w", col, err)
		}
		caches = append(caches, &calibrationCache{cache: sc, col: col})
	}
	for _, spec := range sms {
		cfg := base
		cfg.InitCol, cfg.TargetError, cfg.Controller = c.MinCol, spec.TargetError, spec.Controller
		if err := cfg.SetController(spec.Controller); err != nil {
			return fmt.Errorf("self-mending %s: %w", spec, err)
		}
		if c.InitCol > 0 {
			cfg.InitCol = c.InitCol
		}
		sc, err := newCache("self-mending-"+spec.String(), smArm, cfg)
		if err != nil {
			return fmt.Errorf("self-mending %s: %w", spec, err)
		}
		caches = append(caches, &calibrationCache{cache: sc, sm: spec})
	}
	if c.Logf != nil {
		c.Logf("calibration: replaying into %d caches (cms widths %v, self-mending %v)", len(caches), cols, sms)
	}
	recordExact := len(cal.ExactTopK) == 0

	excluded := excludedWindows(ends, cal.Trace.FileStarts, c.ExcludeAfterSplice)
	q := sketchcache.TopKQuery{Metric: c.Key.MetricName(), Func: "sum_over_time", RangeMS: c.Window.Milliseconds(), K: c.K, Agg: true, Grouping: []string{label}}
	next := 0
	firstWindowStart := ceilTo(cal.Trace.Start, c.Window)
	score := func(end time.Time) {
		ex := excluded[next]
		start := end.Add(-c.Window)
		winSums := oracle.Sums(start, end)
		ref := hq.truth(winSums, 1)
		refSet := make(map[string]bool, len(ref))
		exactKV := make([]KeyValue, len(ref))
		for i, x := range ref {
			refSet[x.SourceIP] = true
			exactKV[i] = KeyValue{Key: x.SourceIP, True: x.Bytes}
		}
		if recordExact {
			cal.ExactTopK = append(cal.ExactTopK, exactKV)
		}
		var truths []*rangeTruth
		for _, rw := range c.Ranges {
			if RangeCovered(end, rw, firstWindowStart) {
				truths = append(truths, newRangeTruth(oracle, hq, end, rw, c.Window, cal.Trace.FileStarts))
			}
		}
		var wg sync.WaitGroup
		for _, cc := range caches {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := WindowError{End: end, Start: !end.After(cal.StartEnd), Excluded: ex, TrueHH: len(ref)}
				groups, st, ok, err := hq.answer(cc.cache, q, 1, end.UnixMilli())
				if err == nil && ok {
					got := make([]pcapanomaly.PrometheusTopK, len(groups))
					keys := make([]string, len(groups))
					for i, g := range groups {
						keys[i] = g.Labels.Get(label)
						got[i] = pcapanomaly.PrometheusTopK{SourceIP: keys[i], Bytes: g.Value}
					}
					counts := map[string]float64{}
					for _, k := range keys {
						counts[k] = float64(winSums[k])
					}
					w.Score = ScoreAnswer(got, ref, func(k string) (float64, bool) { return counts[k], true })
					w.SubCol, w.Unseen, w.Epsilon = st.SubCol, st.Unseen, st.Epsilon
					w.WindowSketchBytes = 8 * int64(st.Cells)
					if st.Row > 0 {
						w.Cols = st.Cells / st.Row // mean total width; mixed-row layouts differ per row
					}
					w.Answer = make([]KeyValue, len(groups))
					for i, g := range groups {
						w.Answer[i] = KeyValue{Key: keys[i], Est: g.Value, True: counts[keys[i]]}
						w.Envelope = math.Max(w.Envelope, st.Envelope(q.Func, g.Keys))
					}
					w.TrueRelMean, w.TrueRelMax, w.FP, w.FPRelMean = trueRelErrors(w.Answer, refSet)
					w.Returned = len(w.Answer)
					if c.DropAnswers {
						w.Answer = nil
					}
				} else {
					// A declined window counts as a miss of the target.
					w.Declined = true
					w.Score = Score{MeanRelativeError: 1, MaxRelativeError: 1, MeanSignedError: math.Inf(1)}
					w.TrueRelMean, w.TrueRelMax = math.Inf(1), math.Inf(1)
				}
				cc.scores = append(cc.scores, w)
				for _, rt := range truths {
					cc.ranges = append(cc.ranges, answerRange(cc.cache, rt, hq))
				}
			}()
		}
		wg.Wait()
	}
	agg := pcapanomaly.NewFlowAggregator(c.Flush)
	insert := func(ds []pcapanomaly.FlowDelta) error {
		if len(ds) == 0 {
			return nil
		}
		at := ds[0].Timestamp
		for next < len(ends) && at.After(ends[next]) {
			score(ends[next])
			next++
		}
		sums := map[string]float64{}
		for _, d := range ds {
			sums[d.Key.SourceIP] += float64(d.Bytes)
		}
		batch := make([]sketchcache.Sample, 0, len(sums))
		for src, v := range sums {
			batch = append(batch, sketchcache.Sample{Labels: labels.FromStrings("__name__", c.Key.MetricName(), label, src), T: at.UnixMilli(), V: v})
		}
		var wg sync.WaitGroup
		errs := make([]error, len(caches))
		for i, cc := range caches {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if failed, err := cc.cache.InsertBatch(batch); failed > 0 {
					errs[i] = fmt.Errorf("%d samples failed: %w", failed, err)
				}
			}()
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return err
			}
		}
		return nil
	}
	_, err := WalkTrace(c.Paths, c.Flush, c.Duration, func(e pcapanomaly.Event) error { return insert(agg.Add(e)) })
	if err == nil {
		err = insert(agg.Flush())
	}
	if err != nil {
		return err
	}
	for next < len(ends) {
		score(ends[next])
		next++
	}
	for _, cc := range caches {
		if cc.col > 0 {
			cal.CMS[cc.col] = cc.scores
		} else {
			cal.SelfMending[cc.sm] = cc.scores
		}
		for _, r := range cc.ranges {
			row := RangeRow{Sketch: "self_mending", Spec: cc.sm, RangeResult: r}
			if cc.col > 0 {
				row = RangeRow{Sketch: "cms", Col: cc.col, RangeResult: r}
			}
			cal.Ranges = append(cal.Ranges, row)
		}
	}
	return nil
}

// excludedWindows marks, for the windows ending at ends (ascending), the
// first n windows after each capture splice: the windows whose end lies
// after the start of capture i >= 1. A window ending exactly at a capture's
// start holds none of its samples (samples are stamped at their flush
// interval's end, after the capture's first packet), so it is not one.
func excludedWindows(ends []time.Time, fileStarts []time.Time, n int) []bool {
	out := make([]bool, len(ends))
	if n <= 0 {
		return out
	}
	for _, s := range fileStarts[min(1, len(fileStarts)):] {
		i := sort.Search(len(ends), func(i int) bool { return ends[i].After(s) })
		for j := i; j < i+n && j < len(ends); j++ {
			out[j] = true
		}
	}
	return out
}
