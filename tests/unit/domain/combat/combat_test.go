package combat_test

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/combat"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestLoadCombatCatalogAll24StagesAndCategories(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := combat.LoadCatalog(dataDir)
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
	params := combat.DefaultRunParams(def.Safety)
	if params.MinStaminaReserve != def.Safety.DefaultMinStaminaReserve {
		t.Fatalf("MinStaminaReserve = %d, want %d", params.MinStaminaReserve, def.Safety.DefaultMinStaminaReserve)
	}
	if !params.UseSettingsGuard || !params.RestoreSettingsOnExit {
		t.Fatalf("SettingsGuard should default to true with restore on exit: %+v", params)
	}
	if !params.WantsSimplifiedGameMode() {
		t.Fatal("default simplified_assist should request simplified game mode")
	}
	params.CombatMode = string(c3.CombatModeClassicRotation)
	params.SimplifiedCombat = true
	if params.WantsSimplifiedGameMode() {
		t.Fatal("classic_rotation must override leftover simplified_combat=true")
	}

	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := combat.LoadCatalog(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	params.DryRun = true
	res, err := combat.RunBoundedArena(nil, nil, cat, params)
	if err != nil || !res.Succeeded {
		t.Fatalf("RunBoundedArena dry-run failed: res=%+v err=%v", res, err)
	}
}

func TestLoadProfiles_ValidatesArchetypesAndCharacters(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	reg, err := combat.LoadProfiles(dataDir)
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
}

func TestBuildTargetPlanSelection(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := combat.LoadCatalog(dataDir)
	if err != nil {
		t.Fatalf("LoadCatalog failed: %v", err)
	}
	stg, ok := cat.FindStage("build_target", "auto")
	if !ok || stg.CategoryID != "build_target" {
		t.Fatalf("FindStage(build_target, auto) = (%+v, %v)", stg, ok)
	}
	params := combat.DefaultRunParams(config.Default().Safety)
	params.Category = "build_target"
	params.StageID = "auto"
	params.DryRun = true
	res, err := combat.RunBoundedArena(nil, nil, cat, params)
	if err != nil || !res.Succeeded {
		t.Fatalf("RunBoundedArena(build_target dry-run) failed: res=%+v err=%v", res, err)
	}
}

