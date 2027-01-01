# DITL: CMS-MeND (aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 2 of 56 | 2197 (88) | 936, 29 | `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@336400` | 2, 2, 3, 2, 2 | 65, 0.74x | 2457, 2457, 2457, 2457, 2457 |
| 2% | 2 of 56 | 1537 (61) | 580, 30 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@565700` | 0, 0, 0, 1, 0 | 50, 0.82x | 1843, 1843, 1638, 1843, 1843 |
| 3% | 2 of 56 | 1239 (50) | 416, 32 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 1, 1, 1, 1, 1 | 38, 0.76x | 1433, 1433, 1433, 1433, 1433 |
| 4% | 2 of 56 | 1035 (41) | 383, 28 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 1, 1, 1, 1, 1 | 31, 0.76x | 1228, 1228, 1228, 1433, 1228 |
| 5% | 2 of 56 | 928 (37) | 352, 28 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 1, 0, 1, 0, 0 | 30, 0.82x | 1024, 1024, 1228, 1228, 1228 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 46, 46, 46, 46, 46 | 46 | no | 26 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 47, 47, 47, 47, 47 | 47 | no | 27 | 0.31 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 46, 46, 51, 51, 46 | 46 | no | 28 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 47, 46, 47, 46, 47 | 47 | no | 30 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 51, 47, 51, 51, 47 | 51 | no | 31 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 46, 46, 46, 46, 46 | 46 | no | 32 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 51, 51, 51, 51, 47 | 51 | no | 33 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 47, 46, 47, 47, 46 | 47 | no | 37 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 46, 46, 46, 46, 46 | 46 | no | 38 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 47, 46, 46, 46, 47 | 46 | no | 40 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 47, 47, 51, 47, 47 | 47 | no | 42 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.49 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 45, 44, 45, 45, 45 | 45 | no | 44 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 28, 28, 28, 28, 28 | 28 | no | 44 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@672700` | 44, 44, 49, 44, 44 | 44 | no | 45 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 28, 28, 28, 28, 28 | 28 | no | 45 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 28, 28, 28, 28, 28 | 28 | no | 46 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@616900` | 43, 44, 49, 47, 43 | 44 | no | 46 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 28, 28, 28, 28, 28 | 28 | no | 47 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 28, 28, 28, 28, 28 | 28 | no | 49 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@672700` | 28, 28, 28, 28, 28 | 28 | no | 50 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@565700` | 41, 41, 41, 41, 41 | 41 | no | 50 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@518700` | 38, 37, 37, 38, 37 | 37 | no | 50 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@616900` | 28, 28, 28, 28, 28 | 28 | no | 52 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@565700` | 28, 28, 28, 28, 28 | 28 | no | 54 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@475700` | 23, 28, 29, 22, 27 | 27 | no | 55 | 0.63 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@518700` | 25, 25, 25, 25, 25 | 25 | no | 55 | 0.63 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@436200` | 23, 24, 22, 25, 22 | 23 | no | 56 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@475700` | 24, 18, 22, 25, 18 | 22 | no | 59 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@436200` | 18, 18, 19, 19, 19 | 19 | no | 60 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@400000` | 12, 12, 18, 12, 18 | 12 | no | 62 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@366800` | 8, 10, 10, 9, 9 | 9 | no | 64 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@400000` | 10, 10, 16, 10, 10 | 10 | no | 65 | 0.73 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@336400` | 2, 3, 5, 3, 2 | 3 | no | 65 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@336400` | 2, 2, 3, 2, 2 | 2 | yes | 65 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@366800` | 10, 10, 8, 10, 10 | 10 | no | 65 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@308400` | 2, 2, 2, 2, 2 | 2 | yes | 67 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@308400` | 2, 2, 2, 2, 2 | 2 | yes | 67 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@282800` | 0, 0, 0, 1, 0 | 0 | yes | 76 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@282800` | 0, 0, 0, 0, 0 | 0 | yes | 77 | 0.87 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@259400` | 0, 0, 0, 0, 0 | 0 | yes | 77 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@259400` | 0, 0, 0, 0, 0 | 0 | yes | 78 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@237800` | 0, 0, 0, 0, 0 | 0 | yes | 78 | 0.89 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@237800` | 0, 0, 0, 0, 0 | 0 | yes | 79 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@218100` | 0, 0, 0, 0, 0 | 0 | yes | 88 | 1.00 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@218100` | 0, 0, 0, 0, 0 | 0 | yes | 88 | 1.00 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 46, 46, 46, 46, 46 | 46 | no | 26 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 46, 46, 46, 46, 46 | 46 | no | 27 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 45, 45, 50, 50, 45 | 45 | no | 28 | 0.46 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 45, 44, 44, 44, 45 | 44 | no | 30 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 46, 44, 47, 44, 42 | 44 | no | 31 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 42, 42, 42, 42, 42 | 42 | no | 32 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 44, 45, 46, 43, 42 | 44 | no | 33 | 0.53 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 36, 35, 37, 36, 35 | 36 | no | 37 | 0.60 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 32, 32, 32, 31, 31 | 32 | no | 38 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 24, 26, 25, 23, 24 | 24 | no | 40 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 13, 13, 14, 15, 13 | 13 | no | 42 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 9, 9, 12, 9, 9 | 9 | no | 44 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 28, 25, 28, 25, 25 | 25 | no | 44 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@672700` | 8, 8, 5, 8, 8 | 8 | no | 45 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 24, 24, 24, 25, 25 | 24 | no | 45 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 18, 17, 19, 18, 17 | 18 | no | 46 | 0.75 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@616900` | 5, 5, 5, 5, 3 | 5 | no | 46 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 12, 15, 17, 12, 12 | 12 | no | 47 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 8, 8, 11, 8, 8 | 8 | no | 49 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@672700` | 8, 7, 8, 5, 8 | 8 | no | 50 | 0.81 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@565700` | 0, 0, 0, 1, 0 | 0 | yes | 50 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@518700` | 0, 0, 0, 0, 0 | 0 | yes | 50 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@616900` | 3, 2, 3, 5, 3 | 3 | no | 52 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@565700` | 1, 1, 1, 1, 0 | 1 | yes | 54 | 0.88 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@475700` | 0, 0, 0, 0, 0 | 0 | yes | 55 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@518700` | 0, 0, 0, 0, 0 | 0 | yes | 55 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@436200` | 0, 0, 0, 0, 0 | 0 | yes | 56 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@475700` | 0, 0, 0, 0, 0 | 0 | yes | 59 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@436200` | 0, 0, 0, 0, 0 | 0 | yes | 60 | 0.97 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 41, 41, 41, 41, 41 | 41 | no | 26 | 0.53 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 41, 41, 41, 39, 41 | 41 | no | 27 | 0.55 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 37, 37, 44, 36, 31 | 37 | no | 28 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 36, 34, 26, 28, 29 | 29 | no | 30 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 14, 16, 12, 14, 11 | 14 | no | 31 | 0.63 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 24, 20, 24, 24, 24 | 24 | no | 32 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 6, 6, 9, 6, 6 | 6 | no | 33 | 0.66 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 4, 4, 4, 1, 1 | 4 | no | 37 | 0.75 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 1, 1, 1, 1, 1 | 1 | yes | 38 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 0, 1, 1, 1, 0 | 1 | yes | 40 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 8, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 0, 0, 0, 0, 0 | 0 | yes | 42 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 2, 4, 7, 3, 2 | 3 | no | 43 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 1, 1, 1, 1, 1 | 1 | yes | 43 | 0.87 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 0, 0, 0, 0, 0 | 0 | yes | 44 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 1, 1, 1, 1, 1 | 1 | yes | 44 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@672700` | 0, 0, 0, 0, 0 | 0 | yes | 45 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 1, 1, 1, 1, 1 | 1 | yes | 45 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 1, 1, 1, 1, 1 | 1 | yes | 46 | 0.93 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@616900` | 0, 0, 0, 0, 0 | 0 | yes | 46 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800000` | 0, 0, 0, 0, 0 | 0 | yes | 47 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@733600` | 0, 0, 0, 0, 0 | 0 | yes | 49 | 1.00 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 30, 29, 29, 28, 28 | 29 | no | 26 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 24, 27, 24, 20, 24 | 24 | no | 27 | 0.66 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 19, 19, 13, 14, 17 | 17 | no | 28 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 9, 4, 8, 4, 4 | 4 | no | 30 | 0.74 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 1, 1, 1, 1, 1 | 1 | yes | 31 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 3, 2, 3, 3, 3 | 3 | no | 32 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 0, 0, 0, 0, 0 | 0 | yes | 33 | 0.79 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 0, 0, 0, 0, 0 | 0 | yes | 37 | 0.89 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951400` | 0, 0, 0, 0, 0 | 0 | yes | 38 | 0.91 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872400` | 0, 0, 0, 0, 0 | 0 | yes | 40 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.903e+06` | 13, 10, 10, 9, 8 | 10 | no | 26 | 0.71 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.745e+06` | 4, 4, 4, 3, 4 | 4 | no | 27 | 0.74 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.6e+06` | 3, 3, 3, 3, 3 | 3 | no | 28 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.467e+06` | 1, 0, 1, 0, 0 | 0 | yes | 30 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.234e+06` | 0, 0, 0, 0, 0 | 0 | yes | 31 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.345e+06` | 0, 0, 0, 0, 0 | 0 | yes | 32 | 0.85 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.131e+06` | 0, 0, 0, 0, 0 | 0 | yes | 33 | 0.88 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1.037e+06` | 0, 0, 0, 0, 0 | 0 | yes | 37 | 0.99 |

