# Gork

[![Go Report Card](https://goreportcard.com/badge/gork)](https://goreportcard.com/report/gork)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go)](https://golang.org)

**Gork** is a fast HTTP/HTTPS API load testing tool written in Go. It helps developers and small teams test how fast their APIs are, find bottlenecks, test entire backends from OpenAPI or Postman files, and check performance goals in CI/CD.

---

## Installation

### Build from Source (Go 1.23+)

```bash
git clone https://github.com/WebProject05/Gork
cd gork
go build -o gork ./cmd/gork
```

Or using `make`:

```bash
make build
```

Or with `go install`:

```bash
go install ./cmd/gork
```

---

## All Features (In Simple Words)

### 1. Interactive Terminal UI (`--tui`)
Run `gork --tui` to open a full interactive workspace in your terminal—no need to memorize flags.
- **4 Organized Tabs**: *Target & HTTP*, *Load & Stages*, *Step-Load & SLA*, and *Profiles & Output*.
- **Workload Presets (`P`)**: Pick a ready-made test (*Smoke Test*, *Standard Load*, *Traffic Spike*, *Breakpoint Discovery*, or *CI/CD SLA Gate*).
- **Import cURL (`I`)**: Paste any `curl` command from Chrome DevTools or Postman to fill in the URL, method, headers, and body.
- **Import OpenAPI / Postman (`O`)**: Load your `openapi.json`, `swagger.json`, or `postman_collection.json` to test all your backend endpoints at once.
- **Pre-Flight Check (`T`)**: Send 1 quick test request to make sure the URL works before starting a load test.
- **Live Dashboard**: Watch active connections, current/average RPS, bandwidth, RPS trend sparkline, live percentiles (`P50`, `P95`, `P99`), and `2xx/3xx/4xx/5xx` counts update every 250ms.
- **Run History & Baseline Pinning (`H`)**: View all runs from your session and pin any run (`Space`/`C`) as a baseline to compare against your next run.
- **One-Key Exports**: From the Report screen, press `E` for JSON, `M` for Markdown (great for GitHub PRs), `W` for a dark-mode HTML report, or `G` to generate a GitHub Actions CI workflow (`gork-benchmark.yml`).

### 2. Swarm URL Hitter & Backend Spec Testing
Test a group of URLs or your entire backend concurrently, and get **both** an overall summary and a **separate full report for every endpoint**:
- **`--urls`**: Pass a comma-separated list of URLs.
- **`--urls-file`**: Pass a text file with one URL per line (`#` comments supported).
- **`--openapi`**: Load endpoints, methods, and sample JSON bodies from an OpenAPI 3.x or Swagger 2.0 JSON file.
- **`--postman`**: Load requests, headers, and bodies from a Postman Collection v2.x JSON file.
- **`--base-url`**: Override the server URL in your spec (useful for testing `http://localhost:3000` or staging).

### 3. Automated Bottleneck Diagnosis
After every test, Gork checks your timing phases and tells you **why** your API is slow:
- **Server/Backend Bottleneck**: Server processing (TTFB) takes >70% of total time while network & Keep-Alive are healthy.
- **Network/Handshake Bottleneck**: Slow TCP/TLS setup combined with low Keep-Alive connection reuse (<80%).
- **DNS Bottleneck**: High DNS lookup time.
- **Payload/Bandwidth Bottleneck**: Downloading large response bodies takes >40% of total time.
- **High Error Rate**: Elevated `4xx`/`5xx` responses or network errors.

### 4. Professional Analytics & Visual Charts
Every terminal report includes:
- **Executive Summary Box**: Shows RPS, P95 latency, availability, download rate, **Apdex Score (`T=100ms`)**, **Tail Skew (`P99/P50`)**, and **Jitter (`StdDev/Avg`)**.
- **Latency Distribution Histogram**: Visual bars showing how many requests landed in `<1ms`, `1-5ms`, `5-10ms`, etc., with share % and cumulative %.
- **HTTP Lifecycle Phase Bars**: Breaks down time spent in DNS, TCP, TLS, TTFB, and Content Download with percentage share bars.

### 5. CI/CD SLA Thresholds (`--thresholds`)
Set pass/fail rules for your build pipeline. If any rule fails, Gork prints `[FAIL]` and exits with status code `1`.
- **Latency metrics**: `p50`, `p75`, `p90`, `p95`, `p99`, `p99.9`, `avg`, `max` (e.g. `p95<150ms`)
- **Rates (%)**: `error-rate`, `success-rate` (e.g. `error-rate<1.0`, `success-rate>=99.5`)
- **Throughput**: `rps` (e.g. `rps>1000`)
- **Operators**: `<`, `<=`, `>`, `>=`

### 6. Baseline Regression Comparison (`--compare`)
Compare your current test against a previously saved `--json` file to see if RPS, latencies, or error rates improved or got worse.

### 7. Traffic Ramping, Multi-Stage Profiles & Breakpoint Discovery
- **Ramping (`--ramp-up`, `--ramp-down`)**: Smoothly scale connections up and down so you don't shock your server.
- **Multi-Stage (`--stages`)**: Define custom load curves like `"5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10"`.
- **Breakpoint Testing (`--step-load`)**: Automatically add connections step by step until P95 latency or error rate crosses your limit.

### 8. Reusable JSON Config Profiles (`--config`)
Save all your settings in a JSON file (see [gork.example.json](gork.example.json)) and run it with any target URL. Any flag you pass on the command line overrides the file.

### 9. Live Progress Ticker
When running normal CLI commands (without `--json` or `--tui`), Gork prints a live 500ms status line (`Conns`, `Req`, `RPS`, `Errors`) and clears it cleanly when finished.

---

## Common Commands

### 1. Launch Interactive TUI
```bash
gork --tui
```

### 2. Basic Load Test
```bash
gork -c 50 -t 2 -d 10s https://api.example.com/health
```

### 3. Test Entire Backend from OpenAPI or Postman
```bash
gork -c 20 -d 15s --openapi ./openapi.json --base-url http://localhost:3000
gork -c 20 -d 15s --postman ./collection.json --base-url http://localhost:3000
```

### 4. Swarm URL Hitter (Multiple URLs Concurrently)
```bash
gork -c 12 -d 10s --urls "http://localhost:3000/users, http://localhost:3000/orders, http://localhost:3000/health"
gork -c 12 -d 10s --urls-file ./endpoints.txt
```

### 5. CI/CD SLA Gate + JSON Export
```bash
gork -c 50 -d 20s --thresholds "p95<150ms, error-rate<1.0, rps>100" --json -o results.json http://localhost:3000
```

### 6. Compare Against a Baseline
```bash
gork -c 50 -d 20s --compare baseline.json http://localhost:3000
```

### 7. Smooth Ramp & Multi-Stage Traffic
```bash
gork -c 50 --ramp-up 5s -d 20s --ramp-down 5s http://localhost:3000
gork -t 4 -w 3s --stages "5s:1->25, 15s:25, 10s:25->100, 5s:100->10" http://localhost:3000
```

### 8. Find Server Breaking Point
```bash
gork --step-load --step-conns 10 --step-duration 5s --max-latency 250ms --max-error-rate 1.0 http://localhost:3000
```

### 9. POST Request with JSON Body
```bash
gork -c 50 -d 20s -X POST -H "Content-Type: application/json" -b '{"ping":true}' http://localhost:3000/events
```

### 10. Use a JSON Config Profile
```bash
gork --config gork.example.json http://localhost:3000
```

---

## CLI Flags Reference

```text
gork [options] <url>
```

| Flag | Short | Default | Description |
| :--- | :--- | :--- | :--- |
| `--connections` | `-c` | `10` | Concurrent HTTP connections |
| `--threads` | `-t` | `2` | Worker threads |
| `--duration` | `-d` | `10s` | Test duration (`10s`, `1m`, etc.) |
| `--warmup` | `-w` | `0s` | Warmup time before recording metrics |
| `--rate` | `-r` | `0` | Target requests/sec (`0` = unlimited) |
| `--ramp-up` | | `0s` | Ramp-up time from 1 to `-c` connections |
| `--ramp-down` | | `0s` | Ramp-down time from `-c` to 1 connection |
| `--stages` | | `""` | Custom stage list (`10s:10->50, 30s:50`) |
| `--step-load` | | `false` | Enable automatic breakpoint testing |
| `--step-conns` | | `10` | Connections added per step |
| `--step-duration` | | `5s` | Time held per step |
| `--max-latency` | | `500ms` | Breakpoint P95 latency limit |
| `--max-error-rate` | | `1.0` | Breakpoint error rate limit (%) |
| `--max-conns` | | `1000` | Max connections for step-load |
| `--urls` | | `""` | Comma-separated URLs for swarm testing |
| `--urls-file` | | `""` | File with target URLs (one per line) |
| `--openapi` | | `""` | Import endpoints from OpenAPI / Swagger JSON |
| `--postman` | | `""` | Import endpoints from Postman Collection v2.x JSON |
| `--base-url` | | `""` | Override server base URL for spec imports |
| `--method` | `-X` | `"GET"` | HTTP method |
| `--header` | `-H` | `[]` | HTTP header `'Key: Value'` (repeatable) |
| `--body` | `-b` | `""` | Inline request body |
| `--body-file` | | `""` | File path for request body |
| `--timeout` | | `5s` | Per-request timeout |
| `--insecure` | `-k` | `false` | Skip TLS verification |
| `--no-keepalive` | | `false` | Disable Keep-Alive connection reuse |
| `--cpus` | | `0` | Override `GOMAXPROCS` |
| `--config` | | `""` | Load options from a JSON config file |
| `--tui` | | `false` | Launch interactive TUI workspace |
| `--json` | | `false` | Output JSON (also disables live ticker/TUI) |
| `--out` | `-o` | `""` | Save output to a file |
| `--compare` | | `""` | Compare results against a baseline JSON file |
| `--thresholds` | | `""` | SLA pass/fail rules (exits `1` on failure) |
| `--version` | `-v` | `false` | Print version and exit |
| `--help` | `-h` | `false` | Show help message |

See [internal/cli/FLAGS.md](internal/cli/FLAGS.md) for detailed flag docs and examples.

---

## Development & Tests

```bash
go test -v ./internal/...
```

---

## License

This project is licensed under the [MIT License](LICENSE).
