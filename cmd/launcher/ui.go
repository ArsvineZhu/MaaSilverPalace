package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	stageCheck = "S1/6 CHECK"
	stageProbe = "S2/6 PROBE"
	stageGUI   = "S3/6 GUI"
	stageCore  = "S4/6 CORE"
	stageOCR   = "S5/6 OCR"
	stageReady = "S6/6 READY"
)

type stageError struct {
	stage string
	err   error
}

func (e *stageError) Error() string {
	return e.err.Error()
}

func (e *stageError) Unwrap() error {
	return e.err
}

type bootstrapUI struct {
	out         io.Writer
	vt          bool
	interactive bool
	logFile     *os.File
	logPath     string
	lastDraw    time.Time
	lastBucket  int
}

func newBootstrapUI(root string, out io.Writer, vt, interactive bool) *bootstrapUI {
	if out == nil {
		out = io.Discard
	}
	ui := &bootstrapUI{
		out:         out,
		vt:          vt,
		interactive: interactive,
		lastBucket:  -1,
	}
	setupDir := filepath.Join(root, "setup")
	if err := os.MkdirAll(setupDir, 0o755); err == nil {
		logPath := filepath.Join(setupDir, "bootstrap.log")
		if f, oErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); oErr == nil {
			ui.logFile = f
			ui.logPath = logPath
			ui.logf("bootstrap session started (root=%s)", root)
		}
	}
	return ui
}

func (u *bootstrapUI) close() {
	if u.logFile != nil {
		_ = u.logFile.Close()
		u.logFile = nil
	}
}

