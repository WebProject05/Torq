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
	name  string
	desc  string
	apply func(cfg *config.Config)
}

type importItem struct {
	name  string
	desc  string
	hint  string
	apply func(val string) error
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

func buildImportItems(a *tuiApp) []importItem {
	return []importItem{
		{
			name: "Import cURL Command",
			desc: "Paste any curl command (extracts URL, method, headers, JSON body, -k)",
			hint: "Example: curl -X POST -H \"Content-Type: application/json\" -d '{\"id\":1}' http://localhost:3000/items",
			apply: func(val string) error {
				if err := cli.ApplyCurlToConfig(val, a.cfg); err != nil {
					return err
				}
				a.setStatus(fmt.Sprintf("Imported cURL: %s %s (%d header(s))", a.cfg.Method, a.cfg.URL, len(a.cfg.Headers)), false)
				a.mode = screenConfigure
				return nil
			},
		},
		{
			name: "Import OpenAPI / Swagger / Postman JSON",
			desc: "Load openapi.json, swagger.json, or postman_collection.json into Swarm mode",
			hint: "Enter file path (e.g. ./openapi.json). Set Base URL Override in Save & Output for localhost.",
			apply: func(val string) error {
				path := strings.TrimSpace(val)
				targets, kind, err := cli.ImportSpecAuto(path, a.cfg.BaseURL)
				if err != nil {
					return err
				}
				a.cfg.Targets = targets
				a.cfg.URLs = make([]string, 0, len(targets))
				for _, t := range targets {
					a.cfg.URLs = append(a.cfg.URLs, t.URL)
				}
				if len(targets) > 0 {
					a.cfg.URL = targets[0].URL
				}
				if kind == "Postman" {
					a.cfg.PostmanFile = path
					a.cfg.OpenAPIFile = ""
				} else {
					a.cfg.OpenAPIFile = path
					a.cfg.PostmanFile = ""
				}
				a.setStatus(fmt.Sprintf("Imported %d endpoint(s) from %s: %s", len(targets), kind, path), false)
				a.mode = screenConfigure
				return nil
			},
		},
		{
			name: "Load Swarm URLs File",
			desc: "Load newline-separated URLs from a text file (# comments supported)",
			hint: "Enter file path (e.g. ./endpoints.txt)",
			apply: func(val string) error {
				path := strings.TrimSpace(val)
				urls, err := cli.ResolveSwarmURLs("", path, "")
				if err != nil {
					return err
				}
				a.cfg.URLsFile = path
				a.cfg.URLs = urls
				a.cfg.Targets = nil
				if len(urls) > 0 {
					a.cfg.URL = urls[0]
				}
				a.setStatus(fmt.Sprintf("Loaded %d Swarm URL(s) from %s", len(urls), path), false)
				a.mode = screenConfigure
				return nil
			},
		},
		{
			name: "Load JSON Config Profile",
			desc: "Load saved benchmark settings from a Torq JSON profile (e.g. torq.example.json)",
			hint: "Enter file path (leave empty for torq.example.json)",
			apply: func(val string) error {
				path := strings.TrimSpace(val)
				if path == "" {
					path = "torq.example.json"
				}
				if err := cli.LoadConfigInto(path, a.cfg); err != nil {
					return err
				}
				a.setStatus(fmt.Sprintf("Loaded config profile: %s", path), false)
				a.mode = screenConfigure
				return nil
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
	targets := builder.Targets()
	req, err := builder.BuildTargetWithContext(reqCtx, targets[0])
	if err != nil {
		return fmt.Sprintf("Pre-flight failed: %v", err), true
	}

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return fmt.Sprintf("Pre-flight FAILED (%s): %v", elapsed.Round(time.Millisecond), err), true
	}
	snipBuf, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	rest, _ := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	n := int64(len(snipBuf)) + rest

	snippet := strings.Join(strings.Fields(string(snipBuf)), " ")
	if len(snippet) > 60 {
		snippet = snippet[:57] + "..."
	}
	isErr := resp.StatusCode >= 400
	if snippet != "" {
		return fmt.Sprintf("Pre-flight [%s]: %d %s in %s (%d B) | %s",
			req.Method, resp.StatusCode, resp.Status, elapsed.Round(time.Microsecond), n, snippet), isErr
	}
	return fmt.Sprintf("Pre-flight [%s]: %d %s in %s (%d B)",
		req.Method, resp.StatusCode, resp.Status, elapsed.Round(time.Microsecond), n), isErr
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

func (a *tuiApp) handlePresetsKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}
	if a.handleTopNav(ev) {
		return false
	}
	switch ev.kind {
	case keyUp:
		if a.presetCursor > 0 {
			a.presetCursor--
		}
	case keyDown, keyTab:
		if a.presetCursor < len(a.presets)-1 {
			a.presetCursor++
		} else if ev.kind == keyTab {
			a.presetCursor = 0
		}
	case keyHome:
		a.presetCursor = 0
	case keyEnd:
		if len(a.presets) > 0 {
			a.presetCursor = len(a.presets) - 1
		}
	case keyEsc:
		a.mode = screenConfigure
	case keyEnter:
		p := a.presets[a.presetCursor]
		p.apply(a.cfg)
		a.setStatus(fmt.Sprintf("Applied preset: %s", p.name), false)
		a.mode = screenConfigure
	case keyRune:
		switch ev.ch {
		case 'k':
			if a.presetCursor > 0 {
				a.presetCursor--
			}
		case 'j':
			if a.presetCursor < len(a.presets)-1 {
				a.presetCursor++
			}
		case 'r', 'R':
			a.startBenchmark()
		case 'b', 'B':
			a.mode = screenConfigure
		case 'q', 'Q':
			return true
		}
	}
	return false
}

func (a *tuiApp) renderPresets() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))
	var b strings.Builder

	a.renderTopChrome(&b, totalW)
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible("\033[1;36mWORKLOAD PRESETS\033[0m  \033[2mPick a template and press [Enter] to apply\033[0m", totalW-4), totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")

	for i, p := range a.presets {
		prefix := "  "
		name := fmt.Sprintf("%-30s", p.name)
		if i == a.presetCursor {
			prefix = "\033[1;36m> \033[0m"
			name = fmt.Sprintf("\033[1;36m%-30s\033[0m", p.name)
		}
		line := prefix + name + " \033[2m" + truncateVisible(p.desc, totalW-38) + "\033[0m"
		b.WriteString("\033[2m│\033[0m " + padVisible(line, totalW-4) + " \033[2m│\033[0m\n")
	}

	a.renderStatusFooter(&b, totalW, "[1-5] Workspace  [↑/↓] Select  [Enter] Apply Preset  [R] Run  [B] Back  [Q] Quit")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
}

