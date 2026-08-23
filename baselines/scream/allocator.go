package scream

import "sort"

// Task is the allocator's view of one concurrent measurement task: it
// reports its own current resource share and accuracy estimate, and accepts
// a new resource share from the allocator. A caller's own task type (e.g.
// one wrapping a *CountMinSketch and threshold, using TaskPrecision over
// EstimatePrecisionPerRow for Accuracy) implements this so the allocator has
// no dependency on sketch internals -- mirrors AllocationTaskView in the
// reference DREAM/SCREAM implementation (github.com/USC-NSL/SCREAM).
type Task interface {
	// ID uniquely identifies the task across the allocator's lifetime.
	ID() string
	// ResourceShare returns the task's current resource allocation (e.g.
	// sketch width in columns). The allocator tracks this only to compute
	// free capacity; the authoritative value lives in the caller's Task.
	ResourceShare() int
	// SetResourceShare is called by the allocator when it changes the
	// task's share. The caller is responsible for resizing its own sketch
	// to match (e.g. building a fresh, wider CountMinSketch) before the
	// next epoch -- paper §3: "tasks update sketch parameters based on the
	// number of assigned counters."
	SetResourceShare(int)
	// Accuracy reports the task's current accuracy estimate in [0,1] (e.g.
	// TaskPrecision over EstimatePrecisionPerRow), measured however the
	// caller's task type sees fit -- the allocator only compares it against
	// AllocatorConfig's thresholds.
	Accuracy() float64
}

// AllocatorConfig configures an Allocator.
type AllocatorConfig struct {
	Capacity      int     // total resource units shared across all tasks
	MinResource   int     // floor per task; also the share a newly-admitted task starts with
	LowThreshold  float64 // Accuracy() below this => "poor": needs more resources
	HighThreshold float64 // Accuracy() above this => "rich": can give resources up

	// InitStep is the addition/reduction step a newly admitted task starts
	// with. <= 0 selects a default of Capacity/32, clamped up to MinResource.
	InitStep int

	// DropAfterEpochs evicts a task that has been "poor" for this many
	// CONSECUTIVE Reallocate calls without ever reaching LowThreshold, even
	// after being repeatedly given more resources -- paper §3's admission
	// control, which "may drop tasks" when it cannot satisfy accepted ones.
	// <= 0 disables dropping.
	DropAfterEpochs int
}

// record is the allocator's private per-task bookkeeping: everything a Task
// implementation itself doesn't need to know about.
type record struct {
	task Task

	additionStep  int
	reductionStep int

	classified       bool // false until the first Reallocate has observed this task
	wasRich, wasPoor bool
	poorStreak       int // consecutive epochs classified poor
	joinOrder        int // admission order; the distributor serves poor tasks in this order (older first) -- a simple, documented fairness policy, not specified as "the" choice by the paper
}

// Allocator is SCREAM/DREAM's dynamic resource allocator (paper §3): each
// epoch it reallocates a fixed capacity across concurrent tasks based on
// their self-reported accuracy, giving to tasks below their bound from
// tasks above it, with a per-task step size that adapts (MIMD-style: double
// while still wrong in the same direction, halve on flipping) so
// convergence is fast without oscillating -- the paper's own description of
// DREAM's property it reuses. See doc.go for exactly what this
// implementation fixes vs. leaves configurable, relative to the reference,
// which offers this as one of several interchangeable policies.
type Allocator struct {
	cfg           AllocatorConfig
	records       map[string]*record
	order         []string // admission order, for deterministic iteration
	used          int
	nextJoinOrder int
}

// NewAllocator builds an Allocator. cfg.Capacity and cfg.MinResource must be
// positive and cfg.MinResource <= cfg.Capacity.
func NewAllocator(cfg AllocatorConfig) *Allocator {
	if cfg.InitStep <= 0 {
		cfg.InitStep = cfg.Capacity / 32
		if cfg.InitStep < cfg.MinResource {
			cfg.InitStep = cfg.MinResource
		}
	}
	return &Allocator{cfg: cfg, records: make(map[string]*record)}
}

