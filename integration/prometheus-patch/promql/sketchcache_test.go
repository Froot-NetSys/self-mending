// Copyright The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Tests for the in-engine self-mending sketch cache (sketchcache.go,
// and the per-series hook in eval()'s *parser.Call handling).
//
// The central proof technique below is deliberate: rather than only checking
// that a cache-backed engine returns the *correct* answer (which a no-op
// hook would also do, since it would just always fall through to the real
// TSDB), every test seeds the cache with a value that DISAGREES with what is
// in the TSDB, then asserts the cache-backed engine returns the cache's
// value and a cache-less engine returns the TSDB's value. Agreement alone
// cannot distinguish "the hook fired and both answers happen to be exact"
// from "the hook never fired at all."
package promql_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/promqltest"
	"github.com/prometheus/prometheus/storage"
	"github.com/prometheus/prometheus/util/annotations"
	"github.com/prometheus/prometheus/util/teststorage"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// sketchCacheTestOpts are promqltest.NewTestEngine's own defaults (see
// promql/promqltest/test.go), plus SketchCache -- kept identical to that
// baseline so a passing test here demonstrates the sketch-cache hook itself,
// not some other engine-config difference.
func sketchCacheTestOpts(cache *sketchcache.Cache) promql.EngineOpts {
	return promql.EngineOpts{
		MaxSamples:               promqltest.DefaultMaxSamplesPerQuery,
		Timeout:                  100 * time.Second,
		NoStepSubqueryIntervalFn: func(int64) int64 { return 60_000 },
		EnableAtModifier:         true,
		EnableNegativeOffset:     true,
		EnableDelayedNameRemoval: true,
		UseStartTimestamps:       true,
		SketchCache:              cache,
	}
}

func newSketchCache(t *testing.T, windowMS int64) *sketchcache.Cache {
	t.Helper()
	c, err := sketchcache.New(sketchcache.Config{WindowMS: windowMS, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0})
	require.NoError(t, err)
	return c
}

// newGroupKeyedSketchCache keys metric's shared topk sketch by groupBy, the
// same shape TestTopKGroupKeyedIsOneProbePerGroup exercises directly against
// sketchcache.Cache in sketchcache/topk_test.go.
func newGroupKeyedSketchCache(t *testing.T, windowMS int64, metric string, groupBy []string) *sketchcache.Cache {
	t.Helper()
	c, err := sketchcache.New(sketchcache.Config{
		WindowMS: windowMS, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKGroupBy: map[string][]string{metric: groupBy},
	})
	require.NoError(t, err)
	return c
}

// sketchCacheInfos returns the infos a query result carries that report an
// answer from the sketch cache.
func sketchCacheInfos(ws annotations.Annotations) []string {
	_, infos := ws.AsStrings("", 0, 0)
	var out []string
	for _, s := range infos {
		if strings.HasPrefix(s, "PromQL info: answered from sketch cache") {
			out = append(out, s)
		}
	}
	return out
}

