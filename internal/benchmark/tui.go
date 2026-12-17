package benchmark

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"torq/internal/config"
)

const (
	liveBuckets          = 64
	liveBucketsPerDecade = 8.0
)

// Progress tracks lock-free real-time benchmark execution counters.
type Progress struct {
	Requests     atomic.Int64
	Errors       atomic.Int64
	ActiveConns  atomic.Int64
	BytesRead    atomic.Int64
	TrackLatency bool

	Status2xx    atomic.Int64
	Status3xx    atomic.Int64
	Status4xx    atomic.Int64
	Status5xx    atomic.Int64
	TransportErr atomic.Int64

	TotalLatencyNs atomic.Int64
	MinLatencyNs   atomic.Int64
	MaxLatencyNs   atomic.Int64
	LatBuckets     [liveBuckets]atomic.Int64
}

func (p *Progress) recordResult(statusCode int, latency time.Duration, hasErr bool) {
	p.Requests.Add(1)
	if hasErr || statusCode >= 400 || statusCode == 0 {
		p.Errors.Add(1)
	}
	if !p.TrackLatency {
		return
	}

	if hasErr {
		p.TransportErr.Add(1)
	} else if statusCode >= 200 && statusCode < 300 {
		p.Status2xx.Add(1)
	} else if statusCode >= 300 && statusCode < 400 {
		p.Status3xx.Add(1)
	} else if statusCode >= 400 && statusCode < 500 {
		p.Status4xx.Add(1)
	} else if statusCode >= 500 && statusCode < 600 {
		p.Status5xx.Add(1)
	}

	if latency > 0 {
		ns := latency.Nanoseconds()
		p.TotalLatencyNs.Add(ns)
		updateAtomicMin(&p.MinLatencyNs, ns)
		updateAtomicMax(&p.MaxLatencyNs, ns)
		p.LatBuckets[latencyToLiveBucket(latency)].Add(1)
	}
}

func updateAtomicMin(target *atomic.Int64, val int64) {
	for {
		cur := target.Load()
		if cur != 0 && cur <= val {
			return
		}
		if target.CompareAndSwap(cur, val) {
			return
		}
	}
}

func updateAtomicMax(target *atomic.Int64, val int64) {
	for {
		cur := target.Load()
		if cur >= val {
			return
		}
		if target.CompareAndSwap(cur, val) {
			return
		}
	}
}

func latencyToLiveBucket(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	micros := float64(d.Nanoseconds()) / 1000.0
	if micros < 1.0 {
		return 0
	}
	b := int(math.Log10(micros) * liveBucketsPerDecade)
	if b < 0 {
		return 0
	}
	if b >= liveBuckets {
		return liveBuckets - 1
	}
	return b
}

func liveBucketToLatency(bucket int) time.Duration {
	if bucket <= 0 {
		return time.Microsecond
	}
	micros := math.Pow(10, float64(bucket)/liveBucketsPerDecade)
	return time.Duration(micros * float64(time.Microsecond))
}

func (p *Progress) livePercentile(pct float64) time.Duration {
	var counts [liveBuckets]int64
	var total int64
	for i := 0; i < liveBuckets; i++ {
		c := p.LatBuckets[i].Load()
		counts[i] = c
		total += c
	}
	if total == 0 {
		return 0
	}
	target := int64(math.Ceil(float64(total) * pct))
	var acc int64
	for i := 0; i < liveBuckets; i++ {
		acc += counts[i]
		if acc >= target {
			return liveBucketToLatency(i)
		}
	}
	return time.Duration(p.MaxLatencyNs.Load())
}

// startTUITicker runs a clean 250ms alternate-screen dashboard and returns an idempotent stop function.
func startTUITicker(ctx context.Context, cfg *config.Config, progress *Progress, totalDuration time.Duration, out io.Writer) func() {
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	start := time.Now()

	fmt.Fprint(out, "\033[?1049h\033[?25l")

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()

		var prevReqs int64
		prevTime := start
		var rpsHistory []float64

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

			frame := RenderTUIFrame(cfg, progress, elapsed, totalDuration, curRPS, rpsHistory)
			fmt.Fprintf(out, "\033[H%s\033[J", frame)
		}

		render(time.Now())

		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case now := <-ticker.C:
				render(now)
			}
		}
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			close(stopCh)
			<-doneCh
			fmt.Fprint(out, "\033[?25h\033[?1049l")
		})
	}
}

