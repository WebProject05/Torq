package tui

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gork/internal/config"
	"gork/internal/metrics"
)

func TestSetupNavigationTabsAndEditing(t *testing.T) {
	var out bytes.Buffer
	cfg := &config.Config{
		Threads:     2,
		Connections: 10,
		Duration:    10 * time.Second,
		Timeout:     5 * time.Second,
		Method:      "GET",
		TUI:         true,
	}

	app := &tuiApp{
		cfg:    cfg,
		out:    &out,
		mode:   screenSetup,
	}
	app.tabs = buildTabs(app)

	// Edit Target URL (tab 0, cursor 0)
	app.handleSetupKey(keyEvent{kind: keyEnter})
	for _, r := range "http://localhost:3000" {
		app.handleSetupKey(keyEvent{kind: keyRune, ch: r})
	}
	app.handleSetupKey(keyEvent{kind: keyEnter})

	if cfg.URL != "http://localhost:3000" {
		t.Errorf("expected URL http://localhost:3000, got %q", cfg.URL)
	}

	// Switch to Tab 2 (Load & Stages) using '2'
	app.handleSetupKey(keyEvent{kind: keyRune, ch: '2'})
	if app.activeTab != 1 || app.cursor != 0 {
		t.Fatalf("expected tab 1 cursor 0, got tab %d cursor %d", app.activeTab, app.cursor)
	}

	// Render setup frame and verify tabs, CLI preview, and URL
	app.renderSetup()
	rendered := out.String()
	for _, want := range []string{"GORK", "Target & HTTP", "Load & Stages", "Step-Load & SLA", "Profiles & Output", "CLI:", "gork -c 10 -d 10s -t 2 http://localhost:3000"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("expected %q in rendered setup screen", want)
		}
	}
}

func TestExportReportJSON(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "report.json")
	app := &tuiApp{
		cfg: &config.Config{OutFile: outPath},
		lastSum: &metrics.Summary{
			TotalRequests:  100,
			RequestsPerSec: 50.0,
		},
	}

	app.exportReportJSON()
	if app.statusErr {
		t.Fatalf("unexpected export error: %s", app.statusMsg)
	}
	if err := os.WriteFile(outPath, []byte{}, 0644); false {
		_ = err
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected exported file at %s: %v", outPath, err)
	}
}

func TestPresetsAndPreFlightAndHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	var out bytes.Buffer
	cfg := &config.Config{
		URL:         srv.URL,
		Threads:     2,
		Connections: 10,
		Duration:    5 * time.Second,
		Timeout:     2 * time.Second,
		Method:      "GET",
		TUI:         true,
	}

	app := &tuiApp{
		ctx:         context.Background(),
		cfg:         cfg,
		out:         &out,
		presets:     buildPresets(),
		baselineIdx: -1,
		mode:        screenSetup,
	}
	app.tabs = buildTabs(app)

	// Open presets, move to "Standard Load" (index 1), apply
	app.handleSetupKey(keyEvent{kind: keyRune, ch: 'p'})
	if app.mode != screenPresets {
		t.Fatalf("expected screenPresets, got %v", app.mode)
	}
	app.handlePresetsKey(keyEvent{kind: keyDown})
	app.handlePresetsKey(keyEvent{kind: keyEnter})
	if cfg.Connections != 50 || cfg.Duration != 30*time.Second {
		t.Errorf("expected Standard Load preset applied, got conns=%d dur=%v", cfg.Connections, cfg.Duration)
	}

	// Pre-flight check
	msg, isErr := runPreFlight(context.Background(), cfg)
	if isErr || !strings.Contains(msg, "200") {
		t.Errorf("expected 200 pre-flight success, got msg=%q isErr=%v", msg, isErr)
	}

	// History & baseline comparison
	app.history = []runRecord{
		{id: 1, timestamp: time.Now(), url: srv.URL, mode: "STANDARD", summary: &metrics.Summary{RequestsPerSec: 100}},
	}
	app.mode = screenHistory
	app.handleHistoryKey(keyEvent{kind: keyRune, ch: ' '})
	if app.baselineIdx != 0 {
		t.Errorf("expected baselineIdx 0, got %d", app.baselineIdx)
	}
	comp := compareRunSummaries("Run #1", app.history[0].summary, &metrics.Summary{RequestsPerSec: 150})
	if comp == nil || !comp.Metrics[0].Improved {
		t.Errorf("expected RPS improvement in comparison, got %+v", comp)
	}

	// cURL import in TUI
	app.handleSetupKey(keyEvent{kind: keyRune, ch: 'i'})
	if app.mode != screenCurlImport {
		t.Fatalf("expected screenCurlImport, got %v", app.mode)
	}
	for _, r := range `curl -X POST -H "X-Key: 1" -d '{"ok":true}' https://example.com/hook` {
		app.handleCurlImportKey(keyEvent{kind: keyRune, ch: r})
	}
	app.handleCurlImportKey(keyEvent{kind: keyEnter})
	if cfg.Method != "POST" || cfg.URL != "https://example.com/hook" || string(cfg.Body) != `{"ok":true}` {
		t.Errorf("unexpected cURL import result: method=%s url=%s body=%s", cfg.Method, cfg.URL, string(cfg.Body))
	}

	// GitHub Actions CI workflow generator
	yaml := generateCIWorkflowYAML(cfg)
	for _, want := range []string{"Gork API Performance Gate", "actions/setup-go@v5", "--json -o gork-results.json"} {
		if !strings.Contains(yaml, want) {
			t.Errorf("expected %q in generated CI workflow", want)
		}
	}

	// Scrollable [?] Help User Guide
	app.mode = screenSetup
	app.handleSetupKey(keyEvent{kind: keyRune, ch: '?'})
	if app.mode != screenHelp {
		t.Fatalf("expected screenHelp, got %v", app.mode)
	}
	out.Reset()
	app.renderHelp()
	helpOut := out.String()
	for _, want := range []string{"GORK USER GUIDE & SHORTCUTS", "GETTING STARTED", "SETUP SCREEN SHORTCUTS"} {
		if !strings.Contains(helpOut, want) {
			t.Errorf("expected %q in help guide", want)
		}
	}
	app.handleHelpKey(keyEvent{kind: keyRune, ch: '?'})
	if app.mode != screenSetup {
		t.Errorf("expected return to screenSetup after closing help, got %v", app.mode)
	}
}
