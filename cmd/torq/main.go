package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"torq/internal/benchmark"
	"torq/internal/cli"
	"torq/internal/metrics"
	"torq/internal/output"
	"torq/internal/tui"
)

func main() {
	cfg, err := cli.Parse()
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Trap OS interrupt signals (Ctrl+C) for graceful benchmark cancellation
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var summary *metrics.Summary
	if cfg.TUI && !cfg.JSONOutput {
		summary = tui.Run(ctx, cfg)
		if summary == nil {
			os.Exit(0)
		}
	} else {
		summary = benchmark.RunWithContext(ctx, cfg)
	}

	if cfg.CompareFile != "" {
		comp, err := output.CompareBaseline(cfg.CompareFile, summary)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error comparing baseline: %v\n", err)
			os.Exit(1)
		}
		summary.Comparison = comp
	}

	var resultString string
	if cfg.JSONOutput {
		resultString, err = output.PrintJSON(summary)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error generating JSON output: %v\n", err)
			os.Exit(1)
		}
	} else {
		resultString = output.PrintTerminal(cfg, summary)
	}

	// Output routing
	if cfg.OutFile != "" {
		if err := os.WriteFile(cfg.OutFile, []byte(resultString), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing to file %s: %v\n", cfg.OutFile, err)
			os.Exit(1)
		}
		if !cfg.JSONOutput {
			fmt.Printf("Benchmark complete. Results written to %s\n", cfg.OutFile)
		}
	} else {
		fmt.Print(resultString)
	}

	if summary.Thresholds != nil && !summary.Thresholds.Passed {
		os.Exit(1)
	}
}