func TestArenaCheckTerminalAlignment(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := combat.LoadCatalog(dataDir)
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
	if out, done := combat.CheckArenaTerminal(defeatEng, blank, arenaUI); !done || out != c3.CombatDefeat {
		t.Fatalf("expected defeat terminal, got (%q, %v)", out, done)
	}

	beaconEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["interact_prompt"]) {
			return []vision.OCRLine{{Text: "领取奖励", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := combat.CheckArenaTerminal(beaconEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("expected victory on reward beacon prompt, got (%q, %v)", out, done)
	}

	// 英文实机奖励信标交互提示（「Claim Rewards」）与结算按钮（「Try Again」）均应判定为战斗胜利。
	enBeaconEng := vision.NewEngineWithOCR(nil, contract.LocaleENUS, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["interact_prompt"]) {
			return []vision.OCRLine{{Text: "Claim Rewards", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := combat.CheckArenaTerminal(enBeaconEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("英文奖励信标提示未判定为胜利: (%q, %v)", out, done)
	}
	enRetryEng := vision.NewEngineWithOCR(nil, contract.LocaleENUS, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["settlement_actions"]) {
			return []vision.OCRLine{{Text: "Exit Gauntlet Try Again", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := combat.CheckArenaTerminal(enRetryEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("英文结算页 Try Again 未判定为胜利: (%q, %v)", out, done)
	}

	// 周本击杀后场景：血条仍驻留屏幕，左上目标区 [20, 155, 220, 50] 切换为「历练完成」。
	weeklyObjectiveEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r == contract.RectFromArray(arenaUI.ROIs["combat_objective"]) {
			return []vision.OCRLine{{Text: "历练完成", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})
	if out, done := combat.CheckArenaTerminal(weeklyObjectiveEng, blank, arenaUI); !done || out != c3.CombatVictory {
		t.Fatalf("expected victory on weekly boss combat_objective 历练完成, got (%q, %v)", out, done)
	}

	// 多语系战斗暂停态识别：通过 pause_title ROI 与 paused 词条集判定。
	pauseROI := contract.RectFromArray(arenaUI.ROIs["pause_title"])
	for _, tc := range []struct {
		locale contract.LocaleCode
		text   string
	}{
		{contract.LocaleZHCN, "战斗暂停中"},
		{contract.LocaleENUS, "Battle Paused"},
		{contract.LocaleENUS, "Paused"},
	} {
		pauseEng := vision.NewEngineWithOCR(nil, tc.locale, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
			if r == pauseROI {
				return []vision.OCRLine{{Text: tc.text, Score: 0.99, Box: r}}, nil
			}
			return nil, nil
		})
		if out, done := combat.CheckArenaTerminal(pauseEng, blank, arenaUI); !done || out != c3.CombatPaused {
			t.Fatalf("expected CombatPaused for locale=%s text=%q, got (%q, %v)", tc.locale, tc.text, out, done)
		}
	}
}

func TestCombatStaminaBudgetAndDoubleDowngrade(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := combat.LoadCatalog(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 解析右上角自然精力计数器与副本最低单次消耗。
	if cur, mx, ok := combat.ParseStaminaCounter("74/240"); !ok || cur != 74 || mx != 240 {
		t.Fatalf("ParseStaminaCounter(74/240) = (%d,%d,%v)", cur, mx, ok)
	}
	if cur, mx, ok := combat.ParseStaminaCounter(" 112 / 240 +"); !ok || cur != 112 || mx != 240 {
		t.Fatalf("ParseStaminaCounter(112/240) = (%d,%d,%v)", cur, mx, ok)
	}
	if _, _, ok := combat.ParseStaminaCounter("1/3"); ok {
		t.Fatal("ParseStaminaCounter must reject small ratios like 1/3")
	}
	if got := combat.SingleRunMinStaminaCost(cat, "daily_prep", "fund_raising"); got != 30 {
		t.Fatalf("SingleRunMinStaminaCost(daily_prep) = %d, want 30", got)
	}
	if got := combat.SingleRunMinStaminaCost(cat, "major_case_review", "eternity_and_instant"); got != 60 {
		t.Fatalf("SingleRunMinStaminaCost(major_case_review) = %d, want 60", got)
	}

	// 2. 进本前预检（常规本 30、周本 60、保留下限与补体策略）。
	if !combat.ShouldSkipTrialEntry(25, 30, 0, "none") {
		t.Fatal("25 stamina with 30 cost and none refill must skip")
	}
	if combat.ShouldSkipTrialEntry(45, 30, 0, "none") {
		t.Fatal("45 stamina must enter normal 30-cost stage even if 2x is selected (auto-downgrades to 1x)")
	}
	if !combat.ShouldSkipTrialEntry(45, 30, 30, "none") {
		t.Fatal("45 stamina with 30 reserve (45-30=15 < 30) must skip")
	}
	if !combat.ShouldSkipTrialEntry(45, 60, 0, "none") {
		t.Fatal("45 stamina on 60-cost weekly boss must skip")
	}
	if combat.ShouldSkipTrialEntry(10, 30, 0, "item_only") {
		t.Fatal("item_only refill policy must not pre-skip")
	}

	// 3. 领奖弹窗双倍（60）自动降单倍（30）与周本禁用双倍。
	if !combat.ShouldClaimDoubleReward(60, 30, 0, "none") {
		t.Fatal("60 stamina reserve=0 should claim 2x")
	}
	if combat.ShouldClaimDoubleReward(45, 30, 0, "none") {
		t.Fatal("45 stamina reserve=0 must downgrade 2x -> 1x")
	}
	if combat.ShouldClaimDoubleReward(80, 30, 30, "none") {
		t.Fatal("80 stamina reserve=30 (80-60=20 < 30) must downgrade 2x -> 1x")
	}
	if !combat.ShouldClaimDoubleReward(90, 30, 30, "none") {
		t.Fatal("90 stamina reserve=30 (90-60=30 >= 30) should claim 2x")
	}
	if combat.ShouldClaimDoubleReward(180, 60, 0, "none") {
		t.Fatal("60-cost weekly boss has no 2x option and must return false")
	}
	if !combat.ShouldClaimDoubleReward(20, 30, 0, "item_only") {
		t.Fatal("item_only policy should keep 2x for normal stages")
	}

	// 4. 胜利结算页保留下限停刷追踪器（两阶段 PrepareClaim -> ClaimSettledAction 落账）。
	tr := combat.NewStaminaTracker()
	if _, ok := tr.Estimate(); ok {
		t.Fatal("fresh StaminaTracker must not have estimate")
	}
	tr.PrepareClaim(50)
	if _, ok := tr.Estimate(); ok {
		t.Fatal("pending PrepareClaim must not publish estimate before ClaimSettledAction commits")
	}
	if !(&combat.ClaimSettledAction{Tracker: tr}).Run(nil, nil) {
		t.Fatal("ClaimSettledAction.Run returned false")
	}
	if est, ok := tr.Estimate(); !ok || est != 50 {
		t.Fatalf("Estimate() = (%d,%v), want (50,true)", est, ok)
	}
	if !combat.ShouldStopRetryForReserve(50, 30, 30, "none") {
		t.Fatal("50 remaining with reserve=30 (50-30=20 < 30) must stop retry")
	}
	if combat.ShouldStopRetryForReserve(50, 30, 0, "none") {
		t.Fatal("50 remaining with reserve=0 should allow next run")
	}
	if combat.ShouldStopRetryForReserve(10, 30, 30, "item_only") {
		t.Fatal("item_only must not stop retry on reserve")
	}
	tr.Reset()
	if _, ok := tr.Estimate(); ok {
		t.Fatal("Reset() must clear StaminaTracker estimate")
	}
}

func TestRestoreGateRequiresWorldWithoutCombatMarkers(t *testing.T) {
	if !combat.RestoreGateHit(true, false, false) {
		t.Fatal("world HUD without combat markers must allow restore")
	}
	if combat.RestoreGateHit(true, true, false) {
		t.Fatal("combat HUD must block restore even when world HUD is visible")
	}
	if combat.RestoreGateHit(true, false, true) {
		t.Fatal("combat objective must block restore")
	}
	if combat.RestoreGateHit(false, false, false) {
		t.Fatal("missing world HUD must block restore")
	}
}
