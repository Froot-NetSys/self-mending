"""Shared inputs, selection rule and plot style for the end-to-end figures and tables.

Data layout (data/, written by extract.py):
  fixed/{ds}.csv.gz                    fixed CMS calibration rows, one per (width, 1-minute window)
  replays/{ctrl}/{ds}/rep-{1..5}.csv.gz  CMS-MeND replay rows of every config, one file per repeat
  tradeoff/fixed/{ds}.csv.gz, tradeoff/{ctrl}/{ds}.csv.gz
                                       range rows (W = 1, 5, 10, 30 min) of fixed CMS and CMS-MeND (EWMA, floor 0)
  live/{ctrl}/{ds}/T{n}.csv.gz         live query rows; T{n}-summary.csv: per (arm, W) aggregates and preload rates
"""
import csv, datetime as dt, gzip, math, os, statistics as st
from collections import defaultdict
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

HERE = os.path.dirname(os.path.abspath(__file__))
DATA = os.environ.get("PAPER_E2E_DATA", os.path.join(HERE, "..", "data"))
NREP = 5
NEW, OLD = "aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5", "aligned_ewma:hold=6:grow=2"
# data key -> controller spec; both keys' replays cover target errors in steps of 2^(1/8).
CTRLS = {"new-fine": NEW, "old-fine": OLD}
PAPER = "new-fine"  # the data key behind the paper's figures and tables
# Passing configs whose median cost is within this fraction of the cheapest one's count as equal cost; among them the
# selection takes the lowest median over-T count, then the lowest maximum (for example floors 0 and 1024 of one threshold,
# which share a layout and differ by a few counters).
TIE = 0.001
# Manual picks, stated in the paper text: (data key, dataset, T in %) -> (controller, target_error) of a passing config.
# Twitter at T = 1%: one grid step below the selected threshold (9514), which exceeded the live budget in two live runs.
OVERRIDE = {("new-fine", "tw49", 1): (NEW, "8724")}
# key, title, x unit of the over-time figure
DS = [("src", "DITL", "min"),
      ("tw49", "Twitter", "h"),
      ("step", "S1 (step)", "min"),
      ("ramp", "S2 (ramp)", "min")]
START_FRAC = 0.10  # CMS (initial) is sized on the first 10% of the trace's 1-minute windows (rounded up)
RANGES = ["1m0s", "5m0s", "10m0s", "30m0s"]
RLAB = {"1m0s": "$W$ = 1 min", "5m0s": "$W$ = 5 min", "10m0s": "$W$ = 10 min", "30m0s": "$W$ = 30 min"}
SPLICE = (15, 30, 45)  # DITL: minutes at which the next capture starts
plt.rcParams.update({"font.size": 7, "font.family": "serif", "axes.spines.top": False, "axes.spines.right": False,
                     "axes.grid": True, "grid.color": "#dddddd", "grid.linewidth": 0.5, "pdf.fonttype": 42,
                     "ps.fonttype": 42, "legend.fontsize": 6.5, "axes.titlesize": 7, "axes.titlepad": 3,
                     "axes.labelpad": 2, "xtick.major.pad": 1.5, "ytick.major.pad": 1.5, "xtick.major.size": 2.5,
                     "ytick.major.size": 2.5, "xtick.minor.size": 1.5, "ytick.minor.size": 1.5, "legend.handletextpad": 0.4,
                     "legend.borderaxespad": 0.2})
COL = {"start": "#7B3294", "safe": "#0072B2", "ewma": "#D55E00"}
TARGET = dict(color="#b0b0b0", lw=0.6, ls=(0, (4, 2)), zorder=0.5)  # the target line T: lighter than the data lines


def rows(path):
    return csv.DictReader(gzip.open(path, "rt") if path.endswith(".gz") else open(path))


def minute(ts):
    return dt.datetime.strptime(ts, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=dt.timezone.utc).timestamp() // 60


def relerr(r):
    """True-key mean relative error of a window, None if the window has no true heavy key (inf if not a finite number)."""
    if int(r["true_heavy_hitters"] or 0) == 0:
        return None
    try:
        v = float(r["true_key_mean_rel_error"])
    except ValueError:
        return math.inf
    return v if math.isfinite(v) else math.inf


def counted(ws):
    """The windows the 5% budget counts: not excluded (DITL splices) and with a true heavy key."""
    return [w for w in ws if w["excluded"] != "true" and relerr(w) is not None]


_REP = {}


def rep_runs(ctrl, key):
    """{(controller, target_error): [rows of repeat 1, ..., rows of repeat NREP]} for configs with all NREP repeats."""
    if (ctrl, key) not in _REP:
        runs = defaultdict(dict)
        for n in range(1, NREP + 1):
            f = os.path.join(DATA, "replays", ctrl, key, f"rep-{n}.csv.gz")
            for r in rows(f) if os.path.exists(f) else []:
                runs[(r["controller"], r["target_error"])].setdefault(n, []).append(r)
        _REP[(ctrl, key)] = {k: [v[n] for n in sorted(v)] for k, v in runs.items() if len(v) >= NREP}
    return _REP[(ctrl, key)]


_FIX = {}


def fixed(key):
    if key not in _FIX:
        cms = defaultdict(list)
        for r in rows(os.path.join(DATA, "fixed", f"{key}.csv.gz")):
            cms[int(r["col"])].append(r)
        _FIX[key] = cms
    return _FIX[key]


def mean_bytes(ws):
    return st.mean(float(w["window_sketch_bytes"]) for w in ws)


