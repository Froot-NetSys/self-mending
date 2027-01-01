package pcapanomaly

import (
	"fmt"
	"math"
	"sort"
	"time"

	sm "github.com/froot-netsys/self-mending"
)

type SketchPolicy string

const (
	PolicyFixed       SketchPolicy = "fixed-cms"
	PolicySelfMending SketchPolicy = "self-mending"
	PolicyTrueError   SketchPolicy = "true-error"
	PolicyIMC21       SketchPolicy = "imc21"
	PolicyIMC21Hybrid SketchPolicy = "imc21-hybrid"
)

type SketchConfig struct {
	Policy                                 SketchPolicy
	Window                                 time.Duration
	Rows, InitialWidth, MinWidth, MaxWidth int
	SubSketches                            int
	MinSubSketchWidth                      int
	ControllerTopK                         int
	ControllerQuantile                     float64
	IMC21Delta                             float64
	CandidateCapacity                      int
	Retain                                 int
	TargetError                            float64
	RelativeErrorTarget                    float64
}

type sketchWindow struct {
	start   time.Time
	width   int
	plain   *plainCMS
	self    *sm.SelfMendingCountMinSketch
	hh      *sm.TopKHeap
	truth   map[string]uint64
	samples uint64
	bytes   uint64
}

func (w *sketchWindow) add(key string, n uint64) {
	delta := float64(n)
	if w.plain != nil {
		w.plain.add(key, delta)
	} else {
		w.self.SelfMendingCMProcessing(key, delta)
	}
	if w.truth != nil {
		w.truth[key] += n
	}
	w.samples++
	w.bytes += n
	w.hh.Offer(key, w.estimate(key))
}
func (w *sketchWindow) estimate(key string) float64 {
	if w.plain != nil {
		return w.plain.estimate(key)
	}
	return w.self.EstimateString(key)
}
func (w *sketchWindow) free() {
	if w.self != nil {
		_ = w.self.FreeCountSketch()
	}
}

// SketchRunner evaluates one predeclared group-by: key=src_ip and
// weight=packet wire bytes. It cannot answer arbitrary later regrouping.
type SketchRunner struct {
	cfg                                  SketchConfig
	current                              *sketchWindow
	windows                              []*sketchWindow
	nextWidth                            int
	peakCells, liveCells                 uint64
	peakCandidateEntries, liveCandidates int
	lastControllerSignal                 float64
}

func NewSketchRunner(cfg SketchConfig) (*SketchRunner, error) {
	if cfg.Window <= 0 || cfg.Rows <= 0 || cfg.InitialWidth <= 0 || cfg.CandidateCapacity <= 0 {
		return nil, fmt.Errorf("invalid sketch configuration")
	}
	switch cfg.Policy {
	case PolicyFixed, PolicySelfMending, PolicyTrueError, PolicyIMC21, PolicyIMC21Hybrid:
	default:
		return nil, fmt.Errorf("unknown sketch policy %q", cfg.Policy)
	}
	if cfg.MinWidth <= 0 {
		cfg.MinWidth = 8
	}
	if cfg.SubSketches <= 0 {
		cfg.SubSketches = 2
	}
	if cfg.MinSubSketchWidth <= 0 {
		cfg.MinSubSketchWidth = 1
	}
	if cfg.ControllerTopK <= 0 {
		cfg.ControllerTopK = 5
	}
	if cfg.ControllerQuantile <= 0 || cfg.ControllerQuantile > 1 {
		cfg.ControllerQuantile = 0.95
	}
	if cfg.IMC21Delta <= 0 || cfg.IMC21Delta >= 1 || math.IsNaN(cfg.IMC21Delta) {
		cfg.IMC21Delta = 0.05
	}
	if cfg.Policy == PolicySelfMending || cfg.Policy == PolicyTrueError {
		requiredMin := cfg.SubSketches * cfg.MinSubSketchWidth
		if cfg.MinWidth < requiredMin {
			cfg.MinWidth = requiredMin
		}
		if cfg.InitialWidth < cfg.MinWidth {
			return nil, fmt.Errorf("self-mending initial width %d is below minimum total width %d", cfg.InitialWidth, cfg.MinWidth)
		}
		if cfg.InitialWidth%cfg.SubSketches != 0 || cfg.MinWidth%cfg.SubSketches != 0 {
			return nil, fmt.Errorf("self-mending widths must be divisible by %d subsketches", cfg.SubSketches)
		}
		if cfg.MaxWidth > 0 && cfg.MaxWidth%cfg.SubSketches != 0 {
			return nil, fmt.Errorf("self-mending maximum width must be divisible by %d subsketches", cfg.SubSketches)
		}
	}
	if cfg.MaxWidth < cfg.InitialWidth {
		cfg.MaxWidth = cfg.InitialWidth
	}
	if cfg.TargetError <= 0 {
		cfg.TargetError = 1
	}
	if cfg.Retain <= 0 {
		cfg.Retain = 1
	}
	return &SketchRunner{cfg: cfg, nextWidth: cfg.InitialWidth}, nil
}

