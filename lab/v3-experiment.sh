#!/usr/bin/env bash
# Run on your Mac, from the GridWise lab. Uses the existing isolated Docker
# workers. powermetrics is a bounded, read-only local measurement.
set -euo pipefail
cd "$(dirname "$0")"

phase=${1:-}
run_dir=${2:-v3-run-01}
# New run directory name, not a path. Avoid accidentally writing other files.
if [[ ! "$run_dir" =~ ^v3-run-[A-Za-z0-9_-]+$ ]]; then
    echo 'Use a directory name such as v3-run-01' >&2
    exit 2
fi
if [[ "$phase" != train && "$phase" != eval ]]; then
    echo 'Usage: bash v3-experiment.sh train|eval v3-run-01' >&2
    exit 2
fi

if [[ "$phase" == train ]]; then
    mkdir "$run_dir" # refuse to replace past measurements
    out="$run_dir"
    samples=510
else
    if [[ ! -s "$run_dir/model.json" ]]; then
        echo "No completed model in $run_dir. Run train first." >&2
        exit 2
    fi
    out=$(mktemp -d "$run_dir/evaluation.XXXXXX")
    samples=750
fi

echo "Results: $out"
echo 'Confirm the three lab workers are healthy before proceeding.'
docker compose ps worker-a worker-b worker-c

# The only privileged command here is read-only power sampling. The process
# has a hard sample-count limit and exits by itself, no keyboard interruption.
sudo -v
sudo -n powermetrics --samplers cpu_power -i 1000 -n "$samples" > "$out/power.txt" &
power_pid=$!
sleep 6
if ! grep -q 'CPU Power:' "$out/power.txt"; then
    echo "No readable CPU samples yet in $out/power.txt. Check the sampler; it will stop automatically." >&2
    exit 1
fi

if [[ "$phase" == train ]]; then
    echo 'Running 24 calibration traces. Keep other heavy apps closed.'
    if ! docker compose run --rm -T --no-deps lab v3-calibrate > "$out/training.tmp.json"; then
        echo 'Calibration failed. Partial output retained; power sampler will expire automatically.' >&2
        exit 1
    fi
    mv "$out/training.tmp.json" "$out/training.json"
else
    echo 'Running 30 fresh validation traces (10 matched blocks).'
    if ! docker compose run --rm -T --no-deps lab v3-eval < "$run_dir/model.json" > "$out/evaluation.tmp.json"; then
        echo 'Evaluation failed. Partial output retained; power sampler will expire automatically.' >&2
        exit 1
    fi
    mv "$out/evaluation.tmp.json" "$out/evaluation.json"
fi

echo 'Workloads complete. Waiting for the bounded power recorder to stop itself.'
if ! wait "$power_pid"; then
    echo "Power recorder exited unsuccessfully. Preserve $out/power.txt and inspect the failure." >&2
    exit 1
fi
if [[ "$phase" == train ]]; then
    go run . v3-learn -training "$out/training.json" -log "$out/power.txt" > "$out/model.tmp.json"
    mv "$out/model.tmp.json" "$out/model.json"
    echo 'Trained choices:'
    grep -A3 '"preferred"' "$out/model.json"
    grep -A3 '"strongest_static_plan"' "$out/model.json"
    echo "Next: bash v3-experiment.sh eval $run_dir"
else
    go run . v3-report -evaluation "$out/evaluation.json" -log "$out/power.txt" > "$out/report.tmp.json"
    mv "$out/report.tmp.json" "$out/report.json"
    go run . v3-report -summary -evaluation "$out/evaluation.json" -log "$out/power.txt" > "$out/summary.json"
    echo "Full report: $out/report.json"
    cat "$out/summary.json"
fi