// Used returns the total resource units currently assigned across all
// admitted tasks.
func (a *Allocator) Used() int { return a.used }

// NumTasks returns the number of currently-admitted tasks.
func (a *Allocator) NumTasks() int { return len(a.order) }

// AddTask admits t at cfg.MinResource, taken from whichever task currently
// holds the largest share if there isn't enough free capacity outright
// (paper §3 admission control; reference ThresholdGuaranteeAlgorithm2.
// addTask: "just give min resource from the one with max resource"). It
// returns false, rejecting the task, only when even the largest holder
// cannot spare MinResource without going below its own floor --
// t.SetResourceShare is not called in that case. Adding a task whose ID is
// already admitted is a no-op that returns true.
func (a *Allocator) AddTask(t Task) bool {
	if _, exists := a.records[t.ID()]; exists {
		return true
	}
	if free := a.cfg.Capacity - a.used; free < a.cfg.MinResource {
		donor := a.largestHolder()
		if donor == nil || donor.task.ResourceShare()-a.cfg.MinResource < a.cfg.MinResource {
			return false // no headroom anywhere: reject
		}
		donor.task.SetResourceShare(donor.task.ResourceShare() - a.cfg.MinResource)
		a.used -= a.cfg.MinResource
	}
	t.SetResourceShare(a.cfg.MinResource)
	a.used += a.cfg.MinResource
	a.records[t.ID()] = &record{
		task:          t,
		additionStep:  a.cfg.InitStep,
		reductionStep: a.cfg.InitStep,
		joinOrder:     a.nextJoinOrder,
	}
	a.order = append(a.order, t.ID())
	a.nextJoinOrder++
	return true
}

func (a *Allocator) largestHolder() *record {
	var best *record
	for _, id := range a.order {
		r := a.records[id]
		if best == nil || r.task.ResourceShare() > best.task.ResourceShare() {
			best = r
		}
	}
	return best
}

// RemoveTask evicts the task with the given ID, if admitted, returning its
// resources to the free pool. A no-op for an unknown ID.
func (a *Allocator) RemoveTask(id string) {
	r, ok := a.records[id]
	if !ok {
		return
	}
	a.used -= r.task.ResourceShare()
	delete(a.records, id)
	for i, oid := range a.order {
		if oid == id {
			a.order = append(a.order[:i], a.order[i+1:]...)
			break
		}
	}
}

// classified pairs a record with its classification for this epoch, so
// Reallocate doesn't recompute Accuracy() (a caller-supplied, possibly
// expensive estimate) more than once per task per epoch.
type taskClass struct {
	rec  *record
	rich bool
	poor bool
}

