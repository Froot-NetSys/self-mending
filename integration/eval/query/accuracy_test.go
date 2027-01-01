package query

import (
	"math"
	"testing"
)

// TestTrueCountsMatchTheReplayedDraws checks the exported ground-truth helper
// against query_test.go's countPerKey, which mirrors BuildWorkload's own insert
// loop by hand. The duplication is the point: countPerKey is an independent
// re-derivation of what the sketches were filled with, so if TrueCounts ever
// drifts from what a workload actually holds, this fails rather than quietly
// reporting a wrong "truth".
func TestTrueCountsMatchTheReplayedDraws(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	cfg.Domain = 128
	cfg.InsertsPerWindow = 500
	p := Point{Windows: 5, Keys: 32, WidthDiff: 0}

	got := TrueCounts(cfg, p.Windows)
	want := countPerKey(t, cfg, p)
	if len(got) != len(want) {
		t.Fatalf("TrueCounts holds %d distinct keys, the replayed draws produced %d", len(got), len(want))
	}
	var total float64
	for key, n := range want {
		if got[key] != n {
			t.Errorf("key %q: TrueCounts = %v, replayed draws = %v", key, got[key], n)
		}
		total += n
	}
	if want := float64(p.Windows * cfg.InsertsPerWindow); total != want {
		t.Errorf("true counts sum to %v, but %v values were drawn", total, want)
	}
}

// TestAccuracyNeverUndershootsTheTruth is the core correctness claim of the
// whole accuracy check, and the one thing the flag exists to let a reader
// verify: a Count-Min sketch is an upper bound, so no baseline may ever answer
// below the exact count, at any sweep point, however narrow or collision-heavy.
//
// A negative checksum_vs_true_pct anywhere in a real run means a real bug --
// the wrong keys were scored, the ground truth was replayed from a different
// stream, or a mechanism is losing counts -- not noise to shrug off.
func TestAccuracyNeverUndershootsTheTruth(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	// Deliberately narrow, so the sketches really do collide and the
	// overestimate is large rather than trivially zero.
	cfg.Sketch.NarrowestCol = 64
	cfg.Sketch.GlobalMinCol = 32
	cfg.Domain = 512
	cfg.InsertsPerWindow = 2000

	sawOverestimate := false
	for _, p := range Sweep([]int{1, 4}, []int{8, 128}, []int{0, 256}) {
		w, err := BuildWorkload(cfg, p)
		if err != nil {
			t.Fatalf("BuildWorkload(%s): %v", p, err)
		}
		acc := MeasureAccuracy(cfg, p, w)
		if acc.TrueTotal <= 0 {
			t.Fatalf("%s: degenerate point, TrueTotal = %v", p, acc.TrueTotal)
		}
		if acc.SketchChecksum < acc.TrueTotal {
			t.Errorf("%s: merged sketch answered %v, BELOW the exact truth %v; "+
				"a Count-Min sketch must never undershoot", p, acc.SketchChecksum, acc.TrueTotal)
		}

		for _, b := range Baselines {
			s, err := b.Run(w)
			if err != nil {
				t.Fatalf("%s at %s: %v", b.Name, p, err)
			}
			pct := OverestimatePct(s.Checksum, acc.TrueTotal)
			if pct < 0 {
				t.Errorf("%s at %s: checksum %v is %v%% BELOW the exact truth %v",
					b.Name, p, s.Checksum, pct, acc.TrueTotal)
			}
			if pct > 0 {
				sawOverestimate = true
			}
		}
		w.Close()
	}
	if !sawOverestimate {
		t.Error("no point overestimated at all; the fixture is too wide to exercise " +
			"collision error, so this test proved nothing")
	}
}

// TestAccuracyIsExactOnWellSeparatedKeys pins the other end of the same
// relation: with far more columns than distinct keys, no key shares a cell with
// another, so every baseline's answer is not merely an upper bound but the
// exact count, and the overestimate is exactly zero.
func TestAccuracyIsExactOnWellSeparatedKeys(t *testing.T) {
	cfg := wideConfig()
	p := Point{Windows: 4, Keys: 8, WidthDiff: 512}

	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	defer w.Close()

	acc := MeasureAccuracy(cfg, p, w)
	if acc.SketchChecksum != acc.TrueTotal {
		t.Errorf("collision-free sketch checksum %v != exact truth %v",
			acc.SketchChecksum, acc.TrueTotal)
	}
	if pct := OverestimatePct(acc.SketchChecksum, acc.TrueTotal); pct != 0 {
		t.Errorf("collision-free overestimate = %v%%, want exactly 0", pct)
	}
}