func (r *SketchRunner) Add(e Event) error {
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
	before := r.current.hh.Len()
	r.current.add(e.SourceIP, e.Bytes)
	r.liveCandidates += r.current.hh.Len() - before
	if r.liveCandidates > r.peakCandidateEntries {
		r.peakCandidateEntries = r.liveCandidates
	}
	return nil
}

func (r *SketchRunner) open(start time.Time) error {
	w := &sketchWindow{start: start, width: r.nextWidth, hh: sm.NewTopKHeap(r.cfg.CandidateCapacity)}
	if r.cfg.Policy == PolicyTrueError {
		w.truth = make(map[string]uint64)
	}
	var err error
	if r.cfg.Policy == PolicyFixed || r.cfg.Policy == PolicyIMC21 || r.cfg.Policy == PolicyIMC21Hybrid {
		w.plain, err = newPlainCMS(r.cfg.Rows, r.nextWidth, 0x91e10da5)
	} else {
		width := r.nextWidth
		segment := r.cfg.SubSketches
		sk, e := sm.NewSelfMeasuringCountMinSketchWithSubSketches(r.cfg.Rows, width, r.cfg.SubSketches, 0x91e10da5, 0xa0761d65, segment)
		err = e
		w.self = &sk
		w.width = width
	}
	if err != nil {
		return err
	}
	r.current = w
	cells := uint64(r.cfg.Rows * w.width)
	r.liveCells += cells
	if r.liveCells > r.peakCells {
		r.peakCells = r.liveCells
	}
	return nil
}

func multiple(n, divisor int) int {
	if divisor <= 1 || n%divisor == 0 {
		return n
	}
	return n + divisor - n%divisor
}

func (r *SketchRunner) close() {
	if r.current == nil {
		return
	}
	w := r.current
	r.windows = append(r.windows, w)
	r.current = nil
	if excess := len(r.windows) - r.cfg.Retain; excess > 0 {
		for _, old := range r.windows[:excess] {
			r.liveCells -= uint64(r.cfg.Rows * old.width)
			r.liveCandidates -= old.hh.Len()
			old.free()
		}
		r.windows = append([]*sketchWindow(nil), r.windows[excess:]...)
	}
	if r.cfg.Policy == PolicyFixed || r.cfg.Policy == PolicyIMC21 {
		return
	}
	errSignal := 0.0
	if w.self != nil {
		errSignal = w.self.WeightedAvgUnseenError()
	}
	// MAWI inserts packet bytes as weights. The library's built-in relative
	// method divides by insertion count and is therefore dimensionally wrong
	// for this workload. Normalize its running-average unseen byte error by
	// the exact byte mass instead. This is an average, not an EWMA.
	relativeSignal := 0.0
	if r.cfg.Policy == PolicyIMC21Hybrid {
		bound, err := w.plain.imc21ErrorBound(r.cfg.IMC21Delta)
		if err == nil {
			errSignal = bound
			if w.bytes > 0 {
				relativeSignal = bound / float64(w.bytes)
			}
		}
	} else {
		relativeSignal = topKControllerRelativeSignal(w, r.cfg.ControllerTopK, r.cfg.ControllerQuantile, r.cfg.CandidateCapacity)
	}
	if r.cfg.Policy == PolicyTrueError && len(w.truth) > 0 {
		errSignal, relativeSignal = trueTopKError(w, r.cfg.ControllerTopK)
	}
	target, signal := r.cfg.TargetError, errSignal
	if r.cfg.RelativeErrorTarget > 0 {
		target = r.cfg.RelativeErrorTarget
		signal = relativeSignal
	}
	r.lastControllerSignal = signal
	factor := signal / target
	if factor < 0.25 {
		factor = 0.25
	}
	if factor > 4 {
		factor = 4
	}
	next := multiple(int(float64(w.width)*factor), r.cfg.SubSketches)
	if next < r.cfg.MinWidth {
		next = multiple(r.cfg.MinWidth, r.cfg.SubSketches)
	}
	if next > r.cfg.MaxWidth {
		next = r.cfg.MaxWidth
	}
	r.nextWidth = next
}

