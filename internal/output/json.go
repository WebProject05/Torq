package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"time"

	"torq/internal/metrics"
)

// JSONPhaseDetails holds timing for an HTTP lifecycle phase in milliseconds.
type JSONPhaseDetails struct {
	MinMs float64 `json:"min_ms"`
	AvgMs float64 `json:"avg_ms"`
	MaxMs float64 `json:"max_ms"`
}

// JSONReport represents the structured machine-readable benchmark report with extended telemetry.
type JSONReport struct {
	TotalRequests   int64              `json:"total_requests"`
	Successful      int64              `json:"successful"`
	Failed          int64              `json:"failed"`
	DurationSec     float64            `json:"duration_seconds"`
	RequestsPerSec  float64            `json:"requests_per_sec"`
	LatencyMs       map[string]float64 `json:"latency_ms"`
	LatencyReadable map[string]string  `json:"latency_readable"`

	// HTTP Timing Lifecycle Phases
	Phases map[string]JSONPhaseDetails `json:"phases_ms"`

	// Connection Health & Keep-Alive
	Connections metrics.ConnectionSummary `json:"connections"`

	// Data Transfer & Throughput
	Transfer struct {
		BytesSent       int64   `json:"bytes_sent"`
		BytesRead       int64   `json:"bytes_read"`
		TotalBytes      int64   `json:"total_bytes"`
		UploadRate      float64 `json:"upload_bytes_per_sec"`
		DownloadRate    float64 `json:"download_bytes_per_sec"`
		UploadRateFmt   string  `json:"upload_rate"`
		DownloadRateFmt string  `json:"download_rate"`
		MinBodyBytes    int64   `json:"min_body_bytes"`
		AvgBodyBytes    int64   `json:"avg_body_bytes"`
		MaxBodyBytes    int64   `json:"max_body_bytes"`
	} `json:"transfer"`

	// Availability & Status Classes
	Availability metrics.AvailabilitySummary `json:"availability"`

	// Multi-Stage & Breakpoint Telemetry
	Stages     []metrics.StageSummary     `json:"stages,omitempty"`
	Breakpoint *metrics.BreakpointSummary `json:"breakpoint,omitempty"`
	Diagnosis  *metrics.DiagnosisSummary  `json:"diagnosis,omitempty"`
	Thresholds *metrics.ThresholdSummary  `json:"thresholds,omitempty"`
	Comparison *metrics.ComparisonSummary `json:"comparison,omitempty"`
	Analytics    *metrics.AnalyticsSummary  `json:"analytics,omitempty"`
	Histogram    []metrics.LatencyBucket    `json:"histogram,omitempty"`
	Swarm        []metrics.URLSummary       `json:"swarm,omitempty"`
	SwarmReports []JSONSwarmReport          `json:"swarm_reports,omitempty"`

	StatusCodes map[int]int64    `json:"status_codes"`
	Errors      map[string]int64 `json:"errors,omitempty"`
}

// JSONSwarmReport holds a complete independent JSONReport for a single URL in a swarm run.
type JSONSwarmReport struct {
	URL    string      `json:"url"`
	Report *JSONReport `json:"report"`
}

