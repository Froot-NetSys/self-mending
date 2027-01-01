# eval

The evaluation harness backing the "adjusting sketch size" comparison
(Figure 1: accuracy-memory tradeoff): Self-MeNDing's own tumbling-window
`AdaptPolicy`, a plain Fixed-Sized CMS baseline with no self-measuring split,
a "true-error controller"
(the same controller Self-MeNDing uses, but fed ground-truth error instead
of a self-measured estimate), the **IMC21** posterior batch error estimator
(`github.com/froot-netsys/self-mending/baselines/imc21`), and SCREAM-inspired sizing
(`github.com/froot-netsys/self-mending/baselines/scream`), all driven
against the same trace-derived tumbling windows and scored against the same
ground truth.

## End-to-end

`eval/cmd/e2e` compares exact, fixed-width Count-Min and self-mending
inside real patched Prometheus processes, for the threshold heavy-hitter
query (P6), with θ_W = θ_1m × W/window (`-theta` is θ_1m):

```promql
sum by (src_ip) (sum_over_time(network_flow_bytes_observed[W])) > θ_W
```

| Arm | Sketch-cache config |
|---|---|
| `exact` | none: the engine evaluates from raw samples. By default it runs the preload only (ingest throughput); accuracy is scored against the oracle. |
| `cms_safe_thr` | shared per-group layer only, `topk.sketch: cms`, `topk.threshold_min: θ_1m`, width `-cms-safe-col`: the smallest width from which every larger evaluated width meets the target T (the calibration's `cms_peak`) |
| `cms_start_thr` | as `cms_safe_thr`, width `-cms-start-col`: sized to meet T on the trace's first part only |
| `self_mending_ewma_thr` | self-mending sketch with `topk.threshold_min: θ_1m`, `topk.sub_sketches: -sub-sketches` (default 4), `topk.init_col: -init-col`, and the run `-ewma-run` (`aligned_ewma[:min=FLOOR][:hold=H][:grow=G][:jump=J][:jumpexp=E]@TARGET_ERROR`): the aligned controller reading the EWMA of the unseen error, an optional width floor (`topk.controller_min_cols`), optional damping (`topk.controller_shrink_hold`, `topk.controller_grow_cap`), an optional jump (`topk.controller_jump`, `topk.controller_jump_exp`) and `target_error` |

Each window keeps the keys whose running estimate reached `θ_1m` at one of
their inserts; a query over N windows estimates the union of those sets on
the merged sketch and returns every source above θ_W. With θ_W = N × θ_1m
the sets are complete (every true heavy hitter is a candidate), so recall
against the oracle is 1 up to the sketch's own overestimates. e2e has no
top-k (P1) arms.

The sketch configs enable only `topk` with `group_by:
{network_flow_bytes_observed: [src_ip]}`, `rollup: sum_over_time` and
`init_col: -init-col`. They have no `topk_over_time` block, so the per-series
layer is off. The YAML `window` is `-window` (default 1m), the sketch's
tumbling window. The query ranges W are `-ranges` (default `1m,5m,10m,30m`,
each a whole number of windows; `-range W` runs one range). A query over W
reads the W/window newest windows, which the cache merges. `retain` is
`-retain`, by default the longest W/window + 2: the windows the longest query
reads plus a margin. The memory metric everywhere (calibration, replay,
live) is the sketch bytes per 1-minute window: 8 bytes per Count-Min
counter of one window. Live it is `window_sketch_bytes` = `sketch_bytes`
(all retained windows) / `sketch_windows`; the calibration reports it per
window and the ranges CSV as the mean over the merged windows.

```sh
go run ./eval/cmd/e2e \
  -pcap "$PCAP_1,$PCAP_2" -labels src-only -theta "$THETA" \
  -arms exact,cms_safe_thr,cms_start_thr,self_mending_ewma_thr \
  -cms-safe-col "$SAFE_COL" -cms-start-col "$START_COL" \
  -ewma-run "aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@$TE" \
  -init-col 1024 -out-dir "$OUT_DIR"
```

### Trace

`-pcap` takes a comma-separated list replayed back to back. Trace time is the
first file's capture time. Each next file is shifted so that its first packet
lands on the first flush boundary after the previous file's last packet,
keeping its own packet spacing. MAWI samplepoint-F captures are 15 minutes
each, so a longer trace with real traffic shifts is built by concatenating
captures from different days. `-duration` bounds the concatenated trace.
Packets are aggregated into flows per `-flush` interval (default 100 ms), so
each series gets one sample per 100 ms, stamped at the interval's end.

The trace is scanned once up front. The scan builds the exact in-process
oracle (per-source bytes) and the query schedule.

### Phases

Arms run one at a time; the exact arm runs first. Each sketch arm's process is
started once before any replay, so a binary that rejects its config fails the
run immediately. Each sketch arm then runs two phases. By default the exact
arm runs only the preload: it is the ingest-throughput baseline, and
accuracy is scored against the oracle. `-exact-queries` gives it the live
phase and its queries too, and `-requery-exact` then re-queries it for the
`vs_exact_*` columns.

1. **Preload.** Trace time up to the first window boundary at least `-preload`
   (default the shortest range + window) after the trace start is sent through remote write
   as fast as possible, 2000 samples per request (Prometheus's default
   `max_samples_per_send`). Remote write goes through the normal append path,
   so the TSDB and the sketch cache both fill; block backfill would leave the
   cache empty. `preload_samples_per_second` (samples over time spent inside
   remote-write requests) is the ingest-throughput number.
2. **Live.** The rest is sent paced to the wall clock, `-speedup` trace
   seconds per wall second, one batch per flush interval.

`-write-concurrency N` (default 1) sends each batch as up to N concurrent
remote-write requests split by source IP, like Prometheus's remote-write
shards. A series always goes to the same request, and the next batch starts
only after every request of the batch is done, so each series' samples arrive
in time order. Parsing the pcap overlaps the writes: one sender writes the
batches in order while the next ones are parsed. With one request in flight, Prometheus appends on about one
core: MAWI src-only ingest then runs at about real time.

Queries run during the live phase, one loop per range W (like one
recording-rule group per W), each issuing its queries when they fall due. A
slow query delays only later queries over the same range; `query_late_ns`
records how late each one was sent; a late query is still sent. Each query is a
separate timed HTTP request.

- **`-query-cadence rule`** (default): at every window boundary, one query
  per W, evaluated at that boundary (`time=` on the window grid), like a
  recording rule.
- **`-query-cadence interval`**: every `-query-interval` x `-speedup` of
  trace time plus every window boundary, one query per W. The evaluation time
  is snapped to the latest window boundary at or before the slot, so the
  range covers whole tumbling windows. The sketch cache declines a range off
  the window grid and the engine answers it, so an unsnapped query would not
  measure the sketch.

A query over W at evaluation time t is issued only when (t-W, t] starts at or
after the trace's first whole window. Earlier, the trace holds fewer than
W/window whole windows, so the query is skipped rather than answered over a
shorter range. With the default preload, the 30m queries therefore start 30
minutes into the trace while the 1m queries start with the live phase.

Every arm is started with `--query.timeout` (`-query-timeout`, default 1h)
and `--query.max-samples` (`-query-max-samples`, default 1e9): Prometheus's
defaults (2m, 50M samples) fail an exact query over a 30-minute range of the
src-only trace.

Every sample and query is shifted by a whole number of windows
(`time_shift_ns`) so the replay writes current timestamps: retention does not
delete the data, the head stays normal, and window boundaries are kept. At
speedup 1 the live phase starts at the current wall time. Faster than real
time, the trace outruns the wall clock, and remote write rejects samples more
than 10 minutes ahead of it. So the live phase starts `live length x (1 -
1/speedup)` in the past, and the trace end lands at about the wall time the
live phase ends.

Every arm is queried at the same trace timestamps and ranges, with an
explicit `time=` (trace time + that arm's shift). The ground truth is the
oracle: the exact per-source bytes over each (t-W, t] from the trace scan.
With `-exact-queries -requery-exact`, the exact arm is also re-queried after
its live phase at every timestamp and range (`-requery-concurrency` at once,
default 8) for the `vs_exact_*` columns; the exact arm's own `vs_oracle_*`
then shows how far the engine's live answer is from the trace (ingest lag,
late samples).

`-cpus PROM:HARNESS` (e.g. `0-7:8-15`) pins Prometheus with `taskset` and the
harness (replay and query loop) to a disjoint CPU set.

Put `-out-dir` on a disk no other heavy I/O shares. The TSDB fsyncs each new
head-chunk file while holding that series' lock. On a contended disk one such
fsync took about 90 s. Every remote write touching the series waited behind
it until the harness's 30 s request timeout ended the run.

### Output

The run directory holds `e2e.csv`, `answers.jsonl`, the generated configs,
and each arm's log. Each arm's TSDB is deleted when the arm stops unless
`-keep-tsdb` is set. The CSV has one row per arm and live query (one per slot
and range):

- **Time:** `query_wall_time`, `query_trace_time` (the schedule slot),
  `query_eval_time` (the `time=` sent, shifted), `eval_snap_ns` (slot minus
  evaluation time), and `time_shift_ns`. `range` is the query's W,
  `query_cadence` the schedule, and `retain` the sketch-cache retention in
  windows.
- **Ingest:** `preload_samples`, `preload_wall_ns`, `preload_write_ns`,
  `preload_samples_per_second`, `live_samples`, `live_wall_ns`,
  `live_write_ns`, and `ingest_lag_ns`. The lag is the trace time due at
  query time (at most the trace end) minus the newest ingested trace time; at
  speedup 1 that is wall time minus the newest sample. `query_late_ns` is how
  long after its due time a query was sent: a range's loop runs behind when
  its queries take longer than the slot interval (for example the exact arm
  over 30m).
- **Memory:** `rss_after_preload_bytes`, `rss_after_live_bytes`,
  `head_series`, and `tsdb_disk_bytes`. After every query the harness
  scrapes the arm's `/metrics`: `rss_bytes` (`process_resident_memory_bytes`)
  and, for the shared topk layer, `sketch_bytes` (the retained windows'
  Count-Min counters, `sketchcache_sketch_bytes`),
  `sketch_bookkeeping_bytes` (candidate keys or heaps), `sketch_windows`,
  and `window_sketch_bytes` (`sketch_bytes / sketch_windows`, the memory
  metric).
  The sketch columns are empty for the exact arm and for a binary without
  the gauges.
- **Latency:** `latency_ns` of the HTTP request.
- **Answer source:** `answer_source` is one of:
  - `engine`: the exact arm;
  - `sketch_cache`: the response carries the sketch-cache info;
  - `no_cache_info`: a sketch arm without the info, meaning an engine
    fallback or a binary that does not report the info yet. A fallback is
    never counted as a sketch answer silently.
- **Reported error:** the `reported_*` columns hold `layer`, `unseen_error`,
  `epsilon`, `error_envelope` and `late_samples_dropped`, parsed from the info
  `answered from sketch cache (...)`, and are empty when the info is absent.
  `warnings` holds the response warnings.
- **Answer:** `theta_1m` and `theta_w` (the query's threshold),
  `returned_keys`, `true_heavy_hitters` (the oracle's sources above
  `theta_w`), `false_positives` (returned keys not among them), and
  `answer_hash`, a hash of the returned keys and values, largest first.
  `answers.jsonl` holds every full answer: one line per arm and query
  (`arm`, `range`, `eval` in trace time, `answer_source`,
  `reported_unseen_error`, `topk` as key/value pairs), plus per evaluation
  time and range the oracle's heavy hitters (`oracle`) and, with
  `-requery-exact`, the exact arm's re-queried answer (`exact_requery`).
  `range_bytes` and `cardinality` are the oracle's total bytes and distinct
  sources over the range.
- **Accuracy:**
  - `vs_oracle_*` compares against the oracle: the reference for every arm.
  - `vs_exact_*` (only with `-requery-exact`) compares against the exact
    arm's re-queried answer at the same timestamp. Only keys in its answer
    have a known value (`vs_exact_scored_keys`).

  Both give precision and recall of the returned set, and mean/max
  absolute and relative error of the returned value per returned key.
  `*_mean_signed_error_bytes` is the mean of (returned - true): the additive
  overestimate, the quantity the self-mending sketch measures as its unseen
  error and bounds with `target_error`.

The command prints a summary per arm and range:

- preload samples/s and RSS;
- live latency p50/p99, mean ingest lag and mean lateness;
- how many answers carried the cache info;
- mean overestimate and mean relative error against the oracle;
- precision against the oracle;
- for the exact arm without queries, its preload samples/s and RSS.

A sample is stamped at its flush interval's end, and both the sketch's
windows `(kW, (k+1)W]` and PromQL's range `(t-W, t]` include a sample stamped
at the window end.

### Sizing the arms for an error target

`eval/cmd/e2e-calibrate` replays the same samples offline, without
Prometheus, into in-process sketch caches built from the YAML the harness
writes. At every window end it answers the query and scores the answer
against the oracle. A window the cache declines counts as a miss. `-metric`
picks the mode: `replay` (default), `targets` or `theta`. Without `-theta`
the query is top-k, answered from per-window heaps (`-heavy-hitters`,
default (30m / window) x k; 0 for a full key registry).

`target_error` is the self-mending sketch's own quantity: the
insertion-weighted EWMA of its unseen error, the additive overestimate a key
gets from collisions, in sample units (bytes here). The default controller
doubles the next window's width when the previous window's value is above
the target, and halves it below half the target. The `init_col` and
`target_error` columns record each arm's own values.

#### Error targets (`-metric targets`)

With `-metric targets` the calibrator sizes the arms against two kinds of
target:

- **bytes** (`-targets`, default `1e6,2e6,5e6`): a window's error is its
  `mean_signed_error_bytes`, the mean of (returned - true) over the returned
  top-k keys. This is the additive overestimate `target_error` bounds.
- **relative** (`-rel-targets`, default `0.01,0.05,0.005`): a window's error
  is the mean relative error of the returned keys that are in the exact
  top-k. Returned keys outside it are false positives. They are reported
  separately per window and arm, together with the max relative error over
  the true keys.

A declined window counts as an infinite error.

- **Criterion "meets T".** Every window has error <= T, except the first
  `-exclude-after-splice` (default 1) windows after each capture splice, where
  the traffic jumps. A window counts as after a splice when its end lies after
  the next capture's first packet. Excluded windows are reported separately,
  with their errors.
- **self_mending runs.** All runs start from `-init-col` (default 1024, as
  e2e). Each target gets one replay per controller and per target_error in
  T x `-self-mending-fractions` (default `1,0.5,0.25`):
  - bytes targets: each of `-bytes-controllers` (default
    `default,aligned_ewma`);
  - relative targets r: each of `-rel-controllers` (default
    `aligned_ewma`) at r x H. H is the harmonic mean of the exact top-k
    values over every window, rounded to 3 digits. An overestimate of r x H
    is a relative error of about r on the top-k keys.

  For each run the calibrator reports:
  - the mean and max total columns and sketch bytes;
  - the windows above T, counted and excluded;
  - the false positives;
  - the width changes and the direction reversals (the controller
    oscillating).

  The smallest-memory run that meets T is marked.
- **cms_eqmem** (per run). The fixed width with the run's mean total
  columns: counters / rows, so a mixed-row aligned layout counts exactly. A
  fixed CMS takes any integer width up to 4096, so the mean is rounded to the
  nearest integer, and clamped at 4096. Both sketches then hold as many
  Count-Min counters on average.
- **cms_peak.** The smallest evaluated width w such that every evaluated
  width >= w meets T. Meeting T is not monotone in the width, because the
  hash collisions differ per width, so this is not the smallest passing width.
  The output lists the passing widths below the threshold (`not monotone`),
  or says every evaluated width below it fails. The search is a k-ary search
  over trace replays:
  1. The first replay evaluates `-grid-min`, `-grid-min + -grid-step`, ... up
     to `-max-col` (default 256 to 4096 in steps of 32), plus `-reference`.
  2. Each later replay adds `-refine` (default 16) widths evenly spaced inside
     every target's remaining gap (largest failing width, cms_peak), plus
     every run's cms_eqmem width.
  3. It stops when no gap is left or after `-max-replays` (default 4) replays.
- **Reference widths** (`-reference`, default `512,1024,2048`) are reported at
  every target.
- **Fixed runs** (`-sm-specs controller@target_error,...`): the same
  self-mending runs at every target, instead of the per-target controllers
  and fractions.
- **Sketch bytes** are per 1-minute window: 8 bytes per Count-Min counter
  of the window the answer read (`window_sketch_bytes`).

`-out-dir` gets:
- `calibration.csv`: every width and run, per window;
- per target, `series-<metric>-<T>.csv`: one row per window with each arm's
  width, sketch bytes, error and false positives;
- `results.json`, the per-key answers:
  - per window, the exact top-k (keys and values);
  - for each self-mending run and each reference, cms_peak and cms_eqmem
    width: the returned top-k with estimates and true values, plus the sketch's
    own report as in the info annotation (`unseen_error`, `epsilon`,
    `error_envelope`) and the window's errors;
  - per target, the runs' summaries.

```sh
go run ./eval/cmd/e2e-calibrate -metric targets -pcap "$PCAPS" -theta "$THETA" -out-dir "$OUT_DIR"
```

The fixed-width arms run only on a binary with fixed-CMS mode (the `sketch:`
key). A binary without it rejects the config and the run stops with that log
line.

### Threshold query in the calibration

`e2e-calibrate -theta θ_1m` scores the threshold query (P6) instead of
top-k: the caches keep threshold-admitted candidate sets
(`topk.threshold_min`), each window is answered with every source above
θ_1m and each range W with every source above θ_1m × W/window, against the
oracle's sources above the same threshold. `true_heavy_hitters` in
`calibration.csv` and the ranges CSV is the number of true heavy hitters;
the ranks are left out. `-metric theta -theta-count 100` prints the θ_1m at
which the trace's windows hold on average 100 sources above it, with the
count per window. `-sub-sketches` (default 4) sets the self-mending caches'
`topk.sub_sketches`, and a run spec's controller is `aligned_ewma` or
`default`.

### Query ranges in the calibration

`e2e-calibrate -ranges` (default `1m,5m,10m,30m`; empty for none) also
answers the query over each range W at every window end t, from the same
in-process caches. The answer is `sketchcache.Cache.TopK` with the range W,
the code path the patched engine calls, which merges the W/window windows.
Each answer is scored against the exact answer over (t-W, t]. Ends where
(t-W, t] starts before the trace's first whole window are skipped, as in the
live harness. The caches then retain the longest W/window + 2 windows. The
per-window outputs (`calibration.csv`, `series-*.csv`, `results.json`, the
criteria) are unchanged: their sketch bytes still count only the open window
and the 3 newest closed windows, as with the default retention.

The ranges CSV (`-ranges-out`; by default `ranges.csv` in `-out-dir`) has
one row per arm, window end and W:

- `arm`, `sketch`, `col`, `controller`, `target_error`, `window_end`,
  `range`, `windows` (windows merged), `spans_splice` (the range holds a
  capture splice), `declined`;
- `returned_keys`, `precision` and `recall` against the exact top-k,
  `mean_overestimate_bytes` (mean of returned - true over the returned keys),
  `mean_abs_error_bytes`, `max_abs_error_bytes`, `mean_rel_error`,
  `true_key_mean_rel_error`, `false_positives`;
- the info annotation's values for the merged answer: `reported_unseen_error`
  (the sum of the merged windows' unseen errors), `epsilon`,
  `error_envelope`;
- `sub_col`, `mean_total_cols` (per window), `window_sketch_bytes` (the
  merged windows' counters per window), `cache_query_ns` (the in-process `TopK` call, while the
  other caches are queried concurrently);
- for ranks 1, k/2 and k: `est_rank<r>`, `est_rank<r>_true` and
  `exact_rank<r>`.

The command also prints a summary per arm and range.

A self-mending run spec `aligned_ewma:min=N@te` floors the aligned
controller's total width at N columns (`topk.controller_min_cols`). At
k = 100 a narrow window lets light keys collide into the top-k (false
positives) while the unseen error still reads below `target_error`, so the
floor is a second knob next to `target_error`.

Two more options damp the controller when the load alternates between
light and heavy windows faster than it can follow:
- `:hold=H` (`topk.controller_shrink_hold`): shrink only once H consecutive
  windows measured an error below the shrink band (0.8 x `target_error`);
  a window at or above it restarts the count. Without it the width shrinks
  in every light window, and the next heavy window lands on a narrow sketch.
- `:grow=G` (`topk.controller_grow_cap`, G > 1): grow at most G times the
  counters per window, instead of in proportion to one window's error,
  which a heavy window on a narrow sketch inflates.

Options combine in any order (`aligned_ewma:min=4096:hold=6:grow=2@4e4`).
Without them the controller follows the rules above.

`:jump=J` (`topk.controller_jump`, J > 1, off by default) changes how fast
the damped controller follows a load step: a window whose error is above
J x `target_error` ignores the grow cap and grows in one window to the
first layout with at least error/`target_error` times the counters, raised
to `:jumpexp=E` (`topk.controller_jump_exp`, 0 < E <= 1) when set. An
overloaded sketch's error grows faster than its load, so E < 1 trims the
overshoot of the jump. Below J x `target_error` growth stays capped, so J
only matters above G.

Long ranges are costly in the calibration. Every cache keeps the keys of
the longest W/window + 2 windows: 2.25M distinct sources over 5 minutes of
the DITL trace against 0.5M over one. Each answer over W estimates every
key of those windows: about 0.3 s per cache at 1m and 1.9 s at 5m. A
`-metric targets` sweep replays a hundred or more caches at once, so run it
with `-ranges ""`. Then get the chosen arms' multi-range results with
`-metric replay`, which replays `-reference` widths and `-sm-specs` runs once
and writes `calibration.csv` and the ranges CSV:

```sh
go run ./eval/cmd/e2e-calibrate -metric replay -pcap "$PCAPS" -k 100 \
  -reference "$SAFE_COL,$START_COL" -sm-specs "aligned_ewma@$TE" -out-dir "$OUT_DIR"
```

The smoke test `go test ./eval/e2e -run Smoke` runs preload plus a 20x live
phase for an exact and a self-mending arm. It is skipped unless `E2E_PCAP` and
`E2E_PROMETHEUS` are set (`E2E_DURATION`, default 6m).

## Layout

```
eval/
├── trace/     synthetic (Zipf, time-varying skew) traces + exact ground truth
├── policy/    sizing and estimation baselines as trace-driven simulations
│              exposing one Result interface (see policy/memory.go)
├── metrics/   scores a Result against ground truth: frequency-estimation
│              error, top-k error, top-k precision/recall
├── harness/   orchestrates: run every policy across a budget sweep, score
│              every series/query-range, return the flat result table
├── pcap_anomaly_detection/  MAWI PCAP parsing, exact oracle, Prometheus
│              replay and trace readers used by e2e
├── e2e/       end-to-end harness: patched-Prometheus arms, scoring, info parsing
eval/
├── query/     the query-latency sweep: builds a range of different-width
│   │          window sketches, then times each baseline over it
│   │          (query.go = workload + synthetic data, baselines.go = the
│   │          mechanisms, sweep.go = the sweep driver, accuracy.go = the
│   │          off-by-default verification side-report)
│   └── backend/  the OTHER path: pushes the same synthetic data into a real
│                 Prometheus and a real VictoriaMetrics over remote_write and
│                 times the equivalent query over HTTP
├── backends/  docker run/stop for the two containers backend/ measures
└── cmd/
    ├── figure1/  CLI: runs the harness against a synthetic trace, writes CSV
    └── figure2/  CLI: runs the sweep, writes CSV; -backends opts into the
                  backend comparison (off by default -- it needs Docker)
```

## Figure 1: running it

```bash
go run ./eval/cmd/figure1 \
  -out figure1.csv \
  -series 1 -values 100000 -duration 32000 -window 2000 \
  -points-per-window 1000000 \
  -budgets 14,28,56,110,218 \
  -relative-error-targets 0.2,0.1,0.05,0.025,0.0125 \
  -hh-precision-target 0.9 -query-windows 1,4,16
```

Writes one CSV row per policy, budget, series, query-range size, and eligible
rolling endpoint. Columns distinguish the generic `top-k` task from SCREAM's
separate `threshold-hh` task and include both metric families. `total_memory`
is the exact total CMS memory belonging to that row's queried series and
most-recent 1/4/16-window range, and is Figure 1's X axis. Every rolling
endpoint remains a separate plotted operating point; memory and accuracy are
not reduced across endpoints. `peak_memory` keeps the whole-run retained-window
peak as a diagnostic. Neither is the nominal `-budgets` value.

Each budget is a shared per-window width cap paired with the relative-error
target in the same position. Fixed-sized and IMC21 use that width throughout;
Self-MeNDing and true-error may shrink subsequent windows but cannot exceed it.
SCREAM uses its native heavy-hitter precision controller with the shared
`-hh-precision-target`, under the same cap. Both targets are recorded in every
CSV row.

The `imc21` rows additionally contain `estimated_error_bound`, the actual
empirical `(1-delta)` error quantile, and observed bound coverage. The default
is `delta=0.05` (95% confidence), configurable with `-imc21-delta`. Its bound
is computed after counter-wise merging all completed windows in the query
range, matching the paper's posterior Algorithm 1.

## Figure 2: multi-window query latency

The plan's three sweep axes -- number of queried windows, number of queried
keys, and the difference between the widths of the queried CMSs -- are the
cross product `eval/query.Sweep` builds. Each point is materialised once (one
set of window sketches, filled with a Zipf draw), then every baseline is timed
against that same workload, so a difference in latency can only come from the
mechanism.

### The baselines

| baseline | mechanism | notes |
| --- | --- | --- |
| `virtual-expansion` | `sm.EfficientMerge` | the proposed mechanism: never clones, never resizes; reads each narrower window through an index remap into one widest-shaped accumulator |
| `physical-expansion` | `sm.Merge` | `Clone` every window, `Expand` the narrow ones into real wider counter arrays, then add. **This is what the production query path (`TumblingWindowManager.MergeRange`) actually calls today** |
| `independent-queries` | `sm.EstimateString` per window, summed | no merge at all; taken literally, as the plan words it |
| `range-estimate` | `sm.RangeEstimate` | **not one of the plan's four baselines** -- reported anyway, see below |

Two things about that table are easy to misread, so they are spelled out in the
package's own docs as well:

- **"Uniform CMS merge" is not a fifth entry, and there is no fifth merge
  function to go looking for.** It is the *condition* where every window
  already has the same width, so `sm.Merge` never calls `Expand` and
  `sm.EfficientMerge`'s remap is the identity. It is realised as the
  `width_diff = 0` sweep point, applied to both merge baselines -- the CSV
  marks those rows `uniform=true`.
- **`range-estimate` is included on purpose, clearly labelled as outside the
  plan's four** (`plan_baseline=false` in the CSV). It is the mechanism
  self-mending's own query path actually weighs a merge against
  (`window_merge.go`'s `topK` picks between it and `Merge` at
  `rangeEstimateBreakEven(maxCol)` keys), and leaving it out would make
  `independent-queries` look like the best no-merge option available, which it
  is not: `RangeEstimate` sums each window's raw per-row cells and takes the
  min across rows once at the end, so it returns *exactly* the merged estimate
  while costing about two thirds of an independent query.

### Running it

```bash
go run ./eval/cmd/figure2 \
  -out figure2.csv \
  -windows 1,2,4,8,16 -keys 1,8,64,512 -width-diffs 0,128,512 \
  -narrowest-col 512 -row 4 -reps 20
```

Use `-latency-mode=e2e` (the default) for the lowest-overhead total query
measurement. Use `-latency-mode=phases` when the upper-level harness needs the
library breakdown; the CSV then appends `clone_ns`, `physical_expand_ns`,
`virtual_expand_ns`, `accumulator_ns`, `counter_merge_ns`, and
`final_computation_ns`. The choice is query-scoped in self-mending and does not
change other concurrent callers.

Writes one CSV row per (baseline, sweep point), with columns
`baseline,plan_baseline,windows,keys,width_diff,uniform,narrowest_col,
widest_col,reps,merge_ns,score_ns,free_ns,total_ns,min_total_ns,checksum`
(plus four accuracy columns if `-accuracy-check` is passed -- see below; they
are absent, not blank, on a default run).

- `total_ns` is the plan's **total query latency**: the mean of `reps` timed
  repetitions of merge + score-every-key + free. `min_total_ns` is the fastest
  of those repetitions -- the noise-robust summary, since interference can only
  inflate a timing, never deflate it. Plot `min_total_ns`; read the gap between
  it and `total_ns` as how noisy the host was.
- `merge_ns`/`free_ns` are 0 for the two no-merge baselines. That is not a
  missing measurement, it is their actual advantage.
- `checksum` is the sum of every queried key's estimate. It is the sweep's own
  correctness check rather than a performance number: `virtual-expansion`,
  `physical-expansion` and `range-estimate` must agree on it *exactly* at every
  point (all three compute `min_r sum_w cell`), while `independent-queries` may
  legitimately come in lower (it computes `sum_w min_r cell`, and a sum of
  minima never exceeds the minimum of the sums -- both stay upper bounds on the
  truth).

### The optional accuracy check (`-accuracy-check`)

Everything in this tree is a **latency** measurement. `-accuracy-check` adds a
separate, untimed verification pass to *both* halves (the in-process sweep and
the `-backends` comparison), answering the question a reader of those latency
numbers is entitled to ask: did the queries being timed actually return correct
answers?

```bash
go run ./eval/cmd/figure2 -accuracy-check \
  -out eval/results/figure2/figure2_accuracy.csv
```

It appends columns to whichever CSV the run writes:

- `true_total` and `checksum_vs_true_pct` -- the **exact** count of the queried
  keys, replayed from the identical deterministic draws `BuildWorkload` filled
  the sketches from, and how far above it each baseline's `checksum` landed. A
  Count-Min sketch never undershoots, so this is `>= 0` on every row; a negative
  value is a bug, not noise. (On the backend CSV the sketch columns carry an
  `smi_` prefix, because Prometheus and VictoriaMetrics produce nothing of the
  kind -- they do not run a sketch. What they *do* produce is the exact truth,
  since `count_over_time` is an exact aggregate over stored samples.)
- `unseen_error` / `unseen_error_ewma` -- self-mending's **own self-measured
  collision-noise diagnostic**, with no ground truth involved anywhere. Every
  `SelfMendingCMProcessing` insert probes the *sibling* sub-sketch at the
  inserted key's row positions and accumulates whatever mass sits there: a live
  estimate of the sketch's own noise floor. Every window sketch here accumulates
  it as a side effect of being filled; the flag is what makes anything read it.

**It is off by default, and that is the point of it being a flag.** Turn it
*on* to verify the queried keys came back right; leave it *off* for the numbers
that go in the paper. When off, no accuracy column is written, no ground truth
is built, and neither timed loop is aware the flag exists -- the pass runs once
per sweep point, entirely outside and around the `Reps` timing loops, never
threaded through them. A flag-off run reproduces a pre-feature run's structural
and checksum columns byte for byte.

**This is not Figure 1, and its numbers are not comparable to Figure 1's.**
Figure 1 owns the real accuracy-memory tradeoff: four sizing policies across
five memory budgets on a realistic multi-series trace, scored with `freq_error`,
`topk_error`, precision and recall. This is a debug signal riding on Figure 2's
own single-configuration synthetic workload at a fixed sketch shape. Different
config, different trace, different question -- see
[`eval/results/figure2/README.md`](results/figure2/README.md) for the side-by-side
and for the committed numbers.

**`-gomaxprocs` defaults to 1, and that matters.** Every baseline is
single-goroutine but allocation-heavy; on a many-core host the parallel GC's
own scheduling moved individual sweep points by up to 2x run to run -- more
than the gaps being measured, enough to make the virtual-vs-physical ratio
wander non-monotonically across the sweep. Pass `-gomaxprocs=0` to measure at
the host default, but do not trust small differences if you do.

### What a run actually shows

From a real run of the command above (Intel Xeon Gold 6142, Go 1.25.6,
`min_total_ns`), for orientation, not as a checked-in result:

Virtual over physical expansion, at 64 queried keys:

| queried windows | uniform (`width_diff=0`) | `width_diff=128` | `width_diff=512` |
| ---: | ---: | ---: | ---: |
| 1 | 1.26x | 1.25x | 1.29x |
| 2 | 1.65x | 1.97x | 1.98x |
| 4 | 1.87x | 2.60x | 3.49x |
| 8 | 2.12x | 3.12x | 3.06x |
| 16 | 2.29x | 3.13x | 3.40x |

The gap widens with both the window count and the width spread, as expected --
and virtual expansion still wins by 1.3-2.3x in the *uniform* column, where
there is nothing to expand at all, because physical expansion's clone is
unconditional.

Key count, at 16 windows and `width_diff=512` (ns):

| queried keys | `independent-queries` | `range-estimate` | `virtual-expansion` | `physical-expansion` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 3 102 | 2 157 | 181 426 | 648 699 |
| 8 | 25 735 | 17 762 | 181 906 | 651 533 |
| 64 | 211 627 | 145 624 | 193 411 | 657 488 |
| 512 | 1 713 853 | 1 148 702 | 277 162 | 740 144 |

The merge baselines are nearly flat in the key count (the windows are gone;
there is one sketch left), while the no-merge baselines are linear in it. The
crossover against `virtual-expansion` lands near 64 keys and against
`physical-expansion` near 220 -- bracketing self-mending's own
`rangeEstimateBreakEven(maxCol) = maxCol/4` heuristic, which at these widths
predicts 256.

### The other path: a real Prometheus and a real VictoriaMetrics (`-backends`)

Everything above compares **in-process Go mechanisms** with each other, with
zero I/O. That is one half of the decision a sketch-cached engine makes on
every query. The other half is the engine's own exact evaluation over raw
samples, which is what a query gets when the sketch cache cannot answer it.

`-backends` measures that path: it pushes the *same* synthetic draws into a
real Prometheus and a real VictoriaMetrics over `remote_write`, then times the
equivalent multi-window range query over HTTP.

```bash
eval/backends/run.sh                       # two containers, host networking
go run ./eval/cmd/figure2 -in-process=false \
  -backends prometheus,victoriametrics \
  -backends-out eval/results/figure2/figure2_backends.csv
eval/backends/stop.sh
```

It is **opt-in and off by default**: the default `figure2` run needs no Docker
and is unchanged. The results land in their own CSV, figure (`fig2d`) and table
file, never as extra lines on 2a/2b/2c, because an HTTP round trip to a real
database and an in-process Go function call are different kinds of number:

- these are **wall-clock system numbers** -- TCP, HTTP, JSON, and a completely
  different storage engine's own query execution -- not algorithm costs;
- so the gap must be read as **the value of answering in the warm tier rather
  than falling back**, never as "self-mending's algorithm is Nx faster than
  Prometheus's";
- and there is deliberately **no `width_diff` axis**: sketch width is what a
  merge has to expand or remap, while a TSDB's cost comes from how many samples
  and series the range touches. There is nothing for that axis to vary on this
  side, so the column is absent on purpose rather than silently dropped.

The full framing, the measured numbers, and the checksum cross-check that
verifies both halves ingested identical data (`count_over_time` gives the exact
truth; the sketch upper-bounds it, by +0.3% to +18.3% across the sweep) are in
[`eval/results/figure2/README.md`](results/figure2/README.md).

### The finer-grained costs live in the library, not here

The plan also asks for virtual-expansion cost, counter-merging cost and final
query-computation cost separately. Those cannot be produced from this side:
`Merge` and `EfficientMerge` each do expansion *and* counter accumulation
inside one unexported call per input sketch, so from outside
`package self_mending` there is nothing to time but the whole merge.

They are measured inside the library instead, by a standalone benchmark suite
that reaches into the internals -- see self-mending's
`query_phases_bench_test.go` and **`docs/query-latency-benchmark.md`**. The two
halves are deliberately decoupled: nothing here depends on those benchmark
names, and nothing there feeds a CSV. They do agree where they overlap: the
library's phase benchmarks put virtual expansion at 2.2-3.5x over physical
across the same shapes, and predict the same crossovers this harness measures.

## What's real, what's a placeholder

- **Trace**: synthetic only (`eval/trace/synthetic.go`, Zipf-distributed
  values with a time-varying skew schedule per series). Real-trace support
  (CAIDA or otherwise) is not wired in; `eval/policy`, `eval/metrics`, and
  `eval/harness` all operate on `*trace.Trace` and never on how it was
  built, so a real loader is a drop-in `trace.Generate`-shaped constructor
  away, not a rework of anything downstream.
- **HHH / SSD task types** and multi-switch SCREAM are out of scope. SCREAM
  is evaluated only as a fixed-threshold heavy-hitter task.

- **Figure 2 workload**: synthetic only. `eval/query` generates its own
  Zipf-distributed values per window rather than using `eval/trace`. That is
  honest for this figure specifically: query cost is independent of what the
  counters hold -- estimating a key touches the same cells whatever their
  values -- so the workload's only real job is to make the queried keys genuine
  heavy hitters. Swapping in `trace.Generate` is a change to `BuildWorkload`'s
  per-window insert loop alone -- nothing else in the package looks at where
  the values came from.
- **Width spread**: widths increase monotonically across a range, standing in
  for a series whose traffic grew while the range accumulated. Neither merge
  mechanism is order-sensitive (`sm.Merge` sorts by width; `sm.EfficientMerge`
  sizes its accumulator from the widest), so this controls the spread only, not
  the distribution's shape.
- **The backends are real** (that is the whole point of `-backends`): actual
  `prom/prometheus:latest` and `victoriametrics/victoria-metrics:latest`
  containers, actually ingested over `remote_write`, actually queried over
  HTTP. What is synthetic there is only the data, which is the *same* data the
  in-process sweep uses. What is *not* modelled is label cardinality: one
  metric with one distinguishing label is enough to ask the question, and a
  realistic label space would change the index cost these numbers include.
- **Queried keys** are always the head of the Zipf distribution -- the heavy
  hitters a top-k query would actually produce, and the regime
  `rangeEstimateBreakEven` is written for. Cold keys cost the same to
  *estimate*, so this affects which crossover a real deployment sees, not the
  per-estimate cost.

## Design notes worth knowing before extending this

- **Retention must cover the whole trace.** Every self-mending-backed
  policy (`policy.RunSelfMending`) needs `SelfMendingConfig.Retain` to
  exceed the trace's total window count (`harness.Config.retain()` handles
  this automatically for anything going through the harness). Querying a
  range that outlived retention doesn't error -- `MergeRange` happily merges
  whatever's still retained -- so an under-sized `Retain` looks exactly like
  a real accuracy bug rather than a config mistake. `TumblingWindowManager`
  doesn't expose a public full-coverage check (`LookUp`/`covers`) the way
  its `SelfMendingSketches` sibling does, which is why this package prefers
  "just retain everything" over trying to detect partial coverage itself.
- **One manager per series, not one shared manager.** `AdaptPolicy` carries
  no series identity, so a single `TumblingWindowManager` holding every
  series would apply the exact same policy *value* to all of them -- fine
  for Self-MeNDing's default, but not for the true-error controller, which is
  bound to one specific series and needs a private manager reference to query
  back into. The fixed-sized baseline has its own plain-CMS window driver.
- **SCREAM is separate and per series.** Each series has an independent
  fixed threshold and `WindowPolicy`; Equation 5 receives the complete
  detected set above that threshold. It is not scored as generic point-query
  error, but it is scored on true top-k and threshold-HH metrics. No capacity
  moves between series.
- **IMC21 is batch-only.** It uses an ordinary fixed-width CMS and scans the
  merged query range's first counter row at query time. It does not resize the
  next window or claim to provide Self-MeNDing's insertion-time signal.
