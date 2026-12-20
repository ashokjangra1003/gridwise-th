# GridWise AI v3 — Context-aware energy optimization and matched evaluation

This is a compatible update to the existing v2 virtual lab. It replaces only
`lab/main.go` (adds v3 commands); new Go files implement calibration, policy
selection, validation and statistics. It preserves v1/v2 commands, Docker's
CPU/memory caps, power parsing, batch endpoint, dashboard, and existing data.
The Go compiler and Docker engine were unavailable in the authoring workspace.
The archive and script were checked, but compile/runtime tests must run on
your Mac.

## Why v3

V2 observed an 18.52% lower estimated CPU energy in its "adaptive" runs, but
the adaptive and static batched policies were identical and variation was
substantial. This does not establish AI savings. V3 measures a stronger
control group, randomized blocks, and repeatability.

## Install at the parent project root (not lab/)

```bash
cd ~/Downloads/gridwise-th
cp lab/main.go lab/main.go.v2-backup
unzip -o ~/Downloads/gridwise-ai-v3.zip -d ~/Downloads/gridwise-th
cd lab
go test ./...
docker compose build lab
docker compose up -d --wait --no-build --force-recreate worker-a worker-b worker-c
```

## Train and test, one terminal

```bash
bash v3-experiment.sh train v3-run-01
```

Keep the laptop ventilated; don't change Docker limits. Close unnecessary
heavy apps and maintain charging/display conditions. The script requests
your Mac password for read-only powermetrics; it never sends it to Docker.
It starts a bounded 510-sample power capture, waits 6 seconds, runs 24
calibration traces and waits for capture to end naturally, preserving raw
data in a new directory. Expected elapsed time ~8.5 minutes, including
idle measurement after the workload. No need to press Ctrl+C or Ctrl+Z.
If hardware behaves unexpectedly, stop the experiment and run
`docker compose down` from lab/; the original database is separate.

Results: `v3-run-01/training.json`, `power.txt`, `model.json`.
The directory is never overwritten. Use another run name for fresh training.

```bash
bash v3-experiment.sh eval v3-run-01
```

The evaluation stage opens a separate new result directory, measures 30
fresh traces (three arms × ten matched blocks), waits for the bounded 750
samples to end and produces a compact summary plus detailed JSON. Expected
elapsed time ~12.5 minutes. Copy the summary printed at the end. The full
report and raw data stay in the unique evaluation subdirectory.

## Workload and policy

Calibrate four allowed plans (3x1, 3x8, 2x8, 1x8; workers × jobs per HTTP
request) for three synthetic classes: light, latency-sensitive interactive,
and compute-heavy. Two independent samples per candidate/class. Work and
release times are identical across comparison arms; no deliberately wasteful
baseline. Power estimates use matched observation windows including idle time.
Training uses measured CPU Wh and worst release-to-response latency.
Choose the lowest estimated feasible plan with at least a 2% observed training
improvement over the fixed baseline (not a significance threshold).
At each wave, recheck the measured latency against current remaining slack
and fall back if needed. This is a context-aware empirical predictor, not a
neural network or a forecast of unseen future arrivals. Wave class is known
from the job descriptor; no access to future power or evaluation data.

Strongest static competitor: select a single plan with the minimum sum of
training CPU Wh over all three equally weighted calibration traces, subject
to adequate samples and no missed deadlines for every trace. Compare:
1. Fixed three workers, one job/request.
2. Strongest static plan from the calibration set.
3. Context-aware adaptive model, fixed before evaluation.

Each of 10 held-out blocks has 720 jobs and an identical 18-second observation
horizon across the three arms (or longer if a backlog overruns). Five mixed
trace shapes, each played twice, shift heavy and interactive arrivals.
Job IDs, exact hash work, arrival offsets, and deadlines match across each
block; output checksums must match. Randomized arm order uses a fixed,
predeclared seed for reproducibility. The controller does not change fans,
CPU frequency, Docker daemon settings, or other containers. The previous
0.75 CPU caps per worker remain unchanged, and each trace has a 45-second limit.
Calibration and evaluation have respectively 8-minute and 12-minute process
limits. The measurement capture duration is slightly longer than these limits.

## What qualifies as evidence?

For each contrast, report the paired percentage reduction:
100 × (1 - sum(alternative Wh) / sum(baseline Wh)).
Resample **entire paired blocks** 10,000 times for an exploratory 95%
percentile bootstrap interval. This is not a formal significance guarantee
with only ten observations, nor a claim of production savings.

- Require all 10 matched blocks to have valid power intervals and zero
  deadline misses for both arms. No dropping inconvenient observations.
- Positive observed percentage means lower estimated energy; negative means
  higher estimated energy. If the interval includes zero, the result is
  uncertain. Identical wave plans are measurement variability even if the
  interval excludes zero. Compare adaptive against the strongest static plan.
- The estimated Wh comes from **host CPU subsystem telemetry**, not total
  Mac wall electricity or exact per-container power. No water or cooling
  savings are measured. For whole-machine wall energy, use an appropriate
  physical meter, longer matched workloads and comparable battery state.
- Treat results as exploratory, replicate on new traces and hosts before
  extrapolating. The model may choose the same policy or consume more power.

The compact summary retains per-arm metrics and confidence intervals. The
full report retains measurements and actual wave decisions for all blocks.

## Validate independently

```bash
go test ./...
```

Tests cover trace bounds, static-policy feasibility, paired reduction and
bootstrap, rejecting incomplete block evidence, and preventing identical
policy comparisons from being credited as an adaptive benefit.