// PrintJSON converts the summary to machine-readable indented JSON.
func PrintJSON(s *metrics.Summary) (string, error) {
	report := buildJSONReport(s)
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func buildJSONReport(s *metrics.Summary) JSONReport {
	durationSec := s.Duration.Seconds()

	toMs := func(d time.Duration) float64 {
		return float64(d.Nanoseconds()) / 1e6
	}

	phaseDetails := func(p metrics.PhaseSummary) JSONPhaseDetails {
		return JSONPhaseDetails{
			MinMs: toMs(p.Min),
			AvgMs: toMs(p.Avg),
			MaxMs: toMs(p.Max),
		}
	}

	report := JSONReport{
		TotalRequests:  s.TotalRequests,
		Successful:     s.Successful,
		Failed:         s.Failed,
		DurationSec:    durationSec,
		RequestsPerSec: s.RequestsPerSec,
		LatencyMs: map[string]float64{
			"min":    toMs(s.Latency.Min),
			"avg":    toMs(s.Latency.Avg),
			"max":    toMs(s.Latency.Max),
			"stddev": toMs(s.Latency.StdDev),
			"p50":    toMs(s.Latency.P50),
			"p75":    toMs(s.Latency.P75),
			"p90":    toMs(s.Latency.P90),
			"p95":    toMs(s.Latency.P95),
			"p99":    toMs(s.Latency.P99),
			"p99_9":  toMs(s.Latency.P999),
		},
		LatencyReadable: map[string]string{
			"min":    formatDuration(s.Latency.Min),
			"avg":    formatDuration(s.Latency.Avg),
			"max":    formatDuration(s.Latency.Max),
			"stddev": formatDuration(s.Latency.StdDev),
			"p50":    formatDuration(s.Latency.P50),
			"p75":    formatDuration(s.Latency.P75),
			"p90":    formatDuration(s.Latency.P90),
			"p95":    formatDuration(s.Latency.P95),
			"p99":    formatDuration(s.Latency.P99),
			"p99_9":  formatDuration(s.Latency.P999),
		},
		Phases: map[string]JSONPhaseDetails{
			"dns":     phaseDetails(s.Phases.DNS),
			"tcp":     phaseDetails(s.Phases.TCP),
			"tls":     phaseDetails(s.Phases.TLS),
			"ttfb":    phaseDetails(s.Phases.TTFB),
			"content": phaseDetails(s.Phases.Content),
		},
		Connections:  s.Connections,
		Availability: s.Availability,
		Stages:       s.Stages,
		Breakpoint:   s.Breakpoint,
		Diagnosis:    s.Diagnosis,
		Thresholds:   s.Thresholds,
		Comparison:   s.Comparison,
		Analytics:    s.Analytics,
		Histogram:    s.Histogram,
		Swarm:        s.Swarm,
		StatusCodes:  s.StatusCodes,
		Errors:       s.Errors,
	}

	report.Transfer.BytesSent = s.Transfer.BytesSent
	report.Transfer.BytesRead = s.Transfer.BytesRead
	report.Transfer.TotalBytes = s.Transfer.TotalBytes
	report.Transfer.UploadRate = s.Transfer.UploadRate
	report.Transfer.DownloadRate = s.Transfer.DownloadRate
	report.Transfer.UploadRateFmt = formatBytes(int64(s.Transfer.UploadRate)) + "/s"
	report.Transfer.DownloadRateFmt = formatBytes(int64(s.Transfer.DownloadRate)) + "/s"
	report.Transfer.MinBodyBytes = s.Transfer.MinBodyBytes
	report.Transfer.AvgBodyBytes = s.Transfer.AvgBodyBytes
	report.Transfer.MaxBodyBytes = s.Transfer.MaxBodyBytes

	if len(s.SwarmReports) > 0 {
		report.SwarmReports = make([]JSONSwarmReport, 0, len(s.SwarmReports))
		for _, sr := range s.SwarmReports {
			sub := buildJSONReport(sr.Summary)
			report.SwarmReports = append(report.SwarmReports, JSONSwarmReport{
				URL:    sr.URL,
				Report: &sub,
			})
		}
	}

	return report
}

// CompareBaseline loads a baseline JSON report and compares it against the current summary.
func CompareBaseline(baselinePath string, current *metrics.Summary) (*metrics.ComparisonSummary, error) {
	data, err := os.ReadFile(baselinePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read baseline %q: %w", baselinePath, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var base JSONReport
	if err := json.Unmarshal(data, &base); err != nil {
		return nil, fmt.Errorf("failed to parse baseline JSON %q: %w", baselinePath, err)
	}

	curMs := func(d time.Duration) float64 {
		return float64(d.Nanoseconds()) / 1e6
	}

	makeMetric := func(name string, baseVal, curVal float64, unit string, higherIsBetter bool) metrics.ComparisonMetric {
		diff := curVal - baseVal
		pct := 0.0
		if baseVal != 0 {
			pct = (diff / baseVal) * 100.0
		}
		neutral := math.Abs(pct) < 0.5 && math.Abs(diff) < 0.01
		improved := false
		if !neutral {
			if higherIsBetter {
				improved = diff > 0
			} else {
				improved = diff < 0
			}
		}

		sign := "+"
		if diff < 0 {
			sign = ""
		}

		var baseStr, curStr, deltaStr string
		switch unit {
		case "ms":
			baseStr = fmt.Sprintf("%.2fms", baseVal)
			curStr = fmt.Sprintf("%.2fms", curVal)
			deltaStr = fmt.Sprintf("%s%.2fms (%s%.1f%%)", sign, diff, sign, pct)
		case "%":
			baseStr = fmt.Sprintf("%.2f%%", baseVal)
			curStr = fmt.Sprintf("%.2f%%", curVal)
			deltaStr = fmt.Sprintf("%s%.2f%%", sign, diff)
		default:
			baseStr = fmt.Sprintf("%.2f", baseVal)
			curStr = fmt.Sprintf("%.2f", curVal)
			deltaStr = fmt.Sprintf("%s%.2f (%s%.1f%%)", sign, diff, sign, pct)
		}

		return metrics.ComparisonMetric{
			Name:     name,
			Baseline: baseStr,
			Current:  curStr,
			Delta:    deltaStr,
			DeltaPct: pct,
			Improved: improved,
			Neutral:  neutral,
		}
	}

	list := []metrics.ComparisonMetric{
		makeMetric("Requests/sec", base.RequestsPerSec, current.RequestsPerSec, "", true),
		makeMetric("Avg Latency", base.LatencyMs["avg"], curMs(current.Latency.Avg), "ms", false),
		makeMetric("P50 Latency", base.LatencyMs["p50"], curMs(current.Latency.P50), "ms", false),
		makeMetric("P95 Latency", base.LatencyMs["p95"], curMs(current.Latency.P95), "ms", false),
		makeMetric("P99 Latency", base.LatencyMs["p99"], curMs(current.Latency.P99), "ms", false),
		makeMetric("Error Rate", base.Availability.ErrorRate, current.Availability.ErrorRate, "%", false),
	}

	return &metrics.ComparisonSummary{
		BaselineFile: baselinePath,
		Metrics:      list,
	}, nil
}
