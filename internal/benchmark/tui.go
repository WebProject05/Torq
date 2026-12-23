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

// LiveP95 returns the current approximate 95th-percentile latency.
func (p *Progress) LiveP95() time.Duration {
	return p.livePercentile(0.95)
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
		var p95History []float64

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

			frame := RenderTUIFrameWithGraphs(cfg, progress, elapsed, totalDuration, curRPS, rpsHistory, p95History)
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
	return RenderTUIFrameWithGraphs(cfg, p, elapsed, totalDuration, curRPS, rpsHistory, nil)
}

// RenderTUIFrameWithGraphs formats the live boxed 2-column benchmark dashboard with multi-row RPS & latency graphs.
func RenderTUIFrameWithGraphs(cfg *config.Config, p *Progress, elapsed, totalDuration time.Duration, curRPS float64, rpsHistory, p95History []float64) string {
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

	// Row 1 Left: Throughput & Load + Live Status Bar (6 lines)
	bytesPerSec := 0.0
	if elapsed.Seconds() > 0 {
		bytesPerSec = float64(p.BytesRead.Load()) / elapsed.Seconds()
	}
	errColor := "\033[1;32m"
	if errs > 0 {
		errColor = "\033[1;31m"
	}
	statusBar := renderStatusRatioBar(p, 14)
	throughputBox := drawBox("Throughput & Load", []string{
		fmt.Sprintf("Conns: \033[1m%-5d\033[0m  Reqs: \033[1m%s\033[0m", conns, formatIntWithCommas(reqs)),
		fmt.Sprintf("RPS:   \033[1;32m%-8s\033[0m Avg: %s", formatFloatWithCommas(curRPS), formatFloatWithCommas(avgRPS)),
		fmt.Sprintf("BW:    \033[1;36m%s/s\033[0m", formatLiveBytes(int64(bytesPerSec))),
		fmt.Sprintf("Errs:  %s%s (%.2f%%)\033[0m", errColor, formatIntWithCommas(errs), errPct),
		fmt.Sprintf("Mix:   [%s] %d/%d", statusBar, p.Status2xx.Load(), errs),
		fmt.Sprintf("\033[32m2xx:%-5d\033[0m \033[36m3:%-3d\033[0m \033[33m4:%-3d\033[0m \033[31m5:%-3d\033[0m", p.Status2xx.Load(), p.Status3xx.Load(), p.Status4xx.Load(), p.Status5xx.Load()),
	}, leftWidth)

	// Row 1 Right: Multi-Row RPS Time-Series Graph (6 lines)
	peakRPS := 0.0
	for _, v := range rpsHistory {
		if v > peakRPS {
			peakRPS = v
		}
	}
	rpsGraphRows := renderMultiRowGraph(rpsHistory, 4, 29, "\033[36m", formatCompactFloat)
	trendLines := []string{
		fmt.Sprintf("Peak: \033[1m%-8s\033[0m Now: \033[1;32m%s\033[0m", formatCompactFloat(peakRPS), formatCompactFloat(curRPS)),
	}
	trendLines = append(trendLines, rpsGraphRows...)
	trendLines = append(trendLines, "\033[2mtime ─────────────────────────> now\033[0m")
	trendBox := drawBox("RPS Time-Series", trendLines, rightWidth)

	// Row 2 Left: Latency & Live Histogram (6 lines)
	avgLat := time.Duration(0)
	if reqs > 0 {
		avgLat = time.Duration(p.TotalLatencyNs.Load() / reqs)
	}
	minLat := time.Duration(p.MinLatencyNs.Load())
	maxLat := time.Duration(p.MaxLatencyNs.Load())
	p50 := p.livePercentile(0.50)
	p95 := p.livePercentile(0.95)
	p99 := p.livePercentile(0.99)

	fastCnt, medCnt, slowCnt, distTot := liveLatencyDist(p)
	distLine := func(label, color string, cnt int64) string {
		pct := 0.0
		if distTot > 0 {
			pct = float64(cnt) * 100.0 / float64(distTot)
		}
		bar := renderTUIBar(pct, 14)
		return fmt.Sprintf("%-7s %s%s\033[0m %5.1f%%", label, color, bar, pct)
	}

	latencyBox := drawBox("Latency & Distribution", []string{
		fmt.Sprintf("Min: %-9s P50: \033[1m%-9s\033[0m", formatShortDuration(minLat), formatShortDuration(p50)),
		fmt.Sprintf("Avg: %-9s P95: \033[1;33m%-9s\033[0m", formatShortDuration(avgLat), formatShortDuration(p95)),
		fmt.Sprintf("Max: %-9s P99: \033[1;31m%-9s\033[0m", formatShortDuration(maxLat), formatShortDuration(p99)),
		distLine("<10ms", "\033[32m", fastCnt),
		distLine("10-100m", "\033[33m", medCnt),
		distLine(">100ms", "\033[31m", slowCnt),
	}, leftWidth)

	// Row 2 Right: Multi-Row P95 Latency Graph (6 lines)
	if len(p95History) == 0 {
		p95Ms := float64(p95.Nanoseconds()) / 1e6
		p95History = []float64{p95Ms}
	}
	peakP95 := 0.0
	for _, v := range p95History {
		if v > peakP95 {
			peakP95 = v
		}
	}
	curP95 := p95History[len(p95History)-1]
	latGraphColor := "\033[32m"
	if curP95 >= 250 {
		latGraphColor = "\033[31m"
	} else if curP95 >= 50 {
		latGraphColor = "\033[33m"
	}
	p95GraphRows := renderMultiRowGraph(p95History, 4, 29, latGraphColor, formatCompactMs)
	p95Lines := []string{
		fmt.Sprintf("Now: \033[1;33m%-7s\033[0m Peak: \033[1m%-7s\033[0m NetErr: %d", formatCompactMs(curP95), formatCompactMs(peakP95), p.TransportErr.Load()),
	}
	p95Lines = append(p95Lines, p95GraphRows...)
	p95Lines = append(p95Lines, "\033[2mP95 latency (250ms buckets) ───> now\033[0m")
	statusBox := drawBox("P95 Latency Graph", p95Lines, rightWidth)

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

func renderMultiRowGraph(values []float64, rows, cols int, color string, fmtAxis func(float64) string) []string {
	if rows < 2 {
		rows = 2
	}
	if cols < 4 {
		cols = 4
	}
	blocks := []rune(" ▁▂▃▄▅▆▇█")

	// Take up to last `cols` samples, left-padded with zeros if fewer.
	samples := make([]float64, cols)
	if len(values) > 0 {
		start := 0
		if len(values) > cols {
			start = len(values) - cols
		}
		offset := cols - (len(values) - start)
		for i := start; i < len(values); i++ {
			v := values[i]
			if v < 0 {
				v = 0
			}
			samples[offset+(i-start)] = v
		}
	}

	maxVal := 0.0
	for _, v := range samples {
		if v > maxVal {
			maxVal = v
		}
	}
	if maxVal <= 0 {
		maxVal = 1
	}

	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		// r=0 is top row, r=rows-1 is bottom row
		rowIdxFromBottom := rows - 1 - r
		var axis string
		switch r {
		case 0:
			axis = fmt.Sprintf("%6s", fmtAxis(maxVal))
		case rows / 2:
			axis = fmt.Sprintf("%6s", fmtAxis(maxVal/2.0))
		case rows - 1:
			axis = fmt.Sprintf("%6s", fmtAxis(0))
		default:
			axis = "      "
		}

		var bar strings.Builder
		for _, v := range samples {
			// Height in total sub-steps (rows * 8)
			totalUnits := (v / maxVal) * float64(rows*8)
			cellUnits := totalUnits - float64(rowIdxFromBottom*8)
			if cellUnits <= 0 {
				bar.WriteRune(' ')
			} else if cellUnits >= 8 {
				bar.WriteRune('█')
			} else {
				idx := int(math.Round(cellUnits))
				if idx < 1 {
					idx = 1
				}
				if idx > 8 {
					idx = 8
				}
				bar.WriteRune(blocks[idx])
			}
		}
		out[r] = fmt.Sprintf("\033[2m%s│\033[0m%s%s\033[0m", axis, color, bar.String())
	}
	return out
}

