package sketchcache

import (
	"math"
	"strings"
	"testing"

	yamlv2 "go.yaml.in/yaml/v2"
)

// widthSeries ingests keysPerWindow[w] keys into window w of a cache built
// with controller and returns each window's counters, read while it is the
// open window, after all its samples.
func widthSeries(t *testing.T, controller string, target float64, keysPerWindow []int) []int {
	t.Helper()
	c, err := New(Config{WindowMS: 1000, Retain: 2, TargetError: target, TopKInitCol: 1024,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKController: controller})
	if err != nil {
		t.Fatal(err)
	}
	var cells []int
	for w, keys := range keysPerWindow {
		ingestWindow(t, c, int64(w), keys)
		for _, b := range c.topk.buckets {
			cells = append(cells, b.cur.cms.CellCount())
		}
	}
	return cells
}

// reversals counts direction changes of the width after window from.
func reversals(cells []int, from int) (changes, revs int) {
	dir := 0
	for i := from + 1; i < len(cells); i++ {
		if cells[i] == cells[i-1] {
			continue
		}
		changes++
		d := 1
		if cells[i] < cells[i-1] {
			d = -1
		}
		if dir != 0 && d != dir {
			revs++
		}
		dir = d
	}
	return changes, revs
}

// TestAlignedEWMAControllerSettlesAfterATrafficStep: traffic steps from
// 3000 to 12000 keys per window. The aligned controller grows to the new
// load in one window and then holds (the default controller's series is
// logged for comparison).
func TestAlignedEWMAControllerSettlesAfterATrafficStep(t *testing.T) {
	keys := make([]int, 40)
	for w := range keys {
		keys[w] = 3000
		if w >= 15 {
			keys[w] = 12000
		}
	}
	const target = 20
	aligned := widthSeries(t, ControllerAlignedEWMA, target, keys)
	def := widthSeries(t, ControllerDefault, target, keys)
	t.Logf("aligned_ewma counters per window: %v", aligned)
	t.Logf("default counters per window:      %v", def)
	if aligned[30] <= aligned[10] {
		t.Fatalf("aligned controller did not grow with the traffic: %d then %d counters", aligned[10], aligned[30])
	}
	// Settled windows: before the step and after a few windows past it.
	for _, span := range [][2]int{{5, 15}, {20, 40}} {
		if c, r := reversals(aligned[:span[1]], span[0]); r > 0 || c > 1 {
			t.Fatalf("aligned controller oscillates in windows [%d, %d): %d changes, %d reversals: %v", span[0], span[1], c, r, aligned[span[0]:span[1]])
		}
	}
}

// TestAlignedEWMASketchBytesCountMixedRows: in a mixed-row layout (some
// rows doubled), MemoryUsage counts each window's exact counters, and
// TopKStats.Cells / Row is the window's mean total width.
func TestAlignedEWMASketchBytesCountMixedRows(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 4, TargetError: 20, TopKInitCol: 1024,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKController: ControllerAlignedEWMA})
	if err != nil {
		t.Fatal(err)
	}
	mixed := false
	for w := int64(0); w < 6; w++ {
		ingestWindow(t, c, w, 12000)
		var want int64
		for _, b := range c.topk.buckets {
			for _, win := range append(append([]*topkWindow{}, b.closed...), b.cur) {
				want += 8 * int64(win.cms.CellCount())
				if win.step%5 != 0 {
					mixed = true
				}
			}
			stats, _ := c.topk.windowStats(b, []*topkWindow{b.cur})
			if stats.Cells != b.cur.cms.CellCount() || stats.Row != 5 {
				t.Fatalf("stats cells %d row %d, window cells %d", stats.Cells, stats.Row, b.cur.cms.CellCount())
			}
		}
		if got := memoryOf(t, c, "bytes").SketchBytes; got != want {
			t.Fatalf("window %d: sketch bytes %d, want %d", w, got, want)
		}
	}
	if !mixed {
		t.Fatal("no window reached a mixed-row layout; the test does not cover it")
	}
	// A multi-window query over windows of different layouts still answers.
	groups, _, ok, err := c.TopK(TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: 3000, K: 3, Agg: true, Grouping: []string{"src"}}, 5000)
	if err != nil || !ok || len(groups) != 3 {
		t.Fatalf("multi-window topk: %d groups, ok %v, err %v", len(groups), ok, err)
	}
}

