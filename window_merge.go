package self_mending

import "github.com/prometheus/prometheus/model/labels"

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
func (s *WindowedSeries) mergeRange(mint, maxt int64) (MergedRange, bool) {
	wins := s.windowsOverlapping(mint, maxt)
	if len(wins) == 0 {
		return MergedRange{}, false
	}

	var (
		samples      uint64
		weightedAvg  float64 // sum(WeightedAvgUnseenError * samples)
		weightedEWMA float64 // sum(WeightedAvgEWMAUnseenError * samples)
		maxCol, row  int
		lastIndex    int64
	)
	sketches := make([]SelfMendingCountMinSketch, 0, len(wins))
	for _, w := range wins {
		sketches = append(sketches, w.cms)
		samples += w.samples
		if w.samples > 0 {
			weightedAvg += w.cms.WeightedAvgUnseenError() * float64(w.samples)
			weightedEWMA += w.cms.WeightedAvgEWMAUnseenError() * float64(w.samples)
		}
		if col := w.cms.SubSketchCol() * w.cms.NumSubSketches(); col > maxCol {
			maxCol = col
		}
		row = w.cms.Row()
		lastIndex = w.index
	}

	// Col/Row describe the merged sketch's effective shape. Width varies per
	// window under adaptation; report the widest (the merged sketch is at least
	// as wide), which is also what an epsilon = e/(col/2) bound should use.
	stats := WindowStats{
		Index:   lastIndex,
		Col:     maxCol,
		Row:     row,
		Samples: samples,
	}
	if samples > 0 {
		stats.WeightedAvgUnseenError = weightedAvg / float64(samples)
		stats.WeightedAvgEWMAUnseenError = weightedEWMA / float64(samples)
	}

	merged := MergedRange{Stats: stats, Windows: len(wins)}
	// Combine the per-window sketches into one. On the (unexpected) error path we
	// degrade gracefully — the exact per-window Stats above still stand — but we
	// surface the error via MergeErr rather than swallowing it, so a real combine
	// failure is not mistaken for "no sketch requested".
	if sk, err := Merge(sketches); err == nil {
		merged.Sketch = sk
		merged.HasSketch = true
	} else {
		merged.MergeErr = err
	}
	return merged, true
}

// topK answers a heavy-hitters query over [mint, maxt]. It unions the tracked
// candidate keys from every window overlapping the range (O(HeavyHitters) keys
// per window) and ranks them by their estimate on the merged sketch covering the
// range, returning the k highest (ties broken by key). Re-estimating on the
// merged sketch — rather than summing per-window heap counts — gives the correct
// ranking across windows even for a key that is a heavy hitter in only some of
// them. The bool is false when no window overlaps the range, a contributing
// window has heavy-hitter tracking disabled, or the merged sketch is
// unavailable.
func (s *WindowedSeries) topK(k int, mint, maxt int64) ([]KeyCount, bool) {
	wins := s.windowsOverlapping(mint, maxt)
	if len(wins) == 0 {
		return nil, false
	}
	cand := make(map[string]struct{})
	for _, w := range wins {
		if w.hh == nil {
			return nil, false // tracking disabled: caller must fall back
		}
		for _, key := range w.hh.keys() {
			cand[key] = struct{}{}
		}
	}
	if len(cand) == 0 {
		return []KeyCount{}, true // covered range, but nothing observed yet
	}
	merged, ok := s.mergeRange(mint, maxt)
	if !ok || !merged.HasSketch {
		return nil, false
	}
	pairs := make([]KeyCount, 0, len(cand))
	for key := range cand {
		pairs = append(pairs, KeyCount{Key: key, Count: merged.Sketch.EstimateStringCount(key)})
	}
	return sortDescTopK(pairs, k), true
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
