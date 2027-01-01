#!/usr/bin/env python3
"""Renders Figure 1 (accuracy-memory tradeoff) from figure1.csv.

Reads the raw per-(policy, budget, series, query-window-count, endpoint) rows
the `figure1` CLI writes and renders:
  - three PNG figures (frequency error, top-k error, top-k precision/recall,
    each plotted against the exact total memory at that query endpoint),
    faceted by query range size, and
  - one markdown table per query range size at the terminal endpoint.

Run from the repo root: python3 eval/results/figure1/plot.py
"""
import pandas as pd
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

HERE = "eval/results/figure1"
CSV = f"{HERE}/figure1.csv"
COUNTER_BYTES = 8
KIB_BYTES = 1024

POINT_POLICY_ORDER = ["self-mending", "fixed-sized", "true-error", "imc21"]
TOPK_POLICY_ORDER = ["self-mending", "fixed-sized", "true-error", "imc21", "scream"]
POLICY_STYLE = {
    "self-mending": dict(color="#1b7a3d", marker="o"),
    "fixed-sized":  dict(color="#888888", marker="s"),
    "true-error":   dict(color="#1f6fb2", marker="^"),
    "imc21":        dict(color="#7a4ca5", marker="P"),
    "scream":       dict(color="#b2601f", marker="D"),
}

df = pd.read_csv(CSV)
if df["series"].nunique() != 1:
    raise ValueError("Figure 1 requires exactly one series; regenerate the CSV with -series 1")
hh_targets = df["hh_precision_target"].dropna().unique()
if len(hh_targets) != 1:
    raise ValueError(f"expected one shared HH precision target, got {hh_targets}")
HH_PRECISION_TARGET = float(hh_targets[0])

# Keep every rolling endpoint as its own observed operating point. In
# particular, do not independently average adaptive memory and error across
# time: that would manufacture a (memory, error) pair that never occurred.
topk_df = df[df["task"] == "top-k"].copy()
topk_df["query_memory_kib"] = topk_df["total_memory"] * COUNTER_BYTES / KIB_BYTES
topk_df["peak_memory_kib"] = topk_df["peak_memory"] * COUNTER_BYTES / KIB_BYTES

qw_values = sorted(topk_df["query_windows"].unique())


def connect_endpoint_trajectories(ax, points, metric, color, linestyle="-"):
    """Connect endpoints within one policy/budget run, never across budgets."""
    for _, run in points.groupby("budget", sort=True):
        run = run.sort_values("query_end_window")
        if len(run) > 1:
            ax.plot(run["query_memory_kib"], run[metric], color=color,
                    linestyle=linestyle, linewidth=0.9, alpha=0.4, zorder=1)


def plot_metric(metric, ylabel, title, out_path, policies, logy=False):
    fig, axes = plt.subplots(1, len(qw_values), figsize=(5.2 * len(qw_values), 4.4), sharey=not logy)
    if len(qw_values) == 1:
        axes = [axes]
    for ax, qw in zip(axes, qw_values):
        sub = topk_df[topk_df["query_windows"] == qw]
        for policy in policies:
            p = sub[sub["policy"] == policy].sort_values("query_memory_kib")
            if p.empty:
                continue
            style = POLICY_STYLE[policy]
            connect_endpoint_trajectories(ax, p, metric, style["color"])
            ax.scatter(p["query_memory_kib"], p[metric], label=policy,
                       color=style["color"], marker=style["marker"], s=28,
                       alpha=0.65, zorder=2)
        ax.set_title(f"query range = {qw} window(s)")
        ax.set_xlabel("total CMS counter memory of queried windows (KiB; 8 B/counter)")
        ax.set_xscale("log")
        if logy:
            ax.set_yscale("log")
        ax.grid(True, alpha=0.3)
    axes[0].set_ylabel(ylabel)
    axes[-1].legend(loc="best", fontsize=9)
    fig.suptitle(title)
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


