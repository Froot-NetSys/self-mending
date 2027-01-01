| cell (budget) | old-fine pick | new-fine pick | replay mem old-fine → new-fine | replay peak old-fine → new-fine | replay over-T old-fine → new-fine | verdict |
|---|---|---|---|---|---|---|
| src T1 (2/56) | `f1024@336400` | `f1024@336400` | 0.74x → 0.74x | 1.12x → 1.12x | 2 → 2 | tie |
| src T2 (2/56) | `@565700` | `@565700` | 0.80x → 0.82x | 1.07x → 1.20x | 1 → 0 | tie (fewer replay over-T, higher peak) |
| src T3 (2/56) | `@951400` | `@951400` | 0.77x → 0.76x | 1.16x → 1.16x | 1 → 1 | tie |
| src T4 (2/56) | `@1.234e+06` | `@1.234e+06` | 0.75x → 0.76x | 1.19x → 1.19x | 1 → 1 | tie |
| src T5 (2/56) | `@1.6e+06` | `@1.467e+06` | 0.76x → 0.82x | 1.10x → 1.32x | 2 → 0 | **new-fine worse** (fewer replay over-T, higher peak) |
| tw49 T1 (34/687) | `@6169` | `@8724` | 0.90x → 0.80x | 1.93x → 1.93x | 30 → 33 | **new-fine better** (more replay over-T) |
| tw49 T2 (34/687) | `@17450` | `@22630` | 0.79x → 0.72x | 1.92x → 1.60x | 29 → 34 | **new-fine better** (more replay over-T, lower peak) |
| tw49 T3 (34/687) | `f1024@32000` | `@34900` | 0.72x → 0.70x | 1.69x → 1.69x | 29 → 32 | **new-fine better** (more replay over-T) |
| tw49 T4 (34/687) | `f1024@38050` | `@49350` | 0.75x → 0.68x | 1.71x → 1.49x | 32 → 33 | **new-fine better** (more replay over-T, lower peak) |
| tw49 T5 (34/687) | `f1024@58690` | `@58690` | 0.70x → 0.70x | 1.45x → 1.45x | 28 → 21 | tie (fewer replay over-T) |
| step T1 (5/119) | `f1024@141.4` | `@1468` | 1.05x → 0.44x | 4.15x → 1.73x | 5 → 5 | **new-fine better** (lower peak) |
| step T2 (5/119) | `@2691` | `f1024@5872` | 0.39x → 0.25x | 1.63x → 0.95x | 5 → 3 | **new-fine better** (fewer replay over-T, lower peak) |
| step T3 (5/119) | `@4150` | `@7615` | 0.43x → 0.30x | 1.69x → 1.12x | 5 → 5 | **new-fine better** (lower peak) |
| step T4 (5/119) | `f1024@11740` | `f1024@11740` | 0.24x → 0.25x | 0.91x → 0.91x | 5 → 3 | tie (fewer replay over-T) |
| step T5 (5/119) | `f1024@13960` | `@12810` | 0.26x → 0.30x | 0.97x → 0.97x | 5 → 4 | **new-fine worse** (fewer replay over-T) |
| ramp T1 (5/119) | `@1600` | `@1601` | 0.41x → 0.41x | 1.56x → 1.56x | 4 → 5 | tie (more replay over-T) |
| ramp T2 (5/119) | `@4150` | `f1024@4152` | 0.36x → 0.36x | 1.25x → 1.25x | 2 → 2 | tie |
| ramp T3 (5/119) | `@6400` | `@6404` | 0.35x → 0.35x | 1.41x → 1.41x | 1 → 1 | tie |
| ramp T4 (5/119) | `f1024@9051` | `@9056` | 0.33x → 0.33x | 1.16x → 1.16x | 1 → 2 | tie (more replay over-T) |
| ramp T5 (5/119) | `f1024@11740` | `f1024@11740` | 0.34x → 0.34x | 1.25x → 1.25x | 5 → 4 | tie (fewer replay over-T) |

Verdict count (replay memory): new-fine better: 7, new-fine worse: 2, tie: 11
