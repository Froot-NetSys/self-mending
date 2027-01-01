package sketchcache

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	sm "github.com/froot-netsys/self-mending"
	"github.com/prometheus/prometheus/model/labels"
)

// defaultTopKInitCol is the starting width of a shared per-metric sketch. It
// is wider than the per-series default because one sketch holds a key per
// *group* of the metric, not per distinct sample value of one series -- and
// with no GroupBy configured a group is a whole series, so the key count is
// the metric's cardinality.
const defaultTopKInitCol = 1024

// TopKQuery describes `topk(K, sum by(Grouping)/without(Grouping) (Func(Metric{Matchers}[RangeMS])))`,
// engine/dialect-agnostic: a caller with a parsed PromQL or MetricsQL AST
// builds one of these to ask Cache.TopK/Cache.TopKCanAnswer whether and how
// the shared per-metric sketch can answer it.
//
// The degenerate forms `topk(K, sum(rollup(m[W])))` (Agg=true, Grouping=nil:
// one group) and `topk(K, rollup(m[W]))` (Agg=false: no aggregation, each
// series its own group) are both expressible here, matching Prometheus's own
// aggregation semantics (see groupLabels in topk_query.go).
type TopKQuery struct {
	Metric   string            // the metric name selecting the bucket
	Func     string            // the inner rollup: "sum_over_time" or "count_over_time"
	RangeMS  int64             // the inner rollup's range
	Matchers []*labels.Matcher // matchers on the inner selector, excluding __name__

	K        int
	Agg      bool     // a sum(...)/sum by(...)/sum without(...) wraps the rollup
	Grouping []string // the by/without label list; meaningless if !Agg
	Without  bool
}

// topkIndex answers heavy-hitter queries -- `topk(k, sum by (l) (F(m[W])))` --
// from ONE self-mending sketch per (metric, window), not per series, so
// TumblingWindowManager can't host it. The query shape is TopKQuery, so it
// carries no dependency on any PromQL classifier.
type topkIndex struct {
	cfg   topkConfig
	adapt sm.AdaptPolicy
	// aligned and initStep drive the aligned controller (cfg.AlignedEWMA).
	aligned  alignedController
	initStep int

	mu      sync.RWMutex
	buckets map[string]*topkBucket
}

// topkConfig configures the shared per-metric sketches. Row/Retain/WindowMS
// mirror the per-series tier so a window the sketch covers there is covered here.
type topkConfig struct {
	WindowMS    int64
	Retain      int
	Row         int
	InitCol     int
	MinCol      int // == GlobalMinCMSCol: lower width clamp and index segment size
	MaxCol      int
	TargetError float64
	Adapt       string
	Seed        uint64
	SplitSeed   uint32

	// Rollup is what the sketches accumulate, and therefore which topk they answer.
	Rollup hhMetric

	// GroupBy maps a metric name to the labels its sketch keys are built from,
	// sorted and free of __name__. A metric absent from the map is keyed by full
	// series identity.
	GroupBy map[string][]string

	// HeavyHitters is the per-window heap capacity. When > 0, a metric that also
	// has a GroupBy entry tracks its top keys in a bounded heap instead of a full
	// key registry: O(HeavyHitters) per window rather than O(distinct keys).
	HeavyHitters int
	// HeavyHittersRanges lets heaps answer multi-window ranges from the
	// union of the covered windows' heaps (Config.TopKHeavyHittersRanges).
	HeavyHittersRanges bool
	// Threshold, when > 0, replaces the heaps with threshold-admitted
	// candidate sets (Config.TopKThreshold).
	Threshold float64

	// FixedCMS makes every window a plain Count-Min sketch of width InitCol
	// (see cmsSubSketches); MinCol/MaxCol/TargetError/Adapt are then ignored.
	FixedCMS bool
	// AlignedEWMA selects the aligned hashing scheme and its width
	// controller (see Config.TopKController); Adapt is then ignored.
	AlignedEWMA bool
	// SubSketches is how many sub-sketches a self-mending window splits
	// into (Config.TopKSubSketches).
	SubSketches       int
	ControllerMinCols int // see Config.TopKControllerMinCols
	// ControllerShrinkHold and ControllerGrowCap damp the aligned
	// controller (Config.TopKControllerShrinkHold / TopKControllerGrowCap).
	ControllerShrinkHold int
	ControllerGrowCap    float64
	// ControllerJump and ControllerJumpExp: see Config.TopKControllerJump
	// and TopKControllerJumpExp.
	ControllerJump, ControllerJumpExp float64
	// ControllerPolicy and ControllerFreeShrink: see Config.TopKControllerPolicy
	// and TopKControllerFreeShrink.
	ControllerPolicy     string
	ControllerFreeShrink bool
}

