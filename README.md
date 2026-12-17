# Torq — Fast Go HTTP Load Testing Tool, API Benchmarking CLI & Interactive TUI

[![Go Report Card](https://goreportcard.com/badge/torq)](https://goreportcard.com/report/torq)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go)](https://golang.org)

**Torq** is a fast, lightweight **HTTP/HTTPS load testing tool and API benchmarking CLI** written in Go. Built as a modern, developer-friendly alternative to `wrk` and `hey`, Torq helps software engineers and backend teams measure **RPS**, **P50/P95/P99 latency percentiles**, **Apdex scores**, and **automated bottleneck diagnosis**—from either a clean CLI or an **interactive terminal UI (`--tui`)**.

Whether you want to stress-test a single endpoint, import your **OpenAPI / Swagger** or **Postman collection** to test your entire backend, or gate pull requests in **CI/CD** with SLA thresholds, Torq works out of the box with a single Go binary.

---

## Why Torq?

| Feature | Torq | `wrk` | `hey` | `k6` |
| :--- | :---: | :---: | :---: | :---: |
| Single Go Binary / Zero Runtime Setup | Yes | Needs Lua | Yes | Yes |
| Interactive Terminal UI (`--tui`) | Yes | No | No | No |
| OpenAPI / Swagger & Postman Import | Yes | No | No | Needs converter |
| Multi-URL Swarm + Per-Endpoint Reports | Yes | Lua script | No | JS script |
| Automated Bottleneck Diagnosis & Apdex | Yes | No | No | No |
| Built-in CI/CD SLA Gating (`--thresholds`) | Yes | No | No | Yes |
| Baseline Regression Diff (`--compare`) | Yes | No | No | Cloud / Custom |

---

## Installation

### Build from Source (Go 1.23+)

```bash
git clone https://github.com/WebProject05/Gork
cd gork
go build -o torq ./cmd/torq
```

Or using `make`:

```bash
make build
```

Or install directly with `go install`:

```bash
go install ./cmd/torq
```

---

## Key Features

### 1. Interactive Terminal UI (`--tui`)
Run `torq --tui` to open a full interactive load-testing workspace in your terminal—no need to memorize flags.
- **4 Organized Tabs**: *Target & HTTP*, *Load & Stages*, *Step-Load & SLA*, and *Profiles & Output*.
- **10 Built-In Presets (`P`)**: *Smoke Test*, *Standard Load*, *High Concurrency Stress*, *Soak Test*, *Smooth Ramp*, *Traffic Spike*, *Breakpoint Discovery*, *CI/CD SLA Gate*, *1k RPS Rate-Paced*, and *Connection Storm*.
- **Import cURL (`I`)**: Paste any `curl` command from Chrome DevTools or Postman to auto-fill URL, method, headers, and body.
- **Import OpenAPI / Postman (`O`)**: Load `openapi.json`, `swagger.json`, or `postman_collection.json` to test every endpoint in your backend.
- **Pre-Flight Check (`T`)**: Send 1 quick test request to verify status code, TLS, and latency before starting a full load test.
- **Live Dashboard**: Watch active connections, current/average RPS, bandwidth, RPS sparkline, live `P50`/`P95`/`P99`, and `2xx/3xx/4xx/5xx` counts update every 250ms.
- **Run History & Baseline Pinning (`H`)**: Compare any run in your session against a pinned previous run.
- **One-Key Exports**: Press `E` for JSON, `M` for GitHub-ready Markdown, `W` for a dark-mode HTML report, or `G` to generate a GitHub Actions CI workflow (`torq-benchmark.yml`).

### 2. Swarm URL Hitter & OpenAPI / Postman Backend Testing
Test multiple API endpoints concurrently and get **both** an overall summary and a **separate full report for every endpoint**:
- **`--urls`**: Pass a comma-separated list of URLs.
- **`--urls-file`**: Pass a file with one URL per line (`#` comments supported).
- **`--openapi`**: Import endpoints, HTTP methods, path parameter examples, and sample JSON bodies from OpenAPI 3.x / Swagger 2.0 JSON.
- **`--postman`**: Import requests, headers, and bodies from a Postman Collection v2.x JSON file.
- **`--base-url`**: Override the server URL in your spec (ideal for `http://localhost:3000` or staging).

### 3. Automated Bottleneck Diagnosis
After every benchmark, Torq analyzes your network phases and tells you **why** your API is slow:
- **Server/Backend Bottleneck**: Server processing (TTFB) takes >70% of total latency while network and Keep-Alive are healthy.
- **Network/Handshake Bottleneck**: Slow TCP/TLS setup combined with low Keep-Alive reuse (<80%).
- **DNS Bottleneck**: High DNS lookup time.
- **Payload/Bandwidth Bottleneck**: Downloading large response bodies takes >40% of total latency.
- **High Error Rate**: Elevated `4xx`/`5xx` responses or transport failures.

### 4. SRE Analytics, Latency Histogram & Phase Bars
Every terminal report includes:
- **Executive Summary Box**: RPS, P95 latency, availability, download rate, **Apdex Score (`T=100ms`)**, **Tail Skew (`P99/P50`)**, and **Jitter (`StdDev/Avg`)**.
- **Latency Distribution Histogram**: Visual bars for `<1ms`, `1-5ms`, `5-10ms`, etc., with share % and cumulative %.
- **HTTP Lifecycle Phase Breakdown**: Time spent in DNS, TCP Connect, TLS Handshake, TTFB, and Content Download with share bars.

### 5. CI/CD SLA Threshold Gating (`--thresholds`)
Fail your CI pipeline automatically (exit code `1`) if any performance rule is broken:
- **Latency metrics**: `p50`, `p75`, `p90`, `p95`, `p99`, `p99.9`, `avg`, `max` (e.g. `p95<150ms`)
- **Rates (%)**: `error-rate`, `success-rate` (e.g. `error-rate<1.0`, `success-rate>=99.5`)
- **Throughput**: `rps` (e.g. `rps>1000`)
- **Operators**: `<`, `<=`, `>`, `>=`

### 6. Baseline Regression Diff (`--compare`)
Compare your current benchmark against a saved `--json` report to catch latency or throughput regressions before merging code.

### 7. Traffic Ramping, Multi-Stage Curves & Breakpoint Discovery
- **Ramping (`--ramp-up`, `--ramp-down`)**: Smoothly scale connections up and down.
- **Multi-Stage (`--stages`)**: Custom traffic profiles like `"5s:1->25, 15s:25, 10s:25->100, 5s:100->10"`.
- **Breakpoint Testing (`--step-load`)**: Automatically step up connections until P95 latency or error rate crosses your limit.

### 8. Reusable JSON Config Profiles (`--config`)
Save all benchmark settings in a JSON file (see [torq.example.json](torq.example.json)) and pass the target URL on the command line.

---

## Common Examples

### Launch Interactive TUI
```bash
torq --tui
```

### Basic HTTP Benchmark
```bash
torq -c 50 -t 2 -d 10s https://api.example.com/health
```

### Load Test Entire Backend from OpenAPI or Postman
```bash
torq -c 20 -d 15s --openapi ./openapi.json --base-url http://localhost:3000
torq -c 20 -d 15s --postman ./collection.json --base-url http://localhost:3000
```

### Swarm URL Hitter (Multiple Endpoints Concurrently)
```bash
torq -c 12 -d 10s --urls "http://localhost:3000/users, http://localhost:3000/orders, http://localhost:3000/health"
torq -c 12 -d 10s --urls-file ./endpoints.txt
```

### CI/CD SLA Check + JSON Export
```bash
torq -c 50 -d 20s --thresholds "p95<150ms, error-rate<1.0, rps>100" --json -o results.json http://localhost:3000
```

### Compare Against a Saved Baseline
```bash
torq -c 50 -d 20s --compare baseline.json http://localhost:3000
```

### Smooth Ramp & Multi-Stage Load
```bash
torq -c 50 --ramp-up 5s -d 20s --ramp-down 5s http://localhost:3000
torq -t 4 -w 3s --stages "5s:1->25, 15s:25, 10s:25->100, 5s:100->10" http://localhost:3000
```

### Find Server Breaking Point
```bash
torq --step-load --step-conns 10 --step-duration 5s --max-latency 250ms --max-error-rate 1.0 http://localhost:3000
```

### POST Request with JSON Body
```bash
torq -c 50 -d 20s -X POST -H "Content-Type: application/json" -b '{"ping":true}' http://localhost:3000/events
```

### Run from a JSON Config Profile
```bash
torq --config torq.example.json http://localhost:3000
```

---

## CLI Flags Reference

```text
torq [options] <url>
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
