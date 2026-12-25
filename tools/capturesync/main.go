// Command capturesync 对 docs/captures/ 下的实机回放截图执行增量脱敏（UID/名片/好友列表打码），
// 打包为 maasp-replay-captures-sanitized-v1.zip 并可选增量更新 GitHub Release fixtures-captures-v1。
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type manifestEntry struct {
	RelPath      string   `json:"rel_path"`
	RawSHA256    string   `json:"raw_sha256"`
	CleanSHA256  string   `json:"clean_sha256"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	AppliedMasks []string `json:"applied_masks"`
}

type sanitizedManifest struct {
	UpdatedAt string                   `json:"updated_at"`
	Count     int                      `json:"count"`
	Entries   map[string]manifestEntry `json:"entries"`
}

type rect720 struct {
	Name       string
	X, Y, W, H int
}

var (
	maskUIDBar     = rect720{Name: "uid_ping_bar", X: 0, Y: 686, W: 224, H: 34}
	maskEscProfile = rect720{Name: "esc_profile_card", X: 260, Y: 96, W: 275, H: 102}
	maskFriends    = rect720{Name: "friends_list", X: 25, Y: 118, W: 1230, H: 524}
)

func main() {
	srcDir := flag.String("src", "docs/captures", "原始截图目录")
	cacheDir := flag.String("cache", "dist/captures_sanitized", "增量脱敏本地缓存目录")
	outZip := flag.String("out", "dist/release/maasp-replay-captures-sanitized-v1.zip", "输出脱敏归档路径")
	tag := flag.String("tag", "fixtures-captures-v1", "GitHub Release 截图存档标签")
	upload := flag.Bool("upload", false, "打包后增量覆盖上传至 GitHub Release")
	dryRun := flag.Bool("dry-run", false, "仅扫描新增/变更/移除数量，不写入磁盘或上传")
	flag.Parse()

	if err := run(*srcDir, *cacheDir, *outZip, *tag, *upload, *dryRun); err != nil {
		fmt.Fprintf(os.Stderr, "capturesync: %v\n", err)
		os.Exit(1)
	}
}

func run(srcDir, cacheDir, outZip, tag string, upload, dryRun bool) error {
	rawFiles, err := collectPNGs(srcDir)
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(cacheDir, "SANITIZED_MANIFEST.json")
	prev := loadManifest(manifestPath)

	var toProcess []string
	var reused int
	rawHashes := make(map[string]string, len(rawFiles))
	for _, rel := range rawFiles {
		h, err := sha256File(filepath.Join(srcDir, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("hash %s: %w", rel, err)
		}
		rawHashes[rel] = h
		old, ok := prev.Entries[rel]
		cachedFile := filepath.Join(cacheDir, "docs", "captures", filepath.FromSlash(rel))
		if ok && old.RawSHA256 == h && fileExists(cachedFile) {
			reused++
		} else {
			toProcess = append(toProcess, rel)
		}
	}

	var removed []string
	for rel := range prev.Entries {
		if _, exists := rawHashes[rel]; !exists {
			removed = append(removed, rel)
		}
	}
	slices.Sort(removed)
	fmt.Printf("capturesync: total=%d pngs, cached=%d, changed_or_new=%d, removed=%d\n",
		len(rawFiles), reused, len(toProcess), len(removed))
	if dryRun {
		return nil
	}

	// 删除已从源目录移除的旧缓存截图
	for _, rel := range removed {
		_ = os.Remove(filepath.Join(cacheDir, "docs", "captures", filepath.FromSlash(rel)))
		delete(prev.Entries, rel)
	}

	if err := sanitizeBatch(srcDir, cacheDir, toProcess, rawHashes, prev.Entries); err != nil {
		return err
	}

	prev.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	prev.Count = len(prev.Entries)
	if err := saveManifest(manifestPath, prev); err != nil {
		return err
	}

	if err := buildArchive(cacheDir, manifestPath, outZip, rawFiles); err != nil {
		return err
	}
	zipHash, err := sha256File(outZip)
	if err != nil {
		return err
	}
	fi, err := os.Stat(outZip)
	if err != nil {
		return err
	}
	fmt.Printf("capturesync: wrote %s (%.2f MB, sha256=%s)\n", outZip, float64(fi.Size())/(1024*1024), zipHash)

	if upload {
		return uploadRelease(tag, outZip, zipHash, fi.Size(), len(rawFiles))
	}
	return nil
}

func collectPNGs(srcDir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".png") {
			rel, rErr := filepath.Rel(srcDir, path)
			if rErr != nil {
				return rErr
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", srcDir, err)
	}
	slices.Sort(out)
	return out, nil
}

func masksForPath(rel string) []rect720 {
	lower := strings.ToLower(rel)
	masks := []rect720{maskUIDBar}
	if strings.Contains(lower, "esc_menu") {
		masks = append(masks, maskEscProfile)
	}
	if strings.Contains(lower, "detective_league") || strings.Contains(lower, "friends") {
		masks = append(masks, maskFriends)
	}
	return masks
}

func sanitizeBatch(srcDir, cacheDir string, rels []string, rawHashes map[string]string, entries map[string]manifestEntry) error {
	if len(rels) == 0 {
		return nil
	}
	workers := min(max(runtime.NumCPU(), 2), 8)
	jobs := make(chan string, len(rels))
	for _, r := range rels {
		jobs <- r
	}
	close(jobs)

	var (
		mu       sync.Mutex
		firstErr error
		done     atomic.Int64
		wg       sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				entry, err := sanitizeOne(srcDir, cacheDir, rel, rawHashes[rel])
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = fmt.Errorf("sanitize %s: %w", rel, err)
				} else if err == nil {
					entries[rel] = entry
				}
				mu.Unlock()
				if n := done.Add(1); n%100 == 0 || int(n) == len(rels) {
					fmt.Printf("capturesync: sanitized %d/%d\n", n, len(rels))
				}
			}
		}()
	}
	wg.Wait()
	return firstErr
}

func sanitizeOne(srcDir, cacheDir, rel, rawHash string) (manifestEntry, error) {
	srcPath := filepath.Join(srcDir, filepath.FromSlash(rel))
	f, err := os.Open(srcPath)
	if err != nil {
		return manifestEntry{}, err
	}
	img, err := png.Decode(f)
	_ = f.Close()
	if err != nil {
		return manifestEntry{}, err
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)

	masks := masksForPath(rel)
	maskNames := make([]string, 0, len(masks))
	black := image.NewUniform(color.RGBA{R: 12, G: 12, B: 14, A: 255})
	for _, m := range masks {
		x0 := m.X * w / 1280
		y0 := m.Y * h / 720
		x1 := (m.X + m.W) * w / 1280
		y1 := (m.Y + m.H) * h / 720
		draw.Draw(rgba, image.Rect(x0, y0, x1, y1), black, image.Point{}, draw.Src)
		maskNames = append(maskNames, m.Name)
	}

	dstPath := filepath.Join(cacheDir, "docs", "captures", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return manifestEntry{}, err
	}
	out, err := os.Create(dstPath)
	if err != nil {
		return manifestEntry{}, err
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(out, rgba); err != nil {
		_ = out.Close()
		return manifestEntry{}, err
	}
	if err := out.Close(); err != nil {
		return manifestEntry{}, err
	}

	cleanHash, err := sha256File(dstPath)
	if err != nil {
		return manifestEntry{}, err
	}
	return manifestEntry{
		RelPath:      rel,
		RawSHA256:    rawHash,
		CleanSHA256:  cleanHash,
		Width:        w,
		Height:       h,
		AppliedMasks: maskNames,
	}, nil
}

func buildArchive(cacheDir, manifestPath, outZip string, rels []string) error {
	if err := os.MkdirAll(filepath.Dir(outZip), 0o755); err != nil {
		return err
	}
	zf, err := os.Create(outZip)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(zf)
	if err := addZipFile(zw, manifestPath, "SANITIZED_MANIFEST.json"); err != nil {
		_ = zw.Close()
		_ = zf.Close()
		return err
	}
	for _, rel := range rels {
		arcName := "docs/captures/" + rel
		srcPath := filepath.Join(cacheDir, "docs", "captures", filepath.FromSlash(rel))
		if err := addZipFile(zw, srcPath, arcName); err != nil {
			_ = zw.Close()
			_ = zf.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		_ = zf.Close()
		return err
	}
	return zf.Close()
}

func addZipFile(zw *zip.Writer, srcPath, arcName string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w, err := zw.Create(arcName)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

func uploadRelease(tag, outZip, zipHash string, sizeBytes int64, pngCount int) error {
	cmd := exec.Command("gh", "release", "upload", tag, outZip, "--clobber")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh release upload: %w", err)
	}
	body := fmt.Sprintf(`> **数据归档说明**：本条目仅存放脱敏实机回放截图，并非软件版本发布。

## 实机脱敏截图存档（`+"`docs/captures/`"+`）

- 包含 **%d** 张脱敏 PNG 截图与 `+"`SANITIZED_MANIFEST.json`"+` 清单（增量同步更新时间：%s）
- 全量脱敏规则：左下角 UID 与延迟栏 `+"`[0, 686, 224, 34]`"+`、ESC 菜单名片区 `+"`[260, 96, 275, 102]`"+`、好友列表区 `+"`[25, 118, 1230, 524]`"+`（按实际分辨率等比缩放）
- 归档体积：%.2f MB
- SHA-256：`+"`%s`"+`

### 解压使用

`+"```powershell\nExpand-Archive .\\maasp-replay-captures-sanitized-v1.zip -DestinationPath . -Force\n```"+`
`, pngCount, time.Now().UTC().Add(8*time.Hour).Format("2006-01-02 15:04 UTC+8"), float64(sizeBytes)/(1024*1024), zipHash)

	edit := exec.Command("gh", "release", "edit", tag, "--notes", body)
	edit.Stdout = os.Stdout
	edit.Stderr = os.Stderr
	if err := edit.Run(); err != nil {
		return fmt.Errorf("gh release edit: %w", err)
	}
	return nil
}

func loadManifest(path string) sanitizedManifest {
	m := sanitizedManifest{Entries: map[string]manifestEntry{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(raw, &m)
	if m.Entries == nil {
		m.Entries = map[string]manifestEntry{}
	}
	return m
}

func saveManifest(path string, m sanitizedManifest) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}
