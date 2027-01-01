package sketchcache

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/prometheus/model/labels"
)

// The insert benchmarks replay a MAWI-like flow workload into the shared
// per-metric sketch: benchKeys src_ip series of one metric, keyed by src_ip,
// one remote-write request of benchBatch samples per 100 ms flush. A batch
// visits benchBatch consecutive keys, so every key is seen once per
// benchKeys/benchBatch flushes, with a heavy-tailed value per key.
const (
	benchMetric  = "network_flow_bytes_observed"
	benchKeys    = 100_000
	benchBatch   = 2000
	benchFlushMS = 100
	benchWindow  = 10_000 // 100 flushes per window
)

type benchSample struct {
	ls labels.Labels
	v  float64
}

var benchSeries = sync.OnceValue(func() []benchSample {
	out := make([]benchSample, benchKeys)
	for i := range out {
		ip := fmt.Sprintf("10.%d.%d.%d", i>>16, (i>>8)&0xff, i&0xff)
		out[i] = benchSample{
			ls: labels.FromStrings(labels.MetricName, benchMetric, "src_ip", ip),
			v:  1e6 / float64(i+1),
		}
	}
	return out
})

// benchSketches are the two sketch configurations of the e2e arms: the
// adaptive self-mending sketch, and a fixed-width one (min = max = init
// width), which is the fixed CMS arm's insert path.
var benchSketches = []struct {
	name string
	cfg  Config
}{
	{"self_mending", Config{
		WindowMS: benchWindow, Retain: 64, InitCol: 256,
		TopKInitCol: 1024,
		TopKGroupBy: map[string][]string{benchMetric: {"src_ip"}},
	}},
	{"fixed_width", Config{
		WindowMS: benchWindow, Retain: 64, InitCol: 256,
		TopKInitCol: 1024, TopKMinCol: 1024, TopKMaxCol: 1024,
		TopKGroupBy: map[string][]string{benchMetric: {"src_ip"}},
	}},
}

func newBenchCache(b *testing.B, cfg Config) *Cache {
	b.Helper()
	c, err := New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	return c
}

// benchFlush builds the remote-write batch of flush number n.
func benchFlush(n int64, buf []Sample) []Sample {
	series := benchSeries()
	buf = buf[:0]
	t := (n + 1) * benchFlushMS
	for j := range benchBatch {
		s := series[(n*benchBatch+int64(j))%benchKeys]
		buf = append(buf, Sample{Labels: s.ls, T: t, V: s.v})
	}
	return buf
}

func insertBenchBatch(b *testing.B, c *Cache, batch []Sample) {
	if _, err := c.InsertBatch(batch); err != nil {
		b.Fatal(err)
	}
}

var benchTopK = TopKQuery{
	Metric: benchMetric, Func: "sum_over_time", RangeMS: benchWindow,
	K: 10, Agg: true, Grouping: []string{"src_ip"},
}

// queryLoop runs the e2e query, topk(10, sum by (src_ip)
// (sum_over_time(m[window]))), back to back against the newest full window
// until stop is closed, and reports how many it answered and the slowest.
func queryLoop(c *Cache, now *atomic.Int64, stop <-chan struct{}) (wait func() (int, time.Duration)) {
	var (
		n       int
		slowest time.Duration
		done    = make(chan struct{})
	)
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			tMS := now.Load() / benchWindow * benchWindow
			start := time.Now()
			_, _, ok, err := c.TopK(benchTopK, tMS)
			if d := time.Since(start); ok && err == nil {
				n++
				slowest = max(slowest, d)
			} else {
				time.Sleep(time.Millisecond)
			}
		}
	}()
	return func() (int, time.Duration) { <-done; return n, slowest }
}

func reportLatencies(b *testing.B, lat []time.Duration, prefix string) {
	if len(lat) == 0 {
		return
	}
	slices.Sort(lat)
	b.ReportMetric(float64(lat[len(lat)/2].Microseconds()), prefix+"p50-us")
	b.ReportMetric(float64(lat[len(lat)*99/100].Microseconds()), prefix+"p99-us")
	b.ReportMetric(float64(lat[len(lat)-1].Microseconds()), prefix+"max-us")
}

