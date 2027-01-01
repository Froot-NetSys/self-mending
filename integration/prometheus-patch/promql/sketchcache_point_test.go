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

// Tests for P5, `sum by (G) (F(m{G="v"}[W]))` answered from one key of the
// shared sketch (evalSketchPoint).
package promql_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/prometheus/prometheus/promql/promqltest"
	"github.com/prometheus/prometheus/storage"
	"github.com/prometheus/prometheus/util/teststorage"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

func pointSketchCache(t *testing.T, rollup string) *sketchcache.Cache {
	t.Helper()
	c, err := sketchcache.New(sketchcache.Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKRollup: rollup, TopKGroupBy: map[string][]string{"flow": {"src"}},
	})
	require.NoError(t, err)
	return c
}

type pointSample struct {
	lset labels.Labels
	t    int64
	v    float64
}

// appendPointSamples writes samples to st and to cache; either may be nil.
func appendPointSamples(t *testing.T, st storage.Storage, cache *sketchcache.Cache, samples []pointSample) {
	t.Helper()
	if st != nil {
		a := st.Appender(context.Background())
		for _, s := range samples {
			_, err := a.Append(0, s.lset, s.t, s.v)
			require.NoError(t, err)
		}
		require.NoError(t, a.Commit())
	}
	if cache != nil {
		for _, s := range samples {
			require.NoError(t, cache.InsertOrCreate(s.lset, s.t, s.v))
		}
	}
}

func execPromQL(t *testing.T, engine *promql.Engine, st storage.Queryable, query string, start, end time.Time) parser.Value {
	t.Helper()
	ctx := context.Background()
	var (
		q   promql.Query
		err error
	)
	if start.Equal(end) {
		q, err = engine.NewInstantQuery(ctx, st, nil, query, start)
	} else {
		q, err = engine.NewRangeQuery(ctx, st, nil, query, start, end, time.Second)
	}
	require.NoError(t, err)
	res := q.Exec(ctx)
	require.NoError(t, res.Err)
	return res.Value
}

// TestPointAnsweredFromCache: the TSDB and the cache disagree (src=a sums to
// 6 in the TSDB, 300 in the cache), so 300 coming back proves the query was
// answered from the sketch.
func TestPointAnsweredFromCache(t *testing.T) {
	st := teststorage.New(t)
	cache := pointSketchCache(t, "")
	a := labels.FromStrings("__name__", "flow", "src", "a", "instance", "i1")
	appendPointSamples(t, st, nil, []pointSample{{a, 100, 1}, {a, 200, 2}, {a, 300, 3}})
	appendPointSamples(t, nil, cache, []pointSample{{a, 100, 100}, {a, 200, 200}})

	query := `sum by (src) (sum_over_time(flow{src="a"}[1s]))`
	cached := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	vec := execPromQL(t, cached, st, query, time.UnixMilli(1000), time.UnixMilli(1000)).(promql.Vector)
	require.Len(t, vec, 1)
	require.Equal(t, labels.FromStrings("src", "a"), vec[0].Metric)
	require.Equal(t, 300.0, vec[0].F)

	plain := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(nil))
	vec = execPromQL(t, plain, st, query, time.UnixMilli(1000), time.UnixMilli(1000)).(promql.Vector)
	require.Len(t, vec, 1)
	require.Equal(t, 6.0, vec[0].F)
}

