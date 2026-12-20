# GridWise TH: hypothetical capacity planner

This is a new standalone Go command in the GridWise TH repository. Unzip into the repository root. It creates `cmd/gridcapacity` and `examples/scenario-demo.json` without replacing the data pipeline.

    go test ./...
    go run ./cmd/gridcapacity -scenario examples/scenario-demo.json

The command prints a JSON scenario report comparing three algorithms:
- First fit in the source input order.
- Greedy synthetic priority / largest fractional resource requirement.
- Exact enumeration of feasible subsets (up to 18 proposals).

The objective is maximizing synthetic priority points subject to two hypothetical resource budgets. Points are user-chosen weights, not validated economic benefit. Exact search is useful as a reference for comparison; it is not intended for national-scale optimization. No live workloads, external systems, or real facilities are controlled.

## Model and units

For an explicitly hypothetical project:

- Estimated peak facility power (MW) = peak IT power (MW) × assumed PUE.
- Estimated IT energy (MWh/day) = peak IT MW × 24 hours × assumed daily IT utilization.
- Estimated on-site water (m³/day) = IT energy (MWh/day) × assumed on-site water-use intensity (L per IT kWh). The kWh/MWh and L/m³ conversion factors cancel.

These are transparent simplifying assumptions, not validated engineering estimates. Constant PUE and water-use intensity, coincident peak load, and independently specified average daily utilization omit variation across hardware, cooling technology, temperature, and operating conditions. Water quantity is a site-consumption estimate only; upstream electricity-related water is excluded. The budget includes only hypothetical incremental allowances, not historical demand. The reported unverified-unit MWA series is never used here.

No actual Thailand utility capacity, project approval, locations, or resource availability is inferred. All inputs must be explicitly marked synthetic. Do not present the result as engineering, regulatory, investment or operational advice. Production capacity planning would require independently verified, authorized aggregate budgets and expert validation of resource and environmental assumptions.

## Validation

The package includes tests for unit conversions, invalid inputs, exact search vs greedy, both resource constraints, and an empty selection. The example was independently evaluated in the authoring environment; the Go toolchain was unavailable there, so run the Go tests on the Mac before relying on results.