func fmtG(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

// TestPlainRollupsNotAnsweredFromCache: a plain count_over_time /
// sum_over_time outside a topk is never answered from the cache. The TSDB and
// the cache deliberately disagree (9 samples summing to 45 vs. 3 samples
// summing to 300), so the TSDB's answer coming back proves the engine
// evaluated the query itself.
func TestPlainRollupsNotAnsweredFromCache(t *testing.T) {
	st := teststorage.New(t)
	cache := newSketchCache(t, 1000)

	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	a := st.Appender(context.Background())
	for i := int64(1); i <= 9; i++ {
		_, err := a.Append(0, lset, i*100, float64(i))
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	for i := int64(1); i <= 3; i++ {
		require.NoError(t, cache.InsertOrCreate(lset, i*100, 100))
	}

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	for query, want := range map[string]float64{
		`count_over_time(reqs{job="api"}[1s])`: 9,
		`sum_over_time(reqs{job="api"}[1s])`:   45,
	} {
		q, err := engine.NewInstantQuery(ctx, st, nil, query, time.UnixMilli(1000))
		require.NoError(t, err)
		res := q.Exec(ctx)
		require.NoError(t, res.Err)
		vec, err := res.Vector()
		require.NoError(t, err)
		require.Len(t, vec, 1)
		require.Equal(t, want, vec[0].F, "%s must be evaluated from the TSDB, not the cache", query)
	}
}

// TestTopKFullBypassAnsweredFromCache is the disagreement proof for M4's
// *full* bypass (evalSketchTopK): the ranked groups themselves -- which paths make the top 2,
// and in what order -- differ between the TSDB and the cache, so a correct
// ranking coming back proves the whole topk(...) shape was answered from the
// cache's shared sketch, never touching the TSDB's per-series data at all.
func TestTopKFullBypassAnsweredFromCache(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "http_requests_total", []string{"path"})

	// Real TSDB: /api is heaviest (300), then /login (100), then /health (2).
	seed := func(a storage.Appender, path string, v float64) {
		lset := labels.FromStrings("__name__", "http_requests_total", "path", path)
		_, err := a.Append(0, lset, 100, v)
		require.NoError(t, err)
	}
	a := st.Appender(context.Background())
	seed(a, "/api", 300)
	seed(a, "/login", 100)
	seed(a, "/health", 2)
	require.NoError(t, a.Commit())

	// Cache disagrees: /health is heaviest here, /api lightest -- the ranking
	// flips entirely, so a correct answer can only have come from one source.
	ins := func(path string, v float64) {
		lset := labels.FromStrings("__name__", "http_requests_total", "path", path)
		require.NoError(t, cache.InsertOrCreate(lset, 100, v))
	}
	ins("/api", 1)
	ins("/login", 50)
	ins("/health", 900)

	ctx := context.Background()
	const query = `topk(2, sum by (path) (sum_over_time(http_requests_total[1s])))`
	evalAt := time.UnixMilli(1000)

	cacheEngine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := cacheEngine.NewInstantQuery(ctx, st, nil, query, evalAt)
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 2)
	require.Equal(t, "/health", vec[0].Metric.Get("path"), "a cache-backed engine must rank by the cache's data (health=900 first)")
	require.Equal(t, 900.0, vec[0].F)
	require.Equal(t, "/login", vec[1].Metric.Get("path"))
	require.Equal(t, 50.0, vec[1].F)

	// The answer carries exactly one info with the sketch's own error
	// estimate, matching what sketchcache reports for the same query.
	_, stats, ok, err := cache.TopK(sketchcache.TopKQuery{
		Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000,
		K: 2, Agg: true, Grouping: []string{"path"},
	}, evalAt.UnixMilli())
	require.NoError(t, err)
	require.True(t, ok)
	require.Positive(t, stats.Epsilon)
	require.Positive(t, stats.L1("sum_over_time"))
	require.Equal(t, []string{fmt.Sprintf(
		"PromQL info: answered from sketch cache (layer=topk unseen_error=%s epsilon=%s error_envelope=%s late_samples_dropped=%d)",
		fmtG(stats.Unseen), fmtG(stats.Epsilon), fmtG(stats.Epsilon*stats.L1("sum_over_time")), stats.DroppedLate,
	)}, sketchCacheInfos(res.Warnings))

	noCacheEngine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(nil))
	q2, err := noCacheEngine.NewInstantQuery(ctx, st, nil, query, evalAt)
	require.NoError(t, err)
	res2 := q2.Exec(ctx)
	require.NoError(t, res2.Err)
	vec2, err := res2.Vector()
	require.NoError(t, err)
	require.Len(t, vec2, 2)
	require.Equal(t, "/api", vec2[0].Metric.Get("path"), "an engine with no cache must rank by the TSDB's data (api=300 first)")
	require.Equal(t, 300.0, vec2[0].F)
	require.Equal(t, "/login", vec2[1].Metric.Get("path"))
	require.Equal(t, 100.0, vec2[1].F)
	require.Empty(t, sketchCacheInfos(res2.Warnings), "an answer not from the cache must not claim to be")
}

