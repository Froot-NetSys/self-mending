package tests

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
	"github.com/froot-netsys/self-mending/baselines/scream"
)

type hhDetectionScore struct {
	precision, recall                             float64
	truePositives, falsePositives, falseNegatives int
}

// scoreHHDetection evaluates the reported set, including false positives.
// An empty reported set has undefined precision; an empty true set has
// undefined recall. Neither case is credited as successful by the experiment.
func scoreHHDetection(truth map[string]uint64, reported []string, threshold uint64) hhDetectionScore {
	var score hhDetectionScore
	for _, count := range truth {
		if count > threshold {
			score.falseNegatives++
		}
	}
	for _, key := range reported {
		if truth[key] > threshold {
			score.truePositives++
			score.falseNegatives--
		} else {
			score.falsePositives++
		}
	}
	score.precision, score.recall = math.NaN(), math.NaN()
	if len(reported) > 0 {
		score.precision = float64(score.truePositives) / float64(len(reported))
	}
	if actual := score.truePositives + score.falseNegatives; actual > 0 {
		score.recall = float64(score.truePositives) / float64(actual)
	}
	return score
}

func TestHHDetectionScore(t *testing.T) {
	truth := map[string]uint64{"a": 251, "b": 300, "missed": 400, "boundary": 250}
	score := scoreHHDetection(truth, []string{"a", "b", "boundary"}, 250)
	if score.truePositives != 2 || score.falsePositives != 1 || score.falseNegatives != 1 ||
		score.precision != 2.0/3 || score.recall != 2.0/3 {
		t.Fatalf("incorrect detection score: %+v", score)
	}
	empty := scoreHHDetection(truth, nil, 250)
	if !math.IsNaN(empty.precision) || empty.recall != 0 || empty.falseNegatives != 3 {
		t.Fatalf("empty report must not receive perfect precision: %+v", empty)
	}
	noHH := scoreHHDetection(map[string]uint64{"boundary": 250}, []string{"boundary"}, 250)
	if noHH.precision != 0 || !math.IsNaN(noHH.recall) || noHH.falsePositives != 1 {
		t.Fatalf("a window without true heavy hitters has undefined recall: %+v", noHH)
	}
}

type hhPrecisionConfig struct {
	insertsPerWindow int
	hhThreshold      uint64
	selfTarget       float64
	fixedWidth       int
}

type windowComparisonRunner func(*testing.T, hhPrecisionConfig, []int64, []string, func(int64, func(string, int)) error)

// The two opt-in workloads reproduce figures/selected_experiments.json.
// Reporting maps for self-mending and fixed CMS belong to the evaluation
// harness; only SCREAM's controller needs to retain candidate keys.
func TestZipfHHPrecisionComparison(t *testing.T) {
	if os.Getenv("RUN_ZIPF_HH_PRECISION_COMPARE") != "1" {
		t.Skip("set RUN_ZIPF_HH_PRECISION_COMPARE=1 to run the selected Zipf experiment")
	}
	runSelectedZipfComparison(t, runHHPrecisionComparison)
}

func runSelectedZipfComparison(t *testing.T, compare windowComparisonRunner) {
	t.Helper()
	const windowsPerPhase, insertsPerWindow, support = 16, 100_000, 7_000_000
	exponents := [...]float64{2, 1.2, 2}
	phases := []string{"zipf_2", "zipf_1.2", "zipf_2"}
	t.Logf("STREAM exponents=%v windows_per_phase=%d support=%d", exponents, windowsPerPhase, support)
	cfg := hhPrecisionConfig{insertsPerWindow: insertsPerWindow, hhThreshold: 250, selfTarget: 0.0005, fixedWidth: 279}
	compare(t, cfg, []int64{73, 74, 75}, phases, func(seed int64, consume func(string, int)) error {
		for window := 0; window < len(exponents)*windowsPerPhase; window++ {
			phase := window / windowsPerPhase
			zipf := rand.NewZipf(rand.New(rand.NewSource(seed+int64(window)*1009)), exponents[phase], 1, support-1)
			for insert := 0; insert < insertsPerWindow; insert++ {
				consume(strconv.FormatUint(zipf.Uint64(), 10), phase)
			}
		}
		return nil
	})
}

