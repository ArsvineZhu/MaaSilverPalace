package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

const (
	exitReady          = 0
	exitBootstrapError = 1
	exitMissingRuntime = 3
	stallTimeout       = 12 * time.Second
)

type BuildInfo struct {
	Version string `json:"version"`
	Channel string `json:"channel"`
	MXUTag  string `json:"mxu_tag"`
	MaaTag  string `json:"maafw_tag"`
}

type ArtifactSpec struct {
	Name   string   `json:"name"`
	SHA256 string   `json:"sha256,omitempty"`
	URLs   []string `json:"urls"`
	Dest   string   `json:"dest"` // "root" | "maafw" | "ocr"
}

type BootstrapManifest struct {
	Version   string         `json:"version"`
	Artifacts []ArtifactSpec `json:"artifacts"`
}

func main() {
	var appDir string
	var checkOnly, repair, noMirror, noLaunch bool
	flag.StringVar(&appDir, "app-dir", "", "application root directory (defaults to executable directory)")
	flag.BoolVar(&checkOnly, "check", false, "check runtime readiness (exit 0 ready, 3 missing)")
	flag.BoolVar(&repair, "repair", false, "force re-verification and repair of runtime files")
	flag.BoolVar(&noMirror, "no-mirror", false, "skip mirror endpoints and use upstream GitHub URLs directly")
	flag.BoolVar(&noLaunch, "no-launch", false, "prepare runtime without launching MXU GUI")
	flag.Parse()

	vt := initConsole()
	interactive := isInteractiveStdin()
	root := resolveAppRoot(appDir)
	ready, missing := CheckRuntimeReady(root)
	if checkOnly {
		if ready {
			fmt.Println("runtime ready")
			os.Exit(exitReady)
		}
		fmt.Fprintf(os.Stderr, "runtime incomplete: %s\n", strings.Join(missing, ", "))
		os.Exit(exitMissingRuntime)
	}

	if !ready || repair {
		ui := newBootstrapUI(root, os.Stdout, vt, interactive)
		err := bootstrapRuntimeWithUI(root, noMirror, ui)
		if err != nil {
			failedStage := stageCheck
			var se *stageError
			if errors.As(err, &se) {
				failedStage = se.stage
			}
			ui.printFailure(failedStage, err)
			ui.close()
			ui.waitBeforeClose(noLaunch)
			os.Exit(exitBootstrapError)
		}
		ui.close()
	}

	if noLaunch {
		os.Exit(exitReady)
	}
	if err := launchMXU(root, flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "launch MXU failed: %v\n", err)
		os.Exit(exitBootstrapError)
	}
}

func resolveAppRoot(explicit string) string {
	if explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
		return explicit
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if isFile(filepath.Join(dir, "app", "interface.json")) {
			return filepath.Join(dir, "app")
		}
		return dir
	}
	cwd, _ := os.Getwd()
	return cwd
}

// CheckRuntimeReady verifies the pure-Go + MaaFramework + MXU + PaddleOCR layout (zero Python dependency).
func CheckRuntimeReady(root string) (bool, []string) {
	var missing []string
	if !isFile(filepath.Join(root, "interface.json")) && !isFile(filepath.Join(root, "assets", "interface.json")) {
		missing = append(missing, "interface.json")
	}
	if findAgentBinary(root) == "" {
		missing = append(missing, "agent/maasp")
	}
	if findMaaFWLibrary(root) == "" {
		missing = append(missing, "maafw/MaaFramework")
	}
	ocrDir := filepath.Join(root, "resource", "base", "model", "ocr")
	if !isDir(ocrDir) {
		ocrDir = filepath.Join(root, "assets", "resource", "base", "model", "ocr")
	}
	if !hasMinSize(filepath.Join(ocrDir, "det.onnx"), 512*1024) {
		missing = append(missing, "model/ocr/det.onnx")
	}
	if !hasMinSize(filepath.Join(ocrDir, "rec.onnx"), 512*1024) {
		missing = append(missing, "model/ocr/rec.onnx")
	}
	if findMXUBinary(root) == "" {
		missing = append(missing, "MXU")
	}
	return len(missing) == 0, missing
}

func BootstrapRuntime(root string, noMirror bool) error {
	ui := newBootstrapUI(root, io.Discard, false, false)
	defer ui.close()
	return bootstrapRuntimeWithUI(root, noMirror, ui)
}

