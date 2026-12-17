package output

import (
	"fmt"
	"html"
	"strings"

	"torq/internal/config"
	"torq/internal/metrics"
)

// PrintMarkdown formats the benchmark summary as a GitHub/PR-ready Markdown report.
func PrintMarkdown(cfg *config.Config, s *metrics.Summary) string {
	var b strings.Builder

	method := cfg.Method
	if method == "" {
		method = "GET"
	}

	b.WriteString(fmt.Sprintf("## Torq Benchmark Report — `%s %s`\n\n", method, cfg.URL))
	b.WriteString(fmt.Sprintf("- **Config:** `%d` threads · `%d` connections · `%s` duration\n", cfg.Threads, cfg.Connections, cfg.Duration))
	b.WriteString(fmt.Sprintf("- **Throughput:** `%.2f req/s` (`%d` total, `%d` failed)\n", s.RequestsPerSec, s.TotalRequests, s.Failed))
	b.WriteString(fmt.Sprintf("- **Availability:** `%.2f%%` success (`%.2f%%` error)\n", s.Availability.SuccessRate, s.Availability.ErrorRate))
	if s.Analytics != nil {
		b.WriteString(fmt.Sprintf("- **Apdex (T=%dms):** `%.2f` (%s) · **Tail Skew (P99/P50):** `%.1fx` · **Jitter (CV):** `%.1f%%`\n",
			s.Analytics.ApdexTargetMs, s.Analytics.ApdexScore, s.Analytics.ApdexRating, s.Analytics.TailRatio, s.Analytics.JitterCVPct))
	}
	b.WriteString("\n### Latency Percentiles\n\n")
	b.WriteString("| Min | Avg | P50 | P90 | P95 | P99 | P99.9 | Max |\n")
	b.WriteString("| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |\n")
	b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s |\n\n",
		formatDuration(s.Latency.Min), formatDuration(s.Latency.Avg),
		formatDuration(s.Latency.P50), formatDuration(s.Latency.P90),
		formatDuration(s.Latency.P95), formatDuration(s.Latency.P99),
		formatDuration(s.Latency.P999), formatDuration(s.Latency.Max),
	))

	if len(s.Histogram) > 0 {
		b.WriteString("### Latency Distribution\n\n")
		b.WriteString("| Bucket | Share | Cumul | Count |\n")
		b.WriteString("| :--- | ---: | ---: | ---: |\n")
		for _, bin := range s.Histogram {
			b.WriteString(fmt.Sprintf("| `%s` | %.1f%% | %.1f%% | %d |\n", bin.Label, bin.Pct, bin.CumulPct, bin.Count))
		}
		b.WriteString("\n")
	}

	if len(s.Swarm) > 0 {
		b.WriteString("### Swarm URL Breakdown\n\n")
		b.WriteString("| URL | Requests | RPS | Avg Latency | Error Rate |\n")
		b.WriteString("| :--- | ---: | ---: | ---: | ---: |\n")
		for _, u := range s.Swarm {
			b.WriteString(fmt.Sprintf("| `%s` | %d | %.2f | %s | %.2f%% |\n",
				u.URL, u.Requests, u.RPS, formatDuration(u.AvgLatency), u.ErrorRate))
		}
		b.WriteString("\n")
	}

	if s.Diagnosis != nil {
		b.WriteString("### Bottleneck Diagnosis\n\n")
		b.WriteString(fmt.Sprintf("- **Primary:** %s\n", s.Diagnosis.PrimaryBottleneck))
		b.WriteString(fmt.Sprintf("- **Verdict:** %s\n\n", s.Diagnosis.Verdict))
	}

	if s.Thresholds != nil {
		b.WriteString("### SLA Thresholds\n\n")
		b.WriteString("| Status | Metric | Actual | Expected |\n")
		b.WriteString("| :--- | :--- | :--- | :--- |\n")
		for _, r := range s.Thresholds.Results {
			status := "PASS"
			if !r.Passed {
				status = "FAIL"
			}
			b.WriteString(fmt.Sprintf("| **%s** | `%s` | `%s` | `%s %s` |\n", status, r.Metric, r.Actual, r.Operator, r.Expected))
		}
		b.WriteString("\n")
	}

	if s.Comparison != nil {
		b.WriteString(fmt.Sprintf("### Baseline Comparison (vs `%s`)\n\n", s.Comparison.BaselineFile))
		b.WriteString("| Metric | Baseline | Current | Delta |\n")
		b.WriteString("| :--- | :--- | :--- | :--- |\n")
		for _, m := range s.Comparison.Metrics {
			b.WriteString(fmt.Sprintf("| %s | %s | %s | %s |\n", m.Name, m.Baseline, m.Current, m.Delta))
		}
		b.WriteString("\n")
	}

	if len(s.SwarmReports) > 0 {
		for _, sr := range s.SwarmReports {
			b.WriteString("---\n\n")
			subCfg := *cfg
			subCfg.URL = sr.URL
			subCfg.URLs = nil
			b.WriteString(PrintMarkdown(&subCfg, sr.Summary))
		}
	}

	return b.String()
}

