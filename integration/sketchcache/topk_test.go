package sketchcache

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func newTopKCache(t *testing.T) *Cache {
	t.Helper()
	c, err := New(Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func newGroupKeyedCache(t *testing.T, groupBy map[string][]string) *Cache {
	t.Helper()
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKGroupBy: groupBy,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func newHeapCache(t *testing.T, cap int) *Cache {
	t.Helper()
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKGroupBy:      map[string][]string{"reqs": {"path"}},
		TopKHeavyHitters: cap,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// widest returns the largest Keys count across groups -- the m factor in the
// error envelope.
func widest(groups []TopKGroup) int {
	w := 0
	for _, g := range groups {
		if g.Keys > w {
			w = g.Keys
		}
	}
	return w
}

// TestTopKSumOverTimeRanksGroups is the headline query:
// topk(2, sum by (path) (sum_over_time(http_requests_total[1s]))).
func TestTopKSumOverTimeRanksGroups(t *testing.T) {
	c := newTopKCache(t)
	ingest := func(path, inst string, vals ...float64) {
		lset := labels.FromStrings("__name__", "http_requests_total", "path", path, "instance", inst)
		for i, v := range vals {
			if err := c.InsertOrCreate(lset, int64(i*10)+1, v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}
	ingest("/api", "a", 100, 100) // /api  -> 400
	ingest("/api", "b", 100, 100)
	ingest("/health", "a", 1, 1) // /health -> 4
	ingest("/health", "b", 1, 1)
	ingest("/login", "a", 50, 50) // /login -> 100

	q := TopKQuery{Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("cache should support topk over sum_over_time")
	}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups (k=2), got %d: %+v", len(groups), groups)
	}
	if groups[0].Labels.Get("path") != "/api" || groups[0].Value != 400 {
		t.Errorf("rank 1 = %+v, want /api = 400", groups[0])
	}
	if groups[1].Labels.Get("path") != "/login" || groups[1].Value != 100 {
		t.Errorf("rank 2 = %+v, want /login = 100", groups[1])
	}
	if groups[0].Labels.Has("instance") {
		t.Errorf("group labels should only carry `path`, got %v", groups[0].Labels)
	}
	if groups[0].Labels.Has(labels.MetricName) {
		t.Errorf("aggregation must drop __name__, got %v", groups[0].Labels)
	}
}

// TestTopKCountOverTime exercises the count estimator of the same shared
// sketch: one insertion per sample, so the CMS count region is the
// per-series sample count.
func TestTopKCountOverTime(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0, TopKRollup: "count_over_time"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ingestN := func(service string, n int) {
		lset := labels.FromStrings("__name__", "log_errors_total", "service", service)
		for i := 0; i < n; i++ {
			if err := c.InsertOrCreate(lset, int64(i)+1, 1); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}
	ingestN("auth", 50)
	ingestN("billing", 30)
	ingestN("cache", 5)

	q := TopKQuery{Metric: "log_errors_total", Func: "count_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"service"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %+v", groups)
	}
	if groups[0].Labels.Get("service") != "auth" || groups[0].Value != 50 {
		t.Errorf("rank 1 = %+v, want auth = 50", groups[0])
	}
	if groups[1].Labels.Get("service") != "billing" || groups[1].Value != 30 {
		t.Errorf("rank 2 = %+v, want billing = 30", groups[1])
	}
}

// TestTopKMultiWindowMerge spans three tumbling windows, so the query merges
// the bucket's per-window sketches (sm.Merge) before probing.
func TestTopKMultiWindowMerge(t *testing.T) {
	c := newTopKCache(t) // window 1000ms
	hot := labels.FromStrings("__name__", "reqs", "pod", "hot")
	cold := labels.FromStrings("__name__", "reqs", "pod", "cold")
	for w := int64(0); w < 3; w++ {
		if err := c.InsertOrCreate(hot, w*1000+100, 10); err != nil {
			t.Fatalf("insert: %v", err)
		}
		if err := c.InsertOrCreate(cold, w*1000+100, 1); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 3000, K: 1, Agg: true, Grouping: []string{"pod"}}
	groups, _, ok, err := c.TopK(q, 3000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Labels.Get("pod") != "hot" || groups[0].Value != 30 {
		t.Fatalf("merged topk = %+v, want hot = 30", groups)
	}
}

// TestTopKSharedSketchMatchesGroundTruth is the accuracy contract: many
// series share one sketch, so estimates may overshoot -- but never
// undershoot (all values are non-negative), and never by more than the
// reported envelope.
func TestTopKSharedSketchMatchesGroundTruth(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 4, Row: 4, InitCol: 64, TargetError: 1,
		TopKInitCol: 128, TopKMinCol: 128, TopKMaxCol: 128, // pin the width
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const nSeries = 300
	truth := map[string]float64{}
	for i := 0; i < nSeries; i++ {
		pod := fmt.Sprintf("pod-%03d", i)
		lset := labels.FromStrings("__name__", "cpu", "pod", pod)
		v := float64(1 + i%7)
		if i < 5 {
			v = float64(1000 - i) // the true heavy hitters
		}
		if err := c.InsertOrCreate(lset, int64(i%900)+1, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
		truth[pod] += v
	}

	q := TopKQuery{Metric: "cpu", Func: "sum_over_time", RangeMS: 1000, K: 5, Agg: true, Grouping: []string{"pod"}}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 5 {
		t.Fatalf("expected 5 rows, got %d", len(groups))
	}

	envelope := stats.Envelope(q.Func, widest(groups))
	if envelope <= 0 {
		t.Fatalf("expected a positive error envelope, got %v", envelope)
	}

	for _, g := range groups {
		pod := g.Labels.Get("pod")
		want := truth[pod]
		if g.Value < want {
			t.Errorf("pod %s: estimate %v < truth %v (Count-Min must not undershoot)", pod, g.Value, want)
		}
		if g.Value > want+envelope {
			t.Errorf("pod %s: estimate %v exceeds truth %v + envelope %v", pod, g.Value, want, envelope)
		}
	}
	got := make([]string, 0, 5)
	for _, g := range groups {
		got = append(got, g.Labels.Get("pod"))
	}
	sort.Strings(got)
	want := []string{"pod-000", "pod-001", "pod-002", "pod-003", "pod-004"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("top-5 = %v, want %v (heavy hitters must survive collisions)", got, want)
		}
	}
}

// TestTopKBucketL1CoversUnselectedSeries pins the honest part of the
// envelope: the L1 mass that collides into a probed cell is the *whole
// metric's* mass, not just the mass of the series the query selected.
func TestTopKBucketL1CoversUnselectedSeries(t *testing.T) {
	c := newTopKCache(t)
	sel := labels.FromStrings("__name__", "reqs", "job", "api")
	other := labels.FromStrings("__name__", "reqs", "job", "batch")
	if err := c.InsertOrCreate(sel, 100, 10); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := c.InsertOrCreate(other, 100, 990); err != nil {
		t.Fatalf("insert: %v", err)
	}
	m, err := labels.NewMatcher(labels.MatchEqual, "job", "api")
	if err != nil {
		t.Fatalf("matcher: %v", err)
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"job"}, Matchers: []*labels.Matcher{m}}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Labels.Get("job") != "api" {
		t.Fatalf("groups = %+v, want the single selected group", groups)
	}
	if stats.L1(q.Func) != 1000 {
		t.Errorf("bucket L1 = %v, want 1000 (10 selected + 990 unselected)", stats.L1(q.Func))
	}
}

// TestTopKNoAggregationKeepsSeriesLabels covers `topk(k, <rollup>)`: no sum
// shell, so each series is its own group and keeps its full label set
// including __name__.
func TestTopKNoAggregationKeepsSeriesLabels(t *testing.T) {
	c := newTopKCache(t)
	for i, inst := range []string{"a", "b", "c"} {
		lset := labels.FromStrings("__name__", "bytes", "instance", inst)
		if err := c.InsertOrCreate(lset, int64(i)+1, float64(10*(i+1))); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	q := TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: false}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("cache should support an unaggregated topk")
	}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 rows, got %+v", groups)
	}
	if groups[0].Labels.Get("instance") != "c" || groups[0].Value != 30 {
		t.Errorf("rank 1 = %+v, want instance=c value=30", groups[0])
	}
	if groups[0].Labels.Get(labels.MetricName) != "bytes" {
		t.Errorf("an unaggregated topk keeps __name__, got %v", groups[0].Labels)
	}
}

// TestTopKSumWithoutClause: `without (instance)` drops instance and __name__.
func TestTopKSumWithoutClause(t *testing.T) {
	c := newTopKCache(t)
	for _, inst := range []string{"a", "b"} {
		lset := labels.FromStrings("__name__", "reqs", "region", "eu", "instance", inst)
		if err := c.InsertOrCreate(lset, 100, 5); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Without: true, Grouping: []string{"instance"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Value != 10 {
		t.Fatalf("groups = %+v, want a single group summing both instances to 10", groups)
	}
	l := groups[0].Labels
	if l.Get("region") != "eu" {
		t.Errorf("region label should survive `without (instance)`, got %v", l)
	}
	if l.Has("instance") {
		t.Errorf("instance should be dropped, got %v", l)
	}
	if l.Has(labels.MetricName) {
		t.Errorf("__name__ should be dropped by aggregation, got %v", l)
	}
}

func TestTopKDeclinesWithoutMetricName(t *testing.T) {
	c := newTopKCache(t)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "job", "api"), 100, 1)
	// No metric name -> no bucket to read from.
	q := TopKQuery{Metric: "", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"job"}}
	if c.TopKCanAnswer(q) {
		t.Errorf("expected decline: topk needs a metric name to pick a shared sketch")
	}
}

func TestTopKDeclinesWhenUncovered(t *testing.T) {
	c := newTopKCache(t)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "a"), 100, 1)
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"pod"}}
	if _, _, ok, _ := c.TopK(q, 100000); ok {
		t.Errorf("expected the cache to decline an uncovered range")
	}
}

