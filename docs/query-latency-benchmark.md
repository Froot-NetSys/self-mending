# Multi-window query latency, phase by phase

What it costs to answer a query that spans several tumbling windows of
*different* widths, split into the individual phases the work is actually made
of.

## Enabling and disabling measurement from a caller

Phase timing is opt-in and query-scoped. Production calls such as `Merge`,
`EfficientMerge`, `MergeRange`, and `TopK` remain uninstrumented and do not read
the clock. An evaluation harness can select one of three modes:

| mode | result |
|---|---|
| `QueryLatencyDisabled` | no timing and no clock-read overhead |
| `QueryLatencyEndToEnd` | only `QueryLatency.Total` |
| `QueryLatencyPhases` | total plus applicable phase fields |

For direct merge evaluation:

```go
merged, latency, err := self_mending.EfficientMergeWithLatency(
    sketches,
    self_mending.QueryLatencyPhases,
)
```

For the public multi-window query path:

```go
result, latency, ok := index.MergeRangeWithLatency(
    seriesLabels, mint, maxt,
    self_mending.QueryLatencyEndToEnd, // switch to QueryLatencyPhases as needed
)
```

`TopKWithLatency` additionally populates `FinalComputation` in phase mode. That
phase covers the complete post-window query work outside merging: collecting
the per-window candidate union, scoring every candidate, and ranking the final
Top-K result. Merge phases remain separate and are not double-counted.
There is no process-global switch, so concurrent callers may independently
choose E2E or phase-level measurement without interfering with one another.

The direct merge timing APIs stop when they return ownership of the merged
sketch to the caller; their `Total` therefore cannot include the caller's later
`FreeCountSketch`. The total-merge benchmarks below intentionally include that
release because the benchmark owns and consumes the result. API totals and
benchmark totals consequently answer slightly different questions and should
not be compared as if their boundaries were identical.

This is the measurement side of the evaluation plan's **Section 2 / Figure 2:
Multi-Window Query Performance**. The plan asks for four numbers — total query
latency, virtual-expansion cost, counter-merging cost, and final
query-computation cost — and only the first of those is visible from outside
this package. `Merge` and `EfficientMerge` each do expansion and counter
accumulation inside one unexported call per input sketch, so the last three have
to be measured from inside `package self_mending`. That is what
[`query_phases_bench_test.go`](../query_phases_bench_test.go) does; this document
reports and interprets its output.

The end-to-end half of Figure 2 — the same mechanisms measured through the
public API, swept over window counts, key counts and width spreads, and written
out as the figure's CSV — lives in the sibling repository
(`self-mending-integration`, `eval/query` and `eval/cmd/figure2`). The two are
deliberately decoupled: nothing here feeds a CSV, and nothing there depends on
these benchmark names.

## The two mechanisms

| | what it does | where |
| --- | --- | --- |
| **Physical expansion** | `Clone` every input, `Expand` each clone narrower than the widest (materialising the wider counter array for real), then add equal-width sketches together | `Merge`, [`merge.go`](../merge.go) |
| **Virtual expansion** | never clone, never resize: add each input straight into a fresh widest-shaped accumulator through `virtualExpandedColumnSources`, an index remap from a wide destination column back to the narrow source column that would have been copied into it | `EfficientMerge`, [`efficient_merge.go`](../efficient_merge.go) |

Two things are worth knowing before reading the numbers:

- **Physical expansion is what production runs today.** `WindowedSeries.mergeRange`
  — the multi-window query path behind `MergeRange` — calls `Merge`.
  `EfficientMerge` is exported and tested but is not called anywhere outside
  tests. These benchmarks quantify what switching would buy; they deliberately
  do not switch anything.
- **"Uniform CMS merge" is not a third mechanism.** The evaluation plan lists it
  as a baseline, but there is no third merge function to go looking for: it is
  the *condition* where every window already has the same width, so `Merge`
  never calls `Expand` and `EfficientMerge`'s remap is the identity. Here it is
  the `uniform` (width spread = 0) column of every table below.

## Workload and method

Every measurement uses the same fixture shape (`query_phases_bench_test.go`):
`row = 4`, 2 sub-sketches, `global_min_col = 64`, narrowest window 512 columns
total, 4 000 Zipf-distributed (s = 1.1) inserts per window drawn from a
4 096-key domain, and 64 queried keys taken from the head of the Zipf
distribution — the heavy hitters a top-k query would actually ask about. Widths
spread linearly from 512 (narrowest) to 512 + *spread* (widest), so the
`widthdiff=512` condition merges windows ranging from 512 to 1024 columns.

```
go test -run='^$' -bench='QueryPhase' -cpu=1 -count=5
```

Numbers below are the **median of 5 runs**, in ns/op, from an actual run of that
command on:

```
goos: linux
goarch: amd64
pkg: github.com/froot-netsys/self-mending
cpu: Intel(R) Xeon(R) Gold 6142 CPU @ 2.60GHz
go version go1.25.6 linux/amd64
```

Two methodology choices that materially affect whether these numbers mean
anything:

