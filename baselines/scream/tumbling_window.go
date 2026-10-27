package scream

import (
	"errors"
	"fmt"
	"math"
	"strconv"
)

// LatePolicy controls samples older than a series' current window.
type LatePolicy int

const (
	LateDrop LatePolicy = iota
	LateError
)

// KeyFunc maps one time-series sample to the item counted by the HH sketch.
type KeyFunc func(seriesID string, timestamp int64, value float64) string

// WeightFunc returns the non-negative traffic mass contributed by a sample.
type WeightFunc func(seriesID string, timestamp int64, value float64) float64

func defaultKeyFunc(_ string, _ int64, value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func defaultWeightFunc(_ string, _ int64, _ float64) float64 { return 1 }

// TumblingConfig configures independent SCREAM state for every series. Widths
// are columns per row. HHThreshold is theta in SCREAM Section 5.
type TumblingConfig struct {
	WindowSize int64
	Origin     int64
	Rows       int
	Seed       uint64

	InitialWidth int
	MinWidth     int
	MaxWidth     int
	InitialStep  int

	HHThreshold  float64
	AccuracyLow  float64
	AccuracyHigh float64
	Retain       int

	Key        KeyFunc
	Weight     WeightFunc
	LatePolicy LatePolicy
}

// TumblingWindow owns the fixed-width CMS and exact candidate registry for one
// interval. SCREAM's Equation 5 needs the complete set of reported HH
// candidates; a CMS alone cannot enumerate keys, so, like the authors'
// CountMinSketch implementation, this adaptation remembers a key once its
// estimate crosses the threshold on an update. With non-negative updates every
// true HH must cross on one of its own updates. Evaluations must account for
// this auxiliary set separately from sketch counters.
type TumblingWindow struct {
	index      int64
	start      int64
	end        int64
	sketch     *CountMinSketch
	candidates map[string]struct{}
	samples    uint64
	closed     bool
	precision  float64
}

func (w *TumblingWindow) Index() int64        { return w.index }
func (w *TumblingWindow) Start() int64        { return w.start }
func (w *TumblingWindow) End() int64          { return w.end }
func (w *TumblingWindow) Samples() uint64     { return w.samples }
func (w *TumblingWindow) Width() int          { return w.sketch.Cols() }
func (w *TumblingWindow) Precision() float64  { return w.precision }
func (w *TumblingWindow) CandidateCount() int { return len(w.candidates) }
func (w *TumblingWindow) Estimate(key string) float64 {
	return w.sketch.Estimate(key)
}

// DetectedKeys returns retained candidates whose current estimates exceed the
// threshold. It returns a new slice without exposing the candidate registry.
func (w *TumblingWindow) DetectedKeys(threshold float64) []string {
	return w.detectedKeys(threshold)
}

// CurrentPrecision estimates HH precision from the window's current counters
// and detected candidates without closing the window or updating its policy.
func (w *TumblingWindow) CurrentPrecision(threshold float64) float64 {
	return EstimateHHPrecision(w.sketch, w.detectedKeys(threshold), threshold)
}

func (w *TumblingWindow) insert(key string, delta float64, threshold float64) {
	if w.sketch.addAndEstimate(key, delta) > threshold {
		w.candidates[key] = struct{}{}
	}
	w.samples++
}

func (w *TumblingWindow) detectedKeys(threshold float64) []string {
	keys := make([]string, 0, len(w.candidates))
	for key := range w.candidates {
		if w.sketch.Estimate(key) > threshold {
			keys = append(keys, key)
		}
	}
	return keys
}

// WindowedSeries is the per-series feedback loop: close the current window,
// estimate its HH precision with SCREAM Equation 5, update only this series'
// policy, then open the next window with the chosen width.
type WindowedSeries struct {
	seriesID      string
	cfg           *TumblingConfig
	policy        *WindowPolicy
	current       *TumblingWindow
	closed        []*TumblingWindow
	nextWidth     int
	lastPrecision float64
	hasPrecision  bool
	droppedLate   uint64
}

func (s *WindowedSeries) windowIndex(timestamp int64) int64 {
	delta := timestamp - s.cfg.Origin
	index := delta / s.cfg.WindowSize
	if delta < 0 && delta%s.cfg.WindowSize != 0 {
		index--
	}
	return index
}

func (s *WindowedSeries) openWindow(index int64, width int) error {
	width = clampWidth(width, s.cfg.MinWidth, s.cfg.MaxWidth)
	sketch, err := NewCountMinSketch(s.cfg.Rows, width, s.cfg.Seed)
	if err != nil {
		return err
	}
	start := s.cfg.Origin + index*s.cfg.WindowSize
	s.current = &TumblingWindow{
		index:      index,
		start:      start,
		end:        start + s.cfg.WindowSize,
		sketch:     sketch,
		candidates: make(map[string]struct{}),
	}
	return nil
}

func (s *WindowedSeries) closeCurrent() {
	if s.current == nil {
		return
	}
	w := s.current
	w.closed = true
	w.precision = w.CurrentPrecision(s.cfg.HHThreshold)
	s.lastPrecision, s.hasPrecision = w.precision, true
	s.nextWidth = s.policy.NextWidth(w.Width(), w.precision)
	s.closed = append(s.closed, w)
	if excess := len(s.closed) - s.cfg.Retain; excess > 0 {
		s.closed = append([]*TumblingWindow(nil), s.closed[excess:]...)
	}
	s.current = nil
}

func (s *WindowedSeries) insert(timestamp int64, value float64) error {
	weight := s.cfg.Weight(s.seriesID, timestamp, value)
	if weight < 0 || math.IsNaN(weight) || math.IsInf(weight, 0) {
		return errors.New("scream: WeightFunc returned a negative or non-finite value")
	}
	key := s.cfg.Key(s.seriesID, timestamp, value)
	index := s.windowIndex(timestamp)
	switch {
	case s.current == nil:
		width := s.cfg.InitialWidth
		if s.nextWidth != 0 {
			width = s.nextWidth
		}
		if err := s.openWindow(index, width); err != nil {
			return err
		}
	case index > s.current.index:
		s.closeCurrent()
		if err := s.openWindow(index, s.nextWidth); err != nil {
			return err
		}
	case index < s.current.index:
		s.droppedLate++
		if s.cfg.LatePolicy == LateError {
			return fmt.Errorf("scream: late sample timestamp=%d for series %q", timestamp, s.seriesID)
		}
		return nil
	}

	s.current.insert(key, weight, s.cfg.HHThreshold)
	return nil
}

func (s *WindowedSeries) windowAt(timestamp int64) *TumblingWindow {
	index := s.windowIndex(timestamp)
	if s.current != nil && s.current.index == index {
		return s.current
	}
	for i := len(s.closed) - 1; i >= 0; i-- {
		if s.closed[i].index == index {
			return s.closed[i]
		}
	}
	return nil
}

// TumblingWindowManager routes samples into independent per-series SCREAM
// feedback loops. There is no shared capacity or cross-series controller.
type TumblingWindowManager struct {
	cfg    TumblingConfig
	series map[string]*WindowedSeries
}

func NewTumblingWindowManager(cfg TumblingConfig) (*TumblingWindowManager, error) {
	if cfg.WindowSize <= 0 || cfg.Rows <= 0 || cfg.InitialWidth <= 0 {
		return nil, errors.New("scream: WindowSize, Rows, and InitialWidth must be positive")
	}
	if cfg.MinWidth <= 0 {
		cfg.MinWidth = 1
	}
	if cfg.MaxWidth == 0 {
		cfg.MaxWidth = cfg.InitialWidth * 2
	}
	if cfg.MaxWidth < cfg.MinWidth || cfg.InitialWidth < cfg.MinWidth || cfg.InitialWidth > cfg.MaxWidth {
		return nil, errors.New("scream: widths must satisfy MinWidth <= InitialWidth <= MaxWidth")
	}
	if cfg.HHThreshold < 0 || cfg.AccuracyLow < 0 || cfg.AccuracyHigh > 1 || cfg.AccuracyLow > cfg.AccuracyHigh {
		return nil, errors.New("scream: invalid HH or accuracy threshold")
	}
	if cfg.Retain < 0 {
		return nil, errors.New("scream: Retain must be non-negative")
	}
	if cfg.Key == nil {
		cfg.Key = defaultKeyFunc
	}
	if cfg.Weight == nil {
		cfg.Weight = defaultWeightFunc
	}
	return &TumblingWindowManager{cfg: cfg, series: make(map[string]*WindowedSeries)}, nil
}

func (m *TumblingWindowManager) seriesFor(seriesID string) *WindowedSeries {
	if series := m.series[seriesID]; series != nil {
		return series
	}
	series := &WindowedSeries{
		seriesID: seriesID,
		cfg:      &m.cfg,
		policy: NewWindowPolicy(WindowPolicyConfig{
			MinWidth: m.cfg.MinWidth, MaxWidth: m.cfg.MaxWidth,
			AccuracyLow: m.cfg.AccuracyLow, AccuracyHigh: m.cfg.AccuracyHigh,
			InitialStep: m.cfg.InitialStep,
		}),
	}
	m.series[seriesID] = series
	return series
}

func (m *TumblingWindowManager) Insert(seriesID string, timestamp int64, value float64) error {
	return m.seriesFor(seriesID).insert(timestamp, value)
}

func (m *TumblingWindowManager) CurrentWindow(seriesID string) (*TumblingWindow, bool) {
	series := m.series[seriesID]
	if series == nil || series.current == nil {
		return nil, false
	}
	return series.current, true
}

func (m *TumblingWindowManager) WindowAt(seriesID string, timestamp int64) (*TumblingWindow, bool) {
	series := m.series[seriesID]
	if series == nil {
		return nil, false
	}
	w := series.windowAt(timestamp)
	return w, w != nil
}

func (m *TumblingWindowManager) LastPrecision(seriesID string) (float64, bool) {
	series := m.series[seriesID]
	if series == nil || !series.hasPrecision {
		return 0, false
	}
	return series.lastPrecision, true
}

func (m *TumblingWindowManager) DroppedLate(seriesID string) uint64 {
	if series := m.series[seriesID]; series != nil {
		return series.droppedLate
	}
	return 0
}
