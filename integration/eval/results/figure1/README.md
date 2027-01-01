# Figure 1 results

Generated with the defaults of `eval/cmd/figure1`, followed by
`python3 eval/results/figure1/plot.py`. Raw rows cover every eligible aligned
rolling endpoint rather than only ranges beginning at trace origin.

The full run is intentionally heavy: it performs about 400 million baseline
insertions (`16M trace points * 5 policies * 5 width caps`) before query
scoring. This run took about 18 minutes. `-points-per-window` can be lowered
for smoke tests; published artifacts use 1,000,000.

## Synthetic input

- One series (`s0`) drawing from a 100,000-key universe (`0` through `99999`). The
  universe is much larger than every tested CMS width, so collisions remain a
  real part of the experiment rather than disappearing at the wider points.
- Every 2-second tumbling window contains exactly 1,000,000 real unit-weight
  observations, for 16,000,000 observations across 16 windows. They are
  generated and inserted individually,
  not represented by a weighted-update shortcut.
- Values follow one stationary Zipf distribution with skew 1.25.
- Random seed: 1. Tumbling window: 2 seconds. Query ranges: 1, 4, and 16
  consecutive windows. CMS rows: 5. Shared per-window width caps (and first
  window widths): 14, 28, 56, 110, 218.
- Generic top-k uses k=5. Fixed-threshold HH uses theta=10. The
  Self-MeNDing-family per-window heap capacity is 128. The shared HH precision
objective for the Self-MeNDing versus SCREAM comparison is 0.90.

An input update is therefore conceptually `(series_id, timestamp, value, 1)`.
This is a count-frequency workload, not a packet-byte workload; MAWI supplies
the later `src_ip -> network bytes` evaluation.

The width caps come from the classic CMS relation
`width = ceil(e / epsilon)` for target errors 20%, 10%, 5%, 2.5%, and 1.25%,
rounded up to an even width where Self-MeNDing requires it:

| relative-error target | width cap |
|---:|---:|
| 20% | 14 |
| 10% | 28 |
| 5% | 56 |
| 2.5% | 110 |
| 1.25% | 218 |

The 5% configuration is therefore `rows=5, width_cap=56`. At each sweep point,
every policy's first window starts with the same CMS shape: 5 rows by that
width. Fixed-sized and IMC21 retain it. Self-MeNDing and true-error may shrink
later windows according to the shared relative-error target, but never exceed
the cap. SCREAM may likewise shrink according to its native precision signal,
but never exceeds the same cap. Auxiliary heap/registry memory is intentionally
not forced to match and is reported separately.

For Self-MeNDing, `width` is the total across its two sub-sketches. At the 5%
equal-memory point each sub-sketch has 28 columns and therefore has a looser
per-sub-sketch classic bound (about 9.7%). Giving each sub-sketch a 5% bound
would require total width 110 and twice the counter memory of a classic
56-column CMS, so the main comparison deliberately holds total CMS memory
equal instead.

## HH candidate discovery

The systems share the same stream, threshold, windows, and ground truth, but
do not share a candidate set. Self-MeNDing, fixed-sized, true-error, and IMC21 use the
per-window bounded `TopKHeap` maintained on their own insertion path. SCREAM
uses its own threshold-crossing candidate registry required by Equation 5.
For a multi-window query, each system unions its own window candidates and
ranks or filters them using its own merged CMS estimates. Candidate entries
are reported separately from CMS counters because their byte cost depends on
the implementation and Go runtime.

## Files and how to read each figure

