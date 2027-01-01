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

package promql

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/prometheus/prometheus/util/annotations"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// topkRollupFuncs is the set of rollups the shared per-metric sketch can
// accumulate for, and therefore the only inner rollups evalSketchTopK
// answers. A plain count_over_time/sum_over_time outside a topk is never
// answered from the cache; the engine evaluates it exactly.
var topkRollupFuncs = map[string]bool{
	"count_over_time": true,
	"sum_over_time":   true,
}

// evalSketchTopK attempts to answer `topk(K, expr)` directly from the shared
// per-metric sketch cache, bypassing both the inner eval(e.Expr) and
// rangeEvalAgg entirely. This checks the WHOLE
// `topk(K, sum by(l)/without(l) (rollup(m[w])))` (or unaggregated
// `topk(K, rollup(m[w]))`) shape at once instead, including declining a
// pre-grouped `topk by (l) (k, x)`, which is a different, unsupported shape.
//
// The bool is false when the AST doesn't match this shape at all, or the
// cache declines (uncovered, wrong rollup, or the configured key can't
// answer this grouping/matcher set -- see sketchcache.TopKQuery's doc). The
// caller then falls through to the normal path unchanged; nothing here
// mutates evaluator state before that decision, so the fallback is clean.
func evalSketchTopK(ctx context.Context, ev *evaluator, e *parser.AggregateExpr) (Matrix, annotations.Annotations, bool) {
	if e.Op != parser.TOPK || len(e.Grouping) != 0 || e.Without {
		return nil, nil, false
	}
	num, ok := e.Param.(*parser.NumberLiteral)
	if !ok {
		return nil, nil, false
	}
	k := int(num.Val)
	if float64(k) != num.Val || k <= 0 {
		return nil, nil, false
	}

	q := sketchcache.TopKQuery{K: k}
	inner := e.Expr
	if sum, ok := inner.(*parser.AggregateExpr); ok {
		if sum.Op != parser.SUM || sum.Param != nil {
			return nil, nil, false
		}
		q.Agg = true
		q.Grouping = append([]string(nil), sum.Grouping...)
		q.Without = sum.Without
		inner = sum.Expr
	}
	sel, ok := sketchRollupSelector(inner)
	if !ok {
		return nil, nil, false
	}
	q.Func, q.RangeMS, q.Matchers, q.Metric = sel.fn, sel.rangeMS, sel.matchers, sel.metric

	if !ev.sketchCache.TopKCanAnswer(q) {
		return nil, nil, false
	}

	type row struct {
		metric labels.Labels
		points []FPoint
	}
	var (
		order       []string
		rows        = map[string]*row{}
		maxNeg      uint64
		anyFromHeap bool
		// Worst case of the sketch's own error estimate across every step,
		// reported as one info annotation (see sketchCacheInfo).
		maxUnseen, maxEpsilon, maxEnvelope float64
		maxLate                            uint64
	)
	// Known inefficiency, deliberately not addressed here: consecutive steps
	// of a range query very often cover the same underlying tumbling
	// windows (e.g. step=15s against a 5m window), but each iteration below
	// still calls Cache.TopK independently, re-locking the bucket and
	// re-merging those windows from scratch every time -- O(steps*windows)
	// instead of O(windows). Memoizing across steps would need the
	// window-index boundaries Cache.TopK computes internally (sketchcache
	// exposes no such accessor today), so it's left as follow-up work
	// rather than guessed at here.
	for ts, step := ev.startTimestamp, -1; ts <= ev.endTimestamp; ts += ev.interval {
		step++
		// Unlike every other per-step loop in this file, this one can run to
		// completion entirely from cache with no storage read at all -- so
		// without this check, a long range that's fully warm keeps computing
		// past a canceled request or an expired query timeout instead of
		// stopping like the rest of the engine does.
		if err := contextDone(ctx, env); err != nil {
			ev.error(err)
		}
		groups, stats, ok, err := ev.sketchCache.TopK(q, ts)
		if err != nil || !ok {
			return nil, nil, false // decline: caller falls through to the normal path
		}
		// Running max across steps: report the worst case seen anywhere in the
		// range, not just whichever step happened to run last.
		if stats.Negatives > maxNeg {
			maxNeg = stats.Negatives
		}
		anyFromHeap = anyFromHeap || stats.FromHeap
		maxUnseen = max(maxUnseen, stats.Unseen)
		maxEpsilon = max(maxEpsilon, stats.Epsilon)
		maxLate = max(maxLate, stats.DroppedLate)
		for _, g := range groups {
			// A group sums g.Keys per-key estimates, each overshooting by up
			// to Epsilon x L1.
			maxEnvelope = max(maxEnvelope, stats.Envelope(q.Func, g.Keys))
			sig := g.Labels.String()
			r := rows[sig]
			if r == nil {
				r = &row{metric: g.Labels}
				rows[sig] = r
				order = append(order, sig)
			}
			r.points = append(r.points, FPoint{T: ts, F: g.Value})
		}
	}
	// Deterministic series order: output order otherwise depends on Go's randomised map
	// iteration.
	sort.Strings(order)
	mat := make(Matrix, 0, len(order))
	for _, sig := range order {
		r := rows[sig]
		mat = append(mat, Series{Metric: r.metric, Floats: r.points, DropName: q.Agg})
	}

	var ws annotations.Annotations
	ws.Add(sketchCacheInfo("topk", maxUnseen, maxEpsilon, maxEnvelope,
		" late_samples_dropped="+strconv.FormatUint(maxLate, 10)))
	if maxNeg > 0 {
		// topk_negative_samples warning: Count-Min's one-sided error bound
		// (and, for a heap-backed bucket, its monotonic-admission argument) both assume
		// non-negative inserted mass. Negative samples void that, so a true
		// heavy hitter may be missing from this answer entirely rather than
		// merely ranked low, with nothing else in the response to say so.
		ws.Add(fmt.Errorf("PromQL warning: topk(...) answered from the sketch cache saw %d negative sample(s); estimates are no longer guaranteed upper bounds and heavy hitters may be missing or misordered", maxNeg))
		if anyFromHeap {
			ws.Add(fmt.Errorf("PromQL warning: topk(...)'s sketch-cache candidates came from a bounded heavy-hitters heap; negative samples void its admission argument, so a true heavy hitter may have been evicted and is missing entirely"))
		}
	}
	return mat, ws, true
}

