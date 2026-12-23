package output

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"torq/internal/config"
	"torq/internal/metrics"
)

type styler struct {
	enabled bool
}

func newStyler(cfg *config.Config) styler {
	if cfg != nil && cfg.OutFile != "" {
		return styler{enabled: false}
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return styler{enabled: false}
	}
	fi, err := os.Stdout.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		return styler{enabled: false}
	}
	return styler{enabled: true}
}

func (st styler) wrap(code, text string) string {
	if !st.enabled {
		return text
	}
	return code + text + "\033[0m"
}

func (st styler) bold(text string) string   { return st.wrap("\033[1m", text) }
func (st styler) dim(text string) string    { return st.wrap("\033[2m", text) }
func (st styler) cyan(text string) string   { return st.wrap("\033[1;36m", text) }
func (st styler) green(text string) string  { return st.wrap("\033[1;32m", text) }
func (st styler) yellow(text string) string { return st.wrap("\033[1;33m", text) }
func (st styler) red(text string) string    { return st.wrap("\033[1;31m", text) }

// PrintTerminal formats the benchmark summary into a professional-grade analytics terminal report.
func PrintTerminal(cfg *config.Config, s *metrics.Summary) string {
	var b strings.Builder
	st := newStyler(cfg)

	const bannerW = 88
	method := cfg.Method
	if method == "" {
		method = "GET"
	}
	keepAlive := "Keep-Alive: ON"
	if cfg.DisableKeepAlives {
		keepAlive = "Keep-Alive: OFF"
	}

	// Executive Summary Banner
	b.WriteString("\n")
	b.WriteString(st.dim("╭─ ") + st.cyan("TORQ BENCHMARK ANALYTICS") + st.dim(" "+strings.Repeat("─", bannerW-29)+"╮") + "\n")
	b.WriteString(st.dim("│ ") + padTermVisible(fmt.Sprintf("%s %s", st.bold("Running"), fmt.Sprintf("%s test @ %s", cfg.Duration, cfg.URL)), bannerW-4) + st.dim(" │") + "\n")

	meta := fmt.Sprintf("%d thread(s) · %d connection(s) · %s · %s", cfg.Threads, cfg.Connections, method, keepAlive)
	if cfg.Rate > 0 {
		meta += fmt.Sprintf(" · rate %d/s", cfg.Rate)
	}
	if cfg.Warmup > 0 {
		meta += fmt.Sprintf(" · warmup %s", cfg.Warmup)
	}
	b.WriteString(st.dim("│ ") + padTermVisible(st.dim(meta), bannerW-4) + st.dim(" │") + "\n")
	b.WriteString(st.dim("├"+strings.Repeat("─", bannerW-2)+"┤") + "\n")

	errStyled := st.green(fmt.Sprintf("%.2f%% (%d err)", s.Availability.SuccessRate, s.Failed))
	if s.Failed > 0 {
		errStyled = st.red(fmt.Sprintf("%.2f%% (%d err)", s.Availability.SuccessRate, s.Failed))
	}
	kpiLine := fmt.Sprintf("RPS: %s  |  P95: %s  |  Avail: %s  |  DL: %s/s",
		st.bold(fmt.Sprintf("%.2f", s.RequestsPerSec)),
		st.bold(formatDuration(s.Latency.P95)),
		errStyled,
		formatBytes(int64(s.Transfer.DownloadRate)),
	)
	b.WriteString(st.dim("│ ") + padTermVisible(kpiLine, bannerW-4) + st.dim(" │") + "\n")

	if s.Analytics != nil {
		apdexStyled := st.green(fmt.Sprintf("%.2f (%s)", s.Analytics.ApdexScore, s.Analytics.ApdexRating))
		if s.Analytics.ApdexScore < 0.70 {
			apdexStyled = st.red(fmt.Sprintf("%.2f (%s)", s.Analytics.ApdexScore, s.Analytics.ApdexRating))
		} else if s.Analytics.ApdexScore < 0.85 {
			apdexStyled = st.yellow(fmt.Sprintf("%.2f (%s)", s.Analytics.ApdexScore, s.Analytics.ApdexRating))
		}
		apdexBar := renderColoredBar(st, s.Analytics.ApdexScore*100.0, 10, apdexBarColor(s.Analytics.ApdexScore))
		analyticsLine := fmt.Sprintf("Apdex (T=%dms): %s [%s]  |  Skew (P99/P50): %.1fx  |  Jitter: %.1f%%",
			s.Analytics.ApdexTargetMs, apdexStyled, apdexBar, s.Analytics.TailRatio, s.Analytics.JitterCVPct)
		b.WriteString(st.dim("│ ") + padTermVisible(analyticsLine, bannerW-4) + st.dim(" │") + "\n")
	}
	b.WriteString(st.dim("╰"+strings.Repeat("─", bannerW-2)+"╯") + "\n\n")

	// 1. Breakpoint Saturation Banner (if triggered or run)
	if s.Breakpoint != nil {
		b.WriteString("================================================================================\n")
		if s.Breakpoint.Triggered {
			b.WriteString("🚨 BREAKPOINT SATURATION DETECTED\n")
			b.WriteString(fmt.Sprintf("  Breaking Concurrency: %d connections\n", s.Breakpoint.BreakingConns))
			b.WriteString(fmt.Sprintf("  Throughput at Peak:   %.2f req/sec\n", s.Breakpoint.BreakingRPS))
			b.WriteString(fmt.Sprintf("  P95 Latency at Peak:  %s\n", formatDuration(s.Breakpoint.BreakingLatency)))
			b.WriteString(fmt.Sprintf("  Error Rate at Peak:   %.2f%%\n", s.Breakpoint.BreakingErrorRate))
			b.WriteString(fmt.Sprintf("  Trigger Reason:       %s\n", s.Breakpoint.Reason))
		} else {
			b.WriteString("✅ STEP-LOAD COMPLETED WITHOUT SATURATION (Max ceiling reached)\n")
		}
		b.WriteString("================================================================================\n\n")
	}

	// 2. Stage Progression Table (if multi-stage test)
	if len(s.Stages) > 0 {
		maxStageRPS := 0.0
		for _, stage := range s.Stages {
			if stage.RPS > maxStageRPS {
				maxStageRPS = stage.RPS
			}
		}
		b.WriteString(st.cyan("Stage Progression:") + "\n")
		b.WriteString(fmt.Sprintf("  %-24s %-8s %-10s %-8s %-10s %-10s %-10s %-6s %s\n",
			"Stage", "Dur", "Conns", "Reqs", "RPS", "Avg", "P95", "Errs", "Throughput"))
		b.WriteString(st.dim(fmt.Sprintf("  %s", strings.Repeat("─", 108))) + "\n")
		for _, stage := range s.Stages {
			pct := 0.0
			if maxStageRPS > 0 {
				pct = (stage.RPS / maxStageRPS) * 100.0
			}
			b.WriteString(fmt.Sprintf("  %-24s %-8s %-10s %-8d %-10.2f %-10s %-10s %-6d %s\n",
				stage.Name, stage.Duration.Round(time.Millisecond), stage.Concurrency, stage.Requests, stage.RPS,
				formatDuration(stage.AvgLatency), formatDuration(stage.P95Latency), stage.Errors, st.cyan(renderBar(pct, 12))))
		}
		b.WriteString("\n")
	}

	// 2b. Swarm URL Breakdown (if multiple URLs tested concurrently)
	if len(s.Swarm) > 0 {
		b.WriteString(st.cyan("Swarm URL Breakdown:") + "\n")
		b.WriteString(fmt.Sprintf("  %-38s %-9s %-10s %-11s %-11s %-11s %s\n",
			"URL", "Requests", "RPS", "Avg", "Min", "Max", "Errors"))
		b.WriteString(st.dim(fmt.Sprintf("  %s", strings.Repeat("-", 106))) + "\n")
		for _, u := range s.Swarm {
			label := u.URL
			if len(label) > 36 {
				label = label[:33] + "..."
			}
			errStr := fmt.Sprintf("%d (%.1f%%)", u.Failed, u.ErrorRate)
			b.WriteString(fmt.Sprintf("  %-38s %-9d %-10.2f %-11s %-11s %-11s %s\n",
				label, u.Requests, u.RPS, formatDuration(u.AvgLatency),
				formatDuration(u.MinLatency), formatDuration(u.MaxLatency), errStr))
		}
		b.WriteString("\n")
	}

	// 3. Latency Statistics & Visual Percentile Curve
	b.WriteString(st.cyan("Latency:") + "\n")
	maxCurve := float64(s.Latency.P999.Nanoseconds())
	if maxCurve <= 0 {
		maxCurve = float64(s.Latency.Max.Nanoseconds())
	}
	curveBar := func(d time.Duration, colorFn func(string) string) string {
		if maxCurve <= 0 || d <= 0 {
			return st.dim(strings.Repeat("░", 22))
		}
		pct := (float64(d.Nanoseconds()) / maxCurve) * 100.0
		return colorFn(renderBar(pct, 22))
	}
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n", "Min:", formatDuration(s.Latency.Min), "50% (P50):", formatDuration(s.Latency.P50), curveBar(s.Latency.P50, st.green)))
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n", "Avg:", formatDuration(s.Latency.Avg), "75% (P75):", formatDuration(s.Latency.P75), curveBar(s.Latency.P75, st.green)))
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n", "Max:", formatDuration(s.Latency.Max), "90% (P90):", formatDuration(s.Latency.P90), curveBar(s.Latency.P90, st.cyan)))
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n", "StdDev:", formatDuration(s.Latency.StdDev), "95% (P95):", formatDuration(s.Latency.P95), curveBar(s.Latency.P95, st.yellow)))
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n", "", "", "99% (P99):", formatDuration(s.Latency.P99), curveBar(s.Latency.P99, st.red)))
	b.WriteString(fmt.Sprintf("  %-10s %-14s  %-11s %-12s %s\n\n", "", "", "99.9%:", formatDuration(s.Latency.P999), curveBar(s.Latency.P999, st.red)))

	// 4. Latency Distribution Histogram
	if len(s.Histogram) > 0 {
		peakIdx := 0
		for i, bin := range s.Histogram {
			if bin.Pct > s.Histogram[peakIdx].Pct {
				peakIdx = i
			}
		}
		b.WriteString(st.cyan("Latency Distribution:") + "\n")
		b.WriteString(fmt.Sprintf("  %-10s %-24s  %6s  %6s  %s\n", "Bucket", "Distribution", "Share", "Cumul", "Count"))
		b.WriteString(st.dim(fmt.Sprintf("  %s", strings.Repeat("─", 66))) + "\n")
		for i, bin := range s.Histogram {
			colorFn := st.cyan
			if i == peakIdx {
				colorFn = st.green
			} else if bin.CumulPct >= 95.0 && bin.Pct > 0 {
				colorFn = st.yellow
			}
			bar := colorFn(renderBar(bin.Pct, 22))
			marker := " "
			if i == peakIdx {
				marker = st.green("*")
			}
			b.WriteString(fmt.Sprintf("  %-10s [%s]%s %5.1f%%  %5.1f%%  (%d)\n",
				bin.Label, bar, marker, bin.Pct, bin.CumulPct, bin.Count))
		}
		b.WriteString("\n")
	}

	// 5. HTTP Timing Lifecycle Phase Breakdown (Waterfall + End-to-End Bar)
	if s.Phases.TTFB.Avg > 0 || s.Phases.DNS.Avg > 0 || s.Phases.TCP.Avg > 0 {
		totalPhase := s.Phases.DNS.Avg + s.Phases.TCP.Avg + s.Phases.TLS.Avg + s.Phases.TTFB.Avg + s.Phases.Content.Avg
		shareStr := func(d time.Duration, colorFn func(string) string) string {
			if totalPhase <= 0 {
				return ""
			}
			pct := (float64(d) / float64(totalPhase)) * 100.0
			return fmt.Sprintf("%5.1f%%  %s", pct, colorFn(renderBar(pct, 16)))
		}

		b.WriteString(st.cyan("HTTP Lifecycle Phase Breakdown:") + "\n")
		if totalPhase > 0 {
			stacked := renderPhaseWaterfallBar(st, s.Phases, totalPhase, 42)
			b.WriteString(fmt.Sprintf("  End-to-End [%s] %s\n", stacked, formatDuration(totalPhase)))
		}
		b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "Phase", "Avg", "Min", "Max", "Share"))
		b.WriteString(st.dim(fmt.Sprintf("  %s", strings.Repeat("─", 92))) + "\n")
		if s.Phases.DNS.Avg > 0 {
			b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "DNS Lookup:",
				formatDuration(s.Phases.DNS.Avg), formatDuration(s.Phases.DNS.Min), formatDuration(s.Phases.DNS.Max), shareStr(s.Phases.DNS.Avg, st.cyan)))
		}
		if s.Phases.TCP.Avg > 0 {
			b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "TCP Connect:",
				formatDuration(s.Phases.TCP.Avg), formatDuration(s.Phases.TCP.Min), formatDuration(s.Phases.TCP.Max), shareStr(s.Phases.TCP.Avg, st.cyan)))
		}
		if s.Phases.TLS.Avg > 0 {
			b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "TLS Handshake:",
				formatDuration(s.Phases.TLS.Avg), formatDuration(s.Phases.TLS.Min), formatDuration(s.Phases.TLS.Max), shareStr(s.Phases.TLS.Avg, st.yellow)))
		}
		if s.Phases.TTFB.Avg > 0 {
			b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "Server Processing (TTFB):",
				formatDuration(s.Phases.TTFB.Avg), formatDuration(s.Phases.TTFB.Min), formatDuration(s.Phases.TTFB.Max), shareStr(s.Phases.TTFB.Avg, st.green)))
		}
		if s.Phases.Content.Avg > 0 {
			b.WriteString(fmt.Sprintf("  %-26s %-14s %-14s %-14s %s\n", "Content Download:",
				formatDuration(s.Phases.Content.Avg), formatDuration(s.Phases.Content.Min), formatDuration(s.Phases.Content.Max), shareStr(s.Phases.Content.Avg, st.yellow)))
		}
		b.WriteString("\n")
	}

	// 6. Connection & Transport Health
	if s.Connections.TotalAttempts > 0 {
		reuseColor := st.green
		if s.Connections.ReusedPct < 80 {
			reuseColor = st.yellow
		}
		b.WriteString(st.cyan("Connection & Keep-Alive Health:") + "\n")
		b.WriteString(fmt.Sprintf("  Reuse Rate:     %.2f%%  [%s]\n", s.Connections.ReusedPct, reuseColor(renderBar(s.Connections.ReusedPct, 20))))
		b.WriteString(fmt.Sprintf("  Reused Sockets: %d\n", s.Connections.Reused))
		b.WriteString(fmt.Sprintf("  New Sockets:    %d\n", s.Connections.New))
		b.WriteString(fmt.Sprintf("  Total Attempts: %d\n\n", s.Connections.TotalAttempts))
	}

	// 7. Bidirectional Throughput
	b.WriteString(st.cyan("Data Transfer & Throughput:") + "\n")
	b.WriteString(fmt.Sprintf("  Requests/sec:   %.2f\n", s.RequestsPerSec))
	b.WriteString(fmt.Sprintf("  Download Rate:  %s/s (Total: %s)\n",
		formatBytes(int64(s.Transfer.DownloadRate)), formatBytes(s.Transfer.BytesRead)))
	if s.Transfer.BytesSent > 0 {
		b.WriteString(fmt.Sprintf("  Upload Rate:    %s/s (Total: %s)\n",
			formatBytes(int64(s.Transfer.UploadRate)), formatBytes(s.Transfer.BytesSent)))
		b.WriteString(fmt.Sprintf("  Total Traffic:  %s\n", formatBytes(s.Transfer.TotalBytes)))
	}
	if s.Transfer.MaxBodyBytes > 0 {
		b.WriteString(fmt.Sprintf("  Payload Size:   Min: %s | Avg: %s | Max: %s\n",
			formatBytes(s.Transfer.MinBodyBytes), formatBytes(s.Transfer.AvgBodyBytes), formatBytes(s.Transfer.MaxBodyBytes)))
	}
	b.WriteString("\n")

	// 8. Requests & Availability
	b.WriteString(st.cyan("Requests & Availability:") + "\n")
	b.WriteString(fmt.Sprintf("  Total:          %d\n", s.TotalRequests))
	b.WriteString(fmt.Sprintf("  Success Rate:  %.2f%% (%d successful)  [%s]\n",
		s.Availability.SuccessRate, s.Successful, renderStatusMixBar(st, s.Availability, 20)))
	b.WriteString(fmt.Sprintf("  Error Rate:     %.2f%% (%d failed)\n", s.Availability.ErrorRate, s.Failed))
	b.WriteString(fmt.Sprintf("  Status Classes: 2xx: %d | 3xx: %d | 4xx: %d | 5xx: %d\n\n",
		s.Availability.Count2xx, s.Availability.Count3xx, s.Availability.Count4xx, s.Availability.Count5xx))

	// 9. Status Codes
	if len(s.StatusCodes) > 0 {
		b.WriteString(st.cyan("Status Codes:") + "\n")
		var codes []int
		for code := range s.StatusCodes {
			codes = append(codes, code)
		}
		sort.Ints(codes)

		for _, code := range codes {
			statusText := http.StatusText(code)
			if statusText != "" {
				b.WriteString(fmt.Sprintf("  [%d %s]: %d\n", code, statusText, s.StatusCodes[code]))
			} else {
				b.WriteString(fmt.Sprintf("  [%d]: %d\n", code, s.StatusCodes[code]))
			}
		}
		b.WriteString("\n")
	}

	// 10. Errors
	if len(s.Errors) > 0 {
		b.WriteString(st.red("Error Breakdown:") + "\n")
		var errTypes []string
		for errType := range s.Errors {
			errTypes = append(errTypes, errType)
		}
		sort.Strings(errTypes)

		for _, errType := range errTypes {
			b.WriteString(fmt.Sprintf("  %s: %d\n", errType, s.Errors[errType]))
		}
		b.WriteString("\n")
	}

	// 11. Automated Bottleneck Diagnosis
	if s.Diagnosis != nil {
		b.WriteString(st.cyan("Bottleneck Diagnosis:") + "\n")
		primaryStyled := st.yellow(s.Diagnosis.PrimaryBottleneck)
		switch s.Diagnosis.PrimaryBottleneck {
		case "Balanced / Healthy":
			primaryStyled = st.green(s.Diagnosis.PrimaryBottleneck)
		case "High Error Rate":
			primaryStyled = st.red(s.Diagnosis.PrimaryBottleneck)
		}
		b.WriteString(fmt.Sprintf("  Primary: %s\n", primaryStyled))
		b.WriteString(fmt.Sprintf("  Verdict: %s\n", s.Diagnosis.Verdict))
		for _, chk := range s.Diagnosis.Checks {
			b.WriteString(fmt.Sprintf("  - %s\n", chk))
		}
		b.WriteString("\n")
	}

	// 12. SLA Threshold Gating Results
	if s.Thresholds != nil {
		b.WriteString(st.cyan("SLA Thresholds:") + "\n")
		for _, res := range s.Thresholds.Results {
			badge := st.green("[PASS]")
			if !res.Passed {
				badge = st.red("[FAIL]")
			}
			b.WriteString(fmt.Sprintf("  %s %-14s actual=%-12s expected %s %s\n",
				badge, res.Metric, res.Actual, res.Operator, res.Expected))
		}
		if s.Thresholds.Passed {
			b.WriteString("  " + st.green("Result: ALL THRESHOLDS PASSED") + "\n\n")
		} else {
			b.WriteString("  " + st.red("Result: SLA THRESHOLD(S) FAILED") + "\n\n")
		}
	}

	// 13. Baseline Comparison
	if s.Comparison != nil {
		b.WriteString(st.cyan(fmt.Sprintf("Baseline Comparison (vs %s):", s.Comparison.BaselineFile)) + "\n")
		b.WriteString(fmt.Sprintf("  %-15s %-14s %-14s %s\n", "Metric", "Baseline", "Current", "Delta"))
		b.WriteString(st.dim(fmt.Sprintf("  %s", strings.Repeat("-", 66))) + "\n")
		for _, m := range s.Comparison.Metrics {
			deltaStyled := st.dim(m.Delta)
			if !m.Neutral {
				if m.Improved {
					deltaStyled = st.green(m.Delta)
				} else {
					deltaStyled = st.red(m.Delta)
				}
			}
			b.WriteString(fmt.Sprintf("  %-15s %-14s %-14s %s\n", m.Name, m.Baseline, m.Current, deltaStyled))
		}
		b.WriteString("\n")
	}

	// 14. Separate Full Report for Each Swarm URL
	if len(s.SwarmReports) > 0 {
		for i, r := range s.SwarmReports {
			b.WriteString(st.dim(strings.Repeat("═", 88)) + "\n")
			b.WriteString(st.cyan(fmt.Sprintf("ENDPOINT REPORT [%d/%d]: %s", i+1, len(s.SwarmReports), r.URL)) + "\n")
			b.WriteString(st.dim(strings.Repeat("═", 88)) + "\n")
			subCfg := *cfg
			subCfg.URL = r.URL
			subCfg.URLs = nil
			b.WriteString(PrintTerminal(&subCfg, r.Summary))
		}
	}

	return b.String()
}