func TestTopKDeclinesWhenDisabled(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1, TopKDisabled: true, TopKOverTimeHeavyHitters: 8})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "a"), 100, 1)
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"pod"}}
	if c.TopKCanAnswer(q) {
		t.Errorf("expected decline when the shared sketches are disabled")
	}
	if c.TopKConfigured() {
		t.Errorf("TopKConfigured should be false when disabled")
	}
	// The per-series tier still works.
	if !c.LookUp(labels.FromStrings("__name__", "reqs", "pod", "a"), 0, 999) {
		t.Errorf("disabling topk must not disable the per-series tier")
	}
}

// TestTopKLateSampleDropped: the shared sketch must apply the same late-drop
// rule as the per-series sketch, or the two disagree about a window's
// contents.
func TestTopKLateSampleDropped(t *testing.T) {
	c := newTopKCache(t)
	lset := labels.FromStrings("__name__", "reqs", "pod", "a")
	c.InsertOrCreate(lset, 100, 10)  // window 0
	c.InsertOrCreate(lset, 1100, 7)  // advances to window 1, closing window 0
	c.InsertOrCreate(lset, 200, 999) // late: must be dropped
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"pod"}}
	groups, _, ok, err := c.TopK(q, 1000) // window 0
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Value != 10 {
		t.Errorf("groups = %+v, want value 10 (late sample dropped)", groups)
	}
}

