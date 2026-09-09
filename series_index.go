package self_mending

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/prometheus/prometheus/model/labels"
)

// This file implements the time-series indexing structure that sits in front of
// the per-series self-mending sketches, so the whole thing can serve as the
// sketch cache behind a Prometheus engine. It follows the design of promsketch's
// promsketches.go: a striped hash table keyed by labels.Labels, where every time
// series owns its own sketch instance. Here that per-series instance is a
// self-mending Count-Min Sketch organized into tumbling windows (a
// WindowedSeries, see tumbling_window.go) rather than the exponential
// histograms / sampling sketches promsketch attaches.
//
// Two parallel lookup mechanisms are maintained, exactly as in promsketch:
//
//   - by label-set hash (getByHash): the path the scrape/ingest and query paths
//     take, since callers hold labels.Labels. Collisions are resolved with a
//     unique slot plus a conflicts chain (sketchSeriesHashMap), comparing label
//     sets with labels.Equal.
//   - by series id (getByID): a direct TSId -> series map, used for cheap
//     iteration over all series (e.g. Free).
//
// Both are sharded into independently-locked stripes so concurrent ingest of
// different series scales. Unlike promsketch, each series also carries its own
// mutex so concurrent inserts/queries against the *same* series are safe, since
// a WindowedSeries mutates shared window state on insert.

const (
	// DefaultStripeSize is the default number of stripes in the series hash
	// table. It must be a power of two so that hash & (size-1) selects a stripe.
	DefaultStripeSize = 1 << 14
)

// TSId is a dense, monotonically-assigned identifier for a time series, used as
// the key of the by-id lookup map.
type TSId uint64

// stripeLock is an RWMutex padded out to its own cache line so neighbouring
// stripes' locks don't cause false sharing under concurrent ingest.
type stripeLock struct {
	sync.RWMutex
	_ [40]byte
}

// memSeries is the index's record for one time series: its id, its identifying
// label set, and the self-mending tumbling-window sketch that holds its data.
type memSeries struct {
	mtx             sync.Mutex // guards windows (and oldestTimestamp) on insert/query
	id              TSId
	lset            labels.Labels
	windows         *WindowedSeries
	oldestTimestamp int64 // first ingested timestamp, or -1 before any sample
}

// sketchSeriesHashMap resolves label-set hash collisions within a stripe: the
// common case (one series per hash) lives in unique, and any genuine collisions
// spill into conflicts. Both compare full label sets with labels.Equal.
type sketchSeriesHashMap struct {
	unique    map[uint64]*memSeries
	conflicts map[uint64][]*memSeries
}

func (m *sketchSeriesHashMap) get(hash uint64, lset labels.Labels) *memSeries {
	if s, found := m.unique[hash]; found {
		if labels.Equal(s.lset, lset) {
			return s
		}
	}
	for _, s := range m.conflicts[hash] {
		if labels.Equal(s.lset, lset) {
			return s
		}
	}
	return nil
}

func (m *sketchSeriesHashMap) set(hash uint64, s *memSeries) {
	if existing, found := m.unique[hash]; !found || labels.Equal(existing.lset, s.lset) {
		m.unique[hash] = s
		return
	}
	if m.conflicts == nil {
		m.conflicts = make(map[uint64][]*memSeries)
	}
	l := m.conflicts[hash]
	for i, prev := range l {
		if labels.Equal(prev.lset, s.lset) {
			l[i] = s
			return
		}
	}
	m.conflicts[hash] = append(l, s)
}

func (m *sketchSeriesHashMap) del(hash uint64, id TSId) {
	var rem []*memSeries
	unique, found := m.unique[hash]
	switch {
	case !found: // Supplied hash is not stored.
		return
	case unique.id == id:
		conflicts := m.conflicts[hash]
		if len(conflicts) == 0 { // Exactly one series with this hash was stored.
			delete(m.unique, hash)
			return
		}
		m.unique[hash] = conflicts[0] // First remaining series goes in 'unique'.
		rem = conflicts[1:]           // Keep the rest.
	default: // The series to delete is somewhere in 'conflicts'; keep the non-matches.
		for _, s := range m.conflicts[hash] {
			if s.id != id {
				rem = append(rem, s)
			}
		}
	}
	if len(rem) == 0 {
		delete(m.conflicts, hash)
	} else {
		m.conflicts[hash] = rem
	}
}

// sketchSeries holds the series both by label-set hash and by id. ID-based
// lookups via getByID are preferred over getByHash for performance when the
// caller already has a TSId.
type sketchSeries struct {
	size   int
	hashes []sketchSeriesHashMap
	series []map[TSId]*memSeries
	locks  []stripeLock
}

func (s *sketchSeries) getByID(id TSId) *memSeries {
	if s.size == 0 {
		return nil
	}
	i := uint64(id) & uint64(s.size-1)
	s.locks[i].RLock()
	series := s.series[i][id]
	s.locks[i].RUnlock()
	return series
}

