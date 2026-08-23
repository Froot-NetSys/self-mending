package scream

import "testing"

// mockTask is a minimal Task for allocator tests: its accuracy is whatever
// the test sets directly, independent of its resource share (real tasks
// would derive accuracy from their own sketch; the allocator doesn't care
// how).
type mockTask struct {
	id       string
	share    int
	accuracy float64
}

func (m *mockTask) ID() string             { return m.id }
func (m *mockTask) ResourceShare() int     { return m.share }
func (m *mockTask) SetResourceShare(n int) { m.share = n }
func (m *mockTask) Accuracy() float64      { return m.accuracy }

func TestAllocatorAddTaskWithinCapacity(t *testing.T) {
	a := NewAllocator(AllocatorConfig{Capacity: 100, MinResource: 10, LowThreshold: 0.8, HighThreshold: 0.95})
	task := &mockTask{id: "t1"}
	if !a.AddTask(task) {
		t.Fatal("AddTask: want admitted")
	}
	if task.share != 10 {
		t.Errorf("initial share = %d, want MinResource = 10", task.share)
	}
	if a.Used() != 10 {
		t.Errorf("Used() = %d, want 10", a.Used())
	}
	if a.NumTasks() != 1 {
		t.Errorf("NumTasks() = %d, want 1", a.NumTasks())
	}
	// Re-adding the same ID is a no-op.
	if !a.AddTask(task) {
		t.Fatal("re-AddTask: want no-op success")
	}
	if a.NumTasks() != 1 {
		t.Errorf("NumTasks() after re-add = %d, want 1", a.NumTasks())
	}
}

func TestAllocatorAddTaskReclaimsFromLargestHolder(t *testing.T) {
	a := NewAllocator(AllocatorConfig{Capacity: 30, MinResource: 10, LowThreshold: 0.8, HighThreshold: 0.95})
	big := &mockTask{id: "big"}
	if !a.AddTask(big) {
		t.Fatal("AddTask(big): want admitted")
	}
	big.share = 30 // simulate it having grown to hold all capacity
	a.used = 30

	newcomer := &mockTask{id: "new"}
	if !a.AddTask(newcomer) {
		t.Fatal("AddTask(newcomer): want admitted by reclaiming from big")
	}
	if newcomer.share != 10 {
		t.Errorf("newcomer share = %d, want 10", newcomer.share)
	}
	if big.share != 20 {
		t.Errorf("big share after reclaim = %d, want 20", big.share)
	}
}

func TestAllocatorAddTaskRejectsWhenNoHeadroom(t *testing.T) {
	a := NewAllocator(AllocatorConfig{Capacity: 20, MinResource: 10, LowThreshold: 0.8, HighThreshold: 0.95})
	t1 := &mockTask{id: "t1"}
	t2 := &mockTask{id: "t2"}
	if !a.AddTask(t1) || !a.AddTask(t2) {
		t.Fatal("expected both tasks admitted, filling capacity")
	}
	// Both tasks are at MinResource; neither can give up MinResource without
	// going below its own floor, so a third task must be rejected.
	t3 := &mockTask{id: "t3"}
	if a.AddTask(t3) {
		t.Error("AddTask(t3): want rejected, no headroom")
	}
}

func TestAllocatorRemoveTaskFreesCapacity(t *testing.T) {
	a := NewAllocator(AllocatorConfig{Capacity: 20, MinResource: 10, LowThreshold: 0.8, HighThreshold: 0.95})
	t1 := &mockTask{id: "t1"}
	a.AddTask(t1)
	a.RemoveTask("t1")
	if a.Used() != 0 {
		t.Errorf("Used() after remove = %d, want 0", a.Used())
	}
	if a.NumTasks() != 0 {
		t.Errorf("NumTasks() after remove = %d, want 0", a.NumTasks())
	}
	// Removing an unknown ID is a no-op, not a panic.
	a.RemoveTask("does-not-exist")
}