// TestTopKEnvelopeMatchesEpsilonTimesL1 pins the arithmetic behind the
// reported envelope: m * eps * ||a||_1 for the widest group's m series.
func TestTopKEnvelopeMatchesEpsilonTimesL1(t *testing.T) {
	c := newTopKCache(t)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "job", "api", "instance", "a"), 100, 10)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "job", "api", "instance", "b"), 100, 20)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "job", "cron", "instance", "c"), 100, 5)

	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"job"}}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	m := widest(groups)
	if m != 2 {
		t.Fatalf("widest = %d, want 2 (job=api folds 2 series)", m)
	}
	want := float64(m) * stats.Epsilon * stats.L1(q.Func)
	if got := stats.Envelope(q.Func, m); math.Abs(got-want) > 1e-9 {
		t.Errorf("Envelope = %v, want %v", got, want)
	}
}

// TestTopKGroupKeyedIsOneProbePerGroup: keying by the query's `by` label
// folds every group into a single sketch probe (m=1).
func TestTopKGroupKeyedIsOneProbePerGroup(t *testing.T) {
	c := newGroupKeyedCache(t, map[string][]string{"http_requests_total": {"path"}})
	ingest := func(path, inst string, v float64) {
		lset := labels.FromStrings("__name__", "http_requests_total", "path", path, "instance", inst)
		if err := c.InsertOrCreate(lset, 100, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	ingest("/api", "a", 100) // /api -> 200 across two instances, ONE key
	ingest("/api", "b", 100)
	ingest("/health", "a", 1)
	ingest("/health", "b", 1) // /health -> 2

	q := TopKQuery{Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("a `by (path)` query must be answerable from a path-keyed sketch")
	}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 || groups[0].Labels.Get("path") != "/api" || groups[0].Value != 200 {
		t.Fatalf("groups = %+v, want /api = 200 first", groups)
	}
	if groups[1].Value != 2 {
		t.Errorf("/health = %v, want 2", groups[1].Value)
	}
	if m := widest(groups); m != 1 {
		t.Errorf("widest group = %d keys, want 1 (two instances share one path key)", m)
	}
	names, _ := c.TopKGroupKey("http_requests_total")
	if len(names) != 1 || names[0] != "path" {
		t.Errorf("TopKGroupKey = %v, want [path]", names)
	}
	env := stats.Envelope(q.Func, 1)
	if want := 1 * stats.Epsilon * stats.L1(q.Func); math.Abs(env-want) > 1e-9 {
		t.Errorf("error_envelope = %v, want eps*L1 = %v (m=1)", env, want)
	}
}

// TestTopKGroupKeyedHalvesTheEnvelope contrasts the two keyings on identical
// data.
func TestTopKGroupKeyedHalvesTheEnvelope(t *testing.T) {
	feed := func(c *Cache) {
		for _, path := range []string{"/api", "/health"} {
			for _, inst := range []string{"a", "b"} {
				lset := labels.FromStrings("__name__", "http_requests_total", "path", path, "instance", inst)
				if err := c.InsertOrCreate(lset, 100, 10); err != nil {
					t.Fatalf("insert: %v", err)
				}
			}
		}
	}
	envelopeOf := func(c *Cache) float64 {
		q := TopKQuery{Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}
		groups, stats, ok, err := c.TopK(q, 1000)
		if err != nil || !ok {
			t.Fatalf("TopK ok=%v err=%v", ok, err)
		}
		return stats.Envelope(q.Func, widest(groups))
	}

	seriesKeyed := newTopKCache(t)
	feed(seriesKeyed)
	groupKeyed := newGroupKeyedCache(t, map[string][]string{"http_requests_total": {"path"}})
	feed(groupKeyed)

	sk, gk := envelopeOf(seriesKeyed), envelopeOf(groupKeyed)
	if math.Abs(sk-2*gk) > 1e-9 {
		t.Errorf("series-keyed envelope %v should be 2x the group-keyed one %v", sk, gk)
	}
}

// TestTopKGroupKeyedFiltersOnKeyLabels: a matcher on a key label is
// evaluated from the key registry, so it still works.
func TestTopKGroupKeyedFiltersOnKeyLabels(t *testing.T) {
	c := newGroupKeyedCache(t, map[string][]string{"reqs": {"path", "job"}})
	ingest := func(path, job string, v float64) {
		if err := c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", path, "job", job), 100, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	ingest("/a", "api", 10)
	ingest("/b", "api", 5)
	ingest("/a", "cron", 999) // filtered out by the matcher

	m, _ := labels.NewMatcher(labels.MatchEqual, "job", "api")
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}, Matchers: []*labels.Matcher{m}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("matcher label `job` is in the key, so this must be answerable")
	}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 || groups[0].Labels.Get("path") != "/a" || groups[0].Value != 10 {
		t.Fatalf("groups = %+v, want /a=10 then /b=5 (cron excluded)", groups)
	}
	if groups[1].Value != 5 {
		t.Errorf("/b = %v, want 5", groups[1].Value)
	}
}

// TestTopKGroupKeyedDeclinesWhatTheKeyCannotAnswer: anything needing a label
// the key dropped must fall back rather than answer from an incomplete
// sketch.
func TestTopKGroupKeyedDeclinesWhatTheKeyCannotAnswer(t *testing.T) {
	c := newGroupKeyedCache(t, map[string][]string{"reqs": {"path"}})
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a", "instance", "i-1"), 100, 1)
	instanceMatcher, _ := labels.NewMatcher(labels.MatchEqual, "instance", "i-1")

	cases := []struct {
		q   TopKQuery
		why string
	}{
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"instance"}}, "`by` label not in the key"},
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Without: true, Grouping: []string{"path"}}, "`without` needs the full label set"},
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: false}, "unaggregated topk needs the full label set"},
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}, Matchers: []*labels.Matcher{instanceMatcher}}, "matcher label not in the key"},
	}
	for _, c2 := range cases {
		if c.TopKCanAnswer(c2.q) {
			t.Errorf("expected decline for %+v: %s", c2.q, c2.why)
		}
	}
	// The grouping it was configured for still works.
	if !c.TopKCanAnswer(TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}) {
		t.Errorf("the configured grouping must remain answerable")
	}
	// An unconfigured metric keeps the flexible series-identity key.
	c.InsertOrCreate(labels.FromStrings("__name__", "other", "instance", "i-1"), 100, 1)
	if !c.TopKCanAnswer(TopKQuery{Metric: "other", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"instance"}}) {
		t.Errorf("an unconfigured metric must keep serving arbitrary groupings")
	}
}

