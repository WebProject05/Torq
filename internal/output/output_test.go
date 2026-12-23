package output

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"torq/internal/config"
	"torq/internal/metrics"
)

func TestPrintTerminal(t *testing.T) {
	cfg := &config.Config{
		URL:         "http://example.com/api",
		Threads:     2,
		Connections: 10,
		Duration:    5 * time.Second,
		Rate:        500,
	}

	summary := &metrics.Summary{
		TotalRequests:  1000,
		Successful:     980,
		Failed:         20,
		Duration:       5 * time.Second,
		RequestsPerSec: 200.0,
		BytesRead:      1024000,
		BytesPerSec:    204800,
		Latency: metrics.LatencySummary{
			Min:    500 * time.Microsecond,
			Avg:    2 * time.Millisecond,
			Max:    50 * time.Millisecond,
			StdDev: 1 * time.Millisecond,
			P50:    1500 * time.Microsecond,
			P75:    2 * time.Millisecond,
			P90:    3 * time.Millisecond,
			P95:    5 * time.Millisecond,
			P99:    10 * time.Millisecond,
			P999:   30 * time.Millisecond,
		},
		Phases: metrics.LatencyPhaseSummary{
			DNS:     metrics.PhaseSummary{Min: 100 * time.Microsecond, Avg: 1 * time.Millisecond, Max: 5 * time.Millisecond},
			TCP:     metrics.PhaseSummary{Min: 200 * time.Microsecond, Avg: 2 * time.Millisecond, Max: 8 * time.Millisecond},
			TLS:     metrics.PhaseSummary{Min: 500 * time.Microsecond, Avg: 3 * time.Millisecond, Max: 10 * time.Millisecond},
			TTFB:    metrics.PhaseSummary{Min: 1 * time.Millisecond, Avg: 5 * time.Millisecond, Max: 25 * time.Millisecond},
			Content: metrics.PhaseSummary{Min: 100 * time.Microsecond, Avg: 1 * time.Millisecond, Max: 6 * time.Millisecond},
		},
		Connections: metrics.ConnectionSummary{
			TotalAttempts: 1000,
			Reused:        950,
			New:           50,
			ReusedPct:     95.0,
		},
		Transfer: metrics.TransferSummary{
			BytesSent:    150000,
			BytesRead:    1024000,
			TotalBytes:   1174000,
			UploadRate:   30000,
			DownloadRate: 204800,
			MinBodyBytes: 500,
			AvgBodyBytes: 1024,
			MaxBodyBytes: 2048,
		},
		Availability: metrics.AvailabilitySummary{
			SuccessRate: 98.0,
			ErrorRate:   2.0,
			Count2xx:    980,
			Count5xx:    20,
		},
		Stages: []metrics.StageSummary{
			{Name: "Stage 1", Duration: 2 * time.Second, Concurrency: "10", Requests: 400, RPS: 200.0, AvgLatency: 2 * time.Millisecond, P95Latency: 4 * time.Millisecond, Errors: 5},
			{Name: "Stage 2", Duration: 3 * time.Second, Concurrency: "20", Requests: 600, RPS: 200.0, AvgLatency: 2 * time.Millisecond, P95Latency: 5 * time.Millisecond, Errors: 15},
		},
		StatusCodes: map[int]int64{
			200: 980,
			500: 20,
		},
		Errors: map[string]int64{
			"Timeout": 20,
		},
		Diagnosis: &metrics.DiagnosisSummary{
			PrimaryBottleneck: "Server/Backend Bottleneck",
			Verdict:           "TTFB dominates latency.",
			Checks:            []string{"Availability healthy"},
		},
		Thresholds: &metrics.ThresholdSummary{
			Passed: false,
			Results: []metrics.ThresholdResult{
				{Rule: "p95<150ms", Metric: "p95", Operator: "<", Expected: "150ms", Actual: "5ms", Passed: true},
				{Rule: "rps>1000", Metric: "rps", Operator: ">", Expected: "1000.00", Actual: "200.00", Passed: false},
			},
		},
		Histogram: []metrics.LatencyBucket{
			{Label: "1-5ms", Count: 900, Pct: 90.0},
			{Label: "5-10ms", Count: 100, Pct: 10.0},
		},
		Comparison: &metrics.ComparisonSummary{
			BaselineFile: "baseline.json",
			Metrics: []metrics.ComparisonMetric{
				{Name: "Requests/sec", Baseline: "150.00", Current: "200.00", Delta: "+50.00 (+33.3%)", Improved: true},
			},
		},
	}

	out := PrintTerminal(cfg, summary)

	if !strings.Contains(out, "Running 5s test @ http://example.com/api") {
		t.Errorf("expected header text in terminal output")
	}
	if !strings.Contains(out, "Stage Progression:") {
		t.Errorf("expected Stage Progression section")
	}
	if !strings.Contains(out, "HTTP Lifecycle Phase Breakdown:") {
		t.Errorf("expected HTTP Lifecycle Phase Breakdown section")
	}
	if !strings.Contains(out, "Connection & Keep-Alive Health:") {
		t.Errorf("expected Connection & Keep-Alive Health section")
	}
	if !strings.Contains(out, "Data Transfer & Throughput:") {
		t.Errorf("expected Data Transfer & Throughput section")
	}
	if !strings.Contains(out, "Requests & Availability:") {
		t.Errorf("expected Requests & Availability section")
	}
	if !strings.Contains(out, "Success Rate:  98.00%") {
		t.Errorf("expected success rate formatting")
	}
	if !strings.Contains(out, "[200 OK]: 980") {
		t.Errorf("expected 200 OK status code formatting")
	}
	if !strings.Contains(out, "Timeout: 20") {
		t.Errorf("expected error breakdown in output")
	}
	if !strings.Contains(out, "Bottleneck Diagnosis:") || !strings.Contains(out, "Server/Backend Bottleneck") {
		t.Errorf("expected Bottleneck Diagnosis section in output")
	}
	if !strings.Contains(out, "SLA Thresholds:") || !strings.Contains(out, "[PASS]") || !strings.Contains(out, "[FAIL]") {
		t.Errorf("expected SLA Thresholds section in output")
	}
	if !strings.Contains(out, "Latency Distribution:") || !strings.Contains(out, "1-5ms") {
		t.Errorf("expected Latency Distribution histogram in output")
	}
	if !strings.Contains(out, "End-to-End [") || !strings.Contains(out, "█") {
		t.Errorf("expected graphical waterfall and percentile bars in output")
	}
	if !strings.Contains(out, "Baseline Comparison (vs baseline.json):") {
		t.Errorf("expected Baseline Comparison section in output")
	}
}

