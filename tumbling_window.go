package self_mending

import (
	"errors"
	"fmt"
	"strconv"
)

// This file implements a tumbling-window framework on top of the
// SelfMendingCountMinSketch. Prometheus-style samples (a (t, val) pair belonging
// to a time series identified by a seriesID string) are bucketed into
// fixed-size, non-overlapping ("tumbling") windows by their timestamp t.
//
// Each window owns a *fresh* SelfMendingCountMinSketch. As samples arrive they
// are inserted into the current window's sketch. When a sample crosses the
// window boundary the current window is closed and a new one is opened. The new
// window's width (col) is chosen by an AdaptPolicy from the *self-error
// estimate* (the unseen-error signal) measured on the window that just closed:
// a window that collided a lot gets more columns next time, one that was very
// clean gets fewer. row, the hash seeds and the split seed stay fixed so
// successive windows remain comparable.
//
// Closed windows are retained in a per-series ring buffer (Retain windows) so
// recent history stays queryable; evicted windows return their backing arrays
// to the pool via FreeCountSketch.

// LatePolicy decides what happens to a sample whose timestamp falls before the
// current (most recent) window for its series.
type LatePolicy int

const (
	// LateDrop silently drops late/out-of-order samples (default). The drop is
	// counted and exposed via TumblingWindowManager.DroppedLate.
	LateDrop LatePolicy = iota
	// LateError makes Insert return an error on a late sample.
	LateError
)

// KeyFunc maps a sample to the string key inserted into the window's sketch.
// The default (defaultKeyFunc) formats val, so the sketch estimates the
// value-frequency distribution within the window (the typical promsketch use).
type KeyFunc func(seriesID string, t int64, val float64) string

func defaultKeyFunc(_ string, _ int64, val float64) string {
	return strconv.FormatFloat(val, 'g', -1, 64)
}

// WeightFunc maps a sample to the delta added to its key's cells. The default
// (defaultWeightFunc) returns 1, so the sketch counts insertions; return val to
// make it accumulate value mass instead. A caller that wants both keeps two
// managers, one per weight -- see the CountMinSketch doc for why that beats one
// sketch with parallel count and sum regions.
type WeightFunc func(seriesID string, t int64, val float64) float64

func defaultWeightFunc(_ string, _ int64, _ float64) float64 { return 1 }

// WindowStats is the snapshot handed to an AdaptPolicy when a window closes.
// The unseen-error fields are the sample-count-weighted blend of the two
// sub-sketches' estimates (see TumblingWindow.stats). The relative variants
// normalize every observation by the total L1 mass inserted so far.
type WindowStats struct {
	Index                              int64
	Col                                int
	Row                                int
	Samples                            uint64
	WeightedAvgUnseenError             float64
	WeightedAvgEWMAUnseenError         float64
	WeightedAvgRelativeUnseenError     float64
	WeightedAvgEWMARelativeUnseenError float64
}

// relativeTargetErrController is the relative-error counterpart of
// targetErrController. Its target is dimensionless and therefore comparable
// across windows whose sample counts or delta scales differ.
type relativeTargetErrController struct {
	target     float64
	growFactor float64
	shrinkBand float64
}

func (c relativeTargetErrController) NextCol(prev WindowStats) int {
	col := prev.Col
	switch {
	case prev.Samples == 0:
	case prev.WeightedAvgEWMARelativeUnseenError > c.target:
		col = int(float64(col) * c.growFactor)
	case prev.WeightedAvgEWMARelativeUnseenError < c.target*c.shrinkBand:
		col = col / 2
	}
	return col
}

// AdaptPolicy chooses the width (col) of the next window from the stats of the
// window that just closed. The returned value is normalized (forced even,
// clamped to [MinCol, MaxCol]) by the framework, so a policy may return any
// positive int.
type AdaptPolicy interface {
	NextCol(prev WindowStats) int
}

