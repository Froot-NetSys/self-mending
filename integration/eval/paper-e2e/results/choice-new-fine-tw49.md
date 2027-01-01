# Twitter: CMS-MeND (aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5, threshold grid in steps of 2^(1/8)) picked on the median of 5 replays

A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked (passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).

| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |
|---|---|---|---|---|---|---|---|
| 1% | 34 of 687 | 27136 (1,085) | 10126, 370 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8724` | 31, 33, 35, 38, 33 | 871, 0.80x | 45875, 52428, 52428, 45875, 52428 |
| 2% | 34 of 687 | 20480 (819) | 7770, 362 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 24, 34, 37, 35, 32 | 587, 0.72x | 32768, 32768, 32768, 32768, 32768 |
| 3% | 34 of 687 | 17408 (696) | 6384, 375 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 27, 34, 32, 36, 27 | 487, 0.70x | 29491, 29491, 29491, 29491, 26214 |
| 4% | 34 of 687 | 15360 (614) | 5632, 368 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 30, 37, 29, 33, 40 | 416, 0.68x | 22937, 22937, 19660, 22937, 22937 |
| 5% | 34 of 687 | 13596 (544) | 5165, 358 | `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 19, 20, 21, 22, 22 | 382, 0.70x | 19660, 19660, 19660, 19660, 22937 |

T = 1%: manual pick (common.OVERRIDE, stated in the paper text) instead of the rule's `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9514`.

## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)