// TestTopKOffWindowGridFallsThrough: the sketch holds whole tumbling windows,
// so an evaluation timestamp off the window grid, whose range (t-1s, t]
// straddles two windows, must fall through to the TSDB, while one on the grid
// is answered from the cache. The cache and the TSDB disagree, so the answer
// shows which one served it.
func TestTopKOffWindowGridFallsThrough(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"path"})

	a := st.Appender(context.Background())
	for _, s := range []struct {
		path string
		t    int64
		v    float64
	}{{"/tsdb", 600, 10}, {"/tsdb", 1200, 10}, {"/sketch", 600, 1}, {"/sketch", 1200, 1}} {
		_, err := a.Append(0, labels.FromStrings("__name__", "reqs", "path", s.path), s.t, s.v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	for _, ts := range []int64{600, 1200} {
		require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/sketch"), ts, 100))
		require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/tsdb"), ts, 1))
	}

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	top := func(evalMS int64) promql.Sample {
		q, err := engine.NewInstantQuery(ctx, st, nil, `topk(1, sum by (path) (sum_over_time(reqs[1s])))`, time.UnixMilli(evalMS))
		require.NoError(t, err)
		res := q.Exec(ctx)
		require.NoError(t, res.Err)
		vec, err := res.Vector()
		require.NoError(t, err)
		require.Len(t, vec, 1)
		return vec[0]
	}
	off := top(1500) // (0.5s, 1.5s]: half of window 0, half of window 1
	require.Equal(t, "/tsdb", off.Metric.Get("path"), "off the grid, the TSDB must answer")
	require.Equal(t, 20.0, off.F)
	on := top(2000) // (1s, 2s]: exactly window 1
	require.Equal(t, "/sketch", on.Metric.Get("path"), "on the grid, the cache must answer")
	require.Equal(t, 100.0, on.F)
}

// TestTopKWindowEndsAtEvalTime: PromQL's range at t is (t-1s, t], so a
// sample stamped exactly t counts and one at t-1s does not. The cache holds
// the same samples as the TSDB and must give the engine's answer: a=1 at
// 0.5s and b=5 at 1s make b the top-1 at 1s.
func TestTopKWindowEndsAtEvalTime(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"path"})
	a := st.Appender(context.Background())
	for _, s := range []struct {
		path string
		t    int64
		v    float64
	}{{"/zero", 0, 100}, {"/a", 500, 1}, {"/b", 1000, 5}, {"/c", 1100, 1}} {
		lset := labels.FromStrings("__name__", "reqs", "path", s.path)
		_, err := a.Append(0, lset, s.t, s.v)
		require.NoError(t, err)
		require.NoError(t, cache.InsertOrCreate(lset, s.t, s.v))
	}
	require.NoError(t, a.Commit())

	ctx := context.Background()
	const query = `topk(1, sum by (path) (sum_over_time(reqs[1s])))`
	for _, opts := range []promql.EngineOpts{sketchCacheTestOpts(cache), sketchCacheTestOpts(nil)} {
		q, err := promqltest.NewTestEngineWithOpts(t, opts).NewInstantQuery(ctx, st, nil, query, time.UnixMilli(1000))
		require.NoError(t, err)
		res := q.Exec(ctx)
		require.NoError(t, res.Err)
		vec, err := res.Vector()
		require.NoError(t, err)
		require.Len(t, vec, 1)
		require.Equal(t, "/b", vec[0].Metric.Get("path"), "cache=%v", opts.SketchCache != nil)
		require.Equal(t, 5.0, vec[0].F)
	}
	groups, _, ok, err := cache.TopK(sketchcache.TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000,
		K: 1, Agg: true, Grouping: []string{"path"}}, 1000)
	require.NoError(t, err)
	require.True(t, ok, "the cache must answer an on-grid range")
	require.Equal(t, "/b", groups[0].Labels.Get("path"))
}

// TestTopKFullBypassRangeQuery exercises evalSketchTopK's per-step loop: the
// leader flips between two tumbling windows, so a correct two-series result
// (one point each, since each pod only leads one step) proves every step
// answered from the cache.
func TestTopKFullBypassRangeQuery(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"pod"})

	// Real TSDB is irrelevant here (the whole query must come from the
	// cache), but still seeded so an uncovered-range bug can't accidentally
	// "pass" by falling through and coincidentally agreeing.
	a := st.Appender(context.Background())
	for _, s := range []struct {
		pod string
		t   int64
		v   float64
	}{{"a", 100, 1}, {"b", 100, 1}, {"a", 1100, 1}, {"b", 1100, 1}} {
		lset := labels.FromStrings("__name__", "reqs", "pod", s.pod)
		_, err := a.Append(0, lset, s.t, s.v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())

	// window 0: a=100,b=1 ; window 1: a=1,b=100 -- the leader flips.
	require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "a"), 100, 100))
	require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "b"), 100, 1))
	require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "a"), 1100, 1))
	require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "pod", "b"), 1100, 100))

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewRangeQuery(ctx, st, nil, `topk(1, sum by (pod) (sum_over_time(reqs[1s])))`,
		time.UnixMilli(1000), time.UnixMilli(2000), time.Second)
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	mat, err := res.Matrix()
	require.NoError(t, err)
	require.Len(t, mat, 2, "two series: the leader flips, so each pod leads exactly one step")
	for _, s := range mat {
		require.Len(t, s.Floats, 1, "pod %s: each only leads one step", s.Metric.Get("pod"))
		require.Equal(t, 100.0, s.Floats[0].F)
	}
}

