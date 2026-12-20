# GridWise TH dashboard

Unzip this update into the root of the existing GridWise TH repository. It adds:
- `cmd/gridwise-web`: local Go HTTP server, embedded HTML/CSS/JavaScript dashboard and tests.
- `internal/capacity`: shared hypothetical planner, using the earlier implementation.
- `cmd/gridcapacity/planner.go`: compatibility wrapper replacing the earlier planner file. If you customized the planner, merge your changes instead of overwriting them.

No CSV, PostgreSQL table, or data directory is replaced. Retain the existing normalized datasets, original command files, and synthetic scenario JSON. The web command reads these files from your local project:
- `data/normalized/mea-electricity-monthly-2002-2026.csv`
- `data/normalized/mwa-water-raw-monthly.csv`
- `examples/scenario-demo.json`

Start in your repository root:

    go test ./...
    go run ./cmd/gridwise-web

Open http://127.0.0.1:8080 in your browser, or use:

    open http://127.0.0.1:8080

If port 8080 is already used:

    go run ./cmd/gridwise-web -port 8081
    open http://127.0.0.1:8081

The dashboard reads the normalized CSVs directly and recomputes forecasting baselines on refresh; it does not query the database yet. It reports missing or invalid data rather than making up observations. The electricity and unverified billed-water figures remain separate. Historical figures are reported values; forecasting is statistical and the six validation months are not an independent test set. Capacity scenarios always use synthetic, editable assumptions and never infer real utility capacity from historical consumption.

The server binds only to the local loopback interface. It embeds assets, accepts only local same-origin JSON requests, rejects non-synthetic planner scenarios, and has no database credentials or external API dependencies. It is a personal development prototype; do not deploy or expose it publicly without additional design and security review.

## Verification

The bundled dashboard JavaScript was syntax-checked and the archive was checked for integrity in the authoring workspace. The Go compiler and Docker were unavailable there. Run the tests and open the page on your Mac to verify the actual server, charts, and interactions.
