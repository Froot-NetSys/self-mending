# scream

A baseline implementation of **SCREAM** (SketCh REsource Allocation for
Measurement), for comparison against `self-mending`'s own tumbling-window
`AdaptPolicy` in the "adjusting sketch size" evaluation category: SCREAM
sizes a task from **cross-task, accuracy-estimate-driven reallocation of a
shared memory budget**, where self-mending sizes a series' *next* window
directly from *that series'* own just-closed window's self-measured error.

> Masoud Moshref, Minlan Yu, Ramesh Govindan, Amin Vahdat.
> **SCREAM: Sketch Resource Allocation for Software-defined Measurement.**
> CoNEXT 2015. <http://minlanyu.seas.harvard.edu/writeup/conext15.pdf>
>
> Reference implementation (not used as source code, consulted for the
> resource-allocator's mechanics — see below):
> <https://github.com/USC-NSL/SCREAM>

See [`doc.go`](doc.go) for the full accounting of what's implemented and
where each piece traces back to in the paper. Summary:

| Piece | File | Paper ref | Fidelity |
|---|---|---|---|
| Count-Min Sketch | `cms.go` | §2 | Standard, fixed-size CMS — not self-mending's own expandable one |
| Heavy-hitter accuracy estimator | `accuracy.go` | §5, Eq. 2–4 | Implements the per-row bound (Eq. 4); the further per-detected-set refinement (Eq. 5) is not implemented |
| Dynamic resource allocator | `allocator.go` | §3 | A from-scratch, documented re-derivation of DREAM's rich/poor/middle MIMD-step allocator — not a port of the reference's nine interchangeable step/distributor policies |
| Multi-switch merge | `merge.go` | §3/§4, Fig. 4 | Simplified to a sum of independent per-switch estimates; the paper's tighter row-level formula could not be reliably reconstructed from the figure and was backed out — see `merge.go`'s doc |

Not implemented: Hierarchical Heavy Hitter and Super Source/Destination task
types (§4) — this evaluation only needs the base HH task type and the
allocator, since those are what "adjusting sketch size" actually compares.

## Usage sketch

```go
cfg := scream.AllocatorConfig{
    Capacity:        4096, // total CMS columns shared across all tasks
    MinResource:     32,
    LowThreshold:    0.8,  // paper's own example accuracy bound
    HighThreshold:   0.95,
    DropAfterEpochs: 10,
}
alloc := scream.NewAllocator(cfg)

task := newHHTask("hh-1", threshold, ...) // implements scream.Task
if !alloc.AddTask(task) {
    // rejected: no headroom
}

// each measurement epoch:
task.observe(samples)        // insert samples into task's own CountMinSketch
dropped := alloc.Reallocate() // may resize task.share via SetResourceShare
```

A caller's own `Task` implementation is responsible for actually resizing
its `*scream.CountMinSketch` when `SetResourceShare` changes its share
(building a fresh sketch at the new width — SCREAM does not expand sketches
in place, see `doc.go`), and for computing `Accuracy()` from its own
detected set via `scream.EstimatePrecisionPerRow` + `scream.TaskPrecision`.

## Running the tests

```bash
go test ./baselines/scream/...
```
