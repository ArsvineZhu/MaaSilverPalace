package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const stallTimeout = 12 * time.Second

// Install 下载并校验同版本完整包，随后安装到指定目录。
func Install(root string, manifest Manifest, noMirror bool, ui *UI) error {
	urls := FilterURLs(manifest.URLs, noMirror)
	if len(urls) == 0 {
		return errors.New("安装清单没有下载地址")
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(filepath.Dir(root), ".maasp-setup-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	fastest := selectFastestURL(urls)
	ui.Note("下载线路：" + SourceLabel(fastest, 1))
	archive := filepath.Join(temp, manifest.Name)
	if err := DownloadWithFallback(urls, fastest, archive, manifest.SHA256, ui, "下载", "下载完整包"); err != nil {
		return fmt.Errorf("下载完整包: %w", err)
	}
	if err := installArchive(archive, temp, root, manifest.Version); err != nil {
		return fmt.Errorf("解压完整包: %w", err)
	}
	ui.Note("安装完成")
	return nil
}

// selectFastestURL 并发执行短超时 HEAD 探测，选出响应最快的下载源。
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

// DownloadWithFallback 按测速顺序依次尝试多个镜像源并校验 SHA-256，支持断流自动切换与重试。
func DownloadWithFallback(urls []string, fastest, dstPath, wantSHA256 string, ui *UI, stageTag, label string) error {
	if wantSHA256 != "" && verifyFileSHA256(dstPath, wantSHA256) == nil {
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
					ui.Note(fmt.Sprintf("当前线路较慢或中断，正在自动切换%s...", SourceLabel(rawURL, idx+1)))
				} else {
					ui.Note(fmt.Sprintf("源站短暂异常，正在进行第 %d 次重试...", round+1))
				}
			}
			ui.ResetProgress()
			err := downloadSingleAttempt(rawURL, dstPath, wantSHA256, ui, stageTag, label)
			if err == nil {
				return nil
			}
			lastErr = err
		}
	}
	return lastErr
}

func downloadSingleAttempt(rawURL, dstPath, wantSHA256 string, ui *UI, stageTag, label string) error {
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
			ui.StageProgress(stageTag, label, done, total, float64(done)/elapsed)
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
