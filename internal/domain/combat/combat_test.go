package combat

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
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

func TestLoadProfiles_ValidatesArchetypesAndCharacters(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	reg, err := LoadProfiles(dataDir)
	if err != nil {
		t.Fatalf("LoadProfiles(%s) failed: %v", dataDir, err)
	}
	if len(reg.Archetypes) < 4 || len(reg.Characters) < 19 {
		t.Fatalf("expected >=4 archetypes & >=19 characters, got %d/%d", len(reg.Archetypes), len(reg.Characters))
	}
	ash, ok := reg.FindCharacter("厄什栗")
	if !ok || ash.ID != "ashley" || ash.Combat.Archetype != "carry" {
		t.Fatalf("expected 厄什栗 -> ashley carry profile, got (%+v, %v)", ash, ok)
	}
	if prios := reg.CarryPriorities(); prios["ashley"] <= prios["gratia"] {
		t.Fatalf("expected ashley carry_priority > gratia: %v", prios)
	}
	roles := reg.BuildSquadRoles([]string{"ashley", "gratia", "cynthia_ii", "tinsley"})
	if len(roles) != 4 || roles[0].Slot != 1 || roles[1].Archetype != "sustain" {
		t.Fatalf("BuildSquadRoles unexpected: %+v", roles)
	}
	if roles[0].UltMechanic != c3.UltMechanicTwoStageStance || roles[0].UltFinisherDelayS < 9.0 {
		t.Fatalf("expected ashley two_stage_stance ult profile, got %+v", roles[0])
	}
	// Verify red "消耗: 30" above 再来一次 is detected cleanly.
	victoryRed := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 628; y < 638; y++ {
		for x := 860; x < 878; x++ {
			victoryRed.SetRGBA(x, y, color.RGBA{R: 220, G: 45, B: 45, A: 255})
		}
	}
	if !hasRedRetryCost(victoryRed, arenaUISpec{}) {
		t.Fatal("expected hasRedRetryCost=true when red stamina cost digits are present")
	}
	if hasRedRetryCost(image.NewRGBA(image.Rect(0, 0, 1280, 720)), arenaUISpec{}) {
		t.Fatal("expected hasRedRetryCost=false on empty frame")
	}
}

func TestBuildTargetPlanSelection(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatalf("LoadCatalog failed: %v", err)
	}
	stg, ok := cat.FindStage("build_target", "auto")
	if !ok || stg.CategoryID != "build_target" {
		t.Fatalf("FindStage(build_target, auto) = (%+v, %v)", stg, ok)
	}
	params := DefaultRunParams(config.Default().Safety)
	params.Category = "build_target"
	params.StageID = "auto"
	params.DryRun = true
	res, err := RunBoundedArena(nil, nil, cat, params)
	if err != nil || !res.Succeeded {
		t.Fatalf("RunBoundedArena(build_target dry-run) failed: res=%+v err=%v", res, err)
	}
}

func TestArenaCheckTerminalAlignment(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	arenaUI := cat.UILayout.ArenaUI
	blank := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	defeatEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["banner"]) {
			return []vision.OCRLine{{Text: "挑战失败", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := arenaCheckTerminal(defeatEng, blank, arenaUI); !done || out != c3.CombatDefeat {
		t.Fatalf("expected defeat terminal, got (%q, %v)", out, done)
	}

	beaconEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["interact_prompt"]) {
			return []vision.OCRLine{{Text: "领取奖励", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := arenaCheckTerminal(beaconEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("expected victory on reward beacon prompt, got (%q, %v)", out, done)
	}

	// Weekly boss post-kill state (16h_combat_weekly_boss_fixed.png): HP bar remains on screen,
	// top-left objective [20, 155, 220, 50] changes to "历练完成".
	weeklyObjectiveEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["combat_objective"]) {
			return []vision.OCRLine{{Text: "历练完成", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := arenaCheckTerminal(weeklyObjectiveEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("expected victory on weekly boss combat_objective 历练完成, got (%q, %v)", out, done)
	}
}