func (i *topkIndex) grouping(metric string) ([]string, bool) {
	names, ok := i.cfg.GroupBy[metric]
	return names, ok
}

// usesHeapFor reports whether a metric's windows track heavy hitters.
func (i *topkIndex) usesHeapFor(metric string) bool {
	if i.cfg.HeavyHitters <= 0 && i.cfg.Threshold <= 0 {
		return false
	}
	_, configured := i.grouping(metric)
	return configured
}

// encodeKey renders the sketch key of one sample. It uses
// length-prefixed framing because a separator byte isn't safe.
func (i *topkIndex) encodeKey(metric string, lset labels.Labels) string {
	names, ok := i.grouping(metric)
	if !ok {
		return lset.String()
	}
	if len(names) == 1 {
		return lset.Get(names[0])
	}
	var b strings.Builder
	var n [binary.MaxVarintLen64]byte
	for _, name := range names {
		v := lset.Get(name)
		b.Write(n[:binary.PutUvarint(n[:], uint64(len(v)))])
		b.WriteString(v)
	}
	return b.String()
}

// decodeKey rebuilds the label set a configured key was encoded from.
func (i *topkIndex) decodeKey(metric, key string) labels.Labels {
	names, ok := i.grouping(metric)
	if !ok {
		return labels.EmptyLabels()
	}
	b := labels.NewScratchBuilder(len(names))
	if len(names) == 1 {
		if key != "" {
			b.Add(names[0], key)
		}
		b.Sort()
		return b.Labels()
	}
	rest := key
	for _, name := range names {
		size, n := binary.Uvarint([]byte(rest))
		if n <= 0 || uint64(len(rest)-n) < size {
			return labels.EmptyLabels()
		}
		v := rest[n : n+int(size)]
		rest = rest[n+int(size):]
		if v != "" {
			b.Add(name, v)
		}
	}
	b.Sort()
	return b.Labels()
}

// keyLabels reduces a series to the label set its sketch key is built from,
// for the buckets that keep a key registry.
func (i *topkIndex) keyLabels(metric string, lset labels.Labels) labels.Labels {
	names, ok := i.grouping(metric)
	if !ok {
		return lset
	}
	b := labels.NewScratchBuilder(len(names))
	for _, n := range names {
		if v := lset.Get(n); v != "" {
			b.Add(n, v)
		}
	}
	b.Sort()
	return b.Labels()
}

// topkWindow is one [start, end) bucket, in cache time (see cacheTime),
// owning ONE shared sketch per ranking metric, alongside the exact scalars
// behind the error envelope.
type topkWindow struct {
	index      int64
	start, end int64
	samples    uint64
	absMass    float64
	cms        sm.SelfMendingCountMinSketch
	step       int          // aligned layout step (aligned controller only)
	hh         *sm.TopKHeap // nil when the bucket uses a key registry or threshold sets instead
	// above holds, for a threshold bucket (Config.TopKThreshold), every key
	// whose running estimate in this window reached the threshold at one of
	// its inserts, in admission order (aboveKeys). nil otherwise.
	above     map[string]struct{}
	aboveKeys []string

	// keys is every key this window inserted, in first-seen order, nil when
	// the bucket tracks heavy hitters instead (see topkIndex.usesHeapFor). A
	// query's candidates are the keys of the windows it covers, so a key
	// last seen in an evicted window costs nothing. The entries are the
	// bucket's, shared by every window holding the key. keys is append-only,
	// so a query can keep reading the prefix it copied under the bucket lock
	// after releasing it.
	keys []*topkKey
	// hasID is a bitset over topkKey.id of the keys in keys, for a point
	// query's never-seen check.
	hasID []uint64
}

func (w *topkWindow) addKey(k *topkKey) {
	w.keys = append(w.keys, k)
	word := int(k.id / 64)
	if word >= len(w.hasID) {
		w.hasID = append(w.hasID, make([]uint64, word+1-len(w.hasID))...)
	}
	w.hasID[word] |= 1 << (k.id % 64)
}

func (w *topkWindow) hasKeyID(id uint32) bool {
	word := int(id / 64)
	return word < len(w.hasID) && w.hasID[word]&(1<<(id%64)) != 0
}

