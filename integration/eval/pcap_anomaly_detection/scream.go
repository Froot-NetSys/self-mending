package pcapanomaly

import (
	"sort"
	"time"

	"github.com/froot-netsys/self-mending/baselines/scream"
)

type ScreamConfig struct {
	Window                                              time.Duration
	Rows, InitialWidth, MinWidth, MaxWidth, InitialStep int
	ThresholdBytes                                      float64
	AccuracyLow, AccuracyHigh                           float64
	Retain                                              int
}
type screamWindow struct {
	start      time.Time
	sketch     *scream.CountMinSketch
	candidates map[string]struct{}
	width      int
	precision  float64
}
type ScreamRunner struct {
	cfg                                        ScreamConfig
	policy                                     *scream.WindowPolicy
	current                                    *screamWindow
	windows                                    []*screamWindow
	nextWidth                                  int
	peakCells, liveCells                       uint64
	peakCandidateEntries, liveCandidateEntries int
}

func NewScreamRunner(c ScreamConfig) (*ScreamRunner, error) {
	if c.Retain <= 0 {
		c.Retain = 1
	}
	p := scream.NewWindowPolicy(scream.WindowPolicyConfig{MinWidth: c.MinWidth, MaxWidth: c.MaxWidth, InitialStep: c.InitialStep, AccuracyLow: c.AccuracyLow, AccuracyHigh: c.AccuracyHigh})
	return &ScreamRunner{cfg: c, policy: p, nextWidth: c.InitialWidth}, nil
}
func (r *ScreamRunner) open(t time.Time) error {
	sk, err := scream.NewCountMinSketch(r.cfg.Rows, r.nextWidth, 0x2545f491)
	if err != nil {
		return err
	}
	r.current = &screamWindow{t, sk, make(map[string]struct{}), r.nextWidth, 0}
	r.liveCells += uint64(r.cfg.Rows * r.nextWidth)
	if r.liveCells > r.peakCells {
		r.peakCells = r.liveCells
	}
	return nil
}
func (r *ScreamRunner) Add(e Event) error {
	start := e.Timestamp.Truncate(r.cfg.Window)
	if r.current == nil {
		if err := r.open(start); err != nil {
			return err
		}
	}
	if start.After(r.current.start) {
		r.close()
		if err := r.open(start); err != nil {
			return err
		}
	}
	r.current.sketch.Add(e.SourceIP, float64(e.Bytes))
	if r.current.sketch.Estimate(e.SourceIP) > r.cfg.ThresholdBytes {
		if _, exists := r.current.candidates[e.SourceIP]; !exists {
			r.liveCandidateEntries++
			if r.liveCandidateEntries > r.peakCandidateEntries {
				r.peakCandidateEntries = r.liveCandidateEntries
			}
		}
		r.current.candidates[e.SourceIP] = struct{}{}
	}
	return nil
}
func (r *ScreamRunner) close() {
	if r.current == nil {
		return
	}
	w := r.current
	keys := make([]string, 0, len(w.candidates))
	for key := range w.candidates {
		if w.sketch.Estimate(key) > r.cfg.ThresholdBytes {
			keys = append(keys, key)
		}
	}
	w.precision = scream.EstimateHHPrecision(w.sketch, keys, r.cfg.ThresholdBytes)
	r.nextWidth = r.policy.NextWidth(w.width, w.precision)
	r.windows = append(r.windows, w)
	r.current = nil
	if excess := len(r.windows) - r.cfg.Retain; excess > 0 {
		for _, old := range r.windows[:excess] {
			r.liveCells -= uint64(r.cfg.Rows * old.width)
			r.liveCandidateEntries -= len(old.candidates)
		}
		r.windows = append([]*screamWindow(nil), r.windows[excess:]...)
	}
}
func (r *ScreamRunner) Finalize() { r.close() }

type HHResult struct {
	SourceIP       string
	EstimatedBytes float64
}

func (r *ScreamRunner) HeavyHitters(start, end time.Time) []HHResult {
	var selected []*screamWindow
	candidates := map[string]struct{}{}
	for _, w := range r.windows {
		if w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
			selected = append(selected, w)
			for k := range w.candidates {
				candidates[k] = struct{}{}
			}
		}
	}
	sketches := make([]*scream.CountMinSketch, len(selected))
	for i, w := range selected {
		sketches[i] = w.sketch
	}
	out := []HHResult{}
	for key := range candidates {
		est, err := scream.Merge(sketches, key)
		if err == nil && est > r.cfg.ThresholdBytes {
			out = append(out, HHResult{key, est})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EstimatedBytes > out[j].EstimatedBytes })
	return out
}
func (r *ScreamRunner) Memory() (uint64, uint64, int, int) {
	return r.liveCells, r.peakCells, r.liveCandidateEntries, r.peakCandidateEntries
}

func (r *ScreamRunner) MemoryInRange(start, end time.Time) (counterCells uint64, candidateEntries int) {
	for _, w := range r.windows {
		if w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
			counterCells += uint64(r.cfg.Rows * w.width)
			candidateEntries += len(w.candidates)
		}
	}
	if w := r.current; w != nil && w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
		counterCells += uint64(r.cfg.Rows * w.width)
		candidateEntries += len(w.candidates)
	}
	return counterCells, candidateEntries
}
func (r *ScreamRunner) LastPrecision() (float64, bool) {
	if len(r.windows) == 0 {
		return 0, false
	}
	return r.windows[len(r.windows)-1].precision, true
}
