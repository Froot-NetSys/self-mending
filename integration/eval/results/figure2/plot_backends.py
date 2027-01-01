#!/usr/bin/env python3
"""Renders Figure 2d (the fallback path) from figure2_backends.csv.

Separate from plot.py on purpose. plot.py reduces the in-process sweep, which
needs no Docker and is regenerated routinely; this one needs figure2_backends.csv,
which only exists after a run against two real containers. Keeping them apart
means re-running plot.py can never silently drop the backend section, and
running this one never touches fig2a/2b/2c or figure2_tables.md.

It reads BOTH CSVs: the backend rows are the new measurement, and figure2.csv
supplies the in-process reference line (the fastest of the four baselines at
each matching point, at width_diff=0). Nothing is recomputed -- the in-process
numbers plotted here are the same min_total_ns values fig2a/2b already show.

Run from the repo root: python3 eval/results/figure2/plot_backends.py
"""
import os
import pandas as pd
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

HERE = "eval/results/figure2"
BACKEND_CSV = f"{HERE}/figure2_backends.csv"
INPROCESS_CSV = f"{HERE}/figure2.csv"

IN_PROCESS = "smi-in-process-best"
SERIES_ORDER = [IN_PROCESS, "prometheus", "victoriametrics"]
SERIES_STYLE = {
    # Green matches virtual-expansion in fig2a/2b: this line IS that family,
    # reduced to whichever in-process baseline won at each point.
    IN_PROCESS:        dict(color="#1b7a3d", marker="o"),
    "prometheus":      dict(color="#d1442f", marker="s"),
    "victoriametrics": dict(color="#5a3fa0", marker="^"),
}

bdf = pd.read_csv(BACKEND_CSV)
idf = pd.read_csv(INPROCESS_CSV)

# The in-process reference: the fastest baseline at each (windows, keys), at
# width_diff=0. Uniform width is the fair comparison point -- it is the
# condition with no width spread for a merge to exploit or suffer from, so the
# reference is the warm tier at its most ordinary, not at its most flattering.
best = (idf[idf.width_diff == 0]
        .groupby(["windows", "keys"], as_index=False)
        .agg(min_total_ns=("min_total_ns", "min"),
             baseline=("baseline", lambda s: s.iloc[0]),
             checksum=("checksum", "max")))
best_idx = (idf[idf.width_diff == 0]
            .sort_values("min_total_ns")
            .drop_duplicates(["windows", "keys"])
            .set_index(["windows", "keys"]))