func TestAlignedEWMAConfig(t *testing.T) {
	yaml := func(extra string) string {
		return "window: 1m\nretain: 3\ntarget_error: 1000\ntopk:\n  init_col: 1024\n" + extra + "  group_by:\n    bytes: [src]\n"
	}
	for _, tc := range []struct {
		extra, err string
	}{
		{"  controller: aligned_ewma\n", ""},
		{"  controller: aligned_ewma\n  sketch: cms\n", ""}, // a cms layer ignores it
		{"  controller: default\n", ""},
		{"  controller: pid\n", "controller must be"},
		{"  controller: aligned_ewma\n  min_col: 384\n", "must be min_col"},
	} {
		var fc FileConfig
		if err := yamlv2.UnmarshalStrict([]byte(yaml(tc.extra)), &fc); err != nil {
			t.Fatal(err)
		}
		_, err := New(fc.Config())
		if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
			t.Fatalf("%q: err %v, want %q", tc.extra, err, tc.err)
		}
	}
}

// TestAlignedEWMAMinColsFloor: with a huge target the aligned controller
// shrinks a lightly loaded sketch to its smallest layout; with
// TopKControllerMinCols it stops at the floor (row x floor counters), and
// growth above the floor is unchanged.
func TestAlignedEWMAMinColsFloor(t *testing.T) {
	series := func(floor int, target float64, keys int) []int {
		t.Helper()
		c, err := New(Config{WindowMS: 1000, Retain: 2, TargetError: target, TopKInitCol: 1024,
			TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKController: ControllerAlignedEWMA, TopKControllerMinCols: floor})
		if err != nil {
			t.Fatal(err)
		}
		var cells []int
		for w := range 12 {
			ingestWindow(t, c, int64(w), keys)
			for _, b := range c.topk.buckets {
				cells = append(cells, b.cur.cms.CellCount())
			}
		}
		return cells
	}
	const row = 5 // CM_ROW_NO
	free := series(0, 1e9, 500)
	floored := series(512, 1e9, 500)
	if free[len(free)-1] >= row*512 {
		t.Fatalf("without a floor the controller should shrink below 512 columns: %v", free)
	}
	for w, c := range floored[1:] {
		if c < row*512 {
			t.Fatalf("window %d has %d counters, below the floor of %d: %v", w+1, c, row*512, floored)
		}
	}
	grown := series(512, 1, 20000)
	if grown[len(grown)-1] <= row*1024 {
		t.Fatalf("growth above the floor must be unchanged: %v", grown)
	}
	if _, err := New(Config{WindowMS: 1000, Retain: 2, TopKInitCol: 1024, TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKControllerMinCols: 512}); err == nil {
		t.Fatal("controller_min_cols without an aligned controller must be rejected")
	}
}

