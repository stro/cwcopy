package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// progress renders a file bar and a total bar at the bottom of the console,
// with log lines scrolling above them. When the output is not an ANSI-capable
// console it falls back to plain log lines.
type progress struct {
	out   *os.File
	ansi  bool
	width int

	total, done  int64 // bytes to copy overall / copied so far
	fileCount    int
	fileIdx      int
	fileName     string
	fileSize     int64
	fileDone     int64
	start        time.Time
	lastDraw     time.Time
	drawn        int // lines currently on screen
	lastPlainPct int
}

func newProgress(out *os.File, total int64, fileCount int) *progress {
	_, ansi := setupConsole(out)
	p := &progress{out: out, ansi: ansi, total: total, fileCount: fileCount, start: time.Now()}
	if ansi {
		p.width = termWidth(out)
	}
	return p
}

// Logf prints a line above the progress bars.
func (p *progress) Logf(format string, args ...any) {
	p.clear()
	fmt.Fprintf(p.out, format+"\n", args...)
	p.draw()
}

func (p *progress) StartFile(idx int, name string, size int64) {
	p.fileIdx, p.fileName, p.fileSize, p.fileDone = idx, name, size, 0
	if !p.ansi {
		fmt.Fprintf(p.out, "[%d/%d] %s (%s)\n", idx, p.fileCount, name, humanBytes(size))
		return
	}
	p.redraw()
}

func (p *progress) Add(n int64) {
	p.fileDone += n
	p.done += n
	if time.Since(p.lastDraw) >= 100*time.Millisecond {
		p.redraw()
	}
}

// Rewind undoes the bytes counted for the current file (after a failure).
func (p *progress) Rewind() {
	p.done -= p.fileDone
	p.fileDone = 0
}

// Finish removes the bars.
func (p *progress) Finish() {
	p.clear()
	p.fileName = ""
}

func (p *progress) redraw() {
	if !p.ansi {
		return
	}
	p.clear()
	p.draw()
}

// clear erases the bars, leaving the cursor at the start of the first bar line.
func (p *progress) clear() {
	if !p.ansi || p.drawn == 0 {
		return
	}
	s := "\r"
	if p.drawn > 1 {
		s += fmt.Sprintf("\x1b[%dA", p.drawn-1)
	}
	fmt.Fprint(p.out, s+"\x1b[J")
	p.drawn = 0
}

func (p *progress) draw() {
	if !p.ansi || p.fileName == "" {
		return
	}
	p.lastDraw = time.Now()
	w := p.width - 1 // avoid auto-wrap on the last column

	elapsed := time.Since(p.start).Seconds()
	speed := ""
	eta := ""
	if elapsed > 0.5 && p.done > 0 {
		bps := float64(p.done) / elapsed
		speed = "  " + humanBytes(int64(bps)) + "/s"
		eta = "  ETA " + fmtDuration(time.Duration(float64(p.total-p.done)/bps*float64(time.Second)))
	}
	fileSuffix := fmt.Sprintf(" %3d%%  %s / %s", pct(p.fileDone, p.fileSize), humanBytes(p.fileDone), humanBytes(p.fileSize))
	totalSuffix := fmt.Sprintf(" %3d%%  %s / %s%s%s", pct(p.done, p.total), humanBytes(p.done), humanBytes(p.total), speed, eta)

	const label = 7 // "  file " / "  total"
	// Reserve room for the longest suffix (" 100%  999.9 MB / 999.9 MB
	// 999.9 MB/s  ETA 99:59:59") so the bars keep a steady width.
	const suffixW = 54
	barW := min(w-label-2-suffixW, 40)

	lines := []string{
		truncate(fmt.Sprintf("  [%d/%d] %s", p.fileIdx, p.fileCount, p.fileName), w),
	}
	if barW >= 10 {
		lines = append(lines,
			truncate("  file  "+bar(p.fileDone, p.fileSize, barW)+fileSuffix, w),
			truncate("  total "+bar(p.done, p.total, barW)+totalSuffix, w))
	} else {
		lines = append(lines, truncate("  file"+fileSuffix, w), truncate("  total"+totalSuffix, w))
	}
	fmt.Fprint(p.out, strings.Join(lines, "\n"))
	p.drawn = len(lines)
}

func pct(a, b int64) int {
	if b <= 0 {
		return 100
	}
	return int(a * 100 / b)
}

func bar(a, b int64, w int) string {
	f := w
	if b > 0 {
		f = int(a * int64(w) / b)
	}
	f = min(max(f, 0), w)
	return "[" + strings.Repeat("█", f) + strings.Repeat("░", w-f) + "]"
}

func truncate(s string, w int) string {
	if utf8.RuneCountInString(s) <= w {
		return s
	}
	r := []rune(s)
	if w < 2 {
		return string(r[:max(w, 0)])
	}
	return string(r[:w-1]) + "…"
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func fmtDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