// TestPointMatchesEngine: on data the sketch holds exactly, P5 from the cache
// equals the engine's own answer, instant and range, for both rollups and a
// never-seen key.
func TestPointMatchesEngine(t *testing.T) {
	for _, tc := range []struct {
		rollup, fn string
	}{{"sum_over_time", "sum_over_time"}, {"count_over_time", "count_over_time"}} {
		t.Run(tc.rollup, func(t *testing.T) {
			st := teststorage.New(t)
			cache := pointSketchCache(t, tc.rollup)
			var samples []pointSample
			for _, base := range []int64{0, 1000, 2000} {
				for i, s := range []struct{ src, inst string }{{"a", "i1"}, {"a", "i2"}, {"b", "i1"}, {"c", "i3"}} {
					lset := labels.FromStrings("__name__", "flow", "src", s.src, "instance", s.inst)
					samples = append(samples,
						pointSample{lset, base + 100, float64(i + 1)},
						pointSample{lset, base + 500, float64(10 * (i + 1))})
				}
				// src=e is stamped exactly on window ends, which belong to
				// the window ending there: PromQL's range at t is (t-1s, t].
				e := labels.FromStrings("__name__", "flow", "src", "e", "instance", "i5")
				samples = append(samples, pointSample{e, base + 1000, 7})
				if base == 0 { // src=d only in the first window
					d := labels.FromStrings("__name__", "flow", "src", "d", "instance", "i4")
					samples = append(samples, pointSample{d, base + 300, 7})
				}
			}
			appendPointSamples(t, st, cache, samples)

			cached := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
			plain := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(nil))
			for _, query := range []string{
				`sum by (src) (` + tc.fn + `(flow{src="a"}[1s]))`,
				`sum (` + tc.fn + `(flow{src="b"}[2s]))`,
				`sum by (src) (` + tc.fn + `({__name__="flow", src="c"}[1s]))`,
				`sum by (src) (` + tc.fn + `(flow{src="never"}[1s]))`,
				// Seen only in [0s, 1s): empty wherever the range excludes it.
				`sum by (src) (` + tc.fn + `(flow{src="d"}[1s]))`,
				`sum by (src) (` + tc.fn + `(flow{src="d"}[2s]))`,
				`sum by (src) (` + tc.fn + `(flow{src="e"}[1s]))`,
			} {
				for _, r := range [][2]int64{{1000, 1000}, {3000, 3000}, {2000, 3000}, {1000, 3000}} {
					start, end := time.UnixMilli(r[0]), time.UnixMilli(r[1])
					want := execPromQL(t, plain, st, query, start, end)
					got := execPromQL(t, cached, st, query, start, end)
					require.Equal(t, want.String(), got.String(), "%s over [%d, %d]", query, r[0], r[1])
				}
			}
		})
	}
}

// TestPointDeclinesFallThrough: every shape P5 cannot answer is evaluated by
// the engine. The cache disagrees with the TSDB (src=a sums to 300 and counts
// 2 in the cache, 6 and 3 in the TSDB), so the TSDB's value proves the
// decline.
func TestPointDeclinesFallThrough(t *testing.T) {
	st := teststorage.New(t)
	cache := pointSketchCache(t, "")
	a := labels.FromStrings("__name__", "flow", "src", "a", "instance", "i1")
	other := labels.FromStrings("__name__", "other", "src", "a")
	appendPointSamples(t, st, nil, []pointSample{
		{a, 100, 1}, {a, 200, 2}, {a, 300, 3},
		{other, 100, 1}, {other, 200, 2}, {other, 300, 3},
	})
	appendPointSamples(t, nil, cache, []pointSample{
		{a, 100, 100}, {a, 200, 200}, {other, 100, 100}, {other, 200, 200},
		// A second window, so the offset query below is covered.
		{labels.FromStrings("__name__", "flow", "src", "b"), 1100, 1},
	})

	cached := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
	for _, tc := range []struct {
		why, query string
		at         int64
		want       float64
	}{
		{"no matcher on the key label", `sum(sum_over_time(flow[1s]))`, 1000, 6},
		{"regex matcher on the key label", `sum by (src) (sum_over_time(flow{src=~"a"}[1s]))`, 1000, 6},
		{"extra matcher on a non-key label", `sum by (src) (sum_over_time(flow{src="a", instance="i1"}[1s]))`, 1000, 6},
		{"by label not in the key", `sum by (instance) (sum_over_time(flow{src="a"}[1s]))`, 1000, 6},
		{"without", `sum without (instance) (sum_over_time(flow{src="a"}[1s]))`, 1000, 6},
		{"rollup the sketch does not accumulate", `sum by (src) (count_over_time(flow{src="a"}[1s]))`, 1000, 3},
		{"range not a whole window", `sum by (src) (sum_over_time(flow{src="a"}[1500ms]))`, 1000, 6},
		{"range not covered", `sum by (src) (sum_over_time(flow{src="a"}[2s]))`, 1000, 6},
		// (0.1s, 1.1s] straddles windows 0 and 1, which the cache holds whole.
		{"evaluation time off the window grid", `sum by (src) (sum_over_time(flow{src="a"}[1s]))`, 1100, 5},
		{"offset", `sum by (src) (sum_over_time(flow{src="a"}[1s] offset 1s))`, 2000, 6},
		{"@", `sum by (src) (sum_over_time(flow{src="a"}[1s] @ 1))`, 1000, 6},
		{"metric without a group_by entry", `sum by (src) (sum_over_time(other{src="a"}[1s]))`, 1000, 6},
	} {
		vec := execPromQL(t, cached, st, tc.query, time.UnixMilli(tc.at), time.UnixMilli(tc.at)).(promql.Vector)
		require.Len(t, vec, 1, tc.why)
		require.Equal(t, tc.want, vec[0].F, "%s: %s must be evaluated by the engine", tc.why, tc.query)
	}
}