// topkBucket is the tumbling-window ring of one metric; its windows share one cursor.
//
// mu guards every field, and the current window's sketch and heap. A closed
// window is never written again, so a query may keep reading one after
// releasing mu (see withRange).
type topkBucket struct {
	mu      sync.Mutex
	cur     *topkWindow
	closed  []*topkWindow // oldest first, len <= cfg.Retain
	nextCol int           // adapted width for the next window to open
	// nextStep is the aligned layout step of the next window to open (the
	// aligned controller only); hasNextStep is false before the first close.
	nextStep    int
	hasNextStep bool
	// belowRun counts the consecutive closed windows whose measured error
	// was below the aligned controller's shrink band (its shrinkHold).
	belowRun    int
	droppedLate uint64
	negatives   uint64 // samples with v < 0; they void the heap's monotonicity
	heap        bool   // windows track heavy hitters, not every key (see topkIndex.usesHeapFor)

	// keys holds one entry per key some retained window inserted; windows
	// point at these entries rather than copying them. nil when the bucket
	// tracks heavy hitters.
	keys map[string]*topkKey
	// freeIDs are topkKey ids no entry holds; nextID is the next unused one.
	freeIDs []uint32
	nextID  uint32
	// keyBytes estimates the memory of keys' entries (see MemoryUsage).
	keyBytes int64
}

// newKeyID returns a dense id for a new key entry, reusing a freed one. A
// freed id is in no retained window's hasID, since its entry left only
// when no retained window held it.
func (b *topkBucket) newKeyID() uint32 {
	if n := len(b.freeIDs); n > 0 {
		id := b.freeIDs[n-1]
		b.freeIDs = b.freeIDs[:n-1]
		return id
	}
	b.nextID++
	return b.nextID - 1
}

// topkKey is one sketch key and the labels it was built from. key and labels
// never change, so a query reads them without the bucket lock.
type topkKey struct {
	key    string
	labels labels.Labels

	// lastWindow is the index of the newest window that inserted the key,
	// and id its index in the windows' hasID bitsets. Guarded by the bucket
	// lock; queries never read them.
	lastWindow int64
	id         uint32
}

// bytes estimates the memory of k's registry entry: the entry and its map
// slot, the key string, and the labels' data.
func (k *topkKey) bytes() int64 {
	return keyEntryBytes + int64(len(k.key)) + int64(k.labels.ByteSize())
}

func (b *topkBucket) usesHeap() bool { return b.heap }

// TopKStats describes the sketch view a query ran against -- returned
// alongside a Cache.TopK answer so a caller can report accuracy annotations
// (unseen error, theoretical envelope, candidate source).
type TopKStats struct {
	Sketch  string  // SketchSelfMending or SketchCMS
	SubCol  int     // per-sub-sketch width (the whole width for cms); epsilon = e/subCol
	Epsilon float64 // theoretical relative error factor of the widest covered window
	// Unseen is the measured unseen error of the answer's estimates: each
	// covered window's sample-weighted EWMA unseen error, summed over the
	// windows, since a range estimate sums the windows' estimates and so
	// their overestimates. For one window it is that window's value.
	// Always 0 for cms.
	Unseen  float64
	Samples uint64  // L1 mass of the count estimator (one insertion per sample)
	AbsMass float64 // L1 mass of the sum estimator (sum of |value|)
	Windows int
	// Cells is the covered windows' Count-Min counters, summed: in the
	// aligned layout rows differ in width, so Cells / Row, not SubCol, is a
	// window's mean total width.
	Cells int
	Row   int // hash rows per sketch
	// DroppedLate is the bucket's lifetime count of late samples. Non-zero
	// means some mass never reached the sketch, so estimates may fall
	// *below* the truth.
	DroppedLate uint64
	// Negatives is the bucket's lifetime count of negative samples. Non-zero
	// voids Count-Min's one-sided error and the heap's monotonic-admission
	// argument.
	Negatives uint64
	// FromHeap records whether the candidate keys came from the per-window
	// heavy-hitter heaps rather than a full key registry.
	FromHeap bool
	Metric   hhMetric
	// epsSamples and epsAbsMass are sum over the covered windows of the
	// window's epsilon times its L1 mass (count, sum estimator): the
	// Count-Min bound of a range estimate summing the windows' estimates.
	epsSamples, epsAbsMass float64
}

// L1 is the L1 mass ||a||_1 of the estimator fn reads. The shared sketch
// accumulates it over *every* series of the metric, not just the ones a
// query selects -- that whole mass is what collides into a probed cell.
func (s TopKStats) L1(fn string) float64 {
	if fn == "count_over_time" {
		return float64(s.Samples)
	}
	return s.AbsMass
}

// Envelope bounds the absolute overshoot of a group formed by summing
// nSeries per-series estimates over the covered windows: per series, the sum
// over the windows of e/width x the window's L1 mass. With one window, or
// equal widths, that is Epsilon x L1(fn).
func (s TopKStats) Envelope(fn string, nSeries int) float64 {
	if s.epsSamples == 0 && s.epsAbsMass == 0 {
		return float64(nSeries) * s.Epsilon * s.L1(fn) // stats not built by windowStats
	}
	m := s.epsAbsMass
	if fn == "count_over_time" {
		m = s.epsSamples
	}
	return float64(nSeries) * m
}

