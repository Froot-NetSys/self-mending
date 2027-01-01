# S1 (step): CMS-MeND (aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 5 of 119 | 75854 (3,034) | 1402, 30 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 5, 9, 5, 5, 9 | 1,339, 0.44x | 131072, 131072, 131072, 131072, 131072 |
| 2% | 5 of 119 | 48393 (1,936) | 899, 36 | `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 487, 0.25x | 45875, 45875, 45875, 45875, 45875 |
| 3% | 5 of 119 | 34968 (1,399) | 870, 34 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 5, 5, 6, 6, 5 | 418, 0.30x | 39321, 39321, 39321, 39321, 39321 |
| 4% | 5 of 119 | 28774 (1,151) | 773, 30 | `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 3, 3, 3, 3, 3 | 291, 0.25x | 26214, 26214, 26214, 26214, 26214 |
| 5% | 5 of 119 | 23678 (947) | 650, 30 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 4, 4, 4, 4, 4 | 287, 0.30x | 22937, 22937, 22937, 22937, 22937 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 110, 110, 110, 110, 110 | 110 | no | 246 | 0.08 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 110, 110, 110, 110, 110 | 110 | no | 249 | 0.08 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 110, 110, 110, 110, 114 | 110 | no | 258 | 0.08 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 110, 110, 110, 110, 110 | 110 | no | 258 | 0.08 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 109, 109, 109, 110, 110 | 109 | no | 287 | 0.09 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 109, 109, 109, 109, 109 | 109 | no | 287 | 0.09 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 110, 114, 114, 114, 114 | 114 | no | 291 | 0.10 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 109, 109, 109, 110, 109 | 109 | no | 296 | 0.10 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 114, 114, 114, 114, 114 | 114 | no | 323 | 0.11 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 109, 109, 109, 109, 109 | 109 | no | 326 | 0.11 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 109, 109, 109, 109, 109 | 109 | no | 328 | 0.11 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 110, 114, 114, 114, 109 | 114 | no | 356 | 0.12 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 109, 109, 109, 109, 109 | 109 | no | 404 | 0.13 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 109, 109, 109, 109, 109 | 109 | no | 404 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 109, 109, 109, 109, 109 | 109 | no | 409 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 109, 109, 109, 109, 109 | 109 | no | 410 | 0.14 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 114, 114, 114, 114, 114 | 114 | no | 418 | 0.14 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 114, 114, 114, 114, 114 | 114 | no | 421 | 0.14 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 114, 110, 110, 112, 112 | 112 | no | 444 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 109, 112, 114, 114, 109 | 112 | no | 448 | 0.15 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 109, 109, 109, 109, 109 | 109 | no | 485 | 0.16 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 113, 113, 113, 113, 113 | 113 | no | 487 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 113, 113, 113, 113, 113 | 113 | no | 487 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 109, 109, 109, 109, 109 | 109 | no | 487 | 0.16 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 113, 113, 112, 112, 113 | 113 | no | 552 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 112, 112, 111, 113, 112 | 112 | no | 553 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 108, 108, 108, 109, 108 | 108 | no | 562 | 0.19 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 108, 108, 108, 108, 108 | 108 | no | 562 | 0.19 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 103, 104, 104, 100, 103 | 103 | no | 642 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 106, 104, 104, 106, 104 | 104 | no | 642 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 104, 104, 103, 103, 103 | 103 | no | 643 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 104, 103, 97, 103, 97 | 103 | no | 643 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 103, 91, 93, 103, 98 | 98 | no | 720 | 0.24 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 77, 91, 69, 91, 86 | 86 | no | 721 | 0.24 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 98, 75, 98, 98, 92 | 98 | no | 796 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 92, 98, 92, 92, 86 | 92 | no | 796 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 75, 80, 75, 75, 75 | 75 | no | 798 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 86, 75, 75, 80, 75 | 75 | no | 798 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 20, 20, 23, 21, 22 | 21 | no | 824 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 21, 17, 22, 17, 23 | 21 | no | 824 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 19, 16, 14, 17, 15 | 16 | no | 826 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 16, 19, 14, 12, 13 | 14 | no | 828 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 7, 6, 7, 7, 7 | 7 | no | 984 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 6, 7, 8, 11, 7 | 7 | no | 984 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 6, 6, 8, 6, 7 | 6 | no | 989 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 7, 6, 7, 8, 8 | 7 | no | 989 | 0.33 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 8, 6, 7, 7, 8 | 7 | no | 996 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 12, 10, 9, 8, 8 | 9 | no | 996 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 9, 11, 9, 9, 9 | 9 | no | 1,143 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 9, 9, 9, 11, 8 | 9 | no | 1,144 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 11, 9, 10, 11, 10 | 10 | no | 1,203 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 9, 13, 9, 11, 9 | 9 | no | 1,206 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 6, 10, 7, 5, 9 | 7 | no | 1,261 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 13, 10, 9, 9, 13 | 10 | no | 1,268 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 13, 9, 13, 10, 13 | 13 | no | 1,306 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 8, 9, 8, 6, 7 | 8 | no | 1,334 | 0.44 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 5, 9, 5, 5, 9 | 5 | yes | 1,339 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 7, 5, 7, 10, 6 | 7 | no | 1,378 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 7, 8, 5, 7, 8 | 7 | no | 1,464 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 6, 6, 8, 8, 8 | 8 | no | 1,510 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 9, 7, 5, 5, 6 | 6 | no | 1,516 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 9, 7, 6, 7, 6 | 7 | no | 1,549 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 6, 6, 4, 5, 6 | 6 | no | 1,645 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 5, 7, 5, 5, 6 | 5 | yes | 1,646 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 3, 3, 3, 3, 4 | 3 | yes | 1,648 | 0.54 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 3, 3, 3, 3, 3 | 3 | yes | 1,654 | 0.55 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 3, 3, 3, 3, 3 | 3 | yes | 1,776 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 3, 3, 3, 3, 3 | 3 | yes | 1,795 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 3, 3, 3, 3, 3 | 3 | yes | 1,856 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 3, 3, 3, 3, 3 | 3 | yes | 1,904 | 0.63 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 3, 3, 3, 3, 3 | 3 | yes | 1,962 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@734` | 3, 3, 3, 3, 3 | 3 | yes | 1,965 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@617.2` | 3, 3, 3, 3, 3 | 3 | yes | 1,975 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@673.1` | 3, 3, 3, 3, 3 | 3 | yes | 1,978 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@617.2` | 3, 3, 3, 3, 3 | 3 | yes | 2,003 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@566` | 3, 3, 3, 3, 3 | 3 | yes | 2,010 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@673.1` | 3, 3, 3, 3, 3 | 3 | yes | 2,059 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@566` | 3, 3, 3, 3, 3 | 3 | yes | 2,212 | 0.73 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 103, 103, 103, 103, 103 | 103 | no | 246 | 0.13 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 103, 103, 103, 103, 103 | 103 | no | 249 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.13 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.13 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 103, 103, 103, 104, 104 | 103 | no | 287 | 0.15 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 103, 103, 103, 103, 103 | 103 | no | 287 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 30, 30, 30, 30, 30 | 30 | no | 291 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 30, 30, 30, 30, 30 | 30 | no | 296 | 0.15 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 30, 30, 30, 30, 30 | 30 | no | 323 | 0.17 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 103, 103, 103, 103, 103 | 103 | no | 326 | 0.17 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 103, 103, 103, 103, 103 | 103 | no | 328 | 0.17 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 30, 30, 30, 30, 30 | 30 | no | 356 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 102, 102, 102, 102, 96 | 102 | no | 404 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 102, 102, 102, 102, 102 | 102 | no | 404 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 30, 30, 30, 30, 30 | 30 | no | 409 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 30, 30, 30, 30, 30 | 30 | no | 410 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 106, 106, 106, 106, 106 | 106 | no | 418 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 30, 30, 30, 30, 30 | 30 | no | 421 | 0.22 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 106, 102, 102, 104, 104 | 104 | no | 444 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 30, 30, 30, 30, 30 | 30 | no | 448 | 0.23 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 90, 93, 87, 88, 86 | 88 | no | 485 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 8, 5, 5, 6, 4 | 5 | yes | 487 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 30, 30, 30, 30, 30 | 30 | no | 487 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 3, 3, 3, 3, 3 | 3 | yes | 552 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 4, 4, 4, 4, 4 | 4 | yes | 553 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 4, 4, 4, 6, 4 | 4 | yes | 562 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 3, 3, 3, 3, 3 | 3 | yes | 562 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 3, 3, 3, 5, 3 | 3 | yes | 642 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 3, 3, 3, 3, 3 | 3 | yes | 642 | 0.33 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 3, 3, 3, 3, 3 | 3 | yes | 643 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 3, 3, 3, 3, 3 | 3 | yes | 643 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 3, 3, 3, 3, 3 | 3 | yes | 720 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 6, 4, 6, 4, 6 | 6 | no | 721 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 3, 5, 3, 3, 3 | 3 | yes | 796 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 3, 3, 3, 3, 3 | 3 | yes | 796 | 0.41 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 3, 3, 3, 3, 3 | 3 | yes | 798 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 3, 3, 3, 3, 3 | 3 | yes | 798 | 0.41 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 3, 3, 3, 3, 3 | 3 | yes | 824 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 3, 3, 3, 3, 3 | 3 | yes | 824 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 3, 3, 4, 4, 4 | 4 | yes | 826 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 3, 3, 2, 3 | 3 | yes | 828 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,143 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,144 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 2, 2, 2, 2, 2 | 2 | yes | 1,203 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 2, 2, 2, 2, 2 | 2 | yes | 1,206 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 2, 2, 2, 2, 2 | 2 | yes | 1,261 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 2, 2, 2, 2, 2 | 2 | yes | 1,268 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 2, 2, 2, 2, 2 | 2 | yes | 1,306 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 2, 2, 2, 2, 2 | 2 | yes | 1,334 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 2, 2, 2, 2, 2 | 2 | yes | 1,339 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 2, 2, 2, 2, 2 | 2 | yes | 1,378 | 0.71 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 2, 2, 2, 2, 2 | 2 | yes | 1,464 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,510 | 0.78 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1234` | 2, 2, 2, 2, 2 | 2 | yes | 1,516 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1132` | 2, 2, 2, 2, 2 | 2 | yes | 1,549 | 0.80 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 2, 2, 2, 2, 2 | 2 | yes | 1,645 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1038` | 2, 2, 2, 2, 2 | 2 | yes | 1,646 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 2, 2, 2, 2, 2 | 2 | yes | 1,648 | 0.85 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@951.9` | 2, 2, 2, 2, 2 | 2 | yes | 1,654 | 0.85 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 2, 2, 2, 2, 2 | 2 | yes | 1,776 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@872.9` | 2, 2, 2, 2, 2 | 2 | yes | 1,795 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 2, 2, 2, 2, 2 | 2 | yes | 1,856 | 0.96 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@800.4` | 2, 2, 2, 2, 2 | 2 | yes | 1,904 | 0.98 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 103, 103, 103, 103, 103 | 103 | no | 246 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 103, 103, 103, 103, 103 | 103 | no | 249 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.18 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.18 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 103, 103, 103, 104, 104 | 103 | no | 287 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 100, 100, 100, 100, 100 | 100 | no | 287 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 30, 30, 30, 30, 30 | 30 | no | 291 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 30, 30, 30, 30, 30 | 30 | no | 296 | 0.21 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 30, 30, 30, 30, 30 | 30 | no | 323 | 0.23 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 86, 87, 91, 88, 88 | 88 | no | 326 | 0.23 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 70, 70, 70, 70, 73 | 70 | no | 328 | 0.23 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 29, 29, 29, 29, 29 | 29 | no | 356 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 72, 72, 72, 72, 67 | 72 | no | 404 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 62, 69, 65, 71, 67 | 67 | no | 404 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 29, 29, 29, 29, 29 | 29 | no | 409 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 29, 29, 29, 29, 29 | 29 | no | 410 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 5, 5, 6, 6, 5 | 5 | yes | 418 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 3, 3, 3, 3, 3 | 3 | yes | 421 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 3, 3, 3, 3, 3 | 3 | yes | 444 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 3, 3, 3, 3, 3 | 3 | yes | 448 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 3, 3, 3, 3, 3 | 3 | yes | 485 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 3, 3, 3, 3, 3 | 3 | yes | 552 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 3, 3, 3, 3, 3 | 3 | yes | 553 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 3, 3, 3, 3, 3 | 3 | yes | 562 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 3, 3, 3, 3, 3 | 3 | yes | 562 | 0.40 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 3, 3, 3, 3, 3 | 3 | yes | 642 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 3, 3, 3, 3, 3 | 3 | yes | 642 | 0.46 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 3, 3, 3, 3, 3 | 3 | yes | 643 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 3, 3, 3, 3, 3 | 3 | yes | 643 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 3, 3, 3, 3, 3 | 3 | yes | 720 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 3, 3, 3, 3, 3 | 3 | yes | 721 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 3, 3, 3, 3, 3 | 3 | yes | 796 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 3, 3, 3, 3, 3 | 3 | yes | 796 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 3, 3, 3, 3, 3 | 3 | yes | 798 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 3, 3, 3, 3, 3 | 3 | yes | 798 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 826 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 828 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.71 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.71 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,143 | 0.82 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,144 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 2, 2, 2, 2, 2 | 2 | yes | 1,203 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1746` | 2, 2, 2, 2, 2 | 2 | yes | 1,206 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 2, 2, 2, 2, 2 | 2 | yes | 1,261 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 2, 2, 2, 2, 2 | 2 | yes | 1,268 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601` | 2, 2, 2, 2, 2 | 2 | yes | 1,306 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 2, 2, 2, 2, 2 | 2 | yes | 1,334 | 0.95 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1468` | 2, 2, 2, 2, 2 | 2 | yes | 1,339 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1346` | 2, 2, 2, 2, 2 | 2 | yes | 1,378 | 0.99 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 103, 103, 103, 103, 103 | 103 | no | 246 | 0.21 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 98, 98, 98, 98, 98 | 98 | no | 249 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.22 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 30, 30, 30, 30, 30 | 30 | no | 258 | 0.22 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 96, 96, 96, 97, 97 | 96 | no | 287 | 0.25 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 90, 90, 90, 90, 90 | 90 | no | 287 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 3, 3, 3, 3, 3 | 3 | yes | 291 | 0.25 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 30, 30, 30, 30, 30 | 30 | no | 296 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 3, 3, 3, 3, 3 | 3 | yes | 323 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 39, 39, 47, 41, 43 | 41 | no | 326 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 4, 4, 4, 4, 4 | 4 | yes | 328 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 3, 3, 3, 3, 3 | 3 | yes | 356 | 0.31 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 4, 4, 4, 4, 4 | 4 | yes | 404 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 3, 3, 3, 3, 3 | 3 | yes | 404 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 3, 3, 3, 3, 3 | 3 | yes | 409 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 3, 3, 3, 3, 3 | 3 | yes | 410 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 3, 3, 3, 3, 3 | 3 | yes | 418 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 3, 3, 3, 3, 3 | 3 | yes | 421 | 0.37 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 3, 3, 3, 3, 3 | 3 | yes | 444 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 3, 3, 3, 3, 3 | 3 | yes | 448 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 3, 3, 3, 3, 3 | 3 | yes | 485 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 3, 3, 3, 3, 3 | 3 | yes | 487 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 2, 2, 2, 2, 2 | 2 | yes | 552 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 2, 2, 2, 2, 2 | 2 | yes | 553 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 3, 3, 3, 3, 3 | 3 | yes | 562 | 0.49 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 3, 3, 3, 3, 3 | 3 | yes | 562 | 0.49 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 2, 2, 2, 2, 2 | 2 | yes | 642 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 2, 2, 2, 2, 2 | 2 | yes | 642 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 2 | yes | 643 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 2 | yes | 643 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 2, 2, 2, 2, 2 | 2 | yes | 720 | 0.63 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 2, 2, 2, 2, 2 | 2 | yes | 721 | 0.63 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 2, 2, 2, 2, 2 | 2 | yes | 796 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 2, 2, 2, 2, 2 | 2 | yes | 796 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 2, 2, 2, 2, 2 | 2 | yes | 798 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 2, 2, 2, 2, 2 | 2 | yes | 798 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 826 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 828 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2469` | 2, 2, 2, 2, 2 | 2 | yes | 984 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2076` | 2, 2, 2, 2, 2 | 2 | yes | 989 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2264` | 2, 2, 2, 2, 2 | 2 | yes | 996 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,143 | 0.99 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@1904` | 2, 2, 2, 2, 2 | 2 | yes | 1,144 | 0.99 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 97, 97, 97, 97, 97 | 97 | no | 246 | 0.26 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 43, 40, 38, 44, 44 | 43 | no | 249 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13970` | 28, 28, 28, 28, 3 | 28 | no | 258 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@15230` | 28, 28, 28, 28, 28 | 28 | no | 258 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 4, 4, 4, 4, 4 | 4 | yes | 287 | 0.30 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 4, 4, 4, 4, 4 | 4 | yes | 287 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11740` | 3, 3, 3, 3, 3 | 3 | yes | 291 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12810` | 3, 3, 3, 3, 3 | 3 | yes | 296 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 3, 3, 3, 3, 3 | 3 | yes | 323 | 0.34 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10770` | 4, 4, 4, 4, 4 | 4 | yes | 326 | 0.34 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 4, 4, 4, 4, 3 | 4 | yes | 328 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9876` | 3, 3, 3, 3, 3 | 3 | yes | 356 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 3, 3, 3, 3, 4 | 3 | yes | 404 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 3, 3, 3, 3, 3 | 3 | yes | 404 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9056` | 3, 3, 3, 3, 3 | 3 | yes | 409 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8304` | 3, 3, 3, 3, 3 | 3 | yes | 410 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 3, 3, 3, 3, 3 | 3 | yes | 418 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7615` | 3, 3, 3, 3, 3 | 3 | yes | 421 | 0.44 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 3, 3, 3, 3, 3 | 3 | yes | 444 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6983` | 2, 2, 2, 2, 2 | 2 | yes | 448 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 2, 2, 2, 2, 2 | 2 | yes | 485 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 2, 2, 2, 2, 2 | 2 | yes | 487 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5872` | 2, 2, 2, 2, 2 | 2 | yes | 487 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6404` | 2, 2, 2, 2, 2 | 2 | yes | 487 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 2, 2, 2, 2, 2 | 2 | yes | 552 | 0.58 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4938` | 2, 2, 2, 2, 2 | 2 | yes | 553 | 0.58 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 2, 2, 2, 2, 2 | 2 | yes | 562 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5385` | 2, 2, 2, 2, 2 | 2 | yes | 562 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 2, 2, 2, 2, 2 | 2 | yes | 642 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4528` | 2, 2, 2, 2, 2 | 2 | yes | 642 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 2 | yes | 643 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@4152` | 2, 2, 2, 2, 2 | 2 | yes | 643 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 2, 2, 2, 2, 2 | 2 | yes | 720 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3808` | 2, 2, 2, 2, 2 | 2 | yes | 721 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 2, 2, 2, 2, 2 | 2 | yes | 796 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3492` | 2, 2, 2, 2, 2 | 2 | yes | 796 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 2, 2, 2, 2, 2 | 2 | yes | 798 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@3202` | 2, 2, 2, 2, 2 | 2 | yes | 798 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2936` | 2, 2, 2, 2, 2 | 2 | yes | 824 | 0.87 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 826 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@2692` | 2, 2, 2, 2, 2 | 2 | yes | 828 | 0.87 |