// TestTopKGroupKeyedMissingLabelFoldsTogether mirrors Prometheus: series
// without the group label aggregate into one group with no labels.
func TestTopKGroupKeyedMissingLabelFoldsTogether(t *testing.T) {
	c := newGroupKeyedCache(t, map[string][]string{"reqs": {"path"}})
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a"), 100, 5)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "instance", "x"), 100, 3) // no path
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "instance", "y"), 100, 4) // no path

	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %+v", groups)
	}
	if groups[0].Labels.Len() != 0 || groups[0].Value != 7 {
		t.Errorf("rank 1 = %+v, want the empty-label group at 7", groups[0])
	}
	if groups[1].Labels.Get("path") != "/a" || groups[1].Value != 5 {
		t.Errorf("rank 2 = %+v, want /a = 5", groups[1])
	}
}

func TestTopKGroupByValidation(t *testing.T) {
	if _, err := New(Config{WindowMS: 1000, TopKGroupBy: map[string][]string{"m": {}}}); err == nil {
		t.Errorf("an empty label list must be rejected")
	}
	if _, err := New(Config{WindowMS: 1000, TopKGroupBy: map[string][]string{"m": {labels.MetricName}}}); err == nil {
		t.Errorf("a key of only __name__ collapses to one group and must be rejected")
	}
	if _, err := New(Config{WindowMS: 1000, TopKGroupBy: map[string][]string{"m": {""}}}); err == nil {
		t.Errorf("an empty label name must be rejected")
	}
	c, err := New(Config{WindowMS: 1000, TopKGroupBy: map[string][]string{"m": {"b", "a", "b"}}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	names, ok := c.TopKGroupKey("m")
	if !ok || len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Errorf("grouping = %v, want [a b] sorted and deduped", names)
	}
}

// TestTopKHeapRanksByMassNotCount: every path has the same sample count and
// wildly different mass, so a count-ranked heap would tie -- proving the
// heap really ranks by the configured accumulator (sum), not insertion count.
func TestTopKHeapRanksByMassNotCount(t *testing.T) {
	c := newHeapCache(t, 8)
	for i := 0; i < 3; i++ {
		c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a"), int64(i*10+1), 100)
		c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/b"), int64(i*10+2), 200)
		c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/c"), int64(i*10+3), 900)
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 3, Agg: true, Grouping: []string{"path"}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("a `by (path)` query on a path-keyed heap bucket must be answerable")
	}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	want := []struct {
		path string
		v    float64
	}{{"/c", 2700}, {"/b", 600}, {"/a", 300}}
	if len(groups) != 3 {
		t.Fatalf("expected 3 rows, got %+v", groups)
	}
	for i, w := range want {
		if groups[i].Labels.Get("path") != w.path || groups[i].Value != w.v {
			t.Errorf("rank %d = %+v, want %s = %v", i+1, groups[i], w.path, w.v)
		}
	}
	if !stats.FromHeap || stats.Metric != hhSum {
		t.Errorf("candidate source: FromHeap=%v Metric=%v, want heap(sum)", stats.FromHeap, stats.Metric)
	}
}

// TestTopKHeapEvictsLightKeys: the heap is bounded, so light keys are
// dropped and never appear as candidates -- while every heavy hitter
// survives.
func TestTopKHeapEvictsLightKeys(t *testing.T) {
	const cap = 3
	c := newHeapCache(t, cap)
	for i := 0; i < 20; i++ {
		lset := labels.FromStrings("__name__", "reqs", "path", fmt.Sprintf("p%02d", i))
		if err := c.InsertOrCreate(lset, int64(i)+1, float64(i+1)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 3, Agg: true, Grouping: []string{"path"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != cap {
		t.Fatalf("expected %d rows, got %+v", cap, groups)
	}
	for i, want := range []string{"p19", "p18", "p17"} {
		if groups[i].Labels.Get("path") != want {
			t.Fatalf("rank %d = %q, want %q (heavy hitters must survive eviction)", i+1, groups[i].Labels.Get("path"), want)
		}
	}
}

// TestTopKHeapDeclinesUnsoundShapes: a bounded heap can only answer the
// query that ranks exactly its keys.
func TestTopKHeapDeclinesUnsoundShapes(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKGroupBy:      map[string][]string{"reqs": {"job", "path"}},
		TopKHeavyHitters: 4,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a", "job", "api"), 100, 1)
	apiMatcher, _ := labels.NewMatcher(labels.MatchEqual, "job", "api")

	cases := []struct {
		q   TopKQuery
		why string
	}{
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}, "coarser `by` than the key would fold keys"},
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"job", "path"}, Matchers: []*labels.Matcher{apiMatcher}}, "a matcher filters after the heap already evicted"},
		{TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 5, Agg: true, Grouping: []string{"job", "path"}}, "k exceeds the heap capacity"},
	}
	for _, c2 := range cases {
		if c.TopKCanAnswer(c2.q) {
			t.Errorf("expected decline for %+v: %s", c2.q, c2.why)
		}
	}
	if !c.TopKCanAnswer(TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 4, Agg: true, Grouping: []string{"job", "path"}}) {
		t.Errorf("`by (job, path)` with k == cap must be answerable")
	}
	if !c.TopKCanAnswer(TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path", "job"}}) {
		t.Errorf("`by (path, job)` must be answerable regardless of order")
	}
}