// TestAlignedEWMAControllerSubSketches: aligned_ewma grows with a traffic
// step and holds afterwards, with the default and with 4 sub-sketches; with
// 4 the layouts stay valid.
func TestAlignedEWMAControllerSubSketches(t *testing.T) {
	keys := make([]int, 30)
	for w := range keys {
		keys[w] = 3000
		if w >= 12 {
			keys[w] = 12000
		}
	}
	for _, sub := range []int{0, 4} {
		c, err := New(Config{WindowMS: 1000, Retain: 2, TargetError: 20, TopKInitCol: 1024,
			TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKController: ControllerAlignedEWMA, TopKSubSketches: sub})
		if err != nil {
			t.Fatal(err)
		}
		var cells []int
		for w, n := range keys {
			ingestWindow(t, c, int64(w), n)
			for _, b := range c.topk.buckets {
				cells = append(cells, b.cur.cms.CellCount())
				if got := b.cur.cms.NumSubSketches(); sub == 4 && got != 4 {
					t.Fatalf("%d sub-sketches, want 4", got)
				}
			}
		}
		if cells[25] <= cells[10] {
			t.Fatalf("sub-sketches %d: aligned_ewma did not grow with the traffic: %v", sub, cells)
		}
		if ch, r := reversals(cells[:30], 18); r > 0 || ch > 1 {
			t.Fatalf("sub-sketches %d: aligned_ewma oscillates after the step: %v", sub, cells)
		}
	}
	if _, err := New(Config{WindowMS: 1000, Retain: 2, TopKInitCol: 1024, TopKMinCol: 130, TopKGroupBy: map[string][]string{"bytes": {"src"}},
		TopKController: ControllerAlignedEWMA, TopKSubSketches: 4}); err == nil {
		t.Fatal("an aligned min_col that is not a multiple of the sub-sketches must be rejected")
	}
}

// testController is a 4-sub-sketch aligned controller with min_col 128 and
// the library's row count, as New builds one.
func testController(shrinkHold int, growCap float64) alignedController {
	return alignedController{target: 100, row: 5, minCol: 128, maxCol: 65536, subSketch: 4, shrinkHold: shrinkHold, growCap: growCap}
}

// TestAlignedControllerOptionsOffAreTheDefault: without the damping options
// the controller ignores the below-shrink run, and with them off it picks
// the same step as before for every error, in every band.
func TestAlignedControllerOptionsOffAreTheDefault(t *testing.T) {
	c := testController(0, 0)
	for step := 0; step <= 20; step++ {
		cells := c.alignedCells(step)
		for _, obs := range []float64{1, 20, 30, 50, 79, 80, 90, 100, 101, 150, 400, 2000} {
			want := c.next(step, cells, 10, obs, 0)
			for _, run := range []int{1, 2, 7} {
				if got := c.next(step, cells, 10, obs, run); got != want {
					t.Fatalf("step %d, error %g: below-run %d changed the step to %d, want %d", step, obs, run, got, want)
				}
			}
			if hold1 := testController(1, 0); hold1.next(step, cells, 10, obs, 1) != want {
				t.Fatalf("step %d, error %g: shrink hold 1 must shrink at the first window", step, obs)
			}
		}
	}
}

// TestAlignedControllerShrinkHold: with shrinkHold 3 a window below the
// shrink band holds the width until it is the third in a row, and then
// shrinks exactly as the undamped controller does. Errors in the hold band
// and above target are unaffected.
func TestAlignedControllerShrinkHold(t *testing.T) {
	plain, held := testController(0, 0), testController(3, 0)
	const step = 15
	cells := plain.alignedCells(step)
	for _, obs := range []float64{10, 30, 60} { // below 0.25, 0.5 and 0.8 x target
		shrunk := plain.next(step, cells, 10, obs, 1)
		if shrunk >= step {
			t.Fatalf("error %g: the undamped controller should shrink from step %d, got %d", obs, step, shrunk)
		}
		for run := 1; run < 3; run++ {
			if got := held.next(step, cells, 10, obs, run); got != step {
				t.Fatalf("error %g, below-run %d: want hold at step %d, got %d", obs, run, step, got)
			}
		}
		for _, run := range []int{3, 4, 10} {
			if got := held.next(step, cells, 10, obs, run); got != shrunk {
				t.Fatalf("error %g, below-run %d: want the undamped shrink to %d, got %d", obs, run, shrunk, got)
			}
		}
	}
	for _, obs := range []float64{90, 300} {
		if got, want := held.next(step, cells, 10, obs, 0), plain.next(step, cells, 10, obs, 0); got != want {
			t.Fatalf("error %g: shrink hold changed a hold/grow decision: %d, want %d", obs, got, want)
		}
	}
}