// TestUnseenErrorIsPlausible checks self-mending's own diagnostic for the
// properties it must have on any workload: non-negative (it is accumulated
// phantom mass, which cannot be negative), finite, and bounded by the total
// mass actually inserted per window -- a per-insert average of the counters a
// window holds cannot exceed everything that window counted.
func TestUnseenErrorIsPlausible(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	cfg.Sketch.NarrowestCol = 64 // narrow: forces a genuinely non-zero noise floor
	cfg.Sketch.GlobalMinCol = 32
	cfg.Domain = 512
	cfg.InsertsPerWindow = 2000

	p := Point{Windows: 4, Keys: 64, WidthDiff: 128}
	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	defer w.Close()

	acc := MeasureAccuracy(cfg, p, w)
	for _, tc := range []struct {
		name string
		got  float64
	}{
		{"unseen_error", acc.UnseenError},
		{"unseen_error_ewma", acc.UnseenErrorEWMA},
	} {
		if math.IsNaN(tc.got) || math.IsInf(tc.got, 0) {
			t.Errorf("%s = %v, want a finite number", tc.name, tc.got)
		}
		if tc.got < 0 {
			t.Errorf("%s = %v; accumulated phantom mass cannot be negative", tc.name, tc.got)
		}
		if max := float64(cfg.InsertsPerWindow); tc.got > max {
			t.Errorf("%s = %v, above the %v total mass a window even holds", tc.name, tc.got, max)
		}
	}
	// At this width the sketches collide heavily, so a zero here would mean the
	// diagnostic was never read rather than that the sketches were clean.
	if acc.UnseenError == 0 {
		t.Error("unseen_error = 0 on a deliberately narrow, collision-heavy workload; " +
			"the diagnostic was probably not read at all")
	}
}

// TestUnseenErrorFallsAsTheSketchWidens is the sanity check that the number
// tracks what it claims to: it is a measure of collision noise, so widening
// every window while holding the draws fixed must reduce it.
func TestUnseenErrorFallsAsTheSketchWidens(t *testing.T) {
	base := DefaultWorkloadConfig()
	base.Domain = 512
	base.InsertsPerWindow = 2000
	base.Sketch.GlobalMinCol = 32
	p := Point{Windows: 2, Keys: 64, WidthDiff: 0}

	var prev float64
	for i, col := range []int{64, 256, 1024} {
		cfg := base
		cfg.Sketch.NarrowestCol = col
		a, err := AccuracyFor(cfg, p)
		if err != nil {
			t.Fatalf("AccuracyFor(col=%d): %v", col, err)
		}
		if i > 0 && a.UnseenError >= prev {
			t.Errorf("unseen_error at col=%d is %v, not below the %v measured at the narrower width; "+
				"a wider sketch must collide less", col, a.UnseenError, prev)
		}
		prev = a.UnseenError
	}
}

// TestAccuracyCheckOffLeavesEveryRowUntouched is the flag-off guarantee stated
// as a test: a default sweep must carry no accuracy numbers at all, not even
// coincidentally-correct zeroes with the flag bit set.
func TestAccuracyCheckOffLeavesEveryRowUntouched(t *testing.T) {
	cfg := smallSweepConfig()
	rows, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, r := range rows {
		if r.AccuracyChecked {
			t.Errorf("%s %s: AccuracyChecked = true with Config.AccuracyCheck unset", r.Baseline, r.Point)
		}
		if r.TrueTotal != 0 || r.ChecksumVsTruePct != 0 || r.UnseenError != 0 || r.UnseenErrorEWMA != 0 {
			t.Errorf("%s %s: accuracy fields populated on a default run: %+v", r.Baseline, r.Point, r)
		}
	}
}

