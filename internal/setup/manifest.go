package setup

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Manifest struct {
	Version string   `json:"version"`
	Name    string   `json:"name"`
	SHA256  string   `json:"sha256"`
	URLs    []string `json:"urls"`
}

func LoadManifest() (Manifest, error) {
	exe, err := os.Executable()
	if err != nil {
		return Manifest{}, err
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "setup", "bootstrap_manifest.json"))
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, err
	}
	hash, err := hex.DecodeString(m.SHA256)
	if err != nil || len(hash) != sha256.Size || m.Version == "" || filepath.Base(m.Name) != m.Name || !strings.HasSuffix(m.Name, ".zip") || len(m.URLs) == 0 {
		return Manifest{}, errors.New("安装清单字段无效")
	}
	return m, nil
}

func FilterURLs(urls []string, noMirror bool) []string {
	if !noMirror {
		return urls
	}
	var direct []string
	for _, u := range urls {
		if strings.HasPrefix(u, "https://github.com/") {
			direct = append(direct, u)
		}
	}
	return direct
}

func orderCandidates(urls []string, fastest string) []string {
	if fastest == "" {
		return urls
	}
	out := []string{fastest}
	for _, u := range urls {
		if u != fastest {
			out = append(out, u)
		}
	}
	return out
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

func installArchive(archive, temp, root, version string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	stage := filepath.Join(temp, "payload")
	if err := os.MkdirAll(stage, 0755); err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) || f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("不安全的归档路径 %q", f.Name)
		}
		dest := filepath.Join(stage, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0755); err != nil {
				return err
			}
			continue
		}
		if f.UncompressedSize64 > 512<<20 {
			return fmt.Errorf("归档文件过大 %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			_ = src.Close()
			return err
		}
		const maxEntryBytes = 512 << 20
		written, copyErr := io.Copy(out, io.LimitReader(src, maxEntryBytes+1))
		closeErr := out.Close()
		_ = src.Close()
		if copyErr != nil {
			return copyErr
		}
		if written > maxEntryBytes {
			return fmt.Errorf("归档文件过大 %q", f.Name)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	for _, rel := range []string{"MaaSilverPalace.exe", "interface.json", "BUILD_INFO.json", "agent/maasp.exe", "agent/sp_native.dll", "maafw/MaaFramework.dll", "resource/base/model/ocr/det.onnx", "resource/base/model/ocr/rec.onnx"} {
		st, err := os.Stat(filepath.Join(stage, filepath.FromSlash(rel)))
		if err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("完整包缺少 %s", rel)
		}
	}
	raw, err := os.ReadFile(filepath.Join(stage, "BUILD_INFO.json"))
	if err != nil {
		return err
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &info); err != nil || info.Version != version {
		return errors.New("完整包版本与安装清单不一致")
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	var installEntries []string
	for _, entry := range entries {
		name := entry.Name()
		existing, err := os.Lstat(filepath.Join(root, name))
		if os.IsNotExist(err) {
			installEntries = append(installEntries, name)
			continue
		}
		if err == nil && existing.Mode().IsRegular() && (name == "LICENSE" || name == "使用必看.txt") {
			old, oldErr := os.ReadFile(filepath.Join(root, name))
			newData, newErr := os.ReadFile(filepath.Join(stage, name))
			if oldErr == nil && newErr == nil && bytes.Equal(old, newData) {
				continue
			}
		}
		return fmt.Errorf("目标目录已有 %s，请选择空目录", name)
	}
	var moved []string
	for _, name := range installEntries {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(root, name)); err != nil {
			for _, previous := range moved {
				_ = os.Rename(filepath.Join(root, previous), filepath.Join(stage, previous))
			}
			return err
		}
		moved = append(moved, name)
	}
	return nil
}
