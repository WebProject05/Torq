# `internal/httpclient` — Connection Pooling & Phase Tracing

`internal/httpclient` constructs tuned `net/http.Client` instances and builds HTTP requests with fine-grained lifecycle timing.

## Files
- `client.go`: Builds `http.Transport` tuned for load testing (`MaxIdleConns`, `MaxIdleConnsPerHost`, Keep-Alive toggle, `InsecureSkipVerify` TLS toggle, and per-request timeout).
- `request.go`: Implements `Builder` and `TargetSpec` request construction:
  - Supports single-URL benchmarks and multi-target Swarm runs (`Targets()`, `BuildTargetWithContext`).
  - Automatically strips request bodies for `GET` and `HEAD` while preserving payloads for `POST`, `PUT`, `PATCH`, and `DELETE`.
  - Auto-sets `Content-Type: application/json` when a JSON payload is provided without an explicit `Content-Type` header.
  - Injects `net/http/httptrace.ClientTrace` hooks to measure exact **DNS**, **TCP**, **TLS**, **TTFB**, and **Content Download** durations plus connection reuse (`Reused`).