// Reallocate runs one allocation epoch (paper §3, Figure 2's periodic
// "Allocation" step): classify every admitted task rich/poor/middle against
// cfg.Low/HighThreshold, adapt each task's addition/reduction step, then
// move resources from rich tasks to poor tasks in admission order. It calls
// t.SetResourceShare on every task whose share changes this epoch.
//
// dropped lists tasks Reallocate evicted this epoch because they stayed
// poor for more than cfg.DropAfterEpochs consecutive epochs even after
// repeatedly receiving more resources (cfg.DropAfterEpochs <= 0 disables
// this).
func (a *Allocator) Reallocate() (dropped []Task) {
	var richList, poorList []taskClass

	for _, id := range a.order {
		r := a.records[id]
		acc := r.task.Accuracy()
		rich := acc > a.cfg.HighThreshold
		poor := acc < a.cfg.LowThreshold

		if r.classified {
			// MIMD step adaptation (mirrors MIMDStepUpdater/AIMDStepUpdater's
			// core "stayed poor"/"stayed rich" cases): a task that stays in
			// the same rich/poor state as last epoch has that step DOUBLED,
			// so convergence accelerates the longer it keeps being wrong in
			// the same direction; a task that flips state has the relevant
			// step reset to half its former size, so it doesn't overshoot
			// once it's near its bound. A task that's neither (middle) is
			// left untouched either way -- its steps stay ready for whichever
			// direction it moves next.
			switch {
			case poor && r.wasPoor:
				r.additionStep += r.additionStep
			case rich && r.wasRich:
				r.reductionStep += r.reductionStep
			case poor && !r.wasPoor:
				r.additionStep = max(a.cfg.MinResource, r.additionStep/2)
			case rich && !r.wasRich:
				r.reductionStep = max(a.cfg.MinResource, r.reductionStep/2)
			}
		}
		r.classified = true

		if poor {
			r.poorStreak++
		} else {
			r.poorStreak = 0
		}
		r.wasRich, r.wasPoor = rich, poor

		switch {
		case rich:
			richList = append(richList, taskClass{r, true, false})
		case poor:
			poorList = append(poorList, taskClass{r, false, true})
		}
	}

	// The pool poor tasks draw from is reclaimed-from-rich resources PLUS
	// whatever capacity was never allocated to anyone in the first place
	// (cfg.Capacity - a.used) -- without the latter, a task sitting exactly
	// at MinResource can never act as a donor (collectFromRich refuses to
	// take it below its own floor), so if every admitted task happens to
	// still be at MinResource, nothing could ever move even with spare
	// capacity sitting idle. The reference implementation models this same
	// idea as a "dummy" task holding unallocated capacity
	// (ThresholdGuaranteeAlgorithm2.dummyTaskRecord); this package tracks
	// it as a plain quantity instead of a fake Task.
	collected := a.collectFromRich(richList)
	free := a.cfg.Capacity - a.used
	if free < 0 {
		free = 0
	}
	given := a.distributeToPoor(poorList, collected+free)

	// Only refund the unused portion actually reclaimed FROM a rich task
	// back to a donor -- unused free capacity was never anyone's to begin
	// with, so it should simply stay unallocated rather than being forced
	// onto whichever task happens to be richest. By convention, poor tasks
	// are considered to draw from collected before free (an accounting
	// convention -- distributeToPoor itself sees only one combined pool
	// and does not literally track which unit came from which source), so
	// what's left unrefunded is exactly what wasn't needed after collected
	// alone would have covered given.
	if refund := max(0, collected-given); refund > 0 {
		if donor := a.largestHolder(); donor != nil {
			donor.task.SetResourceShare(donor.task.ResourceShare() + refund)
			a.used += refund
		}
	}

	if a.cfg.DropAfterEpochs > 0 {
		for _, id := range append([]string(nil), a.order...) {
			if r := a.records[id]; r.poorStreak > a.cfg.DropAfterEpochs {
				dropped = append(dropped, r.task)
				a.RemoveTask(id)
			}
		}
	}
	return dropped
}

// collectFromRich pulls up to each rich task's reduction step (never taking
// it below MinResource) into a shared pool for poor tasks to draw from.
func (a *Allocator) collectFromRich(richList []taskClass) int {
	var pool int
	for _, c := range richList {
		share := c.rec.task.ResourceShare()
		give := min(c.rec.reductionStep, share-a.cfg.MinResource)
		if give <= 0 {
			continue
		}
		c.rec.task.SetResourceShare(share - give)
		a.used -= give
		pool += give
	}
	return pool
}

// distributeToPoor hands out up to pool to poor tasks in admission order,
// each up to its own addition step, and returns the total actually given
// out (<= pool -- less than pool when poor tasks collectively didn't want
// it all). It does not do anything with leftover itself; see Reallocate,
// which knows -- and this function does not -- how much of pool was
// reclaimed from a specific rich task versus genuinely unallocated
// capacity, which determines whether unused leftover has anywhere to go
// back to.
func (a *Allocator) distributeToPoor(poorList []taskClass, pool int) int {
	sort.Slice(poorList, func(i, j int) bool {
		return poorList[i].rec.joinOrder < poorList[j].rec.joinOrder
	})
	given := 0
	for _, c := range poorList {
		if pool <= 0 {
			break
		}
		give := min(c.rec.additionStep, pool)
		c.rec.task.SetResourceShare(c.rec.task.ResourceShare() + give)
		a.used += give
		pool -= give
		given += give
	}
	return given
}
