package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"torq/internal/benchmark"
	"torq/internal/cli"
	"torq/internal/config"
	"torq/internal/metrics"
	"torq/internal/output"
	"torq/internal/version"
)

type screenMode int

const (
	screenSetup screenMode = iota
	screenRunning
	screenReport
	screenPresets
	screenHistory
	screenHelp
	screenCurlImport
	screenSpecImport
)

type keyKind int

const (
	keyRune keyKind = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyPgUp
	keyPgDown
	keyHome
	keyEnd
	keyEnter
	keyBackspace
	keyEsc
	keyTab
	keyCtrlC
	keyPaste
)

type keyEvent struct {
	kind keyKind
	ch   rune
	text string
}

type fieldDef struct {
	label  string
	hint   string
	isBool bool
	get    func(cfg *config.Config) string
	set    func(cfg *config.Config, val string) error
	toggle func(cfg *config.Config)
}

type tabDef struct {
	name   string
	fields []fieldDef
}

// Run launches the interactive TUI workspace for configuring, running, and inspecting benchmarks.
func Run(ctx context.Context, cfg *config.Config) *metrics.Summary {
	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		if cfg.URL == "" {
			fmt.Fprintln(os.Stderr, "Error: interactive --tui requires a terminal; pass a target URL for non-interactive mode.")
			return nil
		}
		return benchmark.RunWithContext(ctx, cfg)
	}
	defer term.Restore(fd, oldState)

	out := os.Stdout
	fmt.Fprint(out, "\033[?1049h\033[?25l\033[?2004h")
	defer fmt.Fprint(out, "\033[?2004l\033[?25h\033[?1049l")

	app := &tuiApp{
		ctx:         ctx,
		cfg:         cfg,
		out:         out,
		keys:        startKeyReader(os.Stdin),
		presets:     buildPresets(),
		baselineIdx: -1,
		mode:        screenSetup,
	}
	app.tabs = buildTabs(app)

	if cfg.ConfigFile != "" {
		app.setStatus(fmt.Sprintf("Loaded config profile: %s", cfg.ConfigFile), false)
	} else {
		app.setStatus("Ready. Press [P] for presets, [T] pre-flight test, [R] run, [?] help.", false)
	}

	return app.loop()
}

type tuiApp struct {
	ctx          context.Context
	cfg          *config.Config
	out          io.Writer
	keys         <-chan keyEvent
	tabs         []tabDef
	presets      []presetDef
	activeTab    int
	cursor       int
	presetCursor int
	histCursor   int
	baselineIdx  int
	history      []runRecord
	mode         screenMode
	prevMode     screenMode
	editing      bool
	editBuf      string
	statusMsg    string
	statusErr    bool
	preFlightMsg string
	curlBuf      string
	specBuf      string
	bodyFilePath string
	lastSum      *metrics.Summary
	reportText   string
	reportTab    int
	scroll       int
	helpScroll   int
}

func (a *tuiApp) setStatus(msg string, isErr bool) {
	a.statusMsg = msg
	a.statusErr = isErr
}

func (a *tuiApp) currentFields() []fieldDef {
	return a.tabs[a.activeTab].fields
}

func (a *tuiApp) termSize() (int, int) {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 80 {
		w = 96
	}
	if err != nil || h < 20 {
		h = 28
	}
	return w, h
}

func (a *tuiApp) loop() *metrics.Summary {
	for {
		if a.ctx.Err() != nil {
			return a.lastSum
		}

		switch a.mode {
		case screenSetup:
			a.renderSetup()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				if quit := a.handleSetupKey(ev); quit {
					return a.lastSum
				}
			}

		case screenRunning:
			a.runBenchmarkLive()

		case screenReport:
			a.renderReport()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				if quit := a.handleReportKey(ev); quit {
					return a.lastSum
				}
			}

		case screenPresets:
			a.renderPresets()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				a.handlePresetsKey(ev)
			}

		case screenHistory:
			a.renderHistory()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				if quit := a.handleHistoryKey(ev); quit {
					return a.lastSum
				}
			}

		case screenHelp:
			a.renderHelp()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				if quit := a.handleHelpKey(ev); quit {
					return a.lastSum
				}
			}

		case screenCurlImport:
			a.renderCurlImport()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				a.handleCurlImportKey(ev)
			}

		case screenSpecImport:
			a.renderSpecImport()
			select {
			case <-a.ctx.Done():
				return a.lastSum
			case ev, ok := <-a.keys:
				if !ok {
					return a.lastSum
				}
				a.handleSpecImportKey(ev)
			}
		}
	}
}