// targetErrController is the default AdaptPolicy: a simple multiplicative
// controller that keeps the window's weighted unseen error near target. Above
// target it grows col by growFactor; well below target (< target*shrinkBand) it
// halves col; otherwise it holds.
type targetErrController struct {
	target     float64
	growFactor float64
	shrinkBand float64
}

func (c targetErrController) NextCol(prev WindowStats) int {
	col := prev.Col
	switch {
	case prev.Samples == 0:
		// No signal from an empty window: keep the same width.
	case prev.WeightedAvgEWMAUnseenError > c.target:
		col = int(float64(col) * c.growFactor)
	case prev.WeightedAvgEWMAUnseenError < c.target*c.shrinkBand:
		col = col / 2
	}
	return col
}

// proportionalErrController is an AdaptPolicy that scales col by the ratio of
// the measured weighted unseen error to target. Above target the ratio exceeds
// 1, so col grows (a dynamic grow-factor of unseenError/target); below target
// the ratio is < 1, so col shrinks by that same factor. The further the error
// is from target, the more aggressively the width is corrected, so a single
// window can recover from a large miss instead of stepping by a fixed factor.
//
// The factor is clamped to [minFactor, maxFactor] so a wildly off-target window
// (or a tiny error producing a near-zero ratio) can't collapse or explode the
// width in one step; the framework still clamps the result to [MinCol, MaxCol].
type proportionalErrController struct {
	target    float64
	minFactor float64
	maxFactor float64
}

func (c proportionalErrController) NextCol(prev WindowStats) int {
	col := prev.Col
	if prev.Samples == 0 || c.target <= 0 {
		// No signal from an empty window (or no target): keep the same width.
		return col
	}
	factor := prev.WeightedAvgEWMAUnseenError / c.target
	if factor < c.minFactor {
		factor = c.minFactor
	}
	if factor > c.maxFactor {
		factor = c.maxFactor
	}
	col = int(float64(col) * factor)
	return col
}

// NewProportionalErrController returns an AdaptPolicy that sizes the next
// window by scaling its width by weightedUnseenError/target: it grows when the
// error is above target and shrinks when below, by exactly that ratio. target
// must be > 0. minFactor/maxFactor bound the per-window multiplier; pass <= 0
// for either to use the defaults (0.25 and 4).
func NewProportionalErrController(target, minFactor, maxFactor float64) AdaptPolicy {
	if minFactor <= 0 {
		minFactor = 0.25
	}
	if maxFactor <= 0 {
		maxFactor = 4
	}
	return proportionalErrController{target: target, minFactor: minFactor, maxFactor: maxFactor}
}

// NewProportionalRelativeErrController returns a proportional controller that
// uses the dimensionless EWMA relative unseen error instead of the raw unseen
// error. target is therefore comparable across sample counts and delta scales.
func NewProportionalRelativeErrController(target, minFactor, maxFactor float64) AdaptPolicy {
	if minFactor <= 0 {
		minFactor = 0.25
	}
	if maxFactor <= 0 {
		maxFactor = 4
	}
	return proportionalRelativeErrController{
		target: target, minFactor: minFactor, maxFactor: maxFactor,
	}
}

type proportionalRelativeErrController struct {
	target    float64
	minFactor float64
	maxFactor float64
}

func (c proportionalRelativeErrController) NextCol(prev WindowStats) int {
	if prev.Samples == 0 || c.target <= 0 {
		return prev.Col
	}
	factor := prev.WeightedAvgEWMARelativeUnseenError / c.target
	if factor < c.minFactor {
		factor = c.minFactor
	}
	if factor > c.maxFactor {
		factor = c.maxFactor
	}
	return int(float64(prev.Col) * factor)
}

