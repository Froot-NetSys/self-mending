package self_mending

import "testing"

func TestAlignedEWMAControllerUsesScaledEWMASignal(t *testing.T) {
	controller := alignedEWMAErrController{alignedRelativeErrController{
		target: 10, row: 3, globalMinCol: 12, maxCol: 48, numSubSketches: 4,
	}}
	stats := WindowStats{
		Row: 3, Cells: 72, Aligned: true, AlignedStep: 3, Samples: 100,
		ScaledAvgRelativeUnseenError: 0.001, ScaledAvgEWMAUnseenError: 20,
	}
	if got := controller.NextStep(stats); got != 6 {
		t.Fatalf("EWMA growth step = %d, want 6", got)
	}
	stats.ScaledAvgRelativeUnseenError = 100
	stats.ScaledAvgEWMAUnseenError = 1
	if got := controller.NextStep(stats); got != 0 {
		t.Fatalf("EWMA shrink step = %d, want 0", got)
	}
}

func TestAlignedEWMAWindowBuildsNextLayout(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize: 1, Row: 3, NumSubSketches: 4,
		InitCol: 24, MaxCol: 32, GlobalMinCMSCol: 12,
		AlignedHashing: true, AlignedEWMAControl: true, TargetError: 1e-8,
	}
	manager, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manager.Free() }()
	for i := 0; i < 1000; i++ {
		if err := manager.Insert("series", 0, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	stats, ok := manager.WindowStatsAt("series", 0)
	if !ok || stats.ScaledAvgEWMAUnseenError <= cfg.TargetError {
		t.Fatalf("first window EWMA stats = %+v, found = %v", stats, ok)
	}
	window, _ := manager.CurrentWindow("series")
	if got := window.cms.ScaledAvgEWMA(); got != stats.ScaledAvgEWMAUnseenError {
		t.Fatalf("window EWMA = %v, stats EWMA = %v", got, stats.ScaledAvgEWMAUnseenError)
	}
	if err := manager.Insert("series", 1, 0); err != nil {
		t.Fatal(err)
	}
	stats, ok = manager.WindowStatsAt("series", 1)
	if !ok || stats.AlignedStep != 4 || stats.Cells != 96 {
		t.Fatalf("next window stats = %+v, found = %v; want step 4 and 96 cells", stats, ok)
	}
}

func TestAlignedEWMAWindowRejectsConflictingControllers(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize: 1, Row: 3, NumSubSketches: 4,
		InitCol: 24, MaxCol: 32, GlobalMinCMSCol: 12,
		AlignedHashing: true, AlignedEWMAControl: true,
		AlignedRelativeControl: true, TargetError: 10,
	}
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Fatal("conflicting aligned controllers should fail")
	}
	cfg.AlignedRelativeControl = false
	cfg.TargetError = 0
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Fatal("missing EWMA target should fail")
	}
}