- **`-cpu=1` is required, not cosmetic.** Every benchmark here is
  single-goroutine but allocation-heavy. At the host's default `GOMAXPROCS`
  (64) the parallel GC's own scheduling pushed run-to-run spread to 2x — enough
  to invert phases that differ by less. An early draft measured clone-only at
  the *same* ns/op for a uniform and a 1.5x-wider workload, and measured
  clone+`Expand` as *cheaper* than clone alone in the uniform condition where
  `Expand` is never called. Pinning `GOMAXPROCS=1` brought the same
  measurements inside ~3% and made both artefacts vanish. Every median below
  came from a run with spread under 3% except three: `PhysicalMergeTotal` at
  `windows=4/widthdiff=512` (13%), `PhysicalClone` at `windows=16/uniform`
  (8.5%), and `Accumulator` at `windows=16/widthdiff=512` (20%, on a 6 µs
  measurement).
- **Each phase includes releasing what it allocated, and no benchmark stops the
  timer inside its loop.** `b.StopTimer` calls `runtime.ReadMemStats`, which
  stops the world; bracketing a per-iteration teardown out of the timer that way
  cost more in jitter than the teardown itself. Counting the frees is also the
  more honest split, because `Merge` really does have to hand every clone's
  pages back to the pool — a cost virtual expansion never pays, having no
  clones — and charging it to the clone phase is exactly what makes the phases
  add back up to the totals.

## Total query latency

`Merge` / `EfficientMerge` over all windows, plus releasing the merged result.

| windows | width spread | physical (`Merge`) | virtual (`EfficientMerge`) | virtual speedup |
| ---: | ---: | ---: | ---: | ---: |
| 4 | 0 (uniform) | 62 811 | 28 820 | **2.18x** |
| 4 | 512 | 164 206 | 55 273 | **2.97x** |
| 16 | 0 (uniform) | 239 512 | 103 906 | **2.31x** |
| 16 | 512 | 714 913 | 203 231 | **3.52x** |

Virtual expansion wins everywhere, and wins *more* as the widths spread apart —
the wider the gap, the more counter array physical expansion has to
materialise. The result worth noticing is the uniform column: virtual expansion
is still 2.2–2.3x faster when there is nothing to expand at all, because the
clone is unconditional. Physical expansion's dominant cost is not expansion.

## Phase breakdown: physical expansion

`Accumulator` is the empty widest-shaped destination both mechanisms build and
free, measured separately so the phases reconcile against the total. `Expand`
is derived as `clone+Expand − clone`.

| windows | spread | accumulator | clone (+free) | clone+`Expand` | ⇒ `Expand` alone | same-size add | Σ phases | Σ / total |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | 0 | 3 746 | 41 042 | 40 931 | ~0 | 16 406 | 61 083 | 97.2% |
| 4 | 512 | 6 240 | 59 011 | 123 494 | 64 483 | 32 128 | 161 862 | 98.6% |
| 16 | 0 | 3 804 | 164 951 | 164 251 | ~0 | 65 645 | 233 700 | 97.6% |
| 16 | 512 | 6 218 | 240 770 | 551 871 | 311 101 | 127 598 | 685 687 | 95.9% |

The `Expand ~0` entries in the uniform rows are the self-check that the
subtraction means anything: `Merge` never calls `Expand` when every input is
already the target width, and the two benchmarks land within 0.4% of each other
there (the raw differences are −111 ns and −700 ns, i.e. noise with a sign).

Where physical expansion's time goes, at 16 windows and a 512-column spread:
`Expand` 44%, clone 34%, counter-merging 18%, accumulator 1%. In the uniform
condition the same split is clone 69%, counter-merging 27%. Both halves of the
"materialise it for real" strategy — copying the input, then copying it again
wider — dominate the arithmetic the merge actually exists to do.

## Phase breakdown: virtual expansion

`Combine` is `mergeCountMinSketches` over every input into a pre-built
accumulator: mapping plus the counter-add loop that consumes it. The add loop is
not benchmarked on its own because it is written inline inside
`mergeCountMinSketches`, and a copy of it living in a benchmark file would be
free to drift away from the code it claims to measure — so `apply` is derived as
`combine − mapping`.

| windows | spread | accumulator | mapping (virtual expansion) | combine | ⇒ apply (counter-merging) | Σ phases | Σ / total |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | 0 | 3 746 | 4 792 | 24 497 | 19 705 | 28 243 | 98.0% |
| 4 | 512 | 6 240 | 9 227 | 47 714 | 38 487 | 53 954 | 97.6% |
| 16 | 0 | 3 804 | 20 016 | 100 878 | 80 862 | 104 682 | 100.7% |
| 16 | 512 | 6 218 | 39 429 | 195 635 | 156 206 | 201 853 | 99.3% |

**The virtual-expansion cost is 17–19% of its merge's total** — against the 44%
`Expand` alone takes out of the physical merge in the matching
16-window/512-spread row, and against 0% in the uniform rows, where the mapping
is still built (as the identity) and still costs its 17–19%. Unlike `Expand`,
the mapping is independent of the row count. It builds one `targetCol`-long `[]int` per
sub-sketch (the 16–131 KB/op and 8–32 allocs/op these benchmarks report are
almost entirely those slices), where `Expand` has to allocate and touch
`row × targetCol` counters.

