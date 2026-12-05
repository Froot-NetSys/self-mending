"""Plot the distinct-key or frequency-weighted virtual-merge benchmark."""

import argparse
import math
import re
import statistics
from collections import defaultdict
from pathlib import Path

from reportlab.lib.colors import HexColor
from reportlab.pdfgen import canvas


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--group", choices=("random", "weighted"), default="random")
    args = parser.parse_args()
    sizes, seeds = (50, 100, 500, 1000, 5000), (73, 74, 75)
    pattern = re.compile(
        r"^Benchmark(?:Mawi)?VirtualMergeComparison/seed=(\d+)/windows=(4|16)/"
        + args.group
        + r"=(\d+)/(merge|separate)\s+\d+\s+([\d.]+) ns/op"
    )
    samples = defaultdict(list)
    for line in args.log.read_text(encoding="utf-8-sig").splitlines():
        match = pattern.match(line)
        if match:
            seed, windows, size, method, ns = match.groups()
            if int(size) in sizes:
                samples[int(seed), int(windows), int(size), method].append(float(ns) / 1000)
    expected = {
        (seed, windows, size, method)
        for seed in seeds
        for windows in (4, 16)
        for size in sizes
        for method in ("merge", "separate")
    }
    if set(samples) != expected or any(len(v) != 5 or min(v) <= 0 for v in samples.values()):
        raise ValueError("Expected five positive timings for every seed, range, batch size, and method")

    def summary(windows, size, method):
        values = [statistics.median(samples[seed, windows, size, method]) for seed in seeds]
        return statistics.mean(values), min(values), max(values)

    medians = [statistics.median(v) for v in samples.values()]
    y_min, y_max = min(medians) * 0.7, max(medians) * 1.6
    left, right, padding, height = 46, 235, 8, 104

    def xpos(size):
        return left + padding + (right - left - 2 * padding) * math.log(size / 50) / math.log(100)

    def ypos(value, bottom):
        return bottom + height * math.log(value / y_min) / math.log(y_max / y_min)

    blue, orange = HexColor("#0072B2"), HexColor("#D55E00")
    text, muted = HexColor("#263545"), HexColor("#526171")
    grid, border = HexColor("#DCE2E8"), HexColor("#ABB6C2")
    output = args.output.with_suffix(".pdf")
    output.parent.mkdir(parents=True, exist_ok=True)
    c = canvas.Canvas(str(output), pagesize=(252, 311), pageCompression=1)
    c.setTitle(output.stem)
    for x, label, color in ((13, "Merge + query", blue), (132, "Query + sum", orange)):
        c.setStrokeColor(color)
        c.setFillColor(color)
        c.setLineWidth(1.3)
        c.line(x, 297, x + 17, 297)
        c.circle(x + 8.5, 297, 1.9, stroke=0, fill=1)
        c.setFillColor(text)
        c.setFont("Helvetica", 7.7)
        c.drawString(x + 22, 294.5, label)

    for windows, bottom in ((4, 168), (16, 36)):
        top = bottom + height
        c.setFillColor(text)
        c.setFont("Helvetica-Bold", 7.7)
        c.drawString(left, top + 6, f"{windows} windows")
        for exponent in range(math.floor(math.log10(y_min)), math.ceil(math.log10(y_max)) + 1):
            for factor in (1, 5):
                tick = factor * 10**exponent
                if not y_min < tick < y_max:
                    continue
                y = ypos(tick, bottom)
                c.setStrokeColor(grid)
                c.setLineWidth(0.4)
                c.line(left, y, right, y)
                c.setFillColor(muted)
                c.setFont("Helvetica", 7)
                c.drawRightString(left - 5, y - 2.2, f"{tick:,g}")
        for size in sizes:
            x = xpos(size)
            c.setStrokeColor(grid)
            c.setLineWidth(0.4)
            c.line(x, bottom, x, top)
            if windows == 16:
                c.setFillColor(muted)
                c.setFont("Helvetica", 7.5)
                c.drawCentredString(x, bottom - 13, f"{size:,}")
        c.setStrokeColor(border)
        c.setLineWidth(0.6)
        c.rect(left, bottom, right - left, height, fill=0, stroke=1)
        for method, color in (("merge", blue), ("separate", orange)):
            points = [(xpos(size), *[ypos(v, bottom) for v in summary(windows, size, method)]) for size in sizes]
            c.setStrokeColor(color)
            c.setFillColor(color)
            c.setLineWidth(1.3)
            path = c.beginPath()
            path.moveTo(points[0][0], points[0][1])
            for x, y, _, _ in points[1:]:
                path.lineTo(x, y)
            c.drawPath(path, stroke=1, fill=0)
            c.setLineWidth(0.6)
            for x, y, lo, hi in points:
                assert left < x - 2.4 < x + 2.4 < right and bottom < lo <= hi < top
                c.line(x, lo, x, hi)
                c.line(x - 2.4, lo, x + 2.4, lo)
                c.line(x - 2.4, hi, x + 2.4, hi)
                c.circle(x, y, 1.9, stroke=0, fill=1)
        merged, separate = [summary(windows, 5000, method)[0] for method in ("merge", "separate")]
        print(f"windows={windows} keys=5000 merged_us={merged:.6f} separate_us={separate:.6f} latency_reduction={1-merged/separate:.6%}")

    xlabel = "Distinct keys" if args.group == "random" else "Frequency-weighted queries"
    c.setFillColor(text)
    c.setFont("Helvetica", 8)
    c.drawCentredString((left + right) / 2, 9, xlabel + " per batch (log scale)")
    c.saveState()
    c.translate(9, 154)
    c.rotate(90)
    c.drawCentredString(0, 0, "Batch latency (\u00b5s, log scale)")
    c.restoreState()
    c.showPage()
    c.save()
    print(output.resolve())


if __name__ == "__main__":
    main()
