# `internal/output` — Graphical Reports & Exports

`internal/output` formats `metrics.Summary` into terminal graphics, structured JSON, shareable reports, and baseline diffs.

## Files
- `terminal.go` (`PrintTerminal`):
  - **Executive Summary Box**: RPS, P95, Availability, Download Rate, Apdex score with gauge bar, Tail Skew, and Jitter.
  - **Latency & Percentile Curve**: Stats table paired with color-graded `P50`–`P99.9` curve bars.
  - **Latency Distribution Histogram**: Color-coded buckets with modal peak marker (`*`).
  - **HTTP Lifecycle Phase Breakdown**: End-to-End stacked phase bar (`DNS | TCP | TLS | TTFB | Content`) plus per-phase waterfall bars.
  - **Connection & Availability Gauges**: Keep-Alive reuse bar and `2xx/3xx/4xx/5xx` mix bar.
  - **Diagnosis, SLA & Swarm**: Bottleneck verdict, `[PASS]`/`[FAIL]` threshold badges, baseline delta table, and full per-URL Swarm reports.
- `json.go` (`PrintJSON`, `CompareBaseline`): Structured JSON output and baseline comparison (`RPS`, `Avg`, `P50`, `P95`, `P99`, `Error Rate`).
- `export.go` (`PrintMarkdown`, `PrintHTML`): GitHub-ready Markdown summary and standalone dark-mode HTML report.