// TestTopKPreGroupedDeclines: `topk by (l) (k, x)` is a different,
// unsupported shape (pre-grouped topk: an independent top-k ranking per
// distinct value of l). evalSketchTopK must
// decline it (via its len(e.Grouping) != 0 check) and fall through to the
// normal path.
//
// What only the real per-job grouping produces -- and a wrongly-fired flat
// global top-1 bypass cannot -- is the right *cardinality*: two output
// series, one per job, not one.
func TestTopKPreGroupedDeclines(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"path"})

	a := st.Appender(context.Background())
	seed := func(path, job string, v float64) {
		lset := labels.FromStrings("__name__", "reqs", "path", path, "job", job)
		_, err := a.Append(0, lset, 100, v)
		require.NoError(t, err)
	}
	seed("/a", "x", 10) // job=x top-1: /a=10
	seed("/b", "x", 5)
	seed("/c", "y", 20) // job=y top-1: /c=20
	seed("/d", "y", 1)
	require.NoError(t, a.Commit())

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewInstantQuery(ctx, st, nil,
		`topk by (job) (1, sum by (path, job) (sum_over_time(reqs[1s])))`, time.UnixMilli(1000))
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 2, "one winner per job (a wrongly-fired flat bypass would return only the single global winner)")
	byJob := map[string]float64{}
	for _, s := range vec {
		byJob[s.Metric.Get("job")] = s.F
	}
	require.Equal(t, 10.0, byJob["x"])
	require.Equal(t, 20.0, byJob["y"])
}

// TestTopKUngroupableKeyDeclines: the cache is keyed by `path` only, but the
// query needs `instance` -- TopKCanAnswer must decline, falling through to
// the real TSDB's own `by (instance)` grouping.
//
// Two series share one instance but have different paths: only a
// correct by-instance grouping sums them into one row; a wrongly-fired
// path-keyed bypass would either be rejected by TopKCanAnswer already (the
// property under test) or, if that check were buggy, surface two path-keyed
// rows instead of one instance-keyed one -- a structural, not value,
// difference.
func TestTopKUngroupableKeyDeclines(t *testing.T) {
	st := teststorage.New(t)
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"path"})

	a := st.Appender(context.Background())
	seed := func(path, instance string, v float64) {
		lset := labels.FromStrings("__name__", "reqs", "path", path, "instance", instance)
		_, err := a.Append(0, lset, 100, v)
		require.NoError(t, err)
	}
	seed("/a", "i1", 3)
	seed("/b", "i1", 4) // same instance, different path: by(instance) must sum these to 7
	require.NoError(t, a.Commit())

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewInstantQuery(ctx, st, nil,
		`topk(1, sum by (instance) (sum_over_time(reqs[1s])))`, time.UnixMilli(1000))
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 1, "one row grouped by instance, not two path-keyed rows")
	require.Equal(t, "i1", vec[0].Metric.Get("instance"))
	require.False(t, vec[0].Metric.Has("path"), "the output must be grouped by instance, not leaked path-keyed rows")
	require.Equal(t, 7.0, vec[0].F, "the real TSDB grouping must sum both paths under instance i1")
	require.Empty(t, sketchCacheInfos(res.Warnings), "a declined query must carry no sketch-cache info")
}

// newHeavyHittersSketchCache keys the per-series sketch's heavy-hitters heap
// with the given capacity, for topk_over_time's sketch (approximate) path.
func newHeavyHittersSketchCache(t *testing.T, windowMS int64, cap int) *sketchcache.Cache {
	t.Helper()
	c, err := sketchcache.New(sketchcache.Config{
		WindowMS: windowMS, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKOverTimeHeavyHitters: cap,
	})
	require.NoError(t, err)
	return c
}

