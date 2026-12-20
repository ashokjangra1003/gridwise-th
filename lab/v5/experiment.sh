#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
phase=${1:-}
run_dir=${2:-v5-run-01}
if [[ ! "$run_dir" =~ ^v5-run-[A-Za-z0-9_-]+$ ]]; then
    echo 'Use a run name such as v5-run-01' >&2; exit 2
fi
if [[ "$phase" == train ]]; then
    mkdir "$run_dir"; out="$run_dir"; count=690
elif [[ "$phase" == eval ]]; then
    if [[ ! -s "$run_dir/model.json" ]]; then
        echo 'Train successfully first' >&2; exit 2
    fi
    out=$(mktemp -d "$run_dir/evaluation.XXXXXX"); count=1050
else
    echo 'Usage: bash experiment.sh train|eval v5-run-01' >&2; exit 2
fi
echo "Results directory: $out"
docker compose ps db api
sudo -v
sudo -n powermetrics --samplers cpu_power -i 1000 -n "$count" > "$out/power.txt" &
power_pid=$!
sleep 6
if ! grep -q 'CPU Power:' "$out/power.txt"; then
    echo 'No CPU power samples; bounded recorder will expire automatically.' >&2; exit 1
fi
if [[ "$phase" == train ]]; then
    if ! docker compose run --rm -T --no-deps bench calibrate > "$out/training.tmp.json"; then
        echo 'Calibration failed; preserve partial data. Recorder stops automatically.' >&2; exit 1
    fi
    mv "$out/training.tmp.json" "$out/training.json"
else
    if ! docker compose run --rm -T --no-deps bench evaluate < "$run_dir/model.json" > "$out/evaluation.tmp.json"; then
        echo 'Evaluation failed; preserve partial data. Recorder stops automatically.' >&2; exit 1
    fi
    mv "$out/evaluation.tmp.json" "$out/evaluation.json"
fi
echo 'Workloads finished. Waiting for the bounded power recorder.'
wait "$power_pid"
if [[ "$phase" == train ]]; then
    go run . learn -training "$out/training.json" -log "$out/power.txt" > "$out/model.tmp.json"
    mv "$out/model.tmp.json" "$out/model.json"
    cat "$out/model.json"
    echo "Next: caffeinate -i bash experiment.sh eval $run_dir"
else
    go run . report -evaluation "$out/evaluation.json" -log "$out/power.txt" > "$out/report.tmp.json"
    mv "$out/report.tmp.json" "$out/report.json"
    go run . report -summary -evaluation "$out/evaluation.json" -log "$out/power.txt" > "$out/summary.json"
    echo "Full report: $out/report.json"
    cat "$out/summary.json"
fi
