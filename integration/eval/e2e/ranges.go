package e2e

import (
	"container/heap"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// Query ranges. The sketch's tumbling window stays CalibrationConfig.Window
// (1m); a query over range W reads the W/Window newest closed windows, which
// the cache merges (sketchcache.Cache.TopK). A boundary t is evaluated for W
// only when (t-W, t] lies wholly after the start of the trace's first whole
// window: before that the cache holds fewer than W/Window whole windows, so
// such (t, W) pairs are skipped, not answered over a shorter range.

// ParseRanges parses a comma-separated list of query ranges, each a positive
// whole number of windows, in ascending order without duplicates. An empty
// list is nil.
func ParseRanges(list string, window time.Duration) ([]time.Duration, error) {
	var out []time.Duration
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("bad query range %q: %w", s, err)
		}
		if d <= 0 || window <= 0 || d%window != 0 {
			return nil, fmt.Errorf("query range %s is not a positive whole number of %s windows", d, window)
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	for i := 1; i < len(out); i++ {
		if out[i] == out[i-1] {
			return nil, fmt.Errorf("query range %s listed twice", out[i])
		}
	}
	return out, nil
}

// MaxRange is the longest of ranges, or 0.
func MaxRange(ranges []time.Duration) time.Duration {
	var m time.Duration
	for _, r := range ranges {
		m = max(m, r)
	}
	return m
}

// RangeCovered reports whether a query over (end-w, end] reads only whole
// windows of the trace: its start is at or after firstWindowStart, the start
// of the trace's first whole window.
func RangeCovered(end time.Time, w time.Duration, firstWindowStart time.Time) bool {
	return !end.Add(-w).Before(firstWindowStart)
}

// ReportRanks are the answer ranks (1-based) whose values the range results
// keep for the query-results-over-time figure: 1, k/2 and k (1, 50, 100 at
// k = 100).
func ReportRanks(k int) []int {
	var out []int
	for _, r := range []int{1, k / 2, k} {
		if r >= 1 && (len(out) == 0 || out[len(out)-1] != r) {
			out = append(out, r)
		}
	}
	return out
}

// RankValue is one rank of a range answer: Est is the value the cache
// returned at that rank and EstTrue that key's true value, Exact the exact
// top-k's value at that rank. Missing ranks (a shorter answer) are NaN.
type RankValue struct {
	Rank                int
	Est, EstTrue, Exact float64
}

// RangeResult is one cache's answer to the query (top-k or threshold) over
// (End-Range, End].
type RangeResult struct {
	End   time.Time
	Range time.Duration
	// SpansSplice marks a range that contains a capture splice (the start
	// of capture i >= 1 lies inside it).
	SpansSplice bool
	Declined    bool
	Windows     int // windows the cache merged (TopKStats.Windows)
	// TrueHH is the exact answer's size: k for top-k, the number of true
	// heavy hitters above the range's threshold for the threshold query.
	TrueHH int
	// Score is against the exact top-k over the range; value errors are per
	// returned key against its true value over the range, so
	// Score.MeanSignedError is the mean additive overestimate (bytes).
	Score       Score
	TrueRelMean float64 // see WindowError.TrueRelMean
	FP          int
	// Unseen, Epsilon and Envelope are what the info annotation reports for
	// this answer: TopKStats.Unseen is the merged windows' sample-weighted
	// mean of their per-window unseen error, not a sum over the windows.
	Unseen, Epsilon, Envelope float64
	SubCol, Cols              int
	// WindowSketchBytes is the merged windows' Count-Min counters, 8 bytes
	// each, per window: the sketch bytes per 1-minute window, as in
	// WindowError.
	WindowSketchBytes int64
	QueryTime         time.Duration // the in-process Cache.TopK call
	Ranks             []RankValue
}

// rangeTruth is the exact answer over one range, shared by every cache.
type rangeTruth struct {
	end         time.Time
	w           time.Duration
	spansSplice bool
	n           int // windows in the range
	sums        map[string]uint64
	exact       []pcapanomaly.PrometheusTopK
	refSet      map[string]bool
}

func newRangeTruth(oracle *pcapanomaly.ExactOracle, hq hhQuery, end time.Time, w, window time.Duration, fileStarts []time.Time) *rangeTruth {
	start := end.Add(-w)
	rt := &rangeTruth{end: end, w: w, n: int(w / window), sums: oracle.Sums(start, end)}
	for _, s := range fileStarts[min(1, len(fileStarts)):] {
		if s.After(start) && !s.After(end) {
			rt.spansSplice = true
		}
	}
	rt.exact = hq.truth(rt.sums, rt.n)
	rt.refSet = make(map[string]bool, len(rt.exact))
	for _, x := range rt.exact {
		rt.refSet[x.SourceIP] = true
	}
	return rt
}

// TopKOf is ExactOracle.TopK over precomputed sums: the k largest, ties to
// the smaller key, in O(n log k).
func TopKOf(sums map[string]uint64, k int) []pcapanomaly.PrometheusTopK {
	if k <= 0 {
		return nil
	}
	h := &sourceHeap{}
	for key, n := range sums {
		x := pcapanomaly.SourceBytes{SourceIP: key, Bytes: n}
		if h.Len() < k {
			heap.Push(h, x)
		} else if better(x, (*h)[0]) {
			(*h)[0] = x
			heap.Fix(h, 0)
		}
	}
	out := make([]pcapanomaly.PrometheusTopK, h.Len())
	for i := len(out) - 1; i >= 0; i-- {
		x := heap.Pop(h).(pcapanomaly.SourceBytes)
		out[i] = pcapanomaly.PrometheusTopK{SourceIP: x.SourceIP, Bytes: float64(x.Bytes)}
	}
	return out
}

// better ranks a above b: more bytes, then the smaller key.
func better(a, b pcapanomaly.SourceBytes) bool {
	if a.Bytes != b.Bytes {
		return a.Bytes > b.Bytes
	}
	return a.SourceIP < b.SourceIP
}

// sourceHeap is a min-heap by rank: its root is the weakest kept source.
type sourceHeap []pcapanomaly.SourceBytes

func (h sourceHeap) Len() int           { return len(h) }
func (h sourceHeap) Less(i, j int) bool { return better(h[j], h[i]) }
func (h sourceHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *sourceHeap) Push(x any)        { *h = append(*h, x.(pcapanomaly.SourceBytes)) }
func (h *sourceHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// answerRange queries cache over rt's range exactly as the patched engine
// does (Cache.TopK at the range end, RangeMS = W) and scores the answer.
func answerRange(cache *sketchcache.Cache, rt *rangeTruth, hq hhQuery) RangeResult {
	r := RangeResult{End: rt.end, Range: rt.w, SpansSplice: rt.spansSplice, TrueHH: len(rt.exact)}
	q := sketchcache.TopKQuery{Metric: hq.Metric, Func: "sum_over_time", RangeMS: rt.w.Milliseconds(), Agg: true, Grouping: []string{hq.Label}}
	t0 := time.Now()
	groups, st, ok, err := hq.answer(cache, q, rt.n, rt.end.UnixMilli())
	r.QueryTime = time.Since(t0)
	var answer []KeyValue
	if err != nil || !ok {
		r.Declined = true
		r.Score = Score{MeanRelativeError: math.Inf(1), MaxRelativeError: math.Inf(1), MeanSignedError: math.Inf(1), MeanAbsError: math.Inf(1)}
		r.TrueRelMean = math.Inf(1)
	} else {
		got := make([]pcapanomaly.PrometheusTopK, len(groups))
		answer = make([]KeyValue, len(groups))
		for i, g := range groups {
			key := g.Labels.Get(hq.Label)
			got[i] = pcapanomaly.PrometheusTopK{SourceIP: key, Bytes: g.Value}
			answer[i] = KeyValue{Key: key, Est: g.Value, True: float64(rt.sums[key])}
			r.Envelope = math.Max(r.Envelope, st.Envelope(q.Func, g.Keys))
		}
		r.Score = ScoreAnswer(got, rt.exact, func(key string) (float64, bool) { return float64(rt.sums[key]), true })
		r.TrueRelMean, _, r.FP, _ = trueRelErrors(answer, rt.refSet)
		r.Windows, r.SubCol, r.Unseen, r.Epsilon = st.Windows, st.SubCol, st.Unseen, st.Epsilon
		if st.Windows > 0 {
			r.WindowSketchBytes = 8 * int64(st.Cells) / int64(st.Windows)
		}
		if st.Row > 0 && st.Windows > 0 {
			r.Cols = st.Cells / st.Row / st.Windows // mean total width per window
		}
	}
	var ranks []int
	if !hq.threshold() {
		ranks = ReportRanks(hq.K)
	}
	for _, rank := range ranks {
		v := RankValue{Rank: rank, Est: math.NaN(), EstTrue: math.NaN(), Exact: math.NaN()}
		if rank <= len(answer) {
			v.Est, v.EstTrue = answer[rank-1].Est, answer[rank-1].True
		}
		if rank <= len(rt.exact) {
			v.Exact = rt.exact[rank-1].Bytes
		}
		r.Ranks = append(r.Ranks, v)
	}
	return r
}

// RangeRow is one cache's RangeResult, named by its arm.
type RangeRow struct {
	Sketch string // "cms" or "self_mending"
	Col    int    // cms width
	Spec   SMSpec // self-mending run
	RangeResult
}
