package e2e

import (
	"sort"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
	"github.com/froot-netsys/self-mending/integration/sketchcache"
)

// hhQuery is the heavy-hitter query the calibration scores: top-k (P1) or,
// when Theta > 0, the threshold query (P6): every source whose bytes over a
// range of N windows exceed N x Theta.
type hhQuery struct {
	Metric string // the byte-delta metric (LabelMode.MetricName)
	Label  string // the key label the query groups by (src_ip, key)
	K      int
	Theta  float64 // per-window threshold theta_1m; 0 for top-k
}

func (h hhQuery) threshold() bool { return h.Theta > 0 }

// truth is the exact answer over a range of n windows from its per-source
// sums, best first: the top K, or every source above n x Theta.
func (h hhQuery) truth(sums map[string]uint64, n int) []pcapanomaly.PrometheusTopK {
	if !h.threshold() {
		return TopKOf(sums, h.K)
	}
	return AboveOf(sums, h.Theta*float64(n))
}

// AboveOf is every source whose bytes exceed theta, largest first (ties to
// the smaller key).
func AboveOf(sums map[string]uint64, theta float64) []pcapanomaly.PrometheusTopK {
	var out []pcapanomaly.PrometheusTopK
	for k, v := range sums {
		if float64(v) > theta {
			out = append(out, pcapanomaly.PrometheusTopK{SourceIP: k, Bytes: float64(v)})
		}
	}
	SortTopK(out)
	return out
}

// answer queries cache over (tMS - n windows, tMS] as the patched engine
// does for this query.
func (h hhQuery) answer(cache *sketchcache.Cache, q sketchcache.TopKQuery, n int, tMS int64) ([]sketchcache.TopKGroup, sketchcache.TopKStats, bool, error) {
	if !h.threshold() {
		q.K = h.K
		return cache.TopK(q, tMS)
	}
	return cache.AboveThreshold(q, h.Theta*float64(n), tMS)
}

// ThetaForMeanCount is the per-window threshold theta at which the mean,
// over windows, of the number of sources above theta is about count: the
// largest theta with mean count >= count.
func ThetaForMeanCount(windows []map[string]uint64, count float64) float64 {
	var all []uint64
	for _, w := range windows {
		for _, v := range w {
			all = append(all, v)
		}
	}
	if len(windows) == 0 || len(all) == 0 {
		return 0
	}
	sort.Slice(all, func(i, j int) bool { return all[i] > all[j] })
	// mean count above theta = (#values > theta) / windows.
	i := int(count*float64(len(windows))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(all) {
		i = len(all) - 1
	}
	// theta just below the i-th largest value keeps i+1 values above it.
	return float64(all[i]) - 1
}

// ThetaForTrace scans the trace and returns ThetaForMeanCount over its
// whole windows, with the number of sources above theta per window.
func ThetaForTrace(paths []string, flush, duration, window time.Duration, count float64) (float64, []int, error) {
	oracle := pcapanomaly.NewExactOracle(window)
	tr, err := WalkTrace(paths, flush, duration, func(e pcapanomaly.Event) error { oracle.Add(e); return nil })
	if err != nil {
		return 0, nil, err
	}
	var wins []map[string]uint64
	for e := ceilTo(tr.Start, window).Add(window); !e.After(tr.End); e = e.Add(window) {
		wins = append(wins, oracle.Sums(e.Add(-window), e))
	}
	th := ThetaForMeanCount(wins, count)
	counts := make([]int, len(wins))
	for i, w := range wins {
		for _, v := range w {
			if float64(v) > th {
				counts[i]++
			}
		}
	}
	return th, counts, nil
}
