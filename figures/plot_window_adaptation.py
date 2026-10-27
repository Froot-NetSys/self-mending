"""Create the column-width HH precision/storage figure from the paired Go run.

Usage: python figures/plot_window_adaptation.py --log PATH
Outputs a vector PDF in output/pdf/. Render its PNG preview with pdftoppm.
"""

from __future__ import annotations

import argparse
from decimal import Decimal
import math
import re
from pathlib import Path
from statistics import fmean

from reportlab.lib.colors import HexColor
from reportlab.pdfgen import canvas


SEEDS = (73, 74, 75)
PRECISION_BOUND = 0.80
OUT = Path(__file__).resolve().parent.parent / "output" / "pdf"


def experiment_config(lines):
    headers = {}
    for kind in ("STREAM", "CONFIG", "FIXED_CMS"):
        matching = [line for line in lines if f": {kind} " in line]
        if len(matching) != 1:
            raise ValueError(f"expected one paired experiment with one {kind} header")
        headers[kind] = matching[0]
    stream = dict(re.findall(r"(\w+)=(\S+)", headers["STREAM"]))
    config = dict(re.findall(r"(\w+)=(\S+)", headers["CONFIG"]))
    fixed = dict(re.findall(r"(\w+)=(\S+)", headers["FIXED_CMS"]))
    targets = re.search(r"self_targets=\[([^]]+)\]", headers["CONFIG"])[1].split()
    seeds = tuple(int(value) for value in re.search(r"seeds=\[([^]]+)\]", headers["CONFIG"])[1].split())
    inserts_per_window = int(config["inserts_per_window"])
    if inserts_per_window <= 0:
        raise ValueError("window length must be positive")
    packet_trace = stream.get("dataset") == "packet_trace"
    exponent_match = re.search(r"exponents=\[([^]]+)\]", headers["STREAM"])
    if exponent_match:
        exponents = tuple(float(value) for value in exponent_match[1].split())
        phase_windows = int(stream["windows_per_phase"])
        if len(exponents) != 3 or any(not math.isfinite(value) or value <= 1 for value in exponents) or phase_windows <= 0:
            raise ValueError("expected three valid Zipf phases with positive window counts")
        if seeds != SEEDS or stream["support"] != "7000000":
            raise ValueError("unexpected stream seeds or support")
        windows = len(exponents) * phase_windows
        exponent_id = "_".join(str(value).replace(".", "p") for value in exponents)
        duration_id = "" if phase_windows == 8 else f"_{phase_windows}_windows"
        stream_id = f"zipf_{exponent_id}{duration_id}"
        stream_label = "Zipf " + " to ".join(str(value) for value in exponents)
    elif packet_trace:
        keys = int(stream["keys"])
        if seeds != (0,) or stream.get("order") != "original" or keys <= 0 or keys % inserts_per_window:
            raise ValueError("expected complete windows from one original-order packet trace")
        if "phases=[trace]" not in headers["CONFIG"]:
            raise ValueError("unexpected packet-trace phase configuration")
        trace = re.search(r"trace=(.+?) keys=", headers["STREAM"])[1]
        exponents = ()
        windows = phase_windows = keys // inserts_per_window
        stream_id = Path(trace.replace("\\", "/")).stem.removesuffix("-keys").replace("-", "_")
        stream_label = "Packet trace"
    else:
        raise ValueError("expected a Zipf experiment or an original-order packet trace")
    if len(targets) != 1 or not math.isfinite(float(targets[0])) or float(targets[0]) <= 0:
        raise ValueError("expected one valid self-mending target")
    hh_threshold = int(config["hh_threshold"])
    if hh_threshold <= 0 or float(config["precision_bound"]) != PRECISION_BOUND:
        raise ValueError("HH configuration disagrees with the plot labels")
    min_cells = int(config["min_cells"])
    if float(config["scream_accuracy_high"]) != 0.95 or config["rows"] != "5" or min_cells <= 0 or min_cells % 5:
        raise ValueError("SCREAM configuration disagrees with the legend")
    minimum_width = min_cells // 5
    if config["memory_scope"] != "sketch_and_controller":
        raise ValueError("unexpected storage accounting")
    fixed_cells = int(fixed["cells"])
    if fixed["rows"] != "5" or int(fixed["width"]) <= 0 or 5 * int(fixed["width"]) != fixed_cells:
        raise ValueError("invalid fixed CMS dimensions")
    minimum_id = "" if minimum_width == 256 else f"_min{minimum_width}"
    target = format(Decimal(targets[0]), "f")
    metric_id = f"hh{hh_threshold}" if packet_trace else "hh_precision"
    prefix = f"{stream_id}_{metric_id}_self_target_{target.replace('.', 'p')}{minimum_id}_fixed{fixed_cells}"
    series = (
        (f"self_{target}", "Self-mending", "#0072B2", 1.35, ()),
        (f"scream_p80_min{minimum_width}", f"SCREAM (0.80/0.95; min {minimum_width}; HH > {hh_threshold})", "#D55E00", 1.05, (4, 2)),
        (f"cms_fixed{fixed_cells}", f"Fixed CMS ({fixed_cells:,} counters)", "#595959", 1.05, (6, 2, 1.5, 2)),
    )
    return {"exponents": exponents, "phase_windows": phase_windows,
            "windows": windows, "seeds": seeds, "stream_label": stream_label,
            "min_cells": min_cells, "max_cells": int(config["max_cells"]),
            "initial_cells": int(config["initial_cells"]), "fixed_cells": fixed_cells,
            "minimum_width": minimum_width, "series": series, "prefix": prefix}


