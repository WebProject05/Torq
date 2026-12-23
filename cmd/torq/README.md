# `cmd/torq` — Binary Entrypoint

`cmd/torq/main.go` is the executable entrypoint for Torq.

## Responsibilities
- Configures `GOMAXPROCS` when `--cpus` is set.
- Parses CLI flags and optional `--config` profile via `internal/cli`.
- Handles `--help` and `--version` early exits.
- Launches either:
  - **Interactive TUI** (`tui.Run`) when `--tui` is set.
  - **Headless Benchmark** (`benchmark.Run`) otherwise.
- Evaluates `--compare` baseline diffs and `--thresholds` SLA rules.
- Writes reports in Terminal or JSON format (`--json`) to `stdout` or `--out <file>`.
- Handles `SIGINT` / `SIGTERM` gracefully so partial metrics are still summarized and printed.

## Exit Codes
| Code | Meaning |
| :---: | :--- |
| `0` | Benchmark completed and all SLA thresholds (if any) passed. |
| `1` | One or more `--thresholds` SLA rules failed, or an output/compare error occurred. |
| `2` | Invalid CLI flags, missing target URL, or invalid configuration. |
