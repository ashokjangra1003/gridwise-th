# Experimental history and evidence

## Measurement and evaluation

The software uses macOS `powermetrics` CPU estimates and integrates time-overlapping samples across matched workload windows. All alternatives must return the same results before the deadline. Workload labels are available to the controller at scheduling time. Models are small empirical estimators, not claims of neural-network intelligence. Local synthetic workloads are isolated from real infrastructure. Results from one stage cannot be compared numerically with another as a single time series because workloads and experimental protocols changed.

## Milestones

| Stage | Experiment | Result |
|---|---|---|
| V1 | Hash-job worker count | Training favored 3 workers; a held-out comparison lacked adequate balanced power coverage. No saving claim. |
| V2 | Arrival scheduling and HTTP batching | Several runs; incomplete power coverage on the first, and on the second the adaptive policy was identical to the fixed batched policy. No demonstrated adaptive advantage. |
| V3 | Contextual scheduler with stronger static baseline | 7,200 jobs per arm, zero misses. Adaptive estimated CPU energy increased 23.82% versus fixed baseline; 95% interval −43.60% to −8.71% reduction. |
| V4 | Real SQL/API and bounded cache | 32,000 responses per arm, zero misses. Cache reduced summary SQL queries by 53.4% but observed CPU energy increased 14.15% (interval includes zero). Adaptive chose the same direct SQL policy as baseline. |
| V5 | Real SQL aggregate vs materialized view, pool sizes 2/4/8 | 2,560 held-out reports per arm, zero misses. Adaptive observed 4.86% less CPU energy (interval includes zero), 45.43% lower worst-run p95 latency. Rollup maintenance energy unresolved. |

Original V2 report JSON and V5 report summaries are supplied in [results](../results). V1/V3/V4 headline figures here were transcribed from recorded terminal summaries rather than supplied raw files. Raw power traces and full per-trial records for those stages are not bundled. This is a public report of the work performed, not independently reproduced or audited results.

## V5 training

24 training traces, 2 per configuration and window, with all samples valid and all 6,144 reports on time. Mean estimated host CPU energy in mWh per 256-report timed trace:

| SQL/pool | 7-day | 31-day |
|---|---:|---:|
| Aggregate / 2 | 3.674 | 7.939 |
| Aggregate / 4 | 12.198 | 5.097 |
| Aggregate / 8 | 4.411 | 9.376 |
| Rollup / 2 | 4.455 | 4.663 |
| Rollup / 4 | 5.809 | 4.276 |
| Rollup / 8 | 8.227 | 3.696 |

The 7-day policy picked aggregate/2 (observed training reduction 16.72%); the 31-day policy picked rollup/8 (60.58%). Small training sample, not out-of-sample proof. Static learners picked aggregate/2 and rollup/2. The subsequent mixed-trace evaluation used a different set of timed windows.

### Held-out V5 results

| Alternative vs indexed baseline / 8 | Observed estimated CPU energy reduction | Exploratory paired 95% interval |
|---|---:|---:|
| Tuned aggregate | −5.65% | −64.78% to +24.16% |
| Tuned rollup | −5.91% | −38.79% to +23.59% |
| Adaptive | +4.86% | −39.34% to +31.61% |

All 40 runs had valid power coverage; these exploratory intervals are not corrected for multiple comparisons. Negative reductions denote increased estimated CPU energy. No distinct policy demonstrated a convincing estimated CPU energy advantage. Keep original baseline until a replicated effect is established. The adaptive latency comparison is the maximum run-level p95, not a pooled p95.

### Maintenance

12 full rollup refreshes completed in 1.345496 seconds (~112.1 ms/refresh), overlapping only two power samples; the test requires five samples and five seconds. `adequate_sampling=false`. Do not extrapolate an energy estimate from this batch. Initial rollup build energy was excluded from the read test. A future measurement must account for build, refresh cadence, data changes, storage, CPU consumption, and data freshness. Physical water/cooling savings must be independently measured.

## Regional forecasting

The prototype forecasts electricity and water using monthly observations, with walk-forward comparison of naive, seasonal naive and seasonal ridge models. Source provenance remains separate. The MEA service-area reported electricity forecast was 4,544,766 MWh for November 2026, regression holdout MAE approximately 97,516 MWh. This represents forecasted regional consumption, not grid headroom. The MWA billed-water raw series forecast for January 2026 was 113,060,273 in a source unit that has **not been verified**. It must not be expressed as physical water volume or cooling demand. Neither forecast is a regulatory recommendation. Public catalog links are in [SOURCES.md](SOURCES.md); the user locally supplied and processed files, but distribution rights for the actual datasets are not established.
