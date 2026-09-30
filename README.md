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
width returned by an adaptation policy; a controller for these steps can be added
later.