// PrintHTML generates a self-contained single-file dark-mode HTML analytics report.
func PrintHTML(cfg *config.Config, s *metrics.Summary) string {
	method := cfg.Method
	if method == "" {
		method = "GET"
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Torq Benchmark Report</title><style>
body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#0d1117;color:#e6edf3;margin:0;padding:32px;line-height:1.5}
.wrap{max-width:980px;margin:0 auto}
h1{font-size:22px;margin:0 0 6px;color:#58a6ff}
.sub{color:#8b949e;font-size:14px;margin-bottom:24px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:14px;margin-bottom:24px}
.card{background:#161b22;border:1px solid #30363d;border-radius:8px;padding:16px}
.k{color:#8b949e;font-size:12px;text-transform:uppercase;letter-spacing:.05em}
.v{font-size:22px;font-weight:700;margin-top:4px}
.ok{color:#3fb950}.warn{color:#d29922}.bad{color:#f85149}
table{width:100%;border-collapse:collapse;margin-bottom:24px;background:#161b22;border:1px solid #30363d;border-radius:8px;overflow:hidden}
th,td{padding:10px 14px;border-bottom:1px solid #21262d;text-align:left;font-size:14px}
th{color:#8b949e;font-weight:600;background:#0d1117}
.bar-bg{background:#21262d;height:10px;border-radius:5px;width:160px;display:inline-block;vertical-align:middle}
.bar{background:#58a6ff;height:10px;border-radius:5px}
h2{font-size:16px;margin:20px 0 10px;color:#e6edf3}
</style></head><body><div class="wrap">`)

	b.WriteString(fmt.Sprintf(`<h1>Torq Benchmark Report</h1><div class="sub">%s %s · %d threads · %d connections · %s</div>`,
		html.EscapeString(method), html.EscapeString(cfg.URL), cfg.Threads, cfg.Connections, html.EscapeString(cfg.Duration.String())))

	availClass := "ok"
	if s.Failed > 0 {
		availClass = "bad"
	}
	b.WriteString(`<div class="grid">`)
	b.WriteString(fmt.Sprintf(`<div class="card"><div class="k">Requests / sec</div><div class="v">%.2f</div></div>`, s.RequestsPerSec))
	b.WriteString(fmt.Sprintf(`<div class="card"><div class="k">P95 Latency</div><div class="v">%s</div></div>`, html.EscapeString(formatDuration(s.Latency.P95))))
	b.WriteString(fmt.Sprintf(`<div class="card"><div class="k">Availability</div><div class="v %s">%.2f%%</div></div>`, availClass, s.Availability.SuccessRate))
	if s.Analytics != nil {
		b.WriteString(fmt.Sprintf(`<div class="card"><div class="k">Apdex (T=%dms)</div><div class="v">%.2f <span style="font-size:13px;color:#8b949e">(%s)</span></div></div>`,
			s.Analytics.ApdexTargetMs, s.Analytics.ApdexScore, html.EscapeString(s.Analytics.ApdexRating)))
	}
	b.WriteString(`</div>`)

	b.WriteString(`<h2>Latency Percentiles</h2><table><tr><th>Min</th><th>Avg</th><th>P50</th><th>P90</th><th>P95</th><th>P99</th><th>P99.9</th><th>Max</th></tr>`)
	b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr></table>`,
		html.EscapeString(formatDuration(s.Latency.Min)), html.EscapeString(formatDuration(s.Latency.Avg)),
		html.EscapeString(formatDuration(s.Latency.P50)), html.EscapeString(formatDuration(s.Latency.P90)),
		html.EscapeString(formatDuration(s.Latency.P95)), html.EscapeString(formatDuration(s.Latency.P99)),
		html.EscapeString(formatDuration(s.Latency.P999)), html.EscapeString(formatDuration(s.Latency.Max)),
	))

	if len(s.Histogram) > 0 {
		b.WriteString(`<h2>Latency Distribution</h2><table><tr><th>Bucket</th><th>Distribution</th><th>Share</th><th>Cumul</th><th>Count</th></tr>`)
		for _, bin := range s.Histogram {
			b.WriteString(fmt.Sprintf(`<tr><td>%s</td><td><div class="bar-bg"><div class="bar" style="width:%.1f%%"></div></div></td><td>%.1f%%</td><td>%.1f%%</td><td>%d</td></tr>`,
				html.EscapeString(bin.Label), bin.Pct, bin.Pct, bin.CumulPct, bin.Count))
		}
		b.WriteString(`</table>`)
	}

	if len(s.Swarm) > 0 {
		b.WriteString("### Swarm URL Breakdown\n\n")
		b.WriteString("| URL | Requests | RPS | Avg Latency | Error Rate |\n")
		b.WriteString("| :--- | ---: | ---: | ---: | ---: |\n")
		for _, u := range s.Swarm {
			b.WriteString(fmt.Sprintf("| `%s` | %d | %.2f | %s | %.2f%% |\n",
				u.URL, u.Requests, u.RPS, formatDuration(u.AvgLatency), u.ErrorRate))
		}
		b.WriteString("\n")
	}

	if s.Diagnosis != nil {
		b.WriteString(fmt.Sprintf(`<h2>Bottleneck Diagnosis</h2><div class="card"><strong>%s</strong><div class="sub" style="margin:6px 0 0">%s</div></div>`,
			html.EscapeString(s.Diagnosis.PrimaryBottleneck), html.EscapeString(s.Diagnosis.Verdict)))
	}

	if s.Thresholds != nil {
		b.WriteString(`<h2>SLA Thresholds</h2><table><tr><th>Status</th><th>Metric</th><th>Actual</th><th>Expected</th></tr>`)
		for _, r := range s.Thresholds.Results {
			cls, lbl := "ok", "PASS"
			if !r.Passed {
				cls, lbl = "bad", "FAIL"
			}
			b.WriteString(fmt.Sprintf(`<tr><td class="%s"><strong>%s</strong></td><td>%s</td><td>%s</td><td>%s %s</td></tr>`,
				cls, lbl, html.EscapeString(r.Metric), html.EscapeString(r.Actual), html.EscapeString(r.Operator), html.EscapeString(r.Expected)))
		}
		b.WriteString(`</table>`)
	}

	if len(s.SwarmReports) > 0 {
		b.WriteString(`<h2>Per-Endpoint Reports</h2>`)
		for _, sr := range s.SwarmReports {
			diag := ""
			if sr.Summary.Diagnosis != nil {
				diag = fmt.Sprintf(" · %s", html.EscapeString(sr.Summary.Diagnosis.PrimaryBottleneck))
			}
			b.WriteString(fmt.Sprintf(`<div class="card" style="margin-bottom:14px"><strong>%s</strong><div class="sub" style="margin:4px 0 8px">%.2f req/s · P50 %s · P95 %s · P99 %s · Err %.2f%%%s</div></div>`,
				html.EscapeString(sr.URL), sr.Summary.RequestsPerSec,
				html.EscapeString(formatDuration(sr.Summary.Latency.P50)),
				html.EscapeString(formatDuration(sr.Summary.Latency.P95)),
				html.EscapeString(formatDuration(sr.Summary.Latency.P99)),
				sr.Summary.Availability.ErrorRate, diag))
		}
	}

	b.WriteString(`</div></body></html>`)
	return b.String()
}
