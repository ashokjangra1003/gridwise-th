# GridWise TH: unverified billed water update

MWA's supplied data dictionary identifies the CONSUMPTION field as billed water quantity, including voided bills within the month, but does not specify its numeric unit.

This update adds a distinct metric, `water_billed_raw`, and a distinct unit label, `source_unit_unverified`. Source numbers remain unchanged. They are not convertible to physical water capacity, not represented as cubic metres, and must not be combined with confirmed-unit consumption. The reported provenance describes the supplied figures, not independent verification of their units.

The complete-geography subset still excludes 528 other-province records, 216 unknown-province records and 698 records with missing lower-level codes across the four files. Both MEA and MWA datasets cover broadly the same three provinces but distinct utility service definitions.

This ZIP replaces `cmd/mwaaggregate/main.go`, `internal/gridwise/observations.go`, `internal/gridwise/forecast.go`, and `sql/001_init.sql` from the previous GridWise packages. If those files were customized, merge changes instead of overwriting them. It adds raw-specific tests and an idempotent migration, which is intended for the initial local database schema.

From the existing project root, after applying the update:

    go test ./...
    go run ./cmd/mwaaggregate -raw data/raw/water/*.csv
    docker compose exec -T db psql -U gridwise -d gridwise -v ON_ERROR_STOP=1 < sql/002_unverified_water.sql
    bash scripts/load.sh data/normalized/mwa-water-raw-monthly.csv
    go run ./cmd/gridwise forecast -file data/normalized/mwa-water-raw-monthly.csv -dataset mwa_three_provinces_complete_geo_raw_monthly -region "Bangkok, Nonthaburi, Samut Prakan" -metric water_billed_raw

Expected output: 48 canonical monthly observations marked `source_unit_unverified`; the forecast result reports that same unit. Existing confirmed-unit and synthetic series remain unchanged.

No raw water prediction may be used to calculate physical water demand or actual resource headroom until the source unit and billed/void semantics are confirmed by MWA. Later, use a separate confirmed-unit dataset rather than modifying raw observations.

Verification: the Go source and SQL migration are included, but this authoring environment does not have a Go compiler or Docker/PostgreSQL. Run the supplied tests and migration on the Mac. The migration refuses an unexpected constraint layout and rolls back on error.