func TestMawiHHPrecisionComparison(t *testing.T) {
	if os.Getenv("RUN_MAWI_HH_PRECISION_COMPARE") != "1" {
		t.Skip("set RUN_MAWI_HH_PRECISION_COMPARE=1 to run the selected MAWI experiment")
	}
	runSelectedMawiComparison(t, runHHPrecisionComparison)
}

func runSelectedMawiComparison(t *testing.T, compare windowComparisonRunner) {
	t.Helper()
	// go test executes this package from tests/. Relative overrides are
	// interpreted from the repository root, like the documented default.
	path := os.Getenv("HH_PRECISION_TRACE_KEYS")
	if path == "" {
		path = "tmp/mawi-search/mawi-20200101-centered11p1m-keys.txt"
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join("..", filepath.FromSlash(path))
	}
	const keys = 11_100_000
	t.Logf("STREAM dataset=packet_trace trace=%s keys=%d order=original", path, keys)
	cfg := hhPrecisionConfig{insertsPerWindow: 50_000, hhThreshold: 20, selfTarget: 0.00008, fixedWidth: 2130}
	compare(t, cfg, []int64{0}, []string{"trace"}, func(_ int64, consume func(string, int)) error {
		return readSelectedTrace(path, keys, func(key string) { consume(key, 0) })
	})
}

