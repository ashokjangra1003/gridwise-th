# GridWise TH – Dynamic workload scheduler (v2 experimental update)

This update extends the existing GridWise virtual lab. It does not change Docker
CPU or memory limits, expose ports, access the Docker socket, or touch the original
GridWise PostgreSQL or dashboard. It replaces the v1 lab main.go and lab_test.go
with compatible versions retaining the 720-job bound; three new Go files implement
batching, calibration, learning, evaluation and tests. No new Go dependencies.

## Why this experiment

Our first Mac experiment showed lower average CPU power does NOT imply lower
total CPU energy. A three-worker batch finished faster and used less estimated
energy than one/two workers in training, so merely reducing concurrency is not
a meaningful objective.

Now jobs arrive in timed waves. The adaptive policy observes the current wave's
class (light/compute-intensive) and remaining deadline slack. It chooses worker
concurrency and HTTP batch size. It performs actual work, not just a simulation
of energy. The fixed baseline and adaptive scheduler execute identical job IDs,
round counts, arrival offsets and deadlines, and compare output checksums.

- Single-job fixed baseline: three active workers, one request per job.
- Static batched baseline: three workers, batches of up to eight jobs.
- Adaptive model: learns which plan (3x1, 3x8, 2x8 or 1x8) minimizes estimated
  host CPU energy on calibration traces while missing no deadlines.
- The decision is reapplied at each arrival wave taking remaining slack into
  account. A latency fallback favors the fastest eligible measured plan.
- Wave batches are dispatched sequentially (a prior wave can delay later
  arrivals); queue time and per-job completion-at-response latency are counted.
- Every arm stays within the same fixed observation horizon (or until backlog
  completes), including idle time. Both baselines can benefit from idle gaps.
- The training data is two repetitions per plan per class. This is a simple
  empirical supervised lookup model, not a neural network or continually
  retrained online. A 2% margin avoids switching on tiny training differences,
  but is not a statistical significance test.
- Test on a separate mixed trace (720 jobs) twice per arm, reversing order
  the second time. Do not use the evaluation measurements to train the model.

## 1. Install and rebuild

From your existing GridWise project root, back up the two replaced Go files.
Unzip the update from Downloads into the project root.

```sh
cd ~/Downloads/gridwise-th
cp lab/main.go lab/main.go.v1-backup
cp lab/lab_test.go lab/lab_test.go.v1-backup
unzip -o ~/Downloads/gridwise-dynamic-scheduler.zip -d .
cd lab
go test ./...
docker compose build lab
docker compose up -d --wait --no-build --force-recreate worker-a worker-b worker-c
docker compose ps
```

Go compiler and Docker engine were unavailable in the authoring workspace.
The source was statically reviewed and the ZIP layout checked; the above Go
tests and container integration are first run on your Mac. Go 1.22+ is required.
The existing v1 benchmark and power commands remain available.

## 2. Calibrate with Mac power telemetry

Close other compute-intensive applications, keep the Mac ventilated, maintain
the same charging and display state. Do not try to overheat it. Use the same
CPU caps that were already installed: each worker 0.75 CPU and controller 0.5.
Calibration is bounded to six minutes, each trace to 45 seconds; foreground
Ctrl-C and `docker compose down` (from lab/) stop the lab.

Terminal A: start a **new** sample log first (bounded to 8 minutes).

```sh
cd ~/Downloads/gridwise-th/lab
sudo powermetrics --samplers cpu_power -i 1000 -n 480 > scheduler-training-power.txt
```

Terminal B: after Terminal A has captured a few samples, run:

```sh
cd ~/Downloads/gridwise-th/lab
docker compose run --rm -T --no-deps lab schedule-calibrate > scheduler-training.json
```

This takes roughly four minutes depending on the Mac. Watch the individual trace
messages on stderr; all JSON is written to the output file. Leave Terminal A
running for at least five more seconds after Terminal B completes, then Ctrl-C
in Terminal A. That avoids losing the final power interval.

Still in Terminal B, train the energy-based model on the recorded samples:

```sh
go run . schedule-learn -training scheduler-training.json -log scheduler-training-power.txt > scheduler-model.json
cat scheduler-model.json
```

Inspect each profile's `preferred` (workers and jobs_per_request), eligibility,
training mean Wh and reason. If the fixed baseline lacks adequate sampling,
the model does not infer savings; it defaults to fixed with an explicit reason.
A deadline fallback can still use an eligible fast configuration. No change
is guaranteed. If the calibration ran too slowly and the timed command failed,
stop and preserve the log so the timeout can be investigated.

## 3. Fresh independent evaluation

Terminal A: new measurement file, not the training file.

```sh
sudo powermetrics --samplers cpu_power -i 1000 -n 240 > scheduler-eval-power.txt
```

Terminal B: run the evaluation. The model is read from stdin by the controller;
no host directory mounts or Docker permissions are needed.

```sh
docker compose run --rm -T --no-deps lab schedule-eval < scheduler-model.json > scheduler-evaluation.json
```

After Terminal B finishes, wait five seconds, stop Terminal A with Ctrl-C, then:

```sh
go run . schedule-report -evaluation scheduler-evaluation.json -log scheduler-eval-power.txt > scheduler-report.json
cat scheduler-report.json
```

All three arms complete 720 jobs in each run, total 1440 per arm across the two
repeats. A policy with missed deadlines or insufficient aligned power samples
(90% coverage, minimum five samples) is NOT credited with savings. No energy
percentage is emitted for an adaptive arm using exactly the same plans as the
comparison arm; differences in identically configured runs are noise.
Negative reduction means more estimated CPU energy. Read the worst observed job
latency, deadline misses, HTTP request counts, and chosen plans along with energy.

If no valid comparison appears, inspect the report and repeat collection instead
of lowering the coverage standard. Do not claim any adaptive advantage if only
the static batching comparison shows an improvement.

## 4. What the data measures

The sensor estimates host CPU-subsystem watts, integrated over matched
observation windows. This includes background and VM overhead, not the full
laptop AC energy or an isolated Docker measurement. Clock/sample rounding and
partially overlapping intervals introduce uncertainty. The two repetitions
are an exploratory experiment, not causality proof or significance testing.
Repeat on independent traces, randomize/alternate order, and use longer or finer
appropriate measurement only if needed. For whole-laptop electricity use an
appropriately resolved external AC meter and keep battery state comparable.
No cooling/water savings are measured.

Use `docker compose down` from lab/ to stop the test containers only. Your
parent GridWise TH stack remains intact.

## Tests supplied

- exact matching outputs across per-job and batched requests
- real reduction in HTTP request count for a batch (not fabricated Wh)
- deadline-aware model choice and insufficient data fallback
- maximum batch-size enforcement
- trace bounds and negative reduction handling
- v1 test suite, with updated 720-job limit