### T = 1%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 613, 611, 613, 610, 616 | 613 | no | 289 | 0.27 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 613, 611, 613, 610, 616 | 613 | no | 289 | 0.27 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 605, 609, 604, 607, 605 | 605 | no | 308 | 0.28 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 605, 609, 604, 607, 605 | 605 | no | 308 | 0.28 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 603, 605, 606, 603, 605 | 605 | no | 318 | 0.29 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 603, 605, 606, 603, 605 | 605 | no | 318 | 0.29 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 601, 600, 601, 598, 599 | 600 | no | 334 | 0.31 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 601, 600, 601, 598, 599 | 600 | no | 334 | 0.31 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 595, 598, 596, 595, 599 | 596 | no | 349 | 0.32 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 595, 598, 596, 595, 599 | 596 | no | 349 | 0.32 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 593, 590, 591, 590, 595 | 591 | no | 364 | 0.34 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 593, 590, 591, 590, 595 | 591 | no | 364 | 0.34 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 586, 588, 587, 589, 583 | 587 | no | 382 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 586, 588, 587, 589, 583 | 587 | no | 382 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 586, 583, 583, 582, 582 | 583 | no | 396 | 0.36 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 586, 583, 583, 582, 582 | 583 | no | 396 | 0.36 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 576, 578, 580, 575, 577 | 577 | no | 416 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 576, 578, 580, 575, 577 | 577 | no | 416 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 568, 575, 575, 571, 571 | 571 | no | 424 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 568, 575, 575, 571, 571 | 571 | no | 424 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 562, 550, 557, 563, 562 | 562 | no | 450 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 562, 550, 557, 563, 562 | 562 | no | 450 | 0.41 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 555, 551, 549, 555, 544 | 551 | no | 469 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 555, 551, 549, 555, 544 | 551 | no | 469 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 547, 535, 533, 533, 538 | 535 | no | 487 | 0.45 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 547, 535, 533, 533, 538 | 535 | no | 487 | 0.45 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 519, 526, 524, 536, 528 | 526 | no | 512 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 519, 526, 524, 536, 528 | 526 | no | 512 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 493, 504, 515, 512, 516 | 512 | no | 525 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 493, 504, 515, 512, 516 | 512 | no | 525 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 472, 476, 478, 476, 494 | 476 | no | 547 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 472, 476, 478, 476, 494 | 476 | no | 547 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 465, 455, 449, 458, 437 | 455 | no | 567 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 465, 455, 449, 458, 437 | 455 | no | 567 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 451, 431, 422, 412, 431 | 431 | no | 587 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 451, 431, 422, 412, 431 | 431 | no | 587 | 0.54 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 350, 355, 347, 358, 371 | 355 | no | 609 | 0.56 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 350, 355, 347, 358, 371 | 355 | no | 609 | 0.56 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 262, 271, 256, 270, 269 | 269 | no | 639 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 262, 271, 256, 270, 269 | 269 | no | 639 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 224, 213, 205, 213, 216 | 213 | no | 661 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 224, 213, 205, 213, 216 | 213 | no | 661 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 151, 154, 156, 156, 171 | 156 | no | 687 | 0.63 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 151, 154, 156, 156, 171 | 156 | no | 687 | 0.63 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@14670` | 127, 117, 124, 124, 119 | 124 | no | 709 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@14670` | 127, 117, 124, 124, 119 | 124 | no | 709 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13450` | 98, 96, 75, 85, 86 | 86 | no | 725 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13450` | 98, 96, 75, 85, 86 | 86 | no | 725 | 0.67 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12340` | 66, 74, 66, 73, 66 | 66 | no | 754 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12340` | 66, 74, 66, 73, 66 | 66 | no | 754 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11310` | 51, 59, 58, 54, 49 | 54 | no | 795 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11310` | 51, 59, 58, 54, 49 | 54 | no | 795 | 0.73 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10370` | 46, 51, 43, 46, 38 | 46 | no | 817 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10370` | 46, 51, 43, 46, 38 | 46 | no | 817 | 0.75 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@9514` | 43, 40, 32, 26, 34 | 34 | yes | 845 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@9514` | 43, 40, 32, 26, 34 | 34 | yes | 845 | 0.78 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8724` | 31, 33, 35, 38, 33 | 33 | yes | 871 | 0.80 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8724` | 31, 33, 35, 38, 33 | 33 | yes | 871 | 0.80 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@8000` | 28, 28, 33, 33, 32 | 32 | yes | 906 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@8000` | 28, 28, 33, 33, 32 | 32 | yes | 906 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@7336` | 26, 36, 33, 30, 34 | 33 | yes | 961 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@7336` | 26, 36, 33, 30, 34 | 33 | yes | 961 | 0.89 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6727` | 22, 25, 29, 24, 22 | 24 | yes | 991 | 0.91 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6727` | 22, 25, 29, 24, 22 | 24 | yes | 991 | 0.91 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@6169` | 27, 32, 19, 25, 19 | 25 | yes | 1,016 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@6169` | 27, 32, 19, 25, 19 | 25 | yes | 1,016 | 0.94 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@5657` | 17, 22, 23, 20, 19 | 20 | yes | 1,055 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@5657` | 17, 22, 23, 20, 19 | 20 | yes | 1,055 | 0.97 |