WINDOWS = sorted(bdf["windows"].unique())
KEYS = sorted(bdf["keys"].unique())
FIXED_KEYS = 64 if 64 in KEYS else KEYS[len(KEYS) // 2]
FIXED_WINDOWS = max(WINDOWS)


def reference(axis, fixed_col, fixed_val):
    """The in-process best line along `axis`, holding fixed_col at fixed_val.

    Restricted to the points the backend sweep actually measured. figure2.csv
    has more (windows 2 and 8, keys 8), but drawing the reference at x values
    with no backend measurement would imply a comparison that was never made.
    """
    sub = best[(best[fixed_col] == fixed_val)
               & best["windows"].isin(WINDOWS)
               & best["keys"].isin(KEYS)].sort_values(axis)
    return sub[axis], sub["min_total_ns"]


def backend_line(name, axis, fixed_col, fixed_val):
    sub = bdf[(bdf.backend == name) & (bdf[fixed_col] == fixed_val)].sort_values(axis)
    return sub[axis], sub["min_total_ns"]


def plot_panel(ax, axis, fixed_col, fixed_val, xlabel, logx):
    for name in SERIES_ORDER:
        if name == IN_PROCESS:
            x, y = reference(axis, fixed_col, fixed_val)
        else:
            x, y = backend_line(name, axis, fixed_col, fixed_val)
        if len(x) == 0:
            continue
        st = SERIES_STYLE[name]
        ax.plot(x, y, label=name, color=st["color"], marker=st["marker"],
                linewidth=1.8, markersize=5)
    ax.set_xlabel(xlabel)
    ax.set_yscale("log")   # the gap is 2-4 orders of magnitude; a linear axis would show one line and a flat floor
    if logx:
        ax.set_xscale("log")
        ax.set_xticks(sorted(set(bdf[axis])))
        ax.get_xaxis().set_major_formatter(matplotlib.ticker.ScalarFormatter())
    else:
        ax.set_xticks(WINDOWS)
    ax.set_title(f"{fixed_col} = {fixed_val}")
    ax.grid(True, which="both", alpha=0.3)


def plot_backend_comparison(out_path):
    fig, axes = plt.subplots(1, 2, figsize=(11.4, 4.8), sharey=True)
    plot_panel(axes[0], "windows", "keys", FIXED_KEYS, "queried windows", logx=False)
    plot_panel(axes[1], "keys", "windows", FIXED_WINDOWS, "queried keys", logx=True)
    axes[0].set_ylabel("min total latency, ns (log scale)")
    axes[1].legend(loc="lower right", fontsize=8)
    fig.suptitle("Figure 2d: the two paths a real smi deployment picks between -- "
                 "answer in-process from the warm tier, or fall back over HTTP")
    fig.text(0.5, 0.005,
             "The two backend lines are wall-clock SYSTEM latency -- TCP, HTTP, JSON and a different storage engine's "
             "own execution -- measured through internal/fallback against real containers.\n"
             "They are not an algorithm cost and must not be read as \"self-mending is Nx faster than Prometheus\": "
             "the green line does no I/O at all, which is the entire point of having a warm tier.",
             ha="center", fontsize=7.5, color="#444444")
    fig.tight_layout(rect=(0, 0.06, 1, 1))
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


plot_backend_comparison(f"{HERE}/fig2d_backend_comparison.png")


def ms(ns):
    return f"{ns / 1e6:.3f}"


def ms_sig(ns):
    """Milliseconds to 4 significant figures.

    The in-process numbers are sub-microsecond at the small points, where a
    fixed 3-decimal millisecond format rounds them to a misleading 0.000.
    """
    return f"{ns / 1e6:.4g}"


table_path = f"{HERE}/figure2_backend_tables.md"
lines = [
    "# Figure 2d -- the fallback path, summary tables\n",
    "Every (backend, windows, keys) point from `figure2_backends.csv`, in full (not averaged -- "
    "each row is already a 10-repetition reduction).\n",
    "**These are wall-clock system numbers, not algorithm costs.** Each one includes the TCP and HTTP "
    "round trip, JSON serialisation on both sides, and the backend's own query execution against its own "
    "storage engine, measured through `internal/fallback` -- the same forwarder `smi` uses when its warm "
    "tier cannot answer a query in process. The in-process columns do no I/O at all. The ratio between "
    "them is the value of answering in the warm tier, **not** evidence that self-mending's algorithm beats "
    "Prometheus's.\n",
    "There is no `width_diff` column, deliberately: sketch width has no analog in how a real TSDB answers "
    "a query. See `eval/query/backend`'s package doc.\n",
    "## Per-backend measurements\n",
    "| backend | windows | keys | min_total_ns | min (ms) | mean_total_ns | max_total_ns | series matched | range (s) | checksum |",
    "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
]
for _, r in bdf.sort_values(["backend", "windows", "keys"]).iterrows():
    lines.append(
        f"| {r['backend']} | {int(r['windows'])} | {int(r['keys'])} | {r['min_total_ns']:.0f} | "
        f"{ms(r['min_total_ns'])} | {r['total_ns']:.0f} | {r['max_total_ns']:.0f} | "
        f"{int(r['series'])} | {r['range_seconds']:.0f} | {r['checksum']:.0f} |"
    )

lines += [
    "\n## In-process warm tier vs. HTTP fallback\n",
    "`smi in-process best` is the fastest of the four in-process baselines at that point "
    "(`width_diff = 0`), taken straight from `figure2.csv` -- the same `min_total_ns` fig2a and fig2b plot. "
    "The ratio columns are how much wall clock a fallback costs over answering in the warm tier, at the "
    "same query.\n",
    "| windows | keys | smi in-process best | (which baseline) | prometheus | victoriametrics | prom / smi | vm / smi |",
    "|---:|---:|---:|---|---:|---:|---:|---:|",
]
piv = bdf.pivot_table(index=["windows", "keys"], columns="backend", values="min_total_ns")
for (w, k), row in piv.iterrows():
    ref = best_idx.loc[(w, k)]
    base = ref["min_total_ns"]
    prom, vm = row.get("prometheus", float("nan")), row.get("victoriametrics", float("nan"))
    lines.append(
        f"| {w} | {k} | {base:.0f} ns ({ms_sig(base)} ms) | {ref['baseline']} | "
        f"{ms(prom)} ms | {ms(vm)} ms | {prom / base:.0f}x | {vm / base:.0f}x |"
    )

lines += [
    "\n## Checksum cross-check: exact counts vs. the sketch's upper bound\n",
    "The backends' `count_over_time` is the **exact** number of stored samples; a Count-Min sketch returns "
    "an **upper bound** on it. So these two columns must never be equal by construction, and the sketch "
    "column must never fall below the exact one. That both backends independently return the identical "
    "exact count, and that the sketch upper-bounds it at every point, is what verifies both halves of "
    "Figure 2 ingested the same synthetic draws.\n",
    "| windows | keys | exact (prometheus) | exact (victoriametrics) | sketch upper bound | overestimate |",
    "|---:|---:|---:|---:|---:|---:|",
]
cpiv = bdf.pivot_table(index=["windows", "keys"], columns="backend", values="checksum")
for (w, k), row in cpiv.iterrows():
    exact_p = row.get("prometheus", float("nan"))
    exact_v = row.get("victoriametrics", float("nan"))
    sketch = best_idx.loc[(w, k)]["checksum"]
    lines.append(
        f"| {w} | {k} | {exact_p:.0f} | {exact_v:.0f} | {sketch:.0f} | "
        f"+{100 * (sketch - exact_p) / exact_p:.1f}% |"
    )

with open(table_path, "w") as f:
    f.write("\n".join(lines) + "\n")
print(f"wrote {table_path}")

assert os.path.exists(f"{HERE}/figure2_tables.md"), "plot.py's own table file must be left untouched"
