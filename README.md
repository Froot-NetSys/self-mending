# self-mending

The existing expandable hashing scheme remains the default. To use aligned row
widths, set `TumblingConfig.AlignedHashing = true` or construct a sketch with
`NewAlignedCountMinSketch` / `NewAlignedSelfMeasuringCountMinSketch`.

Aligned constructors require an exact `globalMin * 2^k` row width and return an
error for other widths. `NewAlignedCountMinSketch` calls that width `rowWidth`.
The aligned self-mending constructors retain the regular `col` argument: with
`numSubSketches` sub-sketches, each gets `col/numSubSketches` counters per row.
`ExpandOneRow` doubles the next row in a consistent order,
so a sketch can grow in smaller steps than doubling all rows at once. `CellCount`
reports its exact logical size. For window stats, `Cells` is exact and `Col` is
the rounded-up average width across rows. Aligned windows also reject an invalid
width returned by an adaptation policy.

## Prometheus integration and paper evaluation

[`integration/`](integration/) embeds these sketches in Prometheus as an
in-process sketch cache, and holds the paper's evaluation: the end-to-end
evaluation in Prometheus ([`integration/eval/paper-e2e`](integration/eval/paper-e2e/README.md))
and Figures 1 and 2 ([`integration/eval`](integration/eval/README.md)). It is a
separate Go module that builds against this checkout of the library.

## Window controllers

With aligned hashing, set one of these `TumblingConfig` options and leave `Adapt`
unset:

- `AlignedRelativeControl`: use the insertion-weighted average relative unseen
  error. Each probe is normalized by the stream length at that observation;
  this is not per-key relative error divided by the key's true frequency.
- `AlignedEWMAControl`: use the insertion-weighted EWMA unseen error, in count
  units, with smoothing factor 0.01.

`TargetError` must be finite and positive. Growth follows the measured-to-target
ratio up to `MaxCol`, without a per-window multiplier cap. Shrinkage starts below
80% of the target and selects supported row layouts with headroom. Both policies
allocate a fresh, empty sketch for the next window; they do not resize the active
window. The existing hashing and controller remain the defaults.

## Window adaptation experiments

The selected evaluation compares self-mending, SCREAM, and fixed CMS on
Zipf `2.0 -> 1.2 -> 2.0` and one MAWI 5-tuple segment. The two experiments are
opt-in; ordinary `go test` runs do not load packet traces or rerun them.

See [the reproduction instructions](docs/window-adaptation-experiments.md) for
parameters, data preparation, commands, and plotting. The two selected result
logs are included; raw packet data and generated figures are ignored.
