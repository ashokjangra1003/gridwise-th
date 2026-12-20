#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose exec -T db psql -U gridwise -d gridwise -v ON_ERROR_STOP=1 -c "\copy (SELECT period,region,metric,value,unit,provenance,dataset,source_url FROM observations ORDER BY dataset,region,metric,period) TO STDOUT WITH (FORMAT csv, HEADER true)"