// topkView is a read-only view of the sketches covering a query range.
type topkView struct {
	sketches  []sm.SelfMendingCountMinSketch
	merged    sm.SelfMendingCountMinSketch
	useMerged bool
	// curClone is the copy of the still-open window's sketch in sketches,
	// which the view owns; hasCurClone is false when the range has no open window.
	curClone    sm.SelfMendingCountMinSketch
	hasCurClone bool

	stats TopKStats
	keys  []*topkKey
}

func (v *topkView) release() {
	if v.useMerged {
		_ = v.merged.FreeCountSketch()
	}
	if v.hasCurClone {
		_ = v.curClone.FreeCountSketch()
	}
}

func (v *topkView) estimate(key string) float64 {
	if v.useMerged {
		return v.merged.EstimateString(key)
	}
	return sm.RangeEstimate(key, v.sketches)
}

func rangeEstimateBreakEven(maxCol int) int { return maxCol / 4 }

func newTopkIndex(cfg topkConfig) (*topkIndex, error) {
	if cfg.WindowMS <= 0 {
		return nil, fmt.Errorf("sketchcache/topk: WindowMS must be positive")
	}
	if cfg.Row <= 0 {
		cfg.Row = sm.CM_ROW_NO
	}
	if cfg.FixedCMS {
		if cfg.InitCol <= 0 {
			cfg.InitCol = defaultTopKInitCol
		}
		if cfg.InitCol > sm.CM_COL_NO {
			return nil, fmt.Errorf("sketchcache/topk: cms init_col (%d) exceeds %d", cfg.InitCol, sm.CM_COL_NO)
		}
		cfg.MinCol, cfg.MaxCol = cfg.InitCol, cfg.InitCol
	}
	if cfg.MinCol <= 1 {
		cfg.MinCol = sm.CM_MIN_COL_NO
	}
	if !cfg.FixedCMS {
		if cfg.MinCol%2 != 0 {
			cfg.MinCol++
		}
		if cfg.MaxCol <= 0 || cfg.MaxCol > 2*sm.CM_COL_NO {
			cfg.MaxCol = 2 * sm.CM_COL_NO
		}
		if cfg.MaxCol%2 != 0 {
			cfg.MaxCol--
		}
	}
	if cfg.MinCol > cfg.MaxCol {
		return nil, fmt.Errorf("sketchcache/topk: min_col (%d) exceeds max_col (%d)", cfg.MinCol, cfg.MaxCol)
	}
	if cfg.InitCol <= 0 {
		cfg.InitCol = defaultTopKInitCol
	}
	if cfg.Retain < 0 {
		cfg.Retain = 0
	}
	if cfg.TargetError <= 0 {
		cfg.TargetError = 1.0
	}
	groupBy, err := normalizeGroupBy(cfg.GroupBy)
	if err != nil {
		return nil, err
	}
	cfg.GroupBy = groupBy
	idx := &topkIndex{
		cfg:     cfg,
		adapt:   topkAdaptPolicy(cfg),
		buckets: make(map[string]*topkBucket),
	}
	if cfg.AlignedEWMA {
		if cfg.MinCol%idx.subSketches() != 0 {
			return nil, fmt.Errorf("sketchcache/topk: aligned min_col (%d) must be a multiple of the %d sub-sketches", cfg.MinCol, idx.subSketches())
		}
		idx.aligned = alignedController{target: cfg.TargetError, row: cfg.Row, minCol: cfg.MinCol, maxCol: cfg.MaxCol, subSketch: idx.subSketches(), floorCols: cfg.ControllerMinCols,
			shrinkHold: cfg.ControllerShrinkHold, growCap: cfg.ControllerGrowCap,
			jump: cfg.ControllerJump, jumpExp: cfg.ControllerJumpExp,
			policy: cfg.ControllerPolicy, freeShrink: cfg.ControllerFreeShrink}
		if idx.initStep, err = idx.aligned.stepForCol(cfg.InitCol); err != nil {
			return nil, err
		}
	}
	return idx, nil
}

// normalizeGroupBy sorts and de-duplicates each metric's key labels.
func normalizeGroupBy(in map[string][]string) (map[string][]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string][]string, len(in))
	for metric, names := range in {
		seen := make(map[string]bool, len(names))
		clean := make([]string, 0, len(names))
		for _, n := range names {
			if n == labels.MetricName {
				continue
			}
			if n == "" {
				return nil, fmt.Errorf("sketchcache/topk: group_by[%q] has an empty label name", metric)
			}
			if !seen[n] {
				seen[n] = true
				clean = append(clean, n)
			}
		}
		if len(clean) == 0 {
			return nil, fmt.Errorf("sketchcache/topk: group_by[%q] must name at least one label", metric)
		}
		sort.Strings(clean)
		out[metric] = clean
	}
	return out, nil
}

