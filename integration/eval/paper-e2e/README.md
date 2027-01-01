# End-to-end paper figures: CMS-MeND in Prometheus

This directory holds the end-to-end evaluation of the self-mending CMS
(CMS-MeND) inside patched Prometheus: the paper figures, the processed data
they are drawn from, the scripts that redraw them, the LaTeX section, and the
commands that regenerate the data from the traces.

The query is the threshold heavy-hitter pattern P6 (see `../README.md`,
"End-to-end"):

```promql
sum by (G) (sum_over_time(m[W])) > θ_W        # θ_W = θ_1m × W / 1 min
```

It is issued with W ∈ {1, 5, 10, 30} min at every 1-minute window boundary.
θ_1m is set so that a 1-minute window holds 100 heavy hitters on average.

## What is here

```
paper-e2e/
├── README.md
├── requirements.txt            Python packages (plotting only)
├── latex/e2e.tex               the paper section (figures: ../figures/new-fine-controller/T3/)
├── figures/
│   └── new-fine-controller/T1..T5/  e2e_{overtime,tradeoff,latency,ingest}.{pdf,png}   <- the paper's set
│                               (T3 also e2e_error_vs_windows)
├── results/
│   ├── controller-compare-fine.md  old vs new controller on the 2^(1/8) grid, T = 1-5% (the paper's ablation)
│   ├── oracle.md               per-window oracle reference next to the CMS-MeND picks
│   ├── controller-ablation.md  each controller mechanism removed in turn, T = 1-5%
│   └── choice-{new-fine,old-fine}-{ds}.md  median-of-5 selection with every candidate's per-repeat results
├── data/                       processed inputs (per-window / per-query aggregates only)
│   ├── fixed/{ds}.csv.gz             fixed CMS calibration rows, one per (width, 1-min window)
│   ├── replays/{ctrl}/{ds}/rep-{1..5}.csv.gz   CMS-MeND replay rows of every config, 5 repeats
│   │                                 (abl-*, pol-*: the ablation variants)
│   ├── tradeoff/{fixed,new-fine}/{ds}.csv.gz  range rows (W = 1/5/10/30 min) for the tradeoff figure
│   ├── ranges/fixed/{ds}.csv.gz      range rows of the selected fixed widths, for e2e_error_vs_windows
│   └── live/new-fine/{ds}/T{1..5}.csv.gz, T{n}-summary.csv   live query rows and per-arm aggregates
│                                     (live/old-fine/step/T1*: the old controller's S1 T1 pick only)
└── scripts/
    ├── make_all.sh             redraw every figure and table from data/
    ├── plot_e2e.py             the four figures for one controller and one T
    ├── select_median.py        the median-of-5 selection tables
    ├── compare.py              old vs new controller table
    ├── live_summary.py         live runs' e2e.csv -> summary.md
    ├── oracle.py               the per-window oracle table
    ├── controller_ablation.py  the controller ablation table
    ├── common.py               data loading, the selection rule, plot style
    └── extract.py              raw e2e / e2e-calibrate outputs -> data/
```

`ds` is `src` (DITL, heavy senders), `tw49` (Twitter cache trace, cluster
49), `step` (synthetic S1) or `ramp` (synthetic S2). `ctrl` is a data key: a
controller and the threshold grid of its replays. `new-fine` and `old-fine` search
the threshold τ in steps of 2^(1/8) (about 9%); they are the paper's. The controllers are:

