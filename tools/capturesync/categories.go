package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

const capturePolicy = "categories-v1"
const roiFramesPerArchive = 128

type archiveInfo struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Frames int    `json:"frames"`
	Path   string `json:"-"`
}

func isSigmaCrop(rel string) bool {
	return strings.HasPrefix(rel, "c3_combat_study/sigma_big/mm/") ||
		strings.HasPrefix(rel, "c3_combat_study/sigma_big/qte/")
}

func diagnosticCrop(rel string) (bool, bool) {
	// Only reviewed crops are publishable. The bottom of these three crops
	// contains the account UID.
	switch rel {
	case "diagnostic_crops/combat/wheel.png", "diagnostic_crops/pass/claim_1_bottom.png",
		"diagnostic_crops/pass/claim_2_bottom.png":
		return true, true
	case "diagnostic_crops/combat/victory_bottom_right.png", "diagnostic_crops/combat/exit_button.png",
		"diagnostic_crops/gifting/character_name.png", "diagnostic_crops/gifting/character_strip.png",
		"diagnostic_crops/pass/claim_1_top.png", "diagnostic_crops/pass/claim_2_top.png",
		"diagnostic_crops/todo/header.png":
		return true, false
	}
	return false, false
}

func category(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return "uncategorized"
	}
	if parts[0] == "on_error_archive" && len(parts) >= 3 {
		return parts[0] + "-" + parts[1]
	}
	if parts[0] == "diagnostic_crops" && len(parts) >= 3 {
		return parts[0] + "-" + parts[1]
	}
	if parts[0] == "c3_combat_study" && len(parts) >= 3 {
		if parts[1] == "sigma_big" && len(parts) >= 4 {
			if isSigmaCrop(rel) {
				return "c3-combat-study-sigma-roi"
			}
			return "c3-combat-study-sigma-" + parts[2]
		}
		return parts[0] + "-" + parts[1]
	}
	return parts[0]
}

