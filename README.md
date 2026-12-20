# GridWise TH — Energy-aware computing in Go

**A research-oriented backend engineering project exploring electricity and water demand forecasting in Thailand and how energy-aware software decisions affect database and API workloads.**

Built in Go with PostgreSQL and Docker. The project develops an explainable learning controller, measures its choices against fixed baselines, and records negative as well as positive results. No production facility control or utility-capacity claims.

> **Research status (V5):** An adaptive SQL strategy and connection-pool controller achieved **4.86% lower estimated host CPU energy on average** in a matched local experiment, with **45.43% lower worst-run p95 report latency**. The energy interval includes zero; this is not proven electricity savings. Materialized-view maintenance was not reliably measured, and neither cooling nor water savings were measured.

## Latest experiment — V5

| Policy | CPU energy per 256 reports (mWh) | Worst-run p95 (ms) | Deadline misses |
|---|---:|---:|---:|
| Indexed SQL, 8 connections (baseline) | 12.138 | 402.19 | 0 |
| Tuned indexed SQL, 2 connections | 12.825 | 224.18 | 0 |
| Tuned daily materialized view, 2 connections | 12.856 | 84.37 | 0 |
| Adaptive contextual controller | **11.548** | **219.47** | 0 |

- 6 SQL/pool configurations and 2 workload contexts
- 24 training traces (6,144 reports)
- 40 held-out evaluation traces (10,240 reports, 10 randomized matched blocks)
- Equal request counts and independently checked query results across policies
- Adaptive model selects aggregate/2 connections for short reports and rollup/8 connections for long reports
- Adaptive read-phase energy reduction vs baseline: **4.86%**; exploratory paired bootstrap 95% interval **−39.34% to +31.61%**, 5/10 blocks lower
- Static rollup provides the fastest observed latency, not the lowest energy
- Rollup maintenance: 12 refreshes in 1.345 seconds, insufficient power samples for an energy estimate

[Full captured V5 evaluation summary](results/v5/evaluation-summary.json) · [Refresh summary](results/v5/refresh-summary.json) · [Experiment history and interpretation](docs/EXPERIMENTS.md)

## System design

```mermaid
flowchart TD
    A["Regional public electricity and water data"] --> B["Go ingestion and validation"]
    B --> C["Monthly forecasting and hypothetical planning"]
    C --> D["Local dashboard"]
    E["Deterministic API workload generator"] --> F["Energy-aware policy controller"]
    F --> G["SQL strategy and connection pool"]
    G --> H["PostgreSQL in isolated Docker network"]
    H --> I["Correctness, latency and SQL counters"]
    J["Mac host CPU power estimates"] --> K["Go energy integration and matched statistics"]
    I --> K
    K --> L["Offline calibration and validation reports"]
```

The regional forecast and the local energy lab are independent research components. Regional consumption is not a live signal controlling the Mac, and local CPU power does not measure a real data center's water consumption.

## What the project demonstrates

- **Go backend:** typed data ingestion, HTTP APIs, goroutines, channels, context deadlines, database/sql, PostgreSQL driver, structured JSON output, unit tests.
- **Database engineering:** indexed SQL, materialized views, fixed-size connection pools, pool-wait counters and EXPLAIN ANALYZE diagnostics.
- **Applied learning:** seasonal ridge regression for forecasting; empirical contextual policy selection for workload tuning. No LLM or neural-network inference required.
- **Experimental design:** comparable work, independently checked results, calibration separated from validation, randomized block order, deadline guardrails, paired bootstrap intervals and explicit rejection of missing power samples.
- **Dev tooling:** Docker Compose, bounded isolated workloads, shell automation, GitHub Actions Go checks.

## Repository map

| Path | Purpose |
|---|---|
| [cmd/gridwise](cmd/gridwise) | Forecasting and source normalization CLI |
| [cmd/mwaaggregate](cmd/mwaaggregate) | Regional water aggregation |
| [cmd/gridcapacity](cmd/gridcapacity) | Hypothetical incremental capacity planner |
| [cmd/gridwise-web](cmd/gridwise-web) | Local dashboard with embedded assets |
| [lab/history/v1](lab/history/v1) | First worker-count benchmark |
| [lab/history/v2](lab/history/v2) | Dynamic arrival scheduler |
| [lab](lab) | V3 contextual workload scheduler, including prior commands |
| [lab/v4](lab/v4) | Go API and PostgreSQL query caching |
| [lab/v5](lab/v5) | Energy-aware SQL and connection-pool controller |
| [results](results) | Selected captured experimental outputs |
| [docs](docs) | Data sources, protocol, limitations and user guides |

Historical versions share a local Compose project name; run only one of those lab versions at a time.

## Quick start

Prerequisites: Go 1.25+ and Docker Compose v2. The forecasting example works without Docker or external data.

```bash
go test ./...
go run ./cmd/gridwise demo
go run ./cmd/gridwise forecast
go run ./cmd/gridcapacity -scenario examples/scenario-demo.json
```

The demo data and capacity scenario are synthetic, not measured available Thai capacity. See [forecasting guide](docs/FORECASTING.md), [regional water guide](docs/README-RAW-WATER.md) and [source notes](docs/SOURCES.md). Download any external utility files from their documented publishers after checking usage terms; those raw files are intentionally not distributed.

### Reproduce V5 locally

```bash
cd lab/v5
go mod tidy
go test ./...
docker compose build api
docker compose up -d --wait --no-build db api
docker compose run --rm -T --no-deps bench smoke
docker compose run --rm -T --no-deps bench plans > query-plans.json
```

The lab seeds 6,000 synthetic products and 576,000 sales records. It stays on a private Docker network with bounded CPU/memory settings; no host ports, production credentials or real production data are required. The provided passwords are disposable local-only fixture values.

On supported macOS host hardware with `powermetrics` and Docker running:

```bash
caffeinate -i bash experiment.sh train v5-run-01
caffeinate -i bash experiment.sh eval v5-run-01
caffeinate -i bash refresh-test.sh v5-run-01
```

Training and evaluation take roughly 12 and 18 minutes respectively. Keep the Mac ventilated and awake; don't deliberately overheat the machine. Close unrelated workloads and stop unused lab services. See the [V5 instructions](lab/v5/README-V5.md). Run `docker compose down` from the V5 directory when finished (no volume deletion required).

## Research boundaries and roadmap

The energy measurements are **host CPU-subsystem estimates**, not AC wall electricity, container-specific energy, cooling energy or physical water consumption. No proven production scale energy savings. Results are from a small local experiment using a frozen synthetic database. For the next stage: repeat against stronger fixed baselines, use longer representative traces, evaluate mutable data and refresh costs, then validate with a wall watt-hour meter. The Thailand forecasting work is separate: source units and service boundaries must be verified; historic consumption cannot establish spare utility capacity or regulatory approval.

## Maintainer and license

Maintained as a Go/backend engineering portfolio research project by Ashok Kumar. Development has used AI-assisted coding and review, with local Docker experiments performed on a Mac. [MIT License](LICENSE) applies to this project's source; external data retains its publishers' terms.
