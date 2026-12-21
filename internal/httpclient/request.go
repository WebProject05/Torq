package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"torq/internal/config"
)

// Builder pre-compiles request metadata for zero-allocation request construction in hot worker loops.
type Builder struct {
	cfg        *config.Config
	headers    http.Header
	customHost string
}

// NewBuilder pre-parses headers and initializes the request template.
func NewBuilder(cfg *config.Config) *Builder {
	headers := make(http.Header)
	var customHost string

	for _, h := range cfg.Headers {
		parts := strings.SplitN(h, ":", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			if strings.EqualFold(key, "Host") {
				customHost = val
			} else {
				headers.Add(key, val)
			}
		}
	}

	return &Builder{
		cfg:        cfg,
		headers:    headers,
		customHost: customHost,
	}
}

// Targets returns all configured TargetSpecs (OpenAPI/Postman targets, Swarm URLs, or single target).
func (b *Builder) Targets() []config.TargetSpec {
	if len(b.cfg.Targets) > 0 {
		return b.cfg.Targets
	}
	if len(b.cfg.URLs) > 0 {
		out := make([]config.TargetSpec, 0, len(b.cfg.URLs))
		for _, u := range b.cfg.URLs {
			out = append(out, config.TargetSpec{URL: u})
		}
		return out
	}
	return []config.TargetSpec{{URL: b.cfg.URL}}
}

// TargetURLs returns all configured target URLs (swarm list or single URL).
func (b *Builder) TargetURLs() []string {
	if len(b.cfg.Targets) > 0 {
		out := make([]string, 0, len(b.cfg.Targets))
		for _, t := range b.cfg.Targets {
			out = append(out, t.URL)
		}
		return out
	}
	if len(b.cfg.URLs) > 0 {
		return b.cfg.URLs
	}
	return []string{b.cfg.URL}
}

// BuildWithContext creates a fresh http.Request bound to the worker context.
func (b *Builder) BuildWithContext(ctx context.Context) (*http.Request, error) {
	return b.BuildURLWithContext(ctx, b.cfg.URL)
}

// BuildURLWithContext creates a fresh http.Request for the specified target URL.
func (b *Builder) BuildURLWithContext(ctx context.Context, targetURL string) (*http.Request, error) {
	return b.BuildTargetWithContext(ctx, config.TargetSpec{URL: targetURL})
}

// BuildTargetWithContext creates a fresh http.Request using a TargetSpec's method, URL, headers, and body (falling back to global Config).
func (b *Builder) BuildTargetWithContext(ctx context.Context, target config.TargetSpec) (*http.Request, error) {
	method := strings.ToUpper(strings.TrimSpace(target.Method))
	if method == "" {
		method = strings.ToUpper(strings.TrimSpace(b.cfg.Method))
	}
	if method == "" {
		method = "GET"
	}

	bodyBytes := target.Body
	if len(bodyBytes) == 0 && method != "GET" && method != "HEAD" && method != "OPTIONS" {
		bodyBytes = b.cfg.Body
	}

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, target.URL, bodyReader)
	if err != nil {
		return nil, err
	}

	if b.customHost != "" {
		req.Host = b.customHost
	}

	// Efficient header cloning from global config
	for k, vv := range b.headers {
		for _, v := range vv {
			req.Header.Add(k, v)
		}
	}

	// Apply per-target headers (e.g. from OpenAPI/Postman)
	for _, h := range target.Headers {
		parts := strings.SplitN(h, ":", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			if strings.EqualFold(key, "Host") {
				req.Host = val
			} else {
				req.Header.Set(key, val)
			}
		}
	}

	if len(bodyBytes) > 0 {
		if req.Header.Get("Content-Type") == "" && json.Valid(bytes.TrimSpace(bodyBytes)) {
			req.Header.Set("Content-Type", "application/json")
		}
		req.ContentLength = int64(len(bodyBytes))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(bodyBytes)), nil
		}
	}

	return req, nil
}

// Build creates a fresh http.Request with context.Background().
func (b *Builder) Build() (*http.Request, error) {
	return b.BuildWithContext(context.Background())
}