// topKControllerRelativeSignal conditions the self-measured collision signal on
// the keys currently ranked highest by the sketch. EstimateStringWithUnseenError
// returns the running-average unseen error of the key's home subsketch, so a
// high quantile is intentionally used instead of allowing low-collision
// candidates to wash out the risky subsketches. When the bounded candidate
// heap is full, its minimum score is also a conservative uncertainty floor:
// candidate separation is not trustworthy while the possible excluded-key
// mass exceeds the target.
func topKControllerRelativeSignal(w *sketchWindow, k int, quantile float64, candidateCapacity int) float64 {
	if w == nil || w.self == nil || w.bytes == 0 || k <= 0 {
		return 0
	}
	candidates := w.hh.Snapshot()
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Count != candidates[j].Count {
			return candidates[i].Count > candidates[j].Count
		}
		return candidates[i].Key < candidates[j].Key
	})
	if len(candidates) > k {
		candidates = candidates[:k]
	}
	errors := make([]float64, 0, len(candidates))
	for _, candidate := range candidates {
		_, unseen := w.self.EstimateStringWithUnseenError(candidate.Key)
		errors = append(errors, unseen/float64(w.bytes))
	}
	if len(errors) == 0 {
		return 0
	}
	sort.Float64s(errors)
	index := int(math.Ceil(quantile*float64(len(errors)))) - 1
	if index < 0 {
		index = 0
	}
	signal := errors[index]
	if len(candidates) > 0 && w.hh.Len() >= candidateCapacity {
		allCandidates := w.hh.Snapshot()
		boundary := allCandidates[0].Count
		for _, candidate := range allCandidates[1:] {
			if candidate.Count < boundary {
				boundary = candidate.Count
			}
		}
		candidateUncertainty := boundary / float64(w.bytes)
		if candidateUncertainty > signal {
			signal = candidateUncertainty
		}
	}
	return signal
}

// trueTopKError is the oracle counterpart of the heavy-key frequency metric.
// It queries the CMS for the exact true top-k keys; candidate discovery is
// evaluated separately as precision/recall.
func trueTopKError(w *sketchWindow, k int) (absolute, relative float64) {
	if w == nil || len(w.truth) == 0 || w.bytes == 0 || k <= 0 {
		return 0, 0
	}
	type keyCount struct {
		key string
		n   uint64
	}
	top := make([]keyCount, 0, len(w.truth))
	for key, n := range w.truth {
		top = append(top, keyCount{key, n})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].n != top[j].n {
			return top[i].n > top[j].n
		}
		return top[i].key < top[j].key
	})
	if len(top) > k {
		top = top[:k]
	}
	for _, item := range top {
		absolute += math.Abs(w.estimate(item.key) - float64(item.n))
	}
	absolute /= float64(len(top))
	return absolute, absolute / float64(w.bytes)
}

func (r *SketchRunner) Finalize() { r.close() }

type SketchTopK struct {
	SourceIP string
	Bytes    float64
}

func (r *SketchRunner) TopK(k int, start, end time.Time) []SketchTopK {
	candidates := make(map[string]struct{})
	for _, w := range r.windows {
		if !w.start.Before(end) || !w.start.Add(r.cfg.Window).After(start) {
			continue
		}
		for _, key := range w.hh.Keys() {
			candidates[key] = struct{}{}
		}
	}
	out := make([]SketchTopK, 0, len(candidates))
	for key := range candidates {
		var n float64
		for _, w := range r.windows {
			if w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
				n += w.estimate(key)
			}
		}
		out = append(out, SketchTopK{key, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].SourceIP < out[j].SourceIP
	})
	if len(out) > k {
		out = out[:k]
	}
	return out
}

// EstimateKeys queries exactly the supplied keys without consulting the
// sketch's candidate registry. This is the correct path for frequency error
// on oracle-selected heavy or random keys.
func (r *SketchRunner) EstimateKeys(keys []string, start, end time.Time) []SketchTopK {
	out := make([]SketchTopK, 0, len(keys))
	for _, key := range keys {
		var estimate float64
		for _, w := range r.windows {
			if w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
				estimate += w.estimate(key)
			}
		}
		if w := r.current; w != nil && w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
			estimate += w.estimate(key)
		}
		out = append(out, SketchTopK{SourceIP: key, Bytes: estimate})
	}
	return out
}

// Memory reports allocated counter cells and actual live/peak heap entries.
// Candidate capacity remains available from SketchConfig; entries stay
// separate from counters because key/runtime overhead is implementation-specific.
func (r *SketchRunner) Memory() (totalCells, peakCells uint64, candidateEntries, peakCandidateEntries int) {
	return r.liveCells, r.peakCells, r.liveCandidates, r.peakCandidateEntries
}

// ControllerSignal reports the most recently closed window's signal in the
// same units as the configured target.
func (r *SketchRunner) ControllerSignal() float64 { return r.lastControllerSignal }

// NextWidth reports the width selected for the next tumbling window.
func (r *SketchRunner) NextWidth() int { return r.nextWidth }

// MemoryInRange reports exact counter cells and candidate entries belonging
// to windows that overlap [start,end). It excludes retained history and the
// in-flight window when they are outside the query.
func (r *SketchRunner) MemoryInRange(start, end time.Time) (counterCells uint64, candidateEntries int) {
	for _, w := range r.windows {
		if w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
			counterCells += uint64(r.cfg.Rows * w.width)
			candidateEntries += w.hh.Len()
		}
	}
	if w := r.current; w != nil && w.start.Before(end) && w.start.Add(r.cfg.Window).After(start) {
		counterCells += uint64(r.cfg.Rows * w.width)
		candidateEntries += w.hh.Len()
	}
	return counterCells, candidateEntries
}

func (r *SketchRunner) Close() {
	if r.current != nil {
		r.current.free()
	}
	for _, w := range r.windows {
		w.free()
	}
	r.current = nil
	r.windows = nil
}
