# S2 (ramp): CMS-MeND (aligned_ewma:hold=6:grow=2, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 5 of 119 | 58809 (2,352) | 1364, 97 | `aligned_ewma:hold=6:grow=2@1600` | 4, 4, 4, 5, 4 | 957, 0.41x | 91750, 91750, 91750, 91750, 91750 |
| 2% | 5 of 119 | 36714 (1,469) | 899, 97 | `aligned_ewma:hold=6:grow=2@4150` | 2, 1, 3, 2, 1 | 525, 0.36x | 45875, 45875, 45875, 45875, 45875 |
| 3% | 5 of 119 | 27854 (1,114) | 861, 97 | `aligned_ewma:hold=6:grow=2@6400` | 1, 1, 1, 1, 1 | 387, 0.35x | 39321, 39321, 39321, 39321, 39321 |
| 4% | 5 of 119 | 22674 (907) | 740, 97 | `aligned_ewma:min=1024:hold=6:grow=2@9051` | 1, 1, 1, 1, 1 | 299, 0.33x | 26214, 26214, 26214, 26214, 26214 |
| 5% | 5 of 119 | 18357 (734) | 650, 96 | `aligned_ewma:min=1024:hold=6:grow=2@11740` | 5, 5, 4, 4, 5 | 249, 0.34x | 22937, 22937, 22937, 22937, 19660 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 119, 119, 119, 119, 119 | 119 | no | 203 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 119, 119, 119, 119, 119 | 119 | no | 205 | 0.09 |
| `aligned_ewma:hold=6:grow=2@13960` | 119, 119, 119, 119, 119 | 119 | no | 218 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 119, 119, 119, 119, 119 | 119 | no | 221 | 0.09 |
| `aligned_ewma:hold=6:grow=2@12800` | 119, 119, 119, 119, 119 | 119 | no | 232 | 0.10 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 119, 119, 119, 119, 119 | 119 | no | 234 | 0.10 |
| `aligned_ewma:hold=6:grow=2@11740` | 119, 119, 119, 119, 119 | 119 | no | 247 | 0.11 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 119, 119, 119, 119, 119 | 119 | no | 249 | 0.11 |
| `aligned_ewma:hold=6:grow=2@10760` | 119, 119, 119, 119, 119 | 119 | no | 264 | 0.11 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 119, 119, 119, 119, 119 | 119 | no | 264 | 0.11 |
| `aligned_ewma:hold=6:grow=2@9870` | 119, 119, 119, 119, 119 | 119 | no | 280 | 0.12 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 119, 119, 119, 119, 119 | 119 | no | 282 | 0.12 |
| `aligned_ewma:hold=6:grow=2@9051` | 119, 119, 119, 119, 119 | 119 | no | 298 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 119, 119, 119, 119, 119 | 119 | no | 299 | 0.13 |
| `aligned_ewma:hold=6:grow=2@8300` | 119, 119, 119, 119, 119 | 119 | no | 317 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 119, 119, 119, 119, 119 | 119 | no | 317 | 0.13 |
| `aligned_ewma:hold=6:grow=2@7611` | 119, 119, 119, 119, 119 | 119 | no | 337 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 119, 119, 119, 119, 119 | 119 | no | 338 | 0.14 |
| `aligned_ewma:hold=6:grow=2@6979` | 119, 119, 119, 119, 119 | 119 | no | 362 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 119, 119, 119, 119, 119 | 119 | no | 363 | 0.15 |
| `aligned_ewma:hold=6:grow=2@6400` | 119, 119, 119, 119, 119 | 119 | no | 387 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 119, 119, 119, 119, 119 | 119 | no | 389 | 0.17 |
| `aligned_ewma:hold=6:grow=2@5869` | 119, 119, 119, 119, 119 | 119 | no | 414 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 119, 119, 119, 119, 119 | 119 | no | 415 | 0.18 |
| `aligned_ewma:hold=6:grow=2@5382` | 119, 119, 119, 119, 119 | 119 | no | 439 | 0.19 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 119, 119, 119, 119, 119 | 119 | no | 442 | 0.19 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 119, 119, 119, 119, 119 | 119 | no | 467 | 0.20 |
| `aligned_ewma:hold=6:grow=2@4935` | 119, 119, 119, 119, 119 | 119 | no | 468 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 118, 118, 118, 119, 118 | 118 | no | 494 | 0.21 |
| `aligned_ewma:hold=6:grow=2@4525` | 118, 118, 118, 118, 118 | 118 | no | 496 | 0.21 |
| `aligned_ewma:hold=6:grow=2@4150` | 117, 113, 117, 117, 117 | 117 | no | 525 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 117, 114, 117, 118, 117 | 117 | no | 525 | 0.22 |
| `aligned_ewma:hold=6:grow=2@3805` | 118, 103, 114, 118, 118 | 118 | no | 556 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 112, 114, 113, 118, 114 | 114 | no | 558 | 0.24 |
| `aligned_ewma:hold=6:grow=2@3490` | 109, 108, 109, 108, 111 | 109 | no | 584 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 110, 109, 108, 109, 108 | 109 | no | 588 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 94, 92, 102, 100, 99 | 99 | no | 621 | 0.26 |
| `aligned_ewma:hold=6:grow=2@3200` | 95, 94, 96, 97, 102 | 96 | no | 621 | 0.26 |
| `aligned_ewma:hold=6:grow=2@2934` | 76, 74, 71, 70, 73 | 73 | no | 655 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 68, 77, 67, 74, 74 | 74 | no | 659 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 46, 48, 50, 51, 48 | 48 | no | 694 | 0.29 |
| `aligned_ewma:hold=6:grow=2@2691` | 47, 50, 48, 47, 49 | 48 | no | 695 | 0.30 |
| `aligned_ewma:hold=6:grow=2@2468` | 29, 29, 27, 28, 27 | 28 | no | 737 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 26, 30, 25, 27, 29 | 27 | no | 739 | 0.31 |
| `aligned_ewma:hold=6:grow=2@2263` | 16, 16, 13, 14, 15 | 15 | no | 781 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 14, 15, 16, 14, 15 | 15 | no | 784 | 0.33 |
| `aligned_ewma:hold=6:grow=2@2075` | 10, 10, 10, 10, 8 | 10 | no | 827 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 11, 9, 9, 8, 9 | 9 | no | 828 | 0.35 |
| `aligned_ewma:hold=6:grow=2@1903` | 7, 6, 5, 8, 8 | 7 | no | 864 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 6, 8, 6, 8, 8 | 8 | no | 866 | 0.37 |
| `aligned_ewma:hold=6:grow=2@1745` | 7, 7, 7, 5, 7 | 7 | no | 910 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 8, 6, 8, 7, 7 | 7 | no | 914 | 0.39 |
| `aligned_ewma:hold=6:grow=2@1600` | 4, 4, 4, 5, 4 | 4 | yes | 957 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 4, 4, 5, 5, 4 | 4 | yes | 959 | 0.41 |
| `aligned_ewma:hold=6:grow=2@1467` | 4, 3, 3, 4, 3 | 3 | yes | 1,001 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 4, 3, 3, 3, 4 | 3 | yes | 1,004 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 3, 2, 3, 2, 2 | 2 | yes | 1,058 | 0.45 |
| `aligned_ewma:hold=6:grow=2@1345` | 2, 3, 3, 2, 2 | 2 | yes | 1,059 | 0.45 |
| `aligned_ewma:hold=6:grow=2@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,100 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,103 | 0.47 |
| `aligned_ewma:hold=6:grow=2@1131` | 2, 2, 2, 2, 2 | 2 | yes | 1,149 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2@1131` | 2, 2, 2, 2, 2 | 2 | yes | 1,154 | 0.49 |
| `aligned_ewma:hold=6:grow=2@1037` | 2, 2, 2, 2, 2 | 2 | yes | 1,205 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2@1037` | 2, 1, 1, 2, 2 | 2 | yes | 1,211 | 0.51 |
| `aligned_ewma:hold=6:grow=2@951.4` | 1, 1, 1, 1, 1 | 1 | yes | 1,255 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@951.4` | 1, 1, 1, 1, 2 | 1 | yes | 1,259 | 0.54 |
| `aligned_ewma:hold=6:grow=2@872.4` | 1, 1, 1, 1, 1 | 1 | yes | 1,313 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@872.4` | 1, 1, 1, 1, 1 | 1 | yes | 1,315 | 0.56 |
| `aligned_ewma:hold=6:grow=2@800` | 1, 1, 1, 1, 1 | 1 | yes | 1,366 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@800` | 1, 1, 1, 1, 1 | 1 | yes | 1,368 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@733.6` | 1, 1, 1, 1, 1 | 1 | yes | 1,436 | 0.61 |
| `aligned_ewma:hold=6:grow=2@733.6` | 1, 1, 1, 1, 1 | 1 | yes | 1,436 | 0.61 |
| `aligned_ewma:hold=6:grow=2@672.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,496 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@672.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,505 | 0.64 |
| `aligned_ewma:hold=6:grow=2@616.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,551 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@616.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,569 | 0.67 |
| `aligned_ewma:hold=6:grow=2@565.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,617 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@565.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,632 | 0.69 |
| `aligned_ewma:hold=6:grow=2@518.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,676 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2@518.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,701 | 0.72 |
| `aligned_ewma:hold=6:grow=2@475.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,750 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@475.7` | 1, 1, 1, 1, 1 | 1 | yes | 1,759 | 0.75 |
| `aligned_ewma:hold=6:grow=2@436.2` | 1, 1, 1, 1, 1 | 1 | yes | 1,822 | 0.77 |
| `aligned_ewma:min=1024:hold=6:grow=2@436.2` | 1, 1, 1, 1, 1 | 1 | yes | 1,826 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@400` | 1, 1, 1, 1, 1 | 1 | yes | 1,887 | 0.80 |
| `aligned_ewma:hold=6:grow=2@400` | 1, 1, 1, 1, 1 | 1 | yes | 1,894 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@366.8` | 1, 1, 1, 1, 1 | 1 | yes | 1,967 | 0.84 |
| `aligned_ewma:hold=6:grow=2@366.8` | 1, 1, 1, 1, 1 | 1 | yes | 1,968 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2@336.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,038 | 0.87 |
| `aligned_ewma:hold=6:grow=2@336.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,041 | 0.87 |
| `aligned_ewma:hold=6:grow=2@308.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,116 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@308.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,117 | 0.90 |
| `aligned_ewma:hold=6:grow=2@282.8` | 1, 1, 1, 1, 1 | 1 | yes | 2,169 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@282.8` | 1, 1, 1, 1, 1 | 1 | yes | 2,185 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@259.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,247 | 0.96 |
| `aligned_ewma:hold=6:grow=2@259.4` | 1, 1, 1, 1, 1 | 1 | yes | 2,261 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2@237.8` | 1, 1, 1, 1, 1 | 1 | yes | 2,341 | 1.00 |
| `aligned_ewma:hold=6:grow=2@237.8` | 1, 1, 1, 1, 1 | 1 | yes | 2,350 | 1.00 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 98, 98, 98, 98, 98 | 98 | no | 205 | 0.14 |
| `aligned_ewma:hold=6:grow=2@13960` | 113, 113, 113, 113, 113 | 113 | no | 218 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 98, 98, 98, 98, 98 | 98 | no | 221 | 0.15 |
| `aligned_ewma:hold=6:grow=2@12800` | 113, 113, 113, 113, 113 | 113 | no | 232 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 98, 98, 98, 98, 98 | 98 | no | 234 | 0.16 |
| `aligned_ewma:hold=6:grow=2@11740` | 113, 113, 113, 113, 113 | 113 | no | 247 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 98, 98, 98, 98, 98 | 98 | no | 249 | 0.17 |
| `aligned_ewma:hold=6:grow=2@10760` | 113, 113, 113, 113, 113 | 113 | no | 264 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 98, 98, 98, 98, 98 | 98 | no | 264 | 0.18 |
| `aligned_ewma:hold=6:grow=2@9870` | 113, 113, 113, 113, 113 | 113 | no | 280 | 0.19 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 98, 98, 98, 98, 98 | 98 | no | 282 | 0.19 |
| `aligned_ewma:hold=6:grow=2@9051` | 113, 113, 113, 113, 113 | 113 | no | 298 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 98, 98, 98, 98, 98 | 98 | no | 299 | 0.20 |
| `aligned_ewma:hold=6:grow=2@8300` | 113, 113, 113, 113, 113 | 113 | no | 317 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 98, 98, 98, 98, 98 | 98 | no | 317 | 0.22 |
| `aligned_ewma:hold=6:grow=2@7611` | 113, 113, 113, 113, 113 | 113 | no | 337 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 98, 98, 98, 98, 98 | 98 | no | 338 | 0.23 |
| `aligned_ewma:hold=6:grow=2@6979` | 110, 111, 112, 111, 112 | 111 | no | 362 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 93, 92, 97, 95, 96 | 95 | no | 363 | 0.25 |
| `aligned_ewma:hold=6:grow=2@6400` | 101, 103, 100, 102, 100 | 101 | no | 387 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 90, 88, 88, 87, 87 | 88 | no | 389 | 0.26 |
| `aligned_ewma:hold=6:grow=2@5869` | 75, 76, 74, 73, 76 | 75 | no | 414 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 73, 69, 72, 72, 73 | 72 | no | 415 | 0.28 |
| `aligned_ewma:hold=6:grow=2@5382` | 44, 45, 42, 41, 44 | 44 | no | 439 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 41, 44, 47, 46, 44 | 44 | no | 442 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 19, 22, 22, 21, 22 | 22 | no | 467 | 0.32 |
| `aligned_ewma:hold=6:grow=2@4935` | 19, 19, 24, 21, 20 | 20 | no | 468 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 6, 7, 8, 6, 6 | 6 | no | 494 | 0.34 |
| `aligned_ewma:hold=6:grow=2@4525` | 6, 7, 6, 7, 6 | 6 | no | 496 | 0.34 |
| `aligned_ewma:hold=6:grow=2@4150` | 2, 1, 3, 2, 1 | 2 | yes | 525 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 2, 1, 2, 1, 2 | 2 | yes | 525 | 0.36 |
| `aligned_ewma:hold=6:grow=2@3805` | 0, 1, 1, 0, 1 | 1 | yes | 556 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 1, 1, 0, 1, 0 | 1 | yes | 558 | 0.38 |
| `aligned_ewma:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 588 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.42 |
| `aligned_ewma:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.42 |
| `aligned_ewma:hold=6:grow=2@2934` | 0, 0, 0, 1, 1 | 0 | yes | 655 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 1, 0, 1, 0, 0 | 0 | yes | 659 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.47 |
| `aligned_ewma:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 695 | 0.47 |
| `aligned_ewma:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 737 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.50 |
| `aligned_ewma:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 781 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 784 | 0.53 |
| `aligned_ewma:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 827 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 828 | 0.56 |
| `aligned_ewma:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 864 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 866 | 0.59 |
| `aligned_ewma:hold=6:grow=2@1745` | 0, 0, 0, 0, 0 | 0 | yes | 910 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 0, 0, 0, 0, 0 | 0 | yes | 914 | 0.62 |
| `aligned_ewma:hold=6:grow=2@1600` | 0, 0, 0, 0, 0 | 0 | yes | 957 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 0, 0, 0, 0, 0 | 0 | yes | 959 | 0.65 |
| `aligned_ewma:hold=6:grow=2@1467` | 0, 0, 0, 0, 0 | 0 | yes | 1,001 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 0, 0, 0, 0, 0 | 0 | yes | 1,004 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 0, 0, 0, 0, 0 | 0 | yes | 1,058 | 0.72 |
| `aligned_ewma:hold=6:grow=2@1345` | 0, 0, 0, 0, 0 | 0 | yes | 1,059 | 0.72 |
| `aligned_ewma:hold=6:grow=2@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,100 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,103 | 0.75 |
| `aligned_ewma:hold=6:grow=2@1131` | 0, 0, 0, 0, 0 | 0 | yes | 1,149 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@1131` | 0, 0, 0, 0, 0 | 0 | yes | 1,154 | 0.79 |
| `aligned_ewma:hold=6:grow=2@1037` | 0, 0, 0, 0, 0 | 0 | yes | 1,205 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2@1037` | 0, 0, 0, 0, 0 | 0 | yes | 1,211 | 0.82 |
| `aligned_ewma:hold=6:grow=2@951.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,255 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2@951.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,259 | 0.86 |
| `aligned_ewma:hold=6:grow=2@872.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,313 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2@872.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,315 | 0.90 |
| `aligned_ewma:hold=6:grow=2@800` | 0, 0, 0, 0, 0 | 0 | yes | 1,366 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@800` | 0, 0, 0, 0, 0 | 0 | yes | 1,368 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@733.6` | 0, 0, 0, 0, 0 | 0 | yes | 1,436 | 0.98 |
| `aligned_ewma:hold=6:grow=2@733.6` | 0, 0, 0, 0, 0 | 0 | yes | 1,436 | 0.98 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 95, 95, 95, 95, 95 | 95 | no | 205 | 0.18 |
| `aligned_ewma:hold=6:grow=2@13960` | 113, 113, 113, 113, 113 | 113 | no | 218 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 95, 95, 95, 95, 95 | 95 | no | 221 | 0.20 |
| `aligned_ewma:hold=6:grow=2@12800` | 113, 113, 113, 113, 113 | 113 | no | 232 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 95, 95, 95, 95, 95 | 95 | no | 234 | 0.21 |
| `aligned_ewma:hold=6:grow=2@11740` | 111, 111, 111, 111, 111 | 111 | no | 247 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 95, 95, 95, 95, 95 | 95 | no | 249 | 0.22 |
| `aligned_ewma:hold=6:grow=2@10760` | 108, 108, 110, 110, 110 | 110 | no | 264 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 94, 94, 94, 94, 94 | 94 | no | 264 | 0.24 |
| `aligned_ewma:hold=6:grow=2@9870` | 100, 100, 103, 100, 104 | 100 | no | 280 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 92, 91, 91, 92, 91 | 91 | no | 282 | 0.25 |
| `aligned_ewma:hold=6:grow=2@9051` | 91, 91, 93, 90, 91 | 91 | no | 298 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 81, 83, 82, 81, 81 | 81 | no | 299 | 0.27 |
| `aligned_ewma:hold=6:grow=2@8300` | 70, 75, 75, 74, 72 | 74 | no | 317 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 62, 63, 63, 64, 65 | 63 | no | 317 | 0.28 |
| `aligned_ewma:hold=6:grow=2@7611` | 34, 34, 37, 39, 35 | 35 | no | 337 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 31, 31, 32, 33, 33 | 32 | no | 338 | 0.30 |
| `aligned_ewma:hold=6:grow=2@6979` | 10, 8, 8, 10, 9 | 9 | no | 362 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 9, 9, 9, 8, 7 | 9 | no | 363 | 0.33 |
| `aligned_ewma:hold=6:grow=2@6400` | 1, 1, 1, 1, 1 | 1 | yes | 387 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 1, 1, 1, 1, 1 | 1 | yes | 389 | 0.35 |
| `aligned_ewma:hold=6:grow=2@5869` | 0, 0, 0, 0, 0 | 0 | yes | 414 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 0, 0, 1, 1, 0 | 0 | yes | 415 | 0.37 |
| `aligned_ewma:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 442 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 467 | 0.42 |
| `aligned_ewma:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.44 |
| `aligned_ewma:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.45 |
| `aligned_ewma:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.47 |
| `aligned_ewma:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 556 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 558 | 0.50 |
| `aligned_ewma:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 588 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.56 |
| `aligned_ewma:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.56 |
| `aligned_ewma:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 655 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 659 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.62 |
| `aligned_ewma:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 695 | 0.62 |
| `aligned_ewma:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 737 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.66 |
| `aligned_ewma:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 781 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 784 | 0.70 |
| `aligned_ewma:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 827 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 828 | 0.74 |
| `aligned_ewma:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 864 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 866 | 0.78 |
| `aligned_ewma:hold=6:grow=2@1745` | 0, 0, 0, 0, 0 | 0 | yes | 910 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 0, 0, 0, 0, 0 | 0 | yes | 914 | 0.82 |
| `aligned_ewma:hold=6:grow=2@1600` | 0, 0, 0, 0, 0 | 0 | yes | 957 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 0, 0, 0, 0, 0 | 0 | yes | 959 | 0.86 |
| `aligned_ewma:hold=6:grow=2@1467` | 0, 0, 0, 0, 0 | 0 | yes | 1,001 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 0, 0, 0, 0, 0 | 0 | yes | 1,004 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 0, 0, 0, 0, 0 | 0 | yes | 1,058 | 0.95 |
| `aligned_ewma:hold=6:grow=2@1345` | 0, 0, 0, 0, 0 | 0 | yes | 1,059 | 0.95 |
| `aligned_ewma:hold=6:grow=2@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,100 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,103 | 0.99 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 91, 91, 91, 91, 91 | 91 | no | 205 | 0.23 |
| `aligned_ewma:hold=6:grow=2@13960` | 111, 110, 112, 111, 112 | 111 | no | 218 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 90, 90, 90, 89, 90 | 90 | no | 221 | 0.24 |
| `aligned_ewma:hold=6:grow=2@12800` | 103, 103, 103, 103, 103 | 103 | no | 232 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 83, 83, 83, 82, 83 | 83 | no | 234 | 0.26 |
| `aligned_ewma:hold=6:grow=2@11740` | 85, 82, 83, 82, 84 | 83 | no | 247 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 69, 67, 68, 68, 70 | 68 | no | 249 | 0.27 |
| `aligned_ewma:hold=6:grow=2@10760` | 55, 55, 58, 56, 56 | 56 | no | 264 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 45, 46, 45, 41, 46 | 45 | no | 264 | 0.29 |
| `aligned_ewma:hold=6:grow=2@9870` | 12, 17, 11, 14, 13 | 13 | no | 280 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 11, 11, 9, 12, 9 | 11 | no | 282 | 0.31 |
| `aligned_ewma:hold=6:grow=2@9051` | 2, 2, 2, 2, 3 | 2 | yes | 298 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 1, 1, 1, 1, 1 | 1 | yes | 299 | 0.33 |
| `aligned_ewma:hold=6:grow=2@8300` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.35 |
| `aligned_ewma:hold=6:grow=2@7611` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 0, 0, 0, 0, 0 | 0 | yes | 338 | 0.37 |
| `aligned_ewma:hold=6:grow=2@6979` | 0, 0, 0, 0, 0 | 0 | yes | 362 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 0, 0, 0, 0, 0 | 0 | yes | 363 | 0.40 |
| `aligned_ewma:hold=6:grow=2@6400` | 0, 0, 0, 0, 0 | 0 | yes | 387 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 0, 0, 0, 0, 0 | 0 | yes | 389 | 0.43 |
| `aligned_ewma:hold=6:grow=2@5869` | 0, 0, 0, 0, 0 | 0 | yes | 414 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 0, 0, 0, 0, 0 | 0 | yes | 415 | 0.46 |
| `aligned_ewma:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 442 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 467 | 0.52 |
| `aligned_ewma:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.54 |
| `aligned_ewma:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.55 |
| `aligned_ewma:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.58 |
| `aligned_ewma:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 556 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 558 | 0.61 |
| `aligned_ewma:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 588 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.68 |
| `aligned_ewma:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.69 |
| `aligned_ewma:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 655 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 659 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.76 |
| `aligned_ewma:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 695 | 0.77 |
| `aligned_ewma:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 737 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.82 |
| `aligned_ewma:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 781 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 0, 0, 0, 0, 0 | 0 | yes | 784 | 0.86 |
| `aligned_ewma:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 827 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 0, 0, 0, 0, 0 | 0 | yes | 828 | 0.91 |
| `aligned_ewma:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 864 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 0, 0, 0, 0, 0 | 0 | yes | 866 | 0.95 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 99, 100, 97, 101, 98 | 99 | no | 203 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 74, 73, 75, 74, 75 | 74 | no | 205 | 0.28 |
| `aligned_ewma:hold=6:grow=2@13960` | 65, 70, 67, 67, 69 | 67 | no | 218 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 54, 55, 57, 55, 55 | 55 | no | 221 | 0.30 |
| `aligned_ewma:hold=6:grow=2@12800` | 31, 32, 31, 32, 31 | 31 | no | 232 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 27, 26, 26, 24, 27 | 26 | no | 234 | 0.32 |
| `aligned_ewma:hold=6:grow=2@11740` | 9, 7, 5, 7, 8 | 7 | no | 247 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 5, 5, 4, 4, 5 | 5 | yes | 249 | 0.34 |
| `aligned_ewma:hold=6:grow=2@10760` | 2, 2, 2, 2, 2 | 2 | yes | 264 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 1, 1, 1, 1, 1 | 1 | yes | 264 | 0.36 |
| `aligned_ewma:hold=6:grow=2@9870` | 1, 2, 0, 1, 0 | 1 | yes | 280 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 0, 0, 0, 0, 0 | 0 | yes | 282 | 0.38 |
| `aligned_ewma:hold=6:grow=2@9051` | 0, 0, 0, 0, 0 | 0 | yes | 298 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 0, 0, 0, 0, 0 | 0 | yes | 299 | 0.41 |
| `aligned_ewma:hold=6:grow=2@8300` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.43 |
| `aligned_ewma:hold=6:grow=2@7611` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 0, 0, 0, 0, 0 | 0 | yes | 338 | 0.46 |
| `aligned_ewma:hold=6:grow=2@6979` | 0, 0, 0, 0, 0 | 0 | yes | 362 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 0, 0, 0, 0, 0 | 0 | yes | 363 | 0.49 |
| `aligned_ewma:hold=6:grow=2@6400` | 0, 0, 0, 0, 0 | 0 | yes | 387 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 0, 0, 0, 0, 0 | 0 | yes | 389 | 0.53 |
| `aligned_ewma:hold=6:grow=2@5869` | 0, 0, 0, 0, 0 | 0 | yes | 414 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 0, 0, 0, 0, 0 | 0 | yes | 415 | 0.57 |
| `aligned_ewma:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 0, 0, 0, 0, 0 | 0 | yes | 442 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 467 | 0.64 |
| `aligned_ewma:hold=6:grow=2@4935` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.67 |
| `aligned_ewma:hold=6:grow=2@4525` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.68 |
| `aligned_ewma:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 0, 0, 0, 0, 0 | 0 | yes | 525 | 0.72 |
| `aligned_ewma:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 556 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 0, 0, 0, 0, 0 | 0 | yes | 558 | 0.76 |
| `aligned_ewma:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 0, 0, 0, 0, 0 | 0 | yes | 588 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.85 |
| `aligned_ewma:hold=6:grow=2@3200` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.85 |
| `aligned_ewma:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 655 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 0, 0, 0, 0, 0 | 0 | yes | 659 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.94 |
| `aligned_ewma:hold=6:grow=2@2691` | 0, 0, 0, 0, 0 | 0 | yes | 695 | 0.95 |