// TumblingConfig configures a TumblingWindowManager. WindowSize and the
// timestamps share the same unit (Prometheus uses milliseconds).
type TumblingConfig struct {
	WindowSize int64 // window length in timestamp units; must be > 0
	Origin     int64 // alignment epoch; windowIndex = floor((t-Origin)/WindowSize)

	Row       int    // fixed number of hash rows per sub-sketch
	Seed      uint64 // 64-bit hash seed; per-row independence comes from rowMul, not this
	SplitSeed uint32 // seed routing keys between the two sub-sketches

	InitCol int // even width of the first window (per series); must be > 0
	MaxCol  int // upper clamp for adapted width (default 2*CM_COL_NO)

	TargetError float64 // target absolute unseen error for the default policy (default 1.0)

	// TargetRelativeError selects relative-error adaptation when it is > 0 and
	// Adapt is nil. It targets unseen error divided by the total L1 mass inserted
	// so far, making the threshold dimensionless. TargetError remains the
	// backwards-compatible default when this field is zero.
	TargetRelativeError float64

	Retain int // number of closed windows kept queryable per series (>= 0)

	// GlobalMinCMSCol is the segment size of the expandable index scheme, shared by
	// every sketch in this series. Exported because callers outside the package must
	// set it; left at its zero value it would reach NewCountMinSketch as 0 and panic
	// (integer divide-by-zero in indexLevel). Must be positive and, since the
	// self-mending sketch splits it across sub-sketches, divisible by their count.
	GlobalMinCMSCol int

	Key        KeyFunc     // nil => defaultKeyFunc (formats val)
	Weight     WeightFunc  // nil => defaultWeightFunc (1 per insertion, i.e. counts)
	Adapt      AdaptPolicy // nil => default target-error width controller
	LatePolicy LatePolicy  // behaviour for late samples (default LateDrop)

	// HeavyHitters is the capacity of the per-window top-k heavy-hitters heap. A
	// Count-Min Sketch answers point queries but cannot enumerate its keys, so a
	// top-k answer would otherwise need the full distinct-key set. When
	// HeavyHitters > 0, each window keeps a bounded min-heap of its highest-count
	// keys (O(HeavyHitters) space, updated on insert from the sketch estimate),
	// enabling TopK without tracking every distinct key. 0 (default) disables it.
	HeavyHitters int
}

// TumblingWindow is a single [start, end) bucket owning one self-mending sketch.
type TumblingWindow struct {
	index   int64
	start   int64
	end     int64
	cms     SelfMendingCountMinSketch
	samples uint64
	closed  bool
	hh      *TopKHeap // bounded heavy-hitters heap; nil when HeavyHitters == 0
}

// Index returns the window's index relative to Origin.
func (w *TumblingWindow) Index() int64 { return w.index }

// Start returns the inclusive lower bound of the window.
func (w *TumblingWindow) Start() int64 { return w.start }

// End returns the exclusive upper bound of the window.
func (w *TumblingWindow) End() int64 { return w.end }

// Samples returns how many samples were inserted into the window.
func (w *TumblingWindow) Samples() uint64 { return w.samples }

func (w *TumblingWindow) insert(key string, delta float64) {
	w.cms.SelfMendingCMProcessing(key, delta)
	w.samples++
	if w.hh != nil {
		// Offer the key with its just-updated sketch estimate so the heap tracks
		// the current top-k. The estimate is non-decreasing within a window for
		// non-negative deltas, which is what the bounded min-heap's admission
		// argument needs; this is the standard CMS+heap heavy-hitters update.
		//
		// Offering the sketch's estimate rather than a running total the heap keeps
		// itself is what makes re-admission work: a key evicted while small comes
		// back at its true score, because the sketch never forgot its insertions.
		w.hh.Offer(key, w.cms.EstimateString(key))
	}
}

// TopK returns up to k tracked heavy hitters of this window, highest score first
// (ties broken by key). The bool is false when heavy-hitter tracking is disabled
// (TumblingConfig.HeavyHitters == 0). At most HeavyHitters keys are tracked, so a
// request for more than that many returns only what was retained.
func (w *TumblingWindow) TopK(k int) ([]KeyCount, bool) {
	if w.hh == nil {
		return nil, false
	}
	return sortDescTopK(w.hh.Snapshot(), k), true
}