// canAnswer reports whether q can be served by this index's key for its metric.
func (i *topkIndex) canAnswer(q TopKQuery) bool {
	if q.Metric == "" {
		return false // no metric name -> no shared sketch to pick
	}
	if hhMetricFor(q.Func) != i.cfg.Rollup {
		return false
	}
	names, configured := i.grouping(q.Metric)
	if !configured {
		return true
	}
	if !q.Agg || q.Without {
		return false
	}
	inKey := make(map[string]bool, len(names))
	for _, n := range names {
		inKey[n] = true
	}
	for _, l := range q.Grouping {
		if !inKey[l] {
			return false
		}
	}
	for _, m := range q.Matchers {
		if m.Name == labels.MetricName {
			continue
		}
		if !inKey[m.Name] {
			return false
		}
	}
	if i.usesHeapFor(q.Metric) {
		return i.heapSound(names, q)
	}
	return true
}

// heapSound reports whether a bounded heavy-hitters heap can answer q. A bounded heap cannot survive
// folding or filtering. A multi-window range is answered only with
// HeavyHittersRanges, from the union of the windows' heaps (an
// approximation, see Config.TopKHeavyHittersRanges).
func (i *topkIndex) heapSound(keyLabels []string, q TopKQuery) bool {
	if i.cfg.Threshold > 0 {
		return false // threshold sets answer AboveThreshold, not top-k
	}
	if q.RangeMS != i.cfg.WindowMS && !(i.cfg.HeavyHittersRanges && q.RangeMS > 0 && q.RangeMS%i.cfg.WindowMS == 0) {
		return false
	}
	if q.K > i.cfg.HeavyHitters {
		return false
	}
	for _, m := range q.Matchers {
		if m.Name != labels.MetricName {
			return false
		}
	}
	seen := make(map[string]bool, len(q.Grouping))
	for _, l := range q.Grouping {
		seen[l] = true
	}
	return len(seen) == len(keyLabels)
}

func topkAdaptPolicy(cfg topkConfig) sm.AdaptPolicy {
	if cfg.FixedCMS {
		return fixedCol(cfg.InitCol)
	}
	if cfg.Adapt == "proportional" {
		return sm.NewProportionalErrController(cfg.TargetError, 0.7, 1.4)
	}
	return targetErrAdapt{target: cfg.TargetError}
}

type targetErrAdapt struct{ target float64 }

func (a targetErrAdapt) NextCol(prev sm.WindowStats) int {
	switch {
	case prev.WeightedAvgEWMAUnseenError > a.target:
		return prev.Col * 2
	case prev.WeightedAvgEWMAUnseenError < a.target/2:
		return prev.Col / 2
	default:
		return prev.Col
	}
}

func (i *topkIndex) normalizeCol(col int) int {
	if col < i.cfg.MinCol {
		col = i.cfg.MinCol
	}
	if col > i.cfg.MaxCol {
		col = i.cfg.MaxCol
	}
	if r := col % i.subSketches(); r != 0 {
		col += i.subSketches() - r
	}
	return col
}

// subSketches is how many sub-sketches each window's sketch splits into.
func (i *topkIndex) subSketches() int {
	if i.cfg.FixedCMS {
		return cmsSubSketches
	}
	if i.cfg.SubSketches > 0 {
		return i.cfg.SubSketches
	}
	return selfMendingSubSketches
}

func (i *topkIndex) windowIndex(t int64) int64 { return floorWindow(t, i.cfg.WindowMS) }

// cacheTime maps a sample timestamp onto the cache's window grid. PromQL and
// MetricsQL range vectors are left-open, (t-W, t], so a sample stamped
// exactly on a window boundary kW belongs to the window ending there. The
// cache's windows are half-open [kW, (k+1)W) in cache time, which is sample
// time minus 1 ms: (kW, (k+1)W] in sample time. A query for the range
// (t-W, t] therefore asks for cache time [t-W, t-1].
func cacheTime(t int64) int64 { return t - 1 }

// onWindowGrid reports whether [mint, maxt] is exactly a run of whole
// windows: mint is on a window boundary, and so is maxt+1.
func onWindowGrid(mint, maxt, window int64) bool {
	return maxt >= mint &&
		mint == floorWindow(mint, window)*window &&
		maxt+1 == floorWindow(maxt+1, window)*window
}