func bootstrapRuntimeWithUI(root string, noMirror bool, ui *bootstrapUI) error {
	version := contract.Build
	manifestPath := filepath.Join(root, "setup", "bootstrap_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		ui.printBanner(version)
		ui.stageLine(stageCheck, "检查安装路径与写入权限", "失败")
		return &stageError{stage: stageCheck, err: fmt.Errorf("missing %s", manifestPath)}
	}
	var mf BootstrapManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		ui.printBanner(version)
		ui.stageLine(stageCheck, "检查安装路径与写入权限", "失败")
		return &stageError{stage: stageCheck, err: fmt.Errorf("parse %s: %w", manifestPath, err)}
	}
	if mf.Version != "" {
		version = mf.Version
	}

	ui.printBanner(version)
	if err := checkInstallWritable(root); err != nil {
		ui.stageLine(stageCheck, "检查安装路径与写入权限", "失败")
		return &stageError{stage: stageCheck, err: err}
	}
	ui.stageLine(stageCheck, "检查安装路径与写入权限", "完成")
	if hasNonASCIIOrSpace(root) {
		ui.note(`检测到安装路径含中文或空格，建议移到纯英文目录（如 D:\MaaSilverPalace）`)
	}

	cacheDir := filepath.Join(root, "setup", "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return &stageError{stage: stageCheck, err: err}
	}

	var guiArts, coreArts, ocrArts []ArtifactSpec
	for _, art := range mf.Artifacts {
		switch art.Dest {
		case "maafw":
			coreArts = append(coreArts, art)
		case "ocr":
			ocrArts = append(ocrArts, art)
		default:
			guiArts = append(guiArts, art)
		}
	}

	selected := probeArtifactSources(mf.Artifacts, noMirror, ui)

	if err := processArtifactGroup(root, cacheDir, guiArts, selected, noMirror, ui, stageGUI, "下载并安装界面程序"); err != nil {
		return &stageError{stage: stageGUI, err: err}
	}
	if err := processArtifactGroup(root, cacheDir, coreArts, selected, noMirror, ui, stageCore, "下载并安装画面识别引擎"); err != nil {
		return &stageError{stage: stageCore, err: err}
	}
	if err := processArtifactGroup(root, cacheDir, ocrArts, selected, noMirror, ui, stageOCR, "下载并安装文字识别模型"); err != nil {
		return &stageError{stage: stageOCR, err: err}
	}

	if ready, missing := CheckRuntimeReady(root); !ready {
		ui.stageLine(stageReady, "核对文件完整性并启动软件", "失败")
		return &stageError{stage: stageReady, err: fmt.Errorf("incomplete runtime after install: %s", strings.Join(missing, ", "))}
	}
	if err := writeReadyStamp(root, mf.Version); err != nil {
		ui.stageLine(stageReady, "核对文件完整性并启动软件", "失败")
		return &stageError{stage: stageReady, err: err}
	}
	ui.stageLine(stageReady, "核对文件完整性并启动软件", "完成")
	ui.printComplete()
	return nil
}

func checkInstallWritable(root string) error {
	probe := filepath.Join(root, "setup", ".write_probe")
	if err := os.MkdirAll(filepath.Dir(probe), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return err
	}
	return os.Remove(probe)
}

func probeArtifactSources(artifacts []ArtifactSpec, noMirror bool, ui *bootstrapUI) map[string]string {
	selected := make(map[string]string, len(artifacts))
	firstLabel := "默认线路"
	for i, art := range artifacts {
		urls := filterURLs(art.URLs, noMirror)
		if len(urls) == 0 {
			continue
		}
		fastest := selectFastestURL(urls)
		selected[art.Name] = fastest
		ui.logf("[%s] artifact=%s selected=%s", stageProbe, art.Name, fastest)
		if i == 0 {
			firstLabel = sourceLabel(fastest, 1)
		}
	}
	ui.stageLine(stageProbe, "挑选最快的下载线路", firstLabel)
	return selected
}

