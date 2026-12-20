#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
run_dir=${1:-v5-run-01}
[[ "$run_dir" =~ ^v5-run-[A-Za-z0-9_-]+$ && -d "$run_dir" ]] || { echo "Specify an existing V5 run directory" >&2; exit 2; }
out=$(mktemp -d "$run_dir/refresh.XXXXXX")
echo "Results directory: $out"
docker compose ps db api
sudo -v
sudo -n powermetrics --samplers cpu_power -i 1000 -n 150 > "$out/power.txt" &
power_pid=$!
sleep 6
grep -q 'CPU Power:' "$out/power.txt" || { echo "No supported CPU samples; recorder stops automatically." >&2; exit 1; }
{
  echo "SET statement_timeout = '10s';"
  echo "SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"');"
  for i in $(seq 1 12); do echo 'REFRESH MATERIALIZED VIEW category_day_sales;'; done
  echo "SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"');"
} | docker compose exec -T db psql -X -Atq -v ON_ERROR_STOP=1 -U gridwise_admin -d gridwise_v5 > "$out/interval.txt"
echo 'Refreshes complete. Waiting for bounded recorder.'
wait "$power_pid"
go run . maintenance -interval "$out/interval.txt" -log "$out/power.txt" > "$out/report.json"
cat "$out/report.json"