func (a *tuiApp) handleSetupKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}

	fields := a.currentFields()

	if a.editing {
		switch ev.kind {
		case keyEsc:
			a.editing = false
			a.editBuf = ""
			a.setStatus("Edit cancelled.", false)
		case keyEnter:
			f := fields[a.cursor]
			if err := f.set(a.cfg, strings.TrimSpace(a.editBuf)); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Updated %s.", f.label), false)
			}
			a.editing = false
			a.editBuf = ""
		case keyBackspace:
			runes := []rune(a.editBuf)
			if len(runes) > 0 {
				a.editBuf = string(runes[:len(runes)-1])
			}
		case keyRune:
			a.editBuf += string(ev.ch)
		case keyPaste:
			a.editBuf += sanitizePaste(ev.text)
		}
		return false
	}

	switch ev.kind {
	case keyLeft:
		a.switchTab((a.activeTab - 1 + len(a.tabs)) % len(a.tabs))
	case keyRight:
		a.switchTab((a.activeTab + 1) % len(a.tabs))
	case keyUp:
		if a.cursor > 0 {
			a.cursor--
		}
	case keyDown, keyTab:
		if a.cursor < len(fields)-1 {
			a.cursor++
		} else if ev.kind == keyTab {
			a.cursor = 0
		}
	case keyEnter:
		f := fields[a.cursor]
		if f.isBool && f.toggle != nil {
			f.toggle(a.cfg)
			a.setStatus(fmt.Sprintf("Toggled %s.", f.label), false)
		} else {
			a.editing = true
			a.editBuf = f.get(a.cfg)
			a.setStatus("Editing... [Enter] save  [Esc] cancel", false)
		}
	case keyRune:
		switch ev.ch {
		case 'q', 'Q':
			return true
		case '1', '2', '3', '4':
			idx := int(ev.ch - '1')
			if idx >= 0 && idx < len(a.tabs) {
				a.switchTab(idx)
			}
		case 'k':
			if a.cursor > 0 {
				a.cursor--
			}
		case 'j':
			if a.cursor < len(fields)-1 {
				a.cursor++
			}
		case ' ':
			f := fields[a.cursor]
			if f.isBool && f.toggle != nil {
				f.toggle(a.cfg)
				a.setStatus(fmt.Sprintf("Toggled %s.", f.label), false)
			}
		case 'r', 'R':
			if err := cli.ValidateForRun(a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.mode = screenRunning
			}
		case 'p', 'P':
			a.mode = screenPresets
		case 'i', 'I':
			a.curlBuf = ""
			a.mode = screenCurlImport
		case 'o', 'O':
			a.specBuf = ""
			a.mode = screenSpecImport
		case 'g', 'G':
			a.exportCIWorkflow()
		case 't', 'T':
			a.setStatus("Running pre-flight check...", false)
			a.renderSetup()
			msg, isErr := runPreFlight(a.ctx, a.cfg)
			a.preFlightMsg = msg
			a.setStatus(msg, isErr)
		case 'h', 'H':
			a.prevMode = screenSetup
			a.mode = screenHistory
		case '?':
			a.helpScroll = 0
			a.prevMode = screenSetup
			a.mode = screenHelp
		case 'l', 'L':
			path := strings.TrimSpace(a.cfg.ConfigFile)
			if path == "" {
				path = "torq.example.json"
			}
			if err := cli.LoadConfigInto(path, a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Loaded config: %s", path), false)
			}
		case 's', 'S':
			path := strings.TrimSpace(a.cfg.ConfigFile)
			if path == "" {
				path = "torq.config.json"
			}
			if err := cli.SaveConfigFile(path, a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Saved config: %s", path), false)
			}
		}
	}
	return false
}

func (a *tuiApp) switchTab(idx int) {
	a.activeTab = idx
	a.cursor = 0
}

func (a *tuiApp) runBenchmarkLive() {
	runCtx, cancelRun := context.WithCancel(a.ctx)
	defer cancelRun()

	progress := &benchmark.Progress{TrackLatency: true}
	done := make(chan *metrics.Summary, 1)

	go func() {
		done <- benchmark.RunWithProgress(runCtx, a.cfg, progress)
	}()

	totalDur := a.cfg.Duration
	if a.cfg.StepLoad {
		totalDur = 0
	}

	start := time.Now()
	prevReqs := int64(0)
	prevTime := start
	var rpsHistory []float64

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	render := func(now time.Time) {
		elapsed := now.Sub(start)
		reqs := progress.Requests.Load()
		dt := now.Sub(prevTime).Seconds()
		curRPS := 0.0
		if dt > 0 {
			curRPS = float64(reqs-prevReqs) / dt
		}
		prevReqs = reqs
		prevTime = now

		if elapsed > 0 {
			rpsHistory = append(rpsHistory, curRPS)
			if len(rpsHistory) > 32 {
				rpsHistory = rpsHistory[len(rpsHistory)-32:]
			}
		}

		frame := benchmark.RenderTUIFrame(a.cfg, progress, elapsed, totalDur, curRPS, rpsHistory)
		fmt.Fprintf(a.out, "\033[H%s\033[J", frame)
	}

	render(time.Now())

	for {
		select {
		case sum := <-done:
			if a.cfg.CompareFile != "" {
				if comp, err := output.CompareBaseline(a.cfg.CompareFile, sum); err == nil {
					sum.Comparison = comp
				}
			} else if a.baselineIdx >= 0 && a.baselineIdx < len(a.history) {
				baseRec := a.history[a.baselineIdx]
				sum.Comparison = compareRunSummaries(fmt.Sprintf("Run #%d (%s)", baseRec.id, baseRec.timestamp.Format("15:04:05")), baseRec.summary, sum)
			}
			a.lastSum = sum
			a.reportTab = 0
			a.reportText = a.activeReportText()
			modeName := "STANDARD"
			if a.cfg.StepLoad {
				modeName = "STEP-LOAD"
			} else if len(a.cfg.Stages) > 0 {
				modeName = "STAGED"
			}
			a.history = append(a.history, runRecord{
				id:        len(a.history) + 1,
				timestamp: time.Now(),
				url:       a.cfg.URL,
				mode:      modeName,
				summary:   sum,
				report:    a.reportText,
			})
			a.scroll = 0
			a.setStatus("Benchmark complete. [E] Export JSON  [H] History  [B] Back  [R] Re-run", false)
			a.mode = screenReport
			return
		case <-ticker.C:
			render(time.Now())
		case ev, ok := <-a.keys:
			if !ok {
				cancelRun()
				continue
			}
			if ev.kind == keyCtrlC || ev.kind == keyEsc || (ev.kind == keyRune && (ev.ch == 'q' || ev.ch == 'Q')) {
				cancelRun()
			}
		}
	}
}

