package cli

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseArgsDefaults(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	cfg, err := ParseArgs([]string{"http://example.com"}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.URL != "http://example.com" {
		t.Errorf("expected URL http://example.com, got %s", cfg.URL)
	}
	if cfg.Threads != 2 {
		t.Errorf("expected 2 threads, got %d", cfg.Threads)
	}
	if cfg.Connections != 10 {
		t.Errorf("expected 10 connections, got %d", cfg.Connections)
	}
	if cfg.Duration != 10*time.Second {
		t.Errorf("expected 10s duration, got %v", cfg.Duration)
	}
	if cfg.Method != "GET" {
		t.Errorf("expected GET method, got %s", cfg.Method)
	}
	if cfg.Timeout != 5*time.Second {
		t.Errorf("expected 5s timeout, got %v", cfg.Timeout)
	}
	if cfg.Insecure != false {
		t.Errorf("expected insecure false, got %v", cfg.Insecure)
	}
}

func TestParseArgsCustomFlags(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	args := []string{
		"-c", "50",
		"-t", "4",
		"-d", "30s",
		"-w", "5s",
		"-r", "1000",
		"-X", "POST",
		"-H", "Content-Type: application/json",
		"-H", "Authorization: Bearer token123",
		"-b", `{"key":"val"}`,
		"-k",
		"--no-keepalive",
		"--json",
		"-o", "output.json",
		"--thresholds", "p95<150ms, error-rate<1.0, rps>1000",
		"https://api.test.com/v1",
	}

	cfg, err := ParseArgs(args, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.URL != "https://api.test.com/v1" {
		t.Errorf("expected URL https://api.test.com/v1, got %s", cfg.URL)
	}
	if cfg.Connections != 50 {
		t.Errorf("expected 50 connections, got %d", cfg.Connections)
	}
	if cfg.Threads != 4 {
		t.Errorf("expected 4 threads, got %d", cfg.Threads)
	}
	if cfg.Duration != 30*time.Second {
		t.Errorf("expected 30s duration, got %v", cfg.Duration)
	}
	if cfg.Warmup != 5*time.Second {
		t.Errorf("expected 5s warmup, got %v", cfg.Warmup)
	}
	if cfg.Rate != 1000 {
		t.Errorf("expected rate 1000, got %d", cfg.Rate)
	}
	if cfg.Method != "POST" {
		t.Errorf("expected POST method, got %s", cfg.Method)
	}
	if len(cfg.Headers) != 2 {
		t.Errorf("expected 2 headers, got %d", len(cfg.Headers))
	}
	if string(cfg.Body) != `{"key":"val"}` {
		t.Errorf("expected body to match, got %s", string(cfg.Body))
	}
	if !cfg.Insecure {
		t.Errorf("expected Insecure true, got %v", cfg.Insecure)
	}
	if !cfg.DisableKeepAlives {
		t.Errorf("expected DisableKeepAlives true, got %v", cfg.DisableKeepAlives)
	}
	if !cfg.JSONOutput {
		t.Errorf("expected JSONOutput true, got %v", cfg.JSONOutput)
	}
	if cfg.OutFile != "output.json" {
		t.Errorf("expected OutFile output.json, got %s", cfg.OutFile)
	}
	if len(cfg.Thresholds) != 3 {
		t.Errorf("expected 3 parsed thresholds, got %d", len(cfg.Thresholds))
	}
}

func TestParseArgsBodyFile(t *testing.T) {
	tempDir := t.TempDir()
	bodyPath := filepath.Join(tempDir, "body.json")
	if err := os.WriteFile(bodyPath, []byte(`{"hello":"world"}`), 0644); err != nil {
		t.Fatalf("failed to write body file: %v", err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	cfg, err := ParseArgs([]string{"--body-file", bodyPath, "http://example.com"}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(cfg.Body) != `{"hello":"world"}` {
		t.Errorf("expected body file content, got %s", string(cfg.Body))
	}
}

func TestParseArgsMutualExclusiveBody(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	_, err := ParseArgs([]string{"-b", "inline", "--body-file", "file.json", "http://example.com"}, stdout, stderr)
	if err == nil {
		t.Fatalf("expected error for mutually exclusive body args, got nil")
	}
}

func TestParseArgsVersionAndHelp(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	_, err := ParseArgs([]string{"--version"}, stdout, stderr)
	if !errors.Is(err, flag.ErrHelp) {
		t.Errorf("expected ErrHelp on version flag, got %v", err)
	}
	if !bytes.Contains(stdout.Bytes(), []byte("torq v")) {
		t.Errorf("expected version output in stdout, got %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	_, err = ParseArgs([]string{"--help"}, stdout, stderr)
	if !errors.Is(err, flag.ErrHelp) {
		t.Errorf("expected ErrHelp on help flag, got %v", err)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("Usage:")) {
		t.Errorf("expected usage output in stderr, got %s", stderr.String())
	}
}

func TestParseArgsConfigProfile(t *testing.T) {
	tempDir := t.TempDir()
	cfgPath := filepath.Join(tempDir, "bench.json")
	cfgJSON := `{
		"threads": 4,
		"connections": 40,
		"duration": "20s",
		"method": "POST",
		"tui": true,
		"thresholds": "p95<200ms"
	}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	// CLI passes -c 80 (overrides config 40) and positional URL
	cfg, err := ParseArgs([]string{"--config", cfgPath, "-c", "80", "https://api.example.com/v2"}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.URL != "https://api.example.com/v2" {
		t.Errorf("expected URL from CLI, got %s", cfg.URL)
	}
	if cfg.Connections != 80 {
		t.Errorf("expected CLI override connections 80, got %d", cfg.Connections)
	}
	if cfg.Threads != 4 {
		t.Errorf("expected threads 4 from config, got %d", cfg.Threads)
	}
	if cfg.Duration != 20*time.Second {
		t.Errorf("expected duration 20s from config, got %v", cfg.Duration)
	}
	if cfg.Method != "POST" {
		t.Errorf("expected method POST from config, got %s", cfg.Method)
	}
	if !cfg.TUI {
		t.Errorf("expected TUI true from config")
	}
	if len(cfg.Thresholds) != 1 {
		t.Errorf("expected 1 parsed threshold from config, got %d", len(cfg.Thresholds))
	}
}

func TestParseArgsTUIWithoutURL(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	cfg, err := ParseArgs([]string{"--tui"}, stdout, stderr)
	if err != nil {
		t.Fatalf("expected --tui without URL to succeed, got %v", err)
	}
	if !cfg.TUI {
		t.Errorf("expected cfg.TUI true")
	}
	if err := ValidateForRun(cfg); err == nil {
		t.Errorf("expected ValidateForRun to fail when URL is empty")
	}
}

func TestSaveAndLoadConfigFile(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "saved.json")

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cfg, err := ParseArgs([]string{"-c", "25", "-t", "3", "-d", "12s", "https://example.com/api"}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := SaveConfigFile(path, cfg); err != nil {
		t.Fatalf("SaveConfigFile failed: %v", err)
	}

	loaded, _ := ParseArgs([]string{"--tui"}, stdout, stderr)
	if err := LoadConfigInto(path, loaded); err != nil {
		t.Fatalf("LoadConfigInto failed: %v", err)
	}
	if loaded.URL != "https://example.com/api" || loaded.Connections != 25 || loaded.Threads != 3 {
		t.Errorf("unexpected loaded config: %+v", loaded)
	}
}

func TestParseArgsSwarmURLs(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	cfg, err := ParseArgs([]string{"--urls", "http://localhost:3000/a, http://localhost:3000/b"}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.URLs) != 2 {
		t.Fatalf("expected 2 swarm URLs, got %d", len(cfg.URLs))
	}

	urlsFile := filepath.Join(t.TempDir(), "urls.txt")
	if err := os.WriteFile(urlsFile, []byte("# comment\nhttp://localhost:3000/x\nhttp://localhost:3000/y\n"), 0644); err != nil {
		t.Fatalf("failed to write urls file: %v", err)
	}
	cfg2, err := ParseArgs([]string{"--urls-file", urlsFile}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error with --urls-file: %v", err)
	}
	if len(cfg2.URLs) != 2 || cfg2.URLs[0] != "http://localhost:3000/x" {
		t.Errorf("unexpected swarm URLs from file: %+v", cfg2.URLs)
	}
}

func TestParseArgsURLBeforeFlagsAndMethodValidation(t *testing.T) {
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	// URL placed before -X POST -b '{...}'
	cfg, err := ParseArgs([]string{"http://localhost:3000/jobs", "-X", "post", "-b", `{"name":"a"}`}, stdout, stderr)
	if err != nil {
		t.Fatalf("unexpected error when URL precedes flags: %v", err)
	}
	if cfg.URL != "http://localhost:3000/jobs" {
		t.Errorf("expected URL http://localhost:3000/jobs, got %s", cfg.URL)
	}
	if cfg.Method != "POST" {
		t.Errorf("expected method POST, got %s", cfg.Method)
	}
	if string(cfg.Body) != `{"name":"a"}` {
		t.Errorf("expected body preserved, got %s", string(cfg.Body))
	}

	// Invalid HTTP method should fail validation
	if _, err := ParseArgs([]string{"-X", "INVALID", "http://localhost:3000/jobs"}, stdout, stderr); err == nil {
		t.Errorf("expected error for invalid HTTP method INVALID, got nil")
	}
}
