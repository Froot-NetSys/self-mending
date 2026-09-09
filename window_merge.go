package self_mending

import (
	"time"

	"github.com/prometheus/prometheus/model/labels"
)

// MergedRange is the result of merging the windows of one series that overlap a
// query range.
//
// Stats are aggregated directly from the per-window state and are always exact
// and available: Samples is the summed sample count and the unseen-error fields
// are sample-weighted across the contributing windows. This is enough to answer
// count_over_time / sum_over_time and to report the range's self-measured error
// without a merged sketch.
//
// Sketch is the single self-mending sketch covering the whole range, for
// per-key point estimates over the range. It is only populated when HasSketch is
// true; while Merge is a stub HasSketch is false for any multi-window range (a
// single-window range merges trivially, so HasSketch is true there).
type MergedRange struct {
	Stats     WindowStats
	Sketch    SelfMendingCountMinSketch
	HasSketch bool
	Windows   int // number of windows that contributed

	// MergeErr records why the merged Sketch is unavailable when HasSketch is
	// false despite windows contributing. The exact Stats are still usable; a
	// non-nil MergeErr signals an unexpected combine failure that callers should
	// surface rather than silently ignore.
	MergeErr error
}

// windowsOverlapping returns the series' live windows (retained closed ring plus
// the current window) whose [start, end) intersects [mint, maxt], oldest first.
func (s *WindowedSeries) windowsOverlapping(mint, maxt int64) []*TumblingWindow {
	var out []*TumblingWindow
	add := func(w *TumblingWindow) {
		if w != nil && w.start <= maxt && w.end > mint {
			out = append(out, w)
		}
	}
	for _, w := range s.closed {
		add(w)
	}
	add(s.cur)
	return out
}

// mergeRange merges every window of s overlapping [mint, maxt] into a single
// MergedRange. The sample count and sample-weighted unseen error are aggregated
// directly (exact, no sketch combine needed), so they are valid even while the
// sketch Merge is a stub. The merged sketch itself is delegated to Merge and
// populated only when that succeeds. The bool is false when no window overlaps
// the range.
// rangeStats aggregates the exact per-window state of every window overlapping
// [mint, maxt]: summed sample count, sample-weighted unseen error, the widest
// width and the row count. None of it needs a merged sketch -- it is read
// straight off the windows -- so a caller that only wants the range's stats need
// not pay for (or free) one. The bool is false when no window overlaps.
func (s *WindowedSeries) rangeStats(mint, maxt int64) (WindowStats, bool) {
	wins := s.windowsOverlapping(mint, maxt)
	if len(wins) == 0 {
		return WindowStats{}, false
	}
	var (
		samples              uint64
		weightedAvg          float64 // sum(WeightedAvgUnseenError * samples)
		weightedEWMA         float64 // sum(WeightedAvgEWMAUnseenError * samples)
		weightedRelativeAvg  float64
		weightedRelativeEWMA float64
		maxCol, row          int
		lastIndex            int64
	)
	for _, w := range wins {
		samples += w.samples
		if w.samples > 0 {
			weightedAvg += w.cms.WeightedAvgUnseenError() * float64(w.samples)
			weightedEWMA += w.cms.WeightedAvgEWMAUnseenError() * float64(w.samples)
			weightedRelativeAvg += w.cms.WeightedAvgRelativeUnseenError() * float64(w.samples)
			weightedRelativeEWMA += w.cms.WeightedAvgEWMARelativeUnseenError() * float64(w.samples)
		}
		if col := w.cms.SubSketchCol() * w.cms.NumSubSketches(); col > maxCol {
			maxCol = col
		}
		row = w.cms.Row()
		lastIndex = w.index
	}
	// Col/Row describe the range's effective shape. Width varies per window under
	// adaptation; report the widest (a merged sketch is at least as wide), which is
	// also what an epsilon = e/(col/2) bound should use.
	stats := WindowStats{Index: lastIndex, Col: maxCol, Row: row, Samples: samples}
	if samples > 0 {
		stats.WeightedAvgUnseenError = weightedAvg / float64(samples)
		stats.WeightedAvgEWMAUnseenError = weightedEWMA / float64(samples)
		stats.WeightedAvgRelativeUnseenError = weightedRelativeAvg / float64(samples)
		stats.WeightedAvgEWMARelativeUnseenError = weightedRelativeEWMA / float64(samples)
	}
	return stats, true
}