// TestTopKHeapNotUsedForSeriesIdentityKey: without a group_by entry the key
// is the whole series, so a query must fold keys into groups -- which a
// bounded heap cannot survive. Such buckets keep the registry even when
// heavy_hitters is set.
func TestTopKHeapNotUsedForSeriesIdentityKey(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKHeavyHitters: 4, // no group_by at all
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a", "instance", "i1"), 100, 3)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a", "instance", "i2"), 100, 4)

	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("a series-identity bucket must still answer arbitrary groupings")
	}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Value != 7 {
		t.Fatalf("groups = %+v, want /a = 7 (both instances folded)", groups)
	}
	if stats.FromHeap {
		t.Errorf("expected the registry, not the heap (unsound under folding)")
	}
}

// TestTopKNegativeSamplesTracked: negative values void Count-Min's one-sided
// error and the heap's monotonic-admission argument. The stats must report
// them so a caller can warn.
func TestTopKNegativeSamplesTracked(t *testing.T) {
	c := newHeapCache(t, 8)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a"), 100, 10)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/b"), 200, -5)

	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}}
	_, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if stats.Negatives != 1 {
		t.Errorf("Negatives = %d, want 1", stats.Negatives)
	}
	if stats.Metric.monotone(stats.Negatives) {
		t.Errorf("a sum-ranked heap must not be monotone once negatives appear")
	}
}

