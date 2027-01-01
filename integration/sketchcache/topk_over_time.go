package sketchcache

import (
	"math"
	"sort"
	"strconv"

	"github.com/prometheus/prometheus/model/labels"
)

// ValueCount is one (value, occurrences) row of a TopKOverTime answer: one of
// the k sample values a series takes most often over a range, and how many
// times it occurred.
type ValueCount struct {
	Value float64
	Count float64 // a Count-Min estimate
}

// TopKOverTimeStats describes how a TopKOverTime answer was produced. It has no
// HTTP-response-shaping fields: whether a matched series already carried a
// `value`/`rank` label is a caller concern, since Cache itself never adds
// those labels (see TopKOverTime's doc).
type TopKOverTimeStats struct {
	Sketch string // SketchSelfMending or SketchCMS; a cms layer has no unseen error (Unseen = 0)
	// Samples is the exact sample count over the range. Unseen is the
	// measured error, Epsilon/Envelope the theoretical counterparts;
	// ||a||_1 here is the sample count, since the sketch counts insertions
	// keyed by sample value.
	Samples  uint64
	Unseen   float64
	Epsilon  float64
	Envelope float64
}

func (s *TopKOverTimeStats) observeSketch(col, subSketches int, samples uint64, unseen float64) {
	s.Samples += samples
	if unseen > s.Unseen {
		s.Unseen = unseen
	}
	if subCol := col / subSketches; subCol > 0 {
		eps := math.E / float64(subCol)
		if eps > s.Epsilon {
			s.Epsilon = eps
		}
		if env := eps * float64(samples); env > s.Envelope {
			s.Envelope = env
		}
	}
}

// TopKOverTimeCanAnswer reports whether a topk_over_time(k, m[rangeMS])
// query is answerable from this cache's configuration, independent of any
// particular series' data.
// Without the per-series layer (Config.TopKOverTimeHeavyHitters == 0) nothing
// answers, and the engine evaluates topk_over_time exactly itself. With it,
// k must not exceed the heap capacity, and the
// range must equal exactly one tumbling window: each window's heap only
// ever admits a value that ranks in *that window's own* top HeavyHitters,
// and self-mending's TopK unions those per-window sets across a wider
// range -- a value that never ranks in any single window's top HeavyHitters
// is therefore never a candidate anywhere, even when its count across the
// whole range is the true overall highest. It would be missing, not merely
// ranked low. A single-window range has no such gap, because that window's
// heap already is the range.
func (c *Cache) TopKOverTimeCanAnswer(k int, rangeMS int64) bool {
	if c.sketches == nil || k > c.heavyHitters {
		return false
	}
	return rangeMS == c.windowMS
}

// TopKOverTime returns the k sample values series lset takes most often over
// [mint, maxt] (the tumbling-window analog of topk_over_time(k, m[W])),
// most frequent first, and whether the range is covered. It declines a
// range that is not exactly a run of whole windows.
//
// Approximate, from the per-series Count-Min sketch + a bounded
// heavy-hitters heap; always declines when Config.TopKOverTimeHeavyHitters
// == 0 (no per-series layer), leaving the engine's exact evaluation to run.
//
// This never adds `value`/
// `rank` labels to lset -- a caller building a topk_over_time response
// applies its own engine's label-builder conventions to the returned
// ValueCounts, so the reserved-label-overwrite concern doesn't apply here at
// all: Cache never touches lset's labels.
//
// mode_over_time(m[W]) (MetricsQL's k=1 case) is not a separate method: a
// caller gets it by calling TopKOverTime(lset, 1, mint, maxt) and using the
// single result's Value (not Count), since both read the same per-series
// value distribution.
func (c *Cache) TopKOverTime(lset labels.Labels, k int, mint, maxt int64) ([]ValueCount, TopKOverTimeStats, bool) {
	// A range off the window grid touches windows holding samples outside it.
	if !onWindowGrid(mint, maxt, c.windowMS) || !c.LookUp(lset, mint, maxt) {
		return nil, TopKOverTimeStats{}, false
	}

	// TopKWithStats does the ranking and the stats lookup as one call
	// against the per-series sketch, instead of TopK and RangeStats each
	// separately locking and traversing it.
	// Ask for the whole heap, not k: self-mending breaks count ties on the
	// formatted key ("10" < "9"), while both engines break them on the value
	// ascending, so a tie at the k-th place could otherwise keep the wrong
	// value. Re-sorting the full candidate set numerically and truncating
	// here makes the cut match the engine's. A k above the heap capacity
	// (which TopKOverTimeCanAnswer rejects) just gets every candidate.
	ranked, stats, ok := c.sketches.TopKWithStats(lset, c.heavyHitters, mint, maxt)
	if !ok {
		return nil, TopKOverTimeStats{}, false
	}
	st := TopKOverTimeStats{Sketch: c.overTimeSketch}
	subSketches, unseen := selfMendingSubSketches, stats.WeightedAvgEWMAUnseenError
	if c.overTimeSketch == SketchCMS {
		subSketches, unseen = cmsSubSketches, 0
	}
	st.observeSketch(stats.Col, subSketches, stats.Samples, unseen)
	out := make([]ValueCount, 0, len(ranked))
	for _, kc := range ranked {
		// The heap's key is the sample value, formatted by self-mending's
		// default KeyFunc -- the same format strconv.FormatFloat(v, 'g', -1,
		// 64) produces, which is what a caller's own label builder should
		// use too, so a sketch-keyed value and the engine's own agree on
		// what "the same value" means.
		v, err := strconv.ParseFloat(kc.Key, 64)
		if err != nil {
			return nil, TopKOverTimeStats{}, false
		}
		out = append(out, ValueCount{Value: v, Count: kc.Count})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Count != out[b].Count {
			return out[a].Count > out[b].Count
		}
		return out[a].Value < out[b].Value
	})
	if k < len(out) {
		out = out[:k]
	}
	return out, st, true
}
