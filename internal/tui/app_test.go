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

	"torq/internal/config"
	"torq/internal/metrics"
)

func newTestApp(cfg *config.Config, out *bytes.Buffer) *tuiApp {
	app := &tuiApp{
		ctx:         context.Background(),
		cfg:         cfg,
		out:         out,
		presets:     buildPresets(),
		baselineIdx: -1,
		mode:        screenConfigure,
	}
	app.tabs = buildTabs(app)
	app.importItems = buildImportItems(app)
	return app
}

func TestConfigureNavigationTabsAndEditing(t *testing.T) {
	var out bytes.Buffer
	cfg := &config.Config{
		Threads:     2,
		Connections: 10,
		Duration:    10 * time.Second,
		Timeout:     5 * time.Second,
		Method:      "GET",
		TUI:         true,
	}
	app := newTestApp(cfg, &out)

	// Edit Target URL (section 0, cursor 0)
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	for _, r := range "http://localhost:3000" {
		app.handleConfigureKey(keyEvent{kind: keyRune, ch: r})
	}
	app.handleConfigureKey(keyEvent{kind: keyEnter})

	if cfg.URL != "http://localhost:3000" {
		t.Errorf("expected URL http://localhost:3000, got %q", cfg.URL)
	}

	// Switch to section 2 (Load & Stages) using Right arrow
	app.handleConfigureKey(keyEvent{kind: keyRight})
	if app.activeTab != 1 || app.cursor != 0 {
		t.Fatalf("expected activeTab 1 cursor 0, got tab %d cursor %d", app.activeTab, app.cursor)
	}

	app.renderConfigure()
	rendered := out.String()
	for _, want := range []string{"TORQ", "1:Configure", "2:Presets", "3:Import", "4:History", "5:Guide", "Load & Stages", "CLI:", "torq -c 10 -d 10s -t 2 http://localhost:3000"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("expected %q in rendered Configure screen", want)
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
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected exported file at %s: %v", outPath, err)
	}
}

func TestWorkspacesPresetsImportHistoryGuideAndPreFlight(t *testing.T) {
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
	app := newTestApp(cfg, &out)

	// Switch to [2] Presets, pick Standard Load, apply
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: '2'})
	if app.mode != screenPresets {
		t.Fatalf("expected screenPresets, got %v", app.mode)
	}
	app.handlePresetsKey(keyEvent{kind: keyDown})
	app.handlePresetsKey(keyEvent{kind: keyEnter})
	if cfg.Connections != 50 || cfg.Duration != 30*time.Second || app.mode != screenConfigure {
		t.Errorf("expected Standard Load preset applied and return to Configure, got conns=%d dur=%v mode=%v", cfg.Connections, cfg.Duration, app.mode)
	}

	// Pre-flight check
	msg, isErr := runPreFlight(context.Background(), cfg)
	if isErr || !strings.Contains(msg, "200") {
		t.Errorf("expected 200 pre-flight success, got msg=%q isErr=%v", msg, isErr)
	}

	// Switch to [3] Import and import a cURL command
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: '3'})
	if app.mode != screenImport {
		t.Fatalf("expected screenImport, got %v", app.mode)
	}
	app.handleImportKey(keyEvent{kind: keyEnter})
	app.handleImportKey(keyEvent{kind: keyPaste, text: `curl -X POST -H "X-Key: 1" -d '{"ok":true}' https://example.com/hook`})
	app.handleImportKey(keyEvent{kind: keyEnter})
	if cfg.Method != "POST" || cfg.URL != "https://example.com/hook" || string(cfg.Body) != `{"ok":true}` {
		t.Errorf("unexpected cURL import result: method=%s url=%s body=%s", cfg.Method, cfg.URL, string(cfg.Body))
	}

	// Switch to [4] History & pin baseline
	app.history = []runRecord{
		{id: 1, timestamp: time.Now(), url: srv.URL, mode: "STANDARD", summary: &metrics.Summary{RequestsPerSec: 100}},
	}
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: '4'})
	if app.mode != screenHistory {
		t.Fatalf("expected screenHistory, got %v", app.mode)
	}
	app.handleHistoryKey(keyEvent{kind: keyRune, ch: ' '})
	if app.baselineIdx != 0 {
		t.Errorf("expected baselineIdx 0, got %d", app.baselineIdx)
	}

	// Switch to [5] Guide & render
	app.handleHistoryKey(keyEvent{kind: keyRune, ch: '5'})
	if app.mode != screenGuide {
		t.Fatalf("expected screenGuide, got %v", app.mode)
	}
	out.Reset()
	app.renderGuide()
	if !strings.Contains(out.String(), "TORQ USER GUIDE") {
		t.Errorf("expected TORQ USER GUIDE in rendered guide")
	}

	// Bracketed paste & HTTP Method validation
	raw := "\033[200~{\n  \"name\": \"job1\"\n}\033[201~"
	ch := startKeyReader(strings.NewReader(raw))
	ev := <-ch
	if ev.kind != keyPaste {
		t.Fatalf("expected keyPaste, got %v", ev.kind)
	}
	if err := app.tabs[0].fields[1].set(cfg, "INVALID"); err == nil {
		t.Errorf("expected error for invalid HTTP method")
	}
	if err := app.tabs[0].fields[1].set(cfg, "post"); err != nil || cfg.Method != "POST" {
		t.Errorf("expected normalized POST, got %s (err=%v)", cfg.Method, err)
	}
}

