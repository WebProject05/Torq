# `internal/benchmark` — Execution Engine & Live Dashboard

`internal/benchmark` orchestrates concurrent HTTP workers, traffic shaping, lock-free progress tracking, and the live terminal dashboard.

## Files
- `runner.go`: Top-level `Run` and `RunWithProgress` orchestration, execution mode dispatch, and the 500ms CLI stderr progress ticker.
- `worker.go`: Goroutine worker loop, request pacing (`--rate`), per-worker `metrics.Collector`, and per-target Swarm tracking.
- `tui.go`: Lock-free `Progress` tracker, live log-bucket percentile estimator (`LiveP95`), and `RenderTUIFrameWithGraphs`.

## Execution Modes
1. **Standard Fixed Duration (`-d`)**: Spawns `-c` persistent workers for `-d` (plus optional `--warmup`).
2. **Smooth Ramp (`--ramp-up` / `--ramp-down`)**: Scales active connections linearly from `1 -> -c` and/or `-c -> 1`.
3. **Multi-Stage (`--stages`)**: Runs custom stage schedules (e.g. `5s:1->25, 15s:25, 10s:25->100`).
4. **Step-Load Breakpoint (`--step-load`)**: Steps up concurrency by `--step-conns` every `--step-duration` until P95 exceeds `--max-latency`, error rate exceeds `--max-error-rate`, or `--max-conns` is reached.
5. **Swarm Mode (`--urls`, `--urls-file`, `--openapi`, `--postman`)**: Distributes workers across all target specs concurrently and produces both an overall summary and per-endpoint `SwarmReports`.

## Live TUI Graphs (`tui.go`)
`RenderTUIFrameWithGraphs` renders an 84-column, exact-border dashboard updated every 250ms:
- **Throughput & Load**: Active connections, total requests, current/avg RPS, bandwidth, error rate, and a live `2xx/3xx/4xx/5xx` mix bar.
- **RPS Time-Series**: 4-row × 29-column Unicode block-bar chart (`▁▂▃▄▅▆▇█`) with `max` / `mid` / `0` Y-axis scaling.
- **Latency & Distribution**: Live `Min`, `Avg`, `Max`, `P50`, `P95`, `P99` plus real-time `<10ms`, `10-100m`, and `>100ms` distribution bars.
- **P95 Latency Graph**: 4-row × 29-column P95 trend chart in milliseconds, color-coded green (`<50ms`), yellow (`50–250ms`), or red (`>=250ms`).