// Estimate returns the sketch estimate for key in this window, under whatever the
// series' Weight function accumulates.
func (w *TumblingWindow) Estimate(key string) float64 {
	return w.cms.EstimateString(key)
}

// stats blends the two sub-sketches' unseen-error estimates, weighting each by
// the number of unseen-error samples it accumulated.
func (w *TumblingWindow) stats() WindowStats {
	return WindowStats{
		Index:                              w.index,
		Col:                                w.cms.SubSketchCol() * w.cms.NumSubSketches(),
		Row:                                w.cms.Row(),
		Samples:                            w.samples,
		WeightedAvgUnseenError:             w.cms.WeightedAvgUnseenError(),
		WeightedAvgEWMAUnseenError:         w.cms.WeightedAvgEWMAUnseenError(),
		WeightedAvgRelativeUnseenError:     w.cms.WeightedAvgRelativeUnseenError(),
		WeightedAvgEWMARelativeUnseenError: w.cms.WeightedAvgEWMARelativeUnseenError(),
	}
}

func (w *TumblingWindow) free() error {
	return w.cms.FreeCountSketch()
}

// WindowedSeries holds the tumbling-window state for one time series.
type WindowedSeries struct {
	seriesID    string
	cfg         *TumblingConfig
	cur         *TumblingWindow
	closed      []*TumblingWindow // ring buffer, len <= cfg.Retain
	nextCol     int               // adapted width for the next window to open
	droppedLate uint64
}

func (s *WindowedSeries) windowIndex(t int64) int64 {
	d := t - s.cfg.Origin
	idx := d / s.cfg.WindowSize
	// Go integer division truncates toward zero; floor for t < Origin.
	if d < 0 && d%s.cfg.WindowSize != 0 {
		idx--
	}
	return idx
}

func (s *WindowedSeries) openWindow(index int64, col int) error {
	col = normalizeCol(col, s.cfg)
	cms, err := NewSelfMeasuringCountMinSketch(s.cfg.Row, col, s.cfg.Seed, s.cfg.SplitSeed, s.cfg.GlobalMinCMSCol)
	if err != nil {
		return err
	}
	start := s.cfg.Origin + index*s.cfg.WindowSize
	end := start + s.cfg.WindowSize
	// Stamp the window's [start, end) onto the sketch so Merge can reconstruct the
	// covering time span of a merged range. Expand preserves these on resize, and
	// Clone copies them, so the stamp survives the merge pipeline.
	cms.SetTimeRange(start, end)
	w := &TumblingWindow{
		index: index,
		start: start,
		end:   end,
		cms:   cms,
	}
	if s.cfg.HeavyHitters > 0 {
		w.hh = NewTopKHeap(s.cfg.HeavyHitters)
	}
	s.cur = w
	return nil
}

// closeCurrent finalizes s.cur: it derives the next window's width from the
// self-error estimate, then pushes the window onto the retention ring (evicting
// and freeing the oldest beyond Retain).
func (s *WindowedSeries) closeCurrent() {
	if s.cur == nil {
		return
	}
	s.cur.closed = true
	s.nextCol = s.cfg.Adapt.NextCol(s.cur.stats())

	s.closed = append(s.closed, s.cur)
	for len(s.closed) > s.cfg.Retain {
		old := s.closed[0]
		s.closed = s.closed[1:]
		_ = old.free()
	}
	s.cur = nil
}

func (s *WindowedSeries) insert(t int64, val float64) error {
	idx := s.windowIndex(t)

	switch {
	case s.cur == nil:
		col := s.cfg.InitCol
		if s.nextCol != 0 {
			col = s.nextCol
		}
		if err := s.openWindow(idx, col); err != nil {
			return err
		}
	case idx > s.cur.index:
		s.closeCurrent()
		col := s.nextCol
		if col == 0 {
			col = s.cfg.InitCol
		}
		if err := s.openWindow(idx, col); err != nil {
			return err
		}
	case idx < s.cur.index:
		s.droppedLate++
		if s.cfg.LatePolicy == LateError {
			return fmt.Errorf("tumbling: late sample t=%d for series %q (current window index %d)", t, s.seriesID, s.cur.index)
		}
		return nil
	}

	key := s.cfg.Key(s.seriesID, t, val)
	s.cur.insert(key, s.cfg.Weight(s.seriesID, t, val))
	return nil
}

