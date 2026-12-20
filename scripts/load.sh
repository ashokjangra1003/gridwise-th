#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
  echo "Usage: bash scripts/load.sh data/normalized/example.csv" >&2; exit 1
fi
# Validate canonical data before loading; PostgreSQL also validates every row.
go run ./cmd/gridwise validate -file "$1"
{
  printf '%s\n' 'BEGIN;' 'CREATE TEMP TABLE incoming (LIKE observations INCLUDING CONSTRAINTS);' '\copy incoming (period,region,metric,value,unit,provenance,dataset,source_url) FROM STDIN WITH (FORMAT csv, HEADER true)'
  awk '{print}' "$1"
  printf '%s\n' '\.' 'INSERT INTO observations SELECT * FROM incoming WHERE true ON CONFLICT (dataset,region,metric,period) DO UPDATE SET value=EXCLUDED.value, unit=EXCLUDED.unit, provenance=EXCLUDED.provenance, source_url=EXCLUDED.source_url;' 'COMMIT;'
} | docker compose exec -T db psql -U gridwise -d gridwise -v ON_ERROR_STOP=1
