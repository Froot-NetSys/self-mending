"""End-to-end figures for one controller and one relative target T.

  e2e_overtime  (figure*): columns = datasets; rows = true-key mean relative error (with T) and memory per 1-min window
  e2e_tradeoff  (figure*): rows = W (1 and 30 min), columns = datasets; p95 of the mean relative error vs memory per window
  e2e_latency   (column):  live query latency p50 (bar) and p99 (whisker) per W
  e2e_ingest    (column):  live preload ingest rate on the real traces, ratio to the worst-case CMS
  e2e_error_vs_windows (figure*): per dataset, true-key mean relative error vs the number of 1-min windows a query
                spans (W = 1/5/10/30 min), median and p95 over query times; offline replay rows (ranges/fixed at the
                selected fixed widths, tradeoff/{ctrl} for the CMS-MeND pick, repeat 1; floor-0 picks only)

usage: python3 plot_e2e.py [--ctrl new-fine|old-fine|new|old] --t 1..5 [--out DIR] [--data-dir DIR]
       (default ctrl: new-fine, the paper's; default out: ../figures/{ctrl}-controller/T{t}/)
"""
import argparse, os
import numpy as np
import matplotlib.ticker
import matplotlib.pyplot as plt
import common as C

SMOOTH = {"src": 3, "tw49": 30, "step": 1, "ramp": 1}  # display-only centered rolling mean, in 1-minute windows


