package cli

import (
	"testing"

	"gork/internal/config"
)

func TestParseCurl(t *testing.T) {
	t.Run("POST with headers body and insecure", func(t *testing.T) {
		cmd := `curl -k -H "Content-Type: application/json" -H 'Authorization: Bearer tok123' --data-raw '{"name":"gork"}' https://api.example.com/v1/items`
		spec, err := ParseCurl(cmd)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if spec.Method != "POST" {
			t.Errorf("expected POST, got %s", spec.Method)
		}
		if spec.URL != "https://api.example.com/v1/items" {
			t.Errorf("expected URL, got %s", spec.URL)
		}
		if len(spec.Headers) != 2 {
			t.Errorf("expected 2 headers, got %d", len(spec.Headers))
		}
		if spec.Body != `{"name":"gork"}` {
			t.Errorf("expected JSON body, got %s", spec.Body)
		}
		if !spec.Insecure {
			t.Errorf("expected Insecure true")
		}
	})

	t.Run("multiline curl with explicit PUT", func(t *testing.T) {
		cmd := "curl -X PUT \\\n  -H \"Accept: application/json\" \\\n  http://localhost:3000/users/1"
		cfg := &config.Config{}
		if err := ApplyCurlToConfig(cmd, cfg); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Method != "PUT" || cfg.URL != "http://localhost:3000/users/1" || len(cfg.Headers) != 1 {
			t.Errorf("unexpected applied config: %+v", cfg)
		}
	})

	t.Run("missing URL returns error", func(t *testing.T) {
		if _, err := ParseCurl("curl -X GET"); err == nil {
			t.Errorf("expected error for missing URL")
		}
	})
}