### T = 2%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 588, 588, 586, 591, 587 | 588 | no | 289 | 0.35 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 588, 588, 586, 591, 587 | 588 | no | 289 | 0.35 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 582, 579, 578, 581, 576 | 579 | no | 308 | 0.38 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 582, 579, 578, 581, 576 | 579 | no | 308 | 0.38 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 575, 578, 578, 578, 577 | 578 | no | 318 | 0.39 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 575, 578, 578, 578, 577 | 578 | no | 318 | 0.39 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 566, 570, 565, 568, 567 | 567 | no | 334 | 0.41 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 566, 570, 565, 568, 567 | 567 | no | 334 | 0.41 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 555, 562, 560, 556, 562 | 560 | no | 349 | 0.43 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 555, 562, 560, 556, 562 | 560 | no | 349 | 0.43 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 554, 553, 554, 550, 558 | 554 | no | 364 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 554, 553, 554, 550, 558 | 554 | no | 364 | 0.44 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 538, 550, 548, 540, 534 | 540 | no | 382 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 538, 550, 548, 540, 534 | 540 | no | 382 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 531, 523, 527, 529, 533 | 529 | no | 396 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 531, 523, 527, 529, 533 | 529 | no | 396 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 500, 497, 518, 497, 502 | 500 | no | 416 | 0.51 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 500, 497, 518, 497, 502 | 500 | no | 416 | 0.51 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 469, 470, 477, 477, 475 | 475 | no | 424 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 469, 470, 477, 477, 475 | 475 | no | 424 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 409, 399, 424, 412, 424 | 412 | no | 450 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 409, 399, 424, 412, 424 | 412 | no | 450 | 0.55 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 362, 366, 347, 346, 347 | 347 | no | 469 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 362, 366, 347, 346, 347 | 347 | no | 469 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 277, 277, 274, 277, 285 | 277 | no | 487 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 277, 277, 274, 277, 285 | 277 | no | 487 | 0.60 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 176, 172, 174, 181, 166 | 174 | no | 512 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 176, 172, 174, 181, 166 | 174 | no | 512 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 129, 133, 123, 131, 126 | 129 | no | 525 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 129, 133, 123, 131, 126 | 129 | no | 525 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 81, 79, 81, 76, 83 | 81 | no | 547 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 81, 79, 81, 76, 83 | 81 | no | 547 | 0.67 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 49, 50, 56, 51, 62 | 51 | no | 567 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 49, 50, 56, 51, 62 | 51 | no | 567 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 24, 34, 37, 35, 32 | 34 | yes | 587 | 0.72 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 24, 34, 37, 35, 32 | 34 | yes | 587 | 0.72 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 34, 34, 35, 37, 37 | 35 | no | 609 | 0.74 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 34, 34, 35, 37, 37 | 35 | no | 609 | 0.74 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 24, 25, 25, 30, 28 | 25 | yes | 639 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 24, 25, 25, 30, 28 | 25 | yes | 639 | 0.78 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 20, 30, 20, 24, 25 | 24 | yes | 661 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 20, 30, 20, 24, 25 | 24 | yes | 661 | 0.81 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 25, 23, 23, 21, 21 | 23 | yes | 687 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 25, 23, 23, 21, 21 | 23 | yes | 687 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@14670` | 21, 24, 20, 23, 24 | 23 | yes | 709 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@14670` | 21, 24, 20, 23, 24 | 23 | yes | 709 | 0.87 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@13450` | 18, 20, 13, 12, 18 | 18 | yes | 725 | 0.88 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@13450` | 18, 20, 13, 12, 18 | 18 | yes | 725 | 0.88 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@12340` | 18, 20, 10, 22, 13 | 18 | yes | 754 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@12340` | 18, 20, 10, 22, 13 | 18 | yes | 754 | 0.92 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@11310` | 10, 19, 16, 17, 16 | 16 | yes | 795 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@11310` | 10, 19, 16, 17, 16 | 16 | yes | 795 | 0.97 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@10370` | 17, 17, 14, 14, 11 | 14 | yes | 817 | 1.00 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@10370` | 17, 17, 14, 14, 11 | 14 | yes | 817 | 1.00 |