func (s *sketchSeries) getByHash(hash uint64, lset labels.Labels) *memSeries {
	if s.size == 0 {
		return nil
	}
	i := hash & uint64(s.size-1)
	s.locks[i].RLock()
	series := s.hashes[i].get(hash, lset)
	s.locks[i].RUnlock()
	return series
}

// newSketchSeries allocates a striped hash table with stripeSize stripes.
// stripeSize must be a power of two.
func newSketchSeries(stripeSize int) *sketchSeries {
	ss := &sketchSeries{
		size:   stripeSize,
		hashes: make([]sketchSeriesHashMap, stripeSize),
		series: make([]map[TSId]*memSeries, stripeSize),
		locks:  make([]stripeLock, stripeSize),
	}
	for i := range ss.series {
		ss.series[i] = map[TSId]*memSeries{}
	}
	for i := range ss.hashes {
		ss.hashes[i] = sketchSeriesHashMap{
			unique:    map[uint64]*memSeries{},
			conflicts: nil,
		}
	}
	return ss
}

// SelfMendingSketches is the top-level index, analogous to promsketch's
// PromSketches: it routes Prometheus samples (labels, t, val) into per-series
// self-mending tumbling-window sketches and answers queries against them. Every
// series created shares the tumbling-window configuration cfg.
type SelfMendingSketches struct {
	lastSeriesID atomic.Uint64
	numSeries    atomic.Uint64
	series       *sketchSeries
	cfg          TumblingConfig
}

// NewSelfMendingSketches validates the tumbling-window configuration (filling in
// defaults via the same path as NewTumblingWindowManager) and returns an empty
// index sized at DefaultStripeSize.
func NewSelfMendingSketches(cfg TumblingConfig) (*SelfMendingSketches, error) {
	return NewSelfMendingSketchesWithStripes(cfg, DefaultStripeSize)
}

// NewSelfMendingSketchesWithStripes is NewSelfMendingSketches with an explicit
// stripe count (must be a positive power of two).
func NewSelfMendingSketchesWithStripes(cfg TumblingConfig, stripeSize int) (*SelfMendingSketches, error) {
	if stripeSize <= 0 || stripeSize&(stripeSize-1) != 0 {
		return nil, errors.New("SelfMendingSketches: stripeSize must be a positive power of two")
	}
	// Reuse the manager constructor purely to validate cfg and apply defaults;
	// we keep the normalized cfg and discard the manager.
	m, err := NewTumblingWindowManager(cfg)
	if err != nil {
		return nil, err
	}
	ps := &SelfMendingSketches{
		series: newSketchSeries(stripeSize),
		cfg:    m.cfg,
	}
	return ps, nil
}

// NumSeries returns how many time series the index currently holds.
func (ps *SelfMendingSketches) NumSeries() uint64 { return ps.numSeries.Load() }

// getOrCreate returns the series for the given label set, creating and indexing
// a fresh one (with its own self-mending tumbling-window sketch) if absent. The
// bool reports whether a new series was created.
func (ps *SelfMendingSketches) getOrCreate(hash uint64, lset labels.Labels) (*memSeries, bool) {
	if s := ps.series.getByHash(hash, lset); s != nil {
		return s, false
	}

	i := hash & uint64(ps.series.size-1)
	ps.series.locks[i].Lock()
	// Re-check under the write lock: another goroutine may have created it
	// between our getByHash above and acquiring this lock.
	if s := ps.series.hashes[i].get(hash, lset); s != nil {
		ps.series.locks[i].Unlock()
		return s, false
	}

	id := TSId(ps.lastSeriesID.Add(1))
	s := &memSeries{
		id:              id,
		lset:            lset,
		windows:         &WindowedSeries{seriesID: lset.String(), cfg: &ps.cfg},
		oldestTimestamp: -1,
	}
	ps.series.hashes[i].set(hash, s)
	ps.series.locks[i].Unlock()

	j := uint64(id) & uint64(ps.series.size-1)
	ps.series.locks[j].Lock()
	ps.series.series[j][id] = s
	ps.series.locks[j].Unlock()

	ps.numSeries.Add(1)
	return s, true
}

// NewSeriesInstance registers a time series in the index ahead of ingest,
// returning its id. It is analogous to promsketch's NewSketchCacheInstance: the
// series' self-mending tumbling-window sketch is created here so that subsequent
// SketchInsert calls (which only look the series up) have somewhere to write.
// Registering an already-known series is a no-op that returns its existing id.
func (ps *SelfMendingSketches) NewSeriesInstance(lset labels.Labels) (TSId, error) {
	s, _ := ps.getOrCreate(lset.Hash(), lset)
	if s == nil {
		return 0, errors.New("SelfMendingSketches: failed to create series")
	}
	return s.id, nil
}

// SketchInsert ingests a Prometheus sample (t, val) for the series identified by
// lset. It mirrors promsketch's SketchInsert: the series must already exist
// (registered via NewSeriesInstance); samples for unknown series are dropped so
// the index only tracks series someone has asked about. Late samples are handled
// per the tumbling-window configuration's LatePolicy.
func (ps *SelfMendingSketches) SketchInsert(lset labels.Labels, t int64, val float64) error {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return nil
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.oldestTimestamp == -1 {
		s.oldestTimestamp = t
	}
	return s.windows.insert(t, val)
}