// sketchCacheInfo is the info annotation (it lands in the response's infos)
// a query answered from the sketch cache carries: the sketch's own error
// estimate, worst case over every answered step and series, so a caller can
// read it without ground truth. layer is the sketch layer that answered
// ("topk" or "topk_over_time"; a point sum reads the topk layer's sketch);
// unseen is the measured unseen error (0 for a cms layer), epsilon the
// theoretical relative error factor, and envelope the absolute overshoot
// bound of a returned value (for topk, TopKStats.Envelope of the widest
// returned group; for a point sum, of its one key; for topk_over_time,
// TopKOverTimeStats.Envelope). extra
// carries layer-specific fields, each with a leading space.
//
// The format is fixed for parsing:
//
//	PromQL info: answered from sketch cache (layer=topk unseen_error=<g> epsilon=<g> error_envelope=<g> late_samples_dropped=<n>)
func sketchCacheInfo(layer string, unseen, epsilon, envelope float64, extra string) error {
	g := func(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }
	return fmt.Errorf("%w: answered from sketch cache (layer=%s unseen_error=%s epsilon=%s error_envelope=%s%s)",
		annotations.PromQLInfo, layer, g(unseen), g(epsilon), g(envelope), extra)
}

// sketchRollup is the `F(m{matchers}[W])` an answer from the shared sketch reads.
type sketchRollup struct {
	fn       string
	rangeMS  int64
	matchers []*labels.Matcher
	metric   string
}

// sketchRollupSelector matches expr against `F(m{matchers}[W])` for a rollup F
// the shared sketch accumulates, with no offset/@/anchored/smoothed modifier.
func sketchRollupSelector(expr parser.Expr) (sketchRollup, bool) {
	call, ok := expr.(*parser.Call)
	if !ok || len(call.Args) != 1 {
		return sketchRollup{}, false
	}
	ms, ok := call.Args[0].(*parser.MatrixSelector)
	if !ok {
		return sketchRollup{}, false
	}
	selVS, ok := ms.VectorSelector.(*parser.VectorSelector)
	if !ok {
		return sketchRollup{}, false
	}
	// offset/@/anchored/smoothed all retarget or reshape which samples a step
	// reads, none of which this cache's plain mint/maxt math models.
	if selVS.OriginalOffset != 0 || selVS.Offset != 0 || selVS.Timestamp != nil || selVS.StartOrEnd != 0 || selVS.Anchored || selVS.Smoothed {
		return sketchRollup{}, false
	}
	// Only the two rollups the shared sketch can actually accumulate for are
	// eligible. Without this, e.g. topk(5, sum by(job)(rate(m[5m]))) would set
	// q.Func="rate", which hhMetricFor would read as sum_over_time.
	if !topkRollupFuncs[call.Func.Name] {
		return sketchRollup{}, false
	}
	metric := matcherValue(selVS.LabelMatchers, labels.MetricName)
	if metric == "" {
		metric = selVS.Name
	}
	return sketchRollup{
		fn:       call.Func.Name,
		rangeMS:  ms.Range.Milliseconds(),
		matchers: selVS.LabelMatchers,
		metric:   metric,
	}, true
}

