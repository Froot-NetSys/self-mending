package self_mending

import (
	"bufio"
	"cmp"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"testing"
)

const (
	mergeEvalPhaseWindows = 16
	mergeEvalWindowSize   = 100_000
	mergeEvalRandomKeys   = 5_000
	mergeEvalHeavyKeys    = 500
)

var mergeEvalSeeds = [...]int64{73, 74, 75}

type mergeEvalRange struct {
	start    int
	sketches []SelfMendingCountMinSketch
	counts   map[string]int
	heavy    []string
	random   []string
	weighted []string
}

// Reproduce the selected Zipf workload through the first eight windows of
// its second phase. Both ranges center on the transition after window 16.
func newMergeEvalRanges(tb testing.TB, seed int64) []mergeEvalRange {
	return buildMergeEvalRanges(tb, seed, mergeEvalWindowSize, mergeEvalPhaseWindows, func(consume func(string, int)) error {
		for w := 0; w < mergeEvalPhaseWindows+8; w++ {
			exponent := 1.4
			if w >= mergeEvalPhaseWindows {
				exponent = 1.2
			}
			zipf := rand.NewZipf(rand.New(rand.NewSource(seed+int64(w)*1009)), exponent, 1, 7_000_000-1)
			for range mergeEvalWindowSize {
				consume(strconv.FormatUint(zipf.Uint64(), 10), w)
			}
		}
		return nil
	})
}