func (a *tuiApp) handleImportKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}

	if a.importInput {
		switch ev.kind {
		case keyEsc:
			a.importInput = false
			a.importBuf = ""
			a.setStatus("Import cancelled.", false)
		case keyEnter:
			item := a.importItems[a.importCursor]
			if err := item.apply(a.importBuf); err != nil {
				a.setStatus("Import failed: "+err.Error(), true)
			}
			a.importInput = false
			a.importBuf = ""
		case keyCtrlU:
			a.importBuf = ""
		case keyBackspace:
			runes := []rune(a.importBuf)
			if len(runes) > 0 {
				a.importBuf = string(runes[:len(runes)-1])
			}
		case keyRune:
			a.importBuf += string(ev.ch)
		case keyPaste:
			a.importBuf += sanitizePaste(ev.text)
		}
		return false
	}

	if a.handleTopNav(ev) {
		return false
	}

	switch ev.kind {
	case keyUp:
		if a.importCursor > 0 {
			a.importCursor--
		}
	case keyDown, keyTab:
		if a.importCursor < len(a.importItems)-1 {
			a.importCursor++
		} else if ev.kind == keyTab {
			a.importCursor = 0
		}
	case keyHome:
		a.importCursor = 0
	case keyEnd:
		if len(a.importItems) > 0 {
			a.importCursor = len(a.importItems) - 1
		}
	case keyEsc:
		a.mode = screenConfigure
	case keyEnter:
		a.importInput = true
		a.importBuf = ""
		a.setStatus("Paste or type value, then press [Enter] to import.", false)
	case keyRune:
		switch ev.ch {
		case 'k':
			if a.importCursor > 0 {
				a.importCursor--
			}
		case 'j':
			if a.importCursor < len(a.importItems)-1 {
				a.importCursor++
			}
		case 'b', 'B':
			a.mode = screenConfigure
		case 'q', 'Q':
			return true
		}
	}
	return false
}