// TestAlignedControllerGrowCap: an error 10x the target grows the undamped
// controller to at least 10x the counters; growCap 2 stops at one doubling
// (row steps), and an error under the cap grows as before.
func TestAlignedControllerGrowCap(t *testing.T) {
	plain, capped := testController(0, 0), testController(0, 2)
	const step = 10
	cells := plain.alignedCells(step)
	if got := plain.next(step, cells, 10, 1000, 0); plain.alignedCells(got) < 10*cells {
		t.Fatalf("undamped growth to step %d has %d counters, want >= %d", got, plain.alignedCells(got), 10*cells)
	}
	got := capped.next(step, cells, 10, 1000, 0)
	if got != step+5 || capped.alignedCells(got) != 2*cells {
		t.Fatalf("capped growth went to step %d (%d counters), want step %d (%d)", got, capped.alignedCells(got), step+5, 2*cells)
	}
	if a, b := capped.next(step, cells, 10, 150, 0), plain.next(step, cells, 10, 150, 0); a != b {
		t.Fatalf("growth under the cap changed: %d, want %d", a, b)
	}
}

// TestAlignedControllerDampingAlternatingLoad: the load alternates between
// 2 heavy and 5 light windows. Undamped, the width shrinks in the light
// windows and the next heavy window lands on a narrow sketch; with
// controller_shrink_hold 6 the light runs (5 < 6) never shrink it, and with
// controller_grow_cap 2 no window has more than twice the previous one's
// counters.
func TestAlignedControllerDampingAlternatingLoad(t *testing.T) {
	keys := make([]int, 42)
	for w := range keys {
		keys[w] = 300
		if w%7 < 2 {
			keys[w] = 12000
		}
	}
	series := func(hold int, grow float64) []int {
		t.Helper()
		c, err := New(Config{WindowMS: 1000, Retain: 2, TargetError: 20, TopKInitCol: 1024,
			TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKController: ControllerAlignedEWMA,
			TopKControllerShrinkHold: hold, TopKControllerGrowCap: grow})
		if err != nil {
			t.Fatal(err)
		}
		var cells []int
		for w, n := range keys {
			ingestWindow(t, c, int64(w), n)
			for _, b := range c.topk.buckets {
				cells = append(cells, b.cur.cms.CellCount())
			}
		}
		return cells
	}
	plain, held, capped := series(0, 0), series(6, 0), series(0, 2)
	t.Logf("undamped: %v", plain)
	t.Logf("hold 6:   %v", held)
	t.Logf("grow 2:   %v", capped)
	shrinks := func(cells []int, from int) int {
		n := 0
		for i := from + 1; i < len(cells); i++ {
			if cells[i] < cells[i-1] {
				n++
			}
		}
		return n
	}
	if shrinks(plain, 14) == 0 {
		t.Fatalf("the undamped controller should shrink in the light windows: %v", plain)
	}
	if n := shrinks(held, 14); n != 0 {
		t.Fatalf("with hold 6 the width shrank %d times after warm-up: %v", n, held)
	}
	for i := 1; i < len(capped); i++ {
		if capped[i] > 2*capped[i-1] {
			t.Fatalf("window %d grew from %d to %d counters, above the 2x cap: %v", i, capped[i-1], capped[i], capped)
		}
	}
	for _, bad := range []Config{
		{TopKControllerShrinkHold: 3},                                         // no aligned controller
		{TopKController: ControllerAlignedEWMA, TopKControllerShrinkHold: -1}, // negative
		{TopKController: ControllerAlignedEWMA, TopKControllerGrowCap: 1},     // not > 1
		{TopKControllerGrowCap: 2},                                            // no aligned controller
	} {
		bad.WindowMS, bad.Retain, bad.TopKInitCol, bad.TopKGroupBy = 1000, 2, 1024, map[string][]string{"bytes": {"src"}}
		if _, err := New(bad); err == nil {
			t.Fatalf("config %+v must be rejected", bad)
		}
	}
}