func processArtifactGroup(
	root, cacheDir string,
	arts []ArtifactSpec,
	selected map[string]string,
	noMirror bool,
	ui *bootstrapUI,
	stageTag, title string,
) error {
	if len(arts) == 0 {
		ui.stageLine(stageTag, title, "跳过")
		return nil
	}
	for idx, art := range arts {
		urls := filterURLs(art.URLs, noMirror)
		if len(urls) == 0 {
			return fmt.Errorf("artifact %s has no usable download URLs", art.Name)
		}
		label := title
		if len(arts) > 1 {
			label = fmt.Sprintf("%s (%d/%d)", title, idx+1, len(arts))
		}
		archivePath := filepath.Join(cacheDir, art.Name)
		if err := downloadWithFallback(urls, selected[art.Name], archivePath, art.SHA256, ui, stageTag, label); err != nil {
			return fmt.Errorf("download %s: %w", art.Name, err)
		}
		if err := installArtifact(root, archivePath, art); err != nil {
			return fmt.Errorf("install %s: %w", art.Name, err)
		}
	}
	ui.stageLine(stageTag, title, "完成")
	return nil
}

func writeReadyStamp(root, version string) error {
	type readyStamp struct {
		Version string `json:"version"`
		Build   string `json:"build"`
		ReadyAt string `json:"ready_at"`
	}
	stamp, err := json.MarshalIndent(readyStamp{
		Version: version,
		Build:   contract.Build,
		ReadyAt: time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "setup", ".runtime_ready"), stamp, 0o644)
}

func filterURLs(urls []string, noMirror bool) []string {
	if !noMirror {
		return urls
	}
	var direct []string
	for _, u := range urls {
		if strings.HasPrefix(u, "https://github.com/") || strings.HasPrefix(u, "https://objects.githubusercontent.com/") || strings.HasPrefix(u, "https://raw.githubusercontent.com/") {
			direct = append(direct, u)
		}
	}
	if len(direct) > 0 {
		return direct
	}
	return urls
}

func orderCandidates(urls []string, fastest string) []string {
	if fastest == "" {
		return urls
	}
	out := make([]string, 0, len(urls))
	out = append(out, fastest)
	for _, u := range urls {
		if u != fastest {
			out = append(out, u)
		}
	}
	return out
}

// selectFastestURL races mirror endpoints concurrently with a short HEAD probe.
func selectFastestURL(urls []string) string {
	if len(urls) <= 1 {
		return urls[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	winner := make(chan string, len(urls))
	client := &http.Client{Timeout: 4 * time.Second}
	for _, u := range urls {
		go func(candidate string) {
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, candidate, nil)
			if err != nil {
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				winner <- candidate
			}
		}(u)
	}
	select {
	case fast := <-winner:
		return fast
	case <-ctx.Done():
		return urls[0]
	}
}

func downloadWithFallback(urls []string, fastest, dstPath, wantSHA256 string, ui *bootstrapUI, stageTag, label string) error {
	if wantSHA256 != "" && verifyFileSHA256(dstPath, wantSHA256) == nil {
		ui.logf("[%s] cache hit: %s", stageTag, filepath.Base(dstPath))
		return nil
	}
	ordered := orderCandidates(urls, fastest)
	maxRounds := 2
	if len(ordered) == 1 {
		maxRounds = 3
	}
	var lastErr error
	attemptNum := 0
	for round := range maxRounds {
		if round > 0 {
			time.Sleep(time.Duration(round) * 1500 * time.Millisecond)
		}
		for idx, rawURL := range ordered {
			attemptNum++
			if attemptNum > 1 {
				if idx > 0 {
					ui.note(fmt.Sprintf("当前线路较慢或中断，正在自动切换%s...", sourceLabel(rawURL, idx+1)))
				} else {
					ui.note(fmt.Sprintf("源站短暂异常，正在进行第 %d 次重试...", round+1))
				}
			}
			ui.resetProgress()
			started := time.Now()
			err := downloadSingleAttempt(rawURL, dstPath, wantSHA256, ui, stageTag, label)
			if err == nil {
				ui.logf("[%s] downloaded %s via %s in %s", stageTag, filepath.Base(dstPath), rawURL, time.Since(started).Round(time.Millisecond))
				return nil
			}
			lastErr = err
			ui.logf("[%s] attempt %d failed url=%s err=%v", stageTag, attemptNum, rawURL, err)
		}
	}
	return lastErr
}

func downloadSingleAttempt(rawURL, dstPath, wantSHA256 string, ui *bootstrapUI, stageTag, label string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stallTimer := time.AfterFunc(stallTimeout, cancel)
	defer stallTimer.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}

	partPath := dstPath + ".part"
	out, err := os.Create(partPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	buf := make([]byte, 64*1024)
	var done int64
	total := resp.ContentLength
	started := time.Now()

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			stallTimer.Reset(stallTimeout)
			chunk := buf[:n]
			if _, wErr := out.Write(chunk); wErr != nil {
				_ = out.Close()
				_ = os.Remove(partPath)
				return wErr
			}
			_, _ = h.Write(chunk)
			done += int64(n)
			elapsed := max(time.Since(started).Seconds(), 0.001)
			ui.stageProgress(stageTag, label, done, total, float64(done)/elapsed)
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			_ = out.Close()
			_ = os.Remove(partPath)
			return rErr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if wantSHA256 != "" && !strings.EqualFold(got, wantSHA256) {
		_ = os.Remove(partPath)
		return fmt.Errorf("SHA-256 mismatch: got %s, want %s", got, wantSHA256)
	}
	return os.Rename(partPath, dstPath)
}

func verifyFileSHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		return errors.New("checksum mismatch")
	}
	return nil
}