// TestAccuracyCheckOnPopulatesEveryRowConsistently is the other half: with the
// flag set, every row carries the check, the ground truth is a property of the
// POINT (so all four baselines at a point must report the same TrueTotal and
// the same unseen error, which is a sketch property, not a mechanism one), and
// each row's own percentage matches its own checksum.
func TestAccuracyCheckOnPopulatesEveryRowConsistently(t *testing.T) {
	cfg := smallSweepConfig()
	cfg.AccuracyCheck = true
	rows, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	perPoint := make(map[Point]Row, len(cfg.Points))
	for _, r := range rows {
		if !r.AccuracyChecked {
			t.Fatalf("%s %s: AccuracyChecked = false with Config.AccuracyCheck set", r.Baseline, r.Point)
		}
		if r.TrueTotal <= 0 {
			t.Errorf("%s %s: TrueTotal = %v, want a positive ground truth", r.Baseline, r.Point, r.TrueTotal)
		}
		if r.ChecksumVsTruePct < 0 {
			t.Errorf("%s %s: checksum %v is %v%% below the truth %v; a CMS never undershoots",
				r.Baseline, r.Point, r.Checksum, r.ChecksumVsTruePct, r.TrueTotal)
		}
		if want := OverestimatePct(r.Checksum, r.TrueTotal); r.ChecksumVsTruePct != want {
			t.Errorf("%s %s: ChecksumVsTruePct = %v, want %v for checksum %v vs truth %v",
				r.Baseline, r.Point, r.ChecksumVsTruePct, want, r.Checksum, r.TrueTotal)
		}
		if r.UnseenError < 0 || r.UnseenErrorEWMA < 0 {
			t.Errorf("%s %s: negative unseen error %v / %v",
				r.Baseline, r.Point, r.UnseenError, r.UnseenErrorEWMA)
		}

		if first, ok := perPoint[r.Point]; ok {
			if r.TrueTotal != first.TrueTotal {
				t.Errorf("%s: %s reports TrueTotal %v but %s reports %v; ground truth is a "+
					"property of the point, not of the mechanism",
					r.Point, r.Baseline, r.TrueTotal, first.Baseline, first.TrueTotal)
			}
			if r.UnseenError != first.UnseenError || r.UnseenErrorEWMA != first.UnseenErrorEWMA {
				t.Errorf("%s: %s reports unseen error %v/%v but %s reports %v/%v; the diagnostic "+
					"belongs to the point's sketches, not to a baseline",
					r.Point, r.Baseline, r.UnseenError, r.UnseenErrorEWMA,
					first.Baseline, first.UnseenError, first.UnseenErrorEWMA)
			}
		} else {
			perPoint[r.Point] = r
		}
	}
	if len(perPoint) != len(cfg.Points) {
		t.Errorf("accuracy reported for %d points, want %d", len(perPoint), len(cfg.Points))
	}
}

// TestAccuracyCheckDoesNotDisturbTheMeasurement pins the structural half of
// "free when off, and honest when on": switching the flag on must not change a
// single non-timing number a run reports. If it did, the flag-on run would be
// verifying a different workload than the flag-off run measures.
func TestAccuracyCheckDoesNotDisturbTheMeasurement(t *testing.T) {
	off, err := Run(smallSweepConfig())
	if err != nil {
		t.Fatalf("Run (flag off): %v", err)
	}
	onCfg := smallSweepConfig()
	onCfg.AccuracyCheck = true
	on, err := Run(onCfg)
	if err != nil {
		t.Fatalf("Run (flag on): %v", err)
	}
	if len(off) != len(on) {
		t.Fatalf("flag off produced %d rows, flag on produced %d", len(off), len(on))
	}
	for i := range off {
		a, b := off[i], on[i]
		if a.Baseline != b.Baseline || a.Point != b.Point {
			t.Fatalf("row %d: rows came out in a different order (%s %s vs %s %s)",
				i, a.Baseline, a.Point, b.Baseline, b.Point)
		}
		if a.Checksum != b.Checksum {
			t.Errorf("%s %s: checksum %v with the flag off, %v with it on", a.Baseline, a.Point, a.Checksum, b.Checksum)
		}
		if a.NarrowestCol != b.NarrowestCol || a.WidestCol != b.WidestCol || a.Reps != b.Reps ||
			a.Uniform != b.Uniform || a.PlanBaseline != b.PlanBaseline {
			t.Errorf("%s %s: structural columns differ between flag off and flag on:\n off %+v\n on  %+v",
				a.Baseline, a.Point, a, b)
		}
	}
}

// TestAccuracyForMatchesAnAlreadyBuiltWorkload checks that the entry point
// eval/query/backend uses -- which builds its own workload, having none -- lands
// on exactly the numbers the sweep would report for the same point. The two must
// agree, or the backend CSV's sketch columns would describe a different sketch
// than figure2.csv's.
func TestAccuracyForMatchesAnAlreadyBuiltWorkload(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	cfg.Domain = 256
	cfg.InsertsPerWindow = 800
	p := Point{Windows: 3, Keys: 64, WidthDiff: 0}

	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	direct := MeasureAccuracy(cfg, p, w)
	w.Close()

	built, err := AccuracyFor(cfg, p)
	if err != nil {
		t.Fatalf("AccuracyFor: %v", err)
	}
	if built != direct {
		t.Errorf("AccuracyFor = %+v, want the same as MeasureAccuracy over a built workload %+v",
			built, direct)
	}
}