// TestTopKOverTimeSketchCacheAnsweredFromCache is M4.5's disagreement proof
// for the native topk_over_time patch's cache hook (sketchTopKOverTime in
// sketchcache.go): the TSDB's mode is 7 (five occurrences); the cache is
// primed with a completely different value distribution whose mode is 2, so
// a cache-backed engine returning {value="2", rank="1"}=6 proves the hook
// answered from the cache, not the TSDB.
func TestTopKOverTimeSketchCacheAnsweredFromCache(t *testing.T) {
	st := teststorage.New(t)
	cache := newHeavyHittersSketchCache(t, 1000, 8)

	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	a := st.Appender(context.Background())
	for i, v := range []float64{7, 7, 7, 7, 7, 3, 3, 3, 1, 1, 9} { // TSDB mode: 7 (x5)
		_, err := a.Append(0, lset, int64(i)*10+1, v) // distinct timestamps: a real TSDB rejects/collapses duplicates
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	for i, v := range []float64{2, 2, 2, 2, 2, 2} { // cache mode: 2 (x6)
		require.NoError(t, cache.InsertOrCreate(lset, int64(i)*10+1, v))
	}

	ctx := context.Background()
	const query = `topk_over_time(1, reqs{job="api"}[1s])`
	evalAt := time.UnixMilli(1000)

	cacheEngine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := cacheEngine.NewInstantQuery(ctx, st, nil, query, evalAt)
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 1)
	require.Equal(t, "2", vec[0].Metric.Get("value"), "a cache-backed engine must answer from the cache (mode 2), not the TSDB (mode 7)")
	require.Equal(t, "1", vec[0].Metric.Get("rank"))
	require.Equal(t, 6.0, vec[0].F)

	_, stats, ok := cache.TopKOverTime(lset, 1, evalAt.UnixMilli()-1000, evalAt.UnixMilli()-1)
	require.True(t, ok)
	require.Positive(t, stats.Epsilon)
	require.Positive(t, stats.Envelope)
	require.Equal(t, []string{fmt.Sprintf(
		"PromQL info: answered from sketch cache (layer=topk_over_time unseen_error=%s epsilon=%s error_envelope=%s)",
		fmtG(stats.Unseen), fmtG(stats.Epsilon), fmtG(stats.Envelope),
	)}, sketchCacheInfos(res.Warnings))

	noCacheEngine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(nil))
	q2, err := noCacheEngine.NewInstantQuery(ctx, st, nil, query, evalAt)
	require.NoError(t, err)
	res2 := q2.Exec(ctx)
	require.NoError(t, res2.Err)
	vec2, err := res2.Vector()
	require.NoError(t, err)
	require.Len(t, vec2, 1)
	require.Equal(t, "7", vec2[0].Metric.Get("value"), "an engine with no cache must answer from the TSDB (mode 7)")
	require.Equal(t, 5.0, vec2[0].F)
}

