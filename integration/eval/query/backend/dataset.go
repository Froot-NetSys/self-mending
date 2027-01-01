package backend

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/froot-netsys/self-mending/integration/eval/query"
)

// Dataset is one window-count shape's synthetic data, laid out on real
// wall-clock time and ready to push into a Prometheus-API backend.
//
// # From a bag of values to a real time series
//
// The in-memory generator has no notion of real time: a window is just
// InsertsPerWindow draws from a Zipf domain, and a sketch counts how often each
// value came up. The equivalent in a TSDB is one series PER DRAWN VALUE,
// carrying one sample per occurrence, so that counting the samples of a series
// over a range is counting the occurrences of that value -- exactly what the
// sketch estimates.
//
// That is why the drawn value becomes a LABEL (`key`) rather than the sample
// value. The obvious alternative, writing the value as the sample value and
// asking for count_over_time(m == v [range]), is not expressible: a PromQL
// range selector attaches to a selector, not to a comparison, so `m == v [1h]`
// does not parse in either engine, and the subquery that would parse
// (`(m == v)[1h:10ms]`) counts evaluation steps under 5-minute lookback rather
// than samples, which is a different question with a different answer. The
// label encoding asks the intended question in one valid, idiomatic query.
//
// # Time layout
//
// Sample i of the shape's flattened stream (window-major, InsertsPerWindow per
// window) lands at EndMS - (Samples-1-i)*intervalMS. Consecutive samples are
// therefore one interval apart, every key's own series is strictly increasing
// in time (a TSDB requirement), and window w occupies the real time bucket
// (EndMS - (Windows-w)*WindowMS, EndMS - (Windows-1-w)*WindowMS]. A
// count_over_time over the whole RangeMS is then the exact analog of merging
// all Windows sketches and estimating each key.
type Dataset struct {
	// Metric is the metric name every one of this shape's series is written
	// under. It lives here rather than being passed to each query builder so
	// the write side and the read side cannot disagree about it.
	Metric string
	// Shape is the `shape` label value that distinguishes this window count's
	// series from every other shape's. Run is a per-run id; both are matched on
	// in every query, so re-running against a long-lived container writes fresh
	// series instead of colliding with an earlier run at overlapping
	// timestamps.
	Shape string
	Run   string

	Windows int
	Samples int

	EndMS    int64 // timestamp of the newest sample, and the query evaluation time
	WindowMS int64 // wall-clock length of one tumbling window
	RangeMS  int64 // Windows * WindowMS: the count_over_time range

	// Series is one entry per distinct drawn value, sorted by key so a run is
	// reproducible down to the request bytes.
	Series []KeySeries
}

// KeySeries is every occurrence of one drawn value, as timestamps.
type KeySeries struct {
	Key          string
	TimestampsMS []int64
}

// BuildDataset lays one window-count shape out on wall-clock time. The values
// come from query.WindowValues -- the same draws BuildWorkload inserts into
// sketches -- so both halves of Figure 2 measure the same data.
func BuildDataset(cfg Config, runID string, windows int, endMS int64) *Dataset {
	values := query.WindowValues(cfg.Workload, windows)

	total := windows * cfg.Workload.InsertsPerWindow
	windowMS := int64(cfg.Workload.InsertsPerWindow) * cfg.SampleIntervalMS
	d := &Dataset{
		Metric:   cfg.Metric,
		Shape:    fmt.Sprintf("w%d", windows),
		Run:      runID,
		Windows:  windows,
		Samples:  total,
		EndMS:    endMS,
		WindowMS: windowMS,
		RangeMS:  int64(windows) * windowMS,
	}

	byKey := make(map[string][]int64)
	slot := 0
	for _, window := range values {
		for _, v := range window {
			key := query.FormatKey(v)
			byKey[key] = append(byKey[key], endMS-int64(total-1-slot)*cfg.SampleIntervalMS)
			slot++
		}
	}

	d.Series = make([]KeySeries, 0, len(byKey))
	for key, ts := range byKey {
		d.Series = append(d.Series, KeySeries{Key: key, TimestampsMS: ts})
	}
	sort.Slice(d.Series, func(i, j int) bool { return d.Series[i].Key < d.Series[j].Key })
	return d
}

// CountExpr is the multi-window range query, as the equivalent of scoring
// len(keys) keys across Windows merged sketches:
//
//	count_over_time(<metric>{run="r…",shape="w16",key=~"0|1|…|63"}[640000ms])
//
// One query returns one series per matched key, which the caller sums into a
// Checksum -- deliberately mirroring the in-process baselines, which also score
// the whole key set in one operation rather than one call per key. Summing
// server-side with sum() would have hidden the per-key response, and the
// response size growing with the key count is a real part of what a fallback
// costs.
func (d *Dataset) CountExpr(keys []string) string {
	return fmt.Sprintf("count_over_time(%s{run=%q,shape=%q,key=~%q}[%dms])",
		d.Metric, d.Run, d.Shape, keyAlternation(keys), d.RangeMS)
}

// TotalExpr is the readiness probe: how many of this shape's samples the
// backend can currently see, across every key rather than the queried subset.
// Polling it to equal Dataset.Samples is what makes "ingested and queryable" a
// condition to wait on rather than a sleep to guess at.
func (d *Dataset) TotalExpr() string {
	return fmt.Sprintf("sum(count_over_time(%s{run=%q,shape=%q}[%dms]))",
		d.Metric, d.Run, d.Shape, d.RangeMS)
}

// keyAlternation renders the queried keys as a regex alternation. Prometheus
// and VictoriaMetrics both anchor `=~` matchers fully, so a bare alternation of
// quoted literals selects exactly these keys; both also recognise an
// all-literal alternation and turn it into a set lookup rather than a scan.
func keyAlternation(keys []string) string {
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = regexp.QuoteMeta(k)
	}
	return strings.Join(quoted, "|")
}