plot_metric("freq_error", "mean frequency-estimation error (lower is better)", "Figure 1a: frequency error vs. memory",
            f"{HERE}/fig1a_freq_error.png", POINT_POLICY_ORDER, logy=True)
plot_metric("topk_error", "mean top-k frequency error (lower is better)", "Figure 1b: top-k error vs. memory",
            f"{HERE}/fig1b_topk_error.png", TOPK_POLICY_ORDER, logy=True)


def plot_precision_recall(out_path):
    fig, axes = plt.subplots(1, len(qw_values), figsize=(5.2 * len(qw_values), 4.4), sharey=True)
    if len(qw_values) == 1:
        axes = [axes]
    for ax, qw in zip(axes, qw_values):
        sub = topk_df[topk_df["query_windows"] == qw]
        for policy in TOPK_POLICY_ORDER:
            p = sub[sub["policy"] == policy].sort_values("query_memory_kib")
            if p.empty:
                continue
            style = POLICY_STYLE[policy]
            connect_endpoint_trajectories(ax, p, "topk_precision", style["color"])
            connect_endpoint_trajectories(ax, p, "topk_recall", style["color"], linestyle="--")
            ax.scatter(p["query_memory_kib"], p["topk_precision"], label=f"{policy} (precision)",
                       color=style["color"], marker=style["marker"], s=28,
                       alpha=0.65, zorder=2)
            ax.scatter(p["query_memory_kib"], p["topk_recall"], label=f"{policy} (recall)",
                       edgecolors=style["color"], facecolors="none", marker=style["marker"],
                       s=38, alpha=0.8, zorder=3)
        ax.set_title(f"query range = {qw} window(s)")
        ax.set_xlabel("total CMS counter memory of queried windows (KiB; 8 B/counter)")
        ax.set_xscale("log")
        ax.set_ylim(-0.05, 1.05)
        ax.grid(True, alpha=0.3)
    axes[0].set_ylabel("top-k precision / recall (higher is better)")
    axes[-1].legend(loc="lower right", fontsize=7, ncol=1)
    fig.suptitle("Figure 1c: top-k precision/recall vs. memory")
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


plot_precision_recall(f"{HERE}/fig1c_topk_precision_recall.png")


def plot_hh_comparison(out_path, policies, metric, title):
    hh = df[df["task"] == "threshold-hh"].copy()
    hh["query_memory_kib"] = hh["total_memory"] * COUNTER_BYTES / KIB_BYTES
    fig, axes = plt.subplots(1, len(qw_values), figsize=(5.2 * len(qw_values), 4.4), sharey=True)
    if len(qw_values) == 1:
        axes = [axes]
    for ax, qw in zip(axes, qw_values):
        sub = hh[hh["query_windows"] == qw]
        for policy in policies:
            p = sub[sub["policy"] == policy].sort_values("query_memory_kib")
            if p.empty:
                continue
            style = POLICY_STYLE[policy]
            connect_endpoint_trajectories(ax, p, metric, style["color"])
            ax.scatter(p["query_memory_kib"], p[metric], color=style["color"],
                       marker=style["marker"], label=policy, s=28, alpha=0.65, zorder=2)
        ax.set_title(f"query range = {qw} window(s)")
        ax.set_xlabel("total CMS counter memory of queried windows (KiB; 8 B/counter)")
        ax.set_xscale("log")
        ax.set_ylim(-0.05, 1.05)
        ax.grid(True, alpha=0.3)
        if metric == "hh_precision":
            ax.axhline(HH_PRECISION_TARGET, color="black", linestyle=":", linewidth=1.5,
                       label=f"shared target = {HH_PRECISION_TARGET:.2f}")
    label = "precision" if metric == "hh_precision" else "recall"
    axes[0].set_ylabel(f"fixed-threshold HH {label} (higher is better)")
    axes[-1].legend(fontsize=6)
    fig.suptitle(title)
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)