def read_log(path: Path):
    lines = path.read_text(encoding="utf-8-sig").splitlines()
    config = experiment_config(lines)
    series, windows, seeds = config["series"], config["windows"], config["seeds"]
    total_windows = len(seeds) * windows
    records = {item[0]: {} for item in series}
    summaries = {}
    for line in lines:
        fields = dict(re.findall(r"(\w+)=(\S+)", line))
        algorithm = fields.get("algorithm")
        if algorithm not in records:
            continue
        if ": WINDOW " in line:
            identity = int(fields["seed"]), int(fields["window"])
            if identity in records[algorithm]:
                raise ValueError(f"duplicate record: {algorithm}, {identity}")
            if int(fields["phase"]) != identity[1] // config["phase_windows"]:
                raise ValueError("window phase disagrees with the stream configuration")
            tp, fp, fn = (int(fields[key]) for key in ("tp", "fp", "fn"))
            if tp + fp == 0 or tp + fn == 0:
                raise ValueError("this figure requires defined precision and recall in every window")
            precision = tp / (tp + fp)
            recall = tp / (tp + fn)
            if not math.isclose(precision, float(fields["precision"]), rel_tol=1e-8):
                raise ValueError("precision disagrees with detection counts")
            if not math.isclose(recall, float(fields["recall"]), rel_tol=1e-8):
                raise ValueError("recall disagrees with detection counts")
            cells, candidates = int(fields["cells"]), int(fields["candidates"])
            if int(fields["entries"]) != cells + candidates:
                raise ValueError("storage total omits counters or internally maintained keys")
            if not algorithm.startswith("scream") and candidates != 0:
                raise ValueError("test-side reporting keys must be excluded from storage")
            if algorithm.startswith("cms_fixed") and cells != config["fixed_cells"]:
                raise ValueError("fixed CMS changed size")
            if not algorithm.startswith("cms_fixed"):
                if not config["min_cells"] <= cells <= config["max_cells"]:
                    raise ValueError("adaptive counters outside configured bounds")
                if identity[1] == 0 and cells != config["initial_cells"]:
                    raise ValueError("adaptive sketch did not start at the configured size")
            records[algorithm][identity] = {
                "precision": precision, "recall": recall,
                "cells": cells, "candidates": candidates,
                "within": tp * 5 >= (tp + fp) * 4,
                "true_hh": tp + fn,
            }
        elif ": SUMMARY " in line and fields.get("phase") == "overall":
            if algorithm in summaries:
                raise ValueError(f"duplicate summary: {algorithm}")
            summaries[algorithm] = fields

    expected = {(seed, window) for seed in seeds for window in range(windows)}
    curves, metrics = {}, {}
    for algorithm, observations in records.items():
        if set(observations) != expected:
            raise ValueError(f"incomplete seeds/windows for {algorithm}")
        curves[algorithm] = [fmean(observations[seed, window]["precision"] for seed in seeds)
                             for window in range(windows)]
        metrics[algorithm] = {
            "precision": fmean(r["precision"] for r in observations.values()),
            "recall": fmean(r["recall"] for r in observations.values()),
            "cells": fmean(r["cells"] for r in observations.values()),
            "candidates": fmean(r["candidates"] for r in observations.values()),
            "entries": fmean(r["cells"] + r["candidates"] for r in observations.values()),
            # Counts refer to individual seed/window observations, not the mean curve.
            "within": sum(r["within"] for r in observations.values()),
        }
        summary = summaries[algorithm]
        for key in ("precision", "recall", "cells", "candidates", "entries"):
            if not math.isclose(metrics[algorithm][key], float(summary[f"mean_{key}"]), rel_tol=1e-8, abs_tol=1e-8):
                raise ValueError(f"{key} disagrees with the summary for {algorithm}")
        if f'{metrics[algorithm]["within"]}/{total_windows}' != summary["precision_at_least_80pct"]:
            raise ValueError(f"qualifying-window count disagrees with the summary for {algorithm}")
    for identity in expected:
        if len({r[identity]["true_hh"] for r in records.values()}) != 1:
            raise ValueError("methods were scored against different true HH sets")
    return curves, metrics, config


