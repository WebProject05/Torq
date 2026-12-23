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
	screenConfigure screenMode = iota
	screenPresets
	screenImport
	screenHistory
	screenGuide
	screenRunning
	screenReport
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
	keyCtrlU
	keyPaste
)

type keyEvent struct {
	kind keyKind
	ch   rune
	text string
}

type fieldOption struct {
	value  string
	desc   string
	append bool
}

type fieldDef struct {
	label   string
	hint    string
	isBool  bool
	isAct   bool
	options []fieldOption
	get     func(cfg *config.Config) string
	set     func(cfg *config.Config, val string) error
	toggle  func(cfg *config.Config)
	action  func()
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
		if cfg.URL == "" && len(cfg.URLs) == 0 && len(cfg.Targets) == 0 {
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
		mode:        screenConfigure,
	}
	app.tabs = buildTabs(app)
	app.importItems = buildImportItems(app)

	if cfg.ConfigFile != "" {
		app.setStatus(fmt.Sprintf("Loaded config profile: %s", cfg.ConfigFile), false)
	} else {
		app.setStatus("Welcome to Torq. Use [1-5] workspaces, [↑/↓] move, [Enter] edit/select, [R] run.", false)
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
	importItems  []importItem
	activeTab    int
	cursor       int
	presetCursor int
	importCursor int
	histCursor   int
	baselineIdx  int
	history      []runRecord
	mode         screenMode
	prevMode     screenMode
	editing      bool
	editBuf      string
	optCursor    int
	confirmReset bool
	importInput  bool
	importBuf    string
	statusMsg    string
	statusErr    bool
	lastPing     string
	bodyFilePath string
	forceW       int
	forceH       int
	lastSum      *metrics.Summary
	reportText   string
	reportTab    int
	scroll       int
	guideScroll  int
}

func (a *tuiApp) setStatus(msg string, isErr bool) {
	a.statusMsg = msg
	a.statusErr = isErr
}

func (a *tuiApp) currentFields() []fieldDef {
	return a.tabs[a.activeTab].fields
}

func (a *tuiApp) termSize() (int, int) {
	if a.forceW > 0 && a.forceH > 0 {
		return a.forceW, a.forceH
	}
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
		case screenConfigure:
			if a.editing {
				a.renderFieldPopup()
			} else {
				a.renderConfigure()
			}
			if quit := a.waitAndHandle(a.handleConfigureKey); quit {
				return a.lastSum
			}

		case screenPresets:
			a.renderPresets()
			if quit := a.waitAndHandle(a.handlePresetsKey); quit {
				return a.lastSum
			}

		case screenImport:
			a.renderImport()
			if quit := a.waitAndHandle(a.handleImportKey); quit {
				return a.lastSum
			}

		case screenHistory:
			a.renderHistory()
			if quit := a.waitAndHandle(a.handleHistoryKey); quit {
				return a.lastSum
			}

		case screenGuide:
			a.renderGuide()
			if quit := a.waitAndHandle(a.handleGuideKey); quit {
				return a.lastSum
			}

		case screenRunning:
			a.runBenchmarkLive()

		case screenReport:
			a.renderReport()
			if quit := a.waitAndHandle(a.handleReportKey); quit {
				return a.lastSum
			}
		}
	}
}

func (a *tuiApp) waitAndHandle(fn func(keyEvent) bool) bool {
	lastW, lastH := a.termSize()
	resizeTick := time.NewTicker(300 * time.Millisecond)
	defer resizeTick.Stop()

	for {
		select {
		case <-a.ctx.Done():
			return true
		case <-resizeTick.C:
			w, h := a.termSize()
			if w != lastW || h != lastH {
				return false
			}
		case ev, ok := <-a.keys:
			if !ok {
				return true
			}
			return fn(ev)
		}
	}
}

func (a *tuiApp) handleTopNav(ev keyEvent) bool {
	if ev.kind != keyRune {
		return false
	}
	switch ev.ch {
	case '1':
		a.mode = screenConfigure
		return true
	case '2':
		a.mode = screenPresets
		return true
	case '3':
		a.importInput = false
		a.importBuf = ""
		a.mode = screenImport
		return true
	case '4':
		a.prevMode = a.mode
		a.mode = screenHistory
		return true
	case '5', '?':
		a.guideScroll = 0
		a.prevMode = a.mode
		a.mode = screenGuide
		return true
	}
	return false
}