func (a *tuiApp) handleReportKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}
	lines := strings.Split(strings.TrimSpace(a.reportText), "\n")
	_, height := a.termSize()
	viewRows := maxInt(6, height-6)
	maxScroll := maxInt(0, len(lines)-viewRows)

	switch ev.kind {
	case keyUp:
		if a.scroll > 0 {
			a.scroll--
		}
	case keyDown:
		if a.scroll < maxScroll {
			a.scroll++
		}
	case keyPgUp:
		a.scroll = maxInt(0, a.scroll-10)
	case keyPgDown:
		a.scroll = minInt(maxScroll, a.scroll+10)
	case keyHome:
		a.scroll = 0
	case keyEnd:
		a.scroll = maxScroll
	case keyLeft:
		if a.lastSum != nil && len(a.lastSum.SwarmReports) > 0 {
			totalTabs := 1 + len(a.lastSum.SwarmReports)
			a.reportTab = (a.reportTab - 1 + totalTabs) % totalTabs
			a.reportText = a.activeReportText()
			a.scroll = 0
		}
	case keyRight, keyTab:
		if a.lastSum != nil && len(a.lastSum.SwarmReports) > 0 {
			totalTabs := 1 + len(a.lastSum.SwarmReports)
			a.reportTab = (a.reportTab + 1) % totalTabs
			a.reportText = a.activeReportText()
			a.scroll = 0
		}
	case keyRune:
		switch ev.ch {
		case 'q', 'Q':
			return true
		case 'b', 'B':
			a.mode = screenSetup
			a.setStatus("Ready. Edit options or press [R] to run again.", false)
		case 'r', 'R':
			if err := cli.ValidateForRun(a.cfg); err != nil {
				a.mode = screenSetup
				a.setStatus(err.Error(), true)
			} else {
				a.mode = screenRunning
			}
		case 'e', 'E':
			a.exportReportJSON()
		case 'm', 'M':
			a.exportReportMarkdown()
		case 'w', 'W':
			a.exportReportHTML()
		case 'g', 'G':
			a.exportCIWorkflow()
		case 'h', 'H':
			a.prevMode = screenReport
			a.mode = screenHistory
		case '?':
			a.helpScroll = 0
			a.prevMode = screenReport
			a.mode = screenHelp
		case 'k':
			if a.scroll > 0 {
				a.scroll--
			}
		case 'j':
			if a.scroll < maxScroll {
				a.scroll++
			}
		}
	}
	return false
}

func (a *tuiApp) activeReportLabel() string {
	if a.lastSum != nil && a.reportTab > 0 && a.reportTab <= len(a.lastSum.SwarmReports) {
		return a.lastSum.SwarmReports[a.reportTab-1].URL
	}
	return a.cfg.URL
}

func (a *tuiApp) activeReportText() string {
	if a.lastSum == nil {
		return ""
	}
	if a.reportTab > 0 && a.reportTab <= len(a.lastSum.SwarmReports) {
		sr := a.lastSum.SwarmReports[a.reportTab-1]
		subCfg := *a.cfg
		subCfg.URL = sr.URL
		subCfg.URLs = nil
		return output.PrintTerminal(&subCfg, sr.Summary)
	}
	return output.PrintTerminal(a.cfg, a.lastSum)
}

func (a *tuiApp) exportReportJSON() {
	if a.lastSum == nil {
		return
	}
	path := strings.TrimSpace(a.cfg.OutFile)
	if path == "" {
		path = fmt.Sprintf("torq-report-%s.json", time.Now().Format("20060102-150405"))
	}
	jsonStr, err := output.PrintJSON(a.lastSum)
	if err != nil {
		a.setStatus(fmt.Sprintf("JSON export error: %v", err), true)
		return
	}
	if err := os.WriteFile(path, []byte(jsonStr), 0644); err != nil {
		a.setStatus(fmt.Sprintf("Failed to write %s: %v", path, err), true)
		return
	}
	a.setStatus(fmt.Sprintf("Exported JSON report to %s", path), false)
}

func (a *tuiApp) exportReportMarkdown() {
	if a.lastSum == nil {
		return
	}
	path := fmt.Sprintf("torq-report-%s.md", time.Now().Format("20060102-150405"))
	md := output.PrintMarkdown(a.cfg, a.lastSum)
	if err := os.WriteFile(path, []byte(md), 0644); err != nil {
		a.setStatus(fmt.Sprintf("Failed to write %s: %v", path, err), true)
		return
	}
	a.setStatus(fmt.Sprintf("Exported Markdown report to %s", path), false)
}

func (a *tuiApp) exportReportHTML() {
	if a.lastSum == nil {
		return
	}
	path := fmt.Sprintf("torq-report-%s.html", time.Now().Format("20060102-150405"))
	doc := output.PrintHTML(a.cfg, a.lastSum)
	if err := os.WriteFile(path, []byte(doc), 0644); err != nil {
		a.setStatus(fmt.Sprintf("Failed to write %s: %v", path, err), true)
		return
	}
	a.setStatus(fmt.Sprintf("Exported HTML report to %s", path), false)
}

func (a *tuiApp) exportCIWorkflow() {
	path := "torq-benchmark.yml"
	yaml := generateCIWorkflowYAML(a.cfg)
	if err := os.WriteFile(path, []byte(yaml), 0644); err != nil {
		a.setStatus(fmt.Sprintf("Failed to write %s: %v", path, err), true)
		return
	}
	a.setStatus(fmt.Sprintf("Generated GitHub Actions CI workflow: %s", path), false)
}

func (a *tuiApp) handleCurlImportKey(ev keyEvent) {
	switch ev.kind {
	case keyEsc:
		a.curlBuf = ""
		a.mode = screenSetup
		a.setStatus("cURL import cancelled.", false)
	case keyEnter:
		if err := cli.ApplyCurlToConfig(a.curlBuf, a.cfg); err != nil {
			a.setStatus("cURL import failed: "+err.Error(), true)
		} else {
			a.setStatus(fmt.Sprintf("Imported %s %s (%d header(s))", a.cfg.Method, a.cfg.URL, len(a.cfg.Headers)), false)
		}
		a.curlBuf = ""
		a.mode = screenSetup
	case keyBackspace:
		runes := []rune(a.curlBuf)
		if len(runes) > 0 {
			a.curlBuf = string(runes[:len(runes)-1])
		}
	case keyRune:
		a.curlBuf += string(ev.ch)
	case keyPaste:
		a.curlBuf += sanitizePaste(ev.text)
	}
}

func (a *tuiApp) handleSpecImportKey(ev keyEvent) {
	switch ev.kind {
	case keyEsc:
		a.specBuf = ""
		a.mode = screenSetup
		a.setStatus("Spec import cancelled.", false)
	case keyEnter:
		path := strings.TrimSpace(a.specBuf)
		targets, kind, err := cli.ImportSpecAuto(path, a.cfg.BaseURL)
		if err != nil {
			a.setStatus("Spec import failed: "+err.Error(), true)
		} else {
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
			a.setStatus(fmt.Sprintf("Imported %d endpoint(s) from %s spec: %s", len(targets), kind, path), false)
		}
		a.specBuf = ""
		a.mode = screenSetup
	case keyBackspace:
		runes := []rune(a.specBuf)
		if len(runes) > 0 {
			a.specBuf = string(runes[:len(runes)-1])
		}
	case keyRune:
		a.specBuf += string(ev.ch)
	}
}

