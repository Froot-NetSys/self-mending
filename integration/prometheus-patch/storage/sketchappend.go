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
	"log/slog"

	"github.com/prometheus/prometheus/model/histogram"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/model/value"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// WrapSketchCacheAppendable wraps inner so every plain float sample committed
// through it is also inserted into cache, in addition to being forwarded to
// inner unchanged. Cache insert errors are logged to logger
// (nil discards them).
//
// A nil cache returns inner unchanged, so a caller can wire this in
// unconditionally at a construction site (see cmd/prometheus/main.go's
// scrape.NewManager call) at zero cost when the sketch cache feature is
// disabled -- there is no separate "is it enabled" branch to keep in sync.
func WrapSketchCacheAppendable(inner AppendableV2, cache *sketchcache.Cache, logger *slog.Logger) AppendableV2 {
	if cache == nil {
		return inner
	}
	return &sketchCacheAppendable{inner: inner, sink: newSketchCacheSink(cache, logger)}
}

type sketchCacheAppendable struct {
	inner AppendableV2
	sink  sketchCacheSink
}

func (a *sketchCacheAppendable) AppenderV2(ctx context.Context) AppenderV2 {
	return &sketchCacheAppender{AppenderV2: a.inner.AppenderV2(ctx), pending: pendingSamples{sink: a.sink}}
}

// sketchCacheSink is the cache plus the logger its insert errors go to,
// shared by every appender one wrapper hands out.
type sketchCacheSink struct {
	cache  *sketchcache.Cache
	logger *slog.Logger
}

func newSketchCacheSink(cache *sketchcache.Cache, logger *slog.Logger) sketchCacheSink {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return sketchCacheSink{cache: cache, logger: logger}
}

// pendingSamples buffers accepted float samples until the wrapped Commit
// succeeds. Inserting at Append time instead would double-count: when the
// TSDB rejects any sample of a remote-write request (out of order, duplicate,
// too old) the receiver rolls back the whole batch and the client retries it,
// but the cache has no rollback, so every sample of the batch that went in
// before the rejection would be counted again by the retry.
//
// Holding ls past Append is safe: Labels values are immutable in the default
// build, and the TSDB head appender holds them the same way until Commit.
type pendingSamples struct {
	sink    sketchCacheSink
	samples []sketchcache.Sample
}

// add buffers one accepted float sample. Stale markers are skipped: the
// engine ignores them, while the cache would count them under a count rollup
// and add NaN under a sum rollup.
func (p *pendingSamples) add(ls labels.Labels, t int64, v float64) {
	if value.IsStaleNaN(v) {
		return
	}
	p.samples = append(p.samples, sketchcache.Sample{Labels: ls, T: t, V: v})
}

// flush inserts the buffered samples into the cache, after the wrapped Commit
// succeeded. The samples are already durable in the TSDB, so an insert error
// cannot fail the commit: it is logged, and the cache window simply misses
// that sample, as it would a dropped late sample. The buffer goes in as one
// batch, so the cache locks a metric's sketch once per run of that metric's
// samples, not once per sample.
func (p *pendingSamples) flush() {
	if failed, firstErr := p.sink.cache.InsertBatch(p.samples); failed > 0 {
		p.sink.logger.Warn("Dropped committed samples the sketch cache failed to insert", "num_dropped", failed, "err", firstErr)
	}
	p.reset()
}

// reset empties the buffer but keeps its capacity for the appender's next
// batch.
func (p *pendingSamples) reset() {
	clear(p.samples) // drop label references so they can be collected
	p.samples = p.samples[:0]
}

// sketchCacheAppender embeds the wrapped AppenderV2 so every other method
// passes through untouched. Append forwards unconditionally and buffers an
// accepted plain float sample; Commit inserts the buffer into the cache only
// once the wrapped Commit succeeded; Rollback drops it.
type sketchCacheAppender struct {
	AppenderV2
	pending pendingSamples
}

func (a *sketchCacheAppender) Append(
	ref SeriesRef, ls labels.Labels, st, t int64, v float64,
	h *histogram.Histogram, fh *histogram.FloatHistogram, opts AppendV2Options,
) (SeriesRef, error) {
	ref, err := a.AppenderV2.Append(ref, ls, st, t, v, h, fh, opts)
	// Only plain float samples (h == nil && fh == nil) go into the cache:
	// every query shape it answers (see promql/sketchcache.go) reads a float
	// series. An AppendPartialError means the sample was written and only its
	// exemplars failed (the scrape loop counts it as appended), so it counts.
	if (err == nil || errors.As(err, new(*AppendPartialError))) && h == nil && fh == nil {
		a.pending.add(ls, t, v)
	}
	return ref, err
}

func (a *sketchCacheAppender) Commit() error {
	if err := a.AppenderV2.Commit(); err != nil {
		a.pending.reset()
		return err
	}
	a.pending.flush()
	return nil
}

func (a *sketchCacheAppender) Rollback() error {
	a.pending.reset()
	return a.AppenderV2.Rollback()
}

// WrapSketchCacheStorage wraps s so every plain float sample committed through
// either appender API is also inserted into cache. The remote-write receiver
// appends through Appender and the OTLP receiver through AppenderV2; both reach
// the storage the web handler holds, not the scrape manager's appendable, so
// without this wrapper remote-written samples never reach the cache.
//
// A nil cache returns s unchanged, as WrapSketchCacheAppendable does.
func WrapSketchCacheStorage(s Storage, cache *sketchcache.Cache, logger *slog.Logger) Storage {
	if cache == nil {
		return s
	}
	return &sketchCacheStorage{Storage: s, sink: newSketchCacheSink(cache, logger)}
}

// sketchCacheStorage embeds the wrapped Storage so queries and every other
// method pass through untouched; only the two appender constructors wrap.
type sketchCacheStorage struct {
	Storage
	sink sketchCacheSink
}

func (s *sketchCacheStorage) Appender(ctx context.Context) Appender {
	return &sketchCacheAppenderV1{Appender: s.Storage.Appender(ctx), pending: pendingSamples{sink: s.sink}}
}

func (s *sketchCacheStorage) AppenderV2(ctx context.Context) AppenderV2 {
	return &sketchCacheAppender{AppenderV2: s.Storage.AppenderV2(ctx), pending: pendingSamples{sink: s.sink}}
}

// sketchCacheAppenderV1 is sketchCacheAppender for the V1 Appender API, whose
// Append only carries float samples (histograms go through AppendHistogram,
// which passes through untouched).
type sketchCacheAppenderV1 struct {
	Appender
	pending pendingSamples
}

func (a *sketchCacheAppenderV1) Append(ref SeriesRef, ls labels.Labels, t int64, v float64) (SeriesRef, error) {
	ref, err := a.Appender.Append(ref, ls, t, v)
	if err == nil {
		a.pending.add(ls, t, v)
	}
	return ref, err
}

func (a *sketchCacheAppenderV1) Commit() error {
	if err := a.Appender.Commit(); err != nil {
		a.pending.reset()
		return err
	}
	a.pending.flush()
	return nil
}

func (a *sketchCacheAppenderV1) Rollback() error {
	a.pending.reset()
	return a.Appender.Rollback()
}
