"""Per-window oracle reference (common.oracle) next to the CMS-MeND pick, T = 1-5%, as ratios to the worst-case CMS.

usage: python3 oracle.py [--ctrl new-fine] [--data-dir DIR]   (prints a Markdown table)"""
import argparse
import common as C

ap = argparse.ArgumentParser()
ap.add_argument("--ctrl", choices=sorted(C.CTRLS), default=C.PAPER); ap.add_argument("--data-dir")
a = ap.parse_args()
if a.data_dir:
    C.DATA = a.data_dir
print("Oracle: every counted 1-minute window at the narrowest fixed width that meets T in that window, with the 5% "
      "budget spent on the costliest windows (they get the narrowest width). Memory = mean bytes per window, peak = widest "
      f"window, both x the worst-case CMS of the same T. CMS-MeND: the median-of-5 pick ({a.ctrl}).\n")
print("| cell | oracle mem | oracle peak | CMS-MeND mem | CMS-MeND / oracle |")
print("|---|---|---|---|---|")
for key, *_ in C.DS:
    for t in range(1, 6):
        om, op = C.oracle(key, t / 100)
        p = C.select(a.ctrl, key, t / 100)["pick"]
        print(f"| {key} T{t} | {om:.2f}x | {op:.2f}x | {p['vs_safe']:.2f}x | {p['vs_safe'] / om:.2f} |" if p else
              f"| {key} T{t} | {om:.2f}x | {op:.2f}x | none passes | |")
