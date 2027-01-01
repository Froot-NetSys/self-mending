// Copyright The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package storage

import (
	"context"
	"errors"
	"maps"
	"math"
	"testing"

	"github.com/prometheus/prometheus/model/histogram"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/value"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// spyAppendable/spyAppender record every Append call's arguments, so tests
// can assert exactly what reached the wrapped storage -- unchanged from what
// the caller passed in, regardless of what the sketch cache did with it.
//
// Append rejects a sample whose timestamp is in reject (as the TSDB rejects an
// out-of-order or duplicate sample), and Commit fails while commitErr is set.
// A timestamp in partial is written but returns an AppendPartialError, as the
// TSDB does when only the sample's exemplars fail.
type spyAppendable struct {
	appends   []spyAppend
	reject    map[int64]bool
	partial   map[int64]bool
	commitErr error
}

type spyAppend struct {
	ref  SeriesRef
	ls   labels.Labels
	t    int64
	v    float64
	h    *histogram.Histogram
	fh   *histogram.FloatHistogram
	opts AppendV2Options
}

func (s *spyAppendable) AppenderV2(context.Context) AppenderV2 { return s }

func (s *spyAppendable) Append(ref SeriesRef, ls labels.Labels, _, t int64, v float64, h *histogram.Histogram, fh *histogram.FloatHistogram, opts AppendV2Options) (SeriesRef, error) {
	if s.reject[t] {
		return 0, ErrOutOfOrderSample
	}
	s.appends = append(s.appends, spyAppend{ref: ref, ls: ls, t: t, v: v, h: h, fh: fh, opts: opts})
	if s.partial[t] {
		return ref, &AppendPartialError{ExemplarErrors: []error{ErrOutOfOrderExemplar}}
	}
	return ref, nil
}

func (s *spyAppendable) Commit() error   { return s.commitErr }
func (s *spyAppendable) Rollback() error { return nil }

func newTestCache(t *testing.T) *sketchcache.Cache {
	t.Helper()
	c, err := sketchcache.New(sketchcache.Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0, TopKOverTimeHeavyHitters: 16})
	if err != nil {
		t.Fatalf("sketchcache.New: %v", err)
	}
	return c
}

func TestWrapSketchCacheAppendableNilCacheIsIdentity(t *testing.T) {
	inner := &spyAppendable{}
	if got := WrapSketchCacheAppendable(inner, nil, nil); got != AppendableV2(inner) {
		t.Errorf("WrapSketchCacheAppendable(inner, nil, nil) = %v, want inner itself unchanged", got)
	}
}