func (u *bootstrapUI) logf(format string, args ...any) {
	if u.logFile == nil {
		return
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	_, _ = fmt.Fprintf(u.logFile, "[%s] %s\n", ts, fmt.Sprintf(format, args...))
}

func (u *bootstrapUI) printBanner(version string) {
	banner := strings.Join([]string{
		"",
		`   __  __    _        _    ____  ____`,
		`  |  \/  |  / \      / \  / ___||  _ \`,
		`  | |\/| | / _ \    / _ \ \___ \| |_) |`,
		`  | |  | |/ ___ \  / ___ \ ___) |  __/`,
		`  |_|  |_/_/   \_\/_/   \_\____/|_|`,
		"",
		fmt.Sprintf("  MaaSilverPalace  %s", version),
		"  白银之城开源助手 - 首次运行准备",
		"  ==============================================================",
		"  首次打开需要补齐运行组件，完成后自动启动界面，以后打开无需等待。",
		"  请勿关闭此窗口；若速度过慢会自动切换备用线路。",
		"",
	}, "\n") + "\n"
	_, _ = io.WriteString(u.out, banner)
	u.logf("version=%s", version)
}

func (u *bootstrapUI) stageLine(tag, title, status string) {
	pad := max(2, 34-displayWidth(title))
	dots := strings.Repeat(".", pad)
	label := fmt.Sprintf("%-12s", "["+tag+"]")
	if u.vt {
		_, _ = fmt.Fprintf(u.out, "\r\x1b[2K  %s %s %s %s\n", label, title, dots, status)
	} else {
		_, _ = fmt.Fprintf(u.out, "  %s %s %s %s\n", label, title, dots, status)
	}
	u.logf("[%s] %s -> %s", tag, title, status)
}

func (u *bootstrapUI) resetProgress() {
	u.lastDraw = time.Time{}
	u.lastBucket = -1
}

func (u *bootstrapUI) stageProgress(tag, title string, done, total int64, bps float64) {
	now := time.Now()
	finished := total > 0 && done >= total
	label := fmt.Sprintf("%-12s", "["+tag+"]")
	if u.vt {
		if !finished && !u.lastDraw.IsZero() && now.Sub(u.lastDraw) < 120*time.Millisecond {
			return
		}
		u.lastDraw = now
		bar := renderProgressBar(done, total, bps)
		if finished {
			_, _ = fmt.Fprintf(u.out, "\r\x1b[2K  %s %s\n               %s\n", label, title, bar)
		} else {
			_, _ = fmt.Fprintf(u.out, "\r\x1b[2K  %s %s  %s", label, title, bar)
		}
		return
	}
	if total <= 0 {
		return
	}
	pct := int((done * 100) / total)
	bucket := pct / 25
	if finished {
		bucket = 4
	}
	if bucket <= u.lastBucket {
		return
	}
	u.lastBucket = bucket
	_, _ = fmt.Fprintf(u.out, "  %s %s  %s\n", label, title, renderProgressBar(done, total, bps))
}

func (u *bootstrapUI) note(msg string) {
	if u.vt {
		_, _ = fmt.Fprintf(u.out, "\r\x1b[2K      提示：%s\n", msg)
	} else {
		_, _ = fmt.Fprintf(u.out, "      提示：%s\n", msg)
	}
	u.logf("note: %s", msg)
}

func (u *bootstrapUI) printComplete() {
	_, _ = io.WriteString(u.out, "\n  全部准备就绪，正在启动 MaaSilverPalace 界面...\n")
	u.logf("bootstrap complete")
}

func (u *bootstrapUI) printFailure(stageTag string, err error) {
	reason := humanizeError(err)
	_, _ = fmt.Fprintf(u.out, "\n  [!] 准备未完成，停在阶段 [%s]\n", stageTag)
	_, _ = fmt.Fprintf(u.out, "      原因：%s\n", reason)
	_, _ = io.WriteString(u.out, "      处理：可直接重新打开重试；若仍失败，请把本窗口截图连同\n")
	_, _ = io.WriteString(u.out, "            setup\\bootstrap.log 发至 QQ 群 1125166753 或 GitHub Issues。\n")
	u.logf("FAILED stage=%s err=%v", stageTag, err)
}

func (u *bootstrapUI) waitBeforeClose(noLaunch bool) {
	if noLaunch || !u.interactive {
		return
	}
	_, _ = io.WriteString(u.out, "\n  按回车键关闭窗口...")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

func renderProgressBar(done, total int64, bps float64) string {
	speedMB := bps / (1024 * 1024)
	doneMB := float64(done) / (1024 * 1024)
	if total <= 0 {
		return fmt.Sprintf("%.1f MB  %.1f MB/s", doneMB, speedMB)
	}
	pct := min(100, max(0, int((done*100)/total)))
	const width = 20
	filled := (pct * width) / 100
	bar := strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
	totalMB := float64(total) / (1024 * 1024)
	return fmt.Sprintf("[%s] %3d%%  %.1f/%.1f MB  %.1f MB/s", bar, pct, doneMB, totalMB, speedMB)
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r > 127 {
			w += 2
		} else {
			w++
		}
	}
	return w
}

func hasNonASCIIOrSpace(path string) bool {
	for _, r := range path {
		if r > 127 || r == ' ' {
			return true
		}
	}
	return false
}

func sourceLabel(rawURL string, idx int) string {
	lower := strings.ToLower(rawURL)
	switch {
	case strings.Contains(lower, "gh-proxy") || strings.Contains(lower, "ghfast"):
		return fmt.Sprintf("国内加速源 #%d", idx)
	case strings.Contains(lower, "jsdelivr"):
		return "CDN 加速源"
	case strings.Contains(lower, "github.com") || strings.Contains(lower, "githubusercontent"):
		return "GitHub 官方源"
	default:
		return fmt.Sprintf("下载线路 #%d", idx)
	}
}

func humanizeError(err error) string {
	if err == nil {
		return "未知错误"
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
		return "下载连接超时，请检查网络或代理设置"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "no such host") || strings.Contains(lower, "dial tcp"):
		return "无法连接到下载服务器，请检查网络是否畅通"
	case strings.Contains(lower, "sha-256") || strings.Contains(lower, "checksum"):
		return "下载文件校验未通过（可能传输中断），请重试"
	case strings.Contains(lower, "permission") || strings.Contains(lower, "access is denied"):
		return "当前目录没有写入权限，请移动到非系统盘英文目录"
	case strings.Contains(lower, "http 404"):
		return "下载资源暂不可用（HTTP 404），请稍后重试或检查是否需要更新版本"
	case strings.Contains(lower, "http 5"):
		return "下载线路暂时繁忙（服务器错误），请稍后重试"
	case strings.Contains(lower, "bootstrap_manifest.json"):
		return "缺少首次启动下载清单 setup/bootstrap_manifest.json，请重新解压安装包"
	default:
		return msg
	}
}