plot_hh_comparison(
    f"{HERE}/fig1d_scream_vs_self_mending_hh_precision.png",
    ["self-mending", "scream"],
    "hh_precision",
    "Figure 1d: Self-MeNDing vs. SCREAM HH precision",
)
plot_hh_comparison(
    f"{HERE}/fig1e_scream_vs_self_mending_hh_recall.png",
    ["self-mending", "scream"],
    "hh_recall",
    "Figure 1e: Self-MeNDing vs. SCREAM HH recall",
)
plot_hh_comparison(
    f"{HERE}/fig1f_hh_precision.png",
    list(POLICY_STYLE),
    "hh_precision",
    "Figure 1f: all-policy threshold-HH precision",
)
plot_hh_comparison(
    f"{HERE}/fig1g_hh_recall.png",
    list(POLICY_STYLE),
    "hh_recall",
    "Figure 1g: all-policy threshold-HH recall",
)


def plot_candidate_cost(out_path):
    # peak_* is a whole-run total repeated on every query row. Select each
    # policy/budget run once; averaging repeated values is unnecessary and
    # obscures that these are exact run totals.
    hh = (df[df["task"] == "threshold-hh"]
          .drop_duplicates(["policy", "budget", "peak_memory", "peak_candidate_entries"])
          .copy())
    hh["peak_memory_kib"] = hh["peak_memory"] * COUNTER_BYTES / KIB_BYTES
    fig, ax = plt.subplots(figsize=(6.2, 4.4))
    for policy in POLICY_STYLE:
        p = hh[hh["policy"] == policy].sort_values("peak_memory_kib")
        if not p.empty:
            style = POLICY_STYLE[policy]
            ax.plot(p["peak_memory_kib"], p["peak_candidate_entries"], color=style["color"], marker=style["marker"], label=policy)
    ax.set_xlabel("total peak live CMS counter memory (KiB; 8 B/counter)")
    ax.set_xscale("log")
    ax.set_ylabel("peak live candidate/heap entries (lower is better)")
    ax.grid(True, alpha=0.3)
    ax.legend()
    fig.suptitle("Figure 1h: auxiliary HH candidate cost")
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)


plot_candidate_cost(f"{HERE}/fig1h_hh_candidate_entries.png")


# Time-domain view at the central epsilon=5% starting configuration. A
# one-window query makes each point correspond exactly to one closed
# measurement period. SCREAM's point is therefore a period-end batch result,
# consistent with its Equation 5 estimator and next-period controller.
TIME_BUDGET = 56
time_targets = topk_df[topk_df["budget"] == TIME_BUDGET]["relative_error_target"].unique()
if len(time_targets) != 1:
    raise ValueError(f"expected one relative-error target for budget {TIME_BUDGET}, got {time_targets}")
TARGET_EPSILON = float(time_targets[0])


def plot_error_over_time(metric, ylabel, title, out_path, policies, relative=False):
    timed = topk_df[(topk_df["budget"] == TIME_BUDGET) & (topk_df["query_windows"] == 1)]
    fig, ax = plt.subplots(figsize=(9.0, 4.6))
    for policy in policies:
        p = timed[timed["policy"] == policy].sort_values("query_end_window")
        if p.empty:
            continue
        style = POLICY_STYLE[policy]
        ax.plot(p["query_end_window"], p[metric],
                color=style["color"], linewidth=1.7, label=policy)
    if relative:
        ax.axhline(TARGET_EPSILON, color="black", linestyle=":", linewidth=1.6,
                   label=f"shared relative-error target = {TARGET_EPSILON:.1%}")
    else:
        targets = timed[["query_end_window", "total_count"]].drop_duplicates("query_end_window")
        ax.plot(targets["query_end_window"],
                TARGET_EPSILON * targets["total_count"], color="black", linestyle=":",
                linewidth=1.6, label=f"{TARGET_EPSILON:.1%} x window total-count target")
    ax.set_xlabel("tumbling-window end index")
    ax.set_ylabel(ylabel)
    ax.grid(True, alpha=0.3)
    ax.legend(fontsize=8, ncol=2)
    fig.suptitle(title)
    fig.tight_layout()
    fig.savefig(out_path, dpi=150)
    plt.close(fig)
    print(f"wrote {out_path}")


