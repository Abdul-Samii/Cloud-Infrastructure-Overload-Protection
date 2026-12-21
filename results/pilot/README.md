# One-seed pilot

A is FIFO, B is the tuned cap, C is Rattle and D adds echo IPC to B. The tables show on-time completions per second. Relative changes are fractions. Empty CSV fields indicate unavailable metrics.

Missing cells including pilots: 0.
Seed 101 only. These observations cannot establish statistical significance. The remaining 864 measured cells (seeds 102–110) were deferred. Differences are absolute, relative effects use the control as denominator. No confidence intervals are available.


## Waiting work

Scenario | A | B | C | D | C minus strongest native (requests/s) | D minus B
---|---:|---:|---:|---:|---:|---:
load50 | 60 | 60 | 60 | 60 | A → 0 | 0
load80 | 97 | 97 | 97 | 97 | A → 0 | 0
load95 | 115 | 114.9 | 115 | 114.9 | A → 0 | 0
load125 | 89.68 | 131 | 138.9 | 130.8 | B → 7.933 | -0.2
load200 | 120.1 | 131.3 | 175.1 | 130.9 | B → 43.82 | -0.3667
burst | 80.35 | 83.6 | 98.48 | 83.53 | B → 14.88 | -0.06667
slowdown | 80.85 | 77.02 | 80.83 | 77.03 | A → -0.01667 | 0.01667
mixed | 151 | 151 | 151 | 151 | A → 0 | 0
deadline100 | 74.6 | 74.6 | 74.6 | 74.6 | A → 0 | 0
deadline500 | 89.5 | 130.6 | 138.9 | 130.6 | B → 8.317 | -0.01667
half | 89.62 | 131.1 | 89.57 | 130.8 | B → -41.55 | -0.2667
double | 89.68 | 131.1 | 129.1 | 130.8 | B → -2.017 | -0.2167

- load50 against A · success_us.p95 relative 0.001959 (met).
- load50 against A · success delta 0 (met).
- load50 against A · cpu relative 0.3264 (missed).
- load125 against B · goodput change 0.06058 (missed), waste change N/A (undefined).
- load200 against B · goodput change 0.3337 (met), waste change N/A (undefined).
- load200 · expensive success fell by 9.16 points against B.
- Burst A · 0/1 censored, observed mean recovery 3 s.
- Burst B · 0/1 censored, observed mean recovery 3 s.
- Burst C · 0/1 censored, observed mean recovery 3 s.
- Burst D · 0/1 censored, observed mean recovery 3 s.
- burst · expensive success fell by 6.07 points against B.
- half · expensive success fell by 66.99 points against B.
- double · expensive success fell by 15.31 points against B.

![wait-burst](wait-burst.svg)

![wait-class_success.cheap](wait-class_success.cheap.svg)

![wait-class_success.expensive](wait-class_success.expensive.svg)

![wait-goodput](wait-goodput.svg)

![wait-success_us.p99](wait-success_us.p99.svg)

![wait-wait_error_us.p95](wait-wait_error_us.p95.svg)

![wait-waste](wait-waste.svg)


## CPU work

Scenario | A | B | C | D | C minus strongest native (requests/s) | D minus B
---|---:|---:|---:|---:|---:|---:
load50 | 13 | 13 | 13 | 13 | A → 0 | 0
load80 | 21 | 21 | 21 | 21 | A → 0 | 0
load95 | 24.9 | 24.87 | 24.92 | 24.9 | A → 0.01667 | 0.03333
load125 | 27.33 | 27.02 | 28.48 | 27.87 | A → 1.15 | 0.85
load200 | 23.65 | 24.22 | 30.1 | 25.28 | B → 5.883 | 1.067
burst | 16.02 | 16.25 | 17.88 | 16.57 | B → 1.633 | 0.3167
slowdown | 17.52 | 17.5 | 17.5 | 17.52 | A → -0.01667 | 0.01667
mixed | 32 | 32 | 32 | 32 | A → 0 | 0
deadline100 | 15.7 | 15.7 | 15.7 | 15.7 | A → 0 | 0
deadline500 | 28.7 | 28.37 | 30.9 | 30.15 | A → 2.2 | 1.783
half | 27.38 | 27.08 | 27.88 | 28.05 | A → 0.5 | 0.9667
double | 27.05 | 27.05 | 15.7 | 27.9 | A → -11.35 | 0.85

- load50 against A · success_us.p95 relative 0.001955 (met).
- load50 against A · success delta 0 (met).
- load50 against A · cpu relative 0.001537 (met).
- load125 against A · goodput change 0.04207 (missed), waste change -0.3385 (met).
- load200 against B · goodput change 0.2429 (met), waste change -0.2636 (met).
- Burst A · 0/1 censored, observed mean recovery 8 s.
- Burst B · 0/1 censored, observed mean recovery 8 s.
- Burst C · 0/1 censored, observed mean recovery 8 s.
- Burst D · 0/1 censored, observed mean recovery 8 s.
- double · expensive success fell by 69.73 points against A.
- double · expensive success fell by 69.63 points against B.

![cpu-burst](cpu-burst.svg)

![cpu-class_success.cheap](cpu-class_success.cheap.svg)

![cpu-class_success.expensive](cpu-class_success.expensive.svg)

![cpu-goodput](cpu-goodput.svg)

![cpu-success_us.p99](cpu-success_us.p99.svg)

![cpu-wait_error_us.p95](cpu-wait_error_us.p95.svg)

![cpu-waste](cpu-waste.svg)


## Counterexample
The largest observed single-pair loss was wait half, seed 101. C completed 41.550 fewer on-time requests/s than B. This extreme is descriptive only.