// TestPointInfoAnnotation: a P5 answer from the cache carries the same info
// annotation as topk, with the one key's envelope (Keys=1); a cms layer
// reports no unseen error; a declined query carries none.
func TestPointInfoAnnotation(t *testing.T) {
	for _, sketch := range []string{sketchcache.SketchSelfMending, sketchcache.SketchCMS} {
		t.Run(sketch, func(t *testing.T) {
			st := teststorage.New(t)
			cache, err := sketchcache.New(sketchcache.Config{
				WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
				TopKSketch: sketch, TopKInitCol: 256,
				TopKGroupBy: map[string][]string{"flow": {"src"}},
			})
			require.NoError(t, err)
			a := labels.FromStrings("__name__", "flow", "src", "a", "instance", "i1")
			b := labels.FromStrings("__name__", "flow", "src", "b", "instance", "i1")
			appendPointSamples(t, st, cache, []pointSample{{a, 100, 100}, {a, 200, 200}, {b, 300, 7}})

			ctx := context.Background()
			eng := promqltest.NewTestEngineWithOpts(t, sketchCacheTestOpts(cache))
			exec := func(query string) *promql.Result {
				q, err := eng.NewInstantQuery(ctx, st, nil, query, time.UnixMilli(1000))
				require.NoError(t, err)
				res := q.Exec(ctx)
				require.NoError(t, res.Err)
				return res
			}

			pq := sketchcache.PointQuery{
				Metric: "flow", Func: "sum_over_time", RangeMS: 1000, Grouping: []string{"src"},
				Matchers: []*labels.Matcher{labels.MustNewMatcher(labels.MatchEqual, "src", "a")},
			}
			groups, stats, ok := cache.Point(pq, 1000)
			require.True(t, ok)
			require.Len(t, groups, 1)
			require.Equal(t, 1, groups[0].Keys)
			require.Equal(t, sketch, stats.Sketch)
			require.Positive(t, stats.Epsilon)
			if sketch == sketchcache.SketchCMS {
				require.Zero(t, stats.Unseen, "a cms layer measures no unseen error")
			}

			res := exec(`sum by (src) (sum_over_time(flow{src="a"}[1s]))`)
			infos := sketchCacheInfos(res.Warnings)
			require.Equal(t, []string{fmt.Sprintf(
				"PromQL info: answered from sketch cache (layer=topk unseen_error=%s epsilon=%s error_envelope=%s late_samples_dropped=%d)",
				fmtG(stats.Unseen), fmtG(stats.Epsilon), fmtG(stats.Envelope(pq.Func, 1)), stats.DroppedLate,
			)}, infos)
			if sketch == sketchcache.SketchCMS {
				require.Contains(t, infos[0], " unseen_error=0 ")
			}

			// Declined (a regex matcher): evaluated by the engine, no info.
			res = exec(`sum by (src) (sum_over_time(flow{src=~"a"}[1s]))`)
			require.Empty(t, sketchCacheInfos(res.Warnings), "an answer not from the cache must not claim to be")
		})
	}
}
