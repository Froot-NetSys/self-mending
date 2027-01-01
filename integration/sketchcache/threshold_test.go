package sketchcache

import (
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// TestAboveThresholdIsCompleteAgainstBruteForce: random skewed traffic over
// 6 windows; for every range of N windows ending at every boundary, the
// answer to sum > N x theta holds every key whose true sum exceeds it
// (recall 1), each returned value is at least the key's true sum, and a
// threshold below N x theta_min is declined.
func TestAboveThresholdIsCompleteAgainstBruteForce(t *testing.T) {
	const theta = 400.0
	for _, cfg := range []Config{
		{WindowMS: 1000, Retain: 8, InitCol: 64, TopKInitCol: 128, TopKSketch: SketchCMS},
		{WindowMS: 1000, Retain: 8, InitCol: 64, TargetError: 50, TopKInitCol: 256, TopKController: ControllerAlignedEWMA, TopKSubSketches: 4},
	} {
		cfg.TopKGroupBy = map[string][]string{"bytes": {"src"}}
		cfg.TopKThreshold = theta
		c, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		rng := rand.New(rand.NewPCG(1, 2))
		const windows = 6
		truth := make([]map[string]float64, windows)
		for w := range windows {
			truth[w] = map[string]float64{}
			var batch []Sample
			for i := 0; i < 3000; i++ {
				k := "s" + strconv.Itoa(int(rng.ExpFloat64()*40)) // skewed keys
				v := float64(1 + rng.IntN(20))
				truth[w][k] += v
				batch = append(batch, Sample{Labels: labels.FromStrings("__name__", "bytes", "src", k), T: int64(w)*1000 + 1 + int64(i%999), V: v})
			}
			if _, err := c.InsertBatch(batch); err != nil {
				t.Fatal(err)
			}
		}
		c.InsertBatch([]Sample{{Labels: labels.FromStrings("__name__", "bytes", "src", "x"), T: windows*1000 + 1, V: 1}})
		checked := 0
		for n := 1; n <= 3; n++ {
			for end := n; end <= windows; end++ {
				q := TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: int64(n) * 1000, Agg: true, Grouping: []string{"src"}}
				thetaW := float64(n) * theta
				got, _, ok, err := c.AboveThreshold(q, thetaW, int64(end)*1000)
				if err != nil || !ok {
					t.Fatalf("n=%d end=%d: ok %v err %v", n, end, ok, err)
				}
				est := map[string]float64{}
				for _, g := range got {
					est[g.Labels.Get("src")] = g.Value
					if g.Value <= thetaW {
						t.Fatalf("returned %v at or below theta %g", g, thetaW)
					}
				}
				sums := map[string]float64{}
				for w := end - n; w < end; w++ {
					for k, v := range truth[w] {
						sums[k] += v
					}
				}
				for k, v := range sums {
					e, in := est[k]
					if v > thetaW && !in {
						t.Fatalf("n=%d end=%d: key %s with true sum %g > %g missing", n, end, k, v, thetaW)
					}
					if in && e < v {
						t.Fatalf("estimate %g below the true sum %g", e, v)
					}
					if v > thetaW {
						checked++
					}
				}
				if c.ThresholdCanAnswer(q, thetaW*0.99) {
					t.Fatal("theta / N below the admission threshold must be declined")
				}
			}
		}
		if checked == 0 {
			t.Fatal("no true heavy hitter: the test checks nothing")
		}
		if c.TopKCanAnswer(TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: 1000, K: 3, Agg: true, Grouping: []string{"src"}}) {
			t.Fatal("threshold sets must not answer top-k")
		}
	}
	if _, err := New(Config{WindowMS: 1000, Retain: 2, TopKThreshold: 1, TopKHeavyHitters: 3}); err == nil {
		t.Fatal("threshold and heavy_hitters together must be rejected")
	}
}
