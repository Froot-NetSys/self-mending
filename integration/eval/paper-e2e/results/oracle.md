Oracle: every counted 1-minute window at the narrowest fixed width that meets T in that window, with the 5% budget spent on the costliest windows (they get the narrowest width). Memory = mean bytes per window, peak = widest window, both x the worst-case CMS of the same T. CMS-MeND: the median-of-5 pick (new-fine).

| cell | oracle mem | oracle peak | CMS-MeND mem | CMS-MeND / oracle |
|---|---|---|---|---|
| src T1 | 0.56x | 0.91x | 0.74x | 1.33 |
| src T2 | 0.53x | 0.89x | 0.82x | 1.54 |
| src T3 | 0.52x | 0.89x | 0.76x | 1.48 |
| src T4 | 0.54x | 0.96x | 0.76x | 1.40 |
| src T5 | 0.53x | 0.89x | 0.82x | 1.54 |
| tw49 T1 | 0.38x | 0.92x | 0.80x | 2.09 |
| tw49 T2 | 0.40x | 0.93x | 0.72x | 1.81 |
| tw49 T3 | 0.40x | 0.93x | 0.70x | 1.73 |
| tw49 T4 | 0.40x | 0.94x | 0.68x | 1.67 |
| tw49 T5 | 0.41x | 0.97x | 0.70x | 1.70 |
| step T1 | 0.22x | 0.99x | 0.44x | 2.04 |
| step T2 | 0.21x | 0.98x | 0.25x | 1.17 |
| step T3 | 0.22x | 0.99x | 0.30x | 1.34 |
| step T4 | 0.22x | 1.00x | 0.25x | 1.14 |
| step T5 | 0.23x | 0.99x | 0.30x | 1.34 |
| ramp T1 | 0.25x | 0.99x | 0.41x | 1.61 |
| ramp T2 | 0.27x | 1.00x | 0.36x | 1.34 |
| ramp T3 | 0.27x | 1.00x | 0.35x | 1.29 |
| ramp T4 | 0.27x | 1.00x | 0.33x | 1.21 |
| ramp T5 | 0.29x | 1.00x | 0.34x | 1.18 |
