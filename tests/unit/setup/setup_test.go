package setup_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/setup"
)

func fullArchive(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	files := map[string]string{
		"MaaSilverPalace.exe": "gui", "interface.json": "{}", "BUILD_INFO.json": `{"version":"1.2.3"}`,
		"agent/maasp.exe": "agent", "agent/sp_native.dll": "native", "maafw/MaaFramework.dll": "maa",
		"resource/base/model/ocr/det.onnx": "det", "resource/base/model/ocr/rec.onnx": "rec", "LICENSE": "license",
	}
	maps.Copy(files, extra)
	for name, body := range files {
		dst, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(dst, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallFullArchive(t *testing.T) {
	data := fullArchive(t, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	defer server.Close()
	manifest := setup.Manifest{Version: "1.2.3", Name: "full.zip", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), URLs: []string{server.URL}}
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "LICENSE"), []byte("license"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setup.Install(root, manifest, false, setup.NewUI(io.Discard)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"MaaSilverPalace.exe", "agent/maasp.exe", "agent/sp_native.dll", "resource/base/model/ocr/det.onnx", "LICENSE"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	if err := setup.Install(root, manifest, false, setup.NewUI(io.Discard)); err == nil {
		t.Fatal("existing installation must be preserved")
	}
}

func TestInstallRejectsInvalidArchive(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		hash string
	}{
		{"checksum", fullArchive(t, nil), fmt.Sprintf("%064d", 0)},
		{"traversal", fullArchive(t, map[string]string{"../outside": "bad"}), ""},
		{"version", fullArchive(t, map[string]string{"BUILD_INFO.json": `{"version":"other"}`}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(tc.data) }))
			defer server.Close()
			hash := tc.hash
			if hash == "" {
				hash = fmt.Sprintf("%x", sha256.Sum256(tc.data))
			}
			root := filepath.Join(t.TempDir(), "app")
			m := setup.Manifest{Version: "1.2.3", Name: "full.zip", SHA256: hash, URLs: []string{server.URL}}
			if err := setup.Install(root, m, false, setup.NewUI(io.Discard)); err == nil {
				t.Fatal("invalid archive accepted")
			}
			if _, err := os.Stat(filepath.Join(root, "MaaSilverPalace.exe")); !os.IsNotExist(err) {
				t.Fatal("partial installation")
			}
		})
	}
}