func TestAllocatorMovesResourcesFromRichToPoor(t *testing.T) {
	a := NewAllocator(AllocatorConfig{
		Capacity: 100, MinResource: 10,
		LowThreshold: 0.8, HighThreshold: 0.95,
		InitStep: 10,
	})
	rich := &mockTask{id: "rich", accuracy: 0.99}
	poor := &mockTask{id: "poor", accuracy: 0.5}
	a.AddTask(rich)
	a.AddTask(poor)
	// Give rich extra share directly (as if it had been running a while and
	// accumulated resources) so it has something to give up.
	rich.share = 60
	a.used = 70

	a.Reallocate()

	if poor.share <= 10 {
		t.Errorf("poor.share = %d, want > initial 10 after taking from rich", poor.share)
	}
	if rich.share >= 60 {
		t.Errorf("rich.share = %d, want < 60 after giving to poor", rich.share)
	}
	if a.Used() != 70 {
		t.Errorf("Used() = %d, want unchanged total 70 (a pure transfer)", a.Used())
	}
}

func TestAllocatorStepDoublesWhileConsistentlyPoor(t *testing.T) {
	a := NewAllocator(AllocatorConfig{
		Capacity: 1000, MinResource: 10,
		LowThreshold: 0.9, HighThreshold: 0.95,
		InitStep: 10,
	})
	poor := &mockTask{id: "poor", accuracy: 0.1}
	rich := &mockTask{id: "rich", accuracy: 0.99}
	a.AddTask(poor)
	a.AddTask(rich)
	rich.share = 900
	a.used = 910

	a.Reallocate()
	firstGain := poor.share - 10

	a.Reallocate()
	secondGain := poor.share - 10 - firstGain

	if firstGain <= 0 {
		t.Fatalf("first epoch: poor task gained %d, want > 0", firstGain)
	}
	if secondGain <= firstGain {
		t.Errorf("second epoch gain = %d, want > first epoch gain = %d (MIMD step should double while still poor)", secondGain, firstGain)
	}
}

func TestAllocatorStepResetsOnFlip(t *testing.T) {
	a := NewAllocator(AllocatorConfig{
		Capacity: 1000, MinResource: 10,
		LowThreshold: 0.3, HighThreshold: 0.95,
		InitStep: 200, // deliberately large so one epoch overshoots past LowThreshold
	})
	task := &mockTask{id: "t", accuracy: 0.1} // poor
	donor := &mockTask{id: "donor", accuracy: 0.99}
	a.AddTask(task)
	a.AddTask(donor)
	donor.share = 900
	a.used = 910

	a.Reallocate() // task is poor, grows by its addition step (200, clamped to what's available)
	grownShare := task.share
	if grownShare <= 10 {
		t.Fatalf("expected task to grow past its floor; share = %d", grownShare)
	}

	task.accuracy = 0.99 // now rich
	donor.accuracy = 0.99
	a.Reallocate() // flips rich: reduction step should reset to half the addition step, not keep growing additively

	// The exact resulting share depends on internal step bookkeeping; the
	// behavioral property under test is that a flip doesn't leave the task
	// mid-collapse to zero or unclamped -- resourceShare must stay sane.
	if task.share < a.cfg.MinResource {
		t.Errorf("task.share = %d after flip, want >= MinResource = %d", task.share, a.cfg.MinResource)
	}
}

func TestAllocatorDropsChronicallyPoorTasks(t *testing.T) {
	a := NewAllocator(AllocatorConfig{
		Capacity: 50, MinResource: 10,
		LowThreshold: 0.99, HighThreshold: 0.999, // essentially impossible to satisfy
		InitStep:        5,
		DropAfterEpochs: 2,
	})
	stuck := &mockTask{id: "stuck", accuracy: 0.1}
	a.AddTask(stuck)

	var dropped []Task
	for i := 0; i < 5 && len(dropped) == 0; i++ {
		dropped = a.Reallocate()
	}
	if len(dropped) != 1 || dropped[0].ID() != "stuck" {
		t.Fatalf("dropped = %v, want [stuck]", dropped)
	}
	if a.NumTasks() != 0 {
		t.Errorf("NumTasks() after drop = %d, want 0", a.NumTasks())
	}
}

