package combat

import (
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
)

func TestLoadCombatCatalogAll24StagesAndCategories(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatalf("LoadCatalog(%s) failed: %v", dataDir, err)
	}
	if len(cat.Categories) != 5 {
		t.Fatalf("expected 5 trial categories, got %d", len(cat.Categories))
	}
	if len(cat.Stages) != 24 {
		t.Fatalf("expected 24 sharded combat stages, got %d", len(cat.Stages))
	}

	if _, ok := cat.FindCategory("daily_prep"); !ok {
		t.Fatal("expected FindCategory(daily_prep) to hit")
	}
	stg, ok := cat.FindStage("daily_prep", "fund_raising")
	if !ok || stg.StaminaCost <= 0 {
		t.Fatalf("FindStage(daily_prep, fund_raising) = (%+v, %v)", stg, ok)
	}
}

func TestDefaultRunParamsSafetyReservesAndDryRun(t *testing.T) {
	def := config.Default()
	params := DefaultRunParams(def.Safety)
	if params.MinStaminaReserve != def.Safety.DefaultMinStaminaReserve {
		t.Fatalf("MinStaminaReserve = %d, want %d", params.MinStaminaReserve, def.Safety.DefaultMinStaminaReserve)
	}
	if !params.UseSettingsGuard || !params.RestoreSettingsOnExit {
		t.Fatalf("SettingsGuard should default to true with restore on exit: %+v", params)
	}

	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	params.DryRun = true
	res, err := RunBoundedArena(nil, nil, cat, params)
	if err != nil || !res.Succeeded {
		t.Fatalf("RunBoundedArena dry-run failed: res=%+v err=%v", res, err)
	}
}
