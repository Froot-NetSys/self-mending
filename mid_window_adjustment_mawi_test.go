package self_mending

import (
	"bufio"
	"cmp"
	"maps"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

const (
	mawiAdjustmentWindows    = 222
	mawiAdjustmentWindowSize = 50_000
	mawiAdjustmentTarget     = 0.0005
	mawiFrequentKeyCount     = 20
	adjustmentTimingPasses   = 7
)

// The Windows test helper uses QueryPerformanceCounter for short resize pauses.
var newMAWIAdjustmentClock = func() func() time.Duration {
	origin := time.Now()
	return func() time.Duration { return time.Since(origin) }
}

type mawiAdjustmentInput struct {
	keys               []string
	frequency          []uint32
	frequent           []bool
	frequentInsertions int
}

func mawiFrequentKeys(counts map[string]uint32) map[string]struct{} {
	keys := slices.Collect(maps.Keys(counts))
	slices.SortFunc(keys, func(a, b string) int {
		if byCount := cmp.Compare(counts[b], counts[a]); byCount != 0 {
			return byCount
		}
		return cmp.Compare(a, b)
	})
	frequent := make(map[string]struct{}, mawiFrequentKeyCount)
	for _, key := range keys[:min(len(keys), mawiFrequentKeyCount)] {
		frequent[key] = struct{}{}
	}
	return frequent
}

func readMAWIAdjustmentWindows(t *testing.T, path string, consume func(int, mawiAdjustmentInput)) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	input := mawiAdjustmentInput{
		keys: make([]string, mawiAdjustmentWindowSize), frequency: make([]uint32, mawiAdjustmentWindowSize),
		frequent: make([]bool, mawiAdjustmentWindowSize),
	}
	frequencies := make(map[string]uint32)
	for index := range mawiAdjustmentWindows {
		clear(frequencies)
		for i := 0; i < len(input.keys); {
			if !scanner.Scan() {
				t.Fatalf("trace ended at window %d, insert %d: %v", index, i, scanner.Err())
			}
			key := scanner.Text()
			if key == "" {
				continue
			}
			frequencies[key]++
			input.keys[i], input.frequency[i] = key, frequencies[key]
			i++
		}
		frequent := mawiFrequentKeys(frequencies)
		input.frequentInsertions = 0
		for i, key := range input.keys {
			_, input.frequent[i] = frequent[key]
			if input.frequent[i] {
				input.frequentInsertions++
			}
		}
		consume(index, input)
	}
}

type mawiArrivalErrors struct {
	all, frequent float64
}

func (e *mawiArrivalErrors) add(overcount float64, index int, frequent bool) {
	relative := overcount / float64(index+1)
	e.all += relative
	if frequent {
		e.frequent += relative
	}
}

func (e mawiArrivalErrors) average(input mawiAdjustmentInput) mawiArrivalErrors {
	return mawiArrivalErrors{e.all / float64(len(input.keys)), e.frequent / float64(input.frequentInsertions)}
}

type mawiAdjustmentRun struct {
	meanCells, meanPages  float64
	meanError             mawiArrivalErrors
	peakPages, nextStep   int
	grewAt, shrankAt      int
	closingStats          WindowStats
	elapsed, grow, shrink time.Duration
}

// A hold leaves the measurement interval open through rollover. After a
// resize the quarter checkpoint can be reused to measure the closing section.
func (r *mawiAdjustmentRun) checkMidpoint(t *testing.T, controller alignedRelativeErrController, window *TumblingWindow, quarter adjustmentCheckpoint, clock func() time.Duration) adjustmentCheckpoint {
	stats := window.stats()
	next := pageSavingMidpointStep(controller, stats, quarter.measure(&window.cms))
	if next == stats.AlignedStep {
		return nil
	}
	sketch := &window.cms
	var start time.Duration
	if clock != nil {
		start = clock()
	}
	resizeMAWIAligned(t, sketch, next)
	quarter.save(sketch)
	var elapsed time.Duration
	if clock != nil {
		elapsed = clock() - start
	}
	if next > stats.AlignedStep {
		r.grewAt, r.grow = int(window.samples), elapsed
	} else {
		r.shrankAt, r.shrink = int(window.samples), elapsed
	}
	return quarter
}