func TestPrintJSON(t *testing.T) {
	summary := &metrics.Summary{
		TotalRequests:  500,
		Successful:     500,
		Failed:         0,
		Duration:       2 * time.Second,
		RequestsPerSec: 250.0,
		BytesRead:      50000,
		BytesPerSec:    25000,
		Latency: metrics.LatencySummary{
			Min:    100 * time.Microsecond,
			Avg:    1 * time.Millisecond,
			Max:    10 * time.Millisecond,
			StdDev: 500 * time.Microsecond,
			P50:    800 * time.Microsecond,
			P75:    1200 * time.Microsecond,
			P90:    2 * time.Millisecond,
			P95:    3 * time.Millisecond,
			P99:    5 * time.Millisecond,
			P999:   8 * time.Millisecond,
		},
		StatusCodes: map[int]int64{
			200: 500,
		},
		Diagnosis: &metrics.DiagnosisSummary{
			PrimaryBottleneck: "Balanced / Healthy",
			Verdict:           "No dominant bottleneck.",
			Checks:            []string{"Availability healthy"},
		},
		Thresholds: &metrics.ThresholdSummary{
			Passed: true,
			Results: []metrics.ThresholdResult{
				{Rule: "p95<10ms", Metric: "p95", Operator: "<", Expected: "10ms", Actual: "3ms", Passed: true},
			},
		},
	}

	jsonStr, err := PrintJSON(summary)
	if err != nil {
		t.Fatalf("unexpected JSON error: %v", err)
	}

	var report JSONReport
	if err := json.Unmarshal([]byte(jsonStr), &report); err != nil {
		t.Fatalf("invalid JSON generated: %v", err)
	}

	if report.TotalRequests != 500 {
		t.Errorf("expected total_requests 500, got %d", report.TotalRequests)
	}
	if report.RequestsPerSec != 250.0 {
		t.Errorf("expected requests_per_sec 250.0, got %f", report.RequestsPerSec)
	}
	if report.LatencyMs["min"] <= 0 {
		t.Errorf("expected positive min latency in ms, got %f", report.LatencyMs["min"])
	}
	if report.Diagnosis == nil || report.Diagnosis.PrimaryBottleneck != "Balanced / Healthy" {
		t.Errorf("expected diagnosis in JSON report, got %+v", report.Diagnosis)
	}
	if report.Thresholds == nil || !report.Thresholds.Passed {
		t.Errorf("expected thresholds in JSON report, got %+v", report.Thresholds)
	}
}