// evalSketchPoint attempts to answer `sum by (G) (F(m{G1="v1",...}[W]))`
// whose equality matchers pin one key of the metric's shared sketch (P5; see
// sketchcache.PointQuery for the rule), per step, from that key's Count-Min
// estimate. A step whose key the sketch never inserted has no sample, like
// the engine's own answer.
//
// The bool is false when the AST doesn't match this shape or the cache
// declines at any step; the caller then evaluates the query unchanged.
func evalSketchPoint(ctx context.Context, ev *evaluator, e *parser.AggregateExpr) (Matrix, annotations.Annotations, bool) {
	if e.Op != parser.SUM || e.Without || e.Param != nil {
		return nil, nil, false
	}
	sel, ok := sketchRollupSelector(e.Expr)
	if !ok {
		return nil, nil, false
	}
	q := sketchcache.PointQuery{
		Metric: sel.metric, Func: sel.fn, RangeMS: sel.rangeMS, Matchers: sel.matchers,
		Grouping: append([]string(nil), e.Grouping...),
	}
	if !ev.sketchCache.PointCanAnswer(q) {
		return nil, nil, false
	}
	var (
		series *Series
		maxNeg uint64
		// Worst case of the sketch's own error estimate across every step,
		// reported as one info annotation (see sketchCacheInfo).
		maxUnseen, maxEpsilon, maxEnvelope float64
		maxLate                            uint64
	)
	for ts := ev.startTimestamp; ts <= ev.endTimestamp; ts += ev.interval {
		if err := contextDone(ctx, env); err != nil {
			ev.error(err)
		}
		groups, stats, ok := ev.sketchCache.Point(q, ts)
		if !ok {
			return nil, nil, false
		}
		maxNeg = max(maxNeg, stats.Negatives)
		maxUnseen = max(maxUnseen, stats.Unseen)
		maxEpsilon = max(maxEpsilon, stats.Epsilon)
		maxLate = max(maxLate, stats.DroppedLate)
		if len(groups) == 0 {
			continue
		}
		// The one group is one key's estimate (Keys=1), overshooting by up
		// to Epsilon x L1.
		maxEnvelope = max(maxEnvelope, stats.Envelope(q.Func, groups[0].Keys))
		if series == nil {
			series = &Series{Metric: groups[0].Labels, DropName: true}
		}
		series.Floats = append(series.Floats, FPoint{T: ts, F: groups[0].Value})
	}
	mat := Matrix{}
	if series != nil {
		mat = append(mat, *series)
	}
	var ws annotations.Annotations
	ws.Add(sketchCacheInfo("topk", maxUnseen, maxEpsilon, maxEnvelope,
		" late_samples_dropped="+strconv.FormatUint(maxLate, 10)))
	if maxNeg > 0 {
		ws.Add(fmt.Errorf("PromQL warning: sum(...) answered from the sketch cache saw %d negative sample(s); the estimate is no longer guaranteed to be an upper bound", maxNeg))
	}
	return mat, ws, true
}

// matcherValue returns the equality-matched value of the named label, or ""
// if none matches -- e.g. extracting a metric name from a selector's
// matchers when parser.VectorSelector.Name is itself empty (a
// `{__name__="m"}` selector rather than a bare `m` one).
func matcherValue(ms []*labels.Matcher, name string) string {
	for _, m := range ms {
		if m.Name == name && m.Type == labels.MatchEqual {
			return m.Value
		}
	}
	return ""
}

// topKOverTimeCacheEligible reports whether a topk_over_time selector can be
// answered from the cache (see evalAggregationOverTime in engine.go): offset and @
// both retarget which samples a step reads, which the cache's plain
// mint/maxt math doesn't model. Anchored/Smoothed need no check here --
// evalAggregationOverTime already rejects them unconditionally before its
// per-series loop even starts.
func topKOverTimeCacheEligible(selVS *parser.VectorSelector, offsetMillis int64) bool {
	return offsetMillis == 0 && selVS.Timestamp == nil
}

