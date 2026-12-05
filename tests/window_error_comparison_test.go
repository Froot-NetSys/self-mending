package tests

import (
	"math"
	"os"
	"sort"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
	"github.com/froot-netsys/self-mending/baselines/scream"
)

// These experiments evaluate the ground-truth counterpart of the relative
// controller signal. Actual errors are observed after each insertion and
// normalized by the insertion count at that time, then averaged at window end.
// The top-twenty view restricts those observations to the window's heaviest keys.
func TestZipfWindowErrorComparison(t *testing.T) {
	if os.Getenv("RUN_WINDOW_ERROR_COMPARE") != "1" {
		t.Skip("set RUN_WINDOW_ERROR_COMPARE=1 to run the window error experiments")
	}
	runSelectedZipfComparison(t, runWindowErrorComparison)
}

func TestMawiWindowErrorComparison(t *testing.T) {
	if os.Getenv("RUN_WINDOW_ERROR_COMPARE") != "1" {
		t.Skip("set RUN_WINDOW_ERROR_COMPARE=1 to run the window error experiments")
	}
	runSelectedMawiComparison(t, runWindowErrorComparison)
}

func windowRelativeErrors(t *testing.T, keys map[string]uint64, actual map[string][2]actualErrorAccumulator) ([2]float64, uint64) {
	t.Helper()
	// For all insertions, weighting each sub-sketch's actual relative-error
	// average by its insertion fraction reduces to this global sample average,
	// as in the existing self-measurement accuracy tests. The heavy-key view
	// conditions the same observations on membership in the selected key set.
	var sums [2]float64
	var samples uint64
	for key, count := range keys {
		measurements, ok := actual[key]
		if !ok || count == 0 {
			t.Fatalf("missing insertion-error observations for %q", key)
		}
		for algorithm, measurement := range measurements {
			if measurement.samples != count {
				t.Fatalf("key %q has %d error observations, want %d", key, measurement.samples, count)
			}
			sums[algorithm] += measurement.relativeSum
		}
		samples += count
	}
	if samples == 0 {
		t.Fatal("window error requires insertion-error observations")
	}
	return [2]float64{sums[0] / float64(samples), sums[1] / float64(samples)}, samples
}

func windowErrorQueryGroups(truth map[string]uint64, topK int) [2]map[string]uint64 {
	type keyCount struct {
		key   string
		count uint64
	}
	ranked := make([]keyCount, 0, len(truth))
	for key, count := range truth {
		ranked = append(ranked, keyCount{key, count})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].count != ranked[j].count {
			return ranked[i].count > ranked[j].count
		}
		return ranked[i].key < ranked[j].key
	})
	heavy := make(map[string]uint64)
	for _, item := range ranked[:min(topK, len(ranked))] {
		heavy[item.key] = item.count
	}
	return [2]map[string]uint64{truth, heavy}
}

func TestWindowErrorTopKeys(t *testing.T) {
	truth := map[string]uint64{"a": 5, "b": 5, "c": 6, "d": 4}
	groups := windowErrorQueryGroups(truth, 2)
	if len(groups[0]) != 4 || len(groups[1]) != 2 || groups[1]["c"] != 6 || groups[1]["a"] != 5 {
		t.Fatalf("top keys must use exact counts and break ties by key: %v", groups[1])
	}
}