def roll(y, k):
    """Centered rolling mean over k points, ignoring NaNs; NaN where fewer than k/3 points are finite."""
    y = np.asarray(y, dtype=float)
    if k <= 1:
        return y
    ok = np.isfinite(y)
    num = np.convolve(np.where(ok, y, 0.0), np.ones(k), "same")
    den = np.convolve(ok.astype(float), np.ones(k), "same")
    out = np.where(den > 0, num / np.maximum(den, 1), np.nan)
    return np.where(den >= max(1, k // 3), out, np.nan)


def overtime(ctrl, T, out):
    fig, axes = plt.subplots(2, len(C.DS), figsize=(7.0, 1.85), sharex="col")
    handles = {}
    for j, (key, title, unit) in enumerate(C.DS):
        s = C.select(ctrl, key, T)
        series = [(s["start_rows"], "CMS (initial)", C.COL["start"], "-", 0.9),
                  (s["safe_rows"], "CMS (oracle)", C.COL["safe"], "-", 0.9)]
        info = f"safe {s['cms_safe']} cols {s['safe_bytes']/1e3:.0f} kB; start {s['cms_start']} cols, over T {s['start_over']}/{s['counted']}"
        if s["pick"]:
            p = s["pick"]
            series.append((s["pick_rows"], "CMS-MeND (EWMA)", C.COL["ewma"], "-", 1.0))
            info += (f" | {C.spec(p)}: median {p['med_bytes']/1e3:.0f} kB = {p['vs_safe']:.2f}x, over T {sorted(p['over'])}"
                     f" (median {p['med_over']:g}, repeat {s['pick_repeat']} shown)")
        print(f"{key} T{T*100:g}: {info}")
        for rs, lab, col, ls, lw in series:
            rs = sorted(rs, key=lambda r: r["window_end"])
            t0 = C.minute(rs[0]["window_end"]) - 1
            x = np.array([C.minute(r["window_end"]) - t0 for r in rs]) / (60 if unit == "h" else 1)
            e = np.array([np.nan if C.relerr(r) is None else C.relerr(r) for r in rs])
            mem = np.array([float(r["window_sketch_bytes"]) / 1e3 for r in rs])
            h, = axes[0, j].plot(x, np.maximum(roll(e, SMOOTH[key]), 1e-5), color=col, ls=ls, lw=lw)
            axes[1, j].plot(x, roll(mem, SMOOTH[key]), color=col, ls=ls, lw=lw)
            handles.setdefault(lab, h)
        if s["pick"]:  # CMS-MeND's mean memory per window (median over repeats), the cost the selection compares
            p = s["pick"]
            h = axes[1, j].axhline(p["med_bytes"] / 1e3, color=C.COL["ewma"], lw=0.8, ls=(0, (4, 2)))
            handles.setdefault("CMS-MeND (EWMA), mean memory", h)
            axes[1, j].annotate(f"mean {p['vs_safe']:.2f}x", xy=(1.0, p["med_bytes"] / 1e3), xycoords=("axes fraction", "data"),
                                xytext=(-1, 2), textcoords="offset points", ha="right", fontsize=5.5, color=C.COL["ewma"],
                                bbox=dict(boxstyle="square,pad=0.1", fc="white", ec="none"))
        axes[0, j].axhline(T, **C.TARGET)
        axes[0, j].set_yscale("log"); axes[0, j].set_ylim(8e-6, 4)
        axes[0, j].yaxis.set_major_locator(matplotlib.ticker.LogLocator(numticks=4))
        axes[0, j].yaxis.set_minor_locator(matplotlib.ticker.NullLocator())
        axes[0, j].set_title(title)
        axes[1, j].set_ylim(bottom=0)
        axes[1, j].set_xlabel(f"time ({unit})")
        for ax in axes[:, j]:
            ax.grid(axis="x", visible=False)
            if key == "src":
                for v in C.SPLICE:
                    ax.axvline(v, color="#999999", lw=0.5, ls=(0, (2, 2)), zorder=0)
            if key == "step":
                ax.axvspan(45, 75, color="#eeeeee", zorder=0, lw=0)
            if key == "tw49":  # trace minutes 5940-6780: quiet dip 6130-6300 (beige), on/off phase 6480-6710 (grey)
                ax.axvspan((6480 - 5940) / 60, (6710 - 5940) / 60, color="#eeeeee", zorder=0, lw=0)
                ax.axvspan((6130 - 5940) / 60, (6300 - 5940) / 60, color="#f6f0e0", zorder=0, lw=0)
        if key == "tw49":  # the dip has no key above the threshold, so its error is undefined (not zero)
            axes[0, j].text((6215 - 5940) / 60, 1e-4, "no heavy\nkey", ha="center", va="center", fontsize=5.5, color="#555555")
        if j:
            axes[0, j].set_yticklabels([])
    axes[0, 0].annotate(f"$T$ = {T*100:g}%", xy=(0.02, T), xycoords=("axes fraction", "data"), xytext=(0, 2),
                        textcoords="offset points", fontsize=6, color="#777777")
    axes[0, 0].set_ylabel("rel. error")
    axes[1, 0].set_ylabel("memory (kB)")
    fig.legend(handles.values(), handles.keys(), loc="lower center", bbox_to_anchor=(0.5, 0.97), ncol=4, frameon=False,
               columnspacing=1.2, handlelength=1.8)
    fig.align_ylabels(axes[:, 0]); fig.tight_layout(h_pad=0.05, w_pad=0.2)
    C.save(fig, out, "e2e_overtime")


def family(arm):
    if arm.startswith("cms_"):
        return "fixed"
    pol = arm.split("_aligned_")[1].split("@")[0].split(":")[0]
    floor = arm.split("min=")[1].split("@")[0] if "min=" in arm else "0"
    return f"aligned_{pol} floor {floor}"


def tradeoff_points(ctrl, key):
    """Per (family, W): one point per arm = (mean bytes per window, p95 and mean over windows of mean rel. error)."""
    acc = {}
    for f in (os.path.join(C.DATA, "tradeoff", "fixed", f"{key}.csv.gz"), os.path.join(C.DATA, "tradeoff", ctrl, f"{key}.csv.gz")):
        for r in C.rows(f):
            try:
                v = float(r["true_key_mean_rel_error"])
            except ValueError:
                continue
            if not np.isfinite(v):
                continue
            b, e = acc.setdefault((r["arm"], r["range"]), ([], []))
            b.append(float(r["window_sketch_bytes"])); e.append(v)
    out = {}
    for (arm, rng), (b, e) in acc.items():
        out.setdefault((family(arm), rng), []).append((np.mean(b), np.percentile(e, 95), np.mean(e)))
    for k in out:
        out[k].sort()
    return out


TRADEOFF_RANGES = ["1m0s", "30m0s"]  # the paper shows the shortest and longest W; W = 5 and 10 min are in the text


def tradeoff(ctrl, T, out):
    """Rows = W (1 and 30 min), columns = workloads, as the over-time figure."""
    fig, axes = plt.subplots(len(TRADEOFF_RANGES), len(C.DS), figsize=(7.0, 2.0), sharex="col", sharey=True,
                             layout="constrained")
    for j, (key, title, _) in enumerate(C.DS):
        pts = tradeoff_points(ctrl, key)
        for i, rng in enumerate(TRADEOFF_RANGES):
            ax = axes[i, j]
            for fam, lab, col, mk in (("fixed", "CMS (fixed width)", C.COL["safe"], "o"),
                                      ("aligned_ewma floor 0", "CMS-MeND (EWMA)", C.COL["ewma"], "s")):
                rs = pts.get((fam, rng), [])
                ax.plot([p[0] / 1e3 for p in rs], [p[1] for p in rs], color=col, marker=mk, ms=2.2, lw=0.8,
                        label=lab if (i, j) == (0, 0) else None)
            ax.set_yscale("log"); ax.set_xscale("log")
            ax.xaxis.set_minor_formatter(matplotlib.ticker.NullFormatter())
            ax.set_ylim(1e-4, 10)  # the decades around T; S1/S2's widest fixed widths fall below and are clipped
            ax.yaxis.set_major_locator(matplotlib.ticker.FixedLocator([1e-3, 1e-1, 10]))
            ax.yaxis.set_minor_locator(matplotlib.ticker.NullLocator())
            ax.axhline(T, **C.TARGET)
            if i == 0:
                ax.set_title(title)
            if j == 0:
                ax.set_ylabel(C.RLAB[rng])
        lo, hi = axes[-1, j].get_xlim()
        if hi / lo < 100:  # under two decades (DITL): 1-2-5 ticks, so the column has more than one label
            axes[-1, j].xaxis.set_major_locator(matplotlib.ticker.LogLocator(subs=(1.0, 2.0, 5.0)))
            axes[-1, j].xaxis.set_major_formatter(matplotlib.ticker.FuncFormatter(lambda v, _: f"{v:g}"))
    fig.supxlabel("memory per 1-min window (kB)", fontsize=7)
    fig.supylabel("p95 rel. error", fontsize=7)
    fig.legend(loc="outside upper center", ncol=4, frameon=False)
    fig.get_layout_engine().set(h_pad=0.02, w_pad=0.02, hspace=0.02, wspace=0.01)
    C.save(fig, out, "e2e_tradeoff")


LIVE = [("src", "DITL"), ("tw49", "Twitter"), ("step", "S1 (step)"), ("ramp", "S2 (ramp)")]
LARMS = [("cms_start_thr", "CMS (initial)", C.COL["start"]), ("cms_safe_thr", "CMS (oracle)", C.COL["safe"]),
         ("self_mending_ewma_thr", "CMS-MeND (EWMA)", C.COL["ewma"])]


def live_rows(ctrl, key, T):
    f = os.path.join(C.DATA, "live", ctrl, key, f"T{T*100:g}.csv.gz")
    return list(C.rows(f)) if os.path.exists(f) else []


def preload(ctrl, key, T):
    f = os.path.join(C.DATA, "live", ctrl, key, f"T{T*100:g}-summary.csv")
    return {r["arm"]: float(r["preload_samples_per_second"]) for r in C.rows(f)
            if r["range"] == "preload" and r["preload_samples_per_second"]} if os.path.exists(f) else {}


def latency(ctrl, T, out):
    present = [(k, t) for k, t in LIVE if live_rows(ctrl, k, T)]
    nr = (len(present) + 1) // 2
    fig, axes = plt.subplots(nr, 2, figsize=(3.33, 0.72 * nr + 0.35), sharex=True, squeeze=False, layout="constrained")
    handles = {}
    for i, (key, title) in enumerate(present):
        rows = live_rows(ctrl, key, T); ax = axes.flat[i]
        arms = [a for a in LARMS if any(r["arm"] == a[0] for r in rows)]
        n = len(arms); bw = 0.8 / max(n, 1)
        for k, (arm, lab, col) in enumerate(arms):
            p50, p99 = [], []
            for rng in C.RANGES:
                lat = np.array([float(r["latency_ns"]) for r in rows if r["arm"] == arm and r["range"] == rng]) / 1e6
                p50.append(np.percentile(lat, 50) if len(lat) else np.nan); p99.append(np.percentile(lat, 99) if len(lat) else np.nan)
            xs = np.arange(4) + (k - (n - 1) / 2) * bw
            h = ax.bar(xs, p50, bw * 0.9, color=col)
            ax.errorbar(xs, p50, yerr=[np.zeros(4), np.array(p99) - np.array(p50)], fmt="none", ecolor="#333333", lw=0.4, capsize=1.0)
            handles.setdefault(lab, h)
        ax.set_yscale("log"); ax.grid(axis="x", visible=False)
        lo, hi = ax.get_ylim()
        if hi / lo < 100:  # under two decades: label 1-2-5 steps so the panel has more than one tick label
            ax.yaxis.set_major_locator(matplotlib.ticker.LogLocator(subs=(1.0, 2.0, 5.0)))
            ax.yaxis.set_major_formatter(matplotlib.ticker.FuncFormatter(lambda v, _: f"{v:g}"))
        else:
            ax.yaxis.set_major_locator(matplotlib.ticker.LogLocator(numticks=4))
        ax.yaxis.set_minor_locator(matplotlib.ticker.NullLocator())
        ax.set_title(title, fontsize=6.5, pad=2)
    for ax in axes.flat[len(present):]:
        ax.set_visible(False)
    axes[-1, 0].set_xticks(range(4), ["1", "5", "10", "30"])
    fig.supxlabel("query window $W$ (min)", fontsize=6.5)
    fig.supylabel("latency (ms): p50 bar, p99 whisker", fontsize=6.5)
    short = {}  # full legend names, as in the over-time figure
    fig.legend(handles.values(), [short.get(k, k) for k in handles], loc="outside upper center", ncol=3, frameon=False,
               columnspacing=0.8, handlelength=1.0, fontsize=5.8)
    fig.get_layout_engine().set(h_pad=0.02, w_pad=0.02, hspace=0.03, wspace=0.03)
    C.save(fig, out, "e2e_latency")


def ingest(ctrl, T, out):
    # real traces only: the synthetic preloads are too short to measure (about 57K samples, under 0.1 s)
    present = [(k, t) for k, t in LIVE if k in ("src", "tw49") and live_rows(ctrl, k, T)]
    fig, axes = plt.subplots(1, len(present), figsize=(3.33, 0.85), sharey=True, squeeze=False, layout="constrained")
    labels = ["no sketch", "CMS (initial)", "CMS (oracle)", "CMS-MeND (EWMA)"]
    for j, (key, title) in enumerate(present):
        rows = live_rows(ctrl, key, T); ax = axes.flat[j]; pre = preload(ctrl, key, T)
        vals = [("no sketch", "#333333", pre.get("exact"))]
        for arm, lab, col in LARMS:
            v = [float(r["preload_samples_per_second"]) for r in rows if r["arm"] == arm and r.get("preload_samples_per_second")]
            vals.append((lab, col, v[0] if v else None))
        base = next((v for lab, c, v in vals if lab == "CMS (oracle)"), None)
        y = np.arange(len(vals))[::-1]
        top = max(v for _, _, v in vals if v) / 1e3
        for yy, (lab, col, v) in zip(y, vals):
            if v is None:
                continue
            ax.barh(yy, v / 1e3, 0.7, color=col)
            ax.annotate(f"{v/1e3:.0f}K ({v/base:.2f}x)" if base else f"{v/1e3:.0f}K", xy=(v / 1e3, yy), xytext=(1.5, 0),
                        textcoords="offset points", va="center", fontsize=5)
        ax.set_xlim(0, top * 1.75); ax.set_title(title, fontsize=6.5, pad=2); ax.grid(axis="y", visible=False)
        ax.xaxis.set_major_locator(matplotlib.ticker.MaxNLocator(3))
        ax.tick_params(axis="x", labelsize=6)
        ax.set_yticks(y, labels, fontsize=6); ax.tick_params(axis="y", length=0)
    fig.get_layout_engine().set(h_pad=0.02, w_pad=0.02, wspace=0.03)
    C.save(fig, out, "e2e_ingest")


def error_vs_windows(ctrl, T, out):
    fig, axes = plt.subplots(1, len(C.DS), figsize=(7.0, 1.25), sharey=True, squeeze=False, layout="constrained")
    nw = [int(r[:-3]) for r in C.RANGES]  # windows per query: 1, 5, 10, 30
    handles = {}
    for j, (key, title, _) in enumerate(C.DS):
        s = C.select(ctrl, key, T); ax = axes[0, j]
        arms = [(f"cms_{s['cms_start']}", "fixed", "CMS (initial)", C.COL["start"], "-", "v"),
                (f"cms_{s['cms_safe']}", "fixed", "CMS (oracle)", C.COL["safe"], "-", "o")]
        if s["pick"]:
            arms.append((f"self_mending_{C.spec(s['pick'])}", ctrl, "CMS-MeND (EWMA)", C.COL["ewma"], "-", "s"))
        info = []
        for arm, src, lab, col, ls, mk in arms:
            # fixed widths: ranges/fixed holds the selected widths; a width selected later (CMS (initial) on the first 10%)
            # is read from the tradeoff grid's fixed rows (same replay metric and windows)
            fs = ([os.path.join(C.DATA, "ranges", "fixed", f"{key}.csv.gz"), os.path.join(C.DATA, "tradeoff", "fixed", f"{key}.csv.gz")]
                  if src == "fixed" else [os.path.join(C.DATA, "tradeoff", src, f"{key}.csv.gz")])
            err = {r: [] for r in C.RANGES}
            for f in fs:
                if os.path.exists(f) and not any(err.values()):
                    for row in C.rows(f):
                        if row["arm"] == arm and row["range"] in err:
                            try:
                                v = float(row["true_key_mean_rel_error"])
                            except ValueError:
                                continue
                            if np.isfinite(v):
                                err[row["range"]].append(v)
            if not all(err.values()):
                info.append(f"{lab}: no rows"); continue
            med = [np.median(err[r]) for r in C.RANGES]; p95 = [np.percentile(err[r], 95) for r in C.RANGES]
            h, = ax.plot(nw, np.maximum(med, 1e-3), color=col, ls=ls, marker=mk, ms=2.5, lw=0.9)  # zero error at the axis floor
            ax.plot(nw, np.maximum(p95, 1e-3), color=col, ls=(0, (3, 2)), marker=mk, ms=2.5, mfc="white", lw=0.6)
            handles.setdefault(lab, h)
            info.append(f"{lab} median {' '.join(f'{x:.3g}' for x in med)} p95 {' '.join(f'{x:.3g}' for x in p95)}")
        print(f"{key} T{T*100:g} error vs windows: " + " | ".join(info))
        ax.axhline(T, **C.TARGET)
        ax.set_xscale("log"); ax.set_yscale("log"); ax.set_ylim(8e-4, 4)
        ax.yaxis.set_minor_locator(matplotlib.ticker.NullLocator())
        ax.set_xticks(nw, [str(n) for n in nw]); ax.xaxis.set_minor_formatter(matplotlib.ticker.NullFormatter())
        ax.set_title(title)
        if j:
            ax.tick_params(labelleft=False)
    fig.supxlabel("1-min windows per query", fontsize=7)
    axes[0, 0].set_ylabel("rel. error")
    from matplotlib.lines import Line2D
    handles["median (solid), p95 (dashed, open marker)"] = Line2D([], [], color="#333333", lw=0)
    fig.legend(handles.values(), handles.keys(), loc="outside upper center", ncol=4, frameon=False,
               columnspacing=1.2, handlelength=1.8)
    fig.get_layout_engine().set(h_pad=0.02, w_pad=0.02, wspace=0.01)
    C.save(fig, out, "e2e_error_vs_windows")


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--ctrl", choices=sorted(C.CTRLS), default=C.PAPER)
    ap.add_argument("--t", type=int, choices=range(1, 6), required=True, help="relative target T in percent")
    ap.add_argument("--out")
    ap.add_argument("--data-dir")
    ap.add_argument("--figs", default="overtime,tradeoff,latency,ingest")
    a = ap.parse_args()
    if a.data_dir:
        C.DATA = a.data_dir
    out = a.out or os.path.join(C.HERE, "..", "figures", f"{a.ctrl}-controller", f"T{a.t}")
    for f in a.figs.split(","):
        globals()[f](a.ctrl, a.t / 100, out)
