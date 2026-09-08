# baselines

Reference implementations of *other* systems' sketch-sizing/allocation
strategies, kept alongside `self-mending` so its own evaluation can compare
against them directly (same language, same repo, apples-to-apples memory
accounting) rather than re-implementing self-mending's controller inside a
foreign codebase.

Each baseline gets its own subdirectory and is a self-contained Go package
under this module (`github.com/froot-netsys/self-mending/baselines/<name>`),
independent of `self_mending`'s own sketch machinery — the whole point of a
baseline is that it's a *different* system, so it does not import or extend
the root package.

| Baseline | Category | Status |
|---|---|---|
| [`scream/`](scream/) | adjusting sketch size (per-series SCREAM HH-precision feedback) | implemented |
| [`imc21/`](imc21/) | posterior batch Count-Min error bound (IMC 2021 Algorithm 1) | implemented |

See each subdirectory's own README/doc.go for what it implements, what it
simplifies relative to the original, and why.