func TestWindowRelativeErrors(t *testing.T) {
	truth := make(map[string]uint64)
	actual := make(map[string][2]actualErrorAccumulator)
	sequence := []string{"a", "b", "a", "c"}
	overcounts := [][2]float64{{0, 0}, {1, 0}, {1, 1}, {2, 1}}
	var chronological [2]actualErrorAccumulator
	for i, key := range sequence {
		truth[key]++
		measurements := actual[key]
		for algorithm, overcount := range overcounts[i] {
			measurements[algorithm].add(overcount, uint64(i+1))
			chronological[algorithm].add(overcount, uint64(i+1))
		}
		actual[key] = measurements
	}
	groups := windowErrorQueryGroups(truth, 1)
	for group, want := range [2][2]float64{{1.0 / 3, 7.0 / 48}, {1.0 / 6, 1.0 / 6}} {
		got, samples := windowRelativeErrors(t, groups[group], actual)
		if samples != [2]uint64{4, 2}[group] {
			t.Fatalf("group %d has %d observations", group, samples)
		}
		for algorithm := range got {
			if math.Abs(got[algorithm]-want[algorithm]) > 1e-15 {
				t.Fatalf("group %d algorithm %d relative error = %g, want %g", group, algorithm, got[algorithm], want[algorithm])
			}
			if group == 0 && math.Abs(got[algorithm]-chronological[algorithm].relativeAverage()) > 1e-15 {
				t.Fatal("all-insertion GT must equal the existing relative accuracy metric")
			}
		}
	}
}