| File | Explanation and better direction |
|---|---|
| `figure1.csv` | Raw output: policy, task, width cap, both targets, series, query size, rolling endpoint, accuracy, CMS counter memory, and candidate entries. |
| `fig1a_freq_error.png` | Every rolling endpoint's generic point-query mean absolute error versus that query's total CMS counter memory in KiB on a log-memory axis. No endpoint aggregation. IMC21 is included; SCREAM is excluded because it has no generic point-query-error estimator. |
| `fig1b_topk_error.png` | Every rolling endpoint's mean frequency error on the true top-k keys versus that query's total CMS counter memory on a log-memory axis. No endpoint aggregation. This includes SCREAM. |
| `fig1c_topk_precision_recall.png` | Every rolling endpoint's top-k precision (filled marker) and recall (hollow marker) versus that query's total CMS counter memory on a log-memory axis, including SCREAM. |
| `fig1d_scream_vs_self_mending_hh_precision.png` | Direct Self-MeNDing versus SCREAM fixed-threshold HH precision against the shared 0.90 objective. Each uses its own candidates and native sizing signal. Left is less CMS memory; up is higher precision. Up-left is better. |
| `fig1e_scream_vs_self_mending_hh_recall.png` | The corresponding HH recall comparison, kept separate from precision. Left is less CMS memory; up is higher recall. Up-left is better. |
| `fig1f_hh_precision.png` | Supplementary all-policy HH precision, adding fixed-sized and true-error. Left is less memory; up is better. |
| `fig1g_hh_recall.png` | Supplementary all-policy HH recall. Left is less memory; up is better. |
| `fig1h_hh_candidate_entries.png` | Peak candidate/heap entries versus peak CMS counter memory in KiB. Left means less CMS counter memory and down means fewer candidate entries; down-left is cheaper. This is a resource plot, not an accuracy plot. |
| `fig1i_freq_error_over_time.png` | At the central 5% target / width-cap 56 configuration, general point-query mean absolute error for each 2-second period versus tumbling-window end index. Down is better. The dotted target is `0.05 * period total count`. |
| `fig1j_freq_relative_error_over_time.png` | The same point-query error divided by the period total count. Down is better; the dotted horizontal line is the shared 5% relative-error target. |
| `fig1k_topk_error_over_time.png` | Mean absolute error on the true top-k keys versus tumbling-window end index, including SCREAM. Down is better. SCREAM points are period-end batch results. |
| `fig1l_topk_relative_error_over_time.png` | Top-k mean absolute error divided by period total count, including SCREAM. Down is better; the dotted target is 5%. |
| `figure1_tables.md` | Exact generic top-k results at the terminal endpoint for each policy/budget/query size; no endpoint reduction. |

Every memory x-axis is in KiB, calculated as logical counter cells × 8 bytes
per `float64` counter / 1024. Each plotted point uses the exact total memory of
the queried series' most recent 1/4/16 windows at that endpoint; neither memory
nor accuracy is mean/median-reduced across endpoints. Lines connect consecutive
endpoints only within the same policy/budget run; they never connect different
budgets. The CSV retains exact
cells and the whole-run total live-memory peak as `peak_memory` for diagnostics. Candidate
entries are deliberately kept on a separate axis;
silently adding entries to counters or assigning an invented fixed byte cost
would make the comparison misleading.

`self-mending`, `true-error`, and SCREAM adapt the next window, so achieved
memory need not be monotonic in nominal budget. `fixed-sized` and IMC21 assign
the same width to every window within one run; their lines are obtained by
sweeping that fixed width.

`imc21` uses the same fixed-size CMS resource shape as `fixed-sized`, but adds
the paper's posterior batch estimate. CSV columns `estimated_error_bound`,
`actual_error_bound`, and `error_bound_coverage` make the estimate directly
checkable at the reported `imc21_delta`. For multi-window queries, corresponding
counters are summed first and Algorithm 1 is applied once to the merged row.

SCREAM rows store `NaN` in `freq_error`: this explicitly means “not measured,”
not zero error. SCREAM is evaluated for top-k frequency error and top-k
precision/recall because heavy-hitter discovery is its supported task. It is
excluded only from Figure 1a's general point-query-frequency metric. The
fixed-threshold HH figures remain as a complementary threshold-based view.

The 0.90 HH precision value is an objective, not an assertion that every
width cap can attain it. With one million updates, a threshold of 10, and caps
derived from the general relative-error sweep, this run remains below 0.90;
Figure 1d intentionally shows that gap. SCREAM therefore stays at its cap when
its Equation 5 signal requests more memory, while Self-MeNDing is still capped
at the identical width.

## Time-domain error definitions

Figures 1i--1l select the `rows=5, width cap=56` run paired with the 5%
relative-error target and use one-window queries. X is the tumbling-window end
index (1 through 16), not wall-clock seconds. Each Y value is the exact metric
for the single series at that endpoint; the terminal window is included.
Absolute error is in counts. Relative error is
`mean absolute per-key error / exact total update count in that period`, so
the classic per-query additive-error target can be shown as 5%.

The Self-MeNDing and true-error controllers normalize their respective native
per-key error signal by the completed window's sample count and compare it with
the same 5% target. For an absolute-error plot the corresponding target is
`0.05 * period total count`; for a relative-error plot it is 0.05. Fixed-sized
and IMC21 are reference points at the shared width cap rather than adaptive
controllers.

SCREAM appears in the top-k time plots but not the general point-query plots.
Its Equation 5 estimate is batch/period-end: after a period closes, SCREAM
uses that period's sketch and detected HH set to estimate accuracy, then uses
the result only to size the next period. The plotted SCREAM observation at
window W is consequently the error measured when W ends, not a continuous
insertion-time error estimate. In the HH comparison, the 0.90 line is the
shared achieved-precision objective: SCREAM directly controls on its native
Equation 5 estimate, while Self-MeNDing retains its native self-measured error
signal and is evaluated against that same objective.