// sketchTopKOverTime answers one (series, step) topk_over_time(k, m[W]) from
// the sketch cache, in the same output shape funcTopKOverTime produces
// (value/rank-labeled samples, most frequent first, value formatted via
// strconv.FormatFloat(v, 'g', -1, 64) -- see sketchcache.Cache.TopKOverTime's
// doc on why this must match), so a caller can splice it into
// evalAggregationOverTime's existing per-step accumulation transparently.
//
// The bool is false when the cache declines -- an invalid k (left to the
// normal path, which already produces the correct
// annotations.NewInvalidTopKParamWarning; duplicating that validation here
// would only risk the two disagreeing), TopKOverTimeCanAnswer's own
// heap-capacity/single-window rule, or the range isn't covered. The caller
// then falls through to the normal per-step read for this step. The stats
// are the sketch's own error estimate for this answer.
func sketchTopKOverTime(cache *sketchcache.Cache, vectorVals []Vector, metric labels.Labels, mint, maxt int64, enh *EvalNodeHelper) (Vector, sketchcache.TopKOverTimeStats, bool) {
	if len(vectorVals) == 0 || len(vectorVals[0]) == 0 {
		return nil, sketchcache.TopKOverTimeStats{}, false
	}
	kArg := vectorVals[0][0].F
	if math.IsNaN(kArg) || kArg != math.Trunc(kArg) || kArg < 1 {
		return nil, sketchcache.TopKOverTimeStats{}, false
	}
	k := int(kArg)
	if !cache.TopKOverTimeCanAnswer(k, maxt-mint+1) {
		return nil, sketchcache.TopKOverTimeStats{}, false
	}
	rows, stats, ok := cache.TopKOverTime(metric, k, mint, maxt)
	if !ok {
		return nil, sketchcache.TopKOverTimeStats{}, false
	}
	out := enh.Out[:0]
	for i, vc := range rows {
		enh.resetBuilder(metric)
		enh.lb.Set("value", strconv.FormatFloat(vc.Value, 'g', -1, 64))
		enh.lb.Set("rank", strconv.Itoa(i+1))
		out = append(out, Sample{Metric: enh.lb.Labels(), F: vc.Count})
	}
	return out, stats, true
}

// evalSketchThreshold attempts to answer the threshold heavy-hitter query
// (P6) `sum by (G) (F(m[W])) > theta` from the shared per-metric sketch's
// threshold-admitted candidate sets (sketchcache.Cache.AboveThreshold):
// theta a number literal, `>` without bool, the grouping the metric's whole
// key. The bool is false when the AST doesn't match or the cache declines
// (including a theta below N x the admission threshold, where the sets are
// not complete); the caller then evaluates the expression normally.
func evalSketchThreshold(ctx context.Context, ev *evaluator, e *parser.BinaryExpr) (Matrix, annotations.Annotations, bool) {
	if e.Op != parser.GTR || e.ReturnBool {
		return nil, nil, false
	}
	num, ok := e.RHS.(*parser.NumberLiteral)
	if !ok {
		return nil, nil, false
	}
	sum, ok := e.LHS.(*parser.AggregateExpr)
	if !ok || sum.Op != parser.SUM || sum.Param != nil || sum.Without {
		return nil, nil, false
	}
	sel, ok := sketchRollupSelector(sum.Expr)
	if !ok {
		return nil, nil, false
	}
	theta := num.Val
	q := sketchcache.TopKQuery{Agg: true, Grouping: append([]string(nil), sum.Grouping...),
		Func: sel.fn, RangeMS: sel.rangeMS, Matchers: sel.matchers, Metric: sel.metric}
	if !ev.sketchCache.ThresholdCanAnswer(q, theta) {
		return nil, nil, false
	}
	type row struct {
		metric labels.Labels
		points []FPoint
	}
	var (
		order                              []string
		rows                               = map[string]*row{}
		maxNeg, maxLate                    uint64
		maxUnseen, maxEpsilon, maxEnvelope float64
	)
	for ts := ev.startTimestamp; ts <= ev.endTimestamp; ts += ev.interval {
		if err := contextDone(ctx, env); err != nil {
			ev.error(err)
		}
		groups, stats, ok, err := ev.sketchCache.AboveThreshold(q, theta, ts)
		if err != nil || !ok {
			return nil, nil, false
		}
		maxNeg = max(maxNeg, stats.Negatives)
		maxLate = max(maxLate, stats.DroppedLate)
		maxUnseen = max(maxUnseen, stats.Unseen)
		maxEpsilon = max(maxEpsilon, stats.Epsilon)
		for _, g := range groups {
			maxEnvelope = max(maxEnvelope, stats.Envelope(q.Func, g.Keys))
			sig := g.Labels.String()
			r := rows[sig]
			if r == nil {
				r = &row{metric: g.Labels}
				rows[sig] = r
				order = append(order, sig)
			}
			r.points = append(r.points, FPoint{T: ts, F: g.Value})
		}
	}
	sort.Strings(order)
	mat := make(Matrix, 0, len(order))
	for _, sig := range order {
		r := rows[sig]
		mat = append(mat, Series{Metric: r.metric, Floats: r.points, DropName: true})
	}
	var ws annotations.Annotations
	ws.Add(sketchCacheInfo("threshold", maxUnseen, maxEpsilon, maxEnvelope,
		" late_samples_dropped="+strconv.FormatUint(maxLate, 10)))
	if maxNeg > 0 {
		ws.Add(fmt.Errorf("PromQL warning: a threshold query answered from the sketch cache saw %d negative sample(s); estimates are no longer upper bounds, so a key above the threshold may be missing", maxNeg))
	}
	return mat, ws, true
}
