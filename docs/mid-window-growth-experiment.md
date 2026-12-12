# Midpoint adjustment on MAWI

The [test-only replay](../mid_window_adjustment_mawi_test.go) compares one [midpoint rule](../mid_window_adjustment_policy_test.go) with the paper's rollover-only controller. Both use the same four aligned sub-sketches, five rows, seeds, starting layout, and target of `0.0005`. Each trace starts from the same initial size. The controller has no memory budget or access to exact frequencies.

## Measurement and resizing

Both modes use the original [scaled relative unseen error](../self_mending_cms.go). Each insertion probes the next sub-sketch at the same hashed positions. The unseen estimate is divided by the number of inserts so far in the window. Each sub-sketch's mean relative error is weighted by its share of inserts in the interval being measured.

1. After 12,500 inserts, save the relative error sum, probe count, and insertion count per sub-sketch.
2. After 25,000 inserts, compare the first-half reading with the recent reading for inserts 12,501–25,000. This is the only opportunity to resize within the window.
   - **Grow** if the first half exceeds the target and the recent reading exceeds 1.2 times the first-half reading. Request `max(1.2, first half / target)` times the current counters. Use the paper's aligned rounding and limit. Hold if the limit prevents 20% growth.
   - **Shrink** if both readings are below `0.0004`. Give the larger reading to the [paper controller](../tumbling_window.go). Within the reduction it allows, take the smallest step down that releases counter pages. Hold if no such step exists.
   - **Hold** otherwise. All four sub-sketches stay at the same aligned step. Growth copies counters in place. Shrink folds each group of aligned counters by taking its maximum.
3. After 50,000 inserts, the paper controller sizes the next window. It uses the second half if the midpoint resized, or the full window otherwise. Differences from a saved checkpoint give the interval totals without clearing the sketch's measurements.

## Results

Each row covers 222 windows. Paired values show **rollover only → midpoint**. The strict score uses `0.0005`. The paper's 5% allowance uses `0.000525`. Both score the window mean of the actual arrival overcount divided by the insertion number.

| MAWI capture | Strict passes | Passes with allowance | Mean live KiB | Peak live KiB | Midpoint grows / shrinks | Median ns/insert |
|---|---:|---:|---:|---:|---:|---:|
| 2020-01-01 (Section 5.2.2) | 184 → 183 | 192 → 189 | 21.820 → 21.703 | 40 → 48 | 4 / 38 | 104.76 → 104.80 |
| 2019-04-01 | 189 → 192 | 198 → 201 | 16.667 → 16.486 | 56 → 56 | 2 / 23 | 110.19 → 110.47 |
| 2021-07-01 | 206 → 206 | 215 → 215 | 23.045 → 23.009 | 40 → 40 | 0 / 14 | 111.08 → 112.32 |
| 2023-10-01 | 201 → 201 | 212 → 213 | 22.613 → 22.523 | 40 → 40 | 1 / 15 | 110.66 → 110.66 |

January 2020 was used during development. On the three additional traces, the midpoint rule passed 629 of 666 windows with the allowance, versus 625 for rollover alone. Mean live memory fell from 20.775 to 20.673 KiB. On January 2020, the rule lost three passes and increased peak memory.

Memory counts live counter pages, weighted by inserts at each size for the mean. It excludes metadata, idle pooled pages, and scoring data. Timings are machine-specific medians over seven paired passes that alternate order. They include insertion, measurement, midpoint resizing, and the rollover decision. Input preparation, exact scoring, and window creation and disposal run outside the timed interval.

## Reproduce

Use the [MAWI input preparation instructions](window-adaptation-experiments.md#prepare-the-mawi-input) for each 14:00 samplepoint-F capture. Select extracted 5-tuple keys in the zero-based interval `[14,500,000, 25,600,000)` in trace order.

From the repository root, run the following in PowerShell. Omit `HH_PRECISION_TRACE_KEYS` to use the default Section 5.2.2 file, or set it to any selected interval.

```powershell
$env:RUN_MAWI_MID_WINDOW_ADJUSTMENT = '1'
$env:HH_PRECISION_TRACE_KEYS = 'tmp/mawi-search/mawi-20200101-centered11p1m-keys.txt'
go test . -run '^TestMawiMidWindowAdjustment$' -v -count=1 -cpu=1 -timeout 0
Remove-Item Env:RUN_MAWI_MID_WINDOW_ADJUSTMENT, Env:HH_PRECISION_TRACE_KEYS
```

The other local inputs follow `tmp/mawi-multitrace/mawi-YYYYMMDD-11p1m.keys.txt`. Per-window output includes the opening, final, and next aligned steps, the rollover measurement and sample count, and the resize position. The summary also reports logical counter counts, top-20 key scores, and 95th-percentile resize pauses.