// covers reports whether the series' retained windows span the whole query
// range [mint, maxt]. The covered region runs from the oldest retained window's
// start to the open (or most recent) window's end. Like promsketch's Cover, this
// is a range check: tumbling windows are assumed contiguous, so a gap left by a
// window that received no samples is not represented here.
func (s *WindowedSeries) covers(mint, maxt int64) bool {
	var earliestStart, latestEnd int64
	switch {
	case len(s.closed) > 0:
		earliestStart = s.closed[0].start
	case s.cur != nil:
		earliestStart = s.cur.start
	default:
		return false // no windows yet
	}
	switch {
	case s.cur != nil:
		latestEnd = s.cur.end
	case len(s.closed) > 0:
		latestEnd = s.closed[len(s.closed)-1].end
	default:
		return false
	}
	return mint >= earliestStart && maxt < latestEnd
}

// free returns the backing arrays of every window owned by the series (current
// and retained) to the pool.
func (s *WindowedSeries) free() error {
	var firstErr error
	if s.cur != nil {
		if err := s.cur.free(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for _, w := range s.closed {
		if err := w.free(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *WindowedSeries) windowAt(t int64) *TumblingWindow {
	if s.cur != nil && t >= s.cur.start && t < s.cur.end {
		return s.cur
	}
	for _, w := range s.closed {
		if t >= w.start && t < w.end {
			return w
		}
	}
	return nil
}

// unseenError aggregates the self-measured unseen error across all of the
// series' live windows (the retained closed ring plus the current window),
// weighting each window by its sample count.
//
// Every insertion produces exactly one unseen-error sample — the sibling
// sub-sketch cross-probe in SelfMendingCMProcessing — so a window's sample
// count is its unseen-sample count, and this weighted mean is the
// sample-weighted mean of every sub-sketch's unseen error across the whole
// series. It is therefore a query-free measure of how occupied the series'
// sub-sketches are: the value is maintained incrementally on insertion and read
// back here without probing any key.
//
// ewma selects the EWMA variant; otherwise the running average. It returns the
// weighted sum and the total weight (so callers can combine series without
// re-walking the windows); divide one by the other for the mean.
func (s *WindowedSeries) unseenError(ewma, relative bool) (weighted float64, total uint64) {
	acc := func(w *TumblingWindow) {
		if w == nil || w.samples == 0 {
			return
		}
		var e float64
		switch {
		case relative && ewma:
			e = w.cms.WeightedAvgEWMARelativeUnseenError()
		case relative:
			e = w.cms.WeightedAvgRelativeUnseenError()
		case ewma:
			e = w.cms.WeightedAvgEWMAUnseenError()
		default:
			e = w.cms.WeightedAvgUnseenError()
		}
		weighted += e * float64(w.samples)
		total += w.samples
	}
	for _, w := range s.closed {
		acc(w)
	}
	acc(s.cur)
	return weighted, total
}

// TumblingWindowManager is the top-level entry point: it routes incoming
// samples to per-series tumbling windows and answers queries against them.
type TumblingWindowManager struct {
	cfg    TumblingConfig
	series map[string]*WindowedSeries
}

// NewTumblingWindowManager validates cfg, fills in defaults and returns a ready
// manager.
func NewTumblingWindowManager(cfg TumblingConfig) (*TumblingWindowManager, error) {
	if cfg.WindowSize <= 0 {
		return nil, errors.New("TumblingWindowManager: WindowSize must be positive")
	}
	if cfg.Row <= 0 {
		return nil, errors.New("TumblingWindowManager: Row must be positive")
	}

	if cfg.InitCol <= 0 {
		return nil, errors.New("TumblingWindowManager: InitCol must be positive")
	}

	// Width clamps: defaults and evenness.
	if cfg.GlobalMinCMSCol <= 1 {
		cfg.GlobalMinCMSCol = CM_MIN_COL_NO
	}
	if cfg.GlobalMinCMSCol%2 != 0 {
		cfg.GlobalMinCMSCol++
	}
	if cfg.MaxCol <= 0 || cfg.MaxCol > 2*CM_COL_NO {
		cfg.MaxCol = 2 * CM_COL_NO
	}
	if cfg.MaxCol%2 != 0 {
		cfg.MaxCol--
	}
	if cfg.GlobalMinCMSCol > cfg.MaxCol {
		return nil, fmt.Errorf("TumblingWindowManager: GlobalMinCMSCol (%d) exceeds MaxCol (%d)", cfg.GlobalMinCMSCol, cfg.MaxCol)
	}

	if cfg.Retain < 0 {
		cfg.Retain = 0
	}
	if cfg.HeavyHitters < 0 {
		cfg.HeavyHitters = 0
	}
	// Segment size of the expandable index scheme. Default to CM_MIN_COL_NO so that
	// callers that don't care about expansion still get a valid (non-zero) value
	// instead of a divide-by-zero deeper in NewCountMinSketch. Round up to an even
	// number because the self-mending sketch splits it across two sub-sketches.
	if cfg.GlobalMinCMSCol <= 0 {
		cfg.GlobalMinCMSCol = CM_MIN_COL_NO
	}
	if cfg.GlobalMinCMSCol%2 != 0 {
		cfg.GlobalMinCMSCol++
	}
	if cfg.TargetError <= 0 {
		cfg.TargetError = 1.0
	}
	if cfg.Weight == nil {
		cfg.Weight = defaultWeightFunc
	}
	if cfg.Key == nil {
		cfg.Key = defaultKeyFunc
	}
	if cfg.Adapt == nil {
		if cfg.TargetRelativeError > 0 {
			cfg.Adapt = relativeTargetErrController{
				target: cfg.TargetRelativeError, growFactor: 2, shrinkBand: 0.25,
			}
		} else {
			cfg.Adapt = targetErrController{
				target: cfg.TargetError, growFactor: 2, shrinkBand: 0.25,
			}
		}
	}

	return &TumblingWindowManager{
		cfg:    cfg,
		series: make(map[string]*WindowedSeries),
	}, nil
}

func (m *TumblingWindowManager) seriesFor(seriesID string) *WindowedSeries {
	s := m.series[seriesID]
	if s == nil {
		s = &WindowedSeries{seriesID: seriesID, cfg: &m.cfg}
		m.series[seriesID] = s
	}
	return s
}

// Insert ingests a Prometheus sample (t, val) for the time series seriesID,
// routing it to the appropriate tumbling window (creating series/windows as
// needed). Late samples are handled per cfg.LatePolicy.
func (m *TumblingWindowManager) Insert(seriesID string, t int64, val float64) error {
	return m.seriesFor(seriesID).insert(t, val)
}

// CurrentWindow returns the open window for seriesID, or false if the series
// has no open window yet.
func (m *TumblingWindowManager) CurrentWindow(seriesID string) (*TumblingWindow, bool) {
	s := m.series[seriesID]
	if s == nil || s.cur == nil {
		return nil, false
	}
	return s.cur, true
}

// Estimate returns the sketch estimate for key in seriesID's current window.
func (m *TumblingWindowManager) Estimate(seriesID, key string) (float64, bool) {
	w, ok := m.CurrentWindow(seriesID)
	if !ok {
		return 0, false
	}
	return w.Estimate(key), true
}

// EstimateAt returns the sketch estimate for key in the window of seriesID that
// contains timestamp t (current or any retained closed window).
func (m *TumblingWindowManager) EstimateAt(seriesID, key string, t int64) (float64, bool) {
	s := m.series[seriesID]
	if s == nil {
		return 0, false
	}
	w := s.windowAt(t)
	if w == nil {
		return 0, false
	}
	return w.Estimate(key), true
}

// TopKAt returns up to k heavy hitters of the window of seriesID that contains
// timestamp t. The bool is false if the series/window is unknown or heavy-hitter
// tracking is disabled. Use SelfMendingSketches.TopK for a range spanning
// multiple windows.
func (m *TumblingWindowManager) TopKAt(seriesID string, k int, t int64) ([]KeyCount, bool) {
	s := m.series[seriesID]
	if s == nil {
		return nil, false
	}
	w := s.windowAt(t)
	if w == nil {
		return nil, false
	}
	return w.TopK(k)
}

// WindowStatsAt returns the self-error stats of the window of seriesID
// containing timestamp t.
func (m *TumblingWindowManager) WindowStatsAt(seriesID string, t int64) (WindowStats, bool) {
	s := m.series[seriesID]
	if s == nil {
		return WindowStats{}, false
	}
	w := s.windowAt(t)
	if w == nil {
		return WindowStats{}, false
	}
	return w.stats(), true
}

// WeightedAvgEWMAUnseenError returns the series-level self-measured unseen error
// for seriesID: the sample-count-weighted mean of the EWMA unseen error across
// the series' retained windows (current + closed ring). It is the per-series
// analog of WindowStats.WeightedAvgEWMAUnseenError and, like it, needs no query
// — the value is accumulated on every insertion. The bool is false if the series
// is unknown or has received no samples.
func (m *TumblingWindowManager) WeightedAvgEWMAUnseenError(seriesID string) (float64, bool) {
	return seriesUnseenError(m.series[seriesID], true, false)
}

// WeightedAvgUnseenError is WeightedAvgEWMAUnseenError using the running-average
// unseen error instead of the EWMA.
func (m *TumblingWindowManager) WeightedAvgUnseenError(seriesID string) (float64, bool) {
	return seriesUnseenError(m.series[seriesID], false, false)
}

// WeightedAvgEWMARelativeUnseenError is the dimensionless counterpart of
// WeightedAvgEWMAUnseenError, normalized by each window's running inserted L1
// mass before the EWMA is updated.
func (m *TumblingWindowManager) WeightedAvgEWMARelativeUnseenError(seriesID string) (float64, bool) {
	return seriesUnseenError(m.series[seriesID], true, true)
}

// WeightedAvgRelativeUnseenError is the running-average relative unseen error.
func (m *TumblingWindowManager) WeightedAvgRelativeUnseenError(seriesID string) (float64, bool) {
	return seriesUnseenError(m.series[seriesID], false, true)
}

// seriesUnseenError returns the sample-weighted mean unseen error for s, or
// (0, false) when s is nil or has no samples.
func seriesUnseenError(s *WindowedSeries, ewma, relative bool) (float64, bool) {
	if s == nil {
		return 0, false
	}
	weighted, total := s.unseenError(ewma, relative)
	if total == 0 {
		return 0, false
	}
	return weighted / float64(total), true
}

// DroppedLate returns how many late samples have been dropped for seriesID.
func (m *TumblingWindowManager) DroppedLate(seriesID string) uint64 {
	s := m.series[seriesID]
	if s == nil {
		return 0
	}
	return s.droppedLate
}

// Free releases the backing arrays of every window across all series back to
// the pool. The manager must not be used after Free.
func (m *TumblingWindowManager) Free() error {
	var firstErr error
	for _, s := range m.series {
		if s.cur != nil {
			if err := s.cur.free(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		for _, w := range s.closed {
			if err := w.free(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// normalizeCol forces col even and clamps it to [MinCol, MaxCol].
func normalizeCol(col int, cfg *TumblingConfig) int {
	if col < cfg.GlobalMinCMSCol {
		col = cfg.GlobalMinCMSCol
	}
	if col > cfg.MaxCol {
		col = cfg.MaxCol
	}
	if col%2 != 0 {
		col++
	}
	if col > cfg.MaxCol {
		col -= 2
	}
	return col
}