// mergeRange merges every window of s overlapping [mint, maxt] into a single
// MergedRange. The stats come from rangeStats and are exact; the merged sketch
// itself is delegated to Merge and populated only when that succeeds. The bool is
// false when no window overlaps the range.
//
// The caller owns MergedRange.Sketch and must free it. Callers that only want the
// stats should use rangeStats, and callers that only want to score a few keys
// over the range should use RangeEstimate -- neither builds a sketch.
func (s *WindowedSeries) mergeRange(mint, maxt int64) (MergedRange, bool) {
	return s.mergeRangeWithLatency(mint, maxt, nil)
}

func (s *WindowedSeries) mergeRangeWithLatency(mint, maxt int64, timing *queryLatencyRecorder) (MergedRange, bool) {
	stats, ok := s.rangeStats(mint, maxt)
	if !ok {
		return MergedRange{}, false
	}
	wins := s.windowsOverlapping(mint, maxt)
	sketches := make([]SelfMendingCountMinSketch, 0, len(wins))
	for _, w := range wins {
		sketches = append(sketches, w.cms)
	}

	merged := MergedRange{Stats: stats, Windows: len(wins)}
	// Combine the per-window sketches into one. On the (unexpected) error path we
	// degrade gracefully -- the exact Stats above still stand -- but we surface the
	// error via MergeErr rather than swallowing it, so a real combine failure is
	// not mistaken for "no sketch requested".
	if sk, err := mergeWithLatency(sketches, timing); err == nil {
		merged.Sketch = sk
		merged.HasSketch = true
	} else {
		merged.MergeErr = err
	}
	return merged, true
}

// rangeEstimateBreakEven divides the two ways of scoring a range.
//
// Merging costs O(windows * row * col) whatever the number of keys; RangeEstimate
// costs O(keys * windows * row) whatever the width. Measured break-even sits near
// keys = 0.4*col, so scoring more keys than col/4 is left to the merge, which is
// flat in the key count. The heavy-hitters case lands far below that: the same
// keys dominate every window, so their union barely grows with the window count.
func rangeEstimateBreakEven(maxCol int) int { return maxCol / 4 }

// topK ranks the heavy-hitter candidates of [mint, maxt].
//
// It unions the tracked candidate keys from every overlapping window (O(cap) per
// window) and scores each against the whole range. Scoring on the range -- rather
// than summing per-window heap scores -- gives the correct ranking even for a key
// that is a heavy hitter in only some windows.
//
// The bool is false when no window overlaps the range or a contributing window
// does not track heavy hitters.
func (s *WindowedSeries) topK(k int, mint, maxt int64) ([]KeyCount, bool) {
	return s.topKWithLatency(k, mint, maxt, nil)
}

func (s *WindowedSeries) topKWithLatency(k int, mint, maxt int64, timing *queryLatencyRecorder) ([]KeyCount, bool) {
	wins := s.windowsOverlapping(mint, maxt)
	if len(wins) == 0 {
		return nil, false
	}
	cand := make(map[string]struct{})
	sketches := make([]SelfMendingCountMinSketch, 0, len(wins))
	maxCol := 0
	trackingEnabled := true
	_ = measurePhase(timing, phaseFinalComputation, func() error {
		for _, w := range wins {
			if w.hh == nil {
				trackingEnabled = false
				return nil
			}
			for _, key := range w.hh.Keys() {
				cand[key] = struct{}{}
			}
			sketches = append(sketches, w.cms)
			if col := w.cms.SubSketchCol() * w.cms.NumSubSketches(); col > maxCol {
				maxCol = col
			}
		}
		return nil
	})
	if !trackingEnabled {
		return nil, false // tracking disabled: caller must fall back
	}

	pairs := make([]KeyCount, 0, len(cand))
	if len(cand) > rangeEstimateBreakEven(maxCol) {
		// Enough keys that one merged sketch is cheaper to build than to walk every
		// window per key. Build it, score, and free it.
		merged, err := mergeWithLatency(sketches, timing)
		if err != nil {
			return nil, false
		}
		_ = measurePhase(timing, phaseFinalComputation, func() error {
			for key := range cand {
				pairs = append(pairs, KeyCount{Key: key, Count: merged.EstimateString(key)})
			}
			return nil
		})
		_ = merged.FreeCountSketch()
	} else {
		// cand may be empty (covered range, nothing observed yet): pairs is then empty.
		_ = measurePhase(timing, phaseFinalComputation, func() error {
			for key := range cand {
				pairs = append(pairs, KeyCount{Key: key, Count: RangeEstimate(key, sketches)})
			}
			return nil
		})
	}
	var result []KeyCount
	_ = measurePhase(timing, phaseFinalComputation, func() error {
		result = sortDescTopK(pairs, k)
		return nil
	})
	return result, true
}

