# S1 (step): CMS-MeND (aligned_ewma:hold=6:grow=2, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 5 of 119 | 75854 (3,034) | 1402, 30 | `aligned_ewma:min=1024:hold=6:grow=2@141.4` | 5, 5, 5, 5, 5 | 3,179, 1.05x | 367001, 314572, 314572, 367001, 314572 |
| 2% | 5 of 119 | 48393 (1,936) | 899, 36 | `aligned_ewma:hold=6:grow=2@2691` | 5, 5, 6, 5, 5 | 758, 0.39x | 78643, 78643, 78643, 78643, 78643 |
| 3% | 5 of 119 | 34968 (1,399) | 870, 34 | `aligned_ewma:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 603, 0.43x | 58982, 52428, 58982, 58982, 52428 |
| 4% | 5 of 119 | 28774 (1,151) | 773, 30 | `aligned_ewma:min=1024:hold=6:grow=2@11740` | 5, 5, 5, 5, 5 | 277, 0.24x | 26214, 29491, 26214, 26214, 29491 |
| 5% | 5 of 119 | 23678 (947) | 650, 30 | `aligned_ewma:min=1024:hold=6:grow=2@13960` | 5, 5, 5, 5, 5 | 247, 0.26x | 22937, 22937, 22937, 22937, 22937 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 110, 110, 110, 110, 110 | 110 | no | 235 | 0.08 |
| `aligned_ewma:hold=6:grow=2@13960` | 110, 110, 110, 110, 110 | 110 | no | 238 | 0.08 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 114, 114, 114, 114, 114 | 114 | no | 247 | 0.08 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 110, 110, 110, 110, 110 | 110 | no | 257 | 0.08 |
| `aligned_ewma:hold=6:grow=2@12800` | 109, 109, 109, 109, 109 | 109 | no | 273 | 0.09 |
| `aligned_ewma:hold=6:grow=2@11740` | 109, 109, 109, 109, 109 | 109 | no | 274 | 0.09 |
| `aligned_ewma:hold=6:grow=2@10760` | 109, 109, 109, 109, 109 | 109 | no | 274 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 114, 114, 114, 114, 114 | 114 | no | 277 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 114, 114, 114, 109, 114 | 114 | no | 277 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 114, 114, 114, 114, 114 | 114 | no | 307 | 0.10 |
| `aligned_ewma:hold=6:grow=2@9870` | 109, 109, 109, 109, 109 | 109 | no | 312 | 0.10 |
| `aligned_ewma:hold=6:grow=2@9051` | 109, 109, 109, 109, 109 | 109 | no | 346 | 0.11 |
| `aligned_ewma:hold=6:grow=2@8300` | 109, 109, 109, 109, 109 | 109 | no | 380 | 0.13 |
| `aligned_ewma:hold=6:grow=2@7611` | 114, 114, 114, 114, 114 | 114 | no | 386 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 109, 109, 109, 109, 109 | 109 | no | 390 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 109, 109, 109, 109, 109 | 109 | no | 390 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 109, 109, 113, 109, 110 | 109 | no | 390 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 114, 114, 114, 114, 114 | 114 | no | 393 | 0.13 |
| `aligned_ewma:hold=6:grow=2@6979` | 109, 113, 112, 109, 114 | 112 | no | 414 | 0.14 |
| `aligned_ewma:hold=6:grow=2@5869` | 113, 113, 113, 113, 113 | 113 | no | 451 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 113, 113, 113, 113, 113 | 113 | no | 451 | 0.15 |
| `aligned_ewma:hold=6:grow=2@6400` | 109, 109, 109, 109, 109 | 109 | no | 454 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 109, 109, 109, 109, 110 | 109 | no | 458 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 109, 109, 109, 109, 109 | 109 | no | 471 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 113, 113, 112, 112, 111 | 112 | no | 509 | 0.17 |
| `aligned_ewma:hold=6:grow=2@4935` | 112, 112, 112, 112, 113 | 112 | no | 509 | 0.17 |
| `aligned_ewma:hold=6:grow=2@5382` | 108, 108, 108, 108, 108 | 108 | no | 539 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 108, 108, 108, 108, 108 | 108 | no | 539 | 0.18 |
| `aligned_ewma:hold=6:grow=2@4150` | 89, 81, 108, 108, 103 | 103 | no | 603 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 97, 103, 104, 108, 104 | 104 | no | 603 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 105, 104, 105, 104, 104 | 104 | no | 611 | 0.20 |
| `aligned_ewma:hold=6:grow=2@4525` | 105, 103, 105, 106, 106 | 105 | no | 620 | 0.20 |
| `aligned_ewma:hold=6:grow=2@3805` | 82, 97, 93, 76, 82 | 82 | no | 672 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 97, 86, 103, 86, 80 | 86 | no | 673 | 0.22 |
| `aligned_ewma:hold=6:grow=2@3490` | 92, 92, 92, 92, 86 | 92 | no | 741 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 92, 92, 92, 98, 98 | 92 | no | 741 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 22, 26, 24, 30, 26 | 26 | no | 752 | 0.25 |
| `aligned_ewma:hold=6:grow=2@2934` | 23, 21, 30, 22, 23 | 23 | no | 752 | 0.25 |
| `aligned_ewma:hold=6:grow=2@2691` | 21, 19, 21, 21, 16 | 21 | no | 758 | 0.25 |
| `aligned_ewma:hold=6:grow=2@3200` | 80, 69, 69, 74, 69 | 69 | no | 769 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 74, 79, 69, 63, 63 | 69 | no | 770 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 17, 18, 17, 17, 16 | 17 | no | 797 | 0.26 |
| `aligned_ewma:hold=6:grow=2@2075` | 9, 10, 9, 9, 9 | 9 | no | 876 | 0.29 |
| `aligned_ewma:hold=6:grow=2@2468` | 12, 12, 10, 14, 10 | 12 | no | 915 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 10, 11, 10, 10, 10 | 10 | no | 915 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 11, 11, 11, 11, 8 | 11 | no | 937 | 0.31 |
| `aligned_ewma:hold=6:grow=2@2263` | 13, 13, 11, 10, 10 | 11 | no | 958 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 12, 10, 13, 10, 11 | 11 | no | 969 | 0.32 |
| `aligned_ewma:hold=6:grow=2@1903` | 12, 12, 12, 12, 14 | 12 | no | 1,065 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 12, 14, 12, 12, 13 | 12 | no | 1,066 | 0.35 |
| `aligned_ewma:hold=6:grow=2@1745` | 13, 16, 12, 14, 14 | 14 | no | 1,113 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 15, 12, 15, 10, 15 | 15 | no | 1,131 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 16, 16, 12, 14, 14 | 14 | no | 1,153 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 11, 9, 11, 9, 9 | 9 | no | 1,196 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 12, 9, 9, 8, 8 | 9 | no | 1,198 | 0.39 |
| `aligned_ewma:hold=6:grow=2@1600` | 16, 11, 12, 15, 11 | 12 | no | 1,206 | 0.40 |
| `aligned_ewma:hold=6:grow=2@1467` | 11, 11, 11, 8, 8 | 11 | no | 1,238 | 0.41 |
| `aligned_ewma:hold=6:grow=2@1345` | 10, 12, 11, 10, 9 | 10 | no | 1,258 | 0.41 |
| `aligned_ewma:hold=6:grow=2@1131` | 12, 8, 10, 10, 10 | 10 | no | 1,305 | 0.43 |
| `aligned_ewma:hold=6:grow=2@1234` | 9, 8, 9, 8, 8 | 8 | no | 1,317 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 11, 11, 10, 8, 12 | 11 | no | 1,364 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2@1131` | 9, 9, 12, 13, 10 | 10 | no | 1,438 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@800` | 6, 7, 6, 7, 7 | 7 | no | 1,459 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@1037` | 10, 9, 9, 9, 9 | 9 | no | 1,462 | 0.48 |
| `aligned_ewma:hold=6:grow=2@1037` | 9, 8, 9, 11, 7 | 9 | no | 1,492 | 0.49 |
| `aligned_ewma:hold=6:grow=2@951.4` | 8, 6, 7, 7, 7 | 7 | no | 1,523 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@951.4` | 9, 8, 7, 8, 7 | 8 | no | 1,530 | 0.50 |
| `aligned_ewma:hold=6:grow=2@872.4` | 6, 7, 6, 6, 7 | 6 | no | 1,531 | 0.50 |
| `aligned_ewma:hold=6:grow=2@800` | 7, 7, 7, 7, 7 | 7 | no | 1,567 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@872.4` | 6, 6, 6, 7, 7 | 6 | no | 1,569 | 0.52 |
| `aligned_ewma:hold=6:grow=2@733.6` | 7, 7, 7, 7, 7 | 7 | no | 1,772 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@733.6` | 7, 7, 7, 6, 7 | 7 | no | 1,776 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@672.7` | 7, 7, 7, 7, 7 | 7 | no | 1,792 | 0.59 |
| `aligned_ewma:hold=6:grow=2@672.7` | 7, 7, 7, 7, 7 | 7 | no | 1,796 | 0.59 |
| `aligned_ewma:hold=6:grow=2@565.7` | 7, 7, 7, 7, 6 | 7 | no | 1,799 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@616.9` | 7, 7, 7, 7, 6 | 7 | no | 1,822 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@565.7` | 7, 7, 7, 7, 7 | 7 | no | 1,864 | 0.61 |
| `aligned_ewma:hold=6:grow=2@616.9` | 7, 7, 6, 7, 6 | 7 | no | 1,893 | 0.62 |
| `aligned_ewma:hold=6:grow=2@518.7` | 7, 7, 7, 7, 7 | 7 | no | 2,038 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@436.2` | 6, 7, 7, 7, 7 | 7 | no | 2,095 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@518.7` | 6, 7, 7, 6, 6 | 6 | no | 2,100 | 0.69 |
| `aligned_ewma:hold=6:grow=2@436.2` | 7, 6, 7, 7, 7 | 7 | no | 2,149 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2@475.7` | 7, 7, 6, 7, 6 | 7 | no | 2,156 | 0.71 |
| `aligned_ewma:hold=6:grow=2@475.7` | 6, 7, 6, 7, 7 | 7 | no | 2,204 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@400` | 7, 6, 7, 6, 6 | 6 | no | 2,236 | 0.74 |
| `aligned_ewma:hold=6:grow=2@400` | 6, 7, 6, 6, 7 | 6 | no | 2,306 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@366.8` | 6, 6, 6, 6, 6 | 6 | no | 2,331 | 0.77 |
| `aligned_ewma:hold=6:grow=2@308.4` | 6, 6, 6, 6, 6 | 6 | no | 2,358 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@308.4` | 6, 6, 6, 6, 6 | 6 | no | 2,359 | 0.78 |
| `aligned_ewma:hold=6:grow=2@366.8` | 6, 6, 6, 6, 6 | 6 | no | 2,384 | 0.79 |
| `aligned_ewma:hold=6:grow=2@336.4` | 6, 6, 6, 6, 6 | 6 | no | 2,447 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@336.4` | 6, 6, 6, 6, 6 | 6 | no | 2,459 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@282.8` | 6, 6, 6, 6, 6 | 6 | no | 2,463 | 0.81 |
| `aligned_ewma:hold=6:grow=2@282.8` | 6, 6, 7, 6, 6 | 6 | no | 2,537 | 0.84 |
| `aligned_ewma:hold=6:grow=2@237.8` | 6, 6, 7, 6, 6 | 6 | no | 2,617 | 0.86 |
| `aligned_ewma:hold=6:grow=2@259.4` | 6, 6, 6, 6, 6 | 6 | no | 2,622 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@259.4` | 6, 6, 6, 6, 6 | 6 | no | 2,688 | 0.89 |
| `aligned_ewma:hold=6:grow=2@218.1` | 6, 6, 6, 6, 6 | 6 | no | 2,761 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2@237.8` | 6, 6, 6, 6, 6 | 6 | no | 2,880 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2@183.4` | 6, 6, 6, 6, 6 | 6 | no | 2,887 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2@218.1` | 6, 7, 6, 6, 6 | 6 | no | 2,902 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2@200` | 6, 6, 6, 6, 6 | 6 | no | 3,005 | 0.99 |
| `aligned_ewma:hold=6:grow=2@168.2` | 6, 6, 6, 6, 6 | 6 | no | 3,046 | 1.00 |
| `aligned_ewma:hold=6:grow=2@183.4` | 6, 6, 6, 6, 6 | 6 | no | 3,071 | 1.01 |
| `aligned_ewma:min=1024:hold=6:grow=2@168.2` | 6, 6, 5, 6, 6 | 6 | no | 3,116 | 1.03 |
| `aligned_ewma:min=1024:hold=6:grow=2@141.4` | 5, 5, 5, 5, 5 | 5 | yes | 3,179 | 1.05 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 103, 103, 103, 103, 103 | 103 | no | 235 | 0.12 |
| `aligned_ewma:hold=6:grow=2@13960` | 103, 103, 103, 103, 103 | 103 | no | 238 | 0.12 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 30, 30, 30, 30, 30 | 30 | no | 247 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 30, 30, 30, 30, 30 | 30 | no | 257 | 0.13 |
| `aligned_ewma:hold=6:grow=2@12800` | 103, 103, 103, 103, 103 | 103 | no | 273 | 0.14 |
| `aligned_ewma:hold=6:grow=2@11740` | 103, 103, 103, 103, 103 | 103 | no | 274 | 0.14 |
| `aligned_ewma:hold=6:grow=2@10760` | 103, 103, 103, 103, 103 | 103 | no | 274 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 30, 30, 30, 30, 30 | 30 | no | 277 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 30, 30, 30, 30, 30 | 30 | no | 277 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 30, 30, 30, 30, 30 | 30 | no | 307 | 0.16 |
| `aligned_ewma:hold=6:grow=2@9870` | 103, 103, 103, 103, 103 | 103 | no | 312 | 0.16 |
| `aligned_ewma:hold=6:grow=2@9051` | 103, 103, 103, 103, 103 | 103 | no | 346 | 0.18 |
| `aligned_ewma:hold=6:grow=2@8300` | 102, 102, 102, 102, 102 | 102 | no | 380 | 0.20 |
| `aligned_ewma:hold=6:grow=2@7611` | 106, 106, 106, 106, 106 | 106 | no | 386 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 30, 30, 30, 30, 30 | 30 | no | 390 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 30, 30, 30, 30, 30 | 30 | no | 390 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 30, 30, 30, 30, 30 | 30 | no | 390 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 30, 30, 30, 30, 30 | 30 | no | 393 | 0.20 |
| `aligned_ewma:hold=6:grow=2@6979` | 101, 105, 104, 101, 106 | 104 | no | 414 | 0.21 |
| `aligned_ewma:hold=6:grow=2@5869` | 8, 8, 9, 9, 18 | 9 | no | 451 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 6, 6, 6, 6, 6 | 6 | no | 451 | 0.23 |
| `aligned_ewma:hold=6:grow=2@6400` | 81, 90, 88, 88, 90 | 88 | no | 454 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 30, 30, 30, 30, 30 | 30 | no | 458 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 24, 24, 19, 23, 24 | 24 | no | 471 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 6, 6, 6, 6, 6 | 6 | no | 509 | 0.26 |
| `aligned_ewma:hold=6:grow=2@4935` | 7, 7, 7, 7, 7 | 7 | no | 509 | 0.26 |
| `aligned_ewma:hold=6:grow=2@5382` | 7, 7, 7, 7, 7 | 7 | no | 539 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 6, 6, 6, 6, 6 | 6 | no | 539 | 0.28 |
| `aligned_ewma:hold=6:grow=2@4150` | 10, 9, 6, 6, 6 | 6 | no | 603 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 6, 6, 6, 6, 6 | 6 | no | 603 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 6, 6, 6, 6, 6 | 6 | no | 611 | 0.32 |
| `aligned_ewma:hold=6:grow=2@4525` | 6, 6, 6, 6, 6 | 6 | no | 620 | 0.32 |
| `aligned_ewma:hold=6:grow=2@3805` | 7, 7, 8, 9, 9 | 8 | no | 672 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 6, 6, 6, 6, 6 | 6 | no | 673 | 0.35 |
| `aligned_ewma:hold=6:grow=2@3490` | 6, 6, 6, 6, 6 | 6 | no | 741 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 6, 6, 6, 6, 6 | 6 | no | 741 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 6, 6, 5, 6, 6 | 6 | no | 752 | 0.39 |
| `aligned_ewma:hold=6:grow=2@2934` | 6, 6, 6, 6, 6 | 6 | no | 752 | 0.39 |
| `aligned_ewma:hold=6:grow=2@2691` | 5, 5, 6, 5, 5 | 5 | yes | 758 | 0.39 |
| `aligned_ewma:hold=6:grow=2@3200` | 6, 6, 6, 6, 6 | 6 | no | 769 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 6, 6, 6, 6, 6 | 6 | no | 770 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 5, 5, 5, 5, 6 | 5 | yes | 797 | 0.41 |
| `aligned_ewma:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 876 | 0.45 |
| `aligned_ewma:hold=6:grow=2@2468` | 5, 5, 5, 5, 5 | 5 | yes | 915 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 5, 5, 5, 5, 5 | 5 | yes | 915 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 937 | 0.48 |
| `aligned_ewma:hold=6:grow=2@2263` | 5, 5, 5, 5, 5 | 5 | yes | 958 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 5, 5, 5, 5, 5 | 5 | yes | 969 | 0.50 |
| `aligned_ewma:hold=6:grow=2@1903` | 5, 5, 5, 5, 5 | 5 | yes | 1,065 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 5, 5, 5, 5, 5 | 5 | yes | 1,066 | 0.55 |
| `aligned_ewma:hold=6:grow=2@1745` | 5, 5, 5, 5, 5 | 5 | yes | 1,113 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 5, 5, 5, 5, 5 | 5 | yes | 1,131 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 5, 5, 5, 5, 5 | 5 | yes | 1,153 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 5, 5, 5, 6, 5 | 5 | yes | 1,196 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 5, 5, 6, 6, 5 | 5 | yes | 1,198 | 0.62 |
| `aligned_ewma:hold=6:grow=2@1600` | 5, 5, 5, 5, 5 | 5 | yes | 1,206 | 0.62 |
| `aligned_ewma:hold=6:grow=2@1467` | 5, 5, 5, 5, 5 | 5 | yes | 1,238 | 0.64 |
| `aligned_ewma:hold=6:grow=2@1345` | 6, 6, 5, 5, 6 | 6 | no | 1,258 | 0.65 |
| `aligned_ewma:hold=6:grow=2@1131` | 5, 5, 5, 5, 5 | 5 | yes | 1,305 | 0.67 |
| `aligned_ewma:hold=6:grow=2@1234` | 6, 5, 5, 6, 5 | 5 | yes | 1,317 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 5, 5, 5, 6, 5 | 5 | yes | 1,364 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@1131` | 5, 5, 5, 5, 5 | 5 | yes | 1,438 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@800` | 4, 5, 4, 5, 5 | 5 | yes | 1,459 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2@1037` | 5, 5, 5, 5, 5 | 5 | yes | 1,462 | 0.76 |
| `aligned_ewma:hold=6:grow=2@1037` | 5, 5, 4, 5, 5 | 5 | yes | 1,492 | 0.77 |
| `aligned_ewma:hold=6:grow=2@951.4` | 5, 4, 5, 5, 5 | 5 | yes | 1,523 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@951.4` | 5, 5, 5, 5, 5 | 5 | yes | 1,530 | 0.79 |
| `aligned_ewma:hold=6:grow=2@872.4` | 5, 5, 4, 4, 5 | 5 | yes | 1,531 | 0.79 |
| `aligned_ewma:hold=6:grow=2@800` | 5, 5, 5, 5, 5 | 5 | yes | 1,567 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@872.4` | 4, 4, 5, 5, 5 | 5 | yes | 1,569 | 0.81 |
| `aligned_ewma:hold=6:grow=2@733.6` | 5, 5, 5, 5, 5 | 5 | yes | 1,772 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@733.6` | 5, 5, 5, 4, 5 | 5 | yes | 1,776 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@672.7` | 5, 5, 5, 5, 5 | 5 | yes | 1,792 | 0.93 |
| `aligned_ewma:hold=6:grow=2@672.7` | 5, 5, 5, 5, 5 | 5 | yes | 1,796 | 0.93 |
| `aligned_ewma:hold=6:grow=2@565.7` | 5, 5, 5, 5, 4 | 5 | yes | 1,799 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@616.9` | 5, 5, 5, 5, 4 | 5 | yes | 1,822 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@565.7` | 5, 5, 5, 5, 5 | 5 | yes | 1,864 | 0.96 |
| `aligned_ewma:hold=6:grow=2@616.9` | 5, 5, 5, 5, 5 | 5 | yes | 1,893 | 0.98 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 103, 103, 103, 103, 103 | 103 | no | 235 | 0.17 |
| `aligned_ewma:hold=6:grow=2@13960` | 103, 103, 103, 103, 103 | 103 | no | 238 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 30, 30, 30, 30, 30 | 30 | no | 247 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 30, 30, 30, 30, 30 | 30 | no | 257 | 0.18 |
| `aligned_ewma:hold=6:grow=2@12800` | 103, 103, 103, 103, 103 | 103 | no | 273 | 0.20 |
| `aligned_ewma:hold=6:grow=2@11740` | 100, 100, 100, 100, 100 | 100 | no | 274 | 0.20 |
| `aligned_ewma:hold=6:grow=2@10760` | 87, 90, 88, 90, 91 | 90 | no | 274 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 30, 30, 30, 30, 30 | 30 | no | 277 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 30, 30, 30, 30, 30 | 30 | no | 277 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 30, 30, 30, 30, 30 | 30 | no | 307 | 0.22 |
| `aligned_ewma:hold=6:grow=2@9870` | 70, 73, 73, 72, 73 | 73 | no | 312 | 0.22 |
| `aligned_ewma:hold=6:grow=2@9051` | 72, 72, 72, 72, 72 | 72 | no | 346 | 0.25 |
| `aligned_ewma:hold=6:grow=2@8300` | 69, 69, 69, 65, 67 | 69 | no | 380 | 0.27 |
| `aligned_ewma:hold=6:grow=2@7611` | 10, 9, 9, 11, 10 | 10 | no | 386 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 29, 29, 29, 29, 29 | 29 | no | 390 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 29, 29, 29, 29, 29 | 29 | no | 390 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 29, 29, 29, 29, 29 | 29 | no | 390 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 6, 6, 6, 6, 6 | 6 | no | 393 | 0.28 |
| `aligned_ewma:hold=6:grow=2@6979` | 6, 7, 6, 6, 6 | 6 | no | 414 | 0.30 |
| `aligned_ewma:hold=6:grow=2@5869` | 6, 6, 6, 6, 6 | 6 | no | 451 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 6, 6, 6, 6, 6 | 6 | no | 451 | 0.32 |
| `aligned_ewma:hold=6:grow=2@6400` | 6, 6, 6, 6, 6 | 6 | no | 454 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 6, 6, 6, 6, 6 | 6 | no | 458 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 6, 6, 6, 6, 6 | 6 | no | 471 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 6, 6, 6, 6, 6 | 6 | no | 509 | 0.36 |
| `aligned_ewma:hold=6:grow=2@4935` | 6, 6, 6, 6, 6 | 6 | no | 509 | 0.36 |
| `aligned_ewma:hold=6:grow=2@5382` | 6, 6, 6, 6, 6 | 6 | no | 539 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 6, 6, 6, 6, 6 | 6 | no | 539 | 0.39 |
| `aligned_ewma:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 5 | yes | 603 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 5 | yes | 603 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 6, 6, 5, 6, 5 | 6 | no | 611 | 0.44 |
| `aligned_ewma:hold=6:grow=2@4525` | 6, 6, 6, 6, 5 | 6 | no | 620 | 0.44 |
| `aligned_ewma:hold=6:grow=2@3805` | 5, 5, 5, 5, 5 | 5 | yes | 672 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 5, 5, 5, 5, 5 | 5 | yes | 673 | 0.48 |
| `aligned_ewma:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 5, 5, 5, 5, 5 | 5 | yes | 752 | 0.54 |
| `aligned_ewma:hold=6:grow=2@2934` | 5, 5, 5, 5, 5 | 5 | yes | 752 | 0.54 |
| `aligned_ewma:hold=6:grow=2@2691` | 5, 5, 6, 5, 5 | 5 | yes | 758 | 0.54 |
| `aligned_ewma:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 769 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 770 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 5, 5, 5, 5, 6 | 5 | yes | 797 | 0.57 |
| `aligned_ewma:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 876 | 0.63 |
| `aligned_ewma:hold=6:grow=2@2468` | 5, 5, 5, 5, 5 | 5 | yes | 915 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 5, 5, 5, 5, 5 | 5 | yes | 915 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 937 | 0.67 |
| `aligned_ewma:hold=6:grow=2@2263` | 5, 5, 5, 5, 5 | 5 | yes | 958 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 5, 5, 5, 5, 5 | 5 | yes | 969 | 0.69 |
| `aligned_ewma:hold=6:grow=2@1903` | 5, 5, 5, 5, 5 | 5 | yes | 1,065 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 5, 5, 5, 5, 5 | 5 | yes | 1,066 | 0.76 |
| `aligned_ewma:hold=6:grow=2@1745` | 5, 5, 5, 5, 5 | 5 | yes | 1,113 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 4, 5, 4, 5, 4 | 4 | yes | 1,131 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@1745` | 5, 5, 5, 5, 5 | 5 | yes | 1,153 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2@1467` | 4, 5, 4, 5, 5 | 5 | yes | 1,196 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2@1345` | 5, 4, 5, 5, 5 | 5 | yes | 1,198 | 0.86 |
| `aligned_ewma:hold=6:grow=2@1600` | 5, 4, 5, 4, 4 | 4 | yes | 1,206 | 0.86 |
| `aligned_ewma:hold=6:grow=2@1467` | 4, 4, 4, 5, 5 | 4 | yes | 1,238 | 0.89 |
| `aligned_ewma:hold=6:grow=2@1345` | 5, 5, 4, 5, 5 | 5 | yes | 1,258 | 0.90 |
| `aligned_ewma:hold=6:grow=2@1131` | 5, 5, 4, 5, 4 | 5 | yes | 1,305 | 0.93 |
| `aligned_ewma:hold=6:grow=2@1234` | 5, 5, 5, 5, 5 | 5 | yes | 1,317 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@1234` | 5, 4, 4, 5, 4 | 4 | yes | 1,364 | 0.98 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 103, 103, 103, 103, 103 | 103 | no | 235 | 0.20 |
| `aligned_ewma:hold=6:grow=2@13960` | 97, 97, 99, 97, 98 | 97 | no | 238 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 30, 30, 30, 30, 30 | 30 | no | 247 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 30, 30, 30, 30, 30 | 30 | no | 257 | 0.22 |
| `aligned_ewma:hold=6:grow=2@12800` | 96, 96, 96, 96, 96 | 96 | no | 273 | 0.24 |
| `aligned_ewma:hold=6:grow=2@11740` | 90, 90, 90, 90, 90 | 90 | no | 274 | 0.24 |
| `aligned_ewma:hold=6:grow=2@10760` | 56, 70, 72, 66, 73 | 70 | no | 274 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 5, 5, 5, 5, 5 | 5 | yes | 277 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 5, 5, 5, 11, 5 | 5 | yes | 277 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 5, 5, 5, 5, 5 | 5 | yes | 307 | 0.27 |
| `aligned_ewma:hold=6:grow=2@9870` | 6, 6, 6, 5, 6 | 6 | no | 312 | 0.27 |
| `aligned_ewma:hold=6:grow=2@9051` | 5, 5, 5, 5, 5 | 5 | yes | 346 | 0.30 |
| `aligned_ewma:hold=6:grow=2@8300` | 5, 5, 5, 5, 5 | 5 | yes | 380 | 0.33 |
| `aligned_ewma:hold=6:grow=2@7611` | 5, 5, 5, 5, 5 | 5 | yes | 386 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 5, 5, 5, 5, 5 | 5 | yes | 393 | 0.34 |
| `aligned_ewma:hold=6:grow=2@6979` | 5, 5, 5, 5, 5 | 5 | yes | 414 | 0.36 |
| `aligned_ewma:hold=6:grow=2@5869` | 5, 5, 5, 5, 5 | 5 | yes | 451 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 5, 5, 5, 5, 5 | 5 | yes | 451 | 0.39 |
| `aligned_ewma:hold=6:grow=2@6400` | 5, 5, 5, 5, 5 | 5 | yes | 454 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 5, 5, 5, 5, 5 | 5 | yes | 458 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 5, 5, 5, 5, 5 | 5 | yes | 471 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 5, 5, 5, 5, 5 | 5 | yes | 509 | 0.44 |
| `aligned_ewma:hold=6:grow=2@4935` | 5, 5, 5, 5, 5 | 5 | yes | 509 | 0.44 |
| `aligned_ewma:hold=6:grow=2@5382` | 5, 5, 5, 5, 5 | 5 | yes | 539 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 5, 5, 5, 5, 5 | 5 | yes | 539 | 0.47 |
| `aligned_ewma:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 5 | yes | 603 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 5 | yes | 603 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 5, 5, 5, 5, 5 | 5 | yes | 611 | 0.53 |
| `aligned_ewma:hold=6:grow=2@4525` | 5, 5, 5, 5, 5 | 5 | yes | 620 | 0.54 |
| `aligned_ewma:hold=6:grow=2@3805` | 5, 5, 5, 5, 5 | 5 | yes | 672 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 5, 5, 5, 5, 5 | 5 | yes | 673 | 0.58 |
| `aligned_ewma:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 5, 5, 5, 5, 5 | 5 | yes | 752 | 0.65 |
| `aligned_ewma:hold=6:grow=2@2934` | 5, 5, 5, 5, 5 | 5 | yes | 752 | 0.65 |
| `aligned_ewma:hold=6:grow=2@2691` | 5, 5, 5, 5, 5 | 5 | yes | 758 | 0.66 |
| `aligned_ewma:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 769 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 770 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 5, 5, 5, 5, 5 | 5 | yes | 797 | 0.69 |
| `aligned_ewma:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 876 | 0.76 |
| `aligned_ewma:hold=6:grow=2@2468` | 4, 4, 5, 4, 5 | 4 | yes | 915 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 5, 5, 5, 5, 5 | 5 | yes | 915 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 5, 5, 5, 5, 5 | 5 | yes | 937 | 0.81 |
| `aligned_ewma:hold=6:grow=2@2263` | 4, 5, 5, 5, 5 | 5 | yes | 958 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@2263` | 5, 5, 5, 5, 5 | 5 | yes | 969 | 0.84 |
| `aligned_ewma:hold=6:grow=2@1903` | 4, 4, 4, 4, 4 | 4 | yes | 1,065 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@1903` | 4, 4, 4, 4, 4 | 4 | yes | 1,066 | 0.93 |
| `aligned_ewma:hold=6:grow=2@1745` | 4, 4, 4, 4, 4 | 4 | yes | 1,113 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2@1600` | 4, 4, 4, 4, 4 | 4 | yes | 1,131 | 0.98 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@15220` | 97, 97, 97, 97, 97 | 97 | no | 235 | 0.25 |
| `aligned_ewma:hold=6:grow=2@13960` | 35, 38, 37, 35, 44 | 37 | no | 238 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2@13960` | 5, 5, 5, 5, 5 | 5 | yes | 247 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2@15220` | 22, 22, 22, 21, 22 | 22 | no | 257 | 0.27 |
| `aligned_ewma:hold=6:grow=2@12800` | 6, 6, 6, 6, 6 | 6 | no | 273 | 0.29 |
| `aligned_ewma:hold=6:grow=2@11740` | 6, 6, 6, 6, 6 | 6 | no | 274 | 0.29 |
| `aligned_ewma:hold=6:grow=2@10760` | 6, 6, 6, 6, 6 | 6 | no | 274 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2@11740` | 5, 5, 5, 5, 5 | 5 | yes | 277 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2@12800` | 5, 5, 5, 5, 5 | 5 | yes | 277 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2@10760` | 5, 5, 5, 5, 5 | 5 | yes | 307 | 0.32 |
| `aligned_ewma:hold=6:grow=2@9870` | 6, 5, 5, 5, 5 | 5 | yes | 312 | 0.33 |
| `aligned_ewma:hold=6:grow=2@9051` | 5, 5, 5, 5, 5 | 5 | yes | 346 | 0.37 |
| `aligned_ewma:hold=6:grow=2@8300` | 5, 5, 5, 5, 5 | 5 | yes | 380 | 0.40 |
| `aligned_ewma:hold=6:grow=2@7611` | 5, 5, 5, 5, 5 | 5 | yes | 386 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@8300` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@9051` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@9870` | 5, 5, 5, 5, 5 | 5 | yes | 390 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@7611` | 5, 5, 5, 5, 5 | 5 | yes | 393 | 0.42 |
| `aligned_ewma:hold=6:grow=2@6979` | 5, 5, 5, 5, 5 | 5 | yes | 414 | 0.44 |
| `aligned_ewma:hold=6:grow=2@5869` | 5, 5, 5, 5, 5 | 5 | yes | 451 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@5869` | 5, 5, 5, 5, 5 | 5 | yes | 451 | 0.48 |
| `aligned_ewma:hold=6:grow=2@6400` | 5, 5, 5, 5, 5 | 5 | yes | 454 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@6979` | 5, 5, 5, 5, 5 | 5 | yes | 458 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2@6400` | 5, 5, 5, 5, 5 | 5 | yes | 471 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@4935` | 5, 5, 5, 5, 5 | 5 | yes | 509 | 0.54 |
| `aligned_ewma:hold=6:grow=2@4935` | 5, 5, 5, 5, 5 | 5 | yes | 509 | 0.54 |
| `aligned_ewma:hold=6:grow=2@5382` | 5, 5, 5, 5, 5 | 5 | yes | 539 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2@5382` | 5, 5, 5, 5, 5 | 5 | yes | 539 | 0.57 |
| `aligned_ewma:hold=6:grow=2@4150` | 5, 4, 5, 5, 5 | 5 | yes | 603 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@4150` | 5, 5, 5, 5, 5 | 5 | yes | 603 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@4525` | 5, 5, 5, 5, 5 | 5 | yes | 611 | 0.65 |
| `aligned_ewma:hold=6:grow=2@4525` | 5, 5, 5, 5, 5 | 5 | yes | 620 | 0.65 |
| `aligned_ewma:hold=6:grow=2@3805` | 4, 5, 5, 5, 5 | 5 | yes | 672 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2@3805` | 5, 5, 5, 5, 5 | 5 | yes | 673 | 0.71 |
| `aligned_ewma:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@3490` | 5, 5, 5, 5, 5 | 5 | yes | 741 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@2934` | 5, 5, 4, 5, 5 | 5 | yes | 752 | 0.79 |
| `aligned_ewma:hold=6:grow=2@2934` | 5, 5, 5, 5, 5 | 5 | yes | 752 | 0.79 |
| `aligned_ewma:hold=6:grow=2@2691` | 4, 4, 5, 4, 4 | 4 | yes | 758 | 0.80 |
| `aligned_ewma:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 769 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@3200` | 5, 5, 5, 5, 5 | 5 | yes | 770 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@2691` | 4, 4, 4, 4, 5 | 4 | yes | 797 | 0.84 |
| `aligned_ewma:hold=6:grow=2@2075` | 4, 4, 4, 4, 4 | 4 | yes | 876 | 0.93 |
| `aligned_ewma:hold=6:grow=2@2468` | 4, 4, 4, 4, 4 | 4 | yes | 915 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2@2468` | 4, 4, 4, 4, 4 | 4 | yes | 915 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2@2075` | 4, 4, 4, 4, 4 | 4 | yes | 937 | 0.99 |