func (a *tuiApp) renderSetup() {
	termW, _ := a.termSize()
	totalW := minInt(114, maxInt(80, termW-2))

	var b strings.Builder
	b.WriteString("\033[H")

	// Top brand & mode bar
	modeBadge := "STANDARD"
	if len(a.cfg.URLs) > 1 {
		modeBadge = fmt.Sprintf("SWARM (%d URLs)", len(a.cfg.URLs))
	} else if a.cfg.StepLoad {
		modeBadge = "STEP-LOAD"
	} else if len(a.cfg.Stages) > 0 {
		modeBadge = "STAGED"
	}
	topTitle := fmt.Sprintf("\033[1;36mTORQ\033[0m \033[2mv%s\033[0m   \033[1mMode:\033[0m \033[33m%s\033[0m", version.Version, modeBadge)
	if a.cfg.ConfigFile != "" {
		topTitle += fmt.Sprintf("   \033[1mProfile:\033[0m \033[36m%s\033[0m", a.cfg.ConfigFile)
	}
	b.WriteString("\033[2m╭" + strings.Repeat("─", totalW-2) + "╮\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(topTitle, totalW-4) + " \033[2m│\033[0m\033[K\n")

	// Tab strip
	var tabParts []string
	for i, t := range a.tabs {
		label := fmt.Sprintf(" %d:%s ", i+1, t.name)
		if i == a.activeTab {
			tabParts = append(tabParts, "\033[1;30;46m"+label+"\033[0m")
		} else {
			tabParts = append(tabParts, "\033[2m"+label+"\033[0m")
		}
	}
	tabBar := strings.Join(tabParts, "  ")
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(tabBar, totalW-4) + " \033[2m│\033[0m\033[K\n")

	// Quick Action Toolbar
	toolbar := "\033[1;32m[R] ▶ Run\033[0m  \033[36m[T]\033[0m Ping  \033[36m[P]\033[0m Presets  \033[36m[I]\033[0m cURL  \033[36m[O]\033[0m OpenAPI/Postman  \033[36m[H]\033[0m History  \033[36m[G]\033[0m CI  \033[1;33m[?]\033[0m Guide"
	b.WriteString("\033[2m│\033[0m " + padVisible(toolbar, totalW-4) + " \033[2m│\033[0m\033[K\n")

	// Form fields (with optional 2nd column Profile Summary on wide terminals >= 104)
	fields := a.currentFields()
	if totalW >= 104 {
		rightW := 38
		leftW := totalW - rightW - 7
		b.WriteString("\033[2m├" + strings.Repeat("─", leftW+2) + "┬" + strings.Repeat("─", rightW+2) + "┤\033[0m\033[K\n")
		var leftLines []string
		for i, f := range fields {
			selected := i == a.cursor
			prefix := "  "
			labelStyled := fmt.Sprintf("%-20s", f.label)
			val := f.get(a.cfg)
			if val == "" {
				val = "\033[2m(unset)\033[0m"
			}
			if selected {
				prefix = "\033[1;36m❯ \033[0m"
				labelStyled = fmt.Sprintf("\033[1;36m%-20s\033[0m", f.label)
			}
			if selected && a.editing {
				val = fmt.Sprintf("\033[1;33m%s█\033[0m", a.editBuf)
			}
			line := prefix + labelStyled + " " + truncateVisible(val, leftW-25)
			leftLines = append(leftLines, padVisible(line, leftW))
		}

		validLine := "\033[1;32m✓ Ready to run\033[0m"
		if err := cli.ValidateForRun(a.cfg); err != nil {
			validLine = "\033[33m! " + truncateVisible(err.Error(), rightW-4) + "\033[0m"
		}
		baselineInfo := "\033[2mNone\033[0m"
		if a.cfg.CompareFile != "" {
			baselineInfo = truncateVisible(a.cfg.CompareFile, rightW-12)
		} else if a.baselineIdx >= 0 && a.baselineIdx < len(a.history) {
			baselineInfo = fmt.Sprintf("Run #%d", a.history[a.baselineIdx].id)
		}
		lastInfo := "\033[2mNo runs yet\033[0m"
		if a.lastSum != nil {
			lastInfo = fmt.Sprintf("%.1f RPS · P95 %s", a.lastSum.RequestsPerSec, a.lastSum.Latency.P95.Round(10*time.Microsecond))
		}

		rightLines := []string{
			"\033[1;36mProfile Summary\033[0m",
			fmt.Sprintf("Target:   %s", truncateVisible(orNone(a.cfg.URL), rightW-12)),
			fmt.Sprintf("Load:     %d conns · %d threads", a.cfg.Connections, a.cfg.Threads),
			fmt.Sprintf("Duration: %s (warmup %s)", a.cfg.Duration, a.cfg.Warmup),
			fmt.Sprintf("SLA:      %d rule(s)", len(a.cfg.Thresholds)),
			fmt.Sprintf("Baseline: %s", baselineInfo),
			fmt.Sprintf("Last Run: %s", truncateVisible(lastInfo, rightW-12)),
			validLine,
			"",
			"\033[1;36mQuick Guide\033[0m",
			"\033[2m1. Enter URL or [P]/[I]/[O]\033[0m",
			"\033[2m2. [T] Ping to verify\033[0m",
			"\033[2m3. [R] Run · [?] Full Guide\033[0m",
		}

		rows := maxInt(len(leftLines), len(rightLines))
		for i := 0; i < rows; i++ {
			l := strings.Repeat(" ", leftW)
			if i < len(leftLines) {
				l = leftLines[i]
			}
			r := strings.Repeat(" ", rightW)
			if i < len(rightLines) {
				r = padVisible(rightLines[i], rightW)
			}
			b.WriteString("\033[2m│\033[0m " + l + " \033[2m│\033[0m " + r + " \033[2m│\033[0m\033[K\n")
		}
		b.WriteString("\033[2m├" + strings.Repeat("─", leftW+2) + "┴" + strings.Repeat("─", rightW+2) + "┤\033[0m\033[K\n")
	} else {
		b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")
		for i, f := range fields {
			selected := i == a.cursor
			prefix := "  "
			labelStyled := fmt.Sprintf("%-22s", f.label)
			val := f.get(a.cfg)
			if val == "" {
				val = "\033[2m(unset)\033[0m"
			}
			if selected {
				prefix = "\033[1;36m❯ \033[0m"
				labelStyled = fmt.Sprintf("\033[1;36m%-22s\033[0m", f.label)
			}
			if selected && a.editing {
				val = fmt.Sprintf("\033[1;33m%s█\033[0m", a.editBuf)
			}
			line := prefix + labelStyled + " " + truncateVisible(val, totalW-30)
			b.WriteString("\033[2m│\033[0m " + padVisible(line, totalW-4) + " \033[2m│\033[0m\033[K\n")
		}
		b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")
	}

	// Hint + Equivalent CLI Command Preview
	hint := fields[a.cursor].hint
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mHint:\033[0m "+hint, totalW-4) + " \033[2m│\033[0m\033[K\n")

	cmdPreview := buildCLICommand(a.cfg)
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mCLI:\033[0m  "+truncateVisible(cmdPreview, totalW-11), totalW-4) + " \033[2m│\033[0m\033[K\n")

	// Validation & status bar
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\033[K\n")
	statusColor := "\033[32m"
	if a.statusErr {
		statusColor = "\033[1;31m"
	}
	b.WriteString("\033[2m│\033[0m " + padVisible(statusColor+a.statusMsg+"\033[0m", totalW-4) + " \033[2m│\033[0m\033[K\n")
	b.WriteString("\033[2m╰" + strings.Repeat("─", totalW-2) + "╯\033[0m\033[K\n")
	b.WriteString(" \033[2m[←/→] Tab  [Enter] Edit  [P] Presets  [I] cURL  [O] OpenAPI  [T] Test  [R] Run  [H] History  [?] Help  [Q] Quit\033[0m\033[K\n")
	b.WriteString("\033[J")

	fmt.Fprint(a.out, b.String())
}

func (a *tuiApp) handlePresetsKey(ev keyEvent) {
	switch ev.kind {
	case keyUp:
		if a.presetCursor > 0 {
			a.presetCursor--
		}
	case keyDown:
		if a.presetCursor < len(a.presets)-1 {
			a.presetCursor++
		}
	case keyEsc:
		a.mode = screenSetup
	case keyEnter:
		p := a.presets[a.presetCursor]
		p.apply(a.cfg)
		a.setStatus(fmt.Sprintf("Applied preset: %s", p.name), false)
		a.mode = screenSetup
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
		case 'b', 'B', 'q', 'Q':
			a.mode = screenSetup
		}
	}
}

func (a *tuiApp) handleHistoryKey(ev keyEvent) bool {
	switch ev.kind {
	case keyCtrlC:
		return true
	case keyUp:
		if a.histCursor > 0 {
			a.histCursor--
		}
	case keyDown:
		if a.histCursor < len(a.history)-1 {
			a.histCursor++
		}
	case keyEsc:
		a.mode = a.prevMode
	case keyEnter:
		if a.histCursor >= 0 && a.histCursor < len(a.history) {
			rec := a.history[a.histCursor]
			a.lastSum = rec.summary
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
			a.mode = a.prevMode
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
					a.setStatus(fmt.Sprintf("Pinned Run #%d as baseline.", a.history[a.histCursor].id), false)
				}
			}
		}
	}
	return false
}

func orNone(s string) string {
	if s == "" {
		return "(unset)"
	}
	return s
}

func (a *tuiApp) renderReport() {
	termW, height := a.termSize()
	totalW := minInt(114, maxInt(80, termW-2))
	viewRows := maxInt(6, height-6)
	lines := strings.Split(strings.TrimSpace(a.reportText), "\n")

	if a.scroll > len(lines)-1 {
		a.scroll = maxInt(0, len(lines)-1)
	}
	end := minInt(len(lines), a.scroll+viewRows)

	var b strings.Builder
	b.WriteString("\033[H")
	pct := 100
	if len(lines) > 0 {
		pct = (end * 100) / len(lines)
	}
	b.WriteString(fmt.Sprintf("\033[1;36mTORQ REPORT\033[0m  \033[2m%s (lines %d-%d of %d · %d%%)\033[0m\033[K\n",
		a.activeReportLabel(), a.scroll+1, end, len(lines), pct))
	if a.lastSum != nil && len(a.lastSum.SwarmReports) > 0 {
		var rTabs []string
		if a.reportTab == 0 {
			rTabs = append(rTabs, "\033[1;30;46m Overall \033[0m")
		} else {
			rTabs = append(rTabs, "\033[2m Overall \033[0m")
		}
		for i, sr := range a.lastSum.SwarmReports {
			lbl := fmt.Sprintf(" %d:%s ", i+1, truncateVisible(sr.URL, 22))
			if a.reportTab == i+1 {
				rTabs = append(rTabs, "\033[1;30;46m"+lbl+"\033[0m")
			} else {
				rTabs = append(rTabs, "\033[2m"+lbl+"\033[0m")
			}
		}
		b.WriteString(" " + strings.Join(rTabs, " ") + "\033[K\n")
	}
	b.WriteString("\033[2m" + strings.Repeat("─", totalW) + "\033[0m\033[K\n")

	for i := a.scroll; i < end; i++ {
		b.WriteString(lines[i] + "\033[K\n")
	}

	b.WriteString("\033[2m" + strings.Repeat("─", totalW) + "\033[0m\033[K\n")
	statusColor := "\033[32m"
	if a.statusErr {
		statusColor = "\033[1;31m"
	}
	b.WriteString(" " + statusColor + a.statusMsg + "\033[0m\033[K\n")
	b.WriteString(" \033[2m[↑/↓] Scroll  [E] JSON  [M] Markdown  [W] HTML  [H] History  [B] Back  [R] Re-run  [Q] Quit\033[0m\033[K\n")
	b.WriteString("\033[J")

	fmt.Fprint(a.out, b.String())
}

func buildCLICommand(c *config.Config) string {
	var parts []string
	parts = append(parts, "torq")
	if c.ConfigFile != "" {
		parts = append(parts, fmt.Sprintf("--config %q", c.ConfigFile))
	}
	if c.StepLoad {
		parts = append(parts, "--step-load",
			fmt.Sprintf("--step-conns %d", c.StepConns),
			fmt.Sprintf("--step-duration %s", c.StepDuration),
			fmt.Sprintf("--max-latency %s", c.MaxLatency),
			fmt.Sprintf("--max-error-rate %.1f", c.MaxErrorRate),
		)
	} else if c.StagesRaw != "" {
		parts = append(parts, fmt.Sprintf("--stages %q", c.StagesRaw))
	} else {
		parts = append(parts, fmt.Sprintf("-c %d", c.Connections), fmt.Sprintf("-d %s", c.Duration))
		if c.RampUp > 0 {
			parts = append(parts, fmt.Sprintf("--ramp-up %s", c.RampUp))
		}
		if c.RampDown > 0 {
			parts = append(parts, fmt.Sprintf("--ramp-down %s", c.RampDown))
		}
	}
	parts = append(parts, fmt.Sprintf("-t %d", c.Threads))
	if c.Warmup > 0 {
		parts = append(parts, fmt.Sprintf("-w %s", c.Warmup))
	}
	if c.Rate > 0 {
		parts = append(parts, fmt.Sprintf("-r %d", c.Rate))
	}
	if c.Method != "" && c.Method != "GET" {
		parts = append(parts, "-X "+c.Method)
	}
	for _, h := range c.Headers {
		parts = append(parts, fmt.Sprintf("-H %q", h))
	}
	if len(c.Body) > 0 {
		parts = append(parts, fmt.Sprintf("-b %q", string(c.Body)))
	}
	if c.Insecure {
		parts = append(parts, "-k")
	}
	if c.DisableKeepAlives {
		parts = append(parts, "--no-keepalive")
	}
	if c.ThresholdsRaw != "" {
		parts = append(parts, fmt.Sprintf("--thresholds %q", c.ThresholdsRaw))
	}
	if c.CompareFile != "" {
		parts = append(parts, fmt.Sprintf("--compare %q", c.CompareFile))
	}
	if c.OpenAPIFile != "" {
		parts = append(parts, fmt.Sprintf("--openapi %q", c.OpenAPIFile))
	} else if c.PostmanFile != "" {
		parts = append(parts, fmt.Sprintf("--postman %q", c.PostmanFile))
	} else if len(c.URLs) > 0 && c.URLsFile == "" {
		parts = append(parts, fmt.Sprintf("--urls %q", strings.Join(c.URLs, ",")))
	} else if c.URLsFile != "" {
		parts = append(parts, fmt.Sprintf("--urls-file %q", c.URLsFile))
	}
	if c.BaseURL != "" && (c.OpenAPIFile != "" || c.PostmanFile != "") {
		parts = append(parts, fmt.Sprintf("--base-url %q", c.BaseURL))
	}
	if c.URL != "" && len(c.URLs) <= 1 && c.OpenAPIFile == "" && c.PostmanFile == "" {
		parts = append(parts, c.URL)
	} else if len(c.URLs) == 0 && len(c.Targets) == 0 {
		parts = append(parts, "<url>")
	}
	return strings.Join(parts, " ")
}

func buildTabs(a *tuiApp) []tabDef {
	methods := []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"}

	return []tabDef{
		{
			name: "Target & HTTP",
			fields: []fieldDef{
				{
					label: "Target URL",
					hint:  "HTTP or HTTPS endpoint (e.g. http://localhost:3000/api)",
					get:   func(c *config.Config) string { return c.URL },
					set:   func(c *config.Config, v string) error { c.URL = v; return nil },
				},
				{
					label: "Swarm URLs (--urls)",
					hint:  "Comma-separated URLs to hit concurrently (e.g. http://a/1, http://a/2)",
					get:   func(c *config.Config) string { return c.URLsRaw },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.URLsRaw = ""
							c.URLs = nil
							return nil
						}
						urls, err := cli.ResolveSwarmURLs(v, c.URLsFile, "")
						if err != nil {
							return err
						}
						c.URLsRaw = v
						c.URLs = urls
						if c.URL == "" && len(urls) > 0 {
							c.URL = urls[0]
						}
						return nil
					},
				},
				{
					label: "URLs File",
					hint:  "Load Swarm URLs from file (one per line, # comments allowed)",
					get:   func(c *config.Config) string { return c.URLsFile },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.URLsFile = ""
							return nil
						}
						urls, err := cli.ResolveSwarmURLs(c.URLsRaw, v, "")
						if err != nil {
							return err
						}
						c.URLsFile = v
						c.URLs = urls
						if c.URL == "" && len(urls) > 0 {
							c.URL = urls[0]
						}
						return nil
					},
				},
				{
					label: "HTTP Method",
					hint:  "Press Enter to edit or Space to cycle (GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS)",
					get:   func(c *config.Config) string { return c.Method },
					set: func(c *config.Config, v string) error {
						m := strings.ToUpper(strings.TrimSpace(v))
						if m == "" {
							c.Method = "GET"
							return nil
						}
						if !cli.IsValidHTTPMethod(m) {
							return fmt.Errorf("invalid HTTP method %q (use GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS)", v)
						}
						c.Method = m
						return nil
					},
					toggle: func(c *config.Config) {
						for i, m := range methods {
							if m == strings.ToUpper(c.Method) {
								c.Method = methods[(i+1)%len(methods)]
								return
							}
						}
						c.Method = "GET"
					},
				},
				{
					label: "Headers (-H)",
					hint:  "Semicolon-separated headers (e.g. Content-Type: application/json; X-Test: 1)",
					get:   func(c *config.Config) string { return strings.Join(c.Headers, "; ") },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.Headers = nil
							return nil
						}
						var list []string
						for _, p := range strings.Split(v, ";") {
							if s := strings.TrimSpace(p); s != "" {
								list = append(list, s)
							}
						}
						c.Headers = list
						return nil
					},
				},
				{
					label: "Body (-b)",
					hint:  "Inline request payload (e.g. {\"hello\":\"world\"})",
					get:   func(c *config.Config) string { return string(c.Body) },
					set:   func(c *config.Config, v string) error { c.Body = []byte(v); return nil },
				},
				{
					label: "Body File",
					hint:  "Load request payload from a file (e.g. ./payload.json)",
					get:   func(c *config.Config) string { return a.bodyFilePath },
					set: func(c *config.Config, v string) error {
						if v == "" {
							a.bodyFilePath = ""
							return nil
						}
						data, err := os.ReadFile(v)
						if err != nil {
							return fmt.Errorf("failed to read body file %q: %w", v, err)
						}
						a.bodyFilePath = v
						c.Body = data
						return nil
					},
				},
				{
					label: "Timeout",
					hint:  "Per-request timeout duration (e.g. 5s, 2s)",
					get:   func(c *config.Config) string { return c.Timeout.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d <= 0 {
							return fmt.Errorf("invalid timeout %q", v)
						}
						c.Timeout = d
						return nil
					},
				},
				{
					label:  "Insecure TLS (-k)",
					hint:   "Skip TLS certificate verification for local/self-signed servers",
					isBool: true,
					get:    func(c *config.Config) string { return fmtBool(c.Insecure) },
					toggle: func(c *config.Config) { c.Insecure = !c.Insecure },
				},
				{
					label:  "No Keep-Alive",
					hint:   "Disable TCP connection reuse (fresh dial per request)",
					isBool: true,
					get:    func(c *config.Config) string { return fmtBool(c.DisableKeepAlives) },
					toggle: func(c *config.Config) { c.DisableKeepAlives = !c.DisableKeepAlives },
				},
			},
		},
		{
			name: "Load & Stages",
			fields: []fieldDef{
				{
					label: "Connections (-c)",
					hint:  "Concurrent HTTP connections (e.g. 10, 50, 200)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.Connections) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n <= 0 {
							return fmt.Errorf("connections must be > 0")
						}
						c.Connections = n
						return nil
					},
				},
				{
					label: "Threads (-t)",
					hint:  "Worker dispatcher threads (e.g. 2, 4, 8)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.Threads) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n <= 0 || n > cli.MaxThreads {
							return fmt.Errorf("threads must be 1..%d", cli.MaxThreads)
						}
						c.Threads = n
						return nil
					},
				},
				{
					label: "Duration (-d)",
					hint:  "Total test duration (e.g. 10s, 30s, 1m)",
					get:   func(c *config.Config) string { return c.Duration.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d <= 0 {
							return fmt.Errorf("invalid duration %q", v)
						}
						c.Duration = d
						return nil
					},
				},
				{
					label: "Warmup (-w)",
					hint:  "Unrecorded warmup duration before metrics start (e.g. 2s)",
					get:   func(c *config.Config) string { return c.Warmup.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d < 0 {
							return fmt.Errorf("invalid warmup %q", v)
						}
						c.Warmup = d
						return nil
					},
				},
				{
					label: "Rate Limit (-r)",
					hint:  "Max requests/sec across all workers (0 = unlimited)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.Rate) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n < 0 {
							return fmt.Errorf("rate must be >= 0")
						}
						c.Rate = n
						return nil
					},
				},
				{
					label: "Ramp Up",
					hint:  "Linear ramp from 1 to Connections (e.g. 5s)",
					get:   func(c *config.Config) string { return c.RampUp.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d < 0 {
							return fmt.Errorf("invalid ramp-up %q", v)
						}
						c.RampUp = d
						return nil
					},
				},
				{
					label: "Ramp Down",
					hint:  "Linear ramp from Connections down to 1 (e.g. 5s)",
					get:   func(c *config.Config) string { return c.RampDown.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d < 0 {
							return fmt.Errorf("invalid ramp-down %q", v)
						}
						c.RampDown = d
						return nil
					},
				},
				{
					label: "Stages (--stages)",
					hint:  "Multi-stage load (e.g. 5s:1->20, 15s:20, 5s:20->0)",
					get:   func(c *config.Config) string { return c.StagesRaw },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.StagesRaw = ""
							c.Stages = nil
							return nil
						}
						stages, err := cli.ParseStages(v)
						if err != nil {
							return err
						}
						c.StagesRaw = v
						c.Stages = stages
						var total time.Duration
						for _, s := range stages {
							total += s.Duration
						}
						c.Duration = total
						return nil
					},
				},
				{
					label: "CPUs (GOMAXPROCS)",
					hint:  "OS CPU cores to use (0 = match threads/auto)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.CPUs) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n < 0 {
							return fmt.Errorf("cpus must be >= 0")
						}
						c.CPUs = n
						return nil
					},
				},
			},
		},
		{
			name: "Step-Load & SLA",
			fields: []fieldDef{
				{
					label:  "Step-Load Mode",
					hint:   "Auto-increment connections until latency/error limit is hit",
					isBool: true,
					get:    func(c *config.Config) string { return fmtBool(c.StepLoad) },
					toggle: func(c *config.Config) { c.StepLoad = !c.StepLoad },
				},
				{
					label: "Step Conns",
					hint:  "Connections added per step (default: 10)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.StepConns) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n <= 0 {
							return fmt.Errorf("step-conns must be > 0")
						}
						c.StepConns = n
						return nil
					},
				},
				{
					label: "Step Duration",
					hint:  "Time held at each concurrency step (default: 5s)",
					get:   func(c *config.Config) string { return c.StepDuration.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d <= 0 {
							return fmt.Errorf("invalid step-duration %q", v)
						}
						c.StepDuration = d
						return nil
					},
				},
				{
					label: "Max Latency (Break)",
					hint:  "Stop step-load if P95 exceeds this (e.g. 500ms)",
					get:   func(c *config.Config) string { return c.MaxLatency.String() },
					set: func(c *config.Config, v string) error {
						d, err := time.ParseDuration(v)
						if err != nil || d <= 0 {
							return fmt.Errorf("invalid max-latency %q", v)
						}
						c.MaxLatency = d
						return nil
					},
				},
				{
					label: "Max Error Rate %",
					hint:  "Stop step-load if error rate exceeds % (e.g. 1.0)",
					get:   func(c *config.Config) string { return fmt.Sprintf("%.1f", c.MaxErrorRate) },
					set: func(c *config.Config, v string) error {
						f, err := strconv.ParseFloat(v, 64)
						if err != nil || f < 0 {
							return fmt.Errorf("max-error-rate must be >= 0")
						}
						c.MaxErrorRate = f
						return nil
					},
				},
				{
					label: "Max Conns Ceiling",
					hint:  "Safety max connections for step-load (default: 1000)",
					get:   func(c *config.Config) string { return strconv.Itoa(c.MaxConns) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n <= 0 {
							return fmt.Errorf("max-conns must be > 0")
						}
						c.MaxConns = n
						return nil
					},
				},
				{
					label: "SLA Thresholds",
					hint:  "Pass/fail rules (e.g. p95<150ms, error-rate<1.0, rps>1000)",
					get:   func(c *config.Config) string { return c.ThresholdsRaw },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.ThresholdsRaw = ""
							c.Thresholds = nil
							return nil
						}
						rules, err := cli.ParseThresholds(v)
						if err != nil {
							return err
						}
						c.ThresholdsRaw = v
						c.Thresholds = rules
						return nil
					},
				},
			},
		},
		{
			name: "Profiles & Output",
			fields: []fieldDef{
				{
					label: "Config File",
					hint:  "JSON profile path (press [L] to load, [S] to save)",
					get:   func(c *config.Config) string { return c.ConfigFile },
					set: func(c *config.Config, v string) error {
						if v == "" {
							c.ConfigFile = ""
							return nil
						}
						if _, err := os.Stat(v); err == nil {
							return cli.LoadConfigInto(v, c)
						}
						c.ConfigFile = v
						return nil
					},
				},
				{
					label: "Compare Baseline",
					hint:  "Path to saved --json report for regression diff",
					get:   func(c *config.Config) string { return c.CompareFile },
					set: func(c *config.Config, v string) error {
						if v != "" {
							if _, err := os.Stat(v); err != nil {
								return fmt.Errorf("baseline file not found: %s", v)
							}
						}
						c.CompareFile = v
						return nil
					},
				},
				{
					label: "Output File (-o)",
					hint:  "Optional file path for report/JSON export",
					get:   func(c *config.Config) string { return c.OutFile },
					set:   func(c *config.Config, v string) error { c.OutFile = v; return nil },
				},
				{
					label: "Base URL Override",
					hint:  "Override server URL for OpenAPI / Postman imports (e.g. http://localhost:3000)",
					get:   func(c *config.Config) string { return c.BaseURL },
					set:   func(c *config.Config, v string) error { c.BaseURL = v; return nil },
				},
			},
		},
	}
}

