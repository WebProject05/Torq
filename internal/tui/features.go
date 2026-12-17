package tui

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"gork/internal/cli"
	"gork/internal/config"
	"gork/internal/httpclient"
	"gork/internal/metrics"
)

type presetDef struct {
	name string
	desc string
	apply func(cfg *config.Config)
}

type runRecord struct {
	id        int
	timestamp time.Time
	url       string
	mode      string
	summary   *metrics.Summary
	report    string
}

func buildPresets() []presetDef {
	return []presetDef{
		{
			name: "Smoke Test",
			desc: "10 conns · 2 threads · 5s · quick sanity check",
			apply: func(c *config.Config) {
				c.Connections = 10
				c.Threads = 2
				c.Duration = 5 * time.Second
				c.Warmup = 0
				c.Rate = 0
				c.RampUp = 0
				c.RampDown = 0
				c.StagesRaw = ""
				c.Stages = nil
				c.StepLoad = false
			},
		},
		{
			name: "Standard Load",
			desc: "50 conns · 4 threads · 30s · 3s warmup",
			apply: func(c *config.Config) {
				c.Connections = 50
				c.Threads = 4
				c.Duration = 30 * time.Second
				c.Warmup = 3 * time.Second
				c.Rate = 0
				c.RampUp = 0
				c.RampDown = 0
				c.StagesRaw = ""
				c.Stages = nil
				c.StepLoad = false
			},
		},
		{
			name: "Traffic Spike (Staged)",
			desc: "5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10",
			apply: func(c *config.Config) {
				raw := "5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10"
				stages, _ := cli.ParseStages(raw)
				c.Threads = 4
				c.Connections = 100
				c.Warmup = 2 * time.Second
				c.StagesRaw = raw
				c.Stages = stages
				c.Duration = 50 * time.Second
				c.StepLoad = false
			},
		},
		{
			name: "Breakpoint Discovery (Step-Load)",
			desc: "+10 conns every 5s · stops at P95>300ms or Err>1%",
			apply: func(c *config.Config) {
				c.Threads = 4
				c.StepLoad = true
				c.StepConns = 10
				c.StepDuration = 5 * time.Second
				c.MaxLatency = 300 * time.Millisecond
				c.MaxErrorRate = 1.0
				c.MaxConns = 500
				c.StagesRaw = ""
				c.Stages = nil
			},
		},
		{
			name: "CI/CD SLA Gate",
			desc: "50 conns · 20s · p95<150ms, error-rate<1.0, rps>100",
			apply: func(c *config.Config) {
				c.Connections = 50
				c.Threads = 4
				c.Duration = 20 * time.Second
				c.Warmup = 2 * time.Second
				c.StepLoad = false
				c.StagesRaw = ""
				c.Stages = nil
				raw := "p95<150ms, error-rate<1.0, rps>100"
				rules, _ := cli.ParseThresholds(raw)
				c.ThresholdsRaw = raw
				c.Thresholds = rules
			},
		},
	}
}

func runPreFlight(ctx context.Context, cfg *config.Config) (string, bool) {
	if err := cli.ValidateForRun(cfg); err != nil {
		return "Pre-flight failed: " + err.Error(), true
	}

	reqCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	client := httpclient.NewClient(cfg)
	builder := httpclient.NewBuilder(cfg)
	req, err := builder.BuildWithContext(reqCtx)
	if err != nil {
		return fmt.Sprintf("Pre-flight failed: %v", err), true
	}

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return fmt.Sprintf("Pre-flight FAILED (%s): %v", elapsed.Round(time.Millisecond), err), true
	}
	n, _ := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	isErr := resp.StatusCode >= 400
	return fmt.Sprintf("Pre-flight: %d %s in %s (%d B)",
		resp.StatusCode, resp.Status, elapsed.Round(time.Microsecond), n), isErr
}