// BenchmarkInsertBatch is ingest throughput: one remote-write batch per
// iteration, from one writer or from several concurrent ones (the receiver
// serves concurrent requests), with windows rolling over every 100 flushes.
// Every key is seen before the timer starts, so this is the steady state.
func BenchmarkInsertBatch(b *testing.B) {
	for _, sk := range benchSketches {
		for _, writers := range []int{1, 8} {
			b.Run(sk.name+"/writers="+strconv.Itoa(writers), func(b *testing.B) {
				c := newBenchCache(b, sk.cfg)
				var (
					buf   []Sample
					flush atomic.Int64
					wg    sync.WaitGroup
				)
				for range benchKeys / benchBatch {
					buf = benchFlush(flush.Add(1), buf)
					insertBenchBatch(b, c, buf)
				}
				last := flush.Load() + int64(b.N)
				b.ReportAllocs()
				b.ResetTimer()
				for range writers {
					wg.Go(func() {
						var buf []Sample
						for {
							n := flush.Add(1)
							if n > last {
								return
							}
							buf = benchFlush(n, buf)
							insertBenchBatch(b, c, buf)
						}
					})
				}
				wg.Wait()
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*benchBatch), "ns/sample")
			})
		}
	}
}

// BenchmarkInsertBatchLatency times every batch of a single writer, with and
// without a reader running the e2e topk query back to back: the
// remote-write receiver's view of reader/writer contention. rollover-max-us
// is the slowest batch that closed a window and opened the next. Run it
// with -benchtime of a few hundred x, so it crosses several windows and
// overlaps many queries.
func BenchmarkInsertBatchLatency(b *testing.B) {
	for _, sk := range benchSketches {
		for _, queries := range []bool{false, true} {
			b.Run(sk.name+"/queries="+strconv.FormatBool(queries), func(b *testing.B) {
				c := newBenchCache(b, sk.cfg)
				var (
					buf []Sample
					now atomic.Int64
				)
				// Fill two windows so the query has a full one to read.
				flush := int64(0)
				for ; flush < 2*benchWindow/benchFlushMS; flush++ {
					buf = benchFlush(flush, buf)
					insertBenchBatch(b, c, buf)
				}
				now.Store((flush + 1) * benchFlushMS)

				stop := make(chan struct{})
				wait := func() (int, time.Duration) { return 0, 0 }
				if queries {
					wait = queryLoop(c, &now, stop)
				}
				lat := make([]time.Duration, 0, b.N)
				var rollover time.Duration
				b.ResetTimer()
				for range b.N {
					buf = benchFlush(flush, buf)
					start := time.Now()
					insertBenchBatch(b, c, buf)
					d := time.Since(start)
					lat = append(lat, d)
					if buf[0].T%benchWindow == 0 { // first batch of a window
						rollover = max(rollover, d)
					}
					flush++
					now.Store((flush + 1) * benchFlushMS)
				}
				b.StopTimer()
				close(stop)
				n, slowestQuery := wait()
				reportLatencies(b, lat, "batch-")
				b.ReportMetric(float64(rollover.Microseconds()), "rollover-max-us")
				if queries {
					b.ReportMetric(float64(n), "queries")
					b.ReportMetric(float64(slowestQuery.Microseconds()), "query-max-us")
				}
			})
		}
	}
}

// BenchmarkTopKQuery is the e2e query's latency, topk(10, sum by (src_ip)
// (sum_over_time(m[window]))), over a full window holding every key.
func BenchmarkTopKQuery(b *testing.B) {
	for _, sk := range benchSketches {
		b.Run(sk.name, func(b *testing.B) {
			c := newBenchCache(b, sk.cfg)
			var buf []Sample
			flush := int64(0)
			for ; flush < 2*benchWindow/benchFlushMS; flush++ {
				buf = benchFlush(flush, buf)
				insertBenchBatch(b, c, buf)
			}
			tMS := (flush + 1) * benchFlushMS / benchWindow * benchWindow
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, _, ok, err := c.TopK(benchTopK, tMS); !ok || err != nil {
					b.Fatalf("TopK declined: %v", err)
				}
			}
		})
	}
}

