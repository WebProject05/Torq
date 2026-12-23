# Torq

**Torq** is a fast, lightweight HTTP/HTTPS load testing CLI and interactive terminal UI (`--tui`) written in Go. Measure throughput (RPS), latency percentiles (`P50`–`P99.9`), HTTP phase waterfalls, automated bottleneck diagnosis, and CI/CD SLA gates from a single binary.

---

## Install

```bash
git clone https://github.com/WebProject05/Gork
cd Gork
go build -o torq ./cmd/torq
```

Or with `make`:

```bash
make build
```

---

## Quick Start

### Interactive TUI (Recommended)
```bash
torq --tui
```

### Basic Benchmark
```bash
torq -c 50 -t 2 -d 10s https://api.example.com/health
```

### POST Request with JSON Body
```bash
torq -c 50 -d 20s -X POST -b '{"ping":true}' http://localhost:3000/events
```

### Swarm Mode (Multiple URLs Concurrently)
```bash
torq -c 12 -d 10s --urls "http://localhost:3000/users, http://localhost:3000/orders"
```

### Import OpenAPI / Swagger or Postman Collection
```bash
torq -c 20 -d 15s --openapi ./openapi.json --base-url http://localhost:3000
torq -c 20 -d 15s --postman ./collection.json --base-url http://localhost:3000
```

### CI/CD SLA Gating & Baseline Diff
```bash
torq -c 50 -d 20s --thresholds "p95<150ms, error-rate<1.0, rps>100" --json -o results.json http://localhost:3000
torq -c 50 -d 20s --compare baseline.json http://localhost:3000
```

### Config Profile
```bash
torq --config torq.example.json http://localhost:3000
```

---

## Core Capabilities

- **Interactive TUI (`--tui`)**: 5 workspaces (*Configure*, *Presets*, *Import*, *History*, *Guide*), Field Editor Popup with smart options, Pre-Flight Ping, and live multi-row RPS & P95 graphs.
- **Graphical Analytics Output**: Executive Apdex banner, percentile curve, latency histogram, and End-to-End HTTP lifecycle waterfall (`DNS → TCP → TLS → TTFB → Content`).
- **Automated Bottleneck Diagnosis**: Identifies Server/Backend, Network/Handshake, DNS, Payload/Bandwidth, or High Error Rate bottlenecks.
- **Flexible Load Patterns**: Fixed duration, rate-limited (`-r`), smooth `--ramp-up`/`--ramp-down`, custom `--stages`, and automatic `--step-load` breakpoint discovery.
- **Swarm & Spec Imports**: Concurrent multi-URL testing with separate per-endpoint reports, plus cURL, OpenAPI 3.x / Swagger 2.0, and Postman v2.x import.
- **CI/CD & Exports**: `--thresholds` exit-code gating, `--compare` regression diffs, and JSON / Markdown / HTML / GitHub Actions exports.

---

## Detailed Documentation

| Area | Documentation |
| :--- | :--- |
| CLI Flags Reference | [internal/cli/FLAGS.md](internal/cli/FLAGS.md) |
| CLI Parsing, Config & Imports | [internal/cli/README.md](internal/cli/README.md) |
| Interactive TUI Workspace | [internal/tui/README.md](internal/tui/README.md) |
| Benchmark Engine & Live Graphs | [internal/benchmark/README.md](internal/benchmark/README.md) |
| HTTP Client & Phase Tracing | [internal/httpclient/README.md](internal/httpclient/README.md) |
| Metrics, Diagnosis & Thresholds | [internal/metrics/README.md](internal/metrics/README.md) |
| Terminal & File Reports | [internal/output/README.md](internal/output/README.md) |
| Configuration Schema | [internal/config/README.md](internal/config/README.md) |
| Binary Entrypoint | [cmd/torq/README.md](cmd/torq/README.md) |

---

## Tests

```bash
go test -v ./internal/...
```

## License

[MIT](LICENSE)