func fmtBool(v bool) string {
	if v {
		return "\033[1;32m[✓ ON]\033[0m"
	}
	return "\033[2m[  OFF]\033[0m"
}

func startKeyReader(r io.Reader) <-chan keyEvent {
	ch := make(chan keyEvent, 16)
	go func() {
		defer close(ch)
		buf := make([]byte, 4096)
		inPaste := false
		var pasteBuf strings.Builder
		const pasteStart = "\033[200~"
		const pasteEnd = "\033[201~"

		for {
			n, err := r.Read(buf)
			if err != nil || n == 0 {
				return
			}
			chunk := string(buf[:n])
			for len(chunk) > 0 {
				if inPaste {
					if endIdx := strings.Index(chunk, pasteEnd); endIdx != -1 {
						pasteBuf.WriteString(chunk[:endIdx])
						ch <- keyEvent{kind: keyPaste, text: pasteBuf.String()}
						pasteBuf.Reset()
						inPaste = false
						chunk = chunk[endIdx+len(pasteEnd):]
					} else {
						pasteBuf.WriteString(chunk)
						chunk = ""
					}
					continue
				}
				if startIdx := strings.Index(chunk, pasteStart); startIdx == 0 {
					inPaste = true
					chunk = chunk[len(pasteStart):]
					continue
				} else if startIdx > 0 {
					sub := chunk[:startIdx]
					chunk = chunk[startIdx:]
					emitKeyBytes([]byte(sub), ch)
					continue
				}
				emitKeyBytes([]byte(chunk), ch)
				chunk = ""
			}
		}
	}()
	return ch
}

