# Captured experimental evidence

These JSON files contain benchmark output extracted from the user's supplied terminal reports, with terminal commands, prompts and host usernames omitted. They retain workload timing, metrics and the original stated limitations. They are selected report outputs, not raw power sample logs.

- [V2 evaluation 1](v2/evaluation-1.json): missing adequate power sample coverage.
- [V2 evaluation 2](v2/evaluation-2.json): valid measured estimates, but adaptive and batched policies used the same plan. Differences between identical policies do not establish AI savings.
- [V5 held-out evaluation](v5/evaluation-summary.json): full compact summary of the 40-run experiment.
- [V5 refresh test](v5/refresh-summary.json): insufficient power sample count/duration; no per-refresh energy estimate.
- [All experiment summaries and limitations](../docs/EXPERIMENTS.md).

These experiments used synthetic fixtures. Raw utility CSV/XLS files, private files, and raw Mac telemetry are excluded from the public package. Newly generated local benchmark files should be reviewed, sanitized, and added intentionally when publishing further results.