// stream calls consume once per key, with a phase index that is constant within
// each window. The same managers, scoring and memory accounting serve all data.
func runHHPrecisionComparison(t *testing.T, cfg hhPrecisionConfig, seeds []int64, phases []string, stream func(int64, func(string, int)) error) {
	t.Helper()
	const (
		rows                  = 5
		subSketches           = 4
		initialCol            = 1024
		maxCol                = 4096
		precisionBound        = 0.80
		hashSeed       uint64 = 0x10E568975F7EC963
		splitSeed      uint32 = 0xABCDEF
	)
	insertsPerWindow := cfg.insertsPerWindow
	hhThreshold := float64(cfg.hhThreshold)
	minCol := 128 // combined per-row width for self-mending; per-row width for SCREAM
	targets := []float64{cfg.selfTarget}
	fixedWidth := cfg.fixedWidth
	names := make([]string, len(targets)+1)
	for i, target := range targets {
		names[i] = "self_" + strconv.FormatFloat(target, 'f', -1, 64)
	}
	names[len(targets)] = "scream_p80_min" + strconv.Itoa(minCol)
	if fixedWidth > 0 {
		names = append(names, "cms_fixed"+strconv.Itoa(rows*fixedWidth))
	}
	type observation struct {
		phase, cells, candidates int
		hhDetectionScore
	}
	results := make([][]observation, len(names))
	t.Logf("CONFIG seeds=%v phases=%v inserts_per_window=%d self_targets=%v hh_threshold=%.0f precision_bound=%.2f scream_accuracy_high=0.95 initial_cells=%d min_cells=%d max_cells=%d rows=%d subsketches=%d memory_scope=sketch_and_controller", seeds, phases, insertsPerWindow, targets, hhThreshold, precisionBound, rows*initialCol, rows*minCol, rows*maxCol, rows, subSketches)
	if fixedWidth > 0 {
		t.Logf("FIXED_CMS rows=%d width=%d cells=%d", rows, fixedWidth, rows*fixedWidth)
	}
	for _, seed := range seeds {
		func() {
			var currentKey string
			key := func(_ string, _ int64, _ float64) string { return currentKey }
			selfManagers := make([]*sm.TumblingWindowManager, len(targets))
			for i, target := range targets {
				manager, err := sm.NewTumblingWindowManager(sm.TumblingConfig{
					WindowSize: 1, Row: rows, NumSubSketches: subSketches,
					Seed: hashSeed, SplitSeed: splitSeed, Key: key,
					InitCol: initialCol, GlobalMinCMSCol: minCol, MaxCol: maxCol,
					AlignedHashing: true, AlignedRelativeControl: true, TargetError: target,
				})
				if err != nil {
					t.Fatal(err)
				}
				selfManagers[i] = manager
				defer func() { _ = manager.Free() }()
			}
			baseline, err := scream.NewTumblingWindowManager(scream.TumblingConfig{
				WindowSize: 1, Rows: rows, Seed: hashSeed, Key: key,
				InitialWidth: initialCol, MinWidth: minCol, MaxWidth: maxCol,
				InitialStep: 205, HHThreshold: hhThreshold,
				AccuracyLow: precisionBound, AccuracyHigh: 0.95,
			})
			if err != nil {
				t.Fatal(err)
			}
			window, inWindow, phase := 0, 0, -1
			truth := make(map[string]uint64)
			selfWindows := make([]*sm.TumblingWindow, len(targets))
			candidates := make([]map[string]struct{}, len(targets))
			var fixedCMS *scream.CountMinSketch
			var fixedCandidates map[string]struct{}
			resetCandidates := func() {
				for i := range candidates {
					candidates[i] = make(map[string]struct{})
				}
				if fixedWidth > 0 {
					fixedCMS, err = scream.NewCountMinSketch(rows, fixedWidth, hashSeed)
					if err != nil {
						t.Fatal(err)
					}
					fixedCandidates = make(map[string]struct{})
				}
			}
			resetCandidates()
			finishWindow := func() {
				for i, name := range names {
					var reported []string
					var cells, retained, evaluationCandidates int
					signal := 0.0
					if i < len(targets) {
						stats, ok := selfManagers[i].WindowStatsAt("stream", int64(window))
						if !ok || stats.Samples != uint64(insertsPerWindow) {
							t.Fatal("invalid self-mending sample count")
						}
						cells, signal = stats.Cells, stats.ScaledAvgRelativeUnseenError
						evaluationCandidates = len(candidates[i])
						for candidate := range candidates[i] {
							if selfWindows[i].Estimate(candidate) > hhThreshold {
								reported = append(reported, candidate)
							}
						}
					} else if i == len(targets) {
						w, ok := baseline.CurrentWindow("stream")
						if !ok || w.Index() != int64(window) || w.Samples() != uint64(insertsPerWindow) {
							t.Fatal("invalid SCREAM window")
						}
						cells, retained, signal = rows*w.Width(), w.CandidateCount(), w.CurrentPrecision(hhThreshold)
						evaluationCandidates = retained
						reported = w.DetectedKeys(hhThreshold)
					} else {
						if fixedCMS.Total() != float64(insertsPerWindow) {
							t.Fatal("invalid fixed CMS sample count")
						}
						cells, signal = rows*fixedWidth, math.NaN()
						evaluationCandidates = len(fixedCandidates)
						for candidate := range fixedCandidates {
							if fixedCMS.Estimate(candidate) > hhThreshold {
								reported = append(reported, candidate)
							}
						}
					}
					if i <= len(targets) && (cells < rows*minCol || cells > rows*maxCol || (window == 0 && cells != rows*initialCol)) {
						t.Fatalf("invalid counter budget for %s: %d", name, cells)
					}
					score := scoreHHDetection(truth, reported, uint64(hhThreshold))
					if score.falseNegatives < 0 || len(reported) > evaluationCandidates {
						t.Fatal("invalid detection counts")
					}
					if i >= len(targets) && score.falseNegatives != 0 {
						t.Fatal("CMS missed a true heavy hitter")
					}
					results[i] = append(results[i], observation{phase, cells, retained, score})
					t.Logf("WINDOW seed=%d window=%d phase=%d algorithm=%s precision=%.9g recall=%.9g tp=%d fp=%d fn=%d reported=%d cells=%d candidates=%d entries=%d evaluation_candidates=%d signal=%.9g", seed, window, phase, name, score.precision, score.recall, score.truePositives, score.falsePositives, score.falseNegatives, len(reported), cells, retained, cells+retained, evaluationCandidates, signal)
				}
			}
			err = stream(seed, func(streamKey string, streamPhase int) {
				if streamPhase < 0 || streamPhase >= len(phases) || (inWindow > 0 && phase != streamPhase) {
					t.Fatal("invalid phase or a phase change within a window")
				}
				currentKey, phase = streamKey, streamPhase
				truth[currentKey]++
				for i, manager := range selfManagers {
					if err := manager.Insert("stream", int64(window), 0); err != nil {
						t.Fatal(err)
					}
					if inWindow == 0 {
						selfWindows[i], _ = manager.CurrentWindow("stream")
						if selfWindows[i] == nil || selfWindows[i].Index() != int64(window) {
							t.Fatal("invalid self-mending window")
						}
					}
					if selfWindows[i].Estimate(currentKey) > hhThreshold {
						candidates[i][currentKey] = struct{}{}
					}
				}
				if err := baseline.Insert("stream", int64(window), 0); err != nil {
					t.Fatal(err)
				}
				if fixedCMS != nil {
					fixedCMS.Add(currentKey, 1)
					if fixedCMS.Estimate(currentKey) > hhThreshold {
						fixedCandidates[currentKey] = struct{}{}
					}
				}
				inWindow++
				if inWindow == insertsPerWindow {
					finishWindow()
					window++
					inWindow, phase = 0, -1
					truth = make(map[string]uint64)
					resetCandidates()
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if inWindow != 0 || window == 0 {
				t.Fatal("stream must contain a positive whole number of windows")
			}
		}()
	}
	for phase := 0; phase <= len(phases); phase++ {
		phaseName := "overall"
		if phase < len(phases) {
			phaseName = strconv.Itoa(phase) + "_" + phases[phase]
		}
		for i, name := range names {
			var precisionSum, recallSum, cellsSum, candidatesSum, tpSum, fpSum, fnSum float64
			var windows, defined, recallDefined, within int
			for _, result := range results[i] {
				if phase < len(phases) && result.phase != phase {
					continue
				}
				if !math.IsNaN(result.precision) {
					precisionSum += result.precision
					defined++
					if result.precision >= precisionBound {
						within++
					}
				}
				if !math.IsNaN(result.recall) {
					recallSum += result.recall
					recallDefined++
				}
				cellsSum += float64(result.cells)
				candidatesSum += float64(result.candidates)
				tpSum += float64(result.truePositives)
				fpSum += float64(result.falsePositives)
				fnSum += float64(result.falseNegatives)
				windows++
			}
			meanPrecision := math.NaN()
			if defined > 0 {
				meanPrecision = precisionSum / float64(defined)
			}
			meanRecall := math.NaN()
			if recallDefined > 0 {
				meanRecall = recallSum / float64(recallDefined)
			}
			n := float64(windows)
			t.Logf("SUMMARY phase=%s algorithm=%s mean_precision=%.9g mean_recall=%.9g precision_at_least_80pct=%d/%d empty_reports=%d no_true_hh_windows=%d mean_cells=%.9g mean_candidates=%.9g mean_entries=%.9g mean_tp=%.9g mean_fp=%.9g mean_fn=%.9g", phaseName, name, meanPrecision, meanRecall, within, windows, windows-defined, windows-recallDefined, cellsSum/n, candidatesSum/n, (cellsSum+candidatesSum)/n, tpSum/n, fpSum/n, fnSum/n)
		}
	}
}