func renderStatusRatioBar(p *Progress, width int) string {
	s2 := p.Status2xx.Load()
	s3 := p.Status3xx.Load()
	s4 := p.Status4xx.Load()
	s5 := p.Status5xx.Load() + p.TransportErr.Load()
	tot := s2 + s3 + s4 + s5
	if tot <= 0 {
		return "\033[2m" + strings.Repeat("░", width) + "\033[0m"
	}
	n2 := int(math.Round(float64(s2) / float64(tot) * float64(width)))
	n3 := int(math.Round(float64(s3) / float64(tot) * float64(width)))
	n4 := int(math.Round(float64(s4) / float64(tot) * float64(width)))
	n5 := width - n2 - n3 - n4
	if n5 < 0 {
		n5 = 0
		for n2+n3+n4 > width {
			if n2 > 0 {
				n2--
			} else if n3 > 0 {
				n3--
			} else if n4 > 0 {
				n4--
			}
		}
	}
	return "\033[32m" + strings.Repeat("█", n2) +
		"\033[36m" + strings.Repeat("█", n3) +
		"\033[33m" + strings.Repeat("█", n4) +
		"\033[31m" + strings.Repeat("█", n5) + "\033[0m"
}

func liveLatencyDist(p *Progress) (fast, med, slow, total int64) {
	b10ms := latencyToLiveBucket(10 * time.Millisecond)
	b100ms := latencyToLiveBucket(100 * time.Millisecond)
	for i := 0; i < liveBuckets; i++ {
		c := p.LatBuckets[i].Load()
		total += c
		if i < b10ms {
			fast += c
		} else if i < b100ms {
			med += c
		} else {
			slow += c
		}
	}
	return fast, med, slow, total
}

func formatCompactFloat(v float64) string {
	if v >= 1_000_000 {
		return fmt.Sprintf("%.1fM", v/1_000_000)
	}
	if v >= 1000 {
		return fmt.Sprintf("%.1fk", v/1000)
	}
	if v >= 10 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func formatCompactMs(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.1fs", v/1000.0)
	}
	if v >= 10 {
		return fmt.Sprintf("%.0fms", v)
	}
	return fmt.Sprintf("%.1fms", v)
}