func padTermVisible(s string, width int) string {
	vis := 0
	inEsc := false
	for _, r := range s {
		if inEsc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		if r == '\033' {
			inEsc = true
			continue
		}
		vis++
	}
	if vis >= width {
		return s
	}
	return s + strings.Repeat(" ", width-vis)
}

func renderBar(pct float64, width int) string {
	if width <= 0 {
		return ""
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int((pct / 100.0) * float64(width))
	if filled == 0 && pct > 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func formatDuration(d time.Duration) string {
	if d == 0 {
		return "0s"
	}
	if d < time.Millisecond {
		return fmt.Sprintf("%.2fµs", float64(d.Nanoseconds())/1000.0)
	}
	if d < time.Second {
		return fmt.Sprintf("%.2fms", float64(d.Nanoseconds())/1000000.0)
	}
	return fmt.Sprintf("%.3fs", d.Seconds())
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func apdexBarColor(score float64) func(string) string {
	return nil
}

func renderColoredBar(st styler, pct float64, width int, _ func(string) string) string {
	bar := renderBar(pct, width)
	if pct >= 85 {
		return st.green(bar)
	}
	if pct >= 70 {
		return st.yellow(bar)
	}
	return st.red(bar)
}

func renderPhaseWaterfallBar(st styler, p metrics.LatencyPhaseSummary, total time.Duration, width int) string {
	if total <= 0 || width <= 0 {
		return strings.Repeat("░", width)
	}
	phases := []struct {
		dur   time.Duration
		color func(string) string
	}{
		{p.DNS.Avg, st.cyan},
		{p.TCP.Avg, st.cyan},
		{p.TLS.Avg, st.yellow},
		{p.TTFB.Avg, st.green},
		{p.Content.Avg, st.yellow},
	}
	used := 0
	var b strings.Builder
	for i, ph := range phases {
		if ph.dur <= 0 {
			continue
		}
		cols := int((float64(ph.dur) / float64(total)) * float64(width))
		if cols == 0 {
			cols = 1
		}
		if used+cols > width {
			cols = width - used
		}
		if i == len(phases)-1 && used+cols < width {
			cols = width - used
		}
		if cols > 0 {
			b.WriteString(ph.color(strings.Repeat("█", cols)))
			used += cols
		}
	}
	if used < width {
		b.WriteString(st.dim(strings.Repeat("░", width-used)))
	}
	return b.String()
}

func renderStatusMixBar(st styler, a metrics.AvailabilitySummary, width int) string {
	tot := a.Count2xx + a.Count3xx + a.Count4xx + a.Count5xx
	if tot <= 0 || width <= 0 {
		return st.dim(strings.Repeat("░", width))
	}
	parts := []struct {
		cnt   int64
		color func(string) string
	}{
		{a.Count2xx, st.green},
		{a.Count3xx, st.cyan},
		{a.Count4xx, st.yellow},
		{a.Count5xx, st.red},
	}
	used := 0
	var b strings.Builder
	for _, pt := range parts {
		if pt.cnt <= 0 {
			continue
		}
		cols := int((float64(pt.cnt) / float64(tot)) * float64(width))
		if cols == 0 {
			cols = 1
		}
		if used+cols > width {
			cols = width - used
		}
		if cols > 0 {
			b.WriteString(pt.color(strings.Repeat("█", cols)))
			used += cols
		}
	}
	if used < width {
		b.WriteString(st.dim(strings.Repeat("░", width-used)))
	}
	return b.String()
}