// topKWithStats is topK plus the range's exact stats, for a caller that needs
// both. Neither builds a merged sketch on the heavy-hitters path.
func (s *WindowedSeries) topKWithStats(k int, mint, maxt int64) ([]KeyCount, WindowStats, bool) {
	pairs, ok := s.topK(k, mint, maxt)
	if !ok {
		return nil, WindowStats{}, false
	}
	stats, ok := s.rangeStats(mint, maxt)
	if !ok {
		return nil, WindowStats{}, false
	}
	return pairs, stats, true
}

// MergeRange merges the windows of seriesID overlapping [mint, maxt]. The bool
// is false if the series is unknown or has no window in the range.
func (m *TumblingWindowManager) MergeRange(seriesID string, mint, maxt int64) (MergedRange, bool) {
	s := m.series[seriesID]
	if s == nil {
		return MergedRange{}, false
	}
	return s.mergeRange(mint, maxt)
}

// MergeRange merges the windows of series lset overlapping [mint, maxt] into a
// single MergedRange (summed samples and sample-weighted unseen error, plus a
// merged sketch when Merge is available). It is the per-series, query-range
// analog of WindowStatsAt. The bool is false if the series is unknown or no
// retained window overlaps the range.
func (ps *SelfMendingSketches) MergeRange(lset labels.Labels, mint, maxt int64) (MergedRange, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return MergedRange{}, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.mergeRange(mint, maxt)
}

// MergeRangeWithLatency is MergeRange with optional query-scoped timing.
// EndToEnd records only Total; Phases additionally records the internal merge
// phases. Disabled is equivalent to MergeRange and performs no clock reads.
func (ps *SelfMendingSketches) MergeRangeWithLatency(lset labels.Labels, mint, maxt int64, mode QueryLatencyMode) (MergedRange, QueryLatency, bool) {
	r := newQueryLatencyRecorder(mode)
	var started time.Time
	if r != nil {
		started = time.Now()
	}
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return MergedRange{}, finishQueryLatency(r, started), false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	result, ok := s.windows.mergeRangeWithLatency(mint, maxt, r)
	return result, finishQueryLatency(r, started), ok
}

// TopK returns the k most frequent keys of series lset over [mint, maxt],
// highest count first. It uses the per-window heavy-hitter heaps to bound the
// candidate set to O(HeavyHitters) keys per window and the merged sketch to rank
// them, so it never enumerates the full distinct-key space. Requires
// TumblingConfig.HeavyHitters > 0. The bool is false if the series is unknown,
// no retained window overlaps the range, or heavy-hitter tracking is disabled.
func (ps *SelfMendingSketches) TopK(lset labels.Labels, k int, mint, maxt int64) ([]KeyCount, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return nil, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.topK(k, mint, maxt)
}

// TopKWithLatency is TopK with optional query-scoped timing. Phase mode
// reports both any merge work and the complete final computation: candidate
// collection, candidate scoring, and ranking.
func (ps *SelfMendingSketches) TopKWithLatency(lset labels.Labels, k int, mint, maxt int64, mode QueryLatencyMode) ([]KeyCount, QueryLatency, bool) {
	r := newQueryLatencyRecorder(mode)
	var started time.Time
	if r != nil {
		started = time.Now()
	}
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return nil, finishQueryLatency(r, started), false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	result, ok := s.windows.topKWithLatency(k, mint, maxt, r)
	return result, finishQueryLatency(r, started), ok
}

func finishQueryLatency(r *queryLatencyRecorder, started time.Time) QueryLatency {
	if r == nil {
		return QueryLatency{}
	}
	r.timings.Total = time.Since(started)
	return r.timings
}

// TopKWithStats is TopK plus the range's exact stats (sample count, unseen error,
// width), for a caller that needs both. Neither builds a merged sketch. See TopK
// for the semantics and the false conditions.
func (ps *SelfMendingSketches) TopKWithStats(lset labels.Labels, k int, mint, maxt int64) ([]KeyCount, WindowStats, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return nil, WindowStats{}, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.topKWithStats(k, mint, maxt)
}

// RangeStats returns the exact stats of series lset over [mint, maxt] -- summed
// samples, sample-weighted unseen error, widest width -- without building a
// merged sketch. Callers that only need the stats should prefer this to
// MergeRange, whose Sketch they would then have to free.
func (ps *SelfMendingSketches) RangeStats(lset labels.Labels, mint, maxt int64) (WindowStats, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return WindowStats{}, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.rangeStats(mint, maxt)
}