| name | run spec | meaning |
|---|---|---|
| new (paper) | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5` | EWMA of the unseen error. Shrink only after 6 windows below the shrink band. Grow at most 2× per window, except when a window's error is above 4× the target error: then grow in one window to the first width with at least sqrt(error / target error) × the current counters, ignoring the 2× cap. |
| old | `aligned_ewma:hold=6:grow=2` | the same without the jump |

Each is run with a width floor of 0 or 1024 columns (`:min=1024`). The jump uses
the sketch-cache options `topk.controller_jump`,
`topk.controller_jump_exp` and `topk.controller_jump_factor`. With the options
off, every controller decision is unchanged.

## Redrawing the figures from the committed data

Prerequisites: Python 3.10 with the packages in `requirements.txt`.

```sh
cd eval/paper-e2e
python3 -m venv .venv && .venv/bin/pip install -r requirements.txt
scripts/make_all.sh .venv/bin/python
```

This rewrites `figures/{new-fine,new,old}-controller/T{1..5}/` and
`results/*.md`. It takes about 6 minutes. A single set:

```sh
.venv/bin/python scripts/plot_e2e.py --t 3                             # -> figures/new-fine-controller/T3/ (the paper's)
.venv/bin/python scripts/plot_e2e.py --ctrl old --t 2 --figs overtime  # one figure
```

`plot_e2e.py` prints the selection behind each over-time panel: the
worst-case and first-part CMS widths, and the CMS-MeND pick with its five
over-T counts.

| figure | content | source |
|---|---|---|
| `e2e_overtime` | true-key mean relative error and memory per 1-min window over time, W = 1 min, with T dashed. DITL is smoothed with a centered 3-window mean, Twitter with a 30-window mean; the synthetic traces are not smoothed. | `fixed/`, `replays/` (the repeat whose over-T count is the median) |
| `e2e_tradeoff` | p95 over windows of the true-key mean relative error vs memory per window, W = 1 and 30 min (rows) per dataset (columns); fixed widths and CMS-MeND floor 0 over its threshold grid (repeat 1) | `tradeoff/` |
| `e2e_latency` | live query latency, p50 bars and p99 whiskers | `live/*/T{n}.csv.gz` |
| `e2e_ingest` | live preload ingest rate on the real traces, ratio to the worst-case CMS (not in the paper: e2e.tex reports the numbers in the text) | `live/*/T{n}.csv.gz`, no-sketch rate from `T{n}-summary.csv` |
| `e2e_error_vs_windows` | (not in the paper: e2e.tex reports its numbers in the tradeoff paragraph) true-key mean relative error vs the number of 1-min windows a query merges (W = 1/5/10/30 min), median and p95 over query times; T3 only (every pick there has floor 0) | `ranges/fixed/` (worst-case and first-part widths), `tradeoff/new-fine/` (the pick, repeat 1) |

## Selection rule

The error of a window is the mean relative error of the true heavy hitters,
measured against an exact oracle. A run meets a relative target T if at most
floor(5% × counted windows) of the 1-minute windows are above T. Windows
without a true heavy hitter and, on DITL, the first window after each splice are
not counted. The budget is 2 of 56 (DITL), 34 of 687 (Twitter) and 5 of 119
(synthetic).

- **CMS (oracle)**, earlier "CMS (Oracle-sized)", "Oracle-sized CMS", "CMS, worst case" and "CMS (best)" (`cms_safe`): the smallest fixed width from which every
  wider width meets T over the whole trace.
- **CMS (initial)**, earlier "CMS, sized at start" (`cms_start`): the narrowest width that
  meets T on the first 10% of the trace's 1-minute windows, rounded up
  (`START_FRAC` in `scripts/common.py`): 6 windows on DITL, 84 on Twitter and
  12 on S1 and S2. Earlier versions used the first capture (DITL), the first
  hour (Twitter) and the first 15 minutes (synthetic); the 10% rule changes
  the width only for DITL T1–T3 and Twitter T1 and T5, whose
  `cms_start_thr` live arms were rerun at the new widths.
- **CMS-MeND**: every config (threshold τ × floor; τ on the 2^(1/8) grid of step 2 for the paper) is replayed 5 times.
  - A config passes if its **median** over-T count over the 5 repeats is
    within the budget.
  - Its cost is the median of the repeats' mean bytes per window.
  - The cheapest passing config is picked; passing configs within 0.1% of its
    cost count as equal, and among them the lowest median, then maximum,
    over-T count wins. One manual pick,
    Twitter T1 on the 2^(1/8) grid, is listed in `common.OVERRIDE`.

  Fixed CMS is deterministic. The self-mending widths vary from run to run
  with the insertion order of the concurrent writers.

## Results on the 2^(1/8) grid (the paper's numbers)

Controller `new-fine`: the paper controller, thresholds searched in steps of
2^(1/8). Every ratio is relative to the worst-case CMS of the same T. The
replay columns: median of the repeats' mean bytes per window (mem), median
widest window (peak), over-T count of each repeat; the live budget is
2 of 58 (DITL), 34 of 686 (Twitter) and 5 of 118 (synthetic). Per-window
oracle: `results/oracle.md` (every window at the narrowest fixed width that
meets T in it, the 5% budget spent on the costliest windows).

| cell (budget) | pick | replay mem | replay peak | replay over-T per repeat | per-window oracle | live mem | live over-T (1-min queries; budget) |
|---|---|---|---|---|---|---|---|
| src T1 (2/56) | `f1024@336400` | 0.74x | 1.12x | 2, 2, 3, 2, 2 | 0.56x | 0.69x | 4/58 (2) |
| src T2 (2/56) | `@565700` | 0.82x | 1.20x | 0, 0, 0, 1, 0 | 0.53x | 0.78x | 2/58 (2) |
| src T3 (2/56) | `@951400` | 0.76x | 1.16x | 1, 1, 1, 1, 1 | 0.52x | 0.76x | 3/58 (2) |
| src T4 (2/56) | `@1.234e+06` | 0.76x | 1.19x | 1, 1, 1, 1, 1 | 0.54x | 0.82x | 4/58 (2) |
| src T5 (2/56) | `@1.467e+06` | 0.82x | 1.32x | 1, 0, 1, 0, 0 | 0.53x | 0.84x | 3/58 (2) |
| tw49 T1 (34/687) | `@8724` ‡ | 0.80x | 1.93x | 31, 33, 35, 38, 33 | 0.38x | 0.80x | 34/686 (34) |
| tw49 T2 (34/687) | `@22630` | 0.72x | 1.60x | 24, 34, 37, 35, 32 | 0.39x | 0.73x | 40/686 (34) |
| tw49 T3 (34/687) | `@34900` | 0.70x | 1.69x | 27, 34, 32, 36, 27 | 0.40x | 0.69x | 26/686 (34) |
| tw49 T4 (34/687) | `@49350` | 0.68x | 1.49x | 30, 37, 29, 33, 40 | 0.40x | 0.68x | 32/686 (34) |
| tw49 T5 (34/687) | `@58690` | 0.70x | 1.45x | 19, 20, 21, 22, 22 | 0.41x | 0.70x | 23/686 (34) |
| step T1 (5/119) | `@1468` | 0.44x | 1.73x | 5, 9, 5, 5, 9 | 0.22x | 0.44x | 5/118 (5) |
| step T2 (5/119) | `f1024@5872` | 0.25x | 0.95x | 3, 3, 3, 3, 3 | 0.21x | 0.25x | 3/118 (5) |
| step T3 (5/119) | `@7615` | 0.30x | 1.12x | 5, 5, 6, 6, 5 | 0.22x | 0.30x | 5/118 (5) |
| step T4 (5/119) | `f1024@11740` | 0.25x | 0.91x | 3, 3, 3, 3, 3 | 0.22x | 0.26x | 3/118 (5) |
| step T5 (5/119) | `@12810` | 0.30x | 0.97x | 4, 4, 4, 4, 4 | 0.23x | 0.31x | 4/118 (5) |
| ramp T1 (5/119) | `@1601` | 0.41x | 1.56x | 4, 5, 5, 4, 5 | 0.25x | 0.26x | 4/118 (5) |
| ramp T2 (5/119) | `f1024@4152` | 0.36x | 1.25x | 2, 2, 2, 2, 2 | 0.27x | 0.23x | 1/118 (5) |
| ramp T3 (5/119) | `@6404` | 0.35x | 1.41x | 1, 1, 1, 2, 1 | 0.27x | 0.23x | 1/118 (5) |
| ramp T4 (5/119) | `@9056` | 0.33x | 1.16x | 2, 2, 2, 3, 3 | 0.27x | 0.22x | 2/118 (5) |
| ramp T5 (5/119) | `f1024@11740` | 0.34x | 1.25x | 5, 4, 4, 4, 5 | 0.29x | 0.23x | 5/118 (5) |

‡ manual pick, stated in the paper text: one grid step below the rule's 9514, which exceeded the live budget twice (41 and 40 of 686).

- **The picks sit closer to the budget.** The median over-T equals the
  budget in 4 cells (DITL T1, S1 T1 and T3, S2 T1), and single repeats exceed
  it (e.g. S1 T1: 5, 9, 5, 5, 9 of 5).
- **Tie-break.** Passing configs within 0.1% of the cheapest cost count as
  equal; the lowest median, then maximum, over-T count wins. It moves S1 T2
  from floor 0 to floor 1024 at the same threshold 5872 (0.25×; over-T
  8, 5, 5, 6, 4 → 3, 3, 3, 3, 3), and in the old-controller ablation DITL T1
  and S2 T4 to floor 1024 (same memory).
- **Live over-T above the live budget.** On DITL the extra queries over T are
  the first windows after a splice (minutes 16 and 31), which the replay rule
  does not count; without them every DITL run has 1–2 of 56. A second live run
  of each cell above the budget gave: DITL T1 4, T3 3, T4 3, T5 2 of 58 (same
  splice windows); Twitter T2 30 of 686 (first run 40). The rule's Twitter T1
  pick (9514) had 41 and 40 of 686, so the paper uses 8724 (two runs: 34, 34,
  at the budget). The tie-break's S1 T2 pick has 3 and 3 of 118 (the earlier
  floor-0 pick had 10 and 6).
- **Old vs new controller on this grid** (`results/controller-compare-fine.md`):
  the jump wins only on S1 T1–T3 (1.05/0.39/0.43× → 0.44/0.25/0.30×; at the
  same threshold it leaves 3 windows over T at the step onset instead of 5–7),
  costs 0.04–0.06× at DITL T5 and S1 T5, and ties in the other 15 cells.
- **Twitter's gap to the oracle** sits mostly in the on/off phase: at T3 it
  holds 27% of the windows and 57% of CMS-MeND's extra memory over a per-window
  sizing (without the 5% budget), and CMS-MeND uses 1.14× the worst-case CMS
  there.

## Known caveats

- **Reused inputs.** The floor-0 replays (both floors on Twitter) come from a
  diagnostics build verified to make identical decisions (step 2 below). The
  fixed-CMS live arms, their latency and ingest included, come from earlier
  live runs of the same widths; only the CMS-MeND arm was rerun.
- **One live run per arm, a second where the first exceeded the budget**
  (previous section). `data/` holds the first run of each final pick; the
  repeats are not in it.
- **Twitter T1 is a manual pick** (`common.OVERRIDE`), one grid step below the
  rule's threshold, stated in the paper text.
- **S1 tail latency at T1.** The pick (threshold 1468) has a p99 of 332 ms
  at W = 1 min and 1.1 s at W = 30 min. The old controller's pick
  (`min=1024`, threshold 141.4, 1.05× the worst-case memory) has 6.4 ms and
  32 ms (`live/old-fine/step/T1*`).
- **Long query windows.** At equal p95 error CMS-MeND needs more memory than a
  fixed CMS at W = 30 min on DITL (1.03×), Twitter (1.22×, also 1.10× at
  5 min) and S1 (1.3×; 2.0× at 10 min); S2 wins at every W (0.32–0.44×).
  `e2e_error_vs_windows` (replay, T3): CMS-MeND's median error grows less from
  1 to 30 windows than the worst-case CMS's (2.8× vs 3.9× DITL, 2.2× vs 11×
  Twitter) but stays above it at every W.
- **Synthetic live memory is lower than in replay** (S2 0.22–0.26× live vs
  0.33–0.41× replay); not investigated.

- **Run-to-run variance of CMS-MeND.** The same config gives different
  over-T counts across replays, because the insertion order of the concurrent
  writers changes the widths. Selection on one run is unreliable, hence the
  median of 5. A single deployment can still land above the median.
- **Synthetic ingest is noise.** The live preload is only about 57K samples
  (under 0.1 s), so `e2e_ingest` shows the real traces only.

## Regenerating the inputs from the traces

All runs use the binaries built from `integration/`:

- `eval/cmd/e2e-calibrate` for the offline replays.
- `eval/cmd/e2e` for the live runs.
- The patched Prometheus, built as in the top-level README:
  `./restore_prometheus_patches.sh`, then `(cd prometheus && go build ./cmd/prometheus)`.

Use Go 1.25.6 (`go.mod`) and run the commands from `integration/`. The build
uses the self-mending library of the same checkout (`replace => ../`).

```sh
go build -o bin/ ./eval/cmd/e2e ./eval/cmd/e2e-calibrate
```

### Datasets

- **DITL** (`src`): four 15-minute captures of the MAWI DITL 2026 archive,
  samplepoint F, 2026-04-08. The files are `202604080700.pcap`,
  `202604080900.pcap`, `202604081445.pcap` and `202604080530.pcap`, spliced
  in this order. They are available from the MAWI Working Group Traffic
  Archive (DITL 2026). Keyed by source address:

  ```
  -pcap 202604080700.pcap,202604080900.pcap,202604081445.pcap,202604080530.pcap -labels src-only -theta 15124237
  ```

  The first window after each splice is excluded (`-exclude-after-splice 1`).
- **Twitter** (`tw49`): the public Twitter cache trace (twemcache workload),
  cluster 49 (CC-BY-4.0). Its rows are
  `timestamp,key,key_size,value_size,client_id,op,ttl`, with timestamps in
  seconds.
  - Keep trace minutes 5940–6780: rows with 356400 ≤ timestamp < 406800
    (seconds from the trace start).
    That is 14 h, 839 windows and 80.4M requests.
  - Write the rows to `tw49-m5940-6780.csv` and pass
    `-labels cache-key -theta 1147572`.
  - Each request adds key_size + value_size to `cache_request_bytes{key}`.
- **Synthetic** (`step`, `ramp`): generated by `eval/cmd/synth-shift` with the
  default zipf model:
  - one Zipf (s = 0.9) over all keys;
  - 60K → 600K requests per minute (load 1 → 10);
  - key universe 2,000 → 20M keys, following the load;
  - value sizes 200–1800 B, fixed per key;
  - 120 one-minute windows, seed 1.

  S1 step is light for 0–45 min, heavy for 45–75 min, then light for
  75–120 min. S2 ramp is light for 20 min, then grows geometrically to the
  peak at minute 120. θ_1m is 126522 (step) and 134332 (ramp), for 100 heavy
  keys per window on average.

  ```sh
  go run ./eval/cmd/synth-shift -scenario step -out step.csv -stats step-windows.csv
  go run ./eval/cmd/synth-shift -scenario ramp -out ramp.csv -stats ramp-windows.csv
  ```

  The generator prints θ_1m. For the real traces, θ_1m comes from
  `e2e-calibrate -metric theta -theta-count 100` with the same
  `-pcap` and `-labels` flags.

Per-dataset flags used below, as `$TRACE`:

| ds | `$TRACE` |
|---|---|
| src | `-pcap <the four pcaps> -theta 15124237 -exclude-after-splice 1` |
| tw49 | `-pcap tw49-m5940-6780.csv -labels cache-key -theta 1147572 -exclude-after-splice 0 -start-span 1h` |
| step | `-pcap step.csv -labels cache-key -theta 126522 -exclude-after-splice 0 -start-span 15m` |
| ramp | `-pcap ramp.csv -labels cache-key -theta 134332 -exclude-after-splice 0 -start-span 15m` |

### 1. Fixed CMS calibration (`fixed/{ds}/calibration.csv`)

Replay many fixed widths and keep the 1-minute rows. Only the rows with
`sketch == cms` are used.

- **DITL and Twitter:** `-metric targets`, a width grid plus automatic
  refinement around each target's worst-case width:
  - DITL:
    `-k 100 -sub-sketches 4 -init-col 1024 -ranges "" -grid-min 64 -grid-step 32 -max-col 4096 -reference 512,1024,2048,4096 -refine 8 -max-replays 3`
  - Twitter:
    `-grid-min 1024 -grid-step 512 -max-col 65536 -reference 2048,4096,8192,16384,32768 -refine 8 -max-replays 3 -drop-answers`

  Those runs also replayed early self-mending specs in the same invocation.
  Those rows are not used.
- **Synthetic:** `-metric replay` of explicit width lists
  (`-reference W1,W2,...`, `-max-col 1048576 -sm-max-col 1048576 -ranges "" -drop-answers`):
  1. A √2 grid of 25 widths from 256 to 1048576.
  2. Two refinements at ratios 2^(1/32) and 2^(1/128) inside the bracket
     below each T's worst-case and first-part width (T ∈ {0.5, 1, 1.5, 2, 3, 5, 10}%).

  That gives about 278 widths per scenario. Concatenate the per-run
  `calibration.csv` files.

### 2. CMS-MeND replays, 5 repeats (`replays/{ctrl}/{ds}/rep-N/calibration.csv`)

Each repeat is the same command. `$SPECS` is the comma-separated list of
`CONTROLLER@te` for both floors over the threshold grid, where `CONTROLLER` is
`aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5` (new), `aligned_ewma:hold=6:grow=2`
(old, the no-jump comparison), or the same with `:min=1024` after `aligned_ewma`:

```sh
for n in 1 2 3 4 5; do
  bin/e2e-calibrate -metric replay $TRACE -sub-sketches 4 -k 100 -init-col 1024 -drop-answers \
    -sm-max-col 1048576 -max-col 1048576 -reference <worst-case widths of T1-T3> \
    -ranges "$( [ $n = 1 ] && echo 1m,5m,10m,30m )" -sm-specs "$SPECS" \
    -dir runs/$ds/rep-$n/yaml -out-dir runs/$ds/rep-$n
done
```

Threshold grids (te, in bytes). The paper's grids (`new-fine`, `old-fine`)
step by 2^(1/8): te_i = start × 2^(i/8) for i = 0, 1, ..., up to the end value,
written with 4 significant digits (`%.4g`, for example 308400, 1.234e+06):

| ds | start | end | values per floor | old-fine start |
|---|---|---|---|---|
| src | 200000 | 2000000 | 27 | 200000 |
| tw49 | 4000 | 100000 | 38 | 4000 |
| step, ramp | 566 | 16000 | 39 | 100 (59 values) |

Every pick has at least one looser threshold above it in the grid, tested
and failing or costlier (two or more, except the old controller on S1 at T = 5%,
whose pick 13960 is one step below the top).

The worst-case reference widths are 2197,1537,1239 for src, 27136,20480,17408
for tw49 and 1024 for the synthetic traces. They only add fixed rows that
are not used here.

The runs may be split into shards by spec, for example floor 0 and floor
1024, with each grid in two halves. Concatenate a repeat's shards into one
`calibration.csv`. Repeat 1 also writes `ranges.csv`. Its CMS-MeND rows are
`tradeoff/{ctrl}/{ds}/ranges.csv`. The fixed rows of the tradeoff
(`tradeoff/{ds}/ranges.csv`, plus `excluded.txt`, the DITL post-splice
window ends) come from one `-metric replay` with `-ranges 1m,5m,10m,30m` over
a fixed width list, the √2 grid for the synthetic traces.

For `new-fine` each repeat is one shard per floor; repeat 1's ranges come from
two extra floor-0 shards with `-ranges 1m,5m,10m,30m`, one per half of the
grid (every other te). The floor-0 shards (both floors on tw49) were run with a
build that adds diagnostics only (a `-record-closes` flag and the off-by-default
controller options of the over-target budget study). With each flush batch
sorted by key to remove the insertion-order nondeterminism, that build and the
current build give identical calibration rows for the same specs on S1 and S2
(fixed rows and floors 0 and 1024), so their repeats are used as they are.

### 3. Selection

`scripts/select_median.py` (rule above) picks, per T:

- the worst-case width,
- the first-part width,
- the CMS-MeND config.

Do the selection on the extracted data (step 5), or point `--data-dir` at a
directory in the `data/` layout.

### 4. Live runs (`live/{ctrl}/{ds}/T{n}/`)

Run one arm group per host at a time. Run each pick once:

- `exact,cms_safe_thr` with `-cms-safe-col <worst-case width>`;
- `cms_start_thr` with `-cms-start-col <first-part width>`;
- `self_mending_ewma_thr` with `-ewma-run <picked spec>`.

```sh
bin/e2e $LIVE -arms exact,cms_safe_thr -cms-safe-col 1239 \
  -sm-max-col 1048576 -ranges 1m,5m,10m,30m -query-cadence rule -write-concurrency 16 \
  -sub-sketches 4 -init-col 1024 -prometheus prometheus/prometheus -prometheus-config prometheus.yml \
  -out-dir live/new/src/T3/exact+cms_safe_thr -run-id live
```

Here `$LIVE` is the trace flags with a replay speed-up:

- src: `... -labels src-only -theta 15124237 -speedup 1`
- tw49: `... -labels cache-key -theta 1147572 -speedup 20`
- step and ramp: `... -labels cache-key -theta <θ> -speedup 4`

`prometheus.yml` sets `scrape_interval: 15s` and
`storage.tsdb.out_of_order_time_window: 24h`. The old controller's arm is the
same command with its own spec. With the jump off, the current build
makes the old decisions.

Merge the arms' `e2e.csv` files into `live/{ctrl}/{ds}/T{n}/e2e.csv`. Write
`summary.md` with the per-query true-key error from each run's
`answers.jsonl`: the mean over the oracle's heavy keys of
|estimate − true| / true. Count the queries above T per arm and W. The
summary has the layout of `T{n}-summary.csv` and was produced by the live
summary script of the runs.

`live/new-fine` reruns only the `self_mending_ewma_thr` arm with the
2^(1/8)-grid pick, one job at a time on a host with nothing else running. The
fixed widths (worst case, first part) do not depend on the CMS-MeND grid, so
their arms are earlier live runs of the same widths (`runs/live/new` in the
runs layout); `extract.py --fixed-live-from new` merges them. One extra run of the old controller's S1 T = 1% pick
(`aligned_ewma:min=1024:hold=6:grow=2@141.4`) gives the latency quoted for it
in the text (`live/old-fine/step/T1*`).

### 5. Extract and plot

```sh
python3 scripts/extract.py --runs-dir RUNS --fixed-live-from new   # RUNS in the layout of extract.py's docstring -> data/
scripts/make_all.sh .venv/bin/python
```

`extract.py` keeps only window and query statistics: errors, bytes, widths,
latencies and ingest rates. The live answers contain keys (addresses, cache
keys), so they are reduced to the per-(arm, W) aggregates in
`T{n}-summary.csv` and never copied.

## Reproduction check

From a clean checkout, `scripts/make_all.sh` with the pinned
packages redraws every PNG pixel-identical to the committed one, for all
21 figures. `results/oracle.md` matches the table above. The PDFs
are written without timestamps, so a rerun is byte-identical as well.