def draw(curves, metrics, config, pdf_path: Path):
    # Final paper-column dimensions; no title or bottom explanatory footnotes.
    width, height = 252, 366
    pdf = canvas.Canvas(str(pdf_path), pagesize=(width, height), pageCompression=1)
    pdf.setTitle(config["stream_label"] + ": heavy-hitter precision and mean storage")
    pdf.setAuthor("Self-mending experiment")
    left, right = 39, 244
    precision_bottom, precision_top = 181, 282
    memory_bottom, memory_top = 39, 108
    series, windows, phase_windows = config["series"], config["windows"], config["phase_windows"]
    total_windows = len(config["seeds"]) * windows
    x = lambda window: left + (window - 0.5) / windows * (right - left)
    # Label the zoomed precision range explicitly and include the lowest mean
    # observation after a phase change. Storage bars retain a zero baseline.
    lowest_precision = min(value for values in curves.values() for value in values)
    precision_min = min(0.60, math.floor(lowest_precision * 10) / 10)
    precision_y = lambda value: precision_bottom + (value - precision_min) / (1 - precision_min) * (precision_top - precision_bottom)
    largest_storage = max(result["entries"] for result in metrics.values())
    memory_limit = 2500 if largest_storage <= 2100 else math.ceil(largest_storage * 1.15 / 1000) * 1000
    memory_tick_step = 1000 if memory_limit == 2500 else math.ceil(memory_limit / 4000) * 1000
    memory_y = lambda value: memory_bottom + value / memory_limit * (memory_top - memory_bottom)

    def text(value, xx, yy, font="Helvetica", size=8, color="#263545", align="left"):
        pdf.setFillColor(HexColor(color))
        pdf.setFont(font, size)
        method = {"left": pdf.drawString, "center": pdf.drawCentredString, "right": pdf.drawRightString}[align]
        method(xx, yy, value)

    for index, (_, label, color, weight, dash) in enumerate(series):
        yy = height - 13 - index * 13
        pdf.setStrokeColor(HexColor(color))
        pdf.setLineWidth(weight)
        pdf.setDash(dash)
        pdf.line(14, yy + 2, 30, yy + 2)
        pdf.setDash()
        if pdf.stringWidth(label, "Helvetica", 7.5) > width - 39:
            raise ValueError("legend label would overflow")
        text(label, 36, yy, size=7.5)

    text("(a) Heavy-hitter precision", left, 302, "Helvetica-Bold", 8.5)
    text("(b) Mean storage and target adherence", left, 136, "Helvetica-Bold", 8.5)
    text("Counts below: windows with at least 80% precision", left, 123, size=7, color="#526171")

    if config["exponents"]:
        pdf.setFillColor(HexColor("#F1F4F7"))
        pdf.rect(x(phase_windows + 0.5), precision_bottom, x(2 * phase_windows + 0.5) - x(phase_windows + 0.5), precision_top - precision_bottom, stroke=0, fill=1)
    tick_stride = 2 if precision_min < 0.5 else 1
    first_tenth = math.ceil(precision_min * 10 / tick_stride) * tick_stride
    for tenth in sorted({round(precision_min * 10), 10, *range(first_tenth, 11, tick_stride)}):
        tick = tenth / 10
        yy = precision_y(tick)
        pdf.setStrokeColor(HexColor("#DCE2E8"))
        pdf.setLineWidth(0.4)
        pdf.line(left, yy, right, yy)
        text(f"{tick:.0%}", left - 5, yy - 2.5, size=7, color="#526171", align="right")
    pdf.setStrokeColor(HexColor("#ABB6C2"))
    pdf.setLineWidth(0.6)
    pdf.setDash(3, 3)
    if config["exponents"]:
        for boundary in (phase_windows + 0.5, 2 * phase_windows + 0.5):
            pdf.line(x(boundary), precision_bottom, x(boundary), precision_top)
    pdf.setDash()
    pdf.rect(left, precision_bottom, right - left, precision_top - precision_bottom, stroke=1, fill=0)
    for phase, exponent in enumerate(config["exponents"]):
        center = phase * phase_windows + (phase_windows + 1) / 2
        label = f"Zipf {exponent}"
        text(label, x(center), precision_top + 8, "Helvetica-Bold", 7.5, "#526171", "center")
    if not config["exponents"]:
        text(config["stream_label"], (left + right) / 2, precision_top + 8,
             "Helvetica-Bold", 7.5, "#526171", "center")

    pdf.setStrokeColor(HexColor("#141C24"))
    pdf.setLineWidth(0.7)
    pdf.setDash(2, 2)
    pdf.line(left, precision_y(PRECISION_BOUND), right, precision_y(PRECISION_BOUND))
    pdf.setDash()
    for algorithm, _, color, weight, dash in reversed(series):
        values = curves[algorithm]
        if any(not precision_min <= value <= 1 for value in values):
            raise ValueError(f"precision outside axis limits for {algorithm}")
        pdf.setStrokeColor(HexColor(color))
        pdf.setLineWidth(weight)
        pdf.setDash(dash)
        path = pdf.beginPath()
        for window, value in enumerate(values, 1):
            if window == 1:
                path.moveTo(x(window), precision_y(value))
            else:
                path.lineTo(x(window), precision_y(value))
        pdf.drawPath(path)
    pdf.setDash()
    pdf.setFillColor(HexColor(series[0][2]))
    for window, value in enumerate(curves[series[0][0]], 1):
        pdf.circle(x(window), precision_y(value), 1 if windows > 60 else 1.25, stroke=0, fill=1)
    if config["exponents"]:
        text("80% precision", right - 3, precision_y(PRECISION_BOUND) - 11, size=7, color="#141C24", align="right")
    else:
        # Keep the threshold label above dense packet-trace curves.
        pdf.saveState()
        pdf.setStrokeColor(HexColor("#141C24"))
        pdf.setDash(2, 2)
        pdf.setLineWidth(0.7)
        pdf.line(right - 58, precision_top + 10, right - 48, precision_top + 10)
        pdf.restoreState()
        text("80% precision", right, precision_top + 8, size=7, color="#141C24", align="right")

    pdf.saveState()
    pdf.translate(9, (precision_bottom + precision_top) / 2)
    pdf.rotate(90)
    text("Precision", 0, 0, size=8, align="center")
    pdf.restoreState()
    tick_step = 20 if windows == 100 else max(1, math.ceil(windows / 6))
    for tick in sorted({1, windows, *range(tick_step, windows + 1, tick_step)}):
        pdf.setStrokeColor(HexColor("#ABB6C2"))
        pdf.setLineWidth(0.7)
        pdf.line(x(tick), precision_bottom, x(tick), precision_bottom - 3)
        text(str(tick), x(tick), precision_bottom - 13, size=7.5, color="#526171", align="center")
    text("Window", (left + right) / 2, precision_bottom - 26, size=8, align="center")

    # SCREAM's bar combines CMS counters and its internally maintained keys.
    # Self-mending and fixed CMS count counters; external scoring maps are omitted.
    for tick in range(0, memory_limit + 1, memory_tick_step):
        yy = memory_y(tick)
        pdf.setStrokeColor(HexColor("#DCE2E8"))
        pdf.setLineWidth(0.4)
        pdf.line(left, yy, right, yy)
        text(f"{tick:,}", left - 5, yy - 2.5, size=7, color="#526171", align="right")
    for index, (algorithm, _, color, _, _) in enumerate(series):
        center = left + (index + 0.5) / len(series) * (right - left)
        entries = metrics[algorithm]["entries"]
        if not 0 <= entries <= memory_limit:
            raise ValueError(f"storage outside axis limits for {algorithm}")
        pdf.setFillColor(HexColor(color))
        pdf.rect(center - 16, memory_bottom, 32, memory_y(entries) - memory_bottom, stroke=0, fill=1)
        value = f"{entries:,.0f}" if algorithm.startswith("cms_fixed") else f"{entries:,.1f}"
        text(value, center, memory_y(entries) + 4, "Helvetica-Bold", 7.5, align="center")
        label = ("Self-mending", "SCREAM", "Fixed CMS")[index]
        text(label, center, 25, size=7.5, align="center")
        text(f'{metrics[algorithm]["within"]}/{total_windows}', center, 10, "Helvetica-Bold", 8, align="center")
    pdf.saveState()
    pdf.translate(9, (memory_bottom + memory_top) / 2)
    pdf.rotate(90)
    text("Mean storage entries", 0, 0, size=8, align="center")
    pdf.restoreState()
    pdf.showPage()
    pdf.save()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, required=True)
    parser.add_argument("--stream-label", help="dataset label above packet-trace curves")
    args = parser.parse_args()
    curves, metrics, config = read_log(args.log)
    if args.stream_label:
        config["stream_label"] = args.stream_label
    OUT.mkdir(parents=True, exist_ok=True)
    destination = OUT / f'{config["prefix"]}.pdf'
    draw(curves, metrics, config, destination)
    for algorithm, _, _, _, _ in config["series"]:
        print(algorithm, metrics[algorithm])
    print(destination)


if __name__ == "__main__":
    main()
