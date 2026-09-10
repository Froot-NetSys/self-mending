# Method evaluation

Reproduce from the repository root:

```bash
RUN_METHOD_EVAL=1 EVAL_N=1000000 EVAL_SUPPORT=1000000 EVAL_ZIPF_S=1.5 EVAL_COLUMNS=1024,2048,4096,8192 EVAL_SUBSKETCHES=2,4,8 EVAL_OUTPUT_DIR=docs/evaluation go test -run '^TestMethodEvaluation$' -v -count=1
```

The workload is a deterministic Zipf stream (seed 645235432), sweeping 2, 4, and 8 sub-sketches at four total column budgets with identical hash/split seeds. Memory usage is the average post-GC memory retained by each active sketch, measured across 32 simultaneously live sketches. It is useful for relative comparison and can vary by Go version and host; it does not represent peak process RSS.

## Figure labels

- `fixed-cms`: one conventional fixed-size CMS using the same total-column budget, without unseen-error probing. It appears only in the accuracy-memory figure.
- `cyclic-next`: separate sub-sketch CMSes; an update to sub-sketch i probes (i+1) mod N.
- `random-other`: separate sub-sketch CMSes; each update reproducibly probes a randomly selected non-owning sub-sketch (`ProbeRandomOther`).
- `scaled-*`: the corresponding multi-sub-sketch method with insertion-count-weighted aggregation of each target sub-sketch's unseen-error mean. Point estimates are unchanged.
- `paired`: sub-sketches stored in two-lane interleaved pairs; each update probes its paired partner.
- `cyclic-interleaved`: all sub-sketch lanes share one interleaved backing; each update probes the next cyclic lane.
- `round-robin-interleaved`: all lanes share one interleaved backing; successive updates from a source rotate through every other lane.
- `random-column (no subsketch, Ting's)`: a single CMS that probes a random non-key column in each row. It has no sub-sketch aggregation to scale and is distinct from `random-other`.

![Accuracy versus memory](accuracy-memory.svg)

![Unseen-error calibration](unseen-error.svg)

Raw data: [results.csv](results.csv).

Each `scaled-*` method has the same point-estimate path as its unscaled counterpart; only unseen-error aggregation differs. In this run, the closest multiplicative unseen-error calibration was `scaled-random-other` with 8 sub-sketches at 2048 total columns (estimate/actual 1.0021).