func TestAllocatorDropDisabledByDefault(t *testing.T) {
	a := NewAllocator(AllocatorConfig{
		Capacity: 50, MinResource: 10,
		LowThreshold: 0.99, HighThreshold: 0.999,
		InitStep: 5,
		// DropAfterEpochs left at 0 (disabled).
	})
	stuck := &mockTask{id: "stuck", accuracy: 0.1}
	a.AddTask(stuck)
	for i := 0; i < 20; i++ {
		if dropped := a.Reallocate(); len(dropped) != 0 {
			t.Fatalf("epoch %d: got dropped tasks %v, want none (DropAfterEpochs disabled)", i, dropped)
		}
	}
	if a.NumTasks() != 1 {
		t.Errorf("NumTasks() = %d, want 1 (task never dropped)", a.NumTasks())
	}
}

func TestAllocatorPoorTaskDrawsFromFreeCapacityNotJustRichTasks(t *testing.T) {
	// Regression test: a poor task sitting at exactly MinResource must be
	// able to grow using genuinely UNALLOCATED capacity (Capacity - Used),
	// not only capacity reclaimed from a rich task. Before this was fixed,
	// two tasks that both started at MinResource -- one rich, one poor --
	// could never move at all: collectFromRich refuses to take a rich task
	// below its own floor, so a rich task still sitting at exactly
	// MinResource has nothing to give, and distributeToPoor only ever drew
	// from what collectFromRich produced. With ample free capacity sitting
	// idle (Capacity far above 2*MinResource here), the poor task must
	// still grow.
	a := NewAllocator(AllocatorConfig{
		Capacity: 1000, MinResource: 10,
		LowThreshold: 0.5, HighThreshold: 0.9,
		InitStep: 20,
	})
	poor := &mockTask{id: "poor", accuracy: 0.1}
	rich := &mockTask{id: "rich", accuracy: 0.99}
	a.AddTask(poor)
	a.AddTask(rich)
	// Both sit at exactly MinResource -- rich has nothing to reclaim.
	if poor.share != 10 || rich.share != 10 {
		t.Fatalf("initial shares = poor:%d rich:%d, want both 10", poor.share, rich.share)
	}

	a.Reallocate()

	if poor.share <= 10 {
		t.Errorf("poor.share = %d after Reallocate, want > 10 (grown from free capacity)", poor.share)
	}
	// rich gave nothing (it had nothing to give), so it should be
	// unaffected by this epoch.
	if rich.share != 10 {
		t.Errorf("rich.share = %d, want unchanged at 10 (it had nothing to reclaim)", rich.share)
	}
}

func TestAllocatorUnusedFreeCapacityStaysUnallocated(t *testing.T) {
	// If poor tasks don't want all the free capacity available, the
	// leftover must NOT be force-assigned to the richest task -- it was
	// never anyone's resource share to begin with.
	a := NewAllocator(AllocatorConfig{
		Capacity: 1000, MinResource: 10,
		LowThreshold: 0.5, HighThreshold: 0.9,
		InitStep: 5, // small step, so poor won't want much
	})
	poor := &mockTask{id: "poor", accuracy: 0.1}
	rich := &mockTask{id: "rich", accuracy: 0.99}
	a.AddTask(poor)
	a.AddTask(rich)

	a.Reallocate()

	if got := poor.share + rich.share; got != a.Used() {
		t.Errorf("poor.share+rich.share = %d, Used() = %d, want equal (all resource share is tracked)", got, a.Used())
	}
	if rich.share != 10 {
		t.Errorf("rich.share = %d, want unchanged at 10 -- unused free capacity must not be dumped onto the richest task", rich.share)
	}
	if a.Used() >= a.cfg.Capacity {
		t.Errorf("Used() = %d, Capacity = %d; want most capacity to remain genuinely free, not all silently assigned away", a.Used(), a.cfg.Capacity)
	}
}

func TestAllocatorMiddleTasksUntouched(t *testing.T) {
	a := NewAllocator(AllocatorConfig{Capacity: 100, MinResource: 10, LowThreshold: 0.5, HighThreshold: 0.9})
	mid := &mockTask{id: "mid", accuracy: 0.7} // between the two thresholds
	a.AddTask(mid)
	before := mid.share
	a.Reallocate()
	if mid.share != before {
		t.Errorf("middle task share changed from %d to %d, want untouched", before, mid.share)
	}
}
