# scream

A single-switch heavy-hitter tumbling-window baseline adapted from **SCREAM**
(SketCh REsource Allocation for Measurement). Each series owns an independent
`WindowedSeries`. Each time one closes a window, it:

1. estimates heavy-hitter precision with SCREAM §5, Equation 5; and
2. uses that series' own stateful `WindowPolicy` to choose its next sketch
   width.

Every series must own a separate policy instance. This experiment does not
reproduce SCREAM's network-wide shared-capacity allocator: series do not
exchange memory, reject each other, or cause each other to be dropped.

> Masoud Moshref, Minlan Yu, Ramesh Govindan, Amin Vahdat.
> **SCREAM: Sketch Resource Allocation for Software-defined Measurement.**
> CoNEXT 2015. <https://dl.acm.org/doi/10.1145/2716281.2836099>

## Components

| Piece | File | Role |
|---|---|---|
| Count-Min Sketch | `cms.go` | Fixed-width, per-window CMS with per-row access |
| HH accuracy estimator | `accuracy.go` | SCREAM §5, Equation 5, including detected-HH collision removal |
| Per-series sizing policy | `policy.go` | Chooses the next tumbling-window width from the closed window's precision |
| Tumbling-window loop | `tumbling_window.go` | Owns a separate CMS, candidate set, and policy for every series |
| Multi-sketch merge utility | `merge.go` | Optional utility; not used by the sizing feedback loop |

## Window loop

```go
manager, err := scream.NewTumblingWindowManager(scream.TumblingConfig{
    WindowSize:   60_000,
    Rows:         3,
    Seed:         1,
    InitialWidth: 256,
    MinWidth:     32,
    MaxWidth:     4096,
    InitialStep:  32,
    HHThreshold:  100,
    AccuracyLow:  0.80,
    AccuracyHigh: 0.95,
    Retain:       4,
})
if err != nil { /* handle configuration error */ }

// Each distinct series ID automatically receives its own WindowPolicy.
_ = manager.Insert("series-a", timestamp, value)
_ = manager.Insert("series-b", timestamp, value)
```

An accuracy below `AccuracyLow` grows the next sketch, accuracy above
`AccuracyHigh` shrinks it, and the middle band holds it steady. Repeated
poor/rich windows increase the corresponding step; a direction reversal
reduces the step to damp oscillation. `MinWidth` and `MaxWidth` bound every
decision.

SCREAM's Equation 5 needs the complete detected-heavy-hitter set. Since a CMS
cannot enumerate keys, each baseline window follows the authors' implementation:
after each update, it adds that key to a candidate set if its estimate exceeds
`HHThreshold`. Non-negative updates ensure every true HH crosses the threshold
on one of its own updates. The set is auxiliary memory, so an evaluation must
account for it separately from CMS counters. This baseline does not claim to
estimate generic point-query error.

This baseline intentionally inherits SCREAM's HH-specific accuracy signal; it
is not a general CMS point-query error estimator.

## Tests

```bash
go test ./baselines/scream/...
```
