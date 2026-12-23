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
		if err := BootstrapRuntime(root, noMirror); err != nil {
			fmt.Fprintf(os.Stderr, "bootstrap failed: %v\n", err)
			os.Exit(exitBootstrapError)
		}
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
	manifestPath := filepath.Join(root, "setup", "bootstrap_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("missing runtime files and no %s found for online download", manifestPath)
	}
	var mf BootstrapManifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return fmt.Errorf("parse %s: %w", manifestPath, err)
	}
	cacheDir := filepath.Join(root, "setup", "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}

	for _, art := range mf.Artifacts {
		urls := filterURLs(art.URLs, noMirror)
		if len(urls) == 0 {
			return fmt.Errorf("artifact %s has no usable download URLs", art.Name)
		}
		fastest := selectFastestURL(urls)
		archivePath := filepath.Join(cacheDir, art.Name)
		if err := downloadVerified(fastest, archivePath, art.SHA256); err != nil {
			return fmt.Errorf("download %s: %w", art.Name, err)
		}
		if err := installArtifact(root, archivePath, art); err != nil {
			return fmt.Errorf("install %s: %w", art.Name, err)
		}
	}

	type readyStamp struct {
		Version string `json:"version"`
		Build   string `json:"build"`
		ReadyAt string `json:"ready_at"`
	}
	stamp, err := json.MarshalIndent(readyStamp{
		Version: mf.Version,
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

func downloadVerified(rawURL, dstPath, wantSHA256 string) error {
	if wantSHA256 != "" && verifyFileSHA256(dstPath, wantSHA256) == nil {
		return nil
	}
	partPath := dstPath + ".part"
	resp, err := http.Get(rawURL) //nolint:gosec
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	out, err := os.Create(partPath)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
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
