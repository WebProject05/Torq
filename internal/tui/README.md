# `internal/tui` — Interactive Terminal UI (`--tui`)

`internal/tui` provides a full-screen, centered, zero-dependency interactive workspace for configuring, testing, running, and exporting benchmarks.

## Files
- `app.go`: Main TUI event loop, raw terminal key & bracketed-paste reader (`Ctrl+U` clear, `Home`/`End`, `Tab`), responsive centered frame renderer (`centerFrame`), `Configure` 4-tab workspace, Field Editor Popup (`options` + manual input), live run screen, and scrollable `Report` viewer (with per-endpoint Swarm tabs).
- `features.go`:
  - **10 Built-In Presets** (`Smoke Test` through `Connection Storm`).
  - **Import Workspace**: cURL, OpenAPI/Swagger JSON, Postman Collection JSON, URLs file, and Config JSON profile.
  - **Pre-Flight Ping (`runPreFlight`)**: Sends 1 live request and reports status, latency, size, and a response body snippet.
  - **Run History & Baseline Pinning**: Browse prior session runs and pin any run as the comparison baseline.
  - **CI Generator**: Writes `.github/workflows`-ready `torq-benchmark.yml`.
  - **Built-In Guide (`?` / `5`)**: Scrollable in-app documentation.

## Key Shortcuts
| Context | Shortcuts |
| :--- | :--- |
| Global | `1`–`5` Switch workspace · `Q` / `Ctrl+C` Quit |
| Configure | `←`/`→` Tab · `↑`/`↓` Field · `Home`/`End` First/Last · `Enter` Edit · `Space` Toggle · `R` Run · `T` Ping · `L` Load Profile · `S` Save Profile · `X` Reset (`Y`/`N` confirm) |
| Field Popup | `↑`/`↓` Pick Option · `Tab` Copy Option to Input · `Ctrl+U` Clear · `Enter` Apply · `Esc` Cancel |
| Report | `↑`/`↓`/`PgUp`/`PgDn` Scroll · `←`/`→` Swarm Endpoint · `E` JSON · `M` Markdown · `W` HTML · `G` CI Workflow · `S` Save Profile · `B` Back · `R` Re-run |
