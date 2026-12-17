package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"torq/internal/config"
)

// FileConfig represents a JSON benchmark configuration profile where all fields are optional.
// Any parameter set on the CLI overrides the corresponding value from the config file.
type FileConfig struct {
	URL               *string  `json:"url"`
	URLs              []string `json:"urls"`
	URLsFile          *string  `json:"urls_file"`
	OpenAPIFile       *string  `json:"openapi"`
	PostmanFile       *string  `json:"postman"`
	BaseURL           *string  `json:"base_url"`
	Threads           *int     `json:"threads"`
	Connections       *int     `json:"connections"`
	CPUs              *int     `json:"cpus"`
	Duration          *string  `json:"duration"`
	Warmup            *string  `json:"warmup"`
	RampUp            *string  `json:"ramp_up"`
	RampDown          *string  `json:"ramp_down"`
	Stages            *string  `json:"stages"`
	StepLoad          *bool    `json:"step_load"`
	StepConns         *int     `json:"step_conns"`
	StepDuration      *string  `json:"step_duration"`
	MaxLatency        *string  `json:"max_latency"`
	MaxErrorRate      *float64 `json:"max_error_rate"`
	MaxConns          *int     `json:"max_conns"`
	Rate              *int     `json:"rate"`
	Method            *string  `json:"method"`
	Headers           []string `json:"headers"`
	Body              *string  `json:"body"`
	BodyFile          *string  `json:"body_file"`
	Timeout           *string  `json:"timeout"`
	Insecure          *bool    `json:"insecure"`
	DisableKeepAlives *bool    `json:"no_keepalive"`
	TUI               *bool    `json:"tui"`
	JSONOutput        *bool    `json:"json"`
	OutFile           *string  `json:"out"`
	CompareFile       *string  `json:"compare"`
	Thresholds        *string  `json:"thresholds"`
}

func loadFileConfig(path string) (*FileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %q: %w", path, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var fc FileConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return nil, fmt.Errorf("failed to parse config file %q: %w", path, err)
	}
	return &fc, nil
}