// BenchmarkTopKQueryExpiredKeys queries the newest window after `windows`
// windows of churn: every window brings benchChurnKeys new src_ip keys, and
// only the last 4 windows are retained. Query time, query allocation and the
// live heap (heap-MB, after GC) should not grow with the keys of windows
// already evicted.
func BenchmarkTopKQueryExpiredKeys(b *testing.B) {
	const benchChurnKeys = 20_000
	for _, windows := range []int{4, 16, 64} {
		b.Run("windows="+strconv.Itoa(windows), func(b *testing.B) {
			c := newBenchCache(b, Config{
				WindowMS: benchWindow, Retain: 4, InitCol: 256, TopKInitCol: 1024,
				TopKGroupBy: map[string][]string{benchMetric: {"src_ip"}},
			})
			batch := make([]Sample, 0, benchBatch)
			flush := func() {
				if _, err := c.InsertBatch(batch); err != nil {
					b.Fatal(err)
				}
				batch = batch[:0]
			}
			for w := range windows + 1 { // the last window only closes window `windows`
				ts := int64(w) * benchWindow
				for j := range benchChurnKeys {
					id := w*benchChurnKeys + j
					ls := labels.FromStrings(labels.MetricName, benchMetric,
						"src_ip", fmt.Sprintf("%d.%d.%d.%d", id>>24, (id>>16)&0xff, (id>>8)&0xff, id&0xff))
					batch = append(batch, Sample{Labels: ls, T: ts + int64(j%benchWindow), V: float64(j%97 + 1)})
					if len(batch) == benchBatch {
						flush()
					}
				}
				flush()
			}
			tMS := int64(windows) * benchWindow
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, _, ok, err := c.TopK(benchTopK, tMS); !ok || err != nil {
					b.Fatalf("TopK declined: %v", err)
				}
			}
			b.ReportMetric(float64(ms.HeapAlloc)/(1<<20), "heap-MB")
		})
	}
}

// fillRecurring ingests `windows` windows in which the same `keys` src_ip
// series each send one sample, then opens one more window so the last is
// closed. keyedBySrc keys the sketch by src_ip; otherwise by series identity.
func fillRecurring(b *testing.B, keys, windows, retain int, keyedBySrc bool) *Cache {
	cfg := Config{WindowMS: benchWindow, Retain: retain, InitCol: 256, TopKInitCol: 1024}
	if keyedBySrc {
		cfg.TopKGroupBy = map[string][]string{benchMetric: {"src_ip"}}
	}
	c := newBenchCache(b, cfg)
	series := make([]labels.Labels, keys)
	for id := range series {
		series[id] = labels.FromStrings(labels.MetricName, benchMetric, "instance", "collector-1",
			"src_ip", fmt.Sprintf("%d.%d.%d.%d", id>>24, (id>>16)&0xff, (id>>8)&0xff, id&0xff))
	}
	batch := make([]Sample, 0, benchBatch)
	for w := range windows + 1 {
		n := keys
		if w == windows {
			n = 1
		}
		for id := range n {
			batch = append(batch, Sample{Labels: series[id], T: int64(w)*benchWindow + 1 + int64(id%(benchWindow-1)), V: 1})
			if len(batch) == benchBatch || id == n-1 {
				if _, err := c.InsertBatch(batch); err != nil {
					b.Fatal(err)
				}
				batch = batch[:0]
			}
		}
	}
	return c
}