func TestFieldPopupOptionsAndManualInput(t *testing.T) {
	var out bytes.Buffer
	cfg := &config.Config{
		Threads:     2,
		Connections: 10,
		Duration:    10 * time.Second,
		Timeout:     5 * time.Second,
		Method:      "GET",
		TUI:         true,
	}
	app := newTestApp(cfg, &out)

	// Move to Headers (-H) at index 2 and open popup
	app.cursor = 2
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	if !app.editing || app.optCursor != -1 {
		t.Fatalf("expected popup open with optCursor -1, got editing=%v optCursor=%d", app.editing, app.optCursor)
	}

	// Render popup and verify pre-written options appear
	app.renderFieldPopup()
	if !strings.Contains(out.String(), "Pre-Written Options") || !strings.Contains(out.String(), "Content-Type: application/json") {
		t.Errorf("expected Pre-Written Options and Content-Type in popup")
	}

	// Press Down to select first option (Content-Type: application/json) and Enter to apply
	app.handleConfigureKey(keyEvent{kind: keyDown})
	if app.optCursor != 0 {
		t.Fatalf("expected optCursor 0, got %d", app.optCursor)
	}
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	if len(cfg.Headers) != 1 || cfg.Headers[0] != "Content-Type: application/json" {
		t.Fatalf("expected Content-Type header applied, got %+v", cfg.Headers)
	}

	// Re-open Headers popup, press Down x2 to pick Accept: application/json, verify it appends
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	app.handleConfigureKey(keyEvent{kind: keyDown})
	app.handleConfigureKey(keyEvent{kind: keyDown})
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	if len(cfg.Headers) != 2 || cfg.Headers[1] != "Accept: application/json" {
		t.Errorf("expected Accept header appended, got %+v", cfg.Headers)
	}

	// Verify Tab copies option into manual input buffer
	app.cursor = 0 // Target URL
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	app.handleConfigureKey(keyEvent{kind: keyDown}) // http://localhost:3000
	app.handleConfigureKey(keyEvent{kind: keyTab})
	if app.optCursor != -1 || app.editBuf != "http://localhost:3000" {
		t.Errorf("expected Tab to copy option into editBuf, got optCursor=%d editBuf=%q", app.optCursor, app.editBuf)
	}
	for _, r := range "/api/v1" {
		app.handleConfigureKey(keyEvent{kind: keyRune, ch: r})
	}
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	if cfg.URL != "http://localhost:3000/api/v1" {
		t.Errorf("expected tweaked URL http://localhost:3000/api/v1, got %q", cfg.URL)
	}
}

func TestAllScreensExactBorderAlignment(t *testing.T) {
	stripANSI := func(s string) string {
		var out strings.Builder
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
			out.WriteRune(r)
		}
		return out.String()
	}

	checkBoxLines := func(name, rendered string) {
		t.Helper()
		lines := strings.Split(rendered, "\n")
		expectedW := -1
		for idx, l := range lines {
			plain := strings.TrimSpace(stripANSI(l))
			if strings.HasPrefix(plain, "╭") || strings.HasPrefix(plain, "│") || strings.HasPrefix(plain, "├") || strings.HasPrefix(plain, "╰") {
				w := len([]rune(plain))
				if expectedW == -1 {
					expectedW = w
				} else if w != expectedW {
					t.Errorf("%s line %d width mismatch: got %d, want %d\nline: %q", name, idx, w, expectedW, plain)
				}
			}
		}
	}

	var out bytes.Buffer
	cfg := &config.Config{
		URL:         "http://localhost:3000/api",
		Threads:     2,
		Connections: 10,
		Duration:    10 * time.Second,
		Timeout:     5 * time.Second,
		Method:      "POST",
		TUI:         true,
	}
	app := newTestApp(cfg, &out)

	for tabIdx := range app.tabs {
		app.activeTab = tabIdx
		out.Reset()
		app.renderConfigure()
		checkBoxLines("Configure/"+app.tabs[tabIdx].name, out.String())
	}

	out.Reset()
	app.cursor = 0
	app.editing = true
	app.optCursor = 0
	app.renderFieldPopup()
	checkBoxLines("FieldPopup", out.String())

	out.Reset()
	app.renderPresets()
	checkBoxLines("Presets", out.String())

	out.Reset()
	app.renderImport()
	checkBoxLines("Import", out.String())

	out.Reset()
	app.history = []runRecord{{id: 1, timestamp: time.Now(), url: "http://localhost:3000", mode: "STANDARD", summary: &metrics.Summary{RequestsPerSec: 100}}}
	app.renderHistory()
	checkBoxLines("History", out.String())

	out.Reset()
	app.renderGuide()
	checkBoxLines("Guide", out.String())
}