func (a *tuiApp) handleConfigureKey(ev keyEvent) bool {
	if ev.kind == keyCtrlC {
		return true
	}

	fields := a.currentFields()

	if a.editing {
		f := fields[a.cursor]
		switch ev.kind {
		case keyEsc:
			a.editing = false
			a.editBuf = ""
			a.optCursor = -1
			a.setStatus("Edit cancelled.", false)
		case keyUp:
			if a.optCursor >= 0 {
				a.optCursor--
			}
		case keyDown:
			if len(f.options) > 0 && a.optCursor < len(f.options)-1 {
				a.optCursor++
			}
		case keyHome:
			if len(f.options) > 0 {
				a.optCursor = 0
			}
		case keyEnd:
			if len(f.options) > 0 {
				a.optCursor = len(f.options) - 1
			}
		case keyTab, keyRight:
			if a.optCursor >= 0 && a.optCursor < len(f.options) {
				opt := f.options[a.optCursor]
				a.editBuf = mergeOptionValue(a.editBuf, opt)
				a.optCursor = -1
			}
		case keyEnter:
			val := strings.TrimSpace(a.editBuf)
			if a.optCursor >= 0 && a.optCursor < len(f.options) {
				opt := f.options[a.optCursor]
				val = mergeOptionValue(f.get(a.cfg), opt)
			}
			if err := f.set(a.cfg, val); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Updated %s.", f.label), false)
			}
			a.editing = false
			a.editBuf = ""
			a.optCursor = -1
		case keyCtrlU:
			a.optCursor = -1
			a.editBuf = ""
		case keyBackspace:
			a.optCursor = -1
			runes := []rune(a.editBuf)
			if len(runes) > 0 {
				a.editBuf = string(runes[:len(runes)-1])
			}
		case keyRune:
			a.optCursor = -1
			a.editBuf += string(ev.ch)
		case keyPaste:
			a.optCursor = -1
			a.editBuf += sanitizePaste(ev.text)
		}
		return false
	}

	if a.confirmReset {
		switch ev.kind {
		case keyEsc:
			a.confirmReset = false
			a.setStatus("Reset cancelled.", false)
		case keyEnter:
			a.confirmReset = false
			a.resetConfigDefaults()
		case keyRune:
			switch ev.ch {
			case 'y', 'Y':
				a.confirmReset = false
				a.resetConfigDefaults()
			case 'n', 'N':
				a.confirmReset = false
				a.setStatus("Reset cancelled.", false)
			}
		}
		return false
	}

	if a.handleTopNav(ev) {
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
	case keyHome:
		a.cursor = 0
	case keyEnd:
		a.cursor = len(fields) - 1
	case keyDown, keyTab:
		if a.cursor < len(fields)-1 {
			a.cursor++
		} else if ev.kind == keyTab {
			a.cursor = 0
		}
	case keyEnter:
		f := fields[a.cursor]
		if f.isAct && f.action != nil {
			f.action()
		} else if f.isBool && f.toggle != nil {
			f.toggle(a.cfg)
			a.setStatus(fmt.Sprintf("Toggled %s.", f.label), false)
		} else {
			a.editing = true
			a.editBuf = f.get(a.cfg)
			a.optCursor = -1
			a.setStatus("Type manually or use [↑/↓] to pick an option. [Enter] Apply  [Esc] Cancel", false)
		}
	case keyRune:
		switch ev.ch {
		case 'q', 'Q':
			return true
		case '[':
			a.switchTab((a.activeTab - 1 + len(a.tabs)) % len(a.tabs))
		case ']':
			a.switchTab((a.activeTab + 1) % len(a.tabs))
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
			} else if f.isAct && f.action != nil {
				f.action()
			}
		case 'r', 'R':
			a.startBenchmark()
		case 't', 'T':
			a.runPreFlightAction()
		case 'g', 'G':
			a.exportCIWorkflow()
		case 's', 'S':
			path := strings.TrimSpace(a.cfg.ConfigFile)
			if path == "" {
				path = "torq.config.json"
			}
			if err := cli.SaveConfigFile(path, a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Saved config profile: %s", path), false)
			}
		case 'x', 'X':
			a.confirmReset = true
			a.setStatus("Reset all settings to defaults? [Y] Confirm  [N/Esc] Cancel", true)
		case 'l', 'L':
			path := strings.TrimSpace(a.cfg.ConfigFile)
			if path == "" {
				path = "torq.config.json"
			}
			if err := cli.LoadConfigInto(path, a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Loaded config profile: %s", path), false)
			}
		}
	}
	return false
}

func (a *tuiApp) switchTab(idx int) {
	a.activeTab = idx
	a.cursor = 0
}

func (a *tuiApp) startBenchmark() {
	if err := cli.ValidateForRun(a.cfg); err != nil {
		a.setStatus(err.Error(), true)
		return
	}
	a.mode = screenRunning
}

