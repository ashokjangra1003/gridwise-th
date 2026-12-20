# GridWise TH – Virtual data center lab (v0.1)

A separate experimental Docker Compose project, written in Go. It does not
modify the existing GridWise dashboard, database, normalized data, or compose file.
Run only your own isolated lab. No published ports, Docker socket, host mounts,
credentials, or infrastructure connections.

## What it tests

Three worker containers execute exactly the same deterministic, synthetic
SHA-256 integrity-check jobs. The controller compares a fixed three-worker
baseline with one-, two-, and three-worker plans. Every result is checked
against the same aggregate checksum; workload size and work per job are fixed.

A small empirical ML model learns mean wall time and worker-process CPU time
per worker count from training trials. It minimizes the latter under a maximum
latency factor relative to baseline (default 1.25), and requires a minimum 2%
training improvement. It can choose the unchanged baseline. A separate set of
held-out trials alternates configuration order and compares the same work.
This is a discrete supervised lookup model, not an LLM or neural network.
The online controller chooses the number of active job consumers in this lab;
it does not change machine clocks, fan settings, Docker daemon config or other apps.

The default job bounds are intentional: each worker is limited to 0.75 CPU,
controller 0.5 CPU, 128 MiB memory per container, job count <= 240, hash rounds
<= 60000, per trial <= 45 seconds, benchmark <= five minutes, with cooldowns.
The worker containers stay idle when not selected. They are not independent
physical servers or independent power meters. Keep your Mac ventilated; stop
the test if it becomes uncomfortably hot, throttles, or behaves unexpectedly.
Do not target overheating. Ctrl-C stops the foreground experiment; run
`docker compose down` in this directory to stop all lab containers.

## 1. Set up and run the baseline/learning benchmark

Unzip at the root of your existing project (the archive contains only lab/).

```sh
cd ~/Downloads/gridwise-th/lab
go test ./...
docker compose config --quiet
docker compose build lab
docker compose up -d --wait --no-build worker-a worker-b worker-c
docker compose ps
docker compose run --rm -T --no-deps lab benchmark > benchmark.json
cat benchmark.json
```

It performs 2 training trials for each worker count, then 2 independent
baseline/selected pairs. Progress goes to stderr, JSON to stdout. If your Mac is
slow and reaches the time limit, lower the job count e.g. add `-jobs 60` after
`benchmark`. Keep it equal across all compared conditions. No data is faked.

The summary contains worker CPU seconds, wall seconds, checksum, chosen count,
and held-out latency constraint. A positive CPU-time percentage is NOT a power
or electricity measurement. Negative numbers mean the selected case used more.
If baseline and selected worker counts match, the observed differences are
repeatability/noise, not a demonstrated improvement.

View the containers' resource usage separately:

```sh
docker stats --no-stream $(docker compose ps -q worker-a worker-b worker-c)
```

## 2. Estimate host CPU energy using macOS power samples (optional)

The Mac host's power telemetry is not automatically available to Docker's Linux
VM. Use macOS's read-only powermetrics tool outside Docker. Check its local
manual/help and sampler support first. Start with a single sample:

```sh
sudo powermetrics --samplers cpu_power -i 1000 -n 1
```

If the output includes numeric `CPU Power: ... mW` and time headers, the
optional parser supports this text format. If your machine uses a different
format, send a small sanitized example; we do not invent missing power values.

For an energy-instrumented benchmark, leave the worker containers running and
open **two separate terminals** in the lab directory.

Terminal A (start first; bounded to 360 seconds, stop earlier with Ctrl-C):

```sh
cd ~/Downloads/gridwise-th/lab
sudo powermetrics --samplers cpu_power -i 1000 -n 360 > powermetrics.txt
```

Terminal B (after sampling has started):

```sh
cd ~/Downloads/gridwise-th/lab
docker compose run --rm -T --no-deps lab benchmark -jobs 120 > benchmark-power.json
```

After the benchmark finishes, stop **Terminal A** with Ctrl-C if still running.
Then in Terminal B:

```sh
go run . power -log powermetrics.txt -benchmark benchmark-power.json > power-report.json
cat power-report.json
```

The parser aligns timestamped CPU-subsystem power estimates with the exact
UTC trial intervals and integrates power * elapsed time into Wh. A phase must
have at least 5 seconds, 5 overlapping samples, and 90% time coverage before
an estimated full-trial value is shown. Boundary samples and uncovered intervals
are approximate. Insufficient data deliberately yields **no savings estimate**.
If trials were too short, retry the same workflow with `-jobs 240` (within lab
bounds). If trials time out, reduce jobs or skip the power estimate. Do not
increase CPU caps to force temperature or saturation.

The report may also learn **learned_power_workers** from the sampled *training*
runs (two valid samples per candidate, energy and latency constraint).
This recommendation may differ from the earlier worker-CPU-time model. The
energy-based recommendation must be evaluated again on new runs, not on the
data that selected it.

For a fresh paired test, start a new capture in Terminal A:

```sh
sudo powermetrics --samplers cpu_power -i 1000 -n 360 > powermetrics-pair.txt
```

Then, in Terminal B, keeping the same job count and rounds as training and
substituting the learned power worker count below, run:

```sh
docker compose run --rm -T --no-deps lab run -jobs 120 -workers 3 > baseline.json
sleep 5
docker compose run --rm -T --no-deps lab run -jobs 120 -workers 2 > selected.json
```

Here 2 is an example, **not** a predicted winner. Stop the capture and run:

```sh
go run . power -log powermetrics-pair.txt -baseline baseline.json -selected selected.json
```

Repeat at least several pairs, alternating order, under comparable idle
background conditions. These are host-wide **CPU subsystem power estimates**,
not total laptop AC electrical consumption or Docker-only energy. Hardware
power measurements reported by powermetrics may be inaccurate; do not
compare different Mac models or claim precision from a small difference.
Keep the same charger/battery state, display settings, ambient conditions and
background workloads. Actual whole-machine energy from the wall would need
a suitable energy meter with adequate resolution over sufficiently long
matched workloads. No physical water usage or cooling savings are measured.

## 3. Clean up

```sh
docker compose down
```

Run this from lab/, not the parent project. The existing GridWise TH PostgreSQL
container is untouched.

## Tests included

- identical outputs across one and three worker configurations
- constrained learning, including no-change fallback
- job bounds and cancellation
- synthetic power-sample alignment / Wh calculation and insufficient coverage
- negative reduction and independent latency evaluation
- energy model data sufficiency and latency constraint

The source has no external Go dependencies. Go 1.22+ on Mac/Linux is expected;
the Docker builder uses the official golang:1.25-alpine base image. Docker
Desktop is required for the integration run. In the authoring environment,
Compose YAML and file structure were checked; a Go compiler and Docker daemon
were unavailable, so the tests and image build must be run on your Mac.