func TestCompareBaseline(t *testing.T) {
	base := &metrics.Summary{
		RequestsPerSec: 1000,
		Latency: metrics.LatencySummary{
			Avg: 20 * time.Millisecond,
			P50: 15 * time.Millisecond,
			P95: 50 * time.Millisecond,
			P99: 80 * time.Millisecond,
		},
		Availability: metrics.AvailabilitySummary{ErrorRate: 1.0},
	}
	baseJSON, err := PrintJSON(base)
	if err != nil {
		t.Fatalf("failed to generate baseline JSON: %v", err)
	}

	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := os.WriteFile(path, []byte(baseJSON), 0644); err != nil {
		t.Fatalf("failed to write baseline file: %v", err)
	}

	current := &metrics.Summary{
		RequestsPerSec: 1200,
		Latency: metrics.LatencySummary{
			Avg: 15 * time.Millisecond,
			P50: 12 * time.Millisecond,
			P95: 40 * time.Millisecond,
			P99: 100 * time.Millisecond,
		},
		Availability: metrics.AvailabilitySummary{ErrorRate: 0.5},
	}

	comp, err := CompareBaseline(path, current)
	if err != nil {
		t.Fatalf("CompareBaseline() failed: %v", err)
	}
	if len(comp.Metrics) != 6 {
		t.Fatalf("expected 6 comparison metrics, got %d", len(comp.Metrics))
	}
	if !comp.Metrics[0].Improved {
		t.Errorf("expected RPS improvement, got %+v", comp.Metrics[0])
	}
	if comp.Metrics[4].Improved {
		t.Errorf("expected P99 regression, got %+v", comp.Metrics[4])
	}
}

func TestPrintMarkdownAndHTML(t *testing.T) {
	cfg := &config.Config{
		URL:         "https://api.example.com/v1",
		Method:      "GET",
		Threads:     2,
		Connections: 20,
		Duration:    10 * time.Second,
	}
	s := &metrics.Summary{
		TotalRequests:  200,
		Successful:     198,
		Failed:         2,
		RequestsPerSec: 20.0,
		Latency: metrics.LatencySummary{
			Min: 5 * time.Millisecond,
			Avg: 15 * time.Millisecond,
			P50: 12 * time.Millisecond,
			P95: 40 * time.Millisecond,
			P99: 60 * time.Millisecond,
			Max: 80 * time.Millisecond,
		},
		Availability: metrics.AvailabilitySummary{SuccessRate: 99.0, ErrorRate: 1.0},
		Analytics: &metrics.AnalyticsSummary{
			TailRatio:     5.0,
			JitterCVPct:   25.0,
			ApdexScore:    0.95,
			ApdexRating:   "Excellent",
			ApdexTargetMs: 100,
		},
		Histogram: []metrics.LatencyBucket{
			{Label: "10-25ms", Count: 180, Pct: 90.0, CumulPct: 90.0},
			{Label: "25-50ms", Count: 20, Pct: 10.0, CumulPct: 100.0},
		},
	}

	md := PrintMarkdown(cfg, s)
	for _, want := range []string{"## Torq Benchmark Report", "### Latency Percentiles", "### Latency Distribution", "Apdex"} {
		if !strings.Contains(md, want) {
			t.Errorf("expected %q in Markdown output", want)
		}
	}

	htmlDoc := PrintHTML(cfg, s)
	for _, want := range []string{"<!DOCTYPE html>", "Torq Benchmark Report", "Latency Percentiles", "Latency Distribution"} {
		if !strings.Contains(htmlDoc, want) {
			t.Errorf("expected %q in HTML output", want)
		}
	}

	// Verify separate per-URL reports in Terminal and JSON
	s.SwarmReports = []metrics.SwarmURLReport{
		{URL: "https://api.example.com/a", Summary: &metrics.Summary{TotalRequests: 100, RequestsPerSec: 10}},
		{URL: "https://api.example.com/b", Summary: &metrics.Summary{TotalRequests: 100, RequestsPerSec: 10}},
	}
	termOut := PrintTerminal(cfg, s)
	if !strings.Contains(termOut, "ENDPOINT REPORT [1/2]: https://api.example.com/a") ||
		!strings.Contains(termOut, "ENDPOINT REPORT [2/2]: https://api.example.com/b") {
		t.Errorf("expected separate endpoint reports in terminal output")
	}
	jsonOut, err := PrintJSON(s)
	if err != nil || !strings.Contains(jsonOut, `"swarm_reports"`) {
		t.Errorf("expected swarm_reports in JSON output, err=%v", err)
	}
}
