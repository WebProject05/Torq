package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"gork/internal/config"
)

// FileConfig represents a JSON benchmark configuration profile where all fields are optional.
// Any parameter set on the CLI overrides the corresponding value from the config file.
type FileConfig struct {
	URL               *string  `json:"url"`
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