func applyFileConfig(
	fc *FileConfig,
	cfg *config.Config,
	setFlags map[string]bool,
	headers *stringSlice,
	inlineBody *string,
	bodyFile *string,
	stagesRaw *string,
) error {
	isSet := func(names ...string) bool {
		for _, n := range names {
			if setFlags[n] {
				return true
			}
		}
		return false
	}

	if fc.URL != nil && cfg.URL == "" {
		cfg.URL = *fc.URL
	}
	if len(fc.URLs) > 0 && !isSet("urls") {
		cfg.URLs = append([]string(nil), fc.URLs...)
		cfg.URLsRaw = strings.Join(fc.URLs, ", ")
	}
	if fc.URLsFile != nil && !isSet("urls-file") {
		cfg.URLsFile = *fc.URLsFile
	}
	if fc.OpenAPIFile != nil && !isSet("openapi") {
		cfg.OpenAPIFile = *fc.OpenAPIFile
	}
	if fc.PostmanFile != nil && !isSet("postman") {
		cfg.PostmanFile = *fc.PostmanFile
	}
	if fc.BaseURL != nil && !isSet("base-url") {
		cfg.BaseURL = *fc.BaseURL
	}
	if fc.Threads != nil && !isSet("t", "threads") {
		cfg.Threads = *fc.Threads
	}
	if fc.Connections != nil && !isSet("c", "connections") {
		cfg.Connections = *fc.Connections
	}
	if fc.CPUs != nil && !isSet("cpus") {
		cfg.CPUs = *fc.CPUs
	}
	if fc.Duration != nil && !isSet("d", "duration") {
		d, err := time.ParseDuration(*fc.Duration)
		if err != nil {
			return fmt.Errorf("config duration %q: %w", *fc.Duration, err)
		}
		cfg.Duration = d
	}
	if fc.Warmup != nil && !isSet("w", "warmup") {
		d, err := time.ParseDuration(*fc.Warmup)
		if err != nil {
			return fmt.Errorf("config warmup %q: %w", *fc.Warmup, err)
		}
		cfg.Warmup = d
	}
	if fc.RampUp != nil && !isSet("ramp-up") {
		d, err := time.ParseDuration(*fc.RampUp)
		if err != nil {
			return fmt.Errorf("config ramp_up %q: %w", *fc.RampUp, err)
		}
		cfg.RampUp = d
	}
	if fc.RampDown != nil && !isSet("ramp-down") {
		d, err := time.ParseDuration(*fc.RampDown)
		if err != nil {
			return fmt.Errorf("config ramp_down %q: %w", *fc.RampDown, err)
		}
		cfg.RampDown = d
	}
	if fc.Stages != nil && !isSet("stages") {
		*stagesRaw = *fc.Stages
	}
	if fc.StepLoad != nil && !isSet("step-load") {
		cfg.StepLoad = *fc.StepLoad
	}
	if fc.StepConns != nil && !isSet("step-conns") {
		cfg.StepConns = *fc.StepConns
	}
	if fc.StepDuration != nil && !isSet("step-duration") {
		d, err := time.ParseDuration(*fc.StepDuration)
		if err != nil {
			return fmt.Errorf("config step_duration %q: %w", *fc.StepDuration, err)
		}
		cfg.StepDuration = d
	}
	if fc.MaxLatency != nil && !isSet("max-latency") {
		d, err := time.ParseDuration(*fc.MaxLatency)
		if err != nil {
			return fmt.Errorf("config max_latency %q: %w", *fc.MaxLatency, err)
		}
		cfg.MaxLatency = d
	}
	if fc.MaxErrorRate != nil && !isSet("max-error-rate") {
		cfg.MaxErrorRate = *fc.MaxErrorRate
	}
	if fc.MaxConns != nil && !isSet("max-conns") {
		cfg.MaxConns = *fc.MaxConns
	}
	if fc.Rate != nil && !isSet("r", "rate") {
		cfg.Rate = *fc.Rate
	}
	if fc.Method != nil && !isSet("X", "method") {
		cfg.Method = *fc.Method
	}
	if len(fc.Headers) > 0 && !isSet("H", "header") {
		*headers = append(*headers, fc.Headers...)
	}
	if fc.Body != nil && !isSet("b", "body") && !isSet("body-file") {
		*inlineBody = *fc.Body
	}
	if fc.BodyFile != nil && !isSet("body-file") && !isSet("b", "body") {
		*bodyFile = *fc.BodyFile
	}
	if fc.Timeout != nil && !isSet("timeout") {
		d, err := time.ParseDuration(*fc.Timeout)
		if err != nil {
			return fmt.Errorf("config timeout %q: %w", *fc.Timeout, err)
		}
		cfg.Timeout = d
	}
	if fc.Insecure != nil && !isSet("k", "insecure") {
		cfg.Insecure = *fc.Insecure
	}
	if fc.DisableKeepAlives != nil && !isSet("no-keepalive") {
		cfg.DisableKeepAlives = *fc.DisableKeepAlives
	}
	if fc.TUI != nil && !isSet("tui") {
		cfg.TUI = *fc.TUI
	}
	if fc.JSONOutput != nil && !isSet("json") {
		cfg.JSONOutput = *fc.JSONOutput
	}
	if fc.OutFile != nil && !isSet("o", "out") {
		cfg.OutFile = *fc.OutFile
	}
	if fc.CompareFile != nil && !isSet("compare") {
		cfg.CompareFile = *fc.CompareFile
	}
	if fc.Thresholds != nil && !isSet("thresholds") {
		cfg.ThresholdsRaw = *fc.Thresholds
	}
	return nil
}

