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

package promql

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

var (
	sketchCacheSketchBytesDesc = prometheus.NewDesc(
		"sketchcache_sketch_bytes",
		"Bytes of Count-Min counters the sketch cache holds for a metric in a layer, over its retained windows.",
		[]string{"layer", "metric"}, nil)
	sketchCacheBookkeepingBytesDesc = prometheus.NewDesc(
		"sketchcache_bookkeeping_bytes",
		"Estimated bytes the sketch cache spends on candidate keys (key registry and per-window key lists, or heavy-hitters heaps) for a metric in a layer.",
		[]string{"layer", "metric"}, nil)
	sketchCacheWindowsDesc = prometheus.NewDesc(
		"sketchcache_windows",
		"Retained windows, the open one included, the sketch cache holds for a metric in a layer.",
		[]string{"layer", "metric"}, nil)
)

// sketchCacheCollector exports a sketch cache's own memory, read from
// Cache.MemoryUsage at scrape time.
type sketchCacheCollector struct {
	cache *sketchcache.Cache
}

// NewSketchCacheCollector returns a collector exporting cache's memory per
// layer and metric as sketchcache_sketch_bytes, sketchcache_bookkeeping_bytes
// and sketchcache_windows.
func NewSketchCacheCollector(cache *sketchcache.Cache) prometheus.Collector {
	return sketchCacheCollector{cache: cache}
}

func (sketchCacheCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- sketchCacheSketchBytesDesc
	ch <- sketchCacheBookkeepingBytesDesc
	ch <- sketchCacheWindowsDesc
}

func (c sketchCacheCollector) Collect(ch chan<- prometheus.Metric) {
	for _, u := range c.cache.MemoryUsage() {
		ch <- prometheus.MustNewConstMetric(sketchCacheSketchBytesDesc, prometheus.GaugeValue, float64(u.SketchBytes), u.Layer, u.Metric)
		ch <- prometheus.MustNewConstMetric(sketchCacheBookkeepingBytesDesc, prometheus.GaugeValue, float64(u.BookkeepingBytes), u.Layer, u.Metric)
		ch <- prometheus.MustNewConstMetric(sketchCacheWindowsDesc, prometheus.GaugeValue, float64(u.Windows), u.Layer, u.Metric)
	}
}