### T = 3%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 567, 564, 560, 560, 566 | 564 | no | 289 | 0.42 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 567, 564, 560, 560, 566 | 564 | no | 289 | 0.42 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 555, 552, 553, 549, 552 | 552 | no | 308 | 0.44 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 555, 552, 553, 549, 552 | 552 | no | 308 | 0.44 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 547, 549, 548, 550, 545 | 548 | no | 318 | 0.46 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 547, 549, 548, 550, 545 | 548 | no | 318 | 0.46 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 530, 534, 531, 531, 530 | 531 | no | 334 | 0.48 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 530, 534, 531, 531, 530 | 531 | no | 334 | 0.48 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 513, 518, 510, 511, 519 | 513 | no | 349 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 513, 518, 510, 511, 519 | 513 | no | 349 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 460, 450, 448, 446, 459 | 450 | no | 364 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 460, 450, 448, 446, 459 | 450 | no | 364 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 399, 403, 399, 397, 395 | 399 | no | 382 | 0.55 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 399, 403, 399, 397, 395 | 399 | no | 382 | 0.55 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 340, 334, 333, 338, 327 | 334 | no | 396 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 340, 334, 333, 338, 327 | 334 | no | 396 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 235, 232, 242, 245, 245 | 242 | no | 416 | 0.60 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 235, 232, 242, 245, 245 | 242 | no | 416 | 0.60 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 139, 140, 133, 125, 138 | 138 | no | 424 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 139, 140, 133, 125, 138 | 138 | no | 424 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 81, 73, 73, 69, 76 | 73 | no | 450 | 0.65 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 81, 73, 73, 69, 76 | 73 | no | 450 | 0.65 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 47, 50, 58, 47, 57 | 50 | no | 469 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 47, 50, 58, 47, 57 | 50 | no | 469 | 0.67 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 27, 34, 32, 36, 27 | 32 | yes | 487 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 27, 34, 32, 36, 27 | 32 | yes | 487 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 24, 29, 29, 33, 30 | 29 | yes | 512 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 24, 29, 29, 33, 30 | 29 | yes | 512 | 0.73 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 30, 29, 26, 28, 28 | 28 | yes | 525 | 0.75 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 30, 29, 26, 28, 28 | 28 | yes | 525 | 0.75 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 27, 27, 22, 30, 25 | 27 | yes | 547 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 27, 27, 22, 30, 25 | 27 | yes | 547 | 0.79 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 24, 23, 22, 20, 25 | 23 | yes | 567 | 0.81 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 24, 23, 22, 20, 25 | 23 | yes | 567 | 0.81 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 13, 22, 21, 21, 17 | 21 | yes | 587 | 0.84 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 13, 22, 21, 21, 17 | 21 | yes | 587 | 0.84 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 22, 22, 21, 23, 24 | 22 | yes | 609 | 0.87 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 22, 22, 21, 23, 24 | 22 | yes | 609 | 0.87 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 15, 13, 16, 18, 14 | 15 | yes | 639 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@19030` | 15, 13, 16, 18, 14 | 15 | yes | 639 | 0.92 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 15, 19, 9, 15, 15 | 15 | yes | 661 | 0.95 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@17450` | 15, 19, 9, 15, 15 | 15 | yes | 661 | 0.95 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 15, 14, 11, 12, 15 | 14 | yes | 687 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@16000` | 15, 14, 11, 12, 15 | 14 | yes | 687 | 0.99 |

### T = 4%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 539, 537, 523, 521, 532 | 532 | no | 289 | 0.47 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 539, 537, 523, 521, 532 | 532 | no | 289 | 0.47 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 498, 492, 491, 493, 491 | 492 | no | 308 | 0.50 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 498, 492, 491, 493, 491 | 492 | no | 308 | 0.50 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 466, 469, 463, 465, 464 | 465 | no | 318 | 0.52 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 466, 469, 463, 465, 464 | 465 | no | 318 | 0.52 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 407, 405, 403, 399, 398 | 403 | no | 334 | 0.54 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 407, 405, 403, 399, 398 | 403 | no | 334 | 0.54 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 324, 328, 319, 324, 323 | 324 | no | 349 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 324, 328, 319, 324, 323 | 324 | no | 349 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 190, 187, 182, 177, 202 | 187 | no | 364 | 0.59 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 190, 187, 182, 177, 202 | 187 | no | 364 | 0.59 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 95, 91, 92, 90, 101 | 92 | no | 382 | 0.62 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 95, 91, 92, 90, 101 | 92 | no | 382 | 0.62 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 52, 46, 52, 55, 56 | 52 | no | 396 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 52, 46, 52, 55, 56 | 52 | no | 396 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 30, 37, 29, 33, 40 | 33 | yes | 416 | 0.68 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 30, 37, 29, 33, 40 | 33 | yes | 416 | 0.68 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 37, 37, 37, 38, 32 | 37 | no | 424 | 0.69 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 37, 37, 37, 38, 32 | 37 | no | 424 | 0.69 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 34, 29, 33, 30, 28 | 30 | yes | 450 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 34, 29, 33, 30, 28 | 30 | yes | 450 | 0.73 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 21, 21, 28, 26, 29 | 26 | yes | 469 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 21, 21, 28, 26, 29 | 26 | yes | 469 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 17, 22, 20, 23, 13 | 20 | yes | 487 | 0.79 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 17, 22, 20, 23, 13 | 20 | yes | 487 | 0.79 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 18, 22, 22, 27, 23 | 22 | yes | 512 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 18, 22, 22, 27, 23 | 22 | yes | 512 | 0.83 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 26, 24, 20, 24, 23 | 24 | yes | 525 | 0.85 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 26, 24, 20, 24, 23 | 24 | yes | 525 | 0.85 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 22, 20, 19, 24, 21 | 21 | yes | 547 | 0.89 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@26910` | 22, 20, 19, 24, 21 | 21 | yes | 547 | 0.89 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 21, 18, 18, 17, 21 | 18 | yes | 567 | 0.92 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@24680` | 21, 18, 18, 17, 21 | 18 | yes | 567 | 0.92 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 12, 18, 16, 19, 17 | 17 | yes | 587 | 0.96 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@22630` | 12, 18, 16, 19, 17 | 17 | yes | 587 | 0.96 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 18, 17, 20, 19, 21 | 19 | yes | 609 | 0.99 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@20750` | 18, 17, 20, 19, 21 | 19 | yes | 609 | 0.99 |