// LoadConfigInto loads a JSON config profile into an existing Config (used by interactive TUI).
func LoadConfigInto(path string, cfg *config.Config) error {
	fc, err := loadFileConfig(path)
	if err != nil {
		return err
	}
	var headers stringSlice
	var inlineBody, bodyFile, stagesRaw string
	if err := applyFileConfig(fc, cfg, map[string]bool{}, &headers, &inlineBody, &bodyFile, &stagesRaw); err != nil {
		return err
	}
	if len(headers) > 0 {
		cfg.Headers = headers
	}
	if inlineBody != "" {
		cfg.Body = []byte(inlineBody)
	} else if bodyFile != "" {
		b, err := os.ReadFile(bodyFile)
		if err != nil {
			return fmt.Errorf("failed to read body file %q: %w", bodyFile, err)
		}
		cfg.Body = b
	}
	if stagesRaw != "" {
		stages, err := ParseStages(stagesRaw)
		if err != nil {
			return fmt.Errorf("invalid stages in config: %w", err)
		}
		cfg.StagesRaw = stagesRaw
		cfg.Stages = stages
		var totalDur time.Duration
		maxConns := 0
		for _, s := range stages {
			totalDur += s.Duration
			if s.StartConns > maxConns {
				maxConns = s.StartConns
			}
			if s.TargetConns > maxConns {
				maxConns = s.TargetConns
			}
		}
		cfg.Duration = totalDur
		if maxConns > cfg.Connections {
			cfg.Connections = maxConns
		}
	}
	if cfg.ThresholdsRaw != "" {
		rules, err := ParseThresholds(cfg.ThresholdsRaw)
		if err != nil {
			return fmt.Errorf("invalid thresholds in config: %w", err)
		}
		cfg.Thresholds = rules
	}
	cfg.ConfigFile = path
	return nil
}

// SaveConfigFile writes the current Config settings to a JSON config profile.
func SaveConfigFile(path string, cfg *config.Config) error {
	durStr := cfg.Duration.String()
	warmupStr := cfg.Warmup.String()
	rampUpStr := cfg.RampUp.String()
	rampDownStr := cfg.RampDown.String()
	stepDurStr := cfg.StepDuration.String()
	maxLatStr := cfg.MaxLatency.String()
	timeoutStr := cfg.Timeout.String()
	bodyStr := string(cfg.Body)

	fc := FileConfig{
		URL:               &cfg.URL,
		URLs:              cfg.URLs,
		URLsFile:          &cfg.URLsFile,
		OpenAPIFile:       &cfg.OpenAPIFile,
		PostmanFile:       &cfg.PostmanFile,
		BaseURL:           &cfg.BaseURL,
		Threads:           &cfg.Threads,
		Connections:       &cfg.Connections,
		CPUs:              &cfg.CPUs,
		Duration:          &durStr,
		Warmup:            &warmupStr,
		RampUp:            &rampUpStr,
		RampDown:          &rampDownStr,
		Stages:            &cfg.StagesRaw,
		StepLoad:          &cfg.StepLoad,
		StepConns:         &cfg.StepConns,
		StepDuration:      &stepDurStr,
		MaxLatency:        &maxLatStr,
		MaxErrorRate:      &cfg.MaxErrorRate,
		MaxConns:          &cfg.MaxConns,
		Rate:              &cfg.Rate,
		Method:            &cfg.Method,
		Headers:           cfg.Headers,
		Body:              &bodyStr,
		Timeout:           &timeoutStr,
		Insecure:          &cfg.Insecure,
		DisableKeepAlives: &cfg.DisableKeepAlives,
		TUI:               &cfg.TUI,
		JSONOutput:        &cfg.JSONOutput,
		OutFile:           &cfg.OutFile,
		CompareFile:       &cfg.CompareFile,
		Thresholds:        &cfg.ThresholdsRaw,
	}

	data, err := json.MarshalIndent(fc, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
		return fmt.Errorf("failed to write config file %q: %w", path, err)
	}
	cfg.ConfigFile = path
	return nil
}
