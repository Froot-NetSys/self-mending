Memory vs CMS (oracle), median over-T windows / budget, peak width vs CMS (oracle), width changes of the median repeat. The jump alone: results/controller-compare-fine.md (old-fine vs new-fine).

## DITL

| T | paper controller | hold 1 | no shrink limits | no growth cap, no jump | proportional policy | constant-factor policy |
|---|---|---|---|---|---|---|
| 1% | 0.74x, 2/2, peak 1.1x, 5 changes | 0.78x, 0/2, peak 1.3x, 6 changes | 0.88x, 0/2, peak 1.3x, 7 changes | 0.79x, 2/2, peak 1.3x, 6 changes | 0.89x, 2/2, peak 1.7x, 33 changes | 1.30x, 0/2, peak 1.9x, 16 changes |
| 2% | 0.82x, 0/2, peak 1.2x, 9 changes | 0.72x, 1/2, peak 1.2x, 9 changes | 0.80x, 0/2, peak 1.3x, 7 changes | 0.83x, 1/2, peak 1.2x, 11 changes | 0.79x, 2/2, peak 1.6x, 30 changes | 1.31x, 0/2, peak 2.7x, 35 changes |
| 3% | 0.76x, 1/2, peak 1.2x, 8 changes | 0.66x, 1/2, peak 1.2x, 7 changes | 0.78x, 1/2, peak 1.2x, 8 changes | 0.80x, 2/2, peak 1.2x, 10 changes | 0.85x, 1/2, peak 1.7x, 33 changes | 1.03x, 0/2, peak 1.7x, 44 changes |
| 4% | 0.76x, 1/2, peak 1.2x, 12 changes | 0.67x, 2/2, peak 1.2x, 11 changes | 0.76x, 0/2, peak 1.2x, 7 changes | 0.79x, 1/2, peak 1.2x, 14 changes | 0.88x, 1/2, peak 1.8x, 38 changes | 0.96x, 1/2, peak 2.0x, 26 changes |
| 5% | 0.82x, 0/2, peak 1.3x, 9 changes | 0.63x, 2/2, peak 1.1x, 12 changes | 0.81x, 2/2, peak 1.1x, 11 changes | 0.79x, 2/2, peak 1.3x, 9 changes | 0.84x, 2/2, peak 1.5x, 30 changes | 1.07x, 0/2, peak 2.2x, 26 changes |

## Twitter

| T | paper controller | hold 1 | no shrink limits | no growth cap, no jump | proportional policy | constant-factor policy |
|---|---|---|---|---|---|---|
| 1% | 0.80x, 33/34, peak 1.9x, 176 changes | none (best 36/34) | none (best 55/34) | 0.99x, 27/34, peak 6.8x, 184 changes | none (best 338/34) | none (best 83/34) |
| 2% | 0.72x, 34/34, peak 1.6x, 139 changes | 1.26x, 34/34, peak 3.8x, 756 changes | 1.01x, 28/34, peak 2.2x, 203 changes | 0.81x, 28/34, peak 4.5x, 139 changes | none (best 336/34) | none (best 58/34) |
| 3% | 0.70x, 32/34, peak 1.7x, 110 changes | 1.16x, 34/34, peak 3.4x, 613 changes | 0.81x, 24/34, peak 1.7x, 118 changes | 0.76x, 26/34, peak 3.4x, 103 changes | none (best 336/34) | none (best 47/34) |
| 4% | 0.68x, 33/34, peak 1.5x, 91 changes | 1.15x, 34/34, peak 3.4x, 599 changes | 0.76x, 33/34, peak 1.7x, 117 changes | 0.79x, 32/34, peak 3.4x, 166 changes | none (best 333/34) | 1.57x, 34/34, peak 4.3x, 768 changes |
| 5% | 0.70x, 21/34, peak 1.4x, 83 changes | 1.18x, 34/34, peak 3.4x, 571 changes | 0.69x, 27/34, peak 1.4x, 105 changes | 0.74x, 23/34, peak 2.9x, 102 changes | none (best 330/34) | 1.72x, 34/34, peak 4.8x, 783 changes |

