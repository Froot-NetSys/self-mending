# scream

A tumbling-window baseline adapted from **SCREAM** (SketCh REsource
Allocation for Measurement). Each time a series closes a window, it:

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
| Multi-sketch merge utility | `merge.go` | Optional utility; not used by the sizing feedback loop |

## Window loop

```go
// Create one controller for each series, not one shared controller.
policy := scream.NewWindowPolicy(scream.WindowPolicyConfig{
    MinWidth:     32,
    MaxWidth:     4096,
    AccuracyLow:  0.80,
    AccuracyHigh: 0.95,
    InitialStep:  32,
})

// When this series' current window closes:
precision := scream.EstimateHHPrecision(windowSketch, detectedHHKeys, threshold)
nextWidth := policy.NextWidth(windowSketch.Cols(), precision)
// Open this same series' next window with nextWidth columns.
```

An accuracy below `AccuracyLow` grows the next sketch, accuracy above
`AccuracyHigh` shrinks it, and the middle band holds it steady. Repeated
poor/rich windows increase the corresponding step; a direction reversal
reduces the step to damp oscillation. `MinWidth` and `MaxWidth` bound every
decision.

This baseline intentionally inherits SCREAM's HH-specific accuracy signal; it
is not a general CMS point-query error estimator.

## Tests

```bash
go test ./baselines/scream/...
```