**Counter-merging is where virtual expansion gives something back.** Its add
loop costs a consistent **1.20–1.23x** the physical path's same-size add, in
every shape measured:

| windows | spread | virtual apply | physical same-size add | ratio |
| ---: | ---: | ---: | ---: | ---: |
| 4 | 0 | 19 705 | 16 406 | 1.20x |
| 4 | 512 | 38 487 | 32 128 | 1.20x |
| 16 | 0 | 80 862 | 65 645 | 1.23x |
| 16 | 512 | 156 206 | 127 598 | 1.22x |

Both loops write the same `row × targetCol` destination cells; the difference is
that the same-size add walks source and destination together with one index,
while the virtual loop indirects every source read through `srcForDst[dstCol]`.
That ~20% surcharge on the add is the price of skipping the clone and the
expand, and it is a bad trade only if the clone were free — which the totals
above say it very much is not.

## Final query-computation cost

Per key, once the merge (if any) exists.

| windows | spread | merged `EstimateString` | independent queries (sum of per-window estimates) | `RangeEstimate` |
| ---: | ---: | ---: | ---: | ---: |
| 4 | 0 | 189.2 | 774.2 | 549.3 |
| 4 | 512 | 190.1 | 817.2 | 601.0 |
| 16 | 0 | 190.8 | 3 057 | 1 994 |
| 16 | 512 | 191.1 | 3 356 | 2 250 |

- **Merged `EstimateString` is flat in the window count** (189–191 ns across a
  4x change in windows), by construction: the windows are gone, there is one
  sketch left. That flatness is the entire reason a merge is worth paying for
  when many keys are scored.
- **Independent queries** — the evaluation plan's baseline, literally
  `sum over w of sketches[w].EstimateString(key)` — costs ~191 ns per window per
  key, i.e. exactly one merged-style estimate per window. It has no setup cost
  at all, which is what makes it competitive for small key counts.
- **`RangeEstimate`** is not one of the plan's four baselines, and is included
  because it is the real competitor to a merge in the heavy-hitters regime. It
  sums each window's raw per-row cells and takes the min across rows once at the
  end, so it returns *exactly* the merged estimate (`min_r sum_w cell`) while
  paying only `O(windows × row)` per key — about 2/3 of the independent-query
  cost, since it skips a per-window min.

An accuracy note, since this document only measures speed: independent queries
compute `sum_w min_r cell` where a merge computes `min_r sum_w cell`. A sum of
minima never exceeds the minimum of the sums, so the independent-query estimate
is actually the *tighter* of the two, and both are upper bounds on the truth.
What independent queries give up is amortisation, not accuracy.

## Where the break-even sits

`window_merge.go`'s `topK` already chooses between merging and `RangeEstimate`,
using `rangeEstimateBreakEven(maxCol) = maxCol/4` keys. Solving
`merge_total + k × 191 = k × per_key_alternative` against the medians above:

| windows | spread | widest col | heuristic (`maxCol/4`) | measured, vs `RangeEstimate`, physical merge | ... virtual merge | measured, vs independent queries, physical | ... virtual |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 4 | 0 | 512 | 128 | 174 | 80 | 107 | 49 |
| 4 | 512 | 1024 | 256 | 400 | 135 | 262 | 88 |
| 16 | 0 | 512 | 128 | 133 | 58 | 84 | 36 |
| 16 | 512 | 1024 | 256 | 347 | 99 | 226 | 64 |

For the merge production actually uses, the `maxCol/4` heuristic holds up: it
lands between 0.6x and 1.0x of the measured crossover, i.e. it switches to
merging somewhat *earlier* than strictly optimal (0.64x–0.96x of the measured
crossover), which is the safe direction — the merged sketch is reusable, so the
crossover only moves in its favour with every extra key. Its doc's own claim
that break-even sits near `0.4 × col` describes these measurements well too:
133–400 keys against widths of 512 and 1024, i.e. 0.26–0.39 × col.

If `EfficientMerge` were ever wired into `mergeRange`, the same heuristic would
become **1.6–2.6x too conservative**: virtual expansion pulls the crossover down
to 58–135 keys, so the current threshold would keep scoring keys one window at a
time well past the point where merging had become cheaper.

## Caveats

- One host, one CPU, `GOMAXPROCS=1`, one fixture shape. The *ratios* between
  phases are the durable result here; the absolute ns/op are not portable.
- The width spread is always linear from narrowest to widest, and always
  monotonic across windows. Neither merge mechanism is order-sensitive (`Merge`
  sorts by width; `EfficientMerge` sizes its accumulator from the widest), so
  this only controls the spread, not the distribution's shape.
- The queried keys are always heavy hitters. Cold keys cost the same to
  *estimate* (the work is width-independent and value-independent), so this
  affects the accuracy story rather than the latency story — but the break-even
  table above assumes a key set that a real top-k query would produce.
- `Expand` is measured by subtraction, and `apply` is measured by subtraction.
  Both subtractions are validated by the Σ/total columns reconciling within
  ~4%, and `Expand` additionally by the uniform-condition self-check.