## S1 (step)

| T | paper controller | hold 1 | no shrink limits | no growth cap, no jump | proportional policy | constant-factor policy |
|---|---|---|---|---|---|---|
| 1% | 0.44x, 5/5, peak 1.7x, 15 changes | 0.52x, 4/5, peak 2.4x, 82 changes | none (best 9/5) | 0.36x, 5/5, peak 1.7x, 14 changes | none (best 47/5) | none (best 6/5) |
| 2% | 0.25x, 3/5, peak 0.9x, 9 changes | 0.25x, 4/5, peak 0.9x, 10 changes | 0.50x, 5/5, peak 1.9x, 24 changes | 0.30x, 5/5, peak 1.6x, 15 changes | none (best 38/5) | 0.34x, 5/5, peak 1.4x, 93 changes |
| 3% | 0.30x, 5/5, peak 1.1x, 13 changes | 0.30x, 3/5, peak 1.1x, 11 changes | 0.50x, 5/5, peak 1.7x, 18 changes | 0.34x, 3/5, peak 1.7x, 12 changes | none (best 37/5) | 0.47x, 5/5, peak 1.9x, 93 changes |
| 4% | 0.25x, 3/5, peak 0.9x, 8 changes | 0.25x, 5/5, peak 0.9x, 13 changes | 0.55x, 3/5, peak 1.8x, 25 changes | 0.34x, 3/5, peak 1.4x, 13 changes | none (best 37/5) | 0.43x, 5/5, peak 2.3x, 91 changes |
| 5% | 0.30x, 4/5, peak 1.0x, 10 changes | 0.26x, 4/5, peak 1.0x, 10 changes | 0.42x, 5/5, peak 1.4x, 12 changes | 0.32x, 2/5, peak 1.2x, 11 changes | none (best 36/5) | 0.53x, 5/5, peak 2.8x, 91 changes |

## S2 (ramp)

| T | paper controller | hold 1 | no shrink limits | no growth cap, no jump | proportional policy | constant-factor policy |
|---|---|---|---|---|---|---|
| 1% | 0.41x, 5/5, peak 1.6x, 34 changes | 0.47x, 4/5, peak 1.8x, 45 changes | 0.41x, 5/5, peak 1.6x, 33 changes | 0.39x, 4/5, peak 1.6x, 29 changes | none (best 33/5) | 0.76x, 5/5, peak 4.5x, 103 changes |
| 2% | 0.36x, 2/5, peak 1.2x, 28 changes | 0.36x, 2/5, peak 1.2x, 37 changes | 0.36x, 2/5, peak 1.2x, 30 changes | 0.36x, 2/5, peak 1.2x, 30 changes | none (best 24/5) | 0.71x, 5/5, peak 3.6x, 108 changes |
| 3% | 0.35x, 1/5, peak 1.4x, 28 changes | 0.35x, 1/5, peak 1.4x, 28 changes | 0.35x, 1/5, peak 1.4x, 27 changes | 0.35x, 1/5, peak 1.4x, 27 changes | none (best 14/5) | 0.60x, 5/5, peak 2.4x, 105 changes |
| 4% | 0.33x, 2/5, peak 1.2x, 26 changes | 0.33x, 3/5, peak 1.2x, 26 changes | 0.33x, 2/5, peak 1.2x, 26 changes | 0.33x, 2/5, peak 1.2x, 26 changes | none (best 13/5) | 0.62x, 4/5, peak 2.9x, 90 changes |
| 5% | 0.34x, 4/5, peak 1.2x, 22 changes | 0.36x, 2/5, peak 1.2x, 27 changes | 0.36x, 2/5, peak 1.2x, 26 changes | 0.36x, 2/5, peak 1.2x, 28 changes | none (best 11/5) | 0.72x, 1/5, peak 3.6x, 85 changes |