func TestSketchCacheAppenderInsertsFloatSamplesIntoCache(t *testing.T) {
	inner := &spyAppendable{}
	cache := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")

	app := WrapSketchCacheAppendable(inner, cache, nil).AppenderV2(context.Background())
	for i := int64(1); i <= 9; i++ {
		if _, err := app.Append(0, lset, 0, i*100, float64(i), nil, nil, AppendV2Options{}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	if err := app.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Forwarded to the wrapped storage unchanged.
	if len(inner.appends) != 9 {
		t.Fatalf("inner got %d appends, want 9", len(inner.appends))
	}
	if inner.appends[0].v != 1 || inner.appends[8].v != 9 {
		t.Errorf("inner appends = %+v, values not forwarded unchanged", inner.appends)
	}

	// Also landed in the cache: nine distinct values, each seen once.
	got, _, ok := cache.TopKOverTime(lset, 10, 0, 999)
	if !ok {
		t.Fatalf("cache.TopKOverTime declined")
	}
	var count float64
	for _, vc := range got {
		count += vc.Count
	}
	if len(got) != 9 || count != 9 {
		t.Errorf("cache saw %d values, %v samples; want 9, 9", len(got), count)
	}
}

func TestSketchCacheAppenderSkipsHistogramSamples(t *testing.T) {
	inner := &spyAppendable{}
	cache := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs_histogram")

	app := WrapSketchCacheAppendable(inner, cache, nil).AppenderV2(context.Background())
	if _, err := app.Append(0, lset, 0, 100, 0, &histogram.Histogram{Count: 1}, nil, AppendV2Options{}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := app.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	if len(inner.appends) != 1 {
		t.Fatalf("inner got %d appends, want 1 (a histogram sample must still be forwarded)", len(inner.appends))
	}
	if cache.LookUp(lset, 0, 999) {
		t.Errorf("a histogram sample must not have been inserted into the cache")
	}
}

// spyStorage records V1 Append calls (the remote-write receiver's path); every
// other Storage method is left nil because the test never calls it.
type spyStorage struct {
	Storage
	app *spyV1Appender
}

func (s *spyStorage) Appender(context.Context) Appender { return s.app }

type spyV1Appender struct {
	Appender
	appends   []spyAppend
	reject    map[int64]bool
	commitErr error
}

func (s *spyV1Appender) Append(ref SeriesRef, ls labels.Labels, t int64, v float64) (SeriesRef, error) {
	if s.reject[t] {
		return 0, ErrOutOfOrderSample
	}
	s.appends = append(s.appends, spyAppend{ref: ref, ls: ls, t: t, v: v})
	return ref, nil
}

func (s *spyV1Appender) Commit() error   { return s.commitErr }
func (s *spyV1Appender) Rollback() error { return nil }

func TestWrapSketchCacheStorageNilCacheIsIdentity(t *testing.T) {
	inner := &spyStorage{}
	if got := WrapSketchCacheStorage(inner, nil, nil); got != Storage(inner) {
		t.Errorf("WrapSketchCacheStorage(inner, nil, nil) = %v, want inner itself unchanged", got)
	}
}

func TestSketchCacheStorageV1AppenderInsertsIntoCache(t *testing.T) {
	inner := &spyStorage{app: &spyV1Appender{}}
	cache := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")

	app := WrapSketchCacheStorage(inner, cache, nil).Appender(context.Background())
	for i := int64(1); i <= 9; i++ {
		if _, err := app.Append(0, lset, i*100, float64(i)); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	if err := app.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(inner.app.appends) != 9 {
		t.Fatalf("inner got %d appends, want 9", len(inner.app.appends))
	}
	got, _, ok := cache.TopKOverTime(lset, 10, 0, 999)
	if !ok || len(got) != 9 {
		t.Fatalf("cache.TopKOverTime = %v, %v; want 9 values from the V1 appender", got, ok)
	}
}

// cacheCounts returns, per value, how many samples of lset the cache counted
// in [0, 999] (nil if the cache has no coverage for it).
func cacheCounts(t *testing.T, cache *sketchcache.Cache, lset labels.Labels) map[float64]float64 {
	t.Helper()
	got, _, ok := cache.TopKOverTime(lset, 10, 0, 999)
	if !ok {
		return nil
	}
	counts := map[float64]float64{}
	for _, vc := range got {
		counts[vc.Value] += vc.Count
	}
	return counts
}

// batchAppender is the part of both appender APIs these tests drive: append
// float samples at the given timestamps (value = t/100), then commit or roll
// back.
type batchAppender interface {
	appendFloat(t int64) error
	Commit() error
	Rollback() error
}

type v2Batch struct{ AppenderV2 }

func (a v2Batch) appendFloat(t int64) error {
	_, err := a.Append(0, testSeries, 0, t, float64(t/100), nil, nil, AppendV2Options{})
	return err
}

type v1Batch struct{ Appender }

func (a v1Batch) appendFloat(t int64) error {
	_, err := a.Append(0, testSeries, t, float64(t/100))
	return err
}

var testSeries = labels.FromStrings("__name__", "reqs")

// appenderAPIs builds, for each appender API, a fresh cache plus a function
// opening a new appender over a spy that rejects the reject timestamps and
// fails Commit with commitErr (both read at open time).
func appenderAPIs() map[string]func(cache *sketchcache.Cache, reject map[int64]bool, commitErr error) batchAppender {
	return map[string]func(*sketchcache.Cache, map[int64]bool, error) batchAppender{
		"V2": func(cache *sketchcache.Cache, reject map[int64]bool, commitErr error) batchAppender {
			inner := &spyAppendable{reject: reject, commitErr: commitErr}
			return v2Batch{WrapSketchCacheAppendable(inner, cache, nil).AppenderV2(context.Background())}
		},
		"V1": func(cache *sketchcache.Cache, reject map[int64]bool, commitErr error) batchAppender {
			inner := &spyStorage{app: &spyV1Appender{reject: reject, commitErr: commitErr}}
			return v1Batch{WrapSketchCacheStorage(inner, cache, nil).Appender(context.Background())}
		},
	}
}

func TestSketchCacheAppenderRollbackLeavesCacheUnchanged(t *testing.T) {
	for name, open := range appenderAPIs() {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			app := open(cache, nil, nil)
			for _, ts := range []int64{100, 200, 300} {
				if err := app.appendFloat(ts); err != nil {
					t.Fatalf("Append: %v", err)
				}
			}
			if err := app.Rollback(); err != nil {
				t.Fatalf("Rollback: %v", err)
			}
			if got := cacheCounts(t, cache, testSeries); got != nil {
				t.Errorf("cache after rollback = %v, want nothing inserted", got)
			}
		})
	}
}

func TestSketchCacheAppenderFailedCommitLeavesCacheUnchanged(t *testing.T) {
	for name, open := range appenderAPIs() {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			app := open(cache, nil, errors.New("commit failed"))
			if err := app.appendFloat(100); err != nil {
				t.Fatalf("Append: %v", err)
			}
			if err := app.Commit(); err == nil {
				t.Fatalf("Commit succeeded, want the inner error")
			}
			if got := cacheCounts(t, cache, testSeries); got != nil {
				t.Errorf("cache after failed commit = %v, want nothing inserted", got)
			}
		})
	}
}