func buildCategories(srcDir, cacheDir, outDir string, rels []string, manifest sanitizedManifest) ([]archiveInfo, error) {
	groups := map[string][]string{}
	for _, rel := range rels {
		name := strings.ReplaceAll(category(rel), "_", "-")
		if name == "uncategorized" {
			return nil, fmt.Errorf("capture must be in a category directory: %s", rel)
		}
		groups[name] = append(groups[name], rel)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	slices.Sort(names)
	var archives []archiveInfo
	for _, name := range names {
		files := groups[name]
		chunks := [][]string{files}
		if name == "c3-combat-study-sigma-roi" {
			// Keep the minimap and QTE crop for each frame together.
			byFrame := map[string][]string{}
			for _, rel := range files {
				frame := filepath.Base(rel)
				byFrame[frame] = append(byFrame[frame], rel)
			}
			frames := make([]string, 0, len(byFrame))
			for frame := range byFrame {
				frames = append(frames, frame)
			}
			slices.Sort(frames)
			chunks = nil
			for i := 0; i < len(frames); i += roiFramesPerArchive {
				var chunk []string
				for _, frame := range frames[i:min(i+roiFramesPerArchive, len(frames))] {
					chunk = append(chunk, byFrame[frame]...)
				}
				chunks = append(chunks, chunk)
			}
		}
		for i, chunk := range chunks {
			archiveName := "maasp-fixtures-" + name
			if len(chunks) > 1 {
				archiveName += fmt.Sprintf("-%03d", i+1)
			}
			archiveName += ".zip"
			path := filepath.Join(outDir, archiveName)
			if err := writeCategory(srcDir, cacheDir, path, chunk, manifest); err != nil {
				return nil, err
			}
			hash, err := sha256File(path)
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			archives = append(archives, archiveInfo{archiveName, hash, info.Size(), len(chunk), path})
			fmt.Printf("capturesync: %s (%d images, %.1f MiB)\n", archiveName, len(chunk), float64(info.Size())/(1<<20))
		}
	}
	index, err := json.MarshalIndent(archives, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(outDir, "FIXTURES_INDEX.json"), append(index, '\n'), 0o644); err != nil {
		return nil, err
	}
	return archives, nil
}

func writeCategory(srcDir, cacheDir, path string, rels []string, manifest sanitizedManifest) error {
	entries := map[string]manifestEntry{}
	metadata := map[string]string{}
	for _, rel := range rels {
		entries[rel] = manifest.Entries[rel]
		if strings.HasPrefix(rel, "c3_combat_study/burst/") {
			metadata["c3_combat_study/burst/burst_meta.json"] = ""
		}
		if strings.HasPrefix(rel, "c3_combat_study/sigma_big/") {
			metadata["c3_combat_study/sigma_big/meta.json"] = ""
		}
	}
	for rel := range metadata {
		hash, err := sha256File(filepath.Join(srcDir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		metadata[rel] = hash
	}
	if len(metadata) == 0 {
		metadata = nil
	}
	current := sanitizedManifest{Policy: capturePolicy, Metadata: metadata, Count: len(entries), Entries: entries}
	if archiveMatches(path, current) {
		return nil
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	fail := func(err error) error {
		_ = zw.Close()
		_ = f.Close()
		return err
	}
	for _, rel := range rels {
		src := filepath.Join(cacheDir, "docs", "captures", filepath.FromSlash(rel))
		if err := addZipFile(zw, src, "docs/captures/"+rel); err != nil {
			return fail(err)
		}
	}
	for rel := range metadata {
		if err := addCaptureMetadata(zw, srcDir, rel); err != nil {
			return fail(err)
		}
	}
	current.UpdatedAt = manifest.UpdatedAt
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return fail(err)
	}
	w, err := zw.Create("SANITIZED_MANIFEST.json")
	if err != nil {
		return fail(err)
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func archiveMatches(path string, want sanitizedManifest) bool {
	z, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer func() { _ = z.Close() }()
	for _, file := range z.File {
		if file.Name != "SANITIZED_MANIFEST.json" {
			continue
		}
		r, err := file.Open()
		if err != nil {
			return false
		}
		var got sanitizedManifest
		err = json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&got)
		_ = r.Close()
		return err == nil && got.Policy == want.Policy &&
			reflect.DeepEqual(got.Entries, want.Entries) && reflect.DeepEqual(got.Metadata, want.Metadata)
	}
	return false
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

func addCaptureMetadata(zw *zip.Writer, srcDir, rel string) error {
	raw, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	var records []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &records); err != nil {
		return err
	}
	allowed := []string{"idx", "i", "file", "t_s", "t_rel_s", "parry_ocr", "dodge_ocr"}
	for i, record := range records {
		clean := map[string]json.RawMessage{}
		for _, key := range allowed {
			if value, ok := record[key]; ok {
				clean[key] = value
			}
		}
		records[i] = clean
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	w, err := zw.Create("docs/captures/" + rel)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

func uploadCategories(tag string, archives []archiveInfo) error {
	if len(archives) == 0 {
		return fmt.Errorf("no fixture archives to upload")
	}
	remote, err := releaseAssets(tag)
	if err != nil {
		return err
	}
	args := []string{"release", "upload", tag, "--clobber"}
	for _, archive := range archives {
		if remote[archive.Name].Digest != "sha256:"+archive.SHA256 {
			args = append(args, archive.Path)
		}
	}
	index := filepath.Join(filepath.Dir(archives[0].Path), "FIXTURES_INDEX.json")
	indexHash, err := sha256File(index)
	if err != nil {
		return err
	}
	if remote["FIXTURES_INDEX.json"].Digest != "sha256:"+indexHash {
		args = append(args, index)
	}
	if len(args) > 4 {
		cmd := exec.Command("gh", args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("gh release upload: %w", err)
		}
	}
	remote, err = releaseAssets(tag)
	if err != nil {
		return err
	}
	keep := map[string]bool{"FIXTURES_INDEX.json": true}
	for _, archive := range archives {
		if remote[archive.Name].Size != archive.Size || remote[archive.Name].Digest != "sha256:"+archive.SHA256 {
			return fmt.Errorf("release asset %s failed verification", archive.Name)
		}
		keep[archive.Name] = true
	}
	if remote["FIXTURES_INDEX.json"].Digest != "sha256:"+indexHash {
		return fmt.Errorf("release fixture index verification failed")
	}
	// Retire only the old aggregate and obsolete assets owned by this packer.
	for name := range remote {
		if name == "maasp-replay-captures-sanitized-v1.zip" ||
			(strings.HasPrefix(name, "maasp-fixtures-") && strings.HasSuffix(name, ".zip") && !keep[name]) {
			del := exec.Command("gh", "release", "delete-asset", tag, name, "--yes")
			del.Stdout, del.Stderr = os.Stdout, os.Stderr
			if err := del.Run(); err != nil {
				return fmt.Errorf("remove obsolete asset %s: %w", name, err)
			}
		}
	}
	var notes strings.Builder
	notes.WriteString("本发布存放脱敏实机截图 Fixture，按功能与采集序列分类。\n\n")
	notes.WriteString("下载所需分类 ZIP，解压到仓库根目录。每包包含 SANITIZED_MANIFEST.json，索引记录 SHA-256。\n\n")
	for _, archive := range archives {
		fmt.Fprintf(&notes, "- %s · %d 张 · %.1f MiB\n", archive.Name, archive.Frames, float64(archive.Size)/(1<<20))
	}
	edit := exec.Command("gh", "release", "edit", tag, "--notes-file", "-")
	edit.Stdin = strings.NewReader(notes.String())
	edit.Stdout, edit.Stderr = os.Stdout, os.Stderr
	if err := edit.Run(); err != nil {
		return fmt.Errorf("update release notes: %w", err)
	}
	return nil
}

type releaseAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

func releaseAssets(tag string) (map[string]releaseAsset, error) {
	repo, err := exec.Command("gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner").Output()
	if err != nil {
		return nil, fmt.Errorf("resolve GitHub repository: %w", err)
	}
	endpoint := "repos/" + strings.TrimSpace(string(repo)) + "/releases/tags/" + url.PathEscape(tag)
	raw, err := exec.Command("gh", "api", endpoint).Output()
	if err != nil {
		return nil, fmt.Errorf("read release assets: %w", err)
	}
	var release struct {
		Assets []releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(raw, &release); err != nil {
		return nil, err
	}
	assets := make(map[string]releaseAsset, len(release.Assets))
	for _, asset := range release.Assets {
		assets[asset.Name] = asset
	}
	return assets, nil
}