// nextWithoutJump is alignedController.next without the jump option, the
// reference TestAlignedControllerJumpOffIsTheDefault compares against.
func nextWithoutJump(c alignedController, step, cells int, samples uint64, observed float64, belowRun int) int {
	if samples == 0 {
		return step
	}
	desired := float64(cells)
	switch {
	case observed > c.target:
		growth := observed / c.target
		if c.growCap > 0 {
			growth = math.Min(growth, c.growCap)
		}
		desired *= growth
		next := step
		for cand := step + 1; cand <= c.maxStep(); cand++ {
			n := c.alignedCells(cand)
			if n > c.row*c.maxCol {
				break
			}
			next = cand
			if float64(n) >= desired {
				break
			}
		}
		return next
	case observed < c.target*0.8:
		if belowRun < c.shrinkHold {
			return step
		}
		minFraction := 0.6
		if observed < c.target*0.25 {
			minFraction = 0.5
		}
		floor := math.Max(desired*minFraction, desired*observed/(c.target*0.8))
		next := step
		for cand := step - 1; cand >= 0; cand-- {
			if float64(c.alignedCells(cand)) < floor {
				break
			}
			next = cand
			if observed >= c.target*0.5 {
				break
			}
		}
		return next
	default:
		return step
	}
}

// TestAlignedControllerJumpOffIsTheDefault: with jump off, every decision
// (and the shrink band the below-run counts) is the one without the option,
// for every shrink hold and grow cap, step, error and below-run count.
func TestAlignedControllerJumpOffIsTheDefault(t *testing.T) {
	for _, hold := range []int{0, 1, 3, 6} {
		for _, grow := range []float64{0, 1.5, 2, 4} {
			c := testController(hold, grow)
			for step := 0; step <= c.maxStep(); step++ {
				cells := c.alignedCells(step)
				for _, obs := range []float64{0, 1, 10, 24.9, 25, 30, 49.9, 50, 60, 79.9, 80, 85, 90, 99.9, 100, 100.1, 150, 199, 200, 201, 399, 400, 401, 1000, 1e4, 1e6} {
					if c.belowShrink(obs) != (obs < c.target*0.8) {
						t.Fatalf("error %g: shrink band changed", obs)
					}
					for _, run := range []int{0, 1, 2, 5, 6, 7} {
						for _, samples := range []uint64{0, 10} {
							if got, want := c.next(step, cells, samples, obs, run), nextWithoutJump(c, step, cells, samples, obs, run); got != want {
								t.Fatalf("hold %d, grow %g, step %d, error %g, below-run %d: step %d, want %d", hold, grow, step, obs, run, got, want)
							}
						}
					}
				}
			}
		}
	}
}

// TestAlignedControllerJump: with grow cap 2 and jump 4, an error 10x the
// target grows in one window to at least 10x the counters (10^0.5 x with
// jump exponent 0.5), while an error 3x the target (below the jump) stays
// capped at one doubling.
func TestAlignedControllerJump(t *testing.T) {
	capped := testController(6, 2)
	jumping, sqrt := capped, capped
	jumping.jump = 4
	sqrt.jump, sqrt.jumpExp = 4, 0.5
	const step = 10
	cells := capped.alignedCells(step)
	if got := capped.next(step, cells, 10, 1000, 0); capped.alignedCells(got) != 2*cells {
		t.Fatalf("capped growth: %d counters, want %d", capped.alignedCells(got), 2*cells)
	}
	for _, tc := range []struct {
		c      alignedController
		factor float64
	}{{jumping, 10}, {sqrt, math.Sqrt(10)}} {
		got := tc.c.next(step, cells, 10, 1000, 0)
		if n := tc.c.alignedCells(got); float64(n) < tc.factor*float64(cells) || float64(tc.c.alignedCells(got-1)) >= tc.factor*float64(cells) {
			t.Fatalf("jump exponent %g: step %d has %d counters, want the first step with >= %g x %d", tc.c.jumpExp, got, n, tc.factor, cells)
		}
	}
	for _, obs := range []float64{150, 300, 400} {
		if a, b := jumping.next(step, cells, 10, obs, 0), capped.next(step, cells, 10, obs, 0); a != b {
			t.Fatalf("error %g (<= jump x target): step %d, want the capped %d", obs, a, b)
		}
	}
}