func TestSketchCacheAppenderSkipsRejectedSample(t *testing.T) {
	for name, open := range appenderAPIs() {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			app := open(cache, map[int64]bool{200: true}, nil)
			for _, ts := range []int64{100, 200, 300} {
				err := app.appendFloat(ts)
				if (err != nil) != (ts == 200) {
					t.Fatalf("Append(t=%d) err = %v", ts, err)
				}
			}
			if err := app.Commit(); err != nil {
				t.Fatalf("Commit: %v", err)
			}
			got := cacheCounts(t, cache, testSeries)
			want := map[float64]float64{1: 1, 3: 1}
			if !maps.Equal(got, want) {
				t.Errorf("cache counts = %v, want %v (the rejected t=200 sample left out)", got, want)
			}
		})
	}
}

func TestSketchCacheAppenderInsertsCommittedSamplesOnce(t *testing.T) {
	for name, open := range appenderAPIs() {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			app := open(cache, nil, nil)
			for _, ts := range []int64{100, 200} {
				if err := app.appendFloat(ts); err != nil {
					t.Fatalf("Append: %v", err)
				}
			}
			if got := cacheCounts(t, cache, testSeries); got != nil {
				t.Errorf("cache before commit = %v, want nothing inserted yet", got)
			}
			if err := app.Commit(); err != nil {
				t.Fatalf("Commit: %v", err)
			}
			// The same appender reused for a second batch: the first batch's
			// buffer must have been reset, not re-inserted.
			if err := app.appendFloat(300); err != nil {
				t.Fatalf("Append: %v", err)
			}
			if err := app.Commit(); err != nil {
				t.Fatalf("Commit: %v", err)
			}
			got := cacheCounts(t, cache, testSeries)
			want := map[float64]float64{1: 1, 2: 1, 3: 1}
			if !maps.Equal(got, want) {
				t.Errorf("cache counts = %v, want %v", got, want)
			}
		})
	}
}

