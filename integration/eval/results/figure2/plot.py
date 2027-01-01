#!/usr/bin/env python3
"""Renders Figure 2 (multi-window query latency) from figure2.csv.

Reads the raw per-(baseline, windows, keys, width_diff) rows the `figure2`
CLI writes and reduces them to three PNG figures, one per axis the
evaluation plan asks to vary, plus one markdown table.

Run from the repo root: python3 eval/results/figure2/plot.py
"""
import pandas as pd
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

HERE = "eval/results/figure2"
CSV = f"{HERE}/figure2.csv"

BASELINE_ORDER = ["virtual-expansion", "physical-expansion", "independent-queries", "range-estimate"]
BASELINE_STYLE = {
    "virtual-expansion":   dict(color="#1b7a3d", marker="o"),
    "physical-expansion":  dict(color="#b2601f", marker="s"),
    "independent-queries": dict(color="#1f6fb2", marker="^"),
    "range-estimate":      dict(color="#888888", marker="D"),
}

df = pd.read_csv(CSV)
# min_total_ns is the noise-robust reading (see Row's own doc: timing can
# only be inflated by interference, never deflated), used throughout.

WIDTH_DIFFS = sorted(df["width_diff"].unique())
WINDOWS = sorted(df["windows"].unique())
KEYS = sorted(df["keys"].unique())
FIXED_KEYS = 64   # a representative middle key count for the windows-axis figure
FIXED_WINDOWS = 16  # the largest window count, where amortisation differences are clearest


def new_faceted_axes(n, w=5.2, h=4.4):
    fig, axes = plt.subplots(1, n, figsize=(w * n, h), sharey=True)
    if n == 1:
        axes = [axes]
    return fig, axes


def plot_vs_windows(out_path):
    fig, axes = new_faceted_axes(len(WIDTH_DIFFS))
    for ax, wd in zip(axes, WIDTH_DIFFS):
        sub = df[(df.width_diff == wd) & (df["keys"] == FIXED_KEYS)]  # df.keys is DataFrame.keys(), not the column -- must use bracket access
        for b in BASELINE_ORDER:
            p = sub[sub.baseline == b].sort_values("windows")
            if p.empty:
                continue
            st = BASELINE_STYLE[b]
            ax.plot(p["windows"], p["min_total_ns"], label=b, color=st["color"], marker=st["marker"],
                     linewidth=1.8, markersize=5)
        ax.set_title(f"width_diff = {wd}" + (" (uniform)" if wd == 0 else ""))
        ax.set_xlabel("queried windows")
        ax.set_yscale("log")
        ax.set_xticks(WINDOWS)
        ax.grid(True, alpha=0.3)
    axes[0].set_ylabel(f"min total latency, ns (keys={FIXED_KEYS})")
    axes[-1].legend(loc="upper left", fontsize=8)
    fig.suptitle("Figure 2a: query latency vs. number of queried windows")
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


def plot_vs_keys(out_path):
    fig, axes = new_faceted_axes(len(WIDTH_DIFFS))
    for ax, wd in zip(axes, WIDTH_DIFFS):
        sub = df[(df.width_diff == wd) & (df.windows == FIXED_WINDOWS)]
        for b in BASELINE_ORDER:
            p = sub[sub.baseline == b].sort_values("keys")
            if p.empty:
                continue
            st = BASELINE_STYLE[b]
            ax.plot(p["keys"], p["min_total_ns"], label=b, color=st["color"], marker=st["marker"],
                     linewidth=1.8, markersize=5)
        ax.set_title(f"width_diff = {wd}" + (" (uniform)" if wd == 0 else ""))
        ax.set_xlabel("queried keys")
        ax.set_xscale("log")
        ax.set_yscale("log")
        ax.grid(True, alpha=0.3)
    axes[0].set_ylabel(f"min total latency, ns (windows={FIXED_WINDOWS})")
    axes[-1].legend(loc="upper left", fontsize=8)
    fig.suptitle("Figure 2b: query latency vs. number of queried keys -- the merge/no-merge crossover")
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


def plot_speedup_vs_width(out_path):
    fig, axes = new_faceted_axes(len(WINDOWS), w=4.6)
    piv = df.pivot_table(index=["windows", "keys", "width_diff"], columns="baseline", values="min_total_ns")
    for ax, w in zip(axes, WINDOWS):
        sub = piv.xs(w, level="windows").reset_index()
        sub = sub[sub["keys"] == FIXED_KEYS].sort_values("width_diff")
        if sub.empty or "virtual-expansion" not in sub or "physical-expansion" not in sub:
            continue
        speedup = sub["physical-expansion"] / sub["virtual-expansion"]
        ax.plot(sub["width_diff"], speedup, color="#1b7a3d", marker="o", linewidth=1.8, markersize=5)
        ax.axhline(1.0, color="#888888", linewidth=1, linestyle="--")
        ax.set_title(f"windows = {w}")
        ax.set_xlabel("width_diff")
        ax.grid(True, alpha=0.3)
    axes[0].set_ylabel(f"physical / virtual speedup (keys={FIXED_KEYS})")
    fig.suptitle("Figure 2c: virtual-expansion speedup over physical-expansion vs. width spread")
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


plot_vs_windows(f"{HERE}/fig2a_latency_vs_windows.png")
plot_vs_keys(f"{HERE}/fig2b_latency_vs_keys.png")
plot_speedup_vs_width(f"{HERE}/fig2c_virtual_speedup_vs_width.png")


def write_table(wd, out_path):
    sub = df[df.width_diff == wd].copy()
    sub["baseline"] = pd.Categorical(sub["baseline"], BASELINE_ORDER)
    sub = sub.sort_values(["baseline", "windows", "keys"])
    cols = ["baseline", "windows", "keys", "min_total_ns", "total_ns", "merge_ns", "score_ns", "free_ns"]
    lines = [f"### width_diff = {wd}" + (" (uniform CMS merge)" if wd == 0 else "") + "\n",
             "| baseline | windows | keys | min_total_ns | mean_total_ns | merge_ns | score_ns | free_ns |",
             "|---|---:|---:|---:|---:|---:|---:|---:|"]
    for _, r in sub[cols].iterrows():
        lines.append(
            f"| {r['baseline']} | {int(r['windows'])} | {int(r['keys'])} | {r['min_total_ns']:.0f} | "
            f"{r['total_ns']:.0f} | {r['merge_ns']:.0f} | {r['score_ns']:.0f} | {r['free_ns']:.0f} |"
        )
    with open(out_path, "a") as f:
        f.write("\n".join(lines) + "\n\n")


table_path = f"{HERE}/figure2_tables.md"
with open(table_path, "w") as f:
    f.write("# Figure 2 -- multi-window query latency, summary tables\n\n")
    f.write("Every (baseline, windows, keys, width_diff) point from `figure2.csv`, in full "
            "(not averaged -- each row is already a 20-repetition reduction). "
            "`width_diff = 0` is the plan's \"Uniform CMS merge\" condition.\n\n")
for wd in WIDTH_DIFFS:
    write_table(wd, table_path)
print(f"wrote {table_path}")