func newWindowErrorManager(t *testing.T, cfg hhPrecisionConfig, key sm.KeyFunc) *sm.TumblingWindowManager {
	t.Helper()
	manager, err := sm.NewTumblingWindowManager(sm.TumblingConfig{
		WindowSize: 1, Row: 5, NumSubSketches: 4,
		Seed: 0x10E568975F7EC963, SplitSeed: 0xABCDEF, Key: key,
		InitCol: 1024, GlobalMinCMSCol: 128, MaxCol: 4096,
		AlignedHashing: true, AlignedRelativeControl: true, TargetError: cfg.selfTarget,
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func runWindowErrorComparison(t *testing.T, cfg hhPrecisionConfig, seeds []int64, phases []string, stream func(int64, func(string, int)) error) {
	t.Helper()
	const rows, initialCol, minCol, maxCol = 5, 1024, 128, 4096
	const hashSeed = 0x10E568975F7EC963
	const tolerance = 0.05
	const heavyTopK = 20
	groupNames := [2]string{"all", "heavy"}
	type observation struct {
		phase int
		cells int
		error [2][2]float64 // query group, then algorithm
	}
	var results []observation
	t.Logf("ERROR_CONFIG seeds=%v phases=%v inserts_per_window=%d target=%.9g tolerance=%.2f queries=all,heavy heavy_top_k=%d initial_cells=%d min_cells=%d max_cells=%d fixed_cells=%d feedback=relative feedback_target=%.9g metric=arrival_relative observation=after_insertion", seeds, phases, cfg.insertsPerWindow, cfg.selfTarget, tolerance, heavyTopK, rows*initialCol, rows*minCol, rows*maxCol, rows*cfg.fixedWidth, cfg.selfTarget)
	for _, seed := range seeds {
		func() {
			var currentKey string
			key := func(_ string, _ int64, _ float64) string { return currentKey }
			manager := newWindowErrorManager(t, cfg, key)
			var err error
			defer func() { _ = manager.Free() }()
			window, inWindow, phase := 0, 0, -1
			truth := make(map[string]uint64)
			actual := make(map[string][2]actualErrorAccumulator)
			var fixed *scream.CountMinSketch
			var selfWindow *sm.TumblingWindow
			err = stream(seed, func(streamKey string, streamPhase int) {
				if streamPhase < 0 || streamPhase >= len(phases) || (inWindow > 0 && phase != streamPhase) {
					t.Fatal("invalid phase or phase change within a window")
				}
				if inWindow == 0 {
					fixed, err = scream.NewCountMinSketch(rows, cfg.fixedWidth, hashSeed)
					if err != nil {
						t.Fatal(err)
					}
				}
				currentKey, phase = streamKey, streamPhase
				truth[currentKey]++
				if err := manager.Insert("stream", int64(window), 0); err != nil {
					t.Fatal(err)
				}
				fixed.Add(currentKey, 1)
				if inWindow == 0 {
					var ok bool
					selfWindow, ok = manager.CurrentWindow("stream")
					if !ok || selfWindow.Index() != int64(window) {
						t.Fatal("missing current self-mending window")
					}
				}
				inWindow++
				measurements := actual[currentKey]
				for algorithm, estimate := range [2]float64{selfWindow.Estimate(currentKey), fixed.Estimate(currentKey)} {
					overcount := estimate - float64(truth[currentKey])
					if overcount < 0 || math.IsNaN(overcount) || math.IsInf(overcount, 0) {
						t.Fatalf("invalid CMS overcount for %q: %g", currentKey, overcount)
					}
					measurements[algorithm].add(overcount, uint64(inWindow))
				}
				actual[currentKey] = measurements
				if inWindow != cfg.insertsPerWindow {
					return
				}
				stats, ok := manager.WindowStatsAt("stream", int64(window))
				if !ok || stats.Samples != uint64(inWindow) || stats.Cells < rows*minCol || stats.Cells > rows*maxCol || (window == 0 && stats.Cells != rows*initialCol) {
					t.Fatal("invalid self-mending window statistics")
				}
				if selfWindow.Index() != int64(window) || fixed.Total() != float64(inWindow) {
					t.Fatal("window mismatch between sketches")
				}
				var errors [2][2]float64
				signal := stats.ScaledAvgRelativeUnseenError
				for group, keys := range windowErrorQueryGroups(truth, heavyTopK) {
					var samples uint64
					errors[group], samples = windowRelativeErrors(t, keys, actual)
					if (group == 0 && samples != uint64(inWindow)) || samples > uint64(inWindow) {
						t.Fatal("invalid evaluation insertion count")
					}
					t.Logf("ERROR_WINDOW seed=%d window=%d phase=%d group=%s distinct=%d queried=%d observations=%d self_signal=%.17g self_error=%.17g fixed_error=%.17g self_cells=%d fixed_cells=%d", seed, window, phase, groupNames[group], len(truth), len(keys), samples, signal, errors[group][0], errors[group][1], stats.Cells, rows*cfg.fixedWidth)
				}
				results = append(results, observation{phase, stats.Cells, errors})
				window++
				inWindow, phase = 0, -1
				truth = make(map[string]uint64)
				actual = make(map[string][2]actualErrorAccumulator)
			})
			if err != nil {
				t.Fatal(err)
			}
			if window == 0 || inWindow != 0 {
				t.Fatal("stream must contain a positive whole number of windows")
			}
		}()
	}
	var cellsSum float64
	for _, result := range results {
		cellsSum += float64(result.cells)
	}
	meanCells := cellsSum / float64(len(results))
	if matched := rows * int(math.Round(meanCells/rows)); matched != rows*cfg.fixedWidth {
		t.Fatalf("fixed CMS has %d counters; matching observed self-mending mean %.9g requires %d", rows*cfg.fixedWidth, meanCells, matched)
	}
	for phase := 0; phase <= len(phases); phase++ {
		phaseName := "overall"
		if phase < len(phases) {
			phaseName = strconv.Itoa(phase) + "_" + phases[phase]
		}
		for group, groupName := range groupNames {
			for algorithm, name := range []string{"self_mending", "fixed_cms"} {
				var errorSum, gapSum, memorySum float64
				var windows, defined, within int
				for _, result := range results {
					if phase < len(phases) && result.phase != phase {
						continue
					}
					value := result.error[group][algorithm]
					if !math.IsNaN(value) {
						errorSum += value
						gapSum += math.Abs(value - cfg.selfTarget)
						defined++
						if value <= cfg.selfTarget*(1+tolerance) {
							within++
						}
					}
					if algorithm == 0 {
						memorySum += float64(result.cells)
					} else {
						memorySum += float64(rows * cfg.fixedWidth)
					}
					windows++
				}
				n := float64(windows)
				meanError, meanGap := math.NaN(), math.NaN()
				if defined > 0 {
					meanError, meanGap = errorSum/float64(defined), gapSum/float64(defined)
				}
				t.Logf("ERROR_SUMMARY phase=%s group=%s algorithm=%s target=%.9g mean_error=%.9g mean_abs_gap=%.9g within_target_5pct=%d/%d undefined_windows=%d mean_cells=%.9g", phaseName, groupName, name, cfg.selfTarget, meanError, meanGap, within, windows, windows-defined, memorySum/n)
			}
		}
	}
}