// TestSketchCacheAppenderRetriedBatchCountsOnce replays the remote-write
// retry: a batch whose last sample the TSDB rejects is rolled back by the
// receiver, the client resends the batch, and the second attempt commits.
// Each sample must be counted once, not once per attempt.
func TestSketchCacheAppenderRetriedBatchCountsOnce(t *testing.T) {
	for name, open := range appenderAPIs() {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			batch := []int64{100, 200, 300}

			first := open(cache, map[int64]bool{300: true}, nil)
			for _, ts := range batch {
				if err := first.appendFloat(ts); err != nil {
					if ts != 300 {
						t.Fatalf("Append(t=%d): %v", ts, err)
					}
					break
				}
			}
			if err := first.Rollback(); err != nil {
				t.Fatalf("Rollback: %v", err)
			}

			retry := open(cache, nil, nil)
			for _, ts := range batch {
				if err := retry.appendFloat(ts); err != nil {
					t.Fatalf("retry Append(t=%d): %v", ts, err)
				}
			}
			if err := retry.Commit(); err != nil {
				t.Fatalf("retry Commit: %v", err)
			}

			got := cacheCounts(t, cache, testSeries)
			want := map[float64]float64{1: 1, 2: 1, 3: 1}
			if !maps.Equal(got, want) {
				t.Errorf("cache counts = %v, want %v (each sample once across the rolled-back and retried attempts)", got, want)
			}
		})
	}
}

func TestSketchCacheAppenderInsertsSampleWithPartialError(t *testing.T) {
	cache := newTestCache(t)
	inner := &spyAppendable{partial: map[int64]bool{200: true}}
	app := v2Batch{WrapSketchCacheAppendable(inner, cache, nil).AppenderV2(context.Background())}
	for _, ts := range []int64{100, 200, 300} {
		err := app.appendFloat(ts)
		var partialErr *AppendPartialError
		if (ts == 200) != errors.As(err, &partialErr) || (ts != 200 && err != nil) {
			t.Fatalf("Append(t=%d) err = %v", ts, err)
		}
	}
	if err := app.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	got := cacheCounts(t, cache, testSeries)
	want := map[float64]float64{1: 1, 2: 1, 3: 1}
	if !maps.Equal(got, want) {
		t.Errorf("cache counts = %v, want %v (t=200 was written; only its exemplars failed)", got, want)
	}
}

func TestSketchCacheAppenderSkipsStaleMarkers(t *testing.T) {
	stale := math.Float64frombits(value.StaleNaN)
	appendStale := map[string]func(cache *sketchcache.Cache) batchAppender{
		"V2": func(cache *sketchcache.Cache) batchAppender {
			app := WrapSketchCacheAppendable(&spyAppendable{}, cache, nil).AppenderV2(context.Background())
			if _, err := app.Append(0, testSeries, 0, 200, stale, nil, nil, AppendV2Options{}); err != nil {
				t.Fatalf("Append(stale): %v", err)
			}
			return v2Batch{app}
		},
		"V1": func(cache *sketchcache.Cache) batchAppender {
			app := WrapSketchCacheStorage(&spyStorage{app: &spyV1Appender{}}, cache, nil).Appender(context.Background())
			if _, err := app.Append(0, testSeries, 200, stale); err != nil {
				t.Fatalf("Append(stale): %v", err)
			}
			return v1Batch{app}
		},
	}
	for name, open := range appendStale {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t)
			app := open(cache)
			for _, ts := range []int64{100, 300} {
				if err := app.appendFloat(ts); err != nil {
					t.Fatalf("Append: %v", err)
				}
			}
			if err := app.Commit(); err != nil {
				t.Fatalf("Commit: %v", err)
			}
			got := cacheCounts(t, cache, testSeries)
			want := map[float64]float64{1: 1, 3: 1}
			if !maps.Equal(got, want) {
				t.Errorf("cache counts = %v, want %v (the stale marker left out)", got, want)
			}
		})
	}
}