func emitKeyBytes(buf []byte, ch chan<- keyEvent) {
	n := len(buf)
	for i := 0; i < n; {
		b := buf[i]
		switch {
		case b == 3:
			ch <- keyEvent{kind: keyCtrlC}
			i++
		case b == '\r' || b == '\n':
			ch <- keyEvent{kind: keyEnter}
			i++
		case b == '\t':
			ch <- keyEvent{kind: keyTab}
			i++
		case b == 127 || b == 8:
			ch <- keyEvent{kind: keyBackspace}
			i++
		case b == 27:
			if i+2 < n && buf[i+1] == '[' {
				switch buf[i+2] {
				case 'A':
					ch <- keyEvent{kind: keyUp}
					i += 3
					continue
				case 'B':
					ch <- keyEvent{kind: keyDown}
					i += 3
					continue
				case 'C':
					ch <- keyEvent{kind: keyRight}
					i += 3
					continue
				case 'D':
					ch <- keyEvent{kind: keyLeft}
					i += 3
					continue
				case 'H':
					ch <- keyEvent{kind: keyHome}
					i += 3
					continue
				case 'F':
					ch <- keyEvent{kind: keyEnd}
					i += 3
					continue
				case '5':
					if i+3 < n && buf[i+3] == '~' {
						ch <- keyEvent{kind: keyPgUp}
						i += 4
						continue
					}
				case '6':
					if i+3 < n && buf[i+3] == '~' {
						ch <- keyEvent{kind: keyPgDown}
						i += 4
						continue
					}
				}
			}
			ch <- keyEvent{kind: keyEsc}
			i++
		case b >= 32 && b < 127:
			ch <- keyEvent{kind: keyRune, ch: rune(b)}
			i++
		default:
			i++
		}
	}
}

func sanitizePaste(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

func padVisible(s string, width int) string {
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

func truncateVisible(s string, maxLen int) string {
	if maxLen <= 3 {
		return s
	}
	vis := 0
	inEsc := false
	for i, r := range s {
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
		if vis >= maxLen-3 {
			return s[:i] + "...\033[0m"
		}
	}
	return s
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
