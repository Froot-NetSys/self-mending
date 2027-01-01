# S2 (ramp): CMS-MeND (aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 5 of 119 | 58809 (2,352) | 1364, 97 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 4, 5, 5, 4, 5 | 958, 0.41x | 91750, 91750, 91750, 91750, 91750 |
| 2% | 5 of 119 | 36714 (1,469) | 899, 97 | `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 524, 0.36x | 45875, 45875, 45875, 45875, 45875 |
| 3% | 5 of 119 | 27854 (1,114) | 861, 97 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 1, 1, 1, 2, 1 | 389, 0.35x | 39321, 39321, 39321, 39321, 39321 |
| 4% | 5 of 119 | 22674 (907) | 740, 97 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 2, 2, 2, 3, 3 | 299, 0.33x | 26214, 26214, 26214, 26214, 26214 |
| 5% | 5 of 119 | 18357 (734) | 650, 96 | `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 5, 4, 4, 4, 5 | 249, 0.34x | 22937, 22937, 22937, 22937, 19660 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 119, 119, 119, 119, 119 | 119 | no | 203 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 119, 119, 119, 119, 119 | 119 | no | 206 | 0.09 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 119, 119, 119, 119, 119 | 119 | no | 218 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 119, 119, 119, 119, 119 | 119 | no | 220 | 0.09 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 119, 119, 119, 119, 119 | 119 | no | 232 | 0.10 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 119, 119, 119, 119, 119 | 119 | no | 234 | 0.10 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 119, 119, 119, 119, 119 | 119 | no | 246 | 0.10 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 119, 119, 119, 119, 119 | 119 | no | 249 | 0.11 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 119, 119, 119, 119, 119 | 119 | no | 263 | 0.11 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 119, 119, 119, 119, 119 | 119 | no | 264 | 0.11 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 119, 119, 119, 119, 119 | 119 | no | 280 | 0.12 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 119, 119, 119, 119, 119 | 119 | no | 280 | 0.12 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 119, 119, 119, 119, 119 | 119 | no | 299 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 119, 119, 119, 119, 119 | 119 | no | 299 | 0.13 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 119, 119, 119, 119, 119 | 119 | no | 316 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 119, 119, 119, 119, 119 | 119 | no | 317 | 0.13 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 119, 119, 119, 119, 119 | 119 | no | 337 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 119, 119, 119, 119, 119 | 119 | no | 337 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 119, 119, 119, 119, 119 | 119 | no | 361 | 0.15 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 119, 119, 119, 119, 119 | 119 | no | 361 | 0.15 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 119, 119, 119, 119, 119 | 119 | no | 389 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 119, 119, 119, 119, 119 | 119 | no | 390 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 119, 119, 119, 119, 119 | 119 | no | 416 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 119, 119, 119, 119, 119 | 119 | no | 416 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 119, 119, 119, 119, 119 | 119 | no | 439 | 0.19 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 119, 119, 119, 119, 119 | 119 | no | 440 | 0.19 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 119, 119, 119, 119, 119 | 119 | no | 468 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 119, 119, 119, 119, 119 | 119 | no | 469 | 0.20 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 118, 118, 118, 118, 118 | 118 | no | 494 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 117, 118, 118, 118, 118 | 118 | no | 496 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 113, 113, 118, 117, 113 | 113 | no | 524 | 0.22 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 117, 113, 118, 117, 118 | 117 | no | 524 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 113, 118, 112, 118, 118 | 118 | no | 555 | 0.24 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 108, 118, 118, 107, 114 | 114 | no | 555 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 110, 111, 110, 110, 109 | 110 | no | 584 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 109, 108, 109, 110, 110 | 109 | no | 587 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 95, 94, 94, 94, 98 | 94 | no | 619 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 94, 95, 99, 93, 91 | 94 | no | 621 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 71, 73, 72, 77, 68 | 72 | no | 657 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 70, 72, 77, 71, 74 | 72 | no | 657 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 46, 48, 48, 50, 47 | 48 | no | 693 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 49, 49, 46, 48, 51 | 49 | no | 694 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 27, 25, 28, 26, 28 | 27 | no | 736 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 31, 29, 26, 31, 26 | 29 | no | 739 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 16, 14, 17, 14, 17 | 16 | no | 783 | 0.33 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 13, 14, 12, 17, 16 | 14 | no | 789 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 10, 9, 10, 10, 7 | 10 | no | 821 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 7, 10, 8, 11, 10 | 10 | no | 826 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 8, 8, 8, 8, 7 | 8 | no | 865 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 6, 8, 8, 8, 8 | 8 | no | 870 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 6, 7, 7, 6, 5 | 6 | no | 914 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 6, 7, 7, 5, 7 | 7 | no | 915 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 4, 5, 5, 4, 5 | 5 | yes | 958 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 4, 4, 5, 5, 4 | 4 | yes | 959 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 4, 4, 2, 3, 2 | 3 | yes | 1,001 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 4, 4, 4, 4, 4 | 4 | yes | 1,006 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 2, 2, 2, 2, 2 | 2 | yes | 1,049 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 4, 2, 2, 2, 3 | 2 | yes | 1,057 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,098 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,099 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 2, 2, 1, 2, 2 | 2 | yes | 1,146 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 2, 2, 2, 2, 2 | 2 | yes | 1,150 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 1, 1, 1, 1, 1 | 1 | yes | 1,205 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 1, 1, 1, 1, 1 | 1 | yes | 1,208 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,258 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,258 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,310 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 1, 1, 1, 1, 1 | 1 | yes | 1,319 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 1, 1, 1, 1, 1 | 1 | yes | 1,367 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 1, 1, 1, 1, 1 | 1 | yes | 1,370 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 1, 1, 1, 1, 1 | 1 | yes | 1,438 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 1, 1, 1, 1, 1 | 1 | yes | 1,439 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@673.1` | 1, 1, 1, 1, 1 | 1 | yes | 1,505 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@673.1` | 1, 1, 1, 1, 1 | 1 | yes | 1,509 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@617.2` | 1, 1, 1, 1, 1 | 1 | yes | 1,562 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@617.2` | 1, 1, 1, 1, 1 | 1 | yes | 1,562 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@566` | 1, 1, 1, 1, 1 | 1 | yes | 1,628 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@566` | 1, 1, 1, 1, 1 | 1 | yes | 1,632 | 0.69 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 98, 98, 98, 98, 98 | 98 | no | 206 | 0.14 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 113, 113, 113, 113, 113 | 113 | no | 218 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 98, 98, 98, 98, 98 | 98 | no | 220 | 0.15 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 113, 113, 113, 113, 113 | 113 | no | 232 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 98, 98, 98, 98, 98 | 98 | no | 234 | 0.16 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 113, 113, 113, 113, 113 | 113 | no | 246 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 98, 98, 98, 98, 98 | 98 | no | 249 | 0.17 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 113, 113, 113, 113, 113 | 113 | no | 263 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 98, 98, 98, 98, 98 | 98 | no | 264 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 113, 113, 113, 113, 113 | 113 | no | 280 | 0.19 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 98, 98, 98, 98, 98 | 98 | no | 280 | 0.19 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 113, 113, 113, 113, 113 | 113 | no | 299 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 98, 98, 98, 98, 98 | 98 | no | 299 | 0.20 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 113, 113, 113, 113, 113 | 113 | no | 316 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 98, 98, 98, 98, 98 | 98 | no | 317 | 0.22 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 113, 113, 113, 113, 113 | 113 | no | 337 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 98, 98, 98, 98, 98 | 98 | no | 337 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 96, 97, 97, 97, 97 | 97 | no | 361 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 109, 110, 112, 111, 110 | 110 | no | 361 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 103, 103, 100, 102, 99 | 102 | no | 389 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 88, 88, 88, 87, 87 | 88 | no | 390 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 74, 71, 71, 70, 73 | 71 | no | 416 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 75, 74, 71, 72, 74 | 74 | no | 416 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 45, 44, 47, 45, 44 | 45 | no | 439 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 47, 44, 47, 47, 43 | 47 | no | 440 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 19, 21, 20, 21, 24 | 21 | no | 468 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 20, 20, 20, 21, 22 | 20 | no | 469 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 7, 6, 6, 7, 7 | 7 | no | 494 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 5, 6, 6, 7, 7 | 6 | no | 496 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 2 | yes | 524 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 1, 2 | 2 | yes | 524 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 1 | 0 | yes | 555 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 1, 0, 1, 1, 0 | 1 | yes | 555 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 587 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 619 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 1, 1, 1, 0, 1 | 1 | yes | 657 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 1, 1, 0, 1, 0 | 1 | yes | 657 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 693 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 736 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 783 | 0.53 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 789 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 821 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 826 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 865 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 870 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 0, 0, 0, 0, 0 | 0 | yes | 914 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 0, 0, 0, 0, 0 | 0 | yes | 915 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 0, 0, 0, 0, 0 | 0 | yes | 958 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 0, 0, 0, 0, 0 | 0 | yes | 959 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 0, 0, 0, 0, 0 | 0 | yes | 1,001 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 0, 0, 0, 0, 0 | 0 | yes | 1,006 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 0, 0, 0, 0, 0 | 0 | yes | 1,049 | 0.71 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 0, 0, 0, 0, 0 | 0 | yes | 1,057 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,098 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,099 | 0.75 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 0, 0, 0, 0, 0 | 0 | yes | 1,146 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 0, 0, 0, 0, 0 | 0 | yes | 1,150 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 0, 0, 0, 0, 0 | 0 | yes | 1,205 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 0, 0, 0, 0, 0 | 0 | yes | 1,208 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 0, 0, 0, 0, 0 | 0 | yes | 1,258 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 0, 0, 0, 0, 0 | 0 | yes | 1,258 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 0, 0, 0, 0, 0 | 0 | yes | 1,310 | 0.89 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 0, 0, 0, 0, 0 | 0 | yes | 1,319 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,367 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 0, 0, 0, 0, 0 | 0 | yes | 1,370 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 0, 0, 0, 0, 0 | 0 | yes | 1,438 | 0.98 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 0, 0, 0, 0, 0 | 0 | yes | 1,439 | 0.98 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 95, 95, 95, 95, 95 | 95 | no | 206 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 113, 113, 113, 113, 113 | 113 | no | 218 | 0.20 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 95, 95, 95, 95, 95 | 95 | no | 220 | 0.20 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 113, 113, 113, 113, 113 | 113 | no | 232 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 95, 95, 95, 95, 95 | 95 | no | 234 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 111, 111, 111, 111, 111 | 111 | no | 246 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 95, 95, 95, 95, 95 | 95 | no | 249 | 0.22 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 108, 110, 110, 109, 110 | 110 | no | 263 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 94, 94, 94, 94, 94 | 94 | no | 264 | 0.24 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 100, 99, 100, 99, 104 | 100 | no | 280 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 91, 92, 92, 92, 92 | 92 | no | 280 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 91, 91, 92, 91, 90 | 91 | no | 299 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 81, 81, 83, 81, 82 | 81 | no | 299 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 70, 74, 74, 70, 71 | 71 | no | 316 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 64, 64, 63, 59, 64 | 64 | no | 317 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 35, 35, 36, 34, 40 | 35 | no | 337 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 30, 33, 34, 34, 34 | 34 | no | 337 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 8, 7, 9, 8, 8 | 8 | no | 361 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 10, 10, 8, 10, 10 | 10 | no | 361 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 1, 1, 1, 2, 1 | 1 | yes | 389 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 1, 1, 1, 1, 1 | 1 | yes | 390 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 1, 0, 0, 0 | 0 | yes | 416 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 0, 0, 0, 0 | 0 | yes | 416 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 440 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 469 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 587 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 619 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 693 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 736 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 783 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 789 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 821 | 0.74 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 826 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 865 | 0.78 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 870 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 0, 0, 0, 0, 0 | 0 | yes | 914 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 0, 0, 0, 0, 0 | 0 | yes | 915 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 0, 0, 0, 0, 0 | 0 | yes | 958 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 0, 0, 0, 0, 0 | 0 | yes | 959 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 0, 0, 0, 0, 0 | 0 | yes | 1,001 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 0, 0, 0, 0, 0 | 0 | yes | 1,006 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 0, 0, 0, 0, 0 | 0 | yes | 1,049 | 0.94 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 0, 0, 0, 0, 0 | 0 | yes | 1,057 | 0.95 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,098 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 0, 0, 0, 0, 0 | 0 | yes | 1,099 | 0.99 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 113, 113, 113, 113, 113 | 113 | no | 203 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 91, 91, 91, 91, 91 | 91 | no | 206 | 0.23 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 112, 110, 112, 110, 112 | 112 | no | 218 | 0.24 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 90, 90, 90, 91, 91 | 90 | no | 220 | 0.24 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 103, 103, 103, 103, 103 | 103 | no | 232 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 83, 84, 84, 83, 84 | 84 | no | 234 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 81, 85, 83, 82, 86 | 83 | no | 246 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 67, 67, 70, 68, 70 | 68 | no | 249 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 56, 53, 58, 57, 58 | 57 | no | 263 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 43, 45, 45, 45, 46 | 45 | no | 264 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 17, 17, 13, 16, 14 | 16 | no | 280 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 11, 10, 12, 12, 11 | 11 | no | 280 | 0.31 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 2, 2, 2, 3, 3 | 2 | yes | 299 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 1, 1, 1, 1, 1 | 1 | yes | 299 | 0.33 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 1, 0, 0, 0, 0 | 0 | yes | 316 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.37 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 0, 0, 0, 0, 0 | 0 | yes | 361 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 0, 0, 0, 0, 0 | 0 | yes | 361 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 0, 0, 0, 0, 0 | 0 | yes | 389 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 0, 0, 0, 0, 0 | 0 | yes | 390 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 0, 0, 0, 0 | 0 | yes | 416 | 0.46 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 0, 0, 0, 0 | 0 | yes | 416 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 440 | 0.49 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 469 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.58 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 587 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 619 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 693 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.77 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 736 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 0, 0, 0, 0, 0 | 0 | yes | 739 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 783 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 0, 0, 0, 0, 0 | 0 | yes | 789 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 821 | 0.91 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 0, 0, 0, 0, 0 | 0 | yes | 826 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 865 | 0.95 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 0, 0, 0, 0, 0 | 0 | yes | 870 | 0.96 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 98, 97, 101, 99, 101 | 99 | no | 203 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 73, 76, 73, 74, 77 | 74 | no | 206 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 67, 67, 67, 65, 66 | 67 | no | 218 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 54, 55, 57, 56, 56 | 56 | no | 220 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 33, 31, 32, 30, 31 | 31 | no | 232 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 27, 27, 27, 25, 30 | 27 | no | 234 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 8, 8, 7, 7, 10 | 8 | no | 246 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 5, 4, 4, 4, 5 | 4 | yes | 249 | 0.34 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 2, 2, 2, 2, 2 | 2 | yes | 263 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 1, 1, 1, 1, 1 | 1 | yes | 264 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 1, 1, 2, 1, 0 | 1 | yes | 280 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 0, 0, 0, 0, 0 | 0 | yes | 280 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 0, 0, 0, 0, 0 | 0 | yes | 299 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 0, 0, 0, 0, 0 | 0 | yes | 299 | 0.41 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 0, 0, 0, 0, 0 | 0 | yes | 316 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 0, 0, 0, 0, 0 | 0 | yes | 317 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 0, 0, 0, 0, 0 | 0 | yes | 337 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 0, 0, 0, 0, 0 | 0 | yes | 361 | 0.49 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 0, 0, 0, 0, 0 | 0 | yes | 361 | 0.49 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 0, 0, 0, 0, 0 | 0 | yes | 389 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 0, 0, 0, 0, 0 | 0 | yes | 390 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 0, 0, 0, 0 | 0 | yes | 416 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 0, 0, 0, 0, 0 | 0 | yes | 416 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 439 | 0.60 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 0, 0, 0, 0, 0 | 0 | yes | 440 | 0.60 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 468 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 0, 0, 0, 0, 0 | 0 | yes | 469 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 494 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 0, 0, 0, 0, 0 | 0 | yes | 496 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.71 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 0, 0, 0, 0, 0 | 0 | yes | 524 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 0, 0, 0, 0, 0 | 0 | yes | 555 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 584 | 0.79 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 0, 0, 0, 0, 0 | 0 | yes | 587 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 619 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 0, 0, 0, 0, 0 | 0 | yes | 621 | 0.85 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 0, 0, 0, 0, 0 | 0 | yes | 657 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 693 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 0, 0, 0, 0, 0 | 0 | yes | 694 | 0.95 |