// TestTopKOverTimeSketchCacheRangeQuery exercises the per-step loop across
// two tumbling windows: the mode differs between windows in both the TSDB
// and the (disagreeing) cache, so correct per-step values prove every step
// answered from the cache.
func TestTopKOverTimeSketchCacheRangeQuery(t *testing.T) {
	st := teststorage.New(t)
	cache := newHeavyHittersSketchCache(t, 1000, 8)

	lset := labels.FromStrings("__name__", "reqs")
	a := st.Appender(context.Background())
	for _, s := range []struct {
		t int64
		v float64
	}{{100, 1}, {200, 1}, {1100, 9}, {1200, 9}} { // TSDB: window0 mode=1, window1 mode=9
		_, err := a.Append(0, lset, s.t, s.v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	// Cache disagrees: window0 mode=2, window1 mode=8.
	require.NoError(t, cache.InsertOrCreate(lset, 100, 2))
	require.NoError(t, cache.InsertOrCreate(lset, 200, 2))
	require.NoError(t, cache.InsertOrCreate(lset, 1100, 8))
	require.NoError(t, cache.InsertOrCreate(lset, 1200, 8))

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewRangeQuery(ctx, st, nil, `topk_over_time(1, reqs[1s])`,
		time.UnixMilli(1000), time.UnixMilli(2000), time.Second)
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	mat, err := res.Matrix()
	require.NoError(t, err)
	require.Len(t, mat, 2, "value flips between steps, so two distinct {value=...} output series")
	byValue := map[string][]float64{}
	for _, s := range mat {
		v := s.Metric.Get("value")
		for _, p := range s.Floats {
			byValue[v] = append(byValue[v], p.F)
		}
	}
	require.Equal(t, []float64{2}, byValue["2"], "step t=1000 must answer from the cache (value=2), not the TSDB (value=1)")
	require.Equal(t, []float64{2}, byValue["8"], "step t=2000 must answer from the cache (value=8), not the TSDB (value=9)")
}

// TestTopKOverTimeSketchCacheUncoveredFallsThrough: a cache that has never
// seen this series must decline and fall through to the normal TSDB read.
func TestTopKOverTimeSketchCacheUncoveredFallsThrough(t *testing.T) {
	st := teststorage.New(t)
	cache := newHeavyHittersSketchCache(t, 1000, 8)

	lset := labels.FromStrings("__name__", "reqs")
	a := st.Appender(context.Background())
	for i, v := range []float64{7, 7, 7, 3} {
		_, err := a.Append(0, lset, int64(i)*10+1, v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	// Deliberately nothing inserted into cache.

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewInstantQuery(ctx, st, nil, `topk_over_time(1, reqs[1s])`, time.UnixMilli(1000))
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 1)
	require.Equal(t, "7", vec[0].Metric.Get("value"), "an uncovered series must fall through to the real TSDB mode (7)")
	require.Equal(t, 3.0, vec[0].F)
	require.Empty(t, sketchCacheInfos(res.Warnings), "a query that fell through must carry no sketch-cache info")
}

// TestTopKOverTimeSketchCacheLayerOffEvaluatesNatively: a cache built without
// the per-series layer (TopKOverTimeHeavyHitters == 0) never answers
// topk_over_time, so the engine's own exact evaluation runs -- proven via
// samples inserted into the cache that must never surface.
func TestTopKOverTimeSketchCacheLayerOffEvaluatesNatively(t *testing.T) {
	st := teststorage.New(t)
	cache := newSketchCache(t, 1000)

	lset := labels.FromStrings("__name__", "reqs")
	a := st.Appender(context.Background())
	for i, v := range []float64{7, 7, 7, 3} { // TSDB mode: 7 (x3)
		_, err := a.Append(0, lset, int64(i)*10+1, v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	for i, v := range []float64{2, 2, 2, 2, 2} { // would be mode 2 if the cache answered
		require.NoError(t, cache.InsertOrCreate(lset, int64(i)*10+1, v))
	}

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := engine.NewInstantQuery(ctx, st, nil, `topk_over_time(1, reqs[1s])`, time.UnixMilli(1000))
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 1)
	require.Equal(t, "7", vec[0].Metric.Get("value"), "without the per-series layer the engine must answer natively (mode 7)")
	require.Equal(t, 3.0, vec[0].F)
}

// TestTopKOverTimeSketchCacheDeclinesLargeK: k exceeds the per-series heap's
// capacity, so TopKOverTimeCanAnswer must decline for this query even
// though the series is otherwise covered -- proven via a poisoned cache
// entry that must never surface.
func TestTopKOverTimeSketchCacheDeclinesLargeK(t *testing.T) {
	st := teststorage.New(t)
	cache := newHeavyHittersSketchCache(t, 1000, 2) // heap capacity 2

	lset := labels.FromStrings("__name__", "reqs")
	a := st.Appender(context.Background())
	for i, v := range []float64{1, 2, 3} { // 3 distinct values, real TSDB has an answer for k=3
		_, err := a.Append(0, lset, int64(i)*10+1, v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	for i, v := range []float64{9, 9, 9} { // poisoned: must never surface
		require.NoError(t, cache.InsertOrCreate(lset, int64(i)*10+1, v))
	}

	ctx := context.Background()
	engine := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	// k=3 > heap capacity 2: TopKOverTimeCanAnswer must decline.
	q, err := engine.NewInstantQuery(ctx, st, nil, `topk_over_time(3, reqs[1s])`, time.UnixMilli(1000))
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	vec, err := res.Vector()
	require.NoError(t, err)
	require.Len(t, vec, 3, "must read the real TSDB (3 distinct values), never the poisoned cache")
	for _, s := range vec {
		require.NotEqual(t, "9", s.Metric.Get("value"), "the poisoned cache value must never surface")
	}
}

// TestTopKInfoEnvelopeCoversSummedSeries: on a series-keyed bucket a group
// sums one estimate per series, each overshooting by up to Epsilon x L1, so
// the reported envelope must be the group's (Keys x Epsilon x L1), not one
// series'.
func TestTopKInfoEnvelopeCoversSummedSeries(t *testing.T) {
	st := teststorage.New(t)
	cache := newSketchCache(t, 1000)
	for _, path := range []string{"/api", "/health"} {
		for _, inst := range []string{"a", "b"} {
			lset := labels.FromStrings("__name__", "http_requests_total", "path", path, "instance", inst)
			require.NoError(t, cache.InsertOrCreate(lset, 100, 10))
		}
	}

	ctx := context.Background()
	evalAt := time.UnixMilli(1000)
	eng := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	q, err := eng.NewInstantQuery(ctx, st, nil, `topk(1, sum by (path) (sum_over_time(http_requests_total[1s])))`, evalAt)
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)

	tq := sketchcache.TopKQuery{Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}
	groups, stats, ok, err := cache.TopK(tq, evalAt.UnixMilli())
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, groups, 1)
	require.Equal(t, 2, groups[0].Keys, "each path sums two series")
	require.Equal(t, []string{fmt.Sprintf(
		"PromQL info: answered from sketch cache (layer=topk unseen_error=%s epsilon=%s error_envelope=%s late_samples_dropped=%d)",
		fmtG(stats.Unseen), fmtG(stats.Epsilon), fmtG(stats.Envelope(tq.Func, 2)), stats.DroppedLate,
	)}, sketchCacheInfos(res.Warnings))
}

// TestThresholdAnsweredFromCache: `sum by (path) (sum_over_time(m[1s])) >
// theta` (P6) is answered from the threshold candidate sets when theta is
// at least the admission threshold per window, and falls through to the
// engine below it.
func TestThresholdAnsweredFromCache(t *testing.T) {
	st := teststorage.New(t)
	cache, err := sketchcache.New(sketchcache.Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TopKInitCol: 128, TopKSketch: sketchcache.SketchCMS,
		TopKGroupBy:   map[string][]string{"http_requests_total": {"path"}},
		TopKThreshold: 100,
	})
	require.NoError(t, err)
	a := st.Appender(context.Background())
	for path, v := range map[string]float64{"/api": 300, "/login": 50} {
		_, err := a.Append(0, labels.FromStrings("__name__", "http_requests_total", "path", path), 100, v)
		require.NoError(t, err)
	}
	require.NoError(t, a.Commit())
	// The cache disagrees with the TSDB, so the source of an answer is
	// visible: /health is the only key above 100 in the cache.
	for path, v := range map[string]float64{"/api": 1, "/login": 50, "/health": 900} {
		require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "http_requests_total", "path", path), 100, v))
	}
	ctx := context.Background()
	eng := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	run := func(query string) (promql.Vector, []string) {
		q, err := eng.NewInstantQuery(ctx, st, nil, query, time.UnixMilli(1000))
		require.NoError(t, err)
		res := q.Exec(ctx)
		require.NoError(t, res.Err)
		vec, err := res.Vector()
		require.NoError(t, err)
		return vec, sketchCacheInfos(res.Warnings)
	}
	vec, infos := run(`sum by (path) (sum_over_time(http_requests_total[1s])) > 100`)
	require.Len(t, vec, 1)
	require.Equal(t, "/health", vec[0].Metric.Get("path"))
	require.Equal(t, 900.0, vec[0].F)
	require.Len(t, infos, 1)
	require.Contains(t, infos[0], "layer=threshold")

	// theta below the admission threshold: the sets are not complete, so
	// the engine answers from the TSDB (/api = 300 and /login = 50 > 40).
	vec, infos = run(`sum by (path) (sum_over_time(http_requests_total[1s])) > 40`)
	require.Len(t, vec, 2)
	require.Empty(t, infos)
}