func (a *tuiApp) runPreFlightAction() {
	a.setStatus("Running pre-flight check...", false)
	a.renderConfigure()
	msg, isErr := runPreFlight(a.ctx, a.cfg)
	a.lastPing = msg
	a.setStatus(msg, isErr)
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
	var p95History []float64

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
			if len(rpsHistory) > 29 {
				rpsHistory = rpsHistory[len(rpsHistory)-29:]
			}
			p95Ms := float64(progress.LiveP95().Nanoseconds()) / 1e6
			p95History = append(p95History, p95Ms)
			if len(p95History) > 29 {
				p95History = p95History[len(p95History)-29:]
			}
		}

		frame := benchmark.RenderTUIFrameWithGraphs(a.cfg, progress, elapsed, totalDur, curRPS, rpsHistory, p95History)
		termW, termH := a.termSize()
		fmt.Fprint(a.out, "\033[H"+centerFrame(frame, termW, termH, 84)+"\033[J")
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
			if len(a.cfg.URLs) > 1 {
				modeName = fmt.Sprintf("SWARM:%d", len(a.cfg.URLs))
			} else if a.cfg.StepLoad {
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
			a.setStatus("Benchmark complete. [E] JSON  [M] Markdown  [W] HTML  [B] Back  [R] Re-run", false)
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
	viewRows := maxInt(6, height-7)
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
			a.mode = screenConfigure
			a.setStatus("Ready. Edit settings or press [R] to run again.", false)
		case 'r', 'R':
			a.startBenchmark()
		case 'e', 'E':
			a.exportReportJSON()
		case 'm', 'M':
			a.exportReportMarkdown()
		case 'w', 'W':
			a.exportReportHTML()
		case 'g', 'G':
			a.exportCIWorkflow()
		case 's', 'S':
			path := strings.TrimSpace(a.cfg.ConfigFile)
			if path == "" {
				path = "torq.config.json"
			}
			if err := cli.SaveConfigFile(path, a.cfg); err != nil {
				a.setStatus(err.Error(), true)
			} else {
				a.setStatus(fmt.Sprintf("Saved config profile: %s", path), false)
			}
		case 'h', 'H', '4':
			a.prevMode = screenReport
			a.mode = screenHistory
		case '?', '5':
			a.guideScroll = 0
			a.prevMode = screenReport
			a.mode = screenGuide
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
	a.setStatus(fmt.Sprintf("Exported JSON report: %s", path), false)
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
	a.setStatus(fmt.Sprintf("Exported Markdown report: %s", path), false)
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
	a.setStatus(fmt.Sprintf("Exported HTML report: %s", path), false)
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

func (a *tuiApp) renderTopChrome(b *strings.Builder, totalW int) {
	modeBadge := "STANDARD"
	if len(a.cfg.URLs) > 1 {
		modeBadge = fmt.Sprintf("SWARM (%d URLs)", len(a.cfg.URLs))
	} else if a.cfg.StepLoad {
		modeBadge = "STEP-LOAD"
	} else if len(a.cfg.Stages) > 0 {
		modeBadge = "STAGED"
	}

	navItems := []struct {
		key  string
		name string
		mode screenMode
	}{
		{"1", "Configure", screenConfigure},
		{"2", "Presets", screenPresets},
		{"3", "Import", screenImport},
		{"4", "History", screenHistory},
		{"5", "Guide", screenGuide},
	}

	var navParts []string
	for _, it := range navItems {
		lbl := fmt.Sprintf(" %s:%s ", it.key, it.name)
		if a.mode == it.mode {
			navParts = append(navParts, "\033[1;30;46m"+lbl+"\033[0m")
		} else {
			navParts = append(navParts, "\033[2m"+lbl+"\033[0m")
		}
	}

	brand := fmt.Sprintf("\033[1;36mTORQ\033[0m \033[2mv%s\033[0m  \033[33m[%s]\033[0m", version.Version, modeBadge)
	topLine := brand + "   " + strings.Join(navParts, " ")

	b.WriteString("\033[2m╭" + strings.Repeat("─", totalW-2) + "╮\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible(topLine, totalW-4), totalW-4) + " \033[2m│\033[0m\n")
}

func (a *tuiApp) renderStatusFooter(b *strings.Builder, totalW int, shortcutLine string) {
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	statusColor := "\033[32m"
	if a.statusErr {
		statusColor = "\033[1;31m"
	}
	b.WriteString("\033[2m│\033[0m " + padVisible(truncateVisible(statusColor+a.statusMsg+"\033[0m", totalW-4), totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m╰" + strings.Repeat("─", totalW-2) + "╯\033[0m\n")
	b.WriteString(" \033[2m" + truncateVisible(shortcutLine, totalW-2) + "\033[0m\n")
}

func (a *tuiApp) renderConfigure() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))

	var b strings.Builder
	a.renderTopChrome(&b, totalW)

	// Sub-tab bar
	var subParts []string
	for i, t := range a.tabs {
		if i == a.activeTab {
			subParts = append(subParts, "\033[1;36m> "+t.name+"\033[0m")
		} else {
			subParts = append(subParts, "\033[2m  "+t.name+"\033[0m")
		}
	}
	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible(strings.Join(subParts, "   "), totalW-4) + " \033[2m│\033[0m\n")

	fields := a.currentFields()
	if totalW >= 104 {
		rightW := 38
		leftW := totalW - rightW - 7
		b.WriteString("\033[2m├" + strings.Repeat("─", leftW+2) + "┬" + strings.Repeat("─", rightW+2) + "┤\033[0m\n")

		var leftLines []string
		for i, f := range fields {
			selected := i == a.cursor
			if f.isAct {
				lbl := "  " + f.label
				if selected {
					lbl = "\033[1;30;42m > " + f.label + " \033[0m"
				} else {
					lbl = "  \033[1;32m" + f.label + "\033[0m"
				}
				leftLines = append(leftLines, padVisible(lbl, leftW))
				continue
			}

			prefix := "  "
			labelStyled := fmt.Sprintf("%-20s", f.label)
			val := f.get(a.cfg)
			if val == "" {
				val = "\033[2m(unset)\033[0m"
			}
			if selected {
				prefix = "\033[1;36m> \033[0m"
				labelStyled = fmt.Sprintf("\033[1;36m%-20s\033[0m", f.label)
			}
			if selected && a.editing {
				val = fmt.Sprintf("\033[1;33m%s_\033[0m", a.editBuf)
			}
			line := prefix + labelStyled + " " + truncateVisible(val, leftW-24)
			leftLines = append(leftLines, padVisible(line, leftW))
		}

		validLine := "\033[1;32m[OK] Ready to run\033[0m"
		if err := cli.ValidateForRun(a.cfg); err != nil {
			validLine = "\033[33m[!] " + truncateVisible(err.Error(), rightW-5) + "\033[0m"
		}
		baselineInfo := "\033[2mNone\033[0m"
		if a.cfg.CompareFile != "" {
			baselineInfo = truncateVisible(a.cfg.CompareFile, rightW-12)
		} else if a.baselineIdx >= 0 && a.baselineIdx < len(a.history) {
			baselineInfo = fmt.Sprintf("Run #%d", a.history[a.baselineIdx].id)
		}
		lastInfo := "\033[2mNo runs yet\033[0m"
		if a.lastSum != nil {
			lastInfo = fmt.Sprintf("%.1f RPS | P95 %s", a.lastSum.RequestsPerSec, a.lastSum.Latency.P95.Round(10*time.Microsecond))
		}

		targetLine := fmt.Sprintf("Target:   %s", truncateVisible(orNone(a.cfg.URL), rightW-12))
		if len(a.cfg.URLs) > 1 {
			targetLine = fmt.Sprintf("Swarm:    %d URLs (%s)", len(a.cfg.URLs), truncateVisible(a.cfg.URLs[0], rightW-20))
		}
		pingInfo := "\033[2mNot tested\033[0m"
		if a.lastPing != "" {
			pingInfo = truncateVisible(a.lastPing, rightW-12)
		}

		rightLines := []string{
			"\033[1;36mLive Summary\033[0m",
			targetLine,
			fmt.Sprintf("Method:   %s", a.cfg.Method),
			fmt.Sprintf("Load:     %d conns | %d threads", a.cfg.Connections, a.cfg.Threads),
			fmt.Sprintf("Duration: %s (warmup %s)", a.cfg.Duration, a.cfg.Warmup),
			fmt.Sprintf("SLA:      %d rule(s)", len(a.cfg.Thresholds)),
			fmt.Sprintf("Baseline: %s", baselineInfo),
			fmt.Sprintf("Last Run: %s", truncateVisible(lastInfo, rightW-12)),
			fmt.Sprintf("Ping:     %s", pingInfo),
			validLine,
			"",
			"\033[1;36mRouting\033[0m",
			"\033[2m[1-5] Workspace  [<-/->] Section\033[0m",
			"\033[2m[R] Run  [T] Ping  [L] Load  [S] Save\033[0m",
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
			b.WriteString("\033[2m│\033[0m " + l + " \033[2m│\033[0m " + r + " \033[2m│\033[0m\n")
		}
		b.WriteString("\033[2m├" + strings.Repeat("─", leftW+2) + "┴" + strings.Repeat("─", rightW+2) + "┤\033[0m\n")
	} else {
		b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
		for i, f := range fields {
			selected := i == a.cursor
			if f.isAct {
				lbl := "  \033[1;32m" + f.label + "\033[0m"
				if selected {
					lbl = "\033[1;30;42m > " + f.label + " \033[0m"
				}
				b.WriteString("\033[2m│\033[0m " + padVisible(lbl, totalW-4) + " \033[2m│\033[0m\n")
				continue
			}
			prefix := "  "
			labelStyled := fmt.Sprintf("%-22s", f.label)
			val := f.get(a.cfg)
			if val == "" {
				val = "\033[2m(unset)\033[0m"
			}
			if selected {
				prefix = "\033[1;36m> \033[0m"
				labelStyled = fmt.Sprintf("\033[1;36m%-22s\033[0m", f.label)
			}
			if selected && a.editing {
				val = fmt.Sprintf("\033[1;33m%s_\033[0m", a.editBuf)
			}
			line := prefix + labelStyled + " " + truncateVisible(val, totalW-30)
			b.WriteString("\033[2m│\033[0m " + padVisible(line, totalW-4) + " \033[2m│\033[0m\n")
		}
		b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	}

	hint := fields[a.cursor].hint
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mHint:\033[0m "+truncateVisible(hint, totalW-11), totalW-4) + " \033[2m│\033[0m\n")
	cmdPreview := buildCLICommand(a.cfg)
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[1;36mCLI:\033[0m  "+truncateVisible(cmdPreview, totalW-11), totalW-4) + " \033[2m│\033[0m\n")

	a.renderStatusFooter(&b, totalW, "[1-5] Workspace  [<-/->] Section  [↑/↓] Move  [Enter] Edit/Run  [R] Run  [T] Ping  [X] Reset  [L] Load  [S] Save  [Q] Quit")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
}

func mergeOptionValue(existing string, opt fieldOption) string {
	if opt.value == "" {
		return ""
	}
	if !opt.append || strings.TrimSpace(existing) == "" {
		return opt.value
	}
	for _, part := range strings.Split(existing, ";") {
		if strings.EqualFold(strings.TrimSpace(part), opt.value) {
			return existing
		}
	}
	return strings.TrimSpace(existing) + "; " + opt.value
}

func (a *tuiApp) resetConfigDefaults() {
	a.cfg.URL = ""
	a.cfg.URLs = nil
	a.cfg.URLsRaw = ""
	a.cfg.URLsFile = ""
	a.cfg.Targets = nil
	a.cfg.OpenAPIFile = ""
	a.cfg.PostmanFile = ""
	a.cfg.BaseURL = ""
	a.cfg.Method = "GET"
	a.cfg.Headers = nil
	a.cfg.Body = nil
	a.bodyFilePath = ""
	a.cfg.Threads = 2
	a.cfg.Connections = 10
	a.cfg.Duration = 10 * time.Second
	a.cfg.Warmup = 0
	a.cfg.Rate = 0
	a.cfg.RampUp = 0
	a.cfg.RampDown = 0
	a.cfg.StagesRaw = ""
	a.cfg.Stages = nil
	a.cfg.StepLoad = false
	a.cfg.ThresholdsRaw = ""
	a.cfg.Thresholds = nil
	a.cfg.Insecure = false
	a.cfg.DisableKeepAlives = false
	a.setStatus("Reset configuration to defaults.", false)
}

func (a *tuiApp) renderFieldPopup() {
	termW, termH := a.termSize()
	totalW := minInt(114, maxInt(80, termW-4))
	popW := minInt(88, totalW-6)
	fields := a.currentFields()
	f := fields[a.cursor]

	var b strings.Builder
	a.renderTopChrome(&b, totalW)

	b.WriteString("\033[2m├" + strings.Repeat("─", totalW-2) + "┤\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("\033[2mEditing Field:\033[0m \033[1;36m"+f.label+"\033[0m", totalW-4) + " \033[2m│\033[0m\n")
	b.WriteString("\033[2m│\033[0m " + padVisible("", totalW-4) + " \033[2m│\033[0m\n")

	wrapOuter := func(innerBoxLine string) string {
		return "\033[2m│\033[0m " + padVisible(" "+innerBoxLine, totalW-4) + " \033[2m│\033[0m\n"
	}

	padPopupLine := func(content string) string {
		inner := padVisible(content, popW-4)
		boxLine := "\033[36m│\033[0m " + inner + " \033[36m│\033[0m"
		return wrapOuter(boxLine)
	}

	popTitle := " " + f.label + " "
	rem := popW - 3 - len([]rune(popTitle))
	if rem < 0 {
		rem = 0
	}
	topBorder := "\033[36m╭─\033[1m" + popTitle + "\033[0;36m" + strings.Repeat("─", rem) + "╮\033[0m"
	b.WriteString(wrapOuter(topBorder))

	inputPrefix := "  Manual Input: "
	if a.optCursor == -1 {
		inputPrefix = "\033[1;33m> Manual Input: \033[0m"
	}
	disp := a.editBuf
	maxDisp := popW - 24
	if maxDisp < 16 {
		maxDisp = 16
	}
	if len(disp) > maxDisp {
		disp = "..." + disp[len(disp)-(maxDisp-3):]
	}
	cursorGlyph := ""
	if a.optCursor == -1 {
		cursorGlyph = "\033[1;33m_\033[0m"
	}
	b.WriteString(padPopupLine(inputPrefix + "\033[1m" + disp + "\033[0m" + cursorGlyph))

	if len(f.options) > 0 {
		div := "\033[36m├" + strings.Repeat("─", popW-2) + "┤\033[0m"
		b.WriteString(wrapOuter(div))

		maxVisible := 6
		startIdx := 0
		if a.optCursor >= maxVisible {
			startIdx = a.optCursor - maxVisible + 1
		}
		endIdx := minInt(len(f.options), startIdx+maxVisible)

		hdr := fmt.Sprintf("\033[1;36mPre-Written Options\033[0m \033[2m(%d/%d · ↑/↓ choose · Tab copy · Enter apply)\033[0m",
			maxInt(1, a.optCursor+1), len(f.options))
		b.WriteString(padPopupLine(hdr))

		for i := startIdx; i < endIdx; i++ {
			opt := f.options[i]
			selected := i == a.optCursor
			prefix := "  "
			valStr := opt.value
			if valStr == "" {
				valStr = "(Clear)"
			}
			valStyled := fmt.Sprintf("%-34s", truncateVisible(valStr, 34))
			if selected {
				prefix = "\033[1;30;46m > \033[0m "
				valStyled = fmt.Sprintf("\033[1;36m%-34s\033[0m", truncateVisible(valStr, 34))
			}
			desc := truncateVisible(opt.desc, popW-44)
			b.WriteString(padPopupLine(prefix + valStyled + " \033[2m" + desc + "\033[0m"))
		}
	}

	botBorder := "\033[36m╰" + strings.Repeat("─", popW-2) + "╯\033[0m"
	b.WriteString(wrapOuter(botBorder))
	b.WriteString("\033[2m│\033[0m " + padVisible("", totalW-4) + " \033[2m│\033[0m\n")

	a.renderStatusFooter(&b, totalW, "[↑/↓] Option  [Type] Manual  [Ctrl+U] Clear  [Tab] Copy  [Enter] Apply  [Esc] Cancel")
	fmt.Fprint(a.out, "\033[H"+centerFrame(b.String(), termW, termH, totalW)+"\033[J")
}

func (a *tuiApp) renderReport() {
	termW, height := a.termSize()
	totalW := minInt(114, maxInt(80, termW-2))
	viewRows := maxInt(6, height-7)
	lines := strings.Split(strings.TrimSpace(a.reportText), "\n")

	if a.scroll > len(lines)-1 {
		a.scroll = maxInt(0, len(lines)-1)
	}
	end := minInt(len(lines), a.scroll+viewRows)
	pct := 100
	if len(lines) > 0 {
		pct = (end * 100) / len(lines)
	}

	var b strings.Builder
	b.WriteString("\033[H")
	b.WriteString(fmt.Sprintf("\033[1;36mTORQ REPORT\033[0m  \033[2m%s (lines %d-%d of %d · %d%%)\033[0m\033[K\n",
		truncateVisible(a.activeReportLabel(), totalW-36), a.scroll+1, end, len(lines), pct))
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
		b.WriteString(" " + truncateVisible(strings.Join(rTabs, " "), totalW-2) + "\033[K\n")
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
	b.WriteString(" \033[2m[↑/↓] Scroll  [←/→] Endpoint  [E] JSON  [M] Markdown  [W] HTML  [G] CI  [S] Save  [B] Back  [R] Re-run  [Q] Quit\033[0m\033[K\n")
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

	actionFields := []fieldDef{
		{
			label:  "Run Benchmark [R]",
			hint:   "Validate settings and launch live benchmark dashboard (shortcut: R)",
			isAct:  true,
			action: func() { a.startBenchmark() },
		},
		{
			label:  "Pre-Flight Ping [T]",
			hint:   "Send 1 test request to verify URL, TLS, and latency (shortcut: T)",
			isAct:  true,
			action: func() { a.runPreFlightAction() },
		},
	}

	return []tabDef{
		{
			name: "Target & HTTP",
			fields: append([]fieldDef{
				{
					label: "Target URL",
					hint:  "HTTP or HTTPS endpoint (e.g. http://localhost:3000/api)",
					options: []fieldOption{
						{value: "http://localhost:3000", desc: "Local Node / Express / Next.js"},
						{value: "http://localhost:8080", desc: "Local Go / Java / Spring Boot"},
						{value: "http://localhost:8000", desc: "Local Python / FastAPI / Django"},
						{value: "https://httpbin.org/get", desc: "Public GET echo test endpoint"},
						{value: "https://httpbin.org/post", desc: "Public POST echo test endpoint"},
					},
					get: func(c *config.Config) string { return c.URL },
					set: func(c *config.Config, v string) error { c.URL = v; return nil },
				},
				{
					label: "HTTP Method",
					hint:  "Press Enter to pick/edit or Space to cycle (GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS)",
					options: []fieldOption{
						{value: "GET", desc: "Fetch resource (no request body)"},
						{value: "POST", desc: "Create resource / submit payload"},
						{value: "PUT", desc: "Replace existing resource"},
						{value: "PATCH", desc: "Partially update resource"},
						{value: "DELETE", desc: "Delete resource"},
						{value: "HEAD", desc: "Headers only (no response body)"},
						{value: "OPTIONS", desc: "Preflight / allowed methods"},
					},
					get: func(c *config.Config) string { return c.Method },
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
					hint:  "Semicolon-separated headers (pick options to append, or type manually)",
					options: []fieldOption{
						{value: "Content-Type: application/json", desc: "JSON request body", append: true},
						{value: "Accept: application/json", desc: "Request JSON response", append: true},
						{value: "Authorization: Bearer <token>", desc: "Bearer JWT / API token", append: true},
						{value: "Content-Type: application/x-www-form-urlencoded", desc: "Form-encoded body", append: true},
						{value: "Cache-Control: no-cache", desc: "Bypass CDN / proxy cache", append: true},
						{value: "User-Agent: torq-benchmark/1.0", desc: "Custom benchmark user-agent", append: true},
						{value: "", desc: "Clear all custom headers"},
					},
					get: func(c *config.Config) string { return strings.Join(c.Headers, "; ") },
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
					hint:  "Inline request payload (paste multi-line JSON safely or pick a template)",
					options: []fieldOption{
						{value: `{"ping":true}`, desc: "Minimal JSON ping payload"},
						{value: `{"id":1,"name":"torq-test","active":true}`, desc: "Sample JSON resource"},
						{value: `{"email":"user@example.com","password":"secret"}`, desc: "Sample JSON auth payload"},
						{value: `key=value&source=torq`, desc: "URL-encoded form body"},
						{value: "", desc: "Clear request body"},
					},
					get: func(c *config.Config) string { return string(c.Body) },
					set: func(c *config.Config, v string) error { c.Body = []byte(v); return nil },
				},
				{
					label: "Body File",
					hint:  "Load request payload from a file (e.g. ./payload.json)",
					options: []fieldOption{
						{value: "./payload.json", desc: "JSON payload in current directory"},
						{value: "./data.json", desc: "Data file in current directory"},
						{value: "", desc: "Clear body file"},
					},
					get: func(c *config.Config) string { return a.bodyFilePath },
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
					label: "Swarm URLs (--urls)",
					hint:  "Comma-separated URLs to hit concurrently (e.g. http://a/1, http://a/2)",
					options: []fieldOption{
						{value: "http://localhost:3000/health, http://localhost:3000/api/users", desc: "Local multi-endpoint swarm"},
						{value: "https://httpbin.org/get, https://httpbin.org/uuid, https://httpbin.org/headers", desc: "Public httpbin swarm"},
						{value: "", desc: "Clear Swarm URLs"},
					},
					get: func(c *config.Config) string { return c.URLsRaw },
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
					label: "Timeout",
					hint:  "Per-request timeout duration (e.g. 5s, 2s)",
					options: []fieldOption{
						{value: "1s", desc: "Fast fail (1 second)"},
						{value: "2s", desc: "Low latency API (2 seconds)"},
						{value: "5s", desc: "Standard default (5 seconds)"},
						{value: "10s", desc: "Slow / heavy endpoint (10 seconds)"},
						{value: "30s", desc: "Long-running request (30 seconds)"},
					},
					get: func(c *config.Config) string { return c.Timeout.String() },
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
			}, actionFields...),
		},
		{
			name: "Load & Stages",
			fields: append([]fieldDef{
				{
					label: "Connections (-c)",
					hint:  "Concurrent HTTP connections (e.g. 10, 50, 200)",
					options: []fieldOption{
						{value: "1", desc: "Single connection (sequential baseline)"},
						{value: "10", desc: "Light load (default)"},
						{value: "25", desc: "Moderate API load"},
						{value: "50", desc: "Standard service load"},
						{value: "100", desc: "High concurrency"},
						{value: "250", desc: "Heavy stress test"},
						{value: "500", desc: "Extreme concurrency"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.Connections) },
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
					options: []fieldOption{
						{value: "1", desc: "Single worker thread"},
						{value: "2", desc: "2 worker threads (default)"},
						{value: "4", desc: "4 worker threads (recommended)"},
						{value: "8", desc: "8 worker threads (high throughput)"},
						{value: "16", desc: "16 worker threads (multi-core)"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.Threads) },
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
					options: []fieldOption{
						{value: "5s", desc: "Quick 5-second smoke test"},
						{value: "10s", desc: "Standard 10-second run (default)"},
						{value: "30s", desc: "30-second steady benchmark"},
						{value: "1m", desc: "1-minute sustained load"},
						{value: "5m", desc: "5-minute soak test"},
					},
					get: func(c *config.Config) string { return c.Duration.String() },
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
					options: []fieldOption{
						{value: "0s", desc: "No warmup (default)"},
						{value: "2s", desc: "Short 2s JIT/pool warmup"},
						{value: "5s", desc: "Standard 5s warmup"},
						{value: "10s", desc: "Extended 10s warmup"},
					},
					get: func(c *config.Config) string { return c.Warmup.String() },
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
					options: []fieldOption{
						{value: "0", desc: "Unlimited (max throughput)"},
						{value: "50", desc: "Gentle 50 req/s"},
						{value: "100", desc: "100 req/s steady rate"},
						{value: "500", desc: "500 req/s"},
						{value: "1000", desc: "1,000 req/s"},
						{value: "5000", desc: "5,000 req/s"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.Rate) },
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
					options: []fieldOption{
						{value: "0s", desc: "No ramp-up (instant start)"},
						{value: "3s", desc: "Quick 3s ramp-up"},
						{value: "5s", desc: "Standard 5s ramp-up"},
						{value: "10s", desc: "Smooth 10s ramp-up"},
						{value: "30s", desc: "Gradual 30s ramp-up"},
					},
					get: func(c *config.Config) string { return c.RampUp.String() },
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
					options: []fieldOption{
						{value: "0s", desc: "No ramp-down"},
						{value: "3s", desc: "Quick 3s cooldown"},
						{value: "5s", desc: "Standard 5s cooldown"},
						{value: "10s", desc: "Gradual 10s cooldown"},
					},
					get: func(c *config.Config) string { return c.RampDown.String() },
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
					options: []fieldOption{
						{value: "5s:1->25, 15s:25, 5s:25->0", desc: "Gentle ramp, hold, and cooldown"},
						{value: "5s:1->25, 15s:25, 10s:25->100, 15s:100, 5s:100->10", desc: "Traffic spike simulation"},
						{value: "", desc: "Clear custom stages"},
					},
					get: func(c *config.Config) string { return c.StagesRaw },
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
					options: []fieldOption{
						{value: "0", desc: "Auto (match threads)"},
						{value: "1", desc: "1 CPU core"},
						{value: "2", desc: "2 CPU cores"},
						{value: "4", desc: "4 CPU cores"},
						{value: "8", desc: "8 CPU cores"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.CPUs) },
					set: func(c *config.Config, v string) error {
						n, err := strconv.Atoi(v)
						if err != nil || n < 0 {
							return fmt.Errorf("cpus must be >= 0")
						}
						c.CPUs = n
						return nil
					},
				},
			}, actionFields...),
		},
		{
			name: "Step-Load & SLA",
			fields: append([]fieldDef{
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
					options: []fieldOption{
						{value: "5", desc: "Fine-grained (+5 conns/step)"},
						{value: "10", desc: "Standard (+10 conns/step)"},
						{value: "25", desc: "Medium (+25 conns/step)"},
						{value: "50", desc: "Coarse (+50 conns/step)"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.StepConns) },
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
					options: []fieldOption{
						{value: "3s", desc: "Fast 3s steps"},
						{value: "5s", desc: "Standard 5s steps"},
						{value: "10s", desc: "Stable 10s steps"},
					},
					get: func(c *config.Config) string { return c.StepDuration.String() },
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
					options: []fieldOption{
						{value: "100ms", desc: "Strict 100ms P95 limit"},
						{value: "250ms", desc: "Moderate 250ms P95 limit"},
						{value: "500ms", desc: "Standard 500ms P95 limit"},
						{value: "1s", desc: "Relaxed 1s P95 limit"},
					},
					get: func(c *config.Config) string { return c.MaxLatency.String() },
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
					options: []fieldOption{
						{value: "0.5", desc: "Strict 0.5% error ceiling"},
						{value: "1.0", desc: "Standard 1.0% error ceiling"},
						{value: "2.5", desc: "Moderate 2.5% error ceiling"},
						{value: "5.0", desc: "Lenient 5.0% error ceiling"},
					},
					get: func(c *config.Config) string { return fmt.Sprintf("%.1f", c.MaxErrorRate) },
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
					options: []fieldOption{
						{value: "100", desc: "Safe 100-conn ceiling"},
						{value: "500", desc: "Medium 500-conn ceiling"},
						{value: "1000", desc: "Standard 1,000-conn ceiling"},
						{value: "2000", desc: "High 2,000-conn ceiling"},
					},
					get: func(c *config.Config) string { return strconv.Itoa(c.MaxConns) },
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
					options: []fieldOption{
						{value: "p95<150ms, error-rate<1.0, rps>100", desc: "Standard API SLA gate"},
						{value: "p99<300ms, error-rate<0.5, success-rate>=99.5", desc: "Strict reliability SLA"},
						{value: "avg<50ms, p95<100ms", desc: "Low-latency microservice SLA"},
						{value: "", desc: "Clear SLA thresholds"},
					},
					get: func(c *config.Config) string { return c.ThresholdsRaw },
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
			}, actionFields...),
		},
		{
			name: "Save & Output",
			fields: append([]fieldDef{
				{
					label: "Config File",
					hint:  "JSON profile path (press [S] to save current settings)",
					options: []fieldOption{
						{value: "torq.example.json", desc: "Example template profile"},
						{value: "torq.config.json", desc: "Default local workspace profile"},
						{value: "", desc: "Clear config path"},
					},
					get: func(c *config.Config) string { return c.ConfigFile },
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
					options: []fieldOption{
						{value: "torq-results.json", desc: "Standard JSON results file"},
						{value: "baseline.json", desc: "Saved baseline JSON file"},
						{value: "", desc: "Clear baseline file"},
					},
					get: func(c *config.Config) string { return c.CompareFile },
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
					options: []fieldOption{
						{value: "torq-results.json", desc: "Save JSON results"},
						{value: "report.txt", desc: "Save terminal report"},
						{value: "", desc: "Clear output file"},
					},
					get: func(c *config.Config) string { return c.OutFile },
					set: func(c *config.Config, v string) error { c.OutFile = v; return nil },
				},
				{
					label: "Base URL Override",
					hint:  "Override server URL for OpenAPI / Postman imports (e.g. http://localhost:3000)",
					options: []fieldOption{
						{value: "http://localhost:3000", desc: "Local port 3000"},
						{value: "http://localhost:8080", desc: "Local port 8080"},
						{value: "http://localhost:8000", desc: "Local port 8000"},
						{value: "", desc: "Clear base URL override"},
					},
					get: func(c *config.Config) string { return c.BaseURL },
					set:   func(c *config.Config, v string) error { c.BaseURL = v; return nil },
				},
			}, actionFields...),
		},
	}
}

func fmtBool(v bool) string {
	if v {
		return "\033[1;32m[ON]\033[0m"
	}
	return "\033[2m[OFF]\033[0m"
}

func centerFrame(frame string, termW, termH, boxW int) string {
	lines := strings.Split(strings.TrimSuffix(frame, "\n"), "\n")
	leftPad := maxInt(0, (termW-boxW)/2)
	topPad := maxInt(0, (termH-len(lines))/2)

	var out strings.Builder
	for i := 0; i < topPad; i++ {
		out.WriteString("\033[K\n")
	}
	padStr := strings.Repeat(" ", leftPad)
	for _, l := range lines {
		out.WriteString(padStr + l + "\033[K\n")
	}
	return out.String()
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
		case b == 21:
			ch <- keyEvent{kind: keyCtrlU}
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

func orNone(s string) string {
	if s == "" {
		return "(unset)"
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