func replayMAWIAdjustment(t *testing.T, cfg TumblingConfig, controller alignedRelativeErrController, step int, input mawiAdjustmentInput, midpoint bool, clock func() time.Duration) mawiAdjustmentRun {
	t.Helper()
	cms, err := NewAlignedSelfMeasuringCountMinSketchAtStep(cfg.Row, step, cfg.NumSubSketches, cfg.Seed, cfg.SplitSeed, cfg.GlobalMinCMSCol)
	if err != nil {
		t.Fatal(err)
	}
	window := TumblingWindow{cms: cms}
	defer func() {
		if err := window.free(); err != nil {
			t.Error(err)
		}
	}()
	sketch := &window.cms
	openingPages := len(sketch.cm[0].pages) * sketch.NumSubSketches()
	openingCells := sketch.CellCount()
	run := mawiAdjustmentRun{grewAt: -1, shrankAt: -1}
	end := len(input.keys)
	var errors mawiArrivalErrors
	insertRange := func(from, to int) {
		if clock != nil {
			for _, key := range input.keys[from:to] {
				window.insert(key, 1)
			}
			return
		}
		for index := from; index < to; index++ {
			key := input.keys[index]
			window.insert(key, 1)
			overcount := window.Estimate(key) - float64(input.frequency[index])
			if overcount < 0 {
				t.Fatalf("insert %d: undercount for %q: %g", index+1, key, overcount)
			}
			errors.add(overcount, index, input.frequent[index])
		}
	}
	var checkpoint adjustmentCheckpoint
	var start time.Duration
	if clock != nil {
		start = clock()
	}
	if midpoint {
		insertRange(0, end/4)
		checkpoint = make(adjustmentCheckpoint, sketch.NumSubSketches())
		checkpoint.save(sketch)
		insertRange(end/4, end/2)
		checkpoint = run.checkMidpoint(t, controller, &window, checkpoint, clock)
		insertRange(end/2, end)
	} else {
		insertRange(0, end)
	}
	run.closingStats = window.stats()
	if checkpoint != nil {
		tail := checkpoint.measure(sketch)
		run.closingStats.Samples = tail.samples
		run.closingStats.ScaledAvgRelativeUnseenError = tail.scaledAvgRelative
	}
	run.nextStep = controller.NextStep(run.closingStats)
	if clock != nil {
		run.elapsed = clock() - start
	} else {
		run.meanError = errors.average(input)
	}
	closingPages := len(sketch.cm[0].pages) * sketch.NumSubSketches()
	run.meanCells = float64(openingCells+sketch.CellCount()) / 2
	run.meanPages = float64(openingPages+closingPages) / 2
	run.peakPages = max(openingPages, closingPages)
	return run
}

type mawiTargetStats struct {
	errorSum               float64
	exact, withinAllowance int
}

func (s *mawiTargetStats) score(meanError float64) {
	s.errorSum += meanError
	if meanError <= mawiAdjustmentTarget {
		s.exact++
	}
	if meanError <= 1.05*mawiAdjustmentTarget {
		s.withinAllowance++
	}
}

type mawiAdjustmentStats struct {
	all, frequent      mawiTargetStats
	cellSum, pageSum   float64
	peak, grew, shrank int
	passTime           [adjustmentTimingPasses]time.Duration
	growthUS, shrinkUS []float64
}

func (s *mawiAdjustmentStats) score(run mawiAdjustmentRun) {
	s.all.score(run.meanError.all)
	s.frequent.score(run.meanError.frequent)
	s.cellSum += run.meanCells
	s.pageSum += run.meanPages
	s.peak = max(s.peak, run.peakPages)
	if run.grewAt >= 0 {
		s.grew++
	}
	if run.shrankAt >= 0 {
		s.shrank++
	}
}

func (s *mawiAdjustmentStats) time(pass int, run mawiAdjustmentRun) {
	s.passTime[pass] += run.elapsed
	if run.grewAt >= 0 {
		s.growthUS = append(s.growthUS, run.grow.Seconds()*1e6)
	}
	if run.shrankAt >= 0 {
		s.shrinkUS = append(s.shrinkUS, run.shrink.Seconds()*1e6)
	}
}

func adjustmentPercentile(samples []float64, percent int) float64 {
	if len(samples) == 0 {
		return math.NaN()
	}
	slices.Sort(samples)
	return samples[(percent*len(samples)+99)/100-1]
}

func mawiAdjustmentTracePath() string {
	path := os.Getenv("HH_PRECISION_TRACE_KEYS")
	if path == "" {
		return "tmp/mawi-search/mawi-20200101-centered11p1m-keys.txt"
	}
	return path
}

func mawiAdjustmentConfig() (TumblingConfig, alignedRelativeErrController) {
	cfg := TumblingConfig{
		WindowSize: mawiAdjustmentWindowSize, Row: 5, NumSubSketches: 4,
		Seed: 0x10E568975F7EC963, SplitSeed: 0xABCDEF,
		InitCol: 1024, GlobalMinCMSCol: 128, MaxCol: 4096,
		AlignedHashing: true, AlignedRelativeControl: true, TargetError: mawiAdjustmentTarget,
	}
	return cfg, alignedRelativeErrController{
		target: cfg.TargetError, row: cfg.Row, globalMinCol: cfg.GlobalMinCMSCol,
		maxCol: cfg.MaxCol, numSubSketches: cfg.NumSubSketches,
	}
}