def select(ctrl, key, T):
    """Selection at relative target T on 1-minute windows.

    A run meets T if at most floor(5% x counted windows) windows have true-key mean relative error above T.
    cms_safe: the smallest fixed width from which every wider width meets T (CMS (oracle)).
    cms_start: the narrowest fixed width that meets T on the first START_FRAC of the windows (CMS (initial)).
    CMS-MeND: every config was replayed NREP times; it passes if the median over-T count is within the budget, its cost
    is the median of the repeats' mean bytes per window, and the cheapest passing config is picked (configs within TIE
    of its cost: the lowest median, then maximum, over-T count; OVERRIDE replaces the pick). The series shown is the
    first repeat whose over-T count equals the median.
    Returns dict(cms_safe, cms_start, fixed rows, sm pick, per-config details)."""
    cms = fixed(key)
    ends = sorted({r["window_end"] for rs in cms.values() for r in rs})
    first = set(ends[:math.ceil(START_FRAC * len(ends))])

    def over(ws, only_first=False):
        c = [w for w in counted(ws) if not only_first or w["window_end"] in first]
        v = sum(1 for w in c if (relerr(w) or 0) > T)
        return v, len(c), v <= math.floor(0.05 * len(c))

    cols = sorted(cms)
    safe = next(c for i, c in enumerate(cols) if all(over(cms[d])[2] for d in cols[i:]))
    start = next(c for c in cols if over(cms[c], True)[2])
    out = dict(T=T, cms_safe=safe, safe_bytes=mean_bytes(cms[safe]), safe_over=over(cms[safe])[0],
               counted=over(cms[safe])[1], budget=math.floor(0.05 * over(cms[safe])[1]),
               cms_start=start, start_bytes=mean_bytes(cms[start]), start_over=over(cms[start])[0],
               safe_rows=cms[safe], start_rows=cms[start])
    det = []
    for (ctl, te), runs in rep_runs(ctrl, key).items():
        res = [over(ws) for ws in runs]
        ov = [v for v, _, _ in res]
        b = [mean_bytes(ws) for ws in runs]
        budget = math.floor(0.05 * res[0][1])
        det.append(dict(controller=ctl, target_error=te, over=ov, med_over=st.median(ov), budget=budget, bytes=b,
                        med_bytes=st.median(b), vs_safe=st.median(b) / out["safe_bytes"],
                        peak_cols=[max(int(float(r["total_cols"] or 0)) for r in ws) for ws in runs],
                        passes=st.median(ov) <= budget))
    out["candidates"] = sorted(det, key=lambda d: (d["med_bytes"], d["controller"], d["target_error"]))
    passing = [d for d in out["candidates"] if d["passes"]]
    tied = [d for d in passing if d["med_bytes"] <= passing[0]["med_bytes"] * (1 + TIE)] if passing else []
    out["pick"] = min(tied, key=lambda d: (d["med_over"], max(d["over"]), d["med_bytes"], d["controller"], d["target_error"])) if tied else None
    out["selected"], out["override"] = out["pick"], OVERRIDE.get((ctrl, key, round(T * 100)))
    if out["override"]:  # a stated manual pick replaces the rule's (it must pass)
        out["pick"] = next(d for d in passing if (d["controller"], d["target_error"]) == out["override"])
    if out["pick"]:
        p = out["pick"]
        i = p["over"].index(p["med_over"]) if p["med_over"] in p["over"] else 0
        out["pick_rows"] = rep_runs(ctrl, key)[(p["controller"], p["target_error"])][i]
        out["pick_repeat"] = i + 1
    return out


def spec(d):
    return f"{d['controller']}@{d['target_error']}"


def save(fig, out_dir, name):
    os.makedirs(out_dir, exist_ok=True)
    # fixed metadata so that re-running on the same inputs gives byte-identical PDFs
    fig.savefig(os.path.join(out_dir, name + ".pdf"), bbox_inches="tight",
                metadata={"CreationDate": None, "ModDate": None, "Producer": None, "Creator": None})
    fig.savefig(os.path.join(out_dir, name + ".png"), bbox_inches="tight", dpi=250, metadata={"Software": None})
    plt.close(fig)


def oracle(key, T):
    """Per-window oracle reference, as a ratio to the worst-case CMS at T: every counted 1-minute window at the narrowest
    fixed width that meets T in that window (a window without a true heavy key at the narrowest width), with the 5%
    budget spent on the costliest windows (those floor(5% x counted) windows at the narrowest width). It needs to know each
    window's load in advance, so no controller can reach it. Returns (mean memory ratio, peak width ratio)."""
    cms = fixed(key)
    cols = sorted(cms)
    byw = defaultdict(dict)
    for c in cols:
        for r in cms[c]:
            if r["excluded"] != "true":
                byw[r["window_end"]][c] = r
    need = []
    for m in byw.values():
        ok = [c for c in cols if c in m and (relerr(m[c]) or 0) <= T]
        c = ok[0] if ok else cols[-1]
        need.append((float(m[c]["window_sketch_bytes"]), c, float(m[min(m)]["window_sketch_bytes"]), min(m)))
    def meets(ws):
        c = counted(ws)
        return sum(1 for w in c if (relerr(w) or 0) > T) <= math.floor(0.05 * len(c))
    safe = next(c for i, c in enumerate(cols) if all(meets(cms[d]) for d in cols[i:]))  # cms_safe, as in select()
    nb = math.floor(0.05 * sum(1 for m in byw.values() if relerr(next(iter(m.values()))) is not None))
    srt = sorted(need, key=lambda x: -x[0])
    kept = [(x[2], x[3]) for x in srt[:nb]] + [(x[0], x[1]) for x in srt[nb:]]
    return st.mean(b for b, _ in kept) / mean_bytes(cms[safe]), max(c for _, c in kept) / safe