func (a *tuiApp) renderImport() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))
	var b strings.Builder

	a.renderTopChrome(&b, totalW)
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible("\033[1;36mIMPORT WORKSPACE\033[0m  \033[2mLoad cURL, OpenAPI/Swagger, Postman, URLs, or Config JSON\033[0m", totalW-4), totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")

	for i, it := range a.importItems {
		prefix := "  "
		name := fmt.Sprintf("%-38s", it.name)
		if i == a.importCursor {
			prefix = "\033[1;36m> \033[0m"
			name = fmt.Sprintf("\033[1;36m%-38s\033[0m", it.name)
		}
		line := prefix + name + " \033[2m" + truncateVisible(it.desc, totalW-46) + "\033[0m"
		b.WriteString("\033[2m│\033[0m " + padVisible(line, totalW-4) + " \033[2m│\033[0m\n")
	}

	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	cur := a.importItems[a.importCursor]
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2m"+truncateVisible(cur.hint, totalW-6)+"\033[0m", totalW-4) + " \033[2m│\033[0m\n")
	if a.importInput {
		disp := a.importBuf
		if len(disp) > totalW-10 {
			disp = "..." + disp[len(disp)-(totalW-13):]
		}
		b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;33m> "+disp+"_\033[0m", totalW-4) + " \033[2m│\033[0m\n")
	}

	a.renderStatusFooter(&b, totalW, "[1-5] Workspace  [↑/↓] Choose Source  [Enter] Input / Import  [Esc] Cancel  [Q] Quit")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
}

func (a *tuiApp) handleHistoryKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}
	if a.handleTopNav(ev) {
		return false
	}
	switch ev.kind {
	case keyUp:
		if a.histCursor > 0 {
			a.histCursor--
		}
	case keyDown:
		if a.histCursor < len(a.history)-1 {
			a.histCursor++
		}
	case keyHome:
		a.histCursor = 0
	case keyEnd:
		if len(a.history) > 0 {
			a.histCursor = len(a.history) - 1
		}
	case keyEsc:
		a.mode = screenConfigure
	case keyEnter:
		if a.histCursor >= 0 && a.histCursor < len(a.history) {
			rec := a.history[a.histCursor]
			a.lastSum = rec.summary
			a.reportTab = 0
			a.reportText = rec.report
			a.scroll = 0
			a.setStatus(fmt.Sprintf("Viewing Run #%d (%s)", rec.id, rec.timestamp.Format("15:04:05")), false)
			a.mode = screenReport
		}
	case keyRune:
		switch ev.ch {
		case 'q', 'Q':
			return true
		case 'b', 'B':
			a.mode = screenConfigure
		case 'k':
			if a.histCursor > 0 {
				a.histCursor--
			}
		case 'j':
			if a.histCursor < len(a.history)-1 {
				a.histCursor++
			}
		case 'c', 'C', ' ':
			if a.histCursor >= 0 && a.histCursor < len(a.history) {
				if a.baselineIdx == a.histCursor {
					a.baselineIdx = -1
					a.setStatus("Cleared baseline pin.", false)
				} else {
					a.baselineIdx = a.histCursor
					a.setStatus(fmt.Sprintf("Pinned Run #%d as baseline (*).", a.history[a.histCursor].id), false)
				}
			}
		}
	}
	return false
}

func (a *tuiApp) renderHistory() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))
	var b strings.Builder

	a.renderTopChrome(&b, totalW)
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible("\033[1;36mRUN HISTORY\033[0m  \033[2mPin any run (*) as baseline for your next run\033[0m", totalW-4), totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")

	if len(a.history) == 0 {
		b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mNo benchmark runs recorded in this session yet. Press [1] Configure and [R] Run.\033[0m", totalW-4) + " \033[2m│\033[0m\n")
	} else {
		hdr := fmt.Sprintf("  %-4s %-9s %-10s %-10s %-10s %-10s %-8s %s",
			"#", "Time", "Mode", "RPS", "Avg", "P95", "Err%", "Target")
		b.WriteString("\033[2m│\033[0m " + padVisible("\033[1m"+hdr+"\033[0m", totalW-4) + " \033[2m│\033[0m\n")
		for i, rec := range a.history {
			prefix := "  "
			if i == a.histCursor {
				prefix = "\033[1;36m> \033[0m"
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
			b.WriteString("\033[2m│\033[0m " + padVisible(row, totalW-4) + " \033[2m│\033[0m\n")
		}
	}

	a.renderStatusFooter(&b, totalW, "[1-5] Workspace  [↑/↓] Select  [Enter] Open Report  [Space/C] Pin Baseline (*)  [Q] Quit")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
}

func helpGuideLines() []string {
	return []string{
		"\033[1;36m1. QUICK START (3 SIMPLE STEPS)\033[0m",
		"  Step 1: Go to [1:Configure] and enter a Target URL (or use [2:Presets] / [3:Import]).",
		"  Step 2: Select 'Pre-Flight Ping [T]' (or press T) to verify connectivity and TLS.",
		"  Step 3: Select 'Run Benchmark [R]' (or press R) to watch live metrics and inspect the report.",
		"",
		"\033[1;36m2. TOP WORKSPACES (PRESS 1–5 ANYTIME)\033[0m",
		"  [1] Configure    Edit Target & HTTP, Load & Stages, Step-Load & SLA, Save & Output.",
		"                   Use ← / → (or [ / ]) to switch sections, ↑ / ↓ to move, Enter to edit.",
		"  [2] Presets      10 ready-to-use templates (Smoke, Standard, Stress, Spike, Step-Load, SLA).",
		"  [3] Import       Paste a cURL command, load OpenAPI/Swagger/Postman JSON, URLs file, or Config.",
		"  [4] History      View all runs in this session and pin any run (*) as a Baseline.",
		"  [5] Guide        This interactive user guide (↑/↓/PgUp/PgDn to scroll).",
		"",
		"\033[1;36m3. LIVE DASHBOARD & REPORT SCREEN\033[0m",
		"  Q / Esc / Ctrl+C Stop a running benchmark early and still view the full report.",
		"  ↑ / ↓ / PgUp/Dn  Scroll through the final report (Home/End jump to top/bottom).",
		"  ← / → or Tab     Switch between Overall & per-URL reports (in Swarm / OpenAPI mode).",
		"  E / M / W        Export report as JSON (.json), Markdown (.md), or HTML (.html).",
		"  G                Generate a GitHub Actions CI workflow (torq-benchmark.yml).",
		"  B                Go back to Configure to tweak settings and re-run.",
		"",
		"\033[1;36m4. LOAD MODES & SWARM TESTING\033[0m",
		"  • Standard:      Fixed connections (-c) for a fixed duration (-d).",
		"  • Multi-Stage:   Custom curve, e.g. '5s:1->25, 15s:25, 10s:25->100, 5s:100->10'.",
		"  • Step-Load:     Auto-increases connections until P95 latency or error % breaks.",
		"  • Swarm / Spec:  Test multiple URLs or an entire OpenAPI/Postman backend concurrently;",
		"                   every endpoint gets its own separate Latency, Phase & Diagnosis report.",
		"",
		"\033[1;36m5. UNDERSTANDING YOUR ANALYTICS REPORT\033[0m",
		"  • Apdex (T=100ms): User satisfaction score from 0.00 to 1.00 (Excellent >= 0.94).",
		"  • Tail Skew:     P99 / P50 ratio. High values (>5x) indicate slow tail outliers.",
		"  • Jitter (CV):   StdDev / Avg %. Lower means more consistent response times.",
		"  • Diagnosis:     Pinpoints Server (TTFB), Network/TLS, DNS, Payload, or Errors.",
		"  • SLA Rules:     e.g. 'p95<150ms, error-rate<1.0, rps>1000' (CLI exits 1 if failed).",
	}
}

func (a *tuiApp) handleGuideKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}
	if a.handleTopNav(ev) {
		return false
	}

	lines := helpGuideLines()
	_, termH := a.termSize()
	viewRows := maxInt(8, termH-8)
	maxScroll := maxInt(0, len(lines)-viewRows)

	switch ev.kind {
	case keyUp:
		if a.guideScroll > 0 {
			a.guideScroll--
		}
	case keyDown:
		if a.guideScroll < maxScroll {
			a.guideScroll++
		}
	case keyPgUp:
		a.guideScroll = maxInt(0, a.guideScroll-8)
	case keyPgDown:
		a.guideScroll = minInt(maxScroll, a.guideScroll+8)
	case keyHome:
		a.guideScroll = 0
	case keyEnd:
		a.guideScroll = maxScroll
	case keyEsc:
		a.mode = screenConfigure
	case keyRune:
		switch ev.ch {
		case 'k':
			if a.guideScroll > 0 {
				a.guideScroll--
			}
		case 'j':
			if a.guideScroll < maxScroll {
				a.guideScroll++
			}
		case 'b', 'B':
			a.mode = screenConfigure
		case 'q', 'Q':
			return true
		}
	}
	return false
}

func (a *tuiApp) renderGuide() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))
	viewRows := maxInt(8, termH-10)
	lines := helpGuideLines()

	if a.guideScroll > len(lines)-1 {
		a.guideScroll = maxInt(0, len(lines)-1)
	}
	end := minInt(len(lines), a.guideScroll+viewRows)
	pct := 100
	if len(lines) > 0 {
		pct = (end * 100) / len(lines)
	}

	var b strings.Builder
	a.renderTopChrome(&b, totalW)
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	hdr := fmt.Sprintf("\033[1;36mTORQ USER GUIDE\033[0m  \033[2m(lines %d-%d of %d · %d%%)\033[0m",
		a.guideScroll+1, end, len(lines), pct)
	b.WriteString("\033[2m│\033[0m " + padVisible(hdr, totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	for i := a.guideScroll; i < end; i++ {
		b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible(lines[i], totalW-4), totalW-4) + " \033[2m│\033[0m\n")
	}

	a.renderStatusFooter(&b, totalW, "[1-5] Workspace  [↑/↓/PgUp/PgDn] Scroll Guide  [B] Back to Configure  [Q] Quit")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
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