func compareRunSummaries(label string, base, cur *metrics.Summary) *metrics.ComparisonSummary {
	if base == nil || cur == nil {
		return nil
	}
	toMs := func(d time.Duration) float64 {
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

	return &metrics.ComparisonSummary{
		BaselineFile: label,
		Metrics: []metrics.ComparisonMetric{
			makeMetric("Requests/sec", base.RequestsPerSec, cur.RequestsPerSec, "", true),
			makeMetric("Avg Latency", toMs(base.Latency.Avg), toMs(cur.Latency.Avg), "ms", false),
			makeMetric("P50 Latency", toMs(base.Latency.P50), toMs(cur.Latency.P50), "ms", false),
			makeMetric("P95 Latency", toMs(base.Latency.P95), toMs(cur.Latency.P95), "ms", false),
			makeMetric("P99 Latency", toMs(base.Latency.P99), toMs(cur.Latency.P99), "ms", false),
			makeMetric("Error Rate", base.Availability.ErrorRate, cur.Availability.ErrorRate, "%", false),
		},
	}
}

func (a *tuiApp) renderPresets() {
	termW, _ := a.termSize()
	totalW := minInt(96, maxInt(76, termW-4))
	var b strings.Builder

	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", totalW-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mGORK PRESETS\033[0m  \033[2mSelect a workload template to apply\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")

	for i, p := range a.presets {
		prefix := "  "
		name := fmt.Sprintf("%-30s", p.name)
		if i == a.presetCursor {
			prefix = "\033[1;36m❯ \033[0m"
			name = fmt.Sprintf("\033[1;36m%-30s\033[0m", p.name)
		}
		line := prefix + name + " \033[2m" + truncateVisible(p.desc, totalW-38) + "\033[0m"
		b.WriteString("\033[2m│\033[0m " + padVisible(line, totalW-4) + " \033[2m│\033[0m\033[K\n")
	}

	b.WriteString("\033[2m╰" + strings.Repeat("─", totalW-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[↑/↓] Select  [Enter] Apply Preset  [Esc / B] Cancel\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func (a *tuiApp) renderHistory() {
	termW, _ := a.termSize()
	totalW := minInt(114, maxInt(80, termW-2))
	var b strings.Builder

	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", totalW-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mRUN HISTORY\033[0m  \033[2mPin any run as baseline for automatic comparison on your next run\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")

	if len(a.history) == 0 {
		b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mNo benchmark runs recorded in this session yet.\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
	} else {
		hdr := fmt.Sprintf("  %-4s %-9s %-10s %-10s %-10s %-10s %-8s %s",
			"#", "Time", "Mode", "RPS", "Avg", "P95", "Err%", "Target")
		b.WriteString("\033[2m│\033[0m " + padVisible("\033[1m"+hdr+"\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
		for i, rec := range a.history {
			prefix := "  "
			if i == a.histCursor {
				prefix = "\033[1;36m❯ \033[0m"
			}
			pin := " "
			if i == a.baselineIdx {
				pin = "\033[1;33m*\033[0m"
			}
			row := fmt.Sprintf("%s%s%-3d %-9s %-10s %-10.1f %-10s %-10s %-7.2f%% %s",
				prefix, pin, rec.id,
				rec.timestamp.Format("15:04:05"),
				rec.mode,
				rec.summary.RequestsPerSec,
				rec.summary.Latency.Avg.Round(10*time.Microsecond),
				rec.summary.Latency.P95.Round(10*time.Microsecond),
				rec.summary.Availability.ErrorRate,
				truncateVisible(rec.url, totalW-74),
			)
			b.WriteString("\033[2m│\033[0m " + padVisible(row, totalW-4) + " \033[2m│\033[0m\033[K\n")
		}
	}

	b.WriteString("\033[2m╰" + strings.Repeat("─", totalW-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[↑/↓] Select  [Enter] View Report  [C/Space] Pin as Baseline (*)  [B/Esc] Back  [Q] Quit\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func (a *tuiApp) renderHelp() {
	const w = 78
	var b strings.Builder
	lines := []string{
		"\033[1;36mNavigation & Editing\033[0m",
		"  ← / → or 1-4     Switch configuration tabs",
		"  ↑ / ↓ or j / k   Move between fields or scroll report",
		"  Enter / Space    Edit selected field or toggle ON/OFF",
		"  Esc              Cancel edit or close modal",
		"",
		"\033[1;36mActions\033[0m",
		"  R                Validate & start benchmark",
		"  T                Pre-flight test (send 1 request to verify endpoint)",
		"  P                Open workload presets (Smoke, Load, Spike, Step-Load, SLA)",
		"  H                Open session run history & pin baseline (*)",
		"  L / S            Load or Save JSON config profile",
		"  I                Import request from a cURL command",
		"  G                Generate GitHub Actions CI workflow YAML",
		"  E / M / W        Export JSON / Markdown / HTML report (Report screen)",
		"  Q / Ctrl+C       Stop running test or quit Gork",
	}

	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", w-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mGORK HELP & KEYBOARD SHORTCUTS\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", w-2) + "┤\033[0m\033[K\n")
	for _, l := range lines {
		b.WriteString("\033[2m│\033[0m " + padVisible(l, w-4) + " \033[2m│\033[0m\033[K\n")
	}
	b.WriteString("\033[2m╰" + strings.Repeat("─", w-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2mPress any key to return...\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func (a *tuiApp) renderCurlImport() {
	termW, _ := a.termSize()
	w := minInt(96, maxInt(76, termW-4))
	var b strings.Builder

	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", w-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mIMPORT cURL COMMAND\033[0m  \033[2mPaste a curl command from Chrome DevTools or Postman\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", w-2) + "┤\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mExample: curl -X POST -H \"Content-Type: application/json\" -d '{\"id\":1}' https://api.example.com\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("", w-4) + " \033[2m│\033[0m\033[K\n")

	display := a.curlBuf
	if len(display) > w-8 {
		display = "..." + display[len(display)-(w-11):]
	}
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;33m> "+display+"█\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m╰" + strings.Repeat("─", w-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[Enter] Import into Profile  [Esc] Cancel\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func generateCIWorkflowYAML(cfg *config.Config) string {
	cmd := buildCLICommand(cfg)
	if !strings.Contains(cmd, "--json") {
		cmd += " --json -o gork-results.json"
	}
	return fmt.Sprintf(`name: Gork API Performance Gate

on:
  pull_request:
    branches: [main]
  workflow_dispatch:

jobs:
  benchmark:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version: '1.23'

      - name: Build Gork
        run: go build -o gork ./cmd/gork

      - name: Run SLA Benchmark
        run: ./%s

      - name: Upload Benchmark Results
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: gork-benchmark-report
          path: gork-results.json
`, cmd)
}
