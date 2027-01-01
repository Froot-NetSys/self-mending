# Twitter: CMS-MeND (aligned_ewma:hold=6:grow=2, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 34 of 687 | 27136 (1,085) | 10126, 370 | `aligned_ewma:hold=6:grow=2@6169` | 29, 29, 43, 30, 38 | 974, 0.90x | 52428, 52428, 52428, 52428, 58982 |
| 2% | 34 of 687 | 20480 (819) | 7770, 362 | `aligned_ewma:hold=6:grow=2@17450` | 31, 29, 24, 28, 29 | 649, 0.79x | 39321, 39321, 39321, 39321, 39321 |
| 3% | 34 of 687 | 17408 (696) | 6384, 375 | `aligned_ewma:min=1024:hold=6:grow=2@32000` | 38, 35, 28, 28, 29 | 503, 0.72x | 29491, 29491, 29491, 29491, 29491 |
| 4% | 34 of 687 | 15360 (614) | 5632, 368 | `aligned_ewma:min=1024:hold=6:grow=2@38050` | 34, 29, 32, 37, 30 | 464, 0.75x | 26214, 26214, 26214, 26214, 26214 |
| 5% | 34 of 687 | 13596 (544) | 5165, 358 | `aligned_ewma:min=1024:hold=6:grow=2@58690` | 28, 27, 32, 27, 33 | 380, 0.70x | 19660, 19660, 19660, 19660, 19660 |

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@98700` | 613, 616, 613, 611, 614 | 613 | no | 285 | 0.26 |
| `aligned_ewma:min=1024:hold=6:grow=2@98700` | 616, 609, 615, 612, 613 | 613 | no | 285 | 0.26 |
| `aligned_ewma:hold=6:grow=2@90510` | 603, 609, 603, 605, 604 | 604 | no | 309 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2@90510` | 601, 606, 602, 606, 604 | 604 | no | 310 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2@83000` | 602, 604, 605, 604, 603 | 604 | no | 319 | 0.29 |
| `aligned_ewma:hold=6:grow=2@83000` | 603, 604, 603, 601, 605 | 603 | no | 321 | 0.30 |
| `aligned_ewma:min=1024:hold=6:grow=2@76110` | 601, 603, 600, 602, 603 | 602 | no | 332 | 0.31 |
| `aligned_ewma:hold=6:grow=2@76110` | 603, 601, 599, 600, 600 | 600 | no | 332 | 0.31 |
| `aligned_ewma:hold=6:grow=2@69790` | 597, 601, 593, 597, 595 | 597 | no | 347 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2@69790` | 595, 596, 596, 593, 598 | 596 | no | 348 | 0.32 |
| `aligned_ewma:hold=6:grow=2@64000` | 593, 592, 592, 592, 592 | 592 | no | 360 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2@64000` | 593, 592, 592, 594, 592 | 592 | no | 361 | 0.33 |
| `aligned_ewma:min=1024:hold=6:grow=2@58690` | 586, 588, 588, 589, 583 | 588 | no | 380 | 0.35 |
| `aligned_ewma:hold=6:grow=2@58690` | 591, 586, 584, 584, 584 | 584 | no | 381 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@53820` | 580, 581, 583, 583, 582 | 582 | no | 395 | 0.36 |
| `aligned_ewma:hold=6:grow=2@53820` | 582, 583, 583, 586, 581 | 583 | no | 396 | 0.36 |
| `aligned_ewma:hold=6:grow=2@49350` | 576, 579, 576, 577, 579 | 577 | no | 409 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@49350` | 577, 577, 576, 579, 577 | 577 | no | 412 | 0.38 |
| `aligned_ewma:hold=6:grow=2@45250` | 565, 571, 560, 567, 573 | 567 | no | 427 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@45250` | 568, 566, 572, 568, 560 | 568 | no | 431 | 0.40 |
| `aligned_ewma:min=1024:hold=6:grow=2@41500` | 567, 563, 561, 569, 557 | 563 | no | 445 | 0.41 |
| `aligned_ewma:hold=6:grow=2@41500` | 558, 564, 556, 560, 565 | 560 | no | 446 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@38050` | 546, 551, 551, 551, 551 | 551 | no | 464 | 0.43 |
| `aligned_ewma:hold=6:grow=2@38050` | 553, 559, 549, 554, 546 | 553 | no | 468 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2@34900` | 542, 540, 542, 552, 540 | 542 | no | 484 | 0.45 |
| `aligned_ewma:hold=6:grow=2@34900` | 542, 539, 540, 544, 529 | 540 | no | 485 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2@32000` | 528, 534, 532, 539, 533 | 533 | no | 503 | 0.46 |
| `aligned_ewma:hold=6:grow=2@32000` | 532, 532, 521, 534, 539 | 532 | no | 511 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2@29340` | 520, 517, 528, 523, 499 | 520 | no | 512 | 0.47 |
| `aligned_ewma:hold=6:grow=2@29340` | 509, 507, 513, 527, 517 | 513 | no | 523 | 0.48 |
| `aligned_ewma:hold=6:grow=2@26910` | 496, 496, 494, 487, 492 | 494 | no | 541 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@26910` | 487, 487, 490, 484, 486 | 487 | no | 542 | 0.50 |
| `aligned_ewma:hold=6:grow=2@24680` | 452, 472, 472, 468, 468 | 468 | no | 557 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2@24680` | 480, 476, 481, 456, 464 | 476 | no | 562 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@22630` | 426, 420, 445, 439, 438 | 438 | no | 576 | 0.53 |
| `aligned_ewma:hold=6:grow=2@22630` | 426, 440, 435, 424, 440 | 435 | no | 578 | 0.53 |
| `aligned_ewma:hold=6:grow=2@20750` | 383, 363, 354, 374, 365 | 365 | no | 596 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@20750` | 359, 359, 371, 376, 348 | 359 | no | 602 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@19030` | 273, 278, 278, 276, 273 | 276 | no | 633 | 0.58 |
| `aligned_ewma:hold=6:grow=2@19030` | 277, 285, 278, 276, 285 | 278 | no | 634 | 0.58 |
| `aligned_ewma:hold=6:grow=2@17450` | 230, 223, 223, 232, 231 | 230 | no | 649 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2@17450` | 205, 235, 228, 233, 228 | 228 | no | 655 | 0.60 |
| `aligned_ewma:hold=6:grow=2@16000` | 183, 168, 168, 187, 162 | 168 | no | 660 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2@16000` | 165, 168, 160, 171, 174 | 168 | no | 676 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@14670` | 135, 126, 134, 124, 135 | 134 | no | 686 | 0.63 |
| `aligned_ewma:hold=6:grow=2@14670` | 132, 134, 136, 139, 127 | 134 | no | 704 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2@13450` | 89, 86, 108, 103, 102 | 102 | no | 706 | 0.65 |
| `aligned_ewma:hold=6:grow=2@13450` | 102, 104, 106, 95, 107 | 104 | no | 716 | 0.66 |
| `aligned_ewma:hold=6:grow=2@12340` | 71, 74, 73, 69, 61 | 71 | no | 750 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@12340` | 77, 80, 79, 75, 80 | 79 | no | 752 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@11310` | 62, 59, 66, 63, 64 | 63 | no | 767 | 0.71 |
| `aligned_ewma:hold=6:grow=2@11310` | 61, 69, 58, 63, 63 | 63 | no | 783 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2@10370` | 54, 54, 53, 42, 54 | 54 | no | 792 | 0.73 |
| `aligned_ewma:hold=6:grow=2@10370` | 48, 45, 43, 57, 58 | 48 | no | 797 | 0.73 |
| `aligned_ewma:hold=6:grow=2@9514` | 44, 47, 48, 43, 46 | 46 | no | 823 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@9514` | 52, 46, 43, 38, 37 | 43 | no | 834 | 0.77 |
| `aligned_ewma:hold=6:grow=2@8724` | 42, 36, 47, 43, 37 | 42 | no | 858 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@8724` | 39, 45, 37, 50, 40 | 40 | no | 863 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@8000` | 37, 42, 30, 48, 48 | 42 | no | 898 | 0.83 |
| `aligned_ewma:hold=6:grow=2@8000` | 42, 39, 42, 32, 31 | 39 | no | 905 | 0.83 |
| `aligned_ewma:hold=6:grow=2@7336` | 41, 38, 35, 42, 42 | 41 | no | 921 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2@7336` | 44, 38, 38, 35, 42 | 38 | no | 924 | 0.85 |
| `aligned_ewma:hold=6:grow=2@6727` | 42, 42, 34, 36, 46 | 42 | no | 949 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2@6727` | 38, 41, 43, 36, 39 | 39 | no | 960 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2@6169` | 36, 39, 35, 34, 35 | 35 | no | 972 | 0.90 |
| `aligned_ewma:hold=6:grow=2@6169` | 29, 29, 43, 30, 38 | 30 | yes | 974 | 0.90 |
| `aligned_ewma:hold=6:grow=2@5657` | 36, 32, 28, 31, 30 | 31 | yes | 1,026 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2@5657` | 38, 21, 30, 33, 28 | 30 | yes | 1,046 | 0.96 |
| `aligned_ewma:hold=6:grow=2@5187` | 26, 30, 26, 29, 29 | 29 | yes | 1,070 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2@5187` | 21, 29, 27, 30, 31 | 29 | yes | 1,074 | 0.99 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@98700` | 588, 589, 583, 588, 580 | 588 | no | 285 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2@98700` | 587, 585, 588, 588, 582 | 587 | no | 285 | 0.35 |
| `aligned_ewma:hold=6:grow=2@90510` | 575, 582, 578, 576, 577 | 577 | no | 309 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@90510` | 578, 582, 576, 579, 576 | 578 | no | 310 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2@83000` | 574, 576, 579, 577, 575 | 576 | no | 319 | 0.39 |
| `aligned_ewma:hold=6:grow=2@83000` | 576, 576, 576, 575, 576 | 576 | no | 321 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2@76110` | 565, 568, 565, 566, 565 | 565 | no | 332 | 0.41 |
| `aligned_ewma:hold=6:grow=2@76110` | 563, 563, 567, 568, 560 | 563 | no | 332 | 0.41 |
| `aligned_ewma:hold=6:grow=2@69790` | 560, 562, 552, 563, 556 | 560 | no | 347 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2@69790` | 556, 557, 557, 555, 555 | 556 | no | 348 | 0.42 |
| `aligned_ewma:hold=6:grow=2@64000` | 558, 554, 546, 555, 556 | 555 | no | 360 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2@64000` | 550, 553, 554, 545, 555 | 553 | no | 361 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2@58690` | 541, 543, 542, 544, 542 | 542 | no | 380 | 0.46 |
| `aligned_ewma:hold=6:grow=2@58690` | 541, 537, 537, 535, 542 | 537 | no | 381 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2@53820` | 524, 531, 533, 529, 526 | 529 | no | 395 | 0.48 |
| `aligned_ewma:hold=6:grow=2@53820` | 519, 527, 527, 533, 529 | 527 | no | 396 | 0.48 |
| `aligned_ewma:hold=6:grow=2@49350` | 509, 503, 507, 509, 501 | 507 | no | 409 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@49350` | 502, 501, 498, 503, 513 | 502 | no | 412 | 0.50 |
| `aligned_ewma:hold=6:grow=2@45250` | 458, 465, 466, 468, 465 | 465 | no | 427 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@45250` | 459, 466, 470, 471, 439 | 466 | no | 431 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2@41500` | 411, 402, 403, 405, 403 | 403 | no | 445 | 0.54 |
| `aligned_ewma:hold=6:grow=2@41500` | 395, 403, 400, 404, 413 | 403 | no | 446 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2@38050` | 359, 363, 358, 362, 372 | 362 | no | 464 | 0.57 |
| `aligned_ewma:hold=6:grow=2@38050` | 353, 364, 361, 372, 361 | 361 | no | 468 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2@34900` | 273, 277, 291, 292, 288 | 288 | no | 484 | 0.59 |
| `aligned_ewma:hold=6:grow=2@34900` | 275, 265, 277, 283, 277 | 277 | no | 485 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@32000` | 189, 176, 177, 182, 191 | 182 | no | 503 | 0.61 |
| `aligned_ewma:hold=6:grow=2@32000` | 184, 174, 181, 203, 186 | 184 | no | 511 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@29340` | 145, 131, 147, 144, 140 | 144 | no | 512 | 0.63 |
| `aligned_ewma:hold=6:grow=2@29340` | 134, 143, 133, 144, 129 | 134 | no | 523 | 0.64 |
| `aligned_ewma:hold=6:grow=2@26910` | 85, 97, 89, 98, 87 | 89 | no | 541 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@26910` | 85, 100, 93, 103, 87 | 93 | no | 542 | 0.66 |
| `aligned_ewma:hold=6:grow=2@24680` | 52, 50, 60, 62, 65 | 60 | no | 557 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2@24680` | 47, 55, 51, 54, 61 | 54 | no | 562 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2@22630` | 47, 47, 34, 35, 36 | 36 | no | 576 | 0.70 |
| `aligned_ewma:hold=6:grow=2@22630` | 47, 40, 38, 45, 37 | 40 | no | 578 | 0.71 |
| `aligned_ewma:hold=6:grow=2@20750` | 44, 52, 34, 42, 39 | 42 | no | 596 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@20750` | 53, 34, 43, 39, 54 | 43 | no | 602 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2@19030` | 47, 41, 42, 34, 36 | 41 | no | 633 | 0.77 |
| `aligned_ewma:hold=6:grow=2@19030` | 38, 34, 39, 46, 37 | 38 | no | 634 | 0.77 |
| `aligned_ewma:hold=6:grow=2@17450` | 31, 29, 24, 28, 29 | 29 | yes | 649 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@17450` | 27, 42, 23, 20, 27 | 27 | yes | 655 | 0.80 |
| `aligned_ewma:hold=6:grow=2@16000` | 41, 32, 32, 36, 27 | 32 | yes | 660 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@16000` | 29, 27, 32, 29, 21 | 29 | yes | 676 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@14670` | 32, 25, 27, 30, 32 | 30 | yes | 686 | 0.84 |
| `aligned_ewma:hold=6:grow=2@14670` | 29, 23, 21, 37, 30 | 29 | yes | 704 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@13450` | 21, 19, 26, 26, 26 | 26 | yes | 706 | 0.86 |
| `aligned_ewma:hold=6:grow=2@13450` | 25, 31, 25, 21, 26 | 25 | yes | 716 | 0.87 |
| `aligned_ewma:hold=6:grow=2@12340` | 21, 22, 23, 24, 17 | 22 | yes | 750 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@12340` | 23, 27, 24, 27, 24 | 24 | yes | 752 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@11310` | 28, 21, 24, 22, 25 | 24 | yes | 767 | 0.94 |
| `aligned_ewma:hold=6:grow=2@11310` | 23, 27, 22, 25, 23 | 23 | yes | 783 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2@10370` | 22, 25, 27, 17, 26 | 25 | yes | 792 | 0.97 |
| `aligned_ewma:hold=6:grow=2@10370` | 25, 23, 17, 32, 26 | 25 | yes | 797 | 0.97 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@98700` | 562, 562, 560, 564, 559 | 562 | no | 285 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2@98700` | 561, 556, 562, 564, 559 | 561 | no | 285 | 0.41 |
| `aligned_ewma:hold=6:grow=2@90510` | 546, 554, 545, 545, 545 | 545 | no | 309 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2@90510` | 547, 551, 545, 551, 545 | 547 | no | 310 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2@83000` | 537, 547, 550, 544, 543 | 544 | no | 319 | 0.46 |
| `aligned_ewma:hold=6:grow=2@83000` | 542, 549, 544, 536, 547 | 544 | no | 321 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2@76110` | 535, 536, 535, 533, 536 | 535 | no | 332 | 0.48 |
| `aligned_ewma:hold=6:grow=2@76110` | 531, 532, 531, 532, 524 | 531 | no | 332 | 0.48 |
| `aligned_ewma:hold=6:grow=2@69790` | 506, 519, 506, 516, 512 | 512 | no | 347 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@69790` | 510, 517, 504, 513, 508 | 510 | no | 348 | 0.50 |
| `aligned_ewma:hold=6:grow=2@64000` | 478, 461, 455, 462, 456 | 461 | no | 360 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@64000` | 450, 468, 463, 454, 446 | 454 | no | 361 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@58690` | 392, 398, 399, 395, 394 | 395 | no | 380 | 0.55 |
| `aligned_ewma:hold=6:grow=2@58690` | 401, 394, 397, 395, 394 | 395 | no | 381 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2@53820` | 334, 340, 334, 326, 341 | 334 | no | 395 | 0.57 |
| `aligned_ewma:hold=6:grow=2@53820` | 328, 325, 322, 332, 328 | 328 | no | 396 | 0.57 |
| `aligned_ewma:hold=6:grow=2@49350` | 246, 225, 236, 236, 232 | 236 | no | 409 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@49350` | 241, 246, 243, 258, 245 | 245 | no | 412 | 0.59 |
| `aligned_ewma:hold=6:grow=2@45250` | 140, 137, 147, 138, 133 | 138 | no | 427 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2@45250` | 146, 141, 147, 134, 144 | 144 | no | 431 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@41500` | 83, 90, 85, 95, 91 | 90 | no | 445 | 0.64 |
| `aligned_ewma:hold=6:grow=2@41500` | 85, 102, 89, 82, 86 | 86 | no | 446 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@38050` | 64, 56, 60, 66, 55 | 60 | no | 464 | 0.67 |
| `aligned_ewma:hold=6:grow=2@38050` | 55, 47, 49, 55, 55 | 55 | no | 468 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@34900` | 39, 42, 45, 24, 30 | 39 | no | 484 | 0.70 |
| `aligned_ewma:hold=6:grow=2@34900` | 43, 36, 37, 37, 37 | 37 | no | 485 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@32000` | 38, 35, 28, 28, 29 | 29 | yes | 503 | 0.72 |
| `aligned_ewma:hold=6:grow=2@32000` | 30, 29, 30, 33, 34 | 30 | yes | 511 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@29340` | 42, 32, 40, 46, 36 | 40 | no | 512 | 0.74 |
| `aligned_ewma:hold=6:grow=2@29340` | 35, 41, 40, 33, 30 | 35 | no | 523 | 0.75 |
| `aligned_ewma:hold=6:grow=2@26910` | 25, 36, 29, 35, 33 | 33 | yes | 541 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2@26910` | 26, 36, 32, 39, 30 | 32 | yes | 542 | 0.78 |
| `aligned_ewma:hold=6:grow=2@24680` | 26, 22, 25, 29, 30 | 26 | yes | 557 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2@24680` | 20, 25, 20, 24, 33 | 24 | yes | 562 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2@22630` | 30, 30, 23, 24, 25 | 25 | yes | 576 | 0.83 |
| `aligned_ewma:hold=6:grow=2@22630` | 32, 29, 28, 31, 26 | 29 | yes | 578 | 0.83 |
| `aligned_ewma:hold=6:grow=2@20750` | 32, 39, 24, 27, 29 | 29 | yes | 596 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@20750` | 36, 25, 28, 33, 39 | 33 | yes | 602 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2@19030` | 28, 27, 26, 25, 20 | 26 | yes | 633 | 0.91 |
| `aligned_ewma:hold=6:grow=2@19030` | 21, 21, 28, 31, 26 | 26 | yes | 634 | 0.91 |
| `aligned_ewma:hold=6:grow=2@17450` | 24, 18, 15, 19, 18 | 18 | yes | 649 | 0.93 |
| `aligned_ewma:min=1024:hold=6:grow=2@17450` | 18, 23, 18, 15, 18 | 18 | yes | 655 | 0.94 |
| `aligned_ewma:hold=6:grow=2@16000` | 31, 27, 25, 25, 21 | 25 | yes | 660 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2@16000` | 23, 15, 21, 24, 14 | 21 | yes | 676 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2@14670` | 29, 18, 22, 25, 27 | 25 | yes | 686 | 0.98 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@98700` | 532, 533, 512, 533, 527 | 532 | no | 285 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2@98700` | 535, 523, 537, 540, 525 | 535 | no | 285 | 0.46 |
| `aligned_ewma:hold=6:grow=2@90510` | 490, 499, 489, 479, 483 | 489 | no | 309 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@90510` | 493, 495, 486, 498, 487 | 493 | no | 310 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2@83000` | 463, 465, 470, 465, 461 | 465 | no | 319 | 0.52 |
| `aligned_ewma:hold=6:grow=2@83000` | 465, 460, 465, 457, 466 | 465 | no | 321 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@76110` | 405, 405, 402, 394, 397 | 402 | no | 332 | 0.54 |
| `aligned_ewma:hold=6:grow=2@76110` | 403, 399, 411, 410, 390 | 403 | no | 332 | 0.54 |
| `aligned_ewma:hold=6:grow=2@69790` | 319, 328, 315, 331, 304 | 319 | no | 347 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2@69790` | 319, 333, 315, 321, 326 | 321 | no | 348 | 0.57 |
| `aligned_ewma:hold=6:grow=2@64000` | 199, 197, 204, 188, 188 | 197 | no | 360 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@64000` | 191, 200, 191, 197, 181 | 191 | no | 361 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@58690` | 100, 98, 107, 95, 109 | 100 | no | 380 | 0.62 |
| `aligned_ewma:hold=6:grow=2@58690` | 103, 90, 107, 103, 97 | 103 | no | 381 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2@53820` | 60, 60, 59, 50, 57 | 59 | no | 395 | 0.64 |
| `aligned_ewma:hold=6:grow=2@53820` | 59, 47, 57, 54, 55 | 55 | no | 396 | 0.64 |
| `aligned_ewma:hold=6:grow=2@49350` | 50, 41, 44, 41, 40 | 41 | no | 409 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2@49350` | 46, 41, 47, 38, 34 | 41 | no | 412 | 0.67 |
| `aligned_ewma:hold=6:grow=2@45250` | 42, 42, 48, 37, 37 | 42 | no | 427 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@45250` | 48, 40, 45, 36, 54 | 45 | no | 431 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@41500` | 42, 44, 40, 50, 45 | 44 | no | 445 | 0.72 |
| `aligned_ewma:hold=6:grow=2@41500` | 40, 54, 44, 34, 42 | 42 | no | 446 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2@38050` | 34, 29, 32, 37, 30 | 32 | yes | 464 | 0.75 |
| `aligned_ewma:hold=6:grow=2@38050` | 29, 21, 25, 31, 31 | 29 | yes | 468 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2@34900` | 22, 25, 30, 12, 16 | 22 | yes | 484 | 0.79 |
| `aligned_ewma:hold=6:grow=2@34900` | 27, 22, 24, 23, 24 | 24 | yes | 485 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@32000` | 33, 27, 21, 25, 24 | 25 | yes | 503 | 0.82 |
| `aligned_ewma:hold=6:grow=2@32000` | 24, 23, 23, 26, 28 | 24 | yes | 511 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2@29340` | 36, 27, 34, 42, 32 | 34 | yes | 512 | 0.83 |
| `aligned_ewma:hold=6:grow=2@29340` | 28, 37, 36, 27, 29 | 29 | yes | 523 | 0.85 |
| `aligned_ewma:hold=6:grow=2@26910` | 23, 34, 26, 32, 30 | 30 | yes | 541 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2@26910` | 23, 30, 31, 31, 25 | 30 | yes | 542 | 0.88 |
| `aligned_ewma:hold=6:grow=2@24680` | 23, 19, 20, 29, 27 | 23 | yes | 557 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2@24680` | 18, 22, 18, 20, 28 | 20 | yes | 562 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2@22630` | 27, 24, 21, 23, 22 | 23 | yes | 576 | 0.94 |
| `aligned_ewma:hold=6:grow=2@22630` | 28, 26, 21, 28, 23 | 26 | yes | 578 | 0.94 |
| `aligned_ewma:hold=6:grow=2@20750` | 29, 34, 20, 23, 24 | 24 | yes | 596 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2@20750` | 30, 21, 22, 28, 31 | 28 | yes | 602 | 0.98 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2@98700` | 442, 444, 435, 454, 448 | 444 | no | 285 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2@98700` | 446, 449, 458, 461, 437 | 449 | no | 285 | 0.52 |
| `aligned_ewma:hold=6:grow=2@90510` | 298, 278, 298, 307, 287 | 298 | no | 309 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2@90510` | 302, 300, 290, 305, 285 | 300 | no | 310 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2@83000` | 205, 200, 204, 202, 198 | 202 | no | 319 | 0.59 |
| `aligned_ewma:hold=6:grow=2@83000` | 205, 204, 205, 201, 207 | 205 | no | 321 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2@76110` | 146, 155, 143, 144, 147 | 146 | no | 332 | 0.61 |
| `aligned_ewma:hold=6:grow=2@76110` | 146, 147, 153, 150, 136 | 147 | no | 332 | 0.61 |
| `aligned_ewma:hold=6:grow=2@69790` | 101, 95, 93, 102, 86 | 95 | no | 347 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2@69790` | 99, 98, 101, 100, 98 | 99 | no | 348 | 0.64 |
| `aligned_ewma:hold=6:grow=2@64000` | 46, 49, 55, 40, 49 | 49 | no | 360 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@64000` | 57, 48, 44, 53, 46 | 48 | no | 361 | 0.66 |
| `aligned_ewma:min=1024:hold=6:grow=2@58690` | 28, 27, 32, 27, 33 | 28 | yes | 380 | 0.70 |
| `aligned_ewma:hold=6:grow=2@58690` | 38, 27, 32, 29, 27 | 29 | yes | 381 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2@53820` | 26, 22, 23, 18, 24 | 23 | yes | 395 | 0.73 |
| `aligned_ewma:hold=6:grow=2@53820` | 22, 19, 26, 17, 21 | 21 | yes | 396 | 0.73 |
| `aligned_ewma:hold=6:grow=2@49350` | 29, 22, 27, 22, 25 | 25 | yes | 409 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2@49350` | 24, 21, 28, 22, 18 | 22 | yes | 412 | 0.76 |
| `aligned_ewma:hold=6:grow=2@45250` | 32, 33, 35, 28, 28 | 32 | yes | 427 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@45250` | 36, 28, 33, 26, 38 | 33 | yes | 431 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2@41500` | 35, 35, 31, 42, 37 | 35 | no | 445 | 0.82 |
| `aligned_ewma:hold=6:grow=2@41500` | 32, 44, 37, 28, 34 | 34 | yes | 446 | 0.82 |
| `aligned_ewma:min=1024:hold=6:grow=2@38050` | 29, 24, 26, 29, 25 | 26 | yes | 464 | 0.85 |
| `aligned_ewma:hold=6:grow=2@38050` | 24, 17, 19, 25, 27 | 24 | yes | 468 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2@34900` | 18, 21, 24, 10, 11 | 18 | yes | 484 | 0.89 |
| `aligned_ewma:hold=6:grow=2@34900` | 20, 17, 20, 19, 18 | 19 | yes | 485 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2@32000` | 26, 21, 17, 21, 20 | 21 | yes | 503 | 0.93 |
| `aligned_ewma:hold=6:grow=2@32000` | 18, 18, 19, 20, 23 | 19 | yes | 511 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2@29340` | 30, 23, 28, 37, 26 | 28 | yes | 512 | 0.94 |
| `aligned_ewma:hold=6:grow=2@29340` | 23, 30, 29, 22, 22 | 23 | yes | 523 | 0.96 |
| `aligned_ewma:hold=6:grow=2@26910` | 16, 28, 19, 25, 21 | 21 | yes | 541 | 1.00 |
| `aligned_ewma:min=1024:hold=6:grow=2@26910` | 18, 26, 24, 26, 21 | 24 | yes | 542 | 1.00 |

