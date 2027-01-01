package setup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type UI struct {
	out        io.Writer
	lastDraw   time.Time
	lastBucket int
}

func NewUI(out io.Writer) *UI {
	_ = initConsole()
	if out == nil {
		out = io.Discard
	}
	return &UI{out: out, lastBucket: -1}
}

func (u *UI) Note(msg string) { _, _ = fmt.Fprintln(u.out, msg) }

func WaitBeforeClose() {
	if isInteractiveStdin() {
		_, _ = fmt.Fprint(os.Stderr, "按回车键关闭窗口...")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
}
func (u *UI) ResetProgress() { u.lastDraw = time.Time{}; u.lastBucket = -1 }
func (u *UI) StageProgress(_ string, label string, done, total int64, bps float64) {
	bucket := 0
	if total > 0 {
		bucket = int(done * 4 / total)
	}
	if bucket == u.lastBucket && time.Since(u.lastDraw) < 2*time.Second {
		return
	}
	u.lastDraw, u.lastBucket = time.Now(), bucket
	if total > 0 {
		_, _ = fmt.Fprintf(u.out, "%s %.0f%%  %.1f/%.1f MB  %.1f MB/s\n", label, 100*float64(done)/float64(total), float64(done)/(1<<20), float64(total)/(1<<20), bps/(1<<20))
	} else {
		_, _ = fmt.Fprintf(u.out, "%s %.1f MB  %.1f MB/s\n", label, float64(done)/(1<<20), bps/(1<<20))
	}
}

func SourceLabel(raw string, idx int) string {
	if strings.Contains(raw, "gh-proxy") || strings.Contains(raw, "ghfast") {
		return fmt.Sprintf("加速源 #%d", idx)
	}
	if strings.HasPrefix(raw, "https://github.com/") {
		return "GitHub"
	}
	return fmt.Sprintf("下载线路 #%d", idx)
}