// Replay the selected trace prefix, preserving the controller's history.
// Windows 65-68 and 59-74 surround the allocation change near the broader
// traffic region. Seeds vary query samples, not the real packet stream.
func newMawiMergeEvalRanges(tb testing.TB, seed int64) []mergeEvalRange {
	tb.Helper()
	path := os.Getenv("HH_PRECISION_TRACE_KEYS")
	if path == "" {
		path = filepath.Join("tmp", "mawi-search", "mawi-20200101-centered11p1m-keys.txt")
	}
	const windowSize, transition = 50_000, 66
	return buildMergeEvalRanges(tb, seed, windowSize, transition, func(consume func(string, int)) error {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		const limit = (transition + 8) * windowSize
		count := 0
		for count < limit && scanner.Scan() {
			if key := scanner.Text(); key != "" {
				consume(key, count/windowSize)
				count++
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
		if count != limit {
			return fmt.Errorf("%s has %d non-empty keys; need %d", path, count, limit)
		}
		tb.Logf("MERGE_TRACE path=%s keys=%d inserts_per_window=%d target=0.0005 order=original seed_scope=query_sample", path, count, windowSize)
		return nil
	})
}

func buildMergeEvalRanges(tb testing.TB, seed int64, windowSize, transition int, stream func(func(string, int)) error) []mergeEvalRange {
	tb.Helper()
	var key string
	last := transition + 8
	manager, err := NewTumblingWindowManager(TumblingConfig{
		WindowSize: 1, Row: 5, NumSubSketches: 4, Retain: last,
		Seed: 0x10E568975F7EC963, SplitSeed: 0xABCDEF,
		InitCol: 1024, GlobalMinCMSCol: 128, MaxCol: 4096, TargetError: 0.0005,
		AlignedHashing: true, AlignedRelativeControl: true,
		Key: func(string, int64, float64) string { return key },
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := manager.Free(); err != nil {
			tb.Error(err)
		}
	})
	ranges := []mergeEvalRange{
		{start: transition - 2, sketches: make([]SelfMendingCountMinSketch, 4), counts: make(map[string]int)},
		{start: transition - 8, sketches: make([]SelfMendingCountMinSketch, 16), counts: make(map[string]int)},
	}
	if err := stream(func(nextKey string, w int) {
		key = nextKey
		if err := manager.Insert("merge-eval", int64(w), 1); err != nil {
			tb.Fatal(err)
		}
		for _, r := range ranges {
			if w >= r.start && w < r.start+len(r.sketches) {
				r.counts[key]++
			}
		}
	}); err != nil {
		tb.Fatal(err)
	}
	series := manager.series["merge-eval"]
	if err := series.closeCurrent(); err != nil {
		tb.Fatal(err)
	}
	for i := range ranges {
		r := &ranges[i]
		layouts := make(map[int]bool)
		for j, w := range series.closed[r.start : r.start+len(r.sketches)] {
			step, aligned := w.cms.alignedStep()
			if !aligned || !w.closed || w.Samples() != uint64(windowSize) {
				tb.Fatalf("incomplete or unaligned window %d", w.Index())
			}
			r.sketches[j] = w.cms
			layouts[step] = true
		}
		if len(layouts) < 2 || len(r.counts) < mergeEvalRandomKeys {
			tb.Fatalf("range of %d windows has %d layouts and %d distinct keys",
				len(r.sketches), len(layouts), len(r.counts))
		}
		keys := make([]string, 0, len(r.counts))
		for key := range r.counts {
			keys = append(keys, key)
		}
		slices.SortFunc(keys, func(a, b string) int {
			if byCount := cmp.Compare(r.counts[b], r.counts[a]); byCount != 0 {
				return byCount
			}
			return cmp.Compare(a, b)
		})
		r.heavy = slices.Clone(keys[:mergeEvalHeavyKeys])
		rng := rand.New(rand.NewSource(seed + int64(len(r.sketches))*10_007))
		rng.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		r.random = keys[:mergeEvalRandomKeys]
		weightedRNG := rand.New(rand.NewSource(seed + int64(len(r.sketches))*10_009))
		r.weighted = mergeEvalFrequencySample(keys, r.counts, weightedRNG)
	}
	return ranges
}

// Each draw chooses an insertion occurrence uniformly from the range. A key
// can recur in the result with probability proportional to its exact count.
func mergeEvalFrequencySample(keys []string, counts map[string]int, rng *rand.Rand) []string {
	cumulative := make([]int, len(keys))
	total := 0
	for i, key := range keys {
		total += counts[key]
		cumulative[i] = total
	}
	sample := make([]string, mergeEvalRandomKeys)
	for i := range sample {
		sample[i] = keys[sort.SearchInts(cumulative, rng.Intn(total)+1)]
	}
	return sample
}

func mergeEvalIndependentEstimate(sketches []SelfMendingCountMinSketch, key string) float64 {
	var sum float64
	for i := range sketches {
		sum += sketches[i].EstimateString(key)
	}
	return sum
}

func mergeEvalMeanP95(errors []float64) (float64, float64) {
	var sum float64
	for _, value := range errors {
		sum += value
	}
	slices.Sort(errors)
	return sum / float64(len(errors)), errors[(95*len(errors)+99)/100-1]
}

func TestVirtualMergeComparisonAccuracy(t *testing.T) {
	runVirtualMergeComparisonAccuracy(t, newMergeEvalRanges)
}

func TestMawiVirtualMergeComparisonAccuracy(t *testing.T) {
	runVirtualMergeComparisonAccuracy(t, newMawiMergeEvalRanges)
}

func runVirtualMergeComparisonAccuracy(t *testing.T, fixture func(testing.TB, int64) []mergeEvalRange) {
	t.Helper()
	if os.Getenv("RUN_VIRTUAL_MERGE_EVAL") != "1" {
		t.Skip("set RUN_VIRTUAL_MERGE_EVAL=1 to run the merge evaluation")
	}
	type pair struct {
		merged, separate []float64
		equal            int
	}
	pooled := make(map[string]*pair)
	for _, seed := range mergeEvalSeeds {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			for _, r := range fixture(t, seed) {
				cells := make([]int, len(r.sketches))
				for i, sketch := range r.sketches {
					cells[i] = sketch.CellCount()
				}
				merged, err := EfficientMerge(r.sketches)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = merged.FreeCountSketch() })
				if merged.CellCount() != slices.Max(cells) {
					t.Fatalf("merged counter count %d does not match the largest input", merged.CellCount())
				}
				t.Logf("MERGE_LAYOUT seed=%d windows=%d first_window=%d last_window=%d input_cells=%v merged_cells=%d distinct=%d",
					seed, len(cells), r.start+1, r.start+len(cells), cells, merged.CellCount(), len(r.counts))
				for _, group := range []struct {
					name string
					keys []string
				}{
					{"heavy", r.heavy},
					{"random", r.random[:mergeEvalHeavyKeys]},
					{"random", r.random},
					{"weighted", r.weighted[:mergeEvalHeavyKeys]},
					{"weighted", r.weighted},
				} {
					id := fmt.Sprintf("windows=%d group=%s keys=%d", len(r.sketches), group.name, len(group.keys))
					p := pooled[id]
					if p == nil {
						p = &pair{}
						pooled[id] = p
					}
					for _, key := range group.keys {
						exact := float64(r.counts[key])
						separate := mergeEvalIndependentEstimate(r.sketches, key)
						got := merged.EstimateString(key)
						direct := RangeEstimate(key, r.sketches)
						if !(0 < exact && exact <= separate && separate <= got && got == direct) {
							t.Fatalf("%s key=%q truth=%g separate=%g merged=%g range=%g", id, key, exact, separate, got, direct)
						}
						p.merged = append(p.merged, got-exact)
						p.separate = append(p.separate, separate-exact)
						if got == separate {
							p.equal++
						}
					}
				}
			}
		})
	}
	for id, p := range pooled {
		mergedMean, mergedP95 := mergeEvalMeanP95(p.merged)
		separateMean, separateP95 := mergeEvalMeanP95(p.separate)
		t.Logf("MERGE_ACCURACY %s observations=%d merged_mean=%.9f separate_mean=%.9f merged_p95=%.0f separate_p95=%.0f mean_extra=%.9f equal=%d",
			id, len(p.merged), mergedMean, separateMean, mergedP95, separateP95, mergedMean-separateMean, p.equal)
	}
}