// TestTopKHeapDeclinesMultiWindowRange / TestTopKRegistryHandlesMultiWindowRange
// are the regression pair for the same class of bug fixed for topk_over_time:
// a heap-tracked bucket's per-window admission cutoff means a key that never
// ranks in any *single* window's top HeavyHitters is never a candidate
// anywhere, even when its sum across a wider range is the true overall
// heaviest. A registry-backed bucket has no such cutoff.
func TestTopKHeapDeclinesMultiWindowRange(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 256, TargetError: 1.0,
		TopKGroupBy:      map[string][]string{"reqs": {"path"}},
		TopKHeavyHitters: 3,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ing := func(w int64, path string, v float64) {
		if err := c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", path), w*1000+1, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	windows := [][3]string{
		{"s0", "s1", "s2"}, {"s3", "s1", "s2"}, {"s3", "s0", "s2"}, {"s3", "s0", "s1"},
	}
	truth := map[string]float64{}
	for w, spikes := range windows {
		ing(int64(w), spikes[0], 1000)
		ing(int64(w), spikes[1], 900)
		ing(int64(w), spikes[2], 800)
		ing(int64(w), "steady", 790) // rank 4 every window: never admitted
		truth[spikes[0]] += 1000
		truth[spikes[1]] += 900
		truth[spikes[2]] += 800
		truth["steady"] += 790
	}
	if truth["steady"] <= truth["s3"] {
		t.Fatalf("test setup is wrong: steady=%v must exceed s3=%v", truth["steady"], truth["s3"])
	}

	single := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 3, Agg: true, Grouping: []string{"path"}}
	if !c.TopKCanAnswer(single) {
		t.Errorf("a single-window range must remain answerable from the heap")
	}
	multi := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 4000, K: 3, Agg: true, Grouping: []string{"path"}}
	if c.TopKCanAnswer(multi) {
		t.Fatalf("a heap-tracked bucket must decline a range spanning more than one window")
	}
}

