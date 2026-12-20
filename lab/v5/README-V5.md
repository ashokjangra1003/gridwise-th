# GridWise AI v5 — SQL and connection-pool optimization

Independent local Docker experiment; does not alter V1–V4 or the Bangkok forecasting datasets.

## What the model learns

One lightweight offline empirical model, not six models or an LLM. It learns estimated host CPU energy per identical report trace for each of two known query-window contexts (7 and 31 days) and six candidate configurations:

| SQL strategy | Pool limits (max open and idle connections) |
|---|---|
| Indexed aggregate over original sales rows | 2, 4, 8 |
| Materialized daily category summary | 2, 4, 8 |

The database contains 6,000 synthetic products and 576,000 synthetic sales rows. Results for both queries are verified against an independent deterministic Go oracle. No customer/production data. The fixture is frozen. The rollup requires refresh if source rows change. A real database must not use stale results just to save energy.

Training: 24 traces, two repetitions per context/configuration, randomized order. An eligible candidate completes all reports before their release-relative deadlines and has valid aligned CPU energy measurements in both trials. Use baseline unless training suggests an eligible candidate improves estimated energy by at least 2%. Static tuned variants learn their pool size across both contexts. The model does not predict unknown future requests.

Validation: 40 fresh traces, 10 randomized matched blocks, 256 reports per trace, same eight clients and release schedule for all policies. Four arms: original indexed aggregate pool 8; tuned aggregate; tuned rollup; adaptive. Compare read energy, latency, deadlines, database queries, pool waits, actual configurations, and matched exploratory bootstrap intervals. Identical configurations are repeatability controls, not model savings. Training and held-out timing records do not overlap.

## Start on your Mac

Download the ZIP and extract at the project root (not inside lab or v4).
```sh
unzip -o ~/Downloads/gridwise-ai-v5.zip -d ~/Downloads/gridwise-th
cd ~/Downloads/gridwise-th/lab/v5
go mod tidy
go test ./...
docker compose build api
docker compose up -d --wait --no-build db api
docker compose run --rm -T --no-deps bench smoke
docker compose run --rm -T --no-deps bench plans > query-plans.json
```
Before testing, stop unused earlier GridWise lab services if they're still running. Do not remove volumes. Keep Mac plugged in, lid open and other heavy apps closed. Docker CPU limits bound the experiment; don't deliberately overheat the device. The compose network is private, no ports or production credentials. Do not run more than one benchmark at once.

```sh
caffeinate -i bash experiment.sh train v5-run-01
caffeinate -i bash experiment.sh eval v5-run-01
```
Wait for each command to return to the prompt. Do not suspend the command or put the Mac to sleep. Training takes around 12 minutes, evaluation around 18. Results and raw power samples are saved in v5-run-01. Use a distinct run name if repeating training. Evaluation creates a new subdirectory per run. The Go report requires complete valid matched blocks, and won't label identical policies as energy savings.

Optional, **after** evaluation:
```sh
caffeinate -i bash refresh-test.sh v5-run-01
```
Refresh test measures 12 full refreshes separately on the frozen fixture. A very short refresh may yield insufficient time coverage. Reported refresh energy includes host activity, not whole-system electricity. Initial materialized-view creation is outside the read benchmark. Get usable refresh cost and a relevant refresh rate on mutable test data before concluding a net benefit. Approximate net CPU Wh saved per day = matched per-report CPU Wh reduction × daily reports − average incremental refresh CPU Wh × daily refreshes. Only use representative traffic, measured refresh costs and a consistent accounting boundary, and include initial creation, maintenance, storage and associated overhead when meaningful. Report does not automatically estimate net production savings.

The `plans` command produces PostgreSQL EXPLAIN ANALYZE and BUFFERS for both fixed sample reports. Run it outside energy timing. It uses the same fixed parameterized queries, not arbitrary SQL from the user.

## Limitations

macOS powermetrics measures estimated CPU subsystem power on the **whole Mac**, not container energy, wall electricity, GPU, display, cooling, water or facility PUE. Integration uses overlapping samples and requires ≥90% coverage and at least five samples. Background processes, health checks, connection reset outside timing and time rounding can affect measurements. SQL and pool improvements are hypotheses, not guaranteed energy reductions. The small exploratory experiment and multiple comparisons need independent replication, and stronger baselines before generalizing. A wall watt-hour meter under otherwise matched conditions is needed to measure actual AC energy. Temperature and water savings require separate measurements on appropriate hardware.
