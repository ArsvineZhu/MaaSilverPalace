package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func buildZipBytes(t *testing.T, entries map[string][]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestLauncherCheckBootstrapAndTamperVerification(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "interface.json"), []byte(`{"interface_version":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "LICENSE"), []byte("AGPL-3.0-OWN"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "agent", "maasp"), []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}

	ready, missing := CheckRuntimeReady(root)
	if ready || !slices.Contains(missing, "maafw/MaaFramework") || !slices.Contains(missing, "MXU") {
		t.Fatalf("expected incomplete runtime before bootstrap, got ready=%v missing=%v", ready, missing)
	}

	mxuZip, mxuSHA := buildZipBytes(t, map[string][]byte{
		"MXU.exe": []byte("MZ-MXU"),
		"mxu":     []byte("ELF-MXU"),
		"mxu.pdb": []byte("PDB-SKIP"),
		"LICENSE": []byte("MXU-LICENSE-SKIP"),
	})
	maaZip, maaSHA := buildZipBytes(t, map[string][]byte{
		"bin/libMaaFramework.so": []byte("ELF-MAAFW"),
		"bin/MaaNode.node":       []byte("SHOULD-BE-SKIPPED"),
	})
	bigONNX := bytes.Repeat([]byte("ONNX"), 160*1024) // 640 KB >= 512 KB check
	onnxSum := sha256.Sum256(bigONNX)
	onnxSHA := hex.EncodeToString(onnxSum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mxu.zip":
			_, _ = w.Write(mxuZip)
		case "/maa.zip":
			_, _ = w.Write(maaZip)
		case "/det.onnx", "/rec.onnx":
			_, _ = w.Write(bigONNX)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	setupDir := filepath.Join(root, "setup")
	if err := os.MkdirAll(setupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := BootstrapManifest{
		Version: "dev-test",
		Artifacts: []ArtifactSpec{
			{Name: "mxu.zip", SHA256: mxuSHA, Dest: "root", URLs: []string{srv.URL + "/mxu.zip"}},
			{Name: "maa.zip", SHA256: maaSHA, Dest: "maafw", URLs: []string{srv.URL + "/maa.zip"}},
			{Name: "det.onnx", SHA256: onnxSHA, Dest: "ocr", URLs: []string{srv.URL + "/det.onnx"}},
			{Name: "rec.onnx", SHA256: onnxSHA, Dest: "ocr", URLs: []string{srv.URL + "/rec.onnx"}},
		},
	}
	rawMF, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(setupDir, "bootstrap_manifest.json"), rawMF, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := BootstrapRuntime(root, false); err != nil {
		t.Fatalf("BootstrapRuntime failed: %v", err)
	}
	if isFile(filepath.Join(root, "maafw", "MaaNode.node")) {
		t.Fatal("MaaNode binding artifact should have been stripped during extraction")
	}
	if isFile(filepath.Join(root, "mxu.pdb")) {
		t.Fatal("mxu.pdb should have been stripped during extraction")
	}
	licBody, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil || string(licBody) != "AGPL-3.0-OWN" {
		t.Fatalf("expected project LICENSE preserved, got %q (err=%v)", string(licBody), err)
	}
	readyAfter, missingAfter := CheckRuntimeReady(root)
	if !readyAfter {
		t.Fatalf("expected runtime ready after bootstrap, still missing: %v", missingAfter)
	}

	// Tampered SHA-256 must fail closed.
	badRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badRoot, "setup"), 0o755); err != nil {
		t.Fatal(err)
	}
	badMF, _ := json.Marshal(BootstrapManifest{
		Version: "dev-bad",
		Artifacts: []ArtifactSpec{
			{Name: "mxu.zip", SHA256: "0000000000000000000000000000000000000000000000000000000000000000", Dest: "root", URLs: []string{srv.URL + "/mxu.zip"}},
		},
	})
	if err := os.WriteFile(filepath.Join(badRoot, "setup", "bootstrap_manifest.json"), badMF, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := BootstrapRuntime(badRoot, false); err == nil {
		t.Fatal("expected BootstrapRuntime to reject mismatched SHA-256 checksum")
	}

	urls := filterURLs([]string{"https://gh-proxy.org/https://github.com/a.zip", "https://github.com/a.zip"}, true)
	if len(urls) != 1 || urls[0] != "https://github.com/a.zip" {
		t.Fatalf("filterURLs(noMirror=true) = %v, want direct github URL only", urls)
	}

	macRoot := t.TempDir()
	macBin := filepath.Join(macRoot, "mxu.app", "Contents", "MacOS", "mxu")
	if err := os.MkdirAll(filepath.Dir(macBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(macBin, []byte("MACHO"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findMXUBinaryForOS(macRoot, "darwin"); got != macBin {
		t.Fatalf("findMXUBinaryForOS(darwin) = %q, want %q", got, macBin)
	}
}