func TestPolishShortcutsResetConfirmSwarmAndPingSnippet(t *testing.T) {
	var out bytes.Buffer
	cfg := &config.Config{
		URL:         "http://localhost:3000/api",
		Threads:     4,
		Connections: 25,
		Duration:    10 * time.Second,
		Timeout:     5 * time.Second,
		Method:      "GET",
		TUI:         true,
	}
	app := newTestApp(cfg, &out)

	// 1. Ctrl+U clears editBuf in FieldPopup
	app.cursor = 0
	app.handleConfigureKey(keyEvent{kind: keyEnter})
	if !app.editing || app.editBuf != "http://localhost:3000/api" {
		t.Fatalf("expected editing=true with initial URL, got editing=%v editBuf=%q", app.editing, app.editBuf)
	}
	app.handleConfigureKey(keyEvent{kind: keyCtrlU})
	if app.editBuf != "" {
		t.Errorf("expected Ctrl+U to clear editBuf, got %q", app.editBuf)
	}
	// Home/End inside FieldPopup selects first/last option
	app.handleConfigureKey(keyEvent{kind: keyEnd})
	if app.optCursor != len(app.currentFields()[0].options)-1 {
		t.Errorf("expected End to select last option, got optCursor=%d", app.optCursor)
	}
	app.handleConfigureKey(keyEvent{kind: keyHome})
	if app.optCursor != 0 {
		t.Errorf("expected Home to select first option, got optCursor=%d", app.optCursor)
	}
	app.handleConfigureKey(keyEvent{kind: keyEsc})

	// 2. Home/End in Configure
	app.handleConfigureKey(keyEvent{kind: keyEnd})
	if app.cursor != len(app.currentFields())-1 {
		t.Errorf("expected End in Configure to jump to last field, got %d", app.cursor)
	}
	app.handleConfigureKey(keyEvent{kind: keyHome})
	if app.cursor != 0 {
		t.Errorf("expected Home in Configure to jump to 0, got %d", app.cursor)
	}

	// 3. Reset confirmation: [X] -> [N] cancels, [X] -> [Y] resets
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: 'x'})
	if !app.confirmReset {
		t.Fatalf("expected confirmReset=true after pressing X")
	}
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: 'n'})
	if app.confirmReset || cfg.URL != "http://localhost:3000/api" {
		t.Errorf("expected N to cancel reset and preserve URL, got confirmReset=%v URL=%q", app.confirmReset, cfg.URL)
	}
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: 'x'})
	app.handleConfigureKey(keyEvent{kind: keyRune, ch: 'y'})
	if app.confirmReset || cfg.URL != "" {
		t.Errorf("expected Y to confirm reset and clear URL, got confirmReset=%v URL=%q", app.confirmReset, cfg.URL)
	}

	// 4. Swarm summary in Live Summary (wide 2-column layout)
	app.forceW = 120
	app.forceH = 36
	cfg.URLs = []string{"http://localhost:3000/a", "http://localhost:3000/b", "http://localhost:3000/c"}
	out.Reset()
	app.renderConfigure()
	if !strings.Contains(out.String(), "Swarm:") || !strings.Contains(out.String(), "3 URLs") {
		t.Errorf("expected Swarm summary in Configure Live Summary")
	}

	// 5. Pre-Flight response body snippet
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy","version":"1.2.3"}`))
	}))
	defer srv.Close()

	cfg.URLs = nil
	cfg.URL = srv.URL
	msg, isErr := runPreFlight(context.Background(), cfg)
	if isErr {
		t.Errorf("expected pre-flight to succeed, got error: %s", msg)
	}
	if !strings.Contains(msg, `{"status":"healthy","version":"1.2.3"}`) {
		t.Errorf("expected response body snippet in pre-flight message, got: %s", msg)
	}

	// 6. emitKeyBytes recognizes Ctrl+U (ASCII 21)
	ch := make(chan keyEvent, 4)
	emitKeyBytes([]byte{21}, ch)
	ev := <-ch
	if ev.kind != keyCtrlU {
		t.Errorf("expected keyCtrlU from byte 21, got %v", ev.kind)
	}
}