// TestTopKConcurrentIngestAndQuery guards the bucket locking. A topk query
// reads a live sketch in place (single-window ranges are not cloned), while
// ingest may be inserting into it and the retention ring may be freeing an
// evicted window. Run under -race.
func TestTopKConcurrentIngestAndQuery(t *testing.T) {
	c, err := New(Config{WindowMS: 100, Retain: 2, Row: 4, InitCol: 64, TargetError: 1, TopKInitCol: 128})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	q := TopKQuery{Metric: "cpu", Func: "sum_over_time", RangeMS: 100, K: 3, Agg: true, Grouping: []string{"pod"}}

	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 3000; i++ {
				lset := labels.FromStrings("__name__", "cpu", "pod", fmt.Sprintf("p%d", i%50))
				_ = c.InsertOrCreate(lset, int64(i), float64(i%13))
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				_, _, _, _ = c.TopK(q, int64(i%3000))
			}
		}()
	}
	wg.Wait()
}

func TestTopKRegistryHandlesMultiWindowRange(t *testing.T) {
	c := newTopKCache(t) // series-identity key: no TopKGroupBy, so no heap
	ing := func(w int64, pod string, v float64) {
		lset := labels.FromStrings("__name__", "reqs", "pod", pod)
		if err := c.InsertOrCreate(lset, w*1000+1, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	for w := int64(0); w < 4; w++ {
		ing(w, "steady", 790)
	}
	ing(0, "s3", 1000)

	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 4000, K: 1, Agg: true, Grouping: []string{"pod"}}
	if !c.TopKCanAnswer(q) {
		t.Fatalf("a registry-backed bucket must answer a multi-window range")
	}
	groups, _, ok, err := c.TopK(q, 4000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 1 || groups[0].Labels.Get("pod") != "steady" || groups[0].Value != 4*790 {
		t.Errorf("groups = %+v, want steady = %v", groups, 4*790)
	}
}
