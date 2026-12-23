package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	toml "github.com/pelletier/go-toml/v2"
)

// Load returns the Default() configuration snapshot overlaid with config/registry.toml
// (when present under installDir) and optional local.toml under userDataDir or installDir.
func Load(installDir, userDataDir string) (Snapshot, error) {
	snap := Default()
	if installDir != "" {
		regPath := filepath.Join(installDir, "config", "registry.toml")
		if err := overlayTOMLFile(regPath, &snap, true); err != nil {
			return snap, err
		}
	}
	for _, dir := range uniqueDirs(installDir, userDataDir) {
		localPath := filepath.Join(dir, "local.toml")
		if err := overlayTOMLFile(localPath, &snap, false); err != nil {
			return snap, err
		}
	}
	return snap, nil
}

// ChannelByID looks up a registered ChannelSpec by ID, falling back to the first channel ("official_cn").
func (s Snapshot) ChannelByID(id string) (ChannelSpec, bool) {
	for _, ch := range s.Channels {
		if ch.ID == id {
			return ch, true
		}
	}
	if len(s.Channels) > 0 && id == "" {
		return s.Channels[0], true
	}
	return ChannelSpec{}, false
}

// CostByKey resolves an Ariadne edge cost key against NavigationConfig.
func (n NavigationConfig) CostByKey(key string) float64 {
	switch key {
	case "cost_2d_click":
		return n.Cost2DClick
	case "cost_home_shortcut":
		return n.CostHomeShortcut
	case "cost_fast_travel":
		return n.CostFastTravel
	case "cost_3c_approach":
		return n.Cost3CApproach
	default:
		return n.Cost2DClick
	}
}

func overlayTOMLFile(path string, dst *Snapshot, strict bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read config %s: %w", path, err)
	}
	dec := toml.NewDecoder(bytes.NewReader(raw))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

func uniqueDirs(dirs ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		clean := filepath.Clean(d)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}
