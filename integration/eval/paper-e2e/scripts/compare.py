"""Old vs new controller table, T = 1-5%, every number relative to the CMS worst case (cms_safe) of the same T.

usage: python3 compare.py [--a old-fine] [--b new-fine] [--data-dir DIR] [--json OUT.json]   (prints a Markdown table)
  --a, --b: the two data keys compared (common.CTRLS). The live columns are shown only when both keys have live runs.

Replay: the median-of-5 pick of each controller (common.select). mem = median of the repeats' mean bytes per window;
peak = median over repeats of the widest window (columns); over-T = median over-T count (budget in the first column).
Live: SM mean bytes per window over the same run's CMS worst case (1-minute queries); over T = 1-minute queries whose
true-key mean relative error is above T; p50/p99 latency of the SM arm at W = 1 min and 30 min.
Verdict on replay memory: tie if within 0.02x. A dagger marks an old live run whose SM config differs from the old
median pick (those runs used the earlier single-run pick, see README.md)."""
import argparse, json, os, statistics as st
from collections import Counter
import common as C


def live(ctrl, key, t):
    f = os.path.join(C.DATA, "live", ctrl, key, f"T{t}-summary.csv")
    if not os.path.exists(f):
        return None
    s = {(r["arm"], r["range"]): r for r in C.rows(f)}
    cfg = next((r for r in C.rows(os.path.join(C.DATA, "live", ctrl, key, f"T{t}.csv.gz")) if r["arm"] == "self_mending_ewma_thr"), None)
    sm, safe = s[("self_mending_ewma_thr", "1m0s")], s[("cms_safe_thr", "1m0s")]
    sm30 = s[("self_mending_ewma_thr", "30m0s")]
    return dict(mem=float(sm["bytes_per_window"]) / float(safe["bytes_per_window"]), over=f"{sm['over_T']}/{sm['scored']}",
                lat1=f"{float(sm['p50_ms']):g}/{float(sm['p99_ms']):g}", lat30=f"{float(sm30['p50_ms']):g}/{float(sm30['p99_ms']):g}",
                cfg=cfg and (cfg["controller"], cfg["controller_min_cols"] or "0", float(cfg["target_error"])))


def same(pick, cfg):
    ctl, te = pick["controller"], float(pick["target_error"])
    floor = ctl.split("min=")[1].split(":")[0] if "min=" in ctl else "0"
    return cfg is not None and cfg[1] == floor and abs(cfg[2] - te) < 1e-6 * te


def short(s):
    s = s.replace("aligned_ewma", "").replace(":hold=6:grow=2", "").replace(":jump=4:jumpexp=0.5", "")
    return s.replace("min=1024", "f1024").lstrip(":").replace("1.13e+06", "1.13e6")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--data-dir"); ap.add_argument("--json")
    ap.add_argument("--a", default="old-fine", choices=sorted(C.CTRLS)); ap.add_argument("--b", default="new-fine", choices=sorted(C.CTRLS))
    a = ap.parse_args()
    if a.data_dir:
        C.DATA = a.data_dir
    A, B = a.a, a.b
    haslive = all(live(c, "src", 1) for c in (A, B))
    lcols = [f"live mem {A} → {B}", f"live over-T {A} → {B}", f"p50/p99 ms 1m {A} → {B}", f"p50/p99 ms 30m {A} → {B}"] if haslive else []
    cols = ["cell (budget)", f"{A} pick", f"{B} pick", f"replay mem {A} → {B}", f"replay peak {A} → {B}", f"replay over-T {A} → {B}"] + lcols + ["verdict"]
    out, md = [], ["| " + " | ".join(cols) + " |", "|" + "---|" * len(cols)]
    for key, *_ in C.DS:
        for t in range(1, 6):
            so, sn = C.select(A, key, t / 100), C.select(B, key, t / 100)
            assert so["cms_safe"] == sn["cms_safe"]
            o, n = so["pick"], sn["pick"]
            lo, ln = (live(A, key, t), live(B, key, t)) if haslive else ({}, {})
            peak = lambda p: st.median(p["peak_cols"]) / sn["cms_safe"]
            d = n["vs_safe"] - o["vs_safe"]
            v = "tie" if abs(d) <= 0.02 else (f"**{B} better**" if d < 0 else f"**{B} worse**")
            notes = []
            if n["med_over"] != o["med_over"]:
                notes.append("fewer replay over-T" if n["med_over"] < o["med_over"] else "more replay over-T")
            if abs(peak(n) - peak(o)) > 0.05:
                notes.append("lower peak" if peak(n) < peak(o) else "higher peak")
            if haslive and abs(ln["mem"] - lo["mem"]) > 0.02:
                notes.append(f"live mem {'lower' if ln['mem'] < lo['mem'] else 'higher'}")
            verdict = v + (f" ({', '.join(notes)})" if notes else "")
            dag = "" if not haslive or same(o, lo["cfg"]) else "†"
            assert not haslive or same(n, ln["cfg"]), (key, t, ln["cfg"])
            out.append(dict(ds=key, T=t, budget=sn["budget"], counted=sn["counted"], cms_safe=sn["cms_safe"],
                            cms_safe_bytes=sn["safe_bytes"], cms_start=sn["cms_start"], cms_start_over=sn["start_over"],
                            old=C.spec(o), new=C.spec(n), old_mem=o["vs_safe"], new_mem=n["vs_safe"],
                            old_peak=peak(o), new_peak=peak(n), old_over=o["med_over"], new_over=n["med_over"],
                            live_old=lo, live_new=ln, old_live_is_pick=not dag, verdict=verdict))
            lv = (f"{lo['mem']:.2f}x{dag} → {ln['mem']:.2f}x | {lo['over']}{dag} → {ln['over']} | {lo['lat1']}{dag} → {ln['lat1']} | "
                  f"{lo['lat30']}{dag} → {ln['lat30']} | ") if haslive else ""
            md.append(f"| {key} T{t} ({sn['budget']}/{sn['counted']}) | `{short(C.spec(o))}` | `{short(C.spec(n))}` | "
                      f"{o['vs_safe']:.2f}x → {n['vs_safe']:.2f}x | {peak(o):.2f}x → {peak(n):.2f}x | {o['med_over']:g} → {n['med_over']:g} | "
                      f"{lv}{verdict} |")
    cnt = Counter(r["verdict"].split(" (")[0].strip("*") for r in out)
    if any(not r["old_live_is_pick"] for r in out):
        md += ["", f"† the {A} live run used the earlier single-run pick: " + ", ".join(
            f"{r['ds']} T{r['T']} `{r['live_old']['cfg'][0]}{':min=' + r['live_old']['cfg'][1] if r['live_old']['cfg'][1] != '0' else ''}@{r['live_old']['cfg'][2]:g}`"
            for r in out if not r["old_live_is_pick"]) + "."]
    md += ["", "Verdict count (replay memory): " + ", ".join(f"{k}: {v}" for k, v in sorted(cnt.items()))]
    print("\n".join(md))
    if a.json:
        json.dump(out, open(a.json, "w"), indent=1, default=str)


if __name__ == "__main__":
    main()
