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

func TestCombatStaminaBudgetAndDoubleDowngrade(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 解析右上角自然精力计数器与副本最低单次消耗。
	if cur, mx, ok := ParseStaminaCounter("74/240"); !ok || cur != 74 || mx != 240 {
		t.Fatalf("ParseStaminaCounter(74/240) = (%d,%d,%v)", cur, mx, ok)
	}
	if cur, mx, ok := ParseStaminaCounter(" 112 / 240 +"); !ok || cur != 112 || mx != 240 {
		t.Fatalf("ParseStaminaCounter(112/240) = (%d,%d,%v)", cur, mx, ok)
	}
	if _, _, ok := ParseStaminaCounter("1/3"); ok {
		t.Fatal("ParseStaminaCounter must reject small ratios like 1/3")
	}
	if got := SingleRunMinStaminaCost(cat, "daily_prep", "fund_raising"); got != 30 {
		t.Fatalf("SingleRunMinStaminaCost(daily_prep) = %d, want 30", got)
	}
	if got := SingleRunMinStaminaCost(cat, "major_case_review", "eternity_and_instant"); got != 60 {
		t.Fatalf("SingleRunMinStaminaCost(major_case_review) = %d, want 60", got)
	}

	// 2. 进本前预检（常规本 30、周本 60、保留下限与补体策略）。
	if !ShouldSkipTrialEntry(25, 30, 0, "none") {
		t.Fatal("25 stamina with 30 cost and none refill must skip")
	}
	if ShouldSkipTrialEntry(45, 30, 0, "none") {
		t.Fatal("45 stamina must enter normal 30-cost stage even if 2x is selected (auto-downgrades to 1x)")
	}
	if !ShouldSkipTrialEntry(45, 30, 30, "none") {
		t.Fatal("45 stamina with 30 reserve (45-30=15 < 30) must skip")
	}
	if !ShouldSkipTrialEntry(45, 60, 0, "none") {
		t.Fatal("45 stamina on 60-cost weekly boss must skip")
	}
	if ShouldSkipTrialEntry(10, 30, 0, "item_only") {
		t.Fatal("item_only refill policy must not pre-skip")
	}

	// 3. 领奖弹窗双倍（60）自动降单倍（30）与周本禁用双倍。
	if !ShouldClaimDoubleReward(60, 30, 0, "none") {
		t.Fatal("60 stamina reserve=0 should claim 2x")
	}
	if ShouldClaimDoubleReward(45, 30, 0, "none") {
		t.Fatal("45 stamina reserve=0 must downgrade 2x -> 1x")
	}
	if ShouldClaimDoubleReward(80, 30, 30, "none") {
		t.Fatal("80 stamina reserve=30 (80-60=20 < 30) must downgrade 2x -> 1x")
	}
	if !ShouldClaimDoubleReward(90, 30, 30, "none") {
		t.Fatal("90 stamina reserve=30 (90-60=30 >= 30) should claim 2x")
	}
	if ShouldClaimDoubleReward(180, 60, 0, "none") {
		t.Fatal("60-cost weekly boss has no 2x option and must return false")
	}
	if !ShouldClaimDoubleReward(20, 30, 0, "item_only") {
		t.Fatal("item_only policy should keep 2x for normal stages")
	}

	// 4. 胜利结算页保留下限停刷追踪器。
	tr := NewStaminaTracker()
	if _, ok := tr.Estimate(); ok {
		t.Fatal("fresh StaminaTracker must not have estimate")
	}
	tr.RecordPostClaim(50)
	if est, ok := tr.Estimate(); !ok || est != 50 {
		t.Fatalf("Estimate() = (%d,%v), want (50,true)", est, ok)
	}
	if !ShouldStopRetryForReserve(50, 30, 30, "none") {
		t.Fatal("50 remaining with reserve=30 (50-30=20 < 30) must stop retry")
	}
	if ShouldStopRetryForReserve(50, 30, 0, "none") {
		t.Fatal("50 remaining with reserve=0 should allow next run")
	}
	if ShouldStopRetryForReserve(10, 30, 30, "item_only") {
		t.Fatal("item_only must not stop retry on reserve")
	}
	tr.Reset()
	if _, ok := tr.Estimate(); ok {
		t.Fatal("Reset() must clear StaminaTracker estimate")
	}
}