// floorWindow floors t onto a tumbling grid of the given width, origin 0.
// It must agree with self-mending's own WindowedSeries.windowIndex on where
// a window boundary falls, or the shared and per-series sketches disagree
// about what a window contains.
func floorWindow(t, window int64) int64 {
	idx := t / window
	if t < 0 && t%window != 0 {
		idx--
	}
	return idx
}

func (i *topkIndex) bucket(id string) *topkBucket {
	i.mu.RLock()
	b := i.buckets[id]
	i.mu.RUnlock()
	if b != nil {
		return b
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if b = i.buckets[id]; b == nil {
		b = &topkBucket{heap: i.usesHeapFor(id)}
		if !b.heap {
			b.keys = make(map[string]*topkKey)
		}
		i.buckets[id] = b
	}
	return b
}

// insert adds one sample of series lset to metric's shared sketch.
func (i *topkIndex) insert(metric string, lset labels.Labels, t int64, v float64) error {
	b := i.bucket(metric)
	b.mu.Lock()
	defer b.mu.Unlock()
	return i.insertLocked(b, metric, lset, t, v)
}

// insertBatch inserts samples as insert would one by one, but takes a
// metric's bucket lock once per run of consecutive samples of that metric
// rather than once per sample. A sample with no metric name is skipped. It
// reports each sample that fails to failed, with the sample's index.
func (i *topkIndex) insertBatch(samples []Sample, failed func(idx int, err error)) {
	var (
		b      *topkBucket // the bucket whose lock is held
		metric string
	)
	for idx, s := range samples {
		name := s.Labels.Get(labels.MetricName)
		if name == "" {
			continue
		}
		if b == nil || name != metric {
			if b != nil {
				b.mu.Unlock()
			}
			b, metric = i.bucket(name), name
			b.mu.Lock()
		}
		if err := i.insertLocked(b, metric, s.Labels, s.T, s.V); err != nil {
			failed(idx, err)
		}
	}
	if b != nil {
		b.mu.Unlock()
	}
}

// insertLocked adds one sample to bucket b of metric; b.mu must be held.
func (i *topkIndex) insertLocked(b *topkBucket, metric string, lset labels.Labels, t int64, v float64) error {
	key := i.encodeKey(metric, lset)
	idx := i.windowIndex(cacheTime(t))

	switch {
	case b.cur == nil:
		if err := i.openWindow(b, idx); err != nil {
			return err
		}
	case idx > b.cur.index:
		i.closeCurrent(b)
		if err := i.openWindow(b, idx); err != nil {
			return err
		}
	case idx < b.cur.index:
		b.droppedLate++
		return nil
	}

	b.cur.cms.SelfMendingCMProcessing(key, i.cfg.Rollup.delta(v))
	if h := b.cur.hh; h != nil {
		h.Offer(key, b.cur.cms.EstimateString(key))
	} else if w := b.cur; w.above != nil {
		if _, in := w.above[key]; !in && w.cms.EstimateString(key) >= i.cfg.Threshold {
			key := strings.Clone(key)
			w.above[key] = struct{}{}
			w.aboveKeys = append(w.aboveKeys, key)
		}
	}
	b.cur.samples++
	b.cur.absMass += math.Abs(v)
	if v < 0 {
		b.negatives++
	}

	if b.keys == nil {
		return nil
	}
	k := b.keys[key]
	switch {
	case k == nil:
		if names, ok := i.grouping(metric); ok && len(names) == 1 {
			// encodeKey returned a substring of lset's own data; clone it
			// so the entry does not pin the caller's whole label set.
			key = strings.Clone(key)
		}
		k = &topkKey{key: key, labels: i.keyLabels(metric, lset), id: b.newKeyID()}
		b.keyBytes += k.bytes()
		b.keys[key] = k
	case k.lastWindow == idx:
		return nil // already in this window's list
	}
	k.lastWindow = idx
	b.cur.addKey(k)
	return nil
}

func (i *topkIndex) openWindow(b *topkBucket, idx int64) error {
	col := b.nextCol
	if col == 0 {
		col = i.cfg.InitCol
	}
	var cms sm.SelfMendingCountMinSketch
	var err error
	step := 0
	if i.cfg.AlignedEWMA {
		step = i.initStep
		if b.hasNextStep {
			step = b.nextStep
		}
		cms, err = sm.NewAlignedSelfMeasuringCountMinSketchAtStep(i.cfg.Row, step, i.subSketches(), i.cfg.Seed, i.cfg.SplitSeed, i.cfg.MinCol)
	} else {
		cms, err = sm.NewSelfMeasuringCountMinSketchWithSubSketches(
			i.cfg.Row, i.normalizeCol(col), i.subSketches(), i.cfg.Seed, i.cfg.SplitSeed, i.cfg.MinCol)
	}
	if err != nil {
		return fmt.Errorf("sketchcache/topk: open window: %w", err)
	}
	start := idx * i.cfg.WindowMS
	end := start + i.cfg.WindowMS
	cms.SetTimeRange(start, end)
	w := &topkWindow{index: idx, start: start, end: end, cms: cms, step: step}
	if b.usesHeap() && i.cfg.Threshold > 0 {
		w.above = map[string]struct{}{}
	} else if b.usesHeap() {
		w.hh = sm.NewTopKHeap(i.cfg.HeavyHitters)
	} else if n := len(b.closed); n > 0 {
		w.keys = make([]*topkKey, 0, len(b.closed[n-1].keys)) // the previous window's key count
	}
	b.cur = w
	return nil
}

func (i *topkIndex) closeCurrent(b *topkBucket) {
	if b.cur == nil {
		return
	}
	if i.cfg.AlignedEWMA {
		observed := i.aligned.observed(b.cur)
		if b.cur.samples > 0 {
			if i.aligned.belowShrink(observed) {
				b.belowRun++
			} else {
				b.belowRun = 0
			}
		}
		next := i.aligned.next(b.cur.step, b.cur.cms.CellCount(), b.cur.samples, observed, b.belowRun)
		next = max(next, i.aligned.floorStep())
		b.nextStep, b.hasNextStep = next, true
	} else {
		b.nextCol = i.normalizeCol(i.adapt.NextCol(b.cur.stats()))
	}
	b.closed = append(b.closed, b.cur)
	// An evicted window's sketch and keys are left to the garbage collector;
	// the sketch is not freed back to self-mending's page pool, because a
	// query that read it before the eviction may still be scoring it
	// outside b.mu. A key whose newest window is the evicted one is in no
	// retained window any more, so its entry leaves the bucket.
	for len(b.closed) > i.cfg.Retain {
		old := b.closed[0]
		for _, k := range old.keys {
			if k.lastWindow <= old.index {
				delete(b.keys, k.key)
				b.freeIDs = append(b.freeIDs, k.id)
				b.keyBytes -= k.bytes()
			}
		}
		b.closed[0] = nil
		b.closed = b.closed[1:]
	}
	b.cur = nil
}

func (w *topkWindow) stats() sm.WindowStats {
	cms := w.cms
	return sm.WindowStats{
		Index:                      w.index,
		Col:                        cms.SubSketchCol() * cms.NumSubSketches(),
		Row:                        cms.Row(),
		Samples:                    w.samples,
		WeightedAvgUnseenError:     cms.WeightedAvgUnseenError(),
		WeightedAvgEWMAUnseenError: cms.WeightedAvgEWMAUnseenError(),
	}
}

func (b *topkBucket) covers(mint, maxt int64) bool {
	var earliest, latest int64
	switch {
	case len(b.closed) > 0:
		earliest = b.closed[0].start
	case b.cur != nil:
		earliest = b.cur.start
	default:
		return false
	}
	switch {
	case b.cur != nil:
		latest = b.cur.end
	case len(b.closed) > 0:
		latest = b.closed[len(b.closed)-1].end
	default:
		return false
	}
	return mint >= earliest && maxt < latest
}

func (b *topkBucket) overlapping(mint, maxt int64) []*topkWindow {
	var out []*topkWindow
	add := func(w *topkWindow) {
		if w != nil && w.start <= maxt && w.end > mint {
			out = append(out, w)
		}
	}
	for _, w := range b.closed {
		add(w)
	}
	add(b.cur)
	return out
}

// withRange builds a view of bucket id over [mint, maxt] and hands it to fn.
//
// Only the snapshot (snapshotRange) runs under the bucket lock; fn, and any
// merge, run after it is released, so a query scoring every key of a metric
// does not hold up that metric's inserts. The view stays valid without the
// lock: closed windows are never written again or freed while referenced,
// the open window is read from a copy, and the key list is an append-only
// prefix.
//
// It declines a range that is not exactly a run of whole windows: the
// windows a misaligned range touches hold samples outside it, and the
// sketch cannot tell them apart.
func (i *topkIndex) withRange(id string, mint, maxt int64, fn func(*topkView) error) (bool, error) {
	if !onWindowGrid(mint, maxt, i.cfg.WindowMS) {
		return false, nil
	}
	b := i.existingBucket(id)
	if b == nil {
		return false, nil
	}

	view, keyLists, maxCol, ok, err := i.snapshotRange(b, id, mint, maxt)
	if err != nil || !ok {
		return false, err
	}
	defer view.release()
	if keyLists != nil {
		view.keys = unionKeys(keyLists)
	}

	if len(view.sketches) > 1 && len(view.keys) > rangeEstimateBreakEven(maxCol) {
		merged, err := sm.Merge(view.sketches)
		if err != nil {
			return false, fmt.Errorf("sketchcache/topk: merge %d windows: %w", len(view.sketches), err)
		}
		view.merged, view.useMerged = merged, true
	}

	return true, fn(view)
}

// snapshotRange copies, under b's lock, what a view of b over [mint, maxt]
// reads: the windows' sketches (the open window's as a copy the view owns),
// their scalars, and the candidates. A heap-backed bucket's candidates go in
// view.keys; a key registry's are returned as each window's key list, to be
// merged after the lock is released, so the lock is held for O(windows), not
// O(keys). maxCol is the widest window's width.
func (i *topkIndex) snapshotRange(b *topkBucket, id string, mint, maxt int64) (view *topkView, keyLists [][]*topkKey, maxCol int, ok bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	wins := b.coveredWindows(mint, maxt)
	if len(wins) == 0 {
		return nil, nil, 0, false, nil
	}

	var cand []*topkKey
	if b.usesHeap() {
		seen := make(map[string]struct{}, i.cfg.HeavyHitters)
		for _, w := range wins {
			keys := w.aboveKeys
			if w.hh != nil {
				keys = w.hh.Keys()
			} else if w.above == nil {
				return nil, nil, 0, false, nil
			}
			for _, key := range keys {
				if _, dup := seen[key]; !dup {
					seen[key] = struct{}{}
					cand = append(cand, &topkKey{key: key, labels: i.decodeKey(id, key)})
				}
			}
		}
	} else {
		keyLists = make([][]*topkKey, len(wins))
		for j, w := range wins {
			keyLists[j] = w.keys[:len(w.keys):len(w.keys)]
		}
	}

	view = &topkView{keys: cand}
	view.stats, maxCol = i.windowStats(b, wins)
	view.sketches = make([]sm.SelfMendingCountMinSketch, 0, len(wins))
	for _, w := range wins {
		cms := w.cms
		if w == b.cur {
			if cms, err = w.cms.Clone(); err != nil {
				return nil, nil, 0, false, fmt.Errorf("sketchcache/topk: copy open window: %w", err)
			}
			view.curClone, view.hasCurClone = cms, true
		}
		view.sketches = append(view.sketches, cms)
	}
	return view, keyLists, maxCol, true, nil
}

// existingBucket returns metric id's bucket, or nil if it has none yet.
func (i *topkIndex) existingBucket(id string) *topkBucket {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.buckets[id]
}

// coveredWindows returns the windows overlapping [mint, maxt], or nil when the
// retained windows do not cover it. The caller holds b.mu.
func (b *topkBucket) coveredWindows(mint, maxt int64) []*topkWindow {
	if !b.covers(mint, maxt) {
		return nil
	}
	return b.overlapping(mint, maxt)
}

// windowStats is the TopKStats describing wins; maxCol is the widest
// window's total width. The caller holds b.mu.
func (i *topkIndex) windowStats(b *topkBucket, wins []*topkWindow) (stats TopKStats, maxCol int) {
	stats = TopKStats{
		Sketch:      SketchSelfMending,
		Windows:     len(wins),
		Row:         i.cfg.Row,
		DroppedLate: b.droppedLate, Negatives: b.negatives,
		FromHeap: b.usesHeap(), Metric: i.cfg.Rollup,
	}
	for _, w := range wins {
		stats.Samples += w.samples
		stats.AbsMass += w.absMass
		stats.Cells += w.cms.CellCount()
		if w.samples > 0 && !i.cfg.FixedCMS {
			stats.Unseen += w.cms.WeightedAvgEWMAUnseenError()
		}
		if sub := w.cms.SubSketchCol(); sub > 0 {
			eps := math.E / float64(sub)
			stats.epsSamples += eps * float64(w.samples)
			stats.epsAbsMass += eps * w.absMass
		}
		if col := w.cms.SubSketchCol() * w.cms.NumSubSketches(); col > maxCol {
			maxCol = col
		}
	}
	if i.cfg.FixedCMS {
		stats.Sketch = SketchCMS
	}
	stats.SubCol = maxCol / i.subSketches()
	if stats.SubCol > 0 {
		stats.Epsilon = math.E / float64(stats.SubCol)
	}
	return stats, maxCol
}

// unionKeys merges per-window key lists, in order, keeping each key's first
// occurrence.
func unionKeys(lists [][]*topkKey) []*topkKey {
	if len(lists) == 1 {
		return lists[0]
	}
	n := 0
	for _, l := range lists {
		n += len(l)
	}
	seen := make(map[*topkKey]struct{}, n)
	out := make([]*topkKey, 0, n)
	for _, l := range lists {
		for _, k := range l {
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				out = append(out, k)
			}
		}
	}
	return out
}
