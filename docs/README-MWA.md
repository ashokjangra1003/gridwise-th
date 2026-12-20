# GridWise TH: MWA water aggregation

Copy the `cmd/mwaaggregate` folder into your existing GridWise TH repository. Run from that repository root.

The source files are public MWA billed-water observations. The 2022 and 2023 files use older field names; 2024 and 2025 use newer field names. This command handles both, converts Buddhist Era dates, normalizes numeric geographic codes, verifies nonnegative integers and rejects duplicates across files.

The selected series includes only records with a known province in the three-province study area (Bangkok, Nonthaburi, Samut Prakan) and nonblank district/subdistrict codes, and all eight customer categories. It is a conservative complete-geography subset of reported consumption, not total MWA consumption or utility capacity. In 2024–2025, some source rows carry incomplete geography; the audit counts exclusions. Records outside the three provinces and rows with missing province codes are excluded rather than guessing geography. Different utility service boundaries are not assumed identical.

Run the audit first:

    go test ./cmd/mwaaggregate
    go run ./cmd/mwaaggregate data/raw/water/*.csv

Expected: 104391 raw rows, 48 months, 102949 included rows, 528 other-province rows, 216 unknown-province rows and 698 missing-lower-geography rows.

The supplied raw CSV header does not specify the measurement unit. Get and read the original data dictionary:
https://opendata.mwa.co.th/dataset/ab24a2a3-413d-4e7c-8aa5-d519b535cdfb/resource/5519bdc1-dbcb-4467-b598-75c195c556a6/download/document__cons_by_district_v.3.pdf

If and only if the dictionary confirms the source consumption is in cubic metres, run:

    go run ./cmd/mwaaggregate -confirmed-unit m3 data/raw/water/*.csv
    bash scripts/load.sh data/normalized/mwa-water-monthly.csv
    go run ./cmd/gridwise forecast -file data/normalized/mwa-water-monthly.csv -dataset mwa_three_provinces_complete_geo_monthly -region "Bangkok, Nonthaburi, Samut Prakan" -metric water_consumption

Use `-confirmed-unit L` instead **only** if the original dictionary says litres. If another unit is reported, do not use this converter until it is extended. Without explicit confirmation, the command performs only an audit.

The data checks were independently performed against the supplied CSVs using Python. The Go code and tests were authored for your existing Mac project but have not been compiled or executed in the authoring environment.