// BenchmarkTopKMemoryRecurringKeys reports the live heap (heap-MB, after GC)
// when the same 100k series send a sample in every window and 12 windows
// are retained: the registry should hold each key once, not once per window.
func BenchmarkTopKMemoryRecurringKeys(b *testing.B) {
	for _, bySrc := range []bool{false, true} {
		name := "key=series"
		if bySrc {
			name = "key=src_ip"
		}
		b.Run(name, func(b *testing.B) {
			var heap float64
			for range b.N {
				runtime.GC()
				var before runtime.MemStats
				runtime.ReadMemStats(&before)
				c := fillRecurring(b, 100_000, 13, 12, bySrc)
				runtime.GC()
				var after runtime.MemStats
				runtime.ReadMemStats(&after)
				heap = float64(after.HeapAlloc-before.HeapAlloc) / (1 << 20)
				runtime.KeepAlive(c)
			}
			b.ReportMetric(heap, "heap-MB")
		})
	}
}

// BenchmarkTopKSnapshotLockHold times the part of a topk query that holds
// the bucket lock (snapshotRange), over 1, 2 and 4 windows of the same 100k
// keys: it should not grow with the key count.
func BenchmarkTopKSnapshotLockHold(b *testing.B) {
	c := fillRecurring(b, 100_000, 5, 8, true)
	bucket := c.topk.buckets[benchMetric]
	for _, windows := range []int64{1, 2, 4} {
		b.Run("windows="+strconv.FormatInt(windows, 10), func(b *testing.B) {
			tMS := int64(5) * benchWindow
			for range b.N {
				benchSnapshot(c.topk, bucket, benchMetric, tMS-windows*benchWindow, tMS-1)
			}
		})
	}
}

// BenchmarkPointQuery is a P5 point query for one src_ip over one window of
// `keys` keys, closed or still open, for a key the window holds and for one
// it never saw.
func BenchmarkPointQuery(b *testing.B) {
	for _, keys := range []int{100_000, 545_000} {
		for _, closed := range []bool{true, false} {
			for _, seen := range []bool{true, false} {
				name := fmt.Sprintf("keys=%d/closed=%v/seen=%v", keys, closed, seen)
				b.Run(name, func(b *testing.B) {
					c := newBenchCache(b, Config{
						WindowMS: benchWindow, Retain: 4, InitCol: 256, TopKInitCol: 1024,
						TopKGroupBy: map[string][]string{benchMetric: {"src_ip"}},
					})
					ip := func(id int) string {
						return fmt.Sprintf("%d.%d.%d.%d", id>>24, (id>>16)&0xff, (id>>8)&0xff, id&0xff)
					}
					batch := make([]Sample, 0, benchBatch)
					for id := range keys {
						ls := labels.FromStrings(labels.MetricName, benchMetric, "src_ip", ip(id))
						batch = append(batch, Sample{Labels: ls, T: 1 + int64(id%benchWindow), V: 1}) // window (0, W]
						if len(batch) == benchBatch || id == keys-1 {
							if _, err := c.InsertBatch(batch); err != nil {
								b.Fatal(err)
							}
							batch = batch[:0]
						}
					}
					tMS := int64(benchWindow)
					if closed { // open window 1, closing window 0
						ls := labels.FromStrings(labels.MetricName, benchMetric, "src_ip", ip(keys))
						if _, err := c.InsertBatch([]Sample{{Labels: ls, T: benchWindow + 1, V: 1}}); err != nil {
							b.Fatal(err)
						}
					}
					src := ip(keys / 2)
					if !seen {
						src = "absent"
					}
					q := PointQuery{Metric: benchMetric, Func: "sum_over_time", RangeMS: benchWindow,
						Grouping: []string{"src_ip"},
						Matchers: []*labels.Matcher{labels.MustNewMatcher(labels.MatchEqual, "src_ip", src)}}
					b.ReportAllocs()
					b.ResetTimer()
					for range b.N {
						if groups, _, ok := c.Point(q, tMS); !ok || (len(groups) == 1) != seen {
							b.Fatalf("Point: ok=%v groups=%v", ok, groups)
						}
					}
				})
			}
		}
	}
}