func TestMawiMidWindowAdjustment(t *testing.T) {
	if os.Getenv("RUN_MAWI_MID_WINDOW_ADJUSTMENT") != "1" {
		t.Skip("set RUN_MAWI_MID_WINDOW_ADJUSTMENT=1 to run the MAWI replay")
	}
	path := mawiAdjustmentTracePath()
	cfg, rollover := mawiAdjustmentConfig()
	initial, err := alignedStepForRowWidth(cfg.Row, cfg.GlobalMinCMSCol/cfg.NumSubSketches, cfg.InitCol/cfg.NumSubSketches)
	if err != nil {
		t.Fatal(err)
	}
	clock := newMAWIAdjustmentClock()
	modes := [...]struct {
		name     string
		midpoint bool
		step     int
	}{
		{name: "paper", step: initial},
		{name: "mid_window", midpoint: true, step: initial},
	}
	var totals [len(modes)]mawiAdjustmentStats
	t.Logf("MAWI_ADJUSTMENT_CONFIG trace=%s target=%g windows=%d inserts_per_window=%d quarter_snapshot=%d midpoint_insert=%d layout=aligned growth_floor=1.2 recent_growth_ratio=1.2 shrink_below=0.8 shrink_requires_page_release=true rollover=paper_aligned_relative signal=scaled_avg_relative",
		path, cfg.TargetError, mawiAdjustmentWindows, mawiAdjustmentWindowSize, mawiAdjustmentWindowSize/4, mawiAdjustmentWindowSize/2)

	readMAWIAdjustmentWindows(t, path, func(index int, input mawiAdjustmentInput) {
		var scores [len(modes)]mawiAdjustmentRun
		for slot, mode := range modes {
			score := replayMAWIAdjustment(t, cfg, rollover, mode.step, input, mode.midpoint, nil)
			scores[slot] = score
			totals[slot].score(score)
			t.Logf("MAWI_ADJUSTMENT_WINDOW mode=%s window=%d mean_cells=%g mean_pages=%g peak_pages=%d mean_error=%.12g frequent_mean_error=%.12g open_step=%d final_step=%d next_step=%d section_samples=%d closing=%.12g grew_at=%d shrank_at=%d",
				mode.name, index, score.meanCells, score.meanPages, score.peakPages, score.meanError.all, score.meanError.frequent, mode.step, score.closingStats.AlignedStep, score.nextStep, score.closingStats.Samples, score.closingStats.ScaledAvgRelativeUnseenError, score.grewAt, score.shrankAt)
		}
		// Replay each mode at its scored opening step, alternating their timing order.
		for pass := range adjustmentTimingPasses {
			for offset := range modes {
				slot := (index + pass + offset) % len(modes)
				mode := modes[slot]
				run := replayMAWIAdjustment(t, cfg, rollover, mode.step, input, mode.midpoint, clock)
				want := scores[slot]
				if run.closingStats != want.closingStats || run.nextStep != want.nextStep {
					t.Fatalf("window %d mode %s: timed replay chose different adjustments", index, mode.name)
				}
				totals[slot].time(pass, run)
			}
		}
		for slot, score := range scores {
			modes[slot].step = score.nextStep
		}
	})
	const pageKiB = pageSizeFloats * 8 / 1024
	for i, stats := range totals {
		var ns [adjustmentTimingPasses]float64
		for pass, elapsed := range stats.passTime {
			ns[pass] = float64(elapsed) / (mawiAdjustmentWindowSize * mawiAdjustmentWindows)
		}
		t.Logf("MAWI_ADJUSTMENT_SUMMARY mode=%s exact=%d/%d within_5pct=%d/%d frequent_exact=%d/%d frequent_within_5pct=%d/%d mean_error=%.9g frequent_mean_error=%.9g mean_cells=%.9g mean_kib=%.5f peak_kib=%d grows=%d shrinks=%d resized_windows=%d ns_per_insert_p50=%.2f grow_us_p95=%.2f shrink_us_p95=%.2f",
			modes[i].name, stats.all.exact, mawiAdjustmentWindows, stats.all.withinAllowance, mawiAdjustmentWindows,
			stats.frequent.exact, mawiAdjustmentWindows, stats.frequent.withinAllowance, mawiAdjustmentWindows,
			stats.all.errorSum/mawiAdjustmentWindows, stats.frequent.errorSum/mawiAdjustmentWindows, stats.cellSum/mawiAdjustmentWindows, stats.pageSum*pageKiB/mawiAdjustmentWindows, stats.peak*pageKiB,
			stats.grew, stats.shrank, stats.grew+stats.shrank, adjustmentPercentile(ns[:], 50), adjustmentPercentile(stats.growthUS, 95), adjustmentPercentile(stats.shrinkUS, 95))
	}
}
