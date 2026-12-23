package hilbert

import (
	"path/filepath"
	"testing"
)

func TestLoadHilbertLayoutAndDefaultDryRun(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatalf("LoadLayout(%s) failed: %v", dataDir, err)
	}
	for _, requiredROI := range []string{"world_hud", "combat_objective"} {
		if _, ok := lay.ROIs[requiredROI]; !ok {
			t.Fatalf("missing required Hilbert ROI %q in data/hilbert/layout.json", requiredROI)
		}
	}
	if len(lay.CardPositions) == 0 || len(lay.TierPositions) == 0 || len(lay.DifficultyPositions) == 0 {
		t.Fatalf("expected non-empty tier, difficulty, and card coordinates in Hilbert layout: %+v", lay)
	}

	p := DefaultParams()
	if p.Tier < 1 || p.Difficulty < 1 || p.MaxRooms < 1 || !p.UseSettingsGuard || !p.RestoreSettingsOnExit {
		t.Fatalf("DefaultParams invalid defaults: %+v", p)
	}
	p.DryRun = true
	res, err := Execute(nil, nil, lay, p)
	if err != nil || !res.Succeeded {
		t.Fatalf("Hilbert Execute dry-run failed: res=%+v err=%v", res, err)
	}
}
