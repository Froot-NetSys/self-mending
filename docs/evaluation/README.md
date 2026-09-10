# Method evaluation

Reproduce from the repository root:

```bash
RUN_METHOD_EVAL=1 EVAL_N=1000000 EVAL_SUPPORT=1000000 EVAL_ZIPF_S=1.5 EVAL_COLUMNS=512,1024,2048,4096 EVAL_OUTPUT_DIR=docs/evaluation go test -run '^TestMethodEvaluation$' -v -count=1
```

The workload is a deterministic Zipf stream (seed 645235432), with four sub-sketches and identical hash/split seeds. Memory usage is the average post-GC memory retained by each active sketch, measured across 32 simultaneously live sketches. It is useful for relative comparison and can vary by Go version and host; it does not represent peak process RSS.

## Figure labels

- `cyclic-next`: separate sub-sketch CMSes; an update to sub-sketch i probes (i+1) mod N.
- `random-other`: separate sub-sketch CMSes; each update reproducibly probes a randomly selected non-owning sub-sketch (`ProbeRandomOther`).
- `scaled-cyclic`: the cyclic-next sketch with insertion-count-weighted aggregation of each target sub-sketch's unseen-error mean. Its point estimates are unchanged.
- `paired`: sub-sketches stored in two-lane interleaved pairs; each update probes its paired partner.
- `cyclic-interleaved`: all sub-sketch lanes share one interleaved backing; each update probes the next cyclic lane.
- `round-robin-interleaved`: all lanes share one interleaved backing; successive updates from a source rotate through every other lane.
- `random-column`: a single CMS that probes a random non-key column in each row. This is distinct from `random-other`, which selects another sub-sketch.

![Accuracy versus memory](accuracy-memory.svg)

![Unseen-error calibration](unseen-error.svg)

Raw data: [results.csv](results.csv).

The sub-sketch methods have the same point-estimate accuracy at a fixed total column count because probing changes only the error signal, not the routed update. `scaled-cyclic` likewise has the same point-estimate path as `cyclic-next`; it differs only in unseen-error aggregation. In this run, the closest multiplicative unseen-error calibration was `scaled-cyclic` at 512 columns (estimate/actual 1.0103).