func installArtifact(root, archivePath string, art ArtifactSpec) error {
	switch art.Dest {
	case "ocr":
		ocrDir := filepath.Join(root, "resource", "base", "model", "ocr")
		if err := os.MkdirAll(ocrDir, 0o755); err != nil {
			return err
		}
		if strings.HasSuffix(strings.ToLower(art.Name), ".zip") {
			return extractZip(archivePath, ocrDir, "", false)
		}
		return copyFile(archivePath, filepath.Join(ocrDir, filepath.Base(art.Name)))
	case "maafw":
		dst := filepath.Join(root, "maafw")
		return extractZip(archivePath, dst, "bin/", false)
	default:
		return extractZip(archivePath, root, "", true)
	}
}

func extractZip(zipPath, destDir, stripPrefix string, skipRootMeta bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if strings.Contains(name, "MaaNode") || strings.HasSuffix(strings.ToLower(name), ".pdb") {
			continue
		}
		if stripPrefix != "" {
			after, ok := strings.CutPrefix(name, stripPrefix)
			if !ok && !strings.HasPrefix(name, "share/MaaAgentBinary") {
				continue
			}
			if ok {
				name = after
			} else {
				name = strings.TrimPrefix(name, "share/")
			}
		}
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if skipRootMeta && (name == "LICENSE" || name == "README.md") {
			continue
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(name))
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) && target != cleanDest {
			return fmt.Errorf("unsafe zip entry %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, cErr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if cErr != nil {
			return cErr
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, cErr := io.Copy(out, in)
	closeErr := out.Close()
	if cErr != nil {
		return cErr
	}
	return closeErr
}

func launchMXU(root string, extraArgs []string) error {
	mxu := findMXUBinary(root)
	if mxu == "" {
		return errors.New("MXU GUI executable not found")
	}
	cmd := exec.Command(mxu, extraArgs...)
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func findAgentBinary(root string) string {
	candidates := []string{
		filepath.Join(root, "agent", "maasp.exe"),
		filepath.Join(root, "agent", "maasp"),
	}
	for _, c := range candidates {
		if isFile(c) {
			return c
		}
	}
	return ""
}

func findMaaFWLibrary(root string) string {
	candidates := []string{
		filepath.Join(root, "maafw", "MaaFramework.dll"),
		filepath.Join(root, "maafw", "libMaaFramework.so"),
		filepath.Join(root, "maafw", "libMaaFramework.dylib"),
	}
	for _, c := range candidates {
		if isFile(c) {
			return c
		}
	}
	return ""
}

func findMXUBinary(root string) string {
	return findMXUBinaryForOS(root, runtime.GOOS)
}

func findMXUBinaryForOS(root, goos string) string {
	exeSelf, _ := os.Executable()
	var names []string
	switch goos {
	case "windows":
		names = []string{"MXU.exe", "mxu.exe", "MaaSilverPalaceGUI.exe"}
	case "darwin":
		names = []string{
			filepath.Join("mxu.app", "Contents", "MacOS", "mxu"),
			filepath.Join("MXU.app", "Contents", "MacOS", "MXU"),
			"mxu",
			"MXU",
			"MaaSilverPalaceGUI",
		}
	default:
		names = []string{"mxu", "MXU", "MaaSilverPalaceGUI"}
	}
	for _, n := range names {
		cand := filepath.Join(root, n)
		if isFile(cand) && !samePath(cand, exeSelf) {
			return cand
		}
	}
	return ""
}

func samePath(a, b string) bool {
	aa, e1 := filepath.Abs(a)
	ab, e2 := filepath.Abs(b)
	return e1 == nil && e2 == nil && strings.EqualFold(aa, ab)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func hasMinSize(p string, minBytes int64) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() >= minBytes
}
