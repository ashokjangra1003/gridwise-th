# GridWise TH

An open-source research prototype for understanding regional electricity and water demand and evaluating resource-conscious data centre planning in Thailand.

**Milestone 1:** Go data ingestion, normalized monthly observations, PostgreSQL persistence, and explainable demand forecasting. This is a decision-support research prototype, not an approved regulatory or operational utility platform. It does not claim to know spare grid or water capacity.

## 1. Run on your Mac

Install Go 1.22 or newer and Docker Desktop if needed. Open Terminal in this folder.

```bash
go version
go test ./...
go vet ./...
go run ./cmd/gridwise demo
go run ./cmd/gridwise forecast
```

The demo generates four years of clearly labelled synthetic monthly electricity and water observations for a fictitious region called `DEMO_METRO`. It is **not Thai utility data**. The forecast compares three algorithms on six walk-forward holdout months: last month, same month last year, and fitted seasonal ridge regression. It displays MAE (mean absolute error), the selected model, next month's forecast, and data provenance.

To forecast the synthetic water series:

```bash
go run ./cmd/gridwise forecast -metric water_consumption
```

## 2. Store data in PostgreSQL

Docker Desktop must be running. This local-development database is not exposed to the host network. The password in Compose is a disposable local-development value; never reuse it in production.

```bash
docker compose up -d --wait
bash scripts/load.sh data/normalized/demo.csv
docker compose exec -T db psql -U gridwise -d gridwise -c "SELECT dataset, region, metric, provenance, COUNT(*) FROM observations GROUP BY 1,2,3,4 ORDER BY 3;"
```

Export observations back to a canonical CSV:

```bash
bash scripts/export.sh > data/normalized/export.csv
go run ./cmd/gridwise forecast -file data/normalized/export.csv
```

Repeated loads upsert the same dataset/region/metric/month keys. Use a distinct dataset ID for each independent official series and for revisions you want to preserve. Do not reuse a synthetic dataset ID for official data. To stop PostgreSQL while retaining loaded data: `docker compose down`.

## 3. Bring in real official data

See [docs/SOURCES.md](docs/SOURCES.md) for official data catalogs, availability, limitations, and data-access strategy.

Start by downloading the monthly national electricity-by-sector CSV from the government portal. Save it as `data/raw/eppo-national.csv`. Confirm the headers, units, geographic scope, and the residential sector name before importing:

```bash
head -n 3 data/raw/eppo-national.csv

go run ./cmd/gridwise import \
  -file data/raw/eppo-national.csv \
  -out data/normalized/eppo-national-residential.csv \
  -dataset eppo_national_residential \
  -region Thailand \
  -metric electricity_consumption \
  -source-url https://data.go.th/en/dataset/dataset_11_371 \
  -year-col Year -month-col Month \
  -value-col Quantity -unit-col UNIT \
  -filter-col Sector -filter-value RESIDENTIAL

bash scripts/load.sh data/normalized/eppo-national-residential.csv
go run ./cmd/gridwise forecast \
  -file data/normalized/eppo-national-residential.csv \
  -dataset eppo_national_residential \
  -region Thailand \
  -metric electricity_consumption
```

The government catalog lists these headers; the raw file was not downloaded in the development environment, so confirm them first. This is a **national residential-demand example**, not total Bangkok demand. For the Bangkok-area study, replace it with an EPPO MEA-area series (Bangkok, Nonthaburi and Samut Prakan), with the correct sector and metadata.

For monthly MWA water data, download the relevant file(s), inspect the header/data dictionary, choose a consistent geographical/customer scope, then use the same import command with `-metric water_consumption`. It accepts `-period-col` for YYYY-MM or YYYY-MM-01, or separate year and month fields. Use `-unit-col` or `-unit m3` only if supported by the source dictionary. Thai Buddhist Era years are converted by subtracting 543; English month names and numeric months are handled. Native Thai month names and non-CSV encodings may need manual preprocessing.

If multiple rows describe separate areas, customer groups, or sectors within the same month, filter or deliberately aggregate disjoint groups before ingestion. The importer refuses duplicate monthly keys instead of silently double-counting totals or mixing sectors. Missing/non-numeric values and unsupported units are also rejected. Keep source files, exact download dates and licenses separately; CSV imports are labelled `reported`, not independently verified measurements.

## 4. Historical weather

Use Open-Meteo's archive for a representative Bangkok point. It supplies gridded/reanalysis weather estimates, not facility sensor readings. No API key is embedded. Check the service's current terms before non-personal/commercial use.

```bash
go run ./cmd/gridwise weather \
  -region Bangkok \
  -start 2024-01-01 -end 2024-12-31 \
  -out data/normalized/bangkok-weather-2024.csv

bash scripts/load.sh data/normalized/bangkok-weather-2024.csv
```

The collector calculates monthly mean daily temperature and total precipitation, requires complete calendar months, and stores the weather provenance as `modelled`. Each request supports up to 24 months. This first forecast does not yet train on weather features: weather collection is groundwork for the next iteration, when matching time and geography will be validated.

## 5. Architecture

```text
Official aggregated CSVs        Historical weather API
             |                           |
             +------ Go ingestion -------+
                        |
              Verified schema / units
                        |
           Canonical CSV -> PostgreSQL
                        |
            Go forecasting baseline
                        |
            Capacity scenario research (next)
```

Canonical CSV: `period,region,metric,value,unit,provenance,dataset,source_url`.

| Metric | Canonical unit |
|---|---|
| electricity_consumption | MWh/month |
| water_consumption | m3/month |
| temperature_mean | C |
| rainfall_total | mm/month |

Monthly energy consumption in MWh must not be confused with instantaneous power in MW. Water billed/consumed is not the same as treatment capacity or available supply. Do not calculate real capacity headroom by subtracting these incomparable quantities.

## 6. Roadmap

- [x] Define normalized data model, import validation and storage.
- [x] Add simulated data, seasonal forecast comparisons, unit tests and CI workflow.
- [x] Implement weather collection.
- [ ] Download and validate official CSV/API responses; align region/sector definitions and units.
- [ ] Add versioned data provenance, quality reports and weather-assisted forecasting.
- [ ] Build a transparent hypothetical aggregate capacity scenario design, with explicit authorized or synthetic budgets and uncertainty. No live operational controls.
- [ ] Evaluate against independent historical data and document errors. Real deployment requires authorized data access and expert review.

The included forecast is intentionally small, interpretable statistical learning, not an LLM or a validated real-world AI model. Its holdout is used for model selection; later evaluation should use a separate unseen test interval and rolling validation.

## 7. GitHub

After the Mac checks pass:

```bash
git init -b main
git add .
git commit -m "Initialize GridWise TH data ingestion and forecasting"
```

Create an empty repository named `gridwise-th` on your GitHub account. Copy its HTTPS or SSH clone URL, then use it here:

```bash
git remote add origin <YOUR_REPOSITORY_URL>
git push -u origin main
```

The CI workflow runs tests, vet, and a synthetic forecast when pushed. No external dataset downloads or credentials are used in CI.

**Verification status:** the source and tests are included, and shell scripts were syntax-checked in the authoring workspace. That workspace did not have the Go toolchain or Docker, so Go tests, PostgreSQL integration, and live weather requests still need to run on a real Go/Docker environment before this is considered working.