### T = 5%

| config | over T per repeat | median | passes | median kB | ratio vs worst case |
|---|---|---|---|---|---|
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 448, 453, 427, 454, 438 | 448 | no | 289 | 0.53 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@98700` | 448, 453, 427, 454, 438 | 448 | no | 289 | 0.53 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 293, 275, 288, 287, 291 | 288 | no | 308 | 0.57 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@90510` | 293, 275, 288, 287, 291 | 288 | no | 308 | 0.57 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 195, 209, 203, 208, 202 | 203 | no | 318 | 0.58 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@83000` | 195, 209, 203, 208, 202 | 203 | no | 318 | 0.58 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 145, 143, 138, 147, 136 | 143 | no | 334 | 0.61 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@76110` | 145, 143, 138, 147, 136 | 143 | no | 334 | 0.61 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 95, 87, 93, 92, 84 | 92 | no | 349 | 0.64 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@69790` | 95, 87, 93, 92, 84 | 92 | no | 349 | 0.64 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 43, 44, 43, 46, 47 | 44 | no | 364 | 0.67 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@64000` | 43, 44, 43, 46, 47 | 44 | no | 364 | 0.67 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 19, 20, 21, 22, 22 | 21 | yes | 382 | 0.70 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@58690` | 19, 20, 21, 22, 22 | 21 | yes | 382 | 0.70 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 16, 16, 17, 13, 15 | 16 | yes | 396 | 0.73 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@53820` | 16, 16, 17, 13, 15 | 16 | yes | 396 | 0.73 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 14, 20, 14, 16, 20 | 16 | yes | 416 | 0.76 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@49350` | 14, 20, 14, 16, 20 | 16 | yes | 416 | 0.76 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 28, 25, 28, 29, 23 | 28 | yes | 424 | 0.78 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@45250` | 28, 25, 28, 29, 23 | 28 | yes | 424 | 0.78 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 28, 24, 26, 25, 24 | 25 | yes | 450 | 0.83 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@41500` | 28, 24, 26, 25, 24 | 25 | yes | 450 | 0.83 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 17, 17, 23, 18, 21 | 18 | yes | 469 | 0.86 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@38050` | 17, 17, 23, 18, 21 | 18 | yes | 469 | 0.86 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 13, 14, 15, 17, 9 | 14 | yes | 487 | 0.90 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@34900` | 13, 14, 15, 17, 9 | 14 | yes | 487 | 0.90 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 12, 17, 16, 22, 17 | 17 | yes | 512 | 0.94 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@32000` | 12, 17, 16, 22, 17 | 17 | yes | 512 | 0.94 |
| `aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 17, 20, 18, 21, 18 | 18 | yes | 525 | 0.97 |
| `aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@29340` | 17, 20, 18, 21, 18 | 18 | yes | 525 | 0.97 |

