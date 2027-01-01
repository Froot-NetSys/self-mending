package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"

	"github.com/froot-netsys/self-mending/integration/eval/query"
)

// fakeBackend is a minimal stand-in for Prometheus/VictoriaMetrics: it speaks
// the same two endpoints this harness uses -- snappy+prompb remote_write on
// /api/v1/write, and /api/v1/query answering the one count_over_time shape
// Dataset builds -- and nothing else.
//
// It exists so the harness itself (timestamp layout, remote_write encoding,
// PromQL construction, response decoding, readiness polling, reduction to a
// Row) is covered by `go test ./...` with no Docker anywhere. What it
// deliberately does NOT do is stand in for a real backend's latency: the actual
// numbers in figure2_backends.csv only ever come from real containers.
type fakeBackend struct {
	mu sync.Mutex
	// samples is run|shape|key -> the timestamps written for that series.
	samples map[string][]int64
	// hideFirst withholds this many /api/v1/query answers (reporting zero
	// samples) before the data becomes visible, standing in for a backend that
	// has not flushed a write yet.
	hideFirst int
	queries   []string
	writes    int
}

func newFake() *fakeBackend { return &fakeBackend{samples: map[string][]int64{}} }

func (f *fakeBackend) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/write", f.handleWrite)
	mux.HandleFunc("/api/v1/query", f.handleQuery)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (f *fakeBackend) handleWrite(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get("Content-Encoding"); got != "snappy" {
		http.Error(w, "Content-Encoding = "+got+", want snappy", http.StatusBadRequest)
		return
	}
	if got := r.Header.Get("Content-Type"); got != "application/x-protobuf" {
		http.Error(w, "Content-Type = "+got+", want application/x-protobuf", http.StatusBadRequest)
		return
	}
	compressed, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	raw, err := snappy.Decode(nil, compressed)
	if err != nil {
		http.Error(w, "snappy: "+err.Error(), http.StatusBadRequest)
		return
	}
	var req prompb.WriteRequest
	if err := req.Unmarshal(raw); err != nil {
		http.Error(w, "protobuf: "+err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	for _, ts := range req.Timeseries {
		lbls := map[string]string{}
		for _, l := range ts.Labels {
			lbls[l.Name] = l.Value
		}
		key := lbls["__name__"] + "|" + lbls["run"] + "|" + lbls["shape"] + "|" + lbls["key"]
		var last int64
		for i, s := range ts.Samples {
			if i > 0 && s.Timestamp <= last {
				http.Error(w, "out-of-order sample within a series", http.StatusBadRequest)
				return
			}
			last = s.Timestamp
			f.samples[key] = append(f.samples[key], s.Timestamp)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// exprRe matches exactly the two expressions Dataset builds and nothing else --
// if the harness ever changes their shape, these tests fail loudly rather than
// silently measuring a different query.
var exprRe = regexp.MustCompile(
	`^(sum\()?count_over_time\((\w+)\{run="([^"]*)",shape="([^"]*)"(?:,key=~"([^"]*)")?\}\[(\d+)ms\]\)\)?$`)

func (f *fakeBackend) handleQuery(w http.ResponseWriter, r *http.Request) {
	expr := r.URL.Query().Get("query")
	atSec, err := strconv.ParseFloat(r.URL.Query().Get("time"), 64)
	if err != nil {
		writeJSON(w, map[string]any{"status": "error", "errorType": "bad_data", "error": "bad time"})
		return
	}
	atMS := int64(atSec * 1000)

	m := exprRe.FindStringSubmatch(expr)
	if m == nil {
		writeJSON(w, map[string]any{"status": "error", "errorType": "bad_data", "error": "unparseable: " + expr})
		return
	}
	aggregated, metric, run, shape, keyRe, rangeStr := m[1] != "", m[2], m[3], m[4], m[5], m[6]
	rangeMS, _ := strconv.ParseInt(rangeStr, 10, 64)

	wanted := map[string]bool{}
	for _, k := range strings.Split(keyRe, "|") {
		wanted[k] = true
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hideFirst > 0 {
		f.hideFirst--
		writeJSON(w, map[string]any{"status": "success",
			"data": map[string]any{"resultType": "vector", "result": []any{}}})
		return
	}
	f.queries = append(f.queries, expr)

	prefix := metric + "|" + run + "|" + shape + "|"
	type point struct {
		key   string
		count int
	}
	var points []point
	for series, timestamps := range f.samples {
		if !strings.HasPrefix(series, prefix) {
			continue
		}
		key := strings.TrimPrefix(series, prefix)
		if keyRe != "" && !wanted[key] {
			continue
		}
		n := 0
		for _, ts := range timestamps {
			// count_over_time's range is left-open, right-closed.
			if ts > atMS-rangeMS && ts <= atMS {
				n++
			}
		}
		if n > 0 {
			points = append(points, point{key, n})
		}
	}

	result := []any{}
	if aggregated {
		total := 0
		for _, p := range points {
			total += p.count
		}
		if total > 0 {
			result = append(result, vectorPoint(nil, atSec, total))
		}
	} else {
		for _, p := range points {
			result = append(result, vectorPoint(map[string]string{"key": p.key, "shape": shape}, atSec, p.count))
		}
	}
	writeJSON(w, map[string]any{"status": "success",
		"data": map[string]any{"resultType": "vector", "result": result}})
}

func vectorPoint(metric map[string]string, atSec float64, v int) map[string]any {
	if metric == nil {
		metric = map[string]string{}
	}
	return map[string]any{"metric": metric, "value": []any{atSec, strconv.Itoa(v)}}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// testConfig is small enough to run in a unit test but still spans several
// window counts and key counts.
func testConfig(url string, endMS int64) Config {
	wl := query.DefaultWorkloadConfig()
	wl.Domain = 64
	wl.InsertsPerWindow = 200

	cfg := DefaultConfig()
	cfg.Workload = wl
	cfg.Targets = []Target{{Name: Prometheus, BaseURL: url}}
	cfg.Windows = []int{1, 3}
	cfg.Keys = []int{1, 8}
	cfg.Reps = 3
	cfg.Warmup = 1
	cfg.SampleIntervalMS = 1
	cfg.EndMS = endMS
	cfg.ReadyTimeout = 5 * time.Second
	cfg.ReadyPoll = time.Millisecond
	cfg.HTTPTimeout = 10 * time.Second
	return cfg
}

// trueCounts replays the same draws the sketches are built from, so a test can
// know the exact per-key totals across a range without asking either a sketch
// or a backend. It mirrors query_test.go's countPerKey deliberately.
func trueCounts(cfg Config, windows int) map[string]float64 {
	counts := map[string]float64{}
	for _, window := range query.WindowValues(cfg.Workload, windows) {
		for _, v := range window {
			counts[query.FormatKey(v)]++
		}
	}
	return counts
}

func TestRunMeasuresEveryPointAndCountsExactly(t *testing.T) {
	f := newFake()
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())

	rows, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := len(cfg.Windows) * len(cfg.Keys); len(rows) != want {
		t.Fatalf("got %d rows, want %d", len(rows), want)
	}

	for _, r := range rows {
		if r.Backend != Prometheus {
			t.Errorf("row backend = %q, want %q", r.Backend, Prometheus)
		}
		if r.Reps != cfg.Reps {
			t.Errorf("windows=%d keys=%d: Reps = %d, want %d", r.Windows, r.Keys, r.Reps, cfg.Reps)
		}
		if r.MinTotalNs <= 0 || r.TotalNs <= 0 {
			t.Errorf("windows=%d keys=%d: non-positive timing min=%v mean=%v",
				r.Windows, r.Keys, r.MinTotalNs, r.TotalNs)
		}
		if r.MinTotalNs > r.TotalNs || r.TotalNs > r.MaxTotalNs {
			t.Errorf("windows=%d keys=%d: min (%v) <= mean (%v) <= max (%v) violated",
				r.Windows, r.Keys, r.MinTotalNs, r.TotalNs, r.MaxTotalNs)
		}
		if want := float64(r.Windows*cfg.Workload.InsertsPerWindow*int(cfg.SampleIntervalMS)) / 1000; r.RangeSeconds != want {
			t.Errorf("windows=%d: RangeSeconds = %v, want %v", r.Windows, r.RangeSeconds, want)
		}
		if want := r.Windows * cfg.Workload.InsertsPerWindow; r.IngestedSamples != want {
			t.Errorf("windows=%d: IngestedSamples = %d, want %d", r.Windows, r.IngestedSamples, want)
		}
		if r.Series > r.Keys {
			t.Errorf("windows=%d keys=%d: matched %d series, cannot exceed the key count",
				r.Windows, r.Keys, r.Series)
		}

		// The backend's count_over_time is the EXACT truth over the stored
		// samples -- unlike a sketch, which upper-bounds it. That exactness is
		// what makes this checkable at all, and it is the check that both
		// halves of Figure 2 really ingested the same draws.
		truth := trueCounts(cfg, r.Windows)
		var want float64
		for i := 0; i < r.Keys; i++ {
			want += truth[query.FormatKey(float64(i))]
		}
		if r.Checksum != want {
			t.Errorf("windows=%d keys=%d: checksum %v, want the exact true total %v",
				r.Windows, r.Keys, r.Checksum, want)
		}
		if want <= 0 {
			t.Errorf("windows=%d keys=%d: degenerate point, no queried key was ever drawn", r.Windows, r.Keys)
		}
	}
}

// TestAccuracyCheckOffLeavesEveryRowUntouched is the flag-off guarantee: a
// default backend run carries no accuracy numbers at all, and builds no
// in-process sketches to produce them.
func TestAccuracyCheckOffLeavesEveryRowUntouched(t *testing.T) {
	f := newFake()
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())

	rows, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, r := range rows {
		if r.AccuracyChecked {
			t.Errorf("windows=%d keys=%d: AccuracyChecked = true with Config.AccuracyCheck unset",
				r.Windows, r.Keys)
		}
		if r.TrueTotal != 0 || r.SketchChecksum != 0 || r.SketchVsTruePct != 0 ||
			r.UnseenError != 0 || r.UnseenErrorEWMA != 0 {
			t.Errorf("windows=%d keys=%d: accuracy fields populated on a default run: %+v",
				r.Windows, r.Keys, r)
		}
	}
}

// TestAccuracyCheckReportsExactVsSketch is the cross-check this flag exists to
// make legible: the backend's count_over_time is an EXACT aggregate over stored
// samples, so it must equal the ground truth replayed from the draws to the
// last count, while self-mending's sketch over the same draws must land at or
// above that truth, never below.
//
// This is a check on the harness and the relation between the two halves, not
// on any backend's speed -- the fake here counts samples exactly, which is
// precisely what a real Prometheus or VictoriaMetrics does for this query.
func TestAccuracyCheckReportsExactVsSketch(t *testing.T) {
	f := newFake()
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())
	cfg.AccuracyCheck = true

	rows, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	for _, r := range rows {
		if !r.AccuracyChecked {
			t.Fatalf("windows=%d keys=%d: AccuracyChecked = false with the flag set", r.Windows, r.Keys)
		}
		truth := trueCounts(cfg, r.Windows)
		var want float64
		for i := 0; i < r.Keys; i++ {
			want += truth[query.FormatKey(float64(i))]
		}
		if r.TrueTotal != want {
			t.Errorf("windows=%d keys=%d: TrueTotal = %v, want %v", r.Windows, r.Keys, r.TrueTotal, want)
		}
		if r.Checksum != r.TrueTotal {
			t.Errorf("windows=%d keys=%d: the backend answered %v but the exact truth is %v; "+
				"count_over_time is an exact aggregate and must agree",
				r.Windows, r.Keys, r.Checksum, r.TrueTotal)
		}
		if r.SketchChecksum < r.TrueTotal {
			t.Errorf("windows=%d keys=%d: sketch answered %v, BELOW the exact truth %v; "+
				"a Count-Min sketch never undershoots", r.Windows, r.Keys, r.SketchChecksum, r.TrueTotal)
		}
		if r.SketchVsTruePct < 0 {
			t.Errorf("windows=%d keys=%d: SketchVsTruePct = %v, cannot be negative",
				r.Windows, r.Keys, r.SketchVsTruePct)
		}
		if want := query.OverestimatePct(r.SketchChecksum, r.TrueTotal); r.SketchVsTruePct != want {
			t.Errorf("windows=%d keys=%d: SketchVsTruePct = %v, want %v",
				r.Windows, r.Keys, r.SketchVsTruePct, want)
		}
		if r.UnseenError < 0 || r.UnseenErrorEWMA < 0 {
			t.Errorf("windows=%d keys=%d: negative unseen error %v / %v",
				r.Windows, r.Keys, r.UnseenError, r.UnseenErrorEWMA)
		}
	}
}

// TestAccuracyCheckAddsNoQueries pins that the accuracy pass never touches a
// backend: everything it needs comes from in-process sketches over the same
// draws, so the number of round trips a run makes must not change with the flag.
func TestAccuracyCheckAddsNoQueries(t *testing.T) {
	count := func(accuracy bool) (queries, writes int) {
		f := newFake()
		srv := f.server(t)
		cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())
		cfg.AccuracyCheck = accuracy
		if _, err := Run(context.Background(), cfg); err != nil {
			t.Fatalf("Run(accuracy=%v): %v", accuracy, err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.queries), f.writes
	}
	offQ, offW := count(false)
	onQ, onW := count(true)
	if offQ != onQ {
		t.Errorf("backend saw %d queries with the accuracy check off and %d with it on; "+
			"the accuracy pass must not query anything", offQ, onQ)
	}
	if offW != onW {
		t.Errorf("backend saw %d writes with the accuracy check off and %d with it on", offW, onW)
	}
}

// TestRunIngestsOncePerShape pins the ingest-once-then-query-many discipline:
// the whole point of this harness is that ingestion is NOT inside the timed
// section, so a shape's data must be written exactly once however many key
// counts are then queried against it.
func TestRunIngestsOncePerShape(t *testing.T) {
	f := newFake()
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())

	if _, err := Run(context.Background(), cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	for series, ts := range f.samples {
		seen := map[int64]bool{}
		for _, at := range ts {
			if seen[at] {
				t.Fatalf("series %s got timestamp %d twice: a shape was ingested more than once",
					series, at)
			}
			seen[at] = true
		}
	}

	// One query per (windows) readiness probe, plus (warmup+reps) per
	// (windows, keys) point.
	wantQueries := len(cfg.Windows) + len(cfg.Windows)*len(cfg.Keys)*(cfg.Warmup+cfg.Reps)
	if len(f.queries) != wantQueries {
		t.Errorf("backend saw %d queries, want %d", len(f.queries), wantQueries)
	}
}

// TestWaitQueryablePollsUntilTheDataIsThere is the reason readiness is a polled
// condition rather than a fixed sleep: a backend that has not yet made a write
// visible must be waited out, not measured against.
func TestWaitQueryablePollsUntilTheDataIsThere(t *testing.T) {
	f := newFake()
	f.hideFirst = 4
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())
	cfg.Windows = []int{2}
	cfg.Keys = []int{4}

	rows, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rows) != 1 || rows[0].Checksum <= 0 {
		t.Fatalf("expected one non-degenerate row, got %+v", rows)
	}
	if f.hideFirst != 0 {
		t.Errorf("readiness poll gave up early: %d hidden answers left", f.hideFirst)
	}
}

func TestWaitQueryableGivesUpEventually(t *testing.T) {
	f := newFake()
	f.hideFirst = 1 << 20 // never becomes visible
	srv := f.server(t)
	cfg := testConfig(srv.URL, time.Now().Add(-2*time.Minute).UnixMilli())
	cfg.Windows = []int{1}
	cfg.Keys = []int{4}
	cfg.ReadyTimeout = 50 * time.Millisecond

	if _, err := Run(context.Background(), cfg); err == nil {
		t.Fatal("Run succeeded against a backend that never returned the data; want a timeout error")
	} else if !strings.Contains(err.Error(), "queryable") {
		t.Errorf("error %q does not mention the readiness wait", err)
	}
}

func TestBuildDatasetTimeLayout(t *testing.T) {
	cfg := testConfig("http://unused", 1_700_000_000_000)
	const windows = 4
	d := BuildDataset(cfg, "r1", windows, cfg.EndMS)

	if d.Samples != windows*cfg.Workload.InsertsPerWindow {
		t.Fatalf("Samples = %d, want %d", d.Samples, windows*cfg.Workload.InsertsPerWindow)
	}
	if want := int64(cfg.Workload.InsertsPerWindow) * cfg.SampleIntervalMS; d.WindowMS != want {
		t.Errorf("WindowMS = %d, want %d", d.WindowMS, want)
	}
	if want := int64(windows) * d.WindowMS; d.RangeMS != want {
		t.Errorf("RangeMS = %d, want %d", d.RangeMS, want)
	}

	var total int
	newest, oldest := int64(0), int64(1<<62)
	for _, s := range d.Series {
		total += len(s.TimestampsMS)
		for i, ts := range s.TimestampsMS {
			if i > 0 && ts <= s.TimestampsMS[i-1] {
				t.Fatalf("key %q timestamps not strictly increasing: %v", s.Key, s.TimestampsMS)
			}
			// Every sample must land inside the range the query asks for, or
			// the row would claim a range it did not actually cover.
			if ts <= d.EndMS-d.RangeMS || ts > d.EndMS {
				t.Fatalf("key %q sample at %d falls outside (%d, %d]",
					s.Key, ts, d.EndMS-d.RangeMS, d.EndMS)
			}
			newest = max(newest, ts)
			oldest = min(oldest, ts)
		}
	}
	if total != d.Samples {
		t.Errorf("series hold %d samples, want %d", total, d.Samples)
	}
	if newest != d.EndMS {
		t.Errorf("newest sample at %d, want the range end %d", newest, d.EndMS)
	}
	if want := d.EndMS - int64(d.Samples-1)*cfg.SampleIntervalMS; oldest != want {
		t.Errorf("oldest sample at %d, want %d", oldest, want)
	}
}

// TestBuildDatasetUsesTheSameDrawsAsTheSketches is the load-bearing claim of
// this whole comparison: the backend half and the in-process half must be
// looking at identical data, or their numbers describe two different workloads.
func TestBuildDatasetUsesTheSameDrawsAsTheSketches(t *testing.T) {
	cfg := testConfig("http://unused", 1_700_000_000_000)
	const windows = 3
	d := BuildDataset(cfg, "r1", windows, cfg.EndMS)

	truth := trueCounts(cfg, windows)
	got := make(map[string]float64, len(d.Series))
	for _, s := range d.Series {
		got[s.Key] = float64(len(s.TimestampsMS))
	}
	if len(got) != len(truth) {
		t.Fatalf("dataset holds %d distinct keys, the draws produced %d", len(got), len(truth))
	}
	for key, want := range truth {
		if got[key] != want {
			t.Errorf("key %q: dataset has %v samples, the draws produced %v", key, got[key], want)
		}
	}
}

func TestCountAndTotalExprShape(t *testing.T) {
	cfg := testConfig("http://unused", 1_700_000_000_000)
	cfg.Workload.InsertsPerWindow = 100
	cfg.SampleIntervalMS = 10
	d := BuildDataset(cfg, "r7", 2, cfg.EndMS)

	got := d.CountExpr([]string{"0", "1", "2"})
	want := `count_over_time(smi_eval_samples{run="r7",shape="w2",key=~"0|1|2"}[2000ms])`
	if got != want {
		t.Errorf("CountExpr =\n  %s\nwant\n  %s", got, want)
	}
	got = d.TotalExpr()
	want = `sum(count_over_time(smi_eval_samples{run="r7",shape="w2"}[2000ms]))`
	if got != want {
		t.Errorf("TotalExpr =\n  %s\nwant\n  %s", got, want)
	}
}

// TestKeyAlternationEscapes guards the one place a key string reaches a regex.
// query.FormatKey renders small integers as plain digits, but it is
// strconv.FormatFloat under the hood and can emit '+', '.' and 'e', all of
// which are regex metacharacters.
func TestKeyAlternationEscapes(t *testing.T) {
	got := keyAlternation([]string{"1.5", "1e+21", "3"})
	if strings.Contains(got, "1.5") {
		t.Errorf("keyAlternation left an unescaped '.' in %q", got)
	}
	re, err := regexp.Compile("^(?:" + got + ")$")
	if err != nil {
		t.Fatalf("keyAlternation produced an invalid regex %q: %v", got, err)
	}
	for _, k := range []string{"1.5", "1e+21", "3"} {
		if !re.MatchString(k) {
			t.Errorf("%q does not match its own alternation %q", k, got)
		}
	}
	if re.MatchString("125") {
		t.Errorf("alternation %q matched %q; '.' was treated as a wildcard", got, "125")
	}
}

func TestSumVector(t *testing.T) {
	data := json.RawMessage(`{"resultType":"vector","result":[
		{"metric":{"key":"0"},"value":[1700000000,"12"]},
		{"metric":{"key":"1"},"value":[1700000000,"30.5"]},
		{"metric":{"key":"2"},"value":[1700000000,"NaN"]}]}`)
	sum, n, err := sumVector(data)
	if err != nil {
		t.Fatalf("sumVector: %v", err)
	}
	if sum != 42.5 {
		t.Errorf("sum = %v, want 42.5 (NaN contributes nothing)", sum)
	}
	if n != 3 {
		t.Errorf("series = %d, want 3", n)
	}

	if _, _, err := sumVector(json.RawMessage(`{"resultType":"matrix","result":[]}`)); err == nil {
		t.Error("sumVector accepted a matrix payload; the harness only ever asks for an instant vector")
	}
}

func TestRunRejectsBadConfig(t *testing.T) {
	base := func() Config { return testConfig("http://unused", 1_700_000_000_000) }
	cases := []struct {
		name string
		edit func(*Config)
	}{
		{"no targets", func(c *Config) { c.Targets = nil }},
		{"no windows", func(c *Config) { c.Windows = nil }},
		{"no keys", func(c *Config) { c.Keys = nil }},
		{"zero reps", func(c *Config) { c.Reps = 0 }},
		{"negative warmup", func(c *Config) { c.Warmup = -1 }},
		{"no metric", func(c *Config) { c.Metric = "" }},
		{"sub-millisecond interval", func(c *Config) { c.SampleIntervalMS = 0 }},
		{"more keys than the domain holds", func(c *Config) { c.Keys = []int{1 << 20} }},
		{"target without a URL", func(c *Config) { c.Targets = []Target{{Name: "x"}} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.edit(&cfg)
			if _, err := Run(context.Background(), cfg); err == nil {
				t.Fatalf("Run accepted %s; want an error", tc.name)
			}
		})
	}
}

// TestIngestBatchesStayWithinTheCap checks the batching that keeps a
// remote_write request a reasonable size; a shape with tens of thousands of
// samples must not arrive as one enormous POST.
func TestIngestBatchesStayWithinTheCap(t *testing.T) {
	var (
		mu     sync.Mutex
		counts []int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compressed, _ := io.ReadAll(r.Body)
		raw, err := snappy.Decode(nil, compressed)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var req prompb.WriteRequest
		if err := req.Unmarshal(raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n := 0
		for _, ts := range req.Timeseries {
			n += len(ts.Samples)
		}
		mu.Lock()
		counts = append(counts, n)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := testConfig(srv.URL, 1_700_000_000_000)
	cfg.WriteBatchSamples = 128
	d := BuildDataset(cfg, "r1", 4, cfg.EndMS)

	if err := newWriter(srv.URL, time.Second).ingest(context.Background(), d, cfg.WriteBatchSamples); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	total := 0
	for i, n := range counts {
		if n > cfg.WriteBatchSamples {
			t.Errorf("request %d carried %d samples, over the %d cap", i, n, cfg.WriteBatchSamples)
		}
		total += n
	}
	if total != d.Samples {
		t.Errorf("backend received %d samples, want %d", total, d.Samples)
	}
	if len(counts) < 2 {
		t.Errorf("expected the ingest to be split across several requests, got %d", len(counts))
	}
}

func TestIngestSurfacesBackendErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "out of bounds", http.StatusBadRequest)
	}))
	defer srv.Close()

	cfg := testConfig(srv.URL, 1_700_000_000_000)
	d := BuildDataset(cfg, "r1", 1, cfg.EndMS)
	err := newWriter(srv.URL, time.Second).ingest(context.Background(), d, cfg.WriteBatchSamples)
	if err == nil {
		t.Fatal("ingest reported success against a backend that rejected every write")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "out of bounds") {
		t.Errorf("error %q does not carry the backend's own rejection", err)
	}
}

func TestDedupSorted(t *testing.T) {
	got := fmt.Sprint(dedupSorted([]int{16, 1, 4, 1, 16}))
	if got != "[1 4 16]" {
		t.Errorf("dedupSorted = %s, want [1 4 16]", got)
	}
}