plot_error_over_time(
    "freq_error", "mean point-query absolute error (count; lower is better)",
    "Figure 1i: general point-query error over time (initial epsilon = 5%)",
    f"{HERE}/fig1i_freq_error_over_time.png", POINT_POLICY_ORDER,
)
plot_error_over_time(
    "freq_relative_error", "mean point-query error / window total count (lower is better)",
    "Figure 1j: general point-query relative error over time",
    f"{HERE}/fig1j_freq_relative_error_over_time.png", POINT_POLICY_ORDER, relative=True,
)
plot_error_over_time(
    "topk_error", "mean true-top-k absolute error (count; lower is better)",
    "Figure 1k: top-k/heavy-hitter error over time (SCREAM is period-end batch)",
    f"{HERE}/fig1k_topk_error_over_time.png", TOPK_POLICY_ORDER,
)
plot_error_over_time(
    "topk_relative_error", "mean true-top-k error / window total count (lower is better)",
    "Figure 1l: top-k/heavy-hitter relative error over time (SCREAM is period-end batch)",
    f"{HERE}/fig1l_topk_relative_error_over_time.png", TOPK_POLICY_ORDER, relative=True,
)


def write_table(qw, out_path):
    terminal_endpoint = int(topk_df[topk_df["query_windows"] == qw]["query_end_window"].max())
    sub = topk_df[(topk_df["query_windows"] == qw) &
                  (topk_df["query_end_window"] == terminal_endpoint)].copy()
    sub["policy"] = pd.Categorical(sub["policy"], TOPK_POLICY_ORDER)
    sub = sub.sort_values(["policy", "budget"])
    cols = ["policy", "budget", "relative_error_target", "hh_precision_target", "query_end_window", "freq_error", "freq_relative_error", "topk_error", "topk_relative_error", "topk_precision", "topk_recall", "query_memory_kib", "peak_memory_kib"]
    lines = [f"### Query range = {qw} window(s), terminal endpoint = {terminal_endpoint}\n",
             "| policy | width_cap | relative_error_target | HH_precision_target | endpoint | freq_error | freq_rel_error | topk_error | topk_rel_error | topk_precision | topk_recall | total_query_memory_KiB | total_peak_memory_KiB |",
             "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    for _, r in sub[cols].iterrows():
        lines.append(
            f"| {r['policy']} | {int(r['budget'])} | {r['relative_error_target']:.4f} | {r['hh_precision_target']:.2f} | "
            f"{int(r['query_end_window'])} | {r['freq_error']:.2f} | {r['freq_relative_error']:.3e} | "
            f"{r['topk_error']:.2f} | {r['topk_relative_error']:.4f} | "
            f"{r['topk_precision']:.3f} | {r['topk_recall']:.3f} | {r['query_memory_kib']:.2f} | {r['peak_memory_kib']:.2f} |"
        )
    with open(out_path, "a") as f:
        f.write("\n".join(lines) + "\n\n")


table_path = f"{HERE}/figure1_tables.md"
with open(table_path, "w") as f:
    f.write("# Figure 1 -- accuracy-memory tradeoff, summary tables\n\n")
    f.write("Exact single-series results at the terminal rolling query endpoint for each "
            "(policy, budget, query-window-count). No memory or accuracy values are averaged or median-reduced "
            "across endpoints. Every endpoint is plotted in the figures and retained in `figure1.csv`. "
            "SCREAM's separate threshold-HH rows are in the raw CSV.\n\n")
for qw in qw_values:
    write_table(qw, table_path)
print(f"wrote {table_path}")