// SketchInsertOrCreate is like SketchInsert but auto-registers the series on
// first sight (the getOrCreate path, analogous to promsketch's
// SketchInsertDefinedRules). Convenient for ingest paths that don't pre-declare
// series.
func (ps *SelfMendingSketches) SketchInsertOrCreate(lset labels.Labels, t int64, val float64) error {
	s, _ := ps.getOrCreate(lset.Hash(), lset)
	if s == nil {
		return errors.New("SelfMendingSketches: memSeries not found")
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.oldestTimestamp == -1 {
		s.oldestTimestamp = t
	}
	return s.windows.insert(t, val)
}

// LookUp reports whether the series identified by lset has tumbling windows
// covering the whole query range [mint, maxt]. It mirrors promsketch's LookUp:
// the engine calls it to decide whether the sketch cache can answer a query
// before reaching for raw samples.
func (ps *SelfMendingSketches) LookUp(lset labels.Labels, mint, maxt int64) bool {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.covers(mint, maxt)
}

// EstimateAt returns the self-mending sketch's estimate for key in the window of
// series lset that contains timestamp t, under whatever the series' WeightFunc
// accumulates. The bool is false if the series is unknown or no retained window
// covers t.
func (ps *SelfMendingSketches) EstimateAt(lset labels.Labels, key string, t int64) (float64, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return 0, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	w := s.windows.windowAt(t)
	if w == nil {
		return 0, false
	}
	return w.Estimate(key), true
}

// WindowStatsAt returns the self-error stats of the window of series lset that
// contains timestamp t.
func (ps *SelfMendingSketches) WindowStatsAt(lset labels.Labels, t int64) (WindowStats, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return WindowStats{}, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	w := s.windows.windowAt(t)
	if w == nil {
		return WindowStats{}, false
	}
	return w.stats(), true
}

// WeightedAvgEWMAUnseenError returns the series-level self-measured unseen error
// for lset: the sample-count-weighted mean of the EWMA unseen error across the
// series' retained windows (current + closed ring). It is the per-series analog
// of WindowStats.WeightedAvgEWMAUnseenError and, like it, requires no query —
// the value is accumulated on every insertion via the sibling-sub-sketch probe
// in SelfMendingCMProcessing, so it is available even for an insertion-only
// workload. The bool is false if the series is unknown or has no samples.
func (ps *SelfMendingSketches) WeightedAvgEWMAUnseenError(lset labels.Labels) (float64, bool) {
	return ps.seriesUnseenError(lset, true, false)
}

// WeightedAvgUnseenError is WeightedAvgEWMAUnseenError using the running-average
// unseen error instead of the EWMA.
func (ps *SelfMendingSketches) WeightedAvgUnseenError(lset labels.Labels) (float64, bool) {
	return ps.seriesUnseenError(lset, false, false)
}

// WeightedAvgEWMARelativeUnseenError returns the dimensionless EWMA relative
// unseen error for the retained windows of lset.
func (ps *SelfMendingSketches) WeightedAvgEWMARelativeUnseenError(lset labels.Labels) (float64, bool) {
	return ps.seriesUnseenError(lset, true, true)
}

// WeightedAvgRelativeUnseenError returns the running-average relative unseen
// error for the retained windows of lset.
func (ps *SelfMendingSketches) WeightedAvgRelativeUnseenError(lset labels.Labels) (float64, bool) {
	return ps.seriesUnseenError(lset, false, true)
}

func (ps *SelfMendingSketches) seriesUnseenError(lset labels.Labels, ewma, relative bool) (float64, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return 0, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return seriesUnseenError(s.windows, ewma, relative)
}

// OldestTimestamp returns the first timestamp ingested for series lset, or
// (-1, false) if the series is unknown or has received no samples.
func (ps *SelfMendingSketches) OldestTimestamp(lset labels.Labels) (int64, bool) {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil {
		return -1, false
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.oldestTimestamp == -1 {
		return -1, false
	}
	return s.oldestTimestamp, true
}

// DroppedLate returns how many late samples have been dropped for series lset.
func (ps *SelfMendingSketches) DroppedLate(lset labels.Labels) uint64 {
	s := ps.series.getByHash(lset.Hash(), lset)
	if s == nil || s.windows == nil {
		return 0
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.windows.droppedLate
}

// Free releases the backing arrays of every series' windows back to the pool.
// The index must not be used after Free.
func (ps *SelfMendingSketches) Free() error {
	var firstErr error
	for id := uint64(1); id <= ps.lastSeriesID.Load(); id++ {
		s := ps.series.getByID(TSId(id))
		if s == nil || s.windows == nil {
			continue
		}
		s.mtx.Lock()
		if err := s.windows.free(); err != nil && firstErr == nil {
			firstErr = err
		}
		s.mtx.Unlock()
	}
	return firstErr
}