func mergeEvalQueryBatch(sketch SelfMendingCountMinSketch, keys []string) float64 {
	var sum float64
	for _, key := range keys {
		sum += sketch.EstimateString(key)
	}
	return sum
}

func benchmarkVirtualMergeBatch(b *testing.B, sketches []SelfMendingCountMinSketch, keys []string) {
	b.ReportAllocs()
	var sum float64
	for b.Loop() {
		merged, err := EfficientMerge(sketches)
		if err != nil {
			b.Fatal(err)
		}
		sum += mergeEvalQueryBatch(merged, keys)
		if err := merged.FreeCountSketch(); err != nil {
			b.Fatal(err)
		}
	}
	benchSink = sum
}

// go test -run '^$' -bench '^BenchmarkVirtualMergeComparison$' -cpu=1 -count=5 -benchtime=100ms .
func BenchmarkVirtualMergeComparison(b *testing.B) {
	benchmarkVirtualMergeComparison(b, newMergeEvalRanges)
}

func BenchmarkMawiVirtualMergeComparison(b *testing.B) {
	benchmarkVirtualMergeComparison(b, newMawiMergeEvalRanges)
}

func benchmarkVirtualMergeComparison(b *testing.B, fixture func(testing.TB, int64) []mergeEvalRange) {
	heavyBatch := fmt.Sprintf("heavy=%d", mergeEvalHeavyKeys)
	for _, seed := range mergeEvalSeeds {
		b.Run(fmt.Sprintf("seed=%d", seed), func(b *testing.B) {
			for _, r := range fixture(b, seed) {
				b.Run(fmt.Sprintf("windows=%d", len(r.sketches)), func(b *testing.B) {
					b.Run("merge-only", func(b *testing.B) {
						benchmarkVirtualMergeBatch(b, r.sketches, nil)
					})
					for _, batch := range []struct {
						name string
						keys []string
					}{
						{heavyBatch, r.heavy},
						{"random=20", r.random[:20]},
						{"random=50", r.random[:50]},
						{"random=100", r.random[:100]},
						{"random=500", r.random[:500]},
						{"random=1000", r.random[:1000]},
						{"random=5000", r.random},
						{"weighted=50", r.weighted[:50]},
						{"weighted=100", r.weighted[:100]},
						{"weighted=500", r.weighted[:500]},
						{"weighted=1000", r.weighted[:1000]},
						{"weighted=5000", r.weighted},
					} {
						b.Run(batch.name, func(b *testing.B) {
							distinct := make(map[string]struct{}, len(batch.keys))
							for _, key := range batch.keys {
								distinct[key] = struct{}{}
							}
							b.Run("merge", func(b *testing.B) {
								benchmarkVirtualMergeBatch(b, r.sketches, batch.keys)
								b.ReportMetric(float64(len(distinct)), "distinct_keys")
							})
							b.Run("separate", func(b *testing.B) {
								b.ReportAllocs()
								var sum float64
								for b.Loop() {
									for _, key := range batch.keys {
										sum += mergeEvalIndependentEstimate(r.sketches, key)
									}
								}
								benchSink = sum
							})
							if batch.name == heavyBatch || len(batch.keys) == mergeEvalRandomKeys {
								b.Run("prebuilt", func(b *testing.B) {
									merged, err := EfficientMerge(r.sketches)
									if err != nil {
										b.Fatal(err)
									}
									b.Cleanup(func() { _ = merged.FreeCountSketch() })
									b.ReportAllocs()
									var sum float64
									for b.Loop() {
										sum += mergeEvalQueryBatch(merged, batch.keys)
									}
									benchSink = sum
								})
							}
						})
					}
				})
			}
		})
	}
}
