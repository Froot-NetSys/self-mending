# DITL: CMS-MeND (aligned_ewma:hold=6:grow=2, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 2 of 56 | 2197 (88) | 936, 29 | `aligned_ewma:min=1024:hold=6:grow=2@336400` | 2, 3, 2, 2, 4 | 65, 0.74x | 2457, 2457, 2457, 2457, 2457 |
| 2% | 2 of 56 | 1537 (61) | 580, 30 | `aligned_ewma:hold=6:grow=2@565700` | 1, 1, 0, 0, 2 | 49, 0.80x | 1638, 1843, 1638, 1638, 1638 |
| 3% | 2 of 56 | 1239 (50) | 416, 32 | `aligned_ewma:hold=6:grow=2@951400` | 1, 1, 1, 1, 1 | 38, 0.77x | 1433, 1433, 1433, 1433, 1433 |
| 4% | 2 of 56 | 1035 (41) | 383, 28 | `aligned_ewma:hold=6:grow=2@1.234e+06` | 1, 0, 2, 1, 1 | 31, 0.75x | 1228, 1228, 1228, 1228, 1228 |
| 5% | 2 of 56 | 928 (37) | 352, 28 | `aligned_ewma:hold=6:grow=2@1.6e+06` | 3, 1, 2, 1, 3 | 28, 0.76x | 1024, 1024, 1024, 1024, 1024 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@1.903e+06` | 46, 46, 46, 46, 46 | 46 | no | 26 | 0.30 |
| `aligned_ewma:hold=6:grow=2@1.745e+06` | 46, 46, 46, 46, 51 | 46 | no | 28 | 0.32 |
| `aligned_ewma:hold=6:grow=2@1.6e+06` | 46, 46, 51, 46, 51 | 46 | no | 28 | 0.32 |
| `aligned_ewma:hold=6:grow=2@1.467e+06` | 46, 46, 46, 46, 47 | 46 | no | 30 | 0.34 |
| `aligned_ewma:hold=6:grow=2@1.234e+06` | 48, 51, 46, 51, 51 | 51 | no | 31 | 0.35 |
| `aligned_ewma:hold=6:grow=2@1.345e+06` | 46, 46, 46, 46, 46 | 46 | no | 32 | 0.36 |
| `aligned_ewma:hold=6:grow=2@1.131e+06` | 51, 51, 51, 46, 51 | 51 | no | 32 | 0.37 |
| `aligned_ewma:hold=6:grow=2@1.037e+06` | 46, 46, 47, 46, 49 | 46 | no | 37 | 0.42 |
| `aligned_ewma:hold=6:grow=2@951400` | 46, 46, 46, 46, 46 | 46 | no | 38 | 0.43 |
| `aligned_ewma:hold=6:grow=2@872400` | 46, 51, 46, 45, 51 | 46 | no | 39 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.345e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.467e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.6e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.745e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.903e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.47 |
| `aligned_ewma:hold=6:grow=2@800000` | 51, 45, 47, 45, 47 | 47 | no | 42 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.234e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.49 |
| `aligned_ewma:hold=6:grow=2@733600` | 45, 45, 45, 45, 45 | 45 | no | 43 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.131e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.037e+06` | 28, 28, 28, 28, 28 | 28 | no | 45 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2@951400` | 28, 28, 28, 28, 28 | 28 | no | 45 | 0.51 |
| `aligned_ewma:hold=6:grow=2@672700` | 44, 44, 44, 44, 44 | 44 | no | 45 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2@872400` | 28, 28, 28, 28, 28 | 28 | no | 46 | 0.52 |
| `aligned_ewma:hold=6:grow=2@616900` | 46, 43, 49, 43, 44 | 44 | no | 46 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@800000` | 28, 28, 28, 28, 28 | 28 | no | 47 | 0.53 |
| `aligned_ewma:hold=6:grow=2@565700` | 41, 41, 41, 41, 39 | 41 | no | 49 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@733600` | 28, 28, 28, 28, 28 | 28 | no | 49 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@672700` | 28, 28, 28, 28, 28 | 28 | no | 50 | 0.57 |
| `aligned_ewma:hold=6:grow=2@518700` | 38, 36, 37, 35, 38 | 37 | no | 51 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2@616900` | 28, 28, 28, 28, 28 | 28 | no | 53 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@565700` | 28, 28, 28, 28, 28 | 28 | no | 54 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2@518700` | 25, 25, 25, 25, 25 | 25 | no | 54 | 0.62 |
| `aligned_ewma:hold=6:grow=2@436200` | 24, 22, 23, 26, 27 | 24 | no | 55 | 0.63 |
| `aligned_ewma:hold=6:grow=2@475700` | 28, 28, 28, 28, 29 | 28 | no | 55 | 0.63 |
| `aligned_ewma:min=1024:hold=6:grow=2@475700` | 23, 25, 24, 25, 18 | 24 | no | 58 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@436200` | 18, 18, 19, 18, 18 | 18 | no | 58 | 0.67 |
| `aligned_ewma:hold=6:grow=2@400000` | 18, 18, 18, 18, 18 | 18 | no | 60 | 0.69 |
| `aligned_ewma:hold=6:grow=2@366800` | 10, 10, 8, 10, 10 | 10 | no | 64 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@400000` | 10, 16, 16, 10, 10 | 10 | no | 65 | 0.73 |
| `aligned_ewma:hold=6:grow=2@336400` | 5, 2, 2, 3, 2 | 2 | yes | 65 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@336400` | 2, 3, 2, 2, 4 | 2 | yes | 65 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@366800` | 10, 10, 10, 10, 10 | 10 | no | 65 | 0.74 |
| `aligned_ewma:hold=6:grow=2@308400` | 2, 2, 2, 2, 2 | 2 | yes | 69 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@308400` | 2, 2, 2, 2, 2 | 2 | yes | 70 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@282800` | 0, 2, 0, 0, 0 | 0 | yes | 76 | 0.87 |
| `aligned_ewma:hold=6:grow=2@282800` | 0, 0, 0, 0, 0 | 0 | yes | 77 | 0.87 |
| `aligned_ewma:hold=6:grow=2@259400` | 0, 0, 0, 0, 0 | 0 | yes | 77 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2@259400` | 0, 0, 0, 0, 0 | 0 | yes | 78 | 0.88 |
| `aligned_ewma:hold=6:grow=2@237800` | 0, 0, 0, 0, 0 | 0 | yes | 78 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2@237800` | 0, 0, 0, 0, 0 | 0 | yes | 78 | 0.89 |
| `aligned_ewma:hold=6:grow=2@218100` | 0, 0, 0, 0, 0 | 0 | yes | 87 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@218100` | 0, 0, 0, 0, 0 | 0 | yes | 87 | 0.99 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@1.903e+06` | 46, 46, 46, 46, 46 | 46 | no | 26 | 0.43 |
| `aligned_ewma:hold=6:grow=2@1.745e+06` | 45, 45, 45, 45, 51 | 45 | no | 28 | 0.45 |
| `aligned_ewma:hold=6:grow=2@1.6e+06` | 45, 44, 50, 45, 51 | 45 | no | 28 | 0.46 |
| `aligned_ewma:hold=6:grow=2@1.467e+06` | 43, 43, 44, 43, 44 | 43 | no | 30 | 0.49 |
| `aligned_ewma:hold=6:grow=2@1.234e+06` | 44, 48, 41, 48, 47 | 47 | no | 31 | 0.51 |
| `aligned_ewma:hold=6:grow=2@1.345e+06` | 42, 42, 42, 42, 42 | 42 | no | 32 | 0.52 |
| `aligned_ewma:hold=6:grow=2@1.131e+06` | 46, 46, 46, 41, 46 | 46 | no | 32 | 0.52 |
| `aligned_ewma:hold=6:grow=2@1.037e+06` | 38, 34, 39, 35, 38 | 38 | no | 37 | 0.60 |
| `aligned_ewma:hold=6:grow=2@951400` | 30, 31, 31, 31, 31 | 31 | no | 38 | 0.62 |
| `aligned_ewma:hold=6:grow=2@872400` | 26, 20, 24, 27, 24 | 24 | no | 39 | 0.63 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.345e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.467e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.6e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.745e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.903e+06` | 28, 28, 28, 28, 28 | 28 | no | 41 | 0.67 |
| `aligned_ewma:hold=6:grow=2@800000` | 14, 12, 12, 19, 13 | 13 | no | 42 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.234e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.69 |
| `aligned_ewma:hold=6:grow=2@733600` | 12, 9, 12, 12, 12 | 12 | no | 43 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.131e+06` | 28, 28, 28, 28, 28 | 28 | no | 43 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.037e+06` | 25, 25, 28, 28, 25 | 25 | no | 45 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2@951400` | 25, 25, 25, 25, 25 | 25 | no | 45 | 0.72 |
| `aligned_ewma:hold=6:grow=2@672700` | 7, 8, 8, 8, 7 | 8 | no | 45 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@872400` | 17, 17, 20, 22, 13 | 17 | no | 46 | 0.75 |
| `aligned_ewma:hold=6:grow=2@616900` | 5, 5, 5, 5, 5 | 5 | no | 46 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@800000` | 16, 17, 12, 16, 12 | 16 | no | 47 | 0.76 |
| `aligned_ewma:hold=6:grow=2@565700` | 1, 1, 0, 0, 2 | 1 | yes | 49 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@733600` | 8, 11, 11, 8, 8 | 8 | no | 49 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@672700` | 8, 8, 5, 8, 8 | 8 | no | 50 | 0.81 |
| `aligned_ewma:hold=6:grow=2@518700` | 0, 0, 0, 0, 0 | 0 | yes | 51 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@616900` | 3, 3, 5, 3, 1 | 3 | no | 53 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@565700` | 1, 1, 1, 1, 1 | 1 | yes | 54 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2@518700` | 0, 0, 0, 0, 0 | 0 | yes | 54 | 0.88 |
| `aligned_ewma:hold=6:grow=2@436200` | 0, 0, 0, 0, 0 | 0 | yes | 55 | 0.89 |
| `aligned_ewma:hold=6:grow=2@475700` | 0, 0, 0, 0, 0 | 0 | yes | 55 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@475700` | 0, 0, 0, 0, 0 | 0 | yes | 58 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@436200` | 0, 0, 0, 0, 0 | 0 | yes | 58 | 0.95 |
| `aligned_ewma:hold=6:grow=2@400000` | 0, 0, 0, 0, 0 | 0 | yes | 60 | 0.98 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@1.903e+06` | 41, 41, 41, 41, 41 | 41 | no | 26 | 0.53 |
| `aligned_ewma:hold=6:grow=2@1.745e+06` | 40, 40, 40, 40, 44 | 40 | no | 28 | 0.56 |
| `aligned_ewma:hold=6:grow=2@1.6e+06` | 39, 36, 43, 38, 42 | 39 | no | 28 | 0.57 |
| `aligned_ewma:hold=6:grow=2@1.467e+06` | 32, 27, 34, 34, 33 | 33 | no | 30 | 0.61 |
| `aligned_ewma:hold=6:grow=2@1.234e+06` | 13, 11, 13, 14, 14 | 13 | no | 31 | 0.63 |
| `aligned_ewma:hold=6:grow=2@1.345e+06` | 19, 20, 20, 20, 20 | 20 | no | 32 | 0.64 |
| `aligned_ewma:hold=6:grow=2@1.131e+06` | 6, 9, 6, 9, 6 | 6 | no | 32 | 0.65 |
| `aligned_ewma:hold=6:grow=2@1.037e+06` | 1, 4, 1, 4, 4 | 4 | no | 37 | 0.74 |
| `aligned_ewma:hold=6:grow=2@951400` | 1, 1, 1, 1, 1 | 1 | yes | 38 | 0.77 |
| `aligned_ewma:hold=6:grow=2@872400` | 1, 0, 1, 1, 0 | 1 | yes | 39 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.345e+06` | 8, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.467e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.6e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.745e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.903e+06` | 14, 14, 14, 14, 14 | 14 | no | 41 | 0.83 |
| `aligned_ewma:hold=6:grow=2@800000` | 0, 0, 0, 0, 0 | 0 | yes | 42 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.234e+06` | 3, 2, 8, 8, 5 | 5 | no | 43 | 0.86 |
| `aligned_ewma:hold=6:grow=2@733600` | 0, 0, 0, 0, 0 | 0 | yes | 43 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.131e+06` | 1, 1, 1, 1, 1 | 1 | yes | 43 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.037e+06` | 1, 1, 1, 1, 1 | 1 | yes | 45 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2@951400` | 1, 1, 1, 1, 1 | 1 | yes | 45 | 0.90 |
| `aligned_ewma:hold=6:grow=2@672700` | 0, 0, 0, 0, 0 | 0 | yes | 45 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2@872400` | 1, 1, 0, 1, 1 | 1 | yes | 46 | 0.93 |
| `aligned_ewma:hold=6:grow=2@616900` | 0, 0, 0, 0, 0 | 0 | yes | 46 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@800000` | 0, 0, 0, 0, 0 | 0 | yes | 47 | 0.95 |
| `aligned_ewma:hold=6:grow=2@565700` | 0, 0, 0, 0, 0 | 0 | yes | 49 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@733600` | 0, 0, 0, 0, 0 | 0 | yes | 49 | 1.00 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@1.903e+06` | 29, 30, 28, 30, 29 | 29 | no | 26 | 0.64 |
| `aligned_ewma:hold=6:grow=2@1.745e+06` | 24, 24, 24, 27, 20 | 24 | no | 28 | 0.67 |
| `aligned_ewma:hold=6:grow=2@1.6e+06` | 20, 13, 11, 17, 14 | 14 | no | 28 | 0.68 |
| `aligned_ewma:hold=6:grow=2@1.467e+06` | 3, 8, 4, 10, 3 | 4 | no | 30 | 0.73 |
| `aligned_ewma:hold=6:grow=2@1.234e+06` | 1, 0, 2, 1, 1 | 1 | yes | 31 | 0.75 |
| `aligned_ewma:hold=6:grow=2@1.345e+06` | 2, 2, 2, 2, 2 | 2 | yes | 32 | 0.77 |
| `aligned_ewma:hold=6:grow=2@1.131e+06` | 0, 0, 0, 0, 0 | 0 | yes | 32 | 0.78 |
| `aligned_ewma:hold=6:grow=2@1.037e+06` | 0, 0, 0, 0, 0 | 0 | yes | 37 | 0.89 |
| `aligned_ewma:hold=6:grow=2@951400` | 0, 0, 0, 0, 0 | 0 | yes | 38 | 0.92 |
| `aligned_ewma:hold=6:grow=2@872400` | 0, 0, 0, 0, 0 | 0 | yes | 39 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.345e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.467e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.6e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.745e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@1.903e+06` | 1, 1, 1, 1, 1 | 1 | yes | 41 | 0.99 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@1.903e+06` | 10, 13, 8, 13, 10 | 10 | no | 26 | 0.71 |
| `aligned_ewma:hold=6:grow=2@1.745e+06` | 4, 4, 4, 4, 3 | 4 | no | 28 | 0.75 |
| `aligned_ewma:hold=6:grow=2@1.6e+06` | 3, 1, 2, 1, 3 | 2 | yes | 28 | 0.76 |
| `aligned_ewma:hold=6:grow=2@1.467e+06` | 0, 1, 0, 1, 0 | 0 | yes | 30 | 0.82 |
| `aligned_ewma:hold=6:grow=2@1.234e+06` | 0, 0, 0, 0, 0 | 0 | yes | 31 | 0.84 |
| `aligned_ewma:hold=6:grow=2@1.345e+06` | 0, 0, 0, 0, 0 | 0 | yes | 32 | 0.86 |
| `aligned_ewma:hold=6:grow=2@1.131e+06` | 0, 0, 0, 0, 0 | 0 | yes | 32 | 0.87 |
| `aligned_ewma:hold=6:grow=2@1.037e+06` | 0, 0, 0, 0, 0 | 0 | yes | 37 | 0.99 |

