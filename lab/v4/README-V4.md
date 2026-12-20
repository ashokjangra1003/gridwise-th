# GridWise AI v4 – Real PostgreSQL/API energy experiment

V3 did not show an energy improvement. V4 changes the workload, not the
measurement standard: genuine indexed SQL queries and HTTP product-summary
requests replace synthetic hashing. Records are deterministic synthetic data,
not real customers, orders, or Thailand utility data.

## Architecture and safety

Separate Docker Compose project `gridwise-v4` under lab/v4. PostgreSQL 16
holds 6,000 products and 576,000 synthetic sales rows. The Go API uses a
SELECT-only database role and a parameterized indexed aggregate query for
each product summary. The fixed direct baseline is a reasonable single
query, not a deliberately inefficient N+1 baseline. The alternative is a
bounded 256-entry LRU cache. The cache is reset before every trial and is
correct for this immutable fixture; no stale inventory or prices are being
served. Production data would require a documented consistency and
invalidation strategy, which this lab does not implement.

The API, benchmark generator and database run on an isolated internal
network without published ports. No Docker socket, host credentials,
production connections, or changes to earlier GridWise projects.
Resource caps: DB 1 CPU/512 MB, API 0.75 CPU/128 MB, generator 0.5 CPU/128 MB.
Only the existing macOS read-only powermetrics utility is privileged.
Keep the Mac ventilated, lid open and plugged in with comparable battery state;
avoid other heavy applications. Stop the lab if abnormal behavior occurs.

## Install

Extract at the **parent project root**, not from lab/v4:
```sh
cd ~/Downloads/gridwise-th
unzip -o ~/Downloads/gridwise-ai-v4.zip -d ~/Downloads/gridwise-th
cd lab/v4
go mod tidy
go test ./...
docker compose config --quiet
docker compose build api
docker compose up -d --wait --no-build db api
docker compose ps
```

The first setup downloads the pinned pgx Go database driver and official
Go/PostgreSQL images if not cached. The Docker build also runs the Go test
suite. SQL seed creation may take a little time. The previous virtual-lab
containers may be stopped separately for a quieter measurement, but do not
stop unrelated Docker services. This v4 project creates its own database
volume and does not use the existing GridWise TH database.

## Smoke test (required)

```sh
docker compose run --rm -T --no-deps bench smoke
```

Expected: three actual API requests for the same product, two real database
summary queries and one cache hit. The direct and cached response each match
a Go oracle independently calculated from the SQL fixture. This is a correctness
test, not evidence of energy savings.

## Training: one terminal, bounded automatic power recording

```sh
caffeinate -i bash experiment.sh train v4-run-01
```

Four waves of 800 HTTP requests each, at 0, 5, 10, 15 seconds: 3,200 requests
per trace, each deadline five seconds after wave release, 20-second matched
observation horizon. Exactly eight concurrent clients for every policy.
Repeat-heavy/hot waves request 32 distinct products over and over; cold
waves use unique product IDs. Calibrate direct and cache twice on each
profile (eight traces). A frozen, known-in-advance empirical model predicts
which policy will use less CPU Wh per workload descriptor using the measured
training averages. It chooses caching only if it meets deadlines and improves
measured training energy by at least 2%; otherwise it keeps direct queries.
This is a small contextual lookup learner, not a neural network or a forecast
of unseen traffic. Training is bounded to four minutes; power sampling to
260 seconds. The script waits for recording to stop automatically, about
4–5 minutes overall. Do not interrupt Terminal or close the lid.

Results in v4-run-01 (training.json, power.txt, model.json). A fresh training
name prevents overwriting prior experiments.

## Independent evaluation

```sh
caffeinate -i bash experiment.sh eval v4-run-01
```

30 traces: direct, static cache, adaptive across 10 randomized matched blocks.
Five different mixed-arrival shapes, each twice, all variants do identical
work within each block. 96,000 actual HTTP responses, 32,000 per arm. Every
response is checked against independent expected output; aggregate checksums
must match. Each trace starts with an empty API LRU cache, but the database
buffer cache is not flushed artificially. Deadlines and release-to-response
latency include queuing. 45-second per-trace time limit; abnormal wall-clock
jumps are rejected. This script runs about 14 minutes including the bounded
820-second recording. No second terminal needed. The script prints the
compact report and preserves complete raw data in a unique evaluation folder.

## Interpret correctly

The measured reduction in SQL summary queries, cache hits and latency is
actual API instrumentation. Estimated CPU Wh is the Mac host subsystem,
including Docker and background activity, not whole-device wall electricity
or isolated database energy. The report requires 10 complete, matching,
deadline-feasible pairs before emitting a percentage, compares against
both fixed policies, and uses a paired bootstrap exploratory 95% interval.
Uncertainty including zero is not proof of improvement. Identical policies
show measurement noise. Keep the direct baseline unless a fresh comparison
supports another policy. The report's recommendation is only a replication
candidate, not a deployment authorization. A physical AC energy meter is
needed for whole-machine wall electricity; water/cooling savings are not
measured. Results can be negative.

The Go compiler and Docker engine were unavailable in the authoring
workspace; files/Compose YAML/shell syntax and archive integrity were
checked, but compile, DB startup and workload tests must run on your Mac.

## Cleanup (optional)

```sh
cd ~/Downloads/gridwise-th/lab/v4
docker compose down
```

Do not add `-v` unless you intend to delete the synthetic V4 database volume.
