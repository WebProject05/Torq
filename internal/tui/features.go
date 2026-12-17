package tui

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"torq/internal/cli"
	"torq/internal/config"
	"torq/internal/httpclient"
	"torq/internal/metrics"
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
	resetModes := func(c *config.Config) {
		c.Rate = 0
		c.RampUp = 0
		c.RampDown = 0
		c.StagesRaw = ""
		c.Stages = nil
		c.StepLoad = false
		c.DisableKeepAlives = false
	}

	return []presetDef{
		{
			name: "1. Smoke Test",
			desc: "10 conns · 2 threads · 5s · quick sanity check",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 10
				c.Threads = 2
				c.Duration = 5 * time.Second
				c.Warmup = 0
			},
		},
		{
			name: "2. Standard Load",
			desc: "50 conns · 4 threads · 30s · 3s warmup",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 50
				c.Threads = 4
				c.Duration = 30 * time.Second
				c.Warmup = 3 * time.Second
			},
		},
		{
			name: "3. High Concurrency Stress",
			desc: "200 conns · 8 threads · 1m · 5s warmup",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 200
				c.Threads = 8
				c.Duration = 1 * time.Minute
				c.Warmup = 5 * time.Second
			},
		},
		{
			name: "4. Soak / Endurance Test",
			desc: "50 conns · 4 threads · 5m · 10s warmup · steady state",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 50
				c.Threads = 4
				c.Duration = 5 * time.Minute
				c.Warmup = 10 * time.Second
			},
		},
		{
			name: "5. Smooth Ramp Up & Down",
			desc: "100 conns · 5s ramp-up · 30s hold · 5s ramp-down",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 100
				c.Threads = 4
				c.RampUp = 5 * time.Second
				c.Duration = 30 * time.Second
				c.RampDown = 5 * time.Second
				c.Warmup = 2 * time.Second
			},
		},
		{
			name: "6. Traffic Spike (Staged)",
			desc: "5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10",
			apply: func(c *config.Config) {
				resetModes(c)
				raw := "5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10"
				stages, _ := cli.ParseStages(raw)
				c.Threads = 4
				c.Connections = 100
				c.Warmup = 2 * time.Second
				c.StagesRaw = raw
				c.Stages = stages
				c.Duration = 50 * time.Second
			},
		},
		{
			name: "7. Breakpoint Discovery",
			desc: "Step-load +10 conns/5s · stops at P95>300ms or Err>1%",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Threads = 4
				c.StepLoad = true
				c.StepConns = 10
				c.StepDuration = 5 * time.Second
				c.MaxLatency = 300 * time.Millisecond
				c.MaxErrorRate = 1.0
				c.MaxConns = 500
			},
		},
		{
			name: "8. CI/CD SLA Gate",
			desc: "50 conns · 20s · p95<150ms, error-rate<1.0, rps>100",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 50
				c.Threads = 4
				c.Duration = 20 * time.Second
				c.Warmup = 2 * time.Second
				raw := "p95<150ms, error-rate<1.0, rps>100"
				rules, _ := cli.ParseThresholds(raw)
				c.ThresholdsRaw = raw
				c.Thresholds = rules
			},
		},
		{
			name: "9. Rate-Paced API (1k RPS)",
			desc: "50 conns · 30s · capped at 1,000 req/s",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 50
				c.Threads = 4
				c.Duration = 30 * time.Second
				c.Warmup = 2 * time.Second
				c.Rate = 1000
			},
		},
		{
			name: "10. Connection Storm",
			desc: "25 conns · 15s · No Keep-Alive (fresh TCP/TLS per req)",
			apply: func(c *config.Config) {
				resetModes(c)
				c.Connections = 25
				c.Threads = 4
				c.Duration = 15 * time.Second
				c.DisableKeepAlives = true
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
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mTORQ PRESETS\033[0m  \033[2mSelect a workload template to apply\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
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

func helpGuideLines() []string {
	return []string{
		"\033[1;36m1. GETTING STARTED (3-STEP WORKFLOW)\033[0m",
		"  Step 1: Set a Target URL (or press [P] Presets, [I] cURL, [O] OpenAPI/Postman).",
		"  Step 2: Press [T] to send a single Pre-Flight ping and verify connectivity.",
		"  Step 3: Press [R] to run the benchmark, watch live metrics, and inspect the report.",
		"",
		"\033[1;36m2. SETUP SCREEN SHORTCUTS\033[0m",
		"  ← / → or 1-4     Switch tabs (Target & HTTP, Load & Stages, Step-Load & SLA, Profiles)",
		"  ↑ / ↓ or j / k   Move between fields (Tab also advances)",
		"  Enter / Space    Edit selected text field or toggle ON/OFF switch",
		"  Esc              Cancel inline editing and keep previous value",
		"  R                Validate configuration and start the benchmark",
		"  T                Pre-flight check (1 request to check status, TLS & latency)",
		"  P                Open Workload Presets (Smoke, Load, Spike, Step-Load, SLA)",
		"  I                Import a cURL command (extracts URL, method, headers & body)",
		"  O                Import OpenAPI/Swagger or Postman JSON to test all endpoints",
		"  L / S            Load or Save settings from/to Config File",
		"  H                Open Run History & pin a previous run as Baseline (*)",
		"  G                Generate a GitHub Actions CI workflow (torq-benchmark.yml)",
		"  Q / Ctrl+C       Quit Torq",
		"",
		"\033[1;36m3. LIVE DASHBOARD & REPORT SCREEN\033[0m",
		"  Q / Esc / Ctrl+C Stop a running benchmark early and still view the full report",
		"  ↑ / ↓ / PgUp/Dn  Scroll through the final report (Home/End jump to top/bottom)",
		"  ← / → or Tab     Switch between Overall & per-URL reports (in Swarm mode)",
		"  E                Export report as machine-readable JSON",
		"  M                Export report as GitHub/PR-ready Markdown (.md)",
		"  W                Export report as a self-contained dark-mode HTML file (.html)",
		"  B                Go back to Setup screen to tweak settings and re-run",
		"",
		"\033[1;36m4. LOAD MODES EXPLAINED\033[0m",
		"  • Standard:      Fixed connections (-c) for a fixed duration (-d).",
		"  • Ramping:       Smoothly scales 1 -> -c (--ramp-up) and -c -> 1 (--ramp-down).",
		"  • Multi-Stage:   Custom curve, e.g. '5s:1->25, 15s:25, 10s:25->100, 5s:100->10'.",
		"  • Step-Load:     Auto-increases connections until P95 latency or error % breaks.",
		"                   Finds your server's exact saturation / breaking point.",
		"",
		"\033[1;36m5. SWARM URL HITTER & SPEC TESTING\033[0m",
		"  • Swarm URLs:    Enter comma-separated URLs or a URLs File to hit concurrently.",
		"  • OpenAPI/Post:  Press [O] to load an openapi.json, swagger.json, or Postman v2",
		"                   collection. Set Base URL Override in Tab 4 for localhost/staging.",
		"  • Per-URL Stats: Every endpoint gets its own full Latency, Phase & Diagnosis report.",
		"",
		"\033[1;36m6. UNDERSTANDING YOUR ANALYTICS REPORT\033[0m",
		"  • Apdex (T=100ms): User satisfaction score from 0.00 to 1.00 (Excellent >= 0.94).",
		"  • Tail Skew:     P99 / P50 ratio. High values (>5x) mean slow tail outliers.",
		"  • Jitter (CV):   StdDev / Avg %. Lower means more consistent response times.",
		"  • Diagnosis:     Pinpoints Server (TTFB), Network/TLS, DNS, Payload, or Errors.",
		"  • SLA Rules:     e.g. 'p95<150ms, error-rate<1.0, rps>1000' (exits 1 if failed).",
	}
}

func (a *tuiApp) renderHelp() {
	termW, termH := a.termSize()
	w := minInt(96, maxInt(76, termW-4))
	viewRows := maxInt(8, termH-7)
	lines := helpGuideLines()

	if a.helpScroll > len(lines)-1 {
		a.helpScroll = maxInt(0, len(lines)-1)
	}
	end := minInt(len(lines), a.helpScroll+viewRows)
	pct := 100
	if len(lines) > 0 {
		pct = (end * 100) / len(lines)
	}

	var b strings.Builder
	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", w-2) + "╮\033[0m\033[K\n")
	hdr := fmt.Sprintf("\033[1;36mTORQ USER GUIDE & SHORTCUTS\033[0m  \033[2m(lines %d-%d of %d · %d%%)\033[0m",
		a.helpScroll+1, end, len(lines), pct)
	b.WriteString("\033[2m│\033[0m " + padVisible(hdr, w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", w-2) + "┤\033[0m\033[K\n")
	for i := a.helpScroll; i < end; i++ {
		b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible(lines[i], w-4), w-4) + " \033[2m│\033[0m\033[K\n")
	}
	b.WriteString("\033[2m╰" + strings.Repeat("─", w-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[↑/↓/PgUp/PgDn] Scroll Guide  [Esc / B / Q / ?] Close Guide\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func (a *tuiApp) handleHelpKey(ev keyEvent) bool {
	lines := helpGuideLines()
	_, termH := a.termSize()
	viewRows := maxInt(8, termH-7)
	maxScroll := maxInt(0, len(lines)-viewRows)

	switch ev.kind {
	case keyCtrlC:
		return true
	case keyUp:
		if a.helpScroll > 0 {
			a.helpScroll--
		}
	case keyDown:
		if a.helpScroll < maxScroll {
			a.helpScroll++
		}
	case keyPgUp:
		a.helpScroll = maxInt(0, a.helpScroll-8)
	case keyPgDown:
		a.helpScroll = minInt(maxScroll, a.helpScroll+8)
	case keyHome:
		a.helpScroll = 0
	case keyEnd:
		a.helpScroll = maxScroll
	case keyEsc:
		a.mode = a.prevMode
	case keyRune:
		switch ev.ch {
		case 'k':
			if a.helpScroll > 0 {
				a.helpScroll--
			}
		case 'j':
			if a.helpScroll < maxScroll {
				a.helpScroll++
			}
		case 'b', 'B', 'q', 'Q', '?':
			a.mode = a.prevMode
		}
	}
	return false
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

func (a *tuiApp) renderSpecImport() {
	termW, _ := a.termSize()
	w := minInt(96, maxInt(76, termW-4))
	var b strings.Builder

	b.WriteString("\033[H")
	b.WriteString("\033[2m╭" + strings.Repeat("─", w-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mIMPORT OPENAPI / POSTMAN SPEC\033[0m  \033[2mTest every endpoint in your backend\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", w-2) + "┤\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mEnter path to openapi.json, swagger.json, or postman_collection.json\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mOptional Base URL override is taken from Profiles & Output -> Base URL\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("", w-4) + " \033[2m│\033[0m\033[K\n")

	display := a.specBuf
	if len(display) > w-8 {
		display = "..." + display[len(display)-(w-11):]
	}
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;33m> "+display+"█\033[0m", w-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m╰" + strings.Repeat("─", w-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[Enter] Import Endpoints  [Esc] Cancel\033[0m\033[K\n")
	b.WriteString("\033[J")
	fmt.Fprint(a.out, b.String())
}

func generateCIWorkflowYAML(cfg *config.Config) string {
	cmd := buildCLICommand(cfg)
	if !strings.Contains(cmd, "--json") {
		cmd += " --json -o torq-results.json"
	}
	return fmt.Sprintf(`name: Torq API Performance Gate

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

      - name: Build Torq
        run: go build -o torq ./cmd/torq

      - name: Run SLA Benchmark
        run: ./%s

      - name: Upload Benchmark Results
        if: always()
        uses: actions/upload-artifact@v4
        with:
          name: torq-benchmark-report
          path: torq-results.json
`, cmd)
}