// TestAlignedControllerJumpConfig: invalid jump options are rejected.
func TestAlignedControllerJumpConfig(t *testing.T) {
	for _, bad := range []Config{
		{TopKController: ControllerAlignedEWMA, TopKControllerJump: 1},                             // not > 1
		{TopKController: ControllerAlignedEWMA, TopKControllerJumpExp: 0.5},                        // no jump
		{TopKController: ControllerAlignedEWMA, TopKControllerJump: 4, TopKControllerJumpExp: 1.5}, // > 1
		{TopKControllerJump: 4}, // no aligned controller
	} {
		bad.WindowMS, bad.Retain, bad.TopKInitCol, bad.TopKGroupBy = 1000, 2, 1024, map[string][]string{"bytes": {"src"}}
		if _, err := New(bad); err == nil {
			t.Fatalf("config %+v must be rejected", bad)
		}
	}
}

// TestAlignedControllerPolicies: the proportional policy requests
// error/target times the counters and the constant one twice or half,
// both rounded up to the next layout, holding inside [0.8, 1] x target
// and shrinking at once (no hold).
func TestAlignedControllerPolicies(t *testing.T) {
	c := testController(0, 0)
	const step = 10
	cells := c.alignedCells(step)
	first := func(budget float64) int { // first step with at least budget counters
		s := 0
		for float64(c.alignedCells(s)) < budget {
			s++
		}
		return s
	}
	for _, tc := range []struct {
		policy   string
		observed float64
		want     int
	}{
		{PolicyProportional, 1000, first(10 * float64(cells))},
		{PolicyProportional, 300, first(3 * float64(cells))},
		{PolicyProportional, 90, step},
		{PolicyProportional, 50, first(0.5 * float64(cells))},
		{PolicyConstant, 1000, first(2 * float64(cells))},
		{PolicyConstant, 50, first(0.5 * float64(cells))},
		{PolicyConstant, 10, first(0.5 * float64(cells))},
	} {
		p := c
		p.policy = tc.policy
		if got := p.next(step, cells, 10, tc.observed, 1); got != tc.want {
			t.Errorf("%s at error %g: step %d, want %d", tc.policy, tc.observed, got, tc.want)
		}
	}
}

func TestAlignedControllerFreeShrink(t *testing.T) {
	c := testController(0, 0)
	const step = 10
	cells := c.alignedCells(step)
	first := func(budget float64) int { // first step with at least budget counters
		s := 0
		for float64(c.alignedCells(s)) < budget {
			s++
		}
		return s
	}
	for _, tc := range []struct {
		observed      float64
		limited, free int
	}{
		{60, step - 1, first(0.75 * float64(cells))},                     // near target: one step, or straight to 0.75x
		{10, first(0.5 * float64(cells)), first(0.125 * float64(cells))}, // far below: at most half, or straight to 1/8
	} {
		f := c
		f.freeShrink = true
		if got := c.next(step, cells, 10, tc.observed, 1); got != tc.limited {
			t.Errorf("limited shrink at error %g: step %d, want %d", tc.observed, got, tc.limited)
		}
		if got := f.next(step, cells, 10, tc.observed, 1); got != tc.free {
			t.Errorf("free shrink at error %g: step %d, want %d", tc.observed, got, tc.free)
		}
	}
}
