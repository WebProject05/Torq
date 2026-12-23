# `internal/config` — Configuration Schema

`internal/config/config.go` defines the core data structures shared across CLI, TUI, HTTP client, benchmark engine, and output formatters.

## Key Types
- **`Config`**: Holds target settings (`URL`, `URLs`, `Targets`, `Method`, `Headers`, `Body`), load parameters (`Threads`, `Connections`, `Duration`, `Warmup`, `Rate`, `RampUp`, `RampDown`), stage & step-load settings (`Stages`, `StepLoad`, `StepConns`, `StepDuration`, `MaxLatency`, `MaxErrorRate`, `MaxConns`), transport options (`Timeout`, `Insecure`, `DisableKeepAlives`), and output/gating options (`JSON`, `OutFile`, `CompareFile`, `Thresholds`, `TUI`).
- **`TargetSpec`**: Represents an individual endpoint in Swarm / OpenAPI / Postman runs (`Name`, `URL`, `Method`, `Headers`, `Body`).
- **`Stage`**: Represents a single ramp/steady stage (`Name`, `Duration`, `StartConns`, `EndConns`).
- **`ThresholdRule`**: Represents a parsed SLA rule (`Raw`, `Metric`, `Operator`, `ThresholdDur`, `ThresholdVal`).