// RenderTUIFrame formats the live boxed 2-column benchmark dashboard.
func RenderTUIFrame(cfg *config.Config, p *Progress, elapsed, totalDuration time.Duration, curRPS float64, rpsHistory []float64) string {
	const (
		leftWidth  = 40
		rightWidth = 42
		totalWidth = leftWidth + 2 + rightWidth
	)

	reqs := p.Requests.Load()
	errs := p.Errors.Load()
	conns := p.ActiveConns.Load()

	avgRPS := 0.0
	if elapsed.Seconds() > 0 {
		avgRPS = float64(reqs) / elapsed.Seconds()
	}

	errPct := 0.0
	if reqs > 0 {
		errPct = (float64(errs) / float64(reqs)) * 100.0
	}

	method := cfg.Method
	if method == "" {
		method = "GET"
	}
	modeBadge := "STANDARD"
	if len(cfg.URLs) > 1 {
		modeBadge = fmt.Sprintf("SWARM:%d", len(cfg.URLs))
	} else if cfg.StepLoad {
		modeBadge = "STEP-LOAD"
	} else if len(cfg.Stages) > 0 {
		modeBadge = "STAGED"
	}

	targetDisplay := cfg.URL
	if len(cfg.URLs) > 1 {
		targetDisplay = fmt.Sprintf("%d URLs (%s, ...)", len(cfg.URLs), cfg.URLs[0])
	}

	// Header box
	targetLine := fmt.Sprintf("\033[1;36mTORQ LIVE\033[0m [\033[33m%s\033[0m]  \033[1m%s\033[0m %s", modeBadge, method, truncateVisible(targetDisplay, totalWidth-34))
	var progressLine string
	if totalDuration > 0 {
		pct := (elapsed.Seconds() / totalDuration.Seconds()) * 100.0
		if pct > 100 {
			pct = 100
		}
		bar := renderTUIBar(pct, totalWidth-34)
		progressLine = fmt.Sprintf("Progress [\033[1;36m%s\033[0m] %5.1f%%  %.1fs / %s",
			bar, pct, elapsed.Seconds(), totalDuration.Round(time.Millisecond))
	} else {
		progressLine = fmt.Sprintf("Elapsed: \033[1;36m%.1fs\033[0m  (step-load mode)", elapsed.Seconds())
	}
	headerBox := drawBox("", []string{targetLine, progressLine}, totalWidth)

	// Row 1 Left: Throughput & Load
	bytesPerSec := 0.0
	if elapsed.Seconds() > 0 {
		bytesPerSec = float64(p.BytesRead.Load()) / elapsed.Seconds()
	}
	throughputBox := drawBox("Throughput & Load", []string{
		fmt.Sprintf("Active Conns:   \033[1m%d\033[0m", conns),
		fmt.Sprintf("Total Requests: \033[1m%s\033[0m", formatIntWithCommas(reqs)),
		fmt.Sprintf("Current RPS:    \033[1;32m%s\033[0m  (Avg: %s)", formatFloatWithCommas(curRPS), formatFloatWithCommas(avgRPS)),
		fmt.Sprintf("Bandwidth:      \033[1;36m%s/s\033[0m", formatLiveBytes(int64(bytesPerSec))),
	}, leftWidth)

	// Row 1 Right: RPS Trend Sparkline
	peakRPS := 0.0
	for _, v := range rpsHistory {
		if v > peakRPS {
			peakRPS = v
		}
	}
	spark := renderSparkline(rpsHistory)
	if spark == "" {
		spark = "▁"
	}
	trendBox := drawBox("RPS Trend", []string{
		fmt.Sprintf("Peak: \033[1m%-10s\033[0m  Now: \033[1;32m%s\033[0m", formatFloatWithCommas(peakRPS), formatFloatWithCommas(curRPS)),
		"",
		fmt.Sprintf("\033[36m%s\033[0m", spark),
		fmt.Sprintf("\033[2m%-*s\033[0m", rightWidth-4, "recent 250ms intervals"),
	}, rightWidth)

	// Row 2 Left: Latency
	avgLat := time.Duration(0)
	if reqs > 0 {
		avgLat = time.Duration(p.TotalLatencyNs.Load() / reqs)
	}
	minLat := time.Duration(p.MinLatencyNs.Load())
	maxLat := time.Duration(p.MaxLatencyNs.Load())
	p50 := p.livePercentile(0.50)
	p95 := p.livePercentile(0.95)
	p99 := p.livePercentile(0.99)

	latencyBox := drawBox("Latency", []string{
		fmt.Sprintf("Min: %-10s  P50: \033[1m%-10s\033[0m", formatShortDuration(minLat), formatShortDuration(p50)),
		fmt.Sprintf("Avg: %-10s  P95: \033[1;33m%-10s\033[0m", formatShortDuration(avgLat), formatShortDuration(p95)),
		fmt.Sprintf("Max: %-10s  P99: \033[1;31m%-10s\033[0m", formatShortDuration(maxLat), formatShortDuration(p99)),
	}, leftWidth)

	// Row 2 Right: Responses & Errors
	errColor := "\033[1;32m"
	if errs > 0 {
		errColor = "\033[1;31m"
	}
	statusBox := drawBox("Responses & Errors", []string{
		fmt.Sprintf("\033[32m2xx:\033[0m %-9d  \033[36m3xx:\033[0m %-9d", p.Status2xx.Load(), p.Status3xx.Load()),
		fmt.Sprintf("\033[33m4xx:\033[0m %-9d  \033[31m5xx:\033[0m %-9d", p.Status4xx.Load(), p.Status5xx.Load()),
		fmt.Sprintf("Errors: %s%s (%.2f%%)\033[0m  Net: %d", errColor, formatIntWithCommas(errs), errPct, p.TransportErr.Load()),
	}, rightWidth)

	var b strings.Builder
	for _, line := range headerBox {
		b.WriteString(line + "\033[K\n")
	}
	for _, line := range joinColumns(throughputBox, trendBox, "  ") {
		b.WriteString(line + "\033[K\n")
	}
	for _, line := range joinColumns(latencyBox, statusBox, "  ") {
		b.WriteString(line + "\033[K\n")
	}
	if len(cfg.Thresholds) > 0 {
		b.WriteString(fmt.Sprintf(" \033[1;36mSLA Watch:\033[0m %d rule(s) active (%s)\033[K\n",
			len(cfg.Thresholds), truncateVisible(cfg.ThresholdsRaw, totalWidth-28)))
	}
	b.WriteString(" \033[2m[Q / Esc / Ctrl+C] Stop early & show full report   •   Refresh: 250ms\033[0m\033[K\n")
	return b.String()
}

func formatLiveBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func drawBox(title string, lines []string, width int) []string {
	inner := width - 4 // "│ " + content + " │"
	if inner < 1 {
		inner = 1
	}

	var top string
	if title == "" {
		top = "\033[2m╭" + strings.Repeat("─", width-2) + "╮\033[0m"
	} else {
		label := " " + title + " "
		rem := width - 3 - len([]rune(label))
		if rem < 0 {
			rem = 0
		}
		top = "\033[2m╭─\033[0m\033[1;36m" + label + "\033[0m\033[2m" + strings.Repeat("─", rem) + "╮\033[0m"
	}

	out := make([]string, 0, len(lines)+2)
	out = append(out, top)
	for _, l := range lines {
		padded := padRightVisible(l, inner)
		out = append(out, "\033[2m│\033[0m "+padded+" \033[2m│\033[0m")
	}
	out = append(out, "\033[2m╰"+strings.Repeat("─", width-2)+"╯\033[0m")
	return out
}

func joinColumns(left, right []string, gap string) []string {
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		out = append(out, l+gap+r)
	}
	return out
}

func visibleLen(s string) int {
	count := 0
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
		count++
	}
	return count
}

func padRightVisible(s string, width int) string {
	v := visibleLen(s)
	if v >= width {
		return s
	}
	return s + strings.Repeat(" ", width-v)
}

func truncateVisible(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen || maxLen <= 3 {
		return s
	}
	return string(runes[:maxLen-3]) + "..."
}

func renderTUIBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int((pct / 100.0) * float64(width))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func renderSparkline(values []float64) string {
	blocks := []rune("▁▂▃▄▅▆▇█")
	maxVal := 0.0
	for _, v := range values {
		if v > maxVal {
			maxVal = v
		}
	}
	var b strings.Builder
	for _, v := range values {
		if maxVal <= 0 {
			b.WriteRune(blocks[0])
			continue
		}
		idx := int((v / maxVal) * float64(len(blocks)-1))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		b.WriteRune(blocks[idx])
	}
	return b.String()
}

func formatShortDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d < time.Millisecond {
		return fmt.Sprintf("%.1fµs", float64(d.Nanoseconds())/1000.0)
	}
	if d < time.Second {
		return fmt.Sprintf("%.2fms", float64(d.Nanoseconds())/1000000.0)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}
