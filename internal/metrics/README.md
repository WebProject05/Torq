# `internal/metrics` — Aggregation, SRE Analytics & Bottleneck Diagnosis

`internal/metrics` collects raw per-request measurements and computes statistical summaries, SLA evaluations, and root-cause diagnostics.

## Files
- `collector.go`: Lock-free per-worker `Collector` storing latency samples, phase timings, status code counts, error maps, and socket reuse counters, merged once at the end of a run.
- `summary.go`: Computes `Summary` via `CalculateSummary()`:
  - **Percentiles**: `Min`, `Avg`, `Max`, `StdDev`, `P50`, `P75`, `P90`, `P95`, `P99`, `P99.9`.
  - **SRE Analytics (`AnalyticsSummary`)**: Apdex score (`T=100ms`), Tail Skew (`P99/P50`), and Jitter CV (`StdDev/Avg`).
  - **Histogram (`[]LatencyBucket`)**: Human-readable latency bins with share % and cumulative %.
  - **Automated Bottleneck Diagnosis (`DiagnosisSummary`)**: Classifies the run into `High Error Rate`, `DNS Bottleneck`, `Network/Handshake Bottleneck`, `Payload/Bandwidth Bottleneck`, `Server/Backend Bottleneck`, or `Balanced / Healthy`.
  - **Threshold Evaluation (`EvaluateThresholds`)**: Evaluates `--thresholds` rules against `Summary`.
