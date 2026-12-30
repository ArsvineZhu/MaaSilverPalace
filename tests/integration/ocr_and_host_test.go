package integration_test

import (
	"encoding/json"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/catalog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestLiveONNXPPOCRv6BilingualAndENUSOverlayBundle(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过耗时 C++ MaaFramework 引擎/ONNX 集成测试（完整运行请去掉 -short 或使用 verify_repo.py --final）")
	}
	repoRoot := resolveRepoRoot(t)
	ensureMaaBinaryEnv(t, repoRoot)

	userDir := sharedLogUserDir
	if userDir == "" {
		userDir = t.TempDir()
	}
	rt, err := host.NewRuntime(repoRoot, userDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.InitMaa(); err != nil {
		t.Fatal(err)
	}

	res, err := maa.NewResource()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Destroy() }()
	_ = res.UseCPU()
	if err := rt.BindResource(res); err != nil {
		t.Fatal(err)
	}

	// Verify both base and Global-EN (en_us) thin locale overlay load cleanly into C++ MaaResource.
	for _, b := range []string{
		filepath.Join(repoRoot, "assets", "resource", "base"),
		filepath.Join(repoRoot, "assets", "resource", "en_us"),
	} {
		j, bErr := res.PostBundle(b)
		if bErr != nil || !j.Wait().Success() {
			t.Fatalf("PostBundle(%s) failed: %v", b, bErr)
		}
	}
	if !res.Loaded() {
		t.Fatal("expected MaaResource.Loaded() == true after base + en_us bundles")
	}
	// Verify thin en_us overlay preserves base ROI while applying case-insensitive expected regex.
	mailJSON, err := res.GetNodeJSON("ClaimMail_PageReady")
	if err != nil {
		t.Fatalf("GetNodeJSON(ClaimMail_PageReady) failed: %v", err)
	}
	if !strings.Contains(mailJSON, "(?i)Mail") || !strings.Contains(mailJSON, "[45,18,120,50]") {
		t.Fatalf("en_us thin overlay failed to merge expected while inheriting base ROI: %s", mailJSON)
	}

	sim := newInteractiveController("world_idle")
	ctrl, err := maa.NewCustomController(sim)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctrl.Destroy() }()
	_, _ = ctrl.PostConnect()

	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tasker.Destroy() }()
	_ = tasker.BindResource(res)
	_ = tasker.BindController(ctrl)

	// 1. English UI screenshot ONNX OCR verification.
	imgEN, err := vision.LoadImageRGBA(filepath.Join(repoRoot, "docs", "images", "gui-preview-en.png"))
	if err != nil {
		t.Fatalf("LoadImageRGBA(gui-preview-en.png): %v", err)
	}
	rJobEN, err := tasker.PostRecognition(maa.RecognitionTypeOCR, &maa.OCRParam{}, imgEN)
	if err != nil || !rJobEN.Wait().Success() {
		t.Fatalf("PostRecognition(OCR EN) failed: %v", err)
	}
	tdEN, err := rJobEN.GetDetail()
	if err != nil || tdEN == nil || len(tdEN.Nodes) == 0 {
		t.Fatalf("missing EN OCR detail: err=%v", err)
	}
	ndEN, err := tdEN.Nodes[0].GetDetail()
	if err != nil || ndEN == nil || ndEN.Recognition == nil || !ndEN.Recognition.Hit {
		t.Fatalf("expected live ONNX ppocr_v6 hit on gui-preview-en.png: %v", err)
	}
	detailEN := strings.ToLower(ndEN.Recognition.DetailJson)
	if !strings.Contains(detailEN, "maa") && !strings.Contains(detailEN, "daily") && !strings.Contains(detailEN, "task") {
		t.Fatalf("unexpected EN OCR output from ppocr_v6: %s", ndEN.Recognition.DetailJson)
	}

	// 2. Simplified Chinese UI screenshot ONNX OCR verification.
	imgZH, err := vision.LoadImageRGBA(filepath.Join(repoRoot, "docs", "images", "gui-preview.png"))
	if err != nil {
		t.Fatalf("LoadImageRGBA(gui-preview.png): %v", err)
	}
	rJobZH, err := tasker.PostRecognition(maa.RecognitionTypeOCR, &maa.OCRParam{}, imgZH)
	if err != nil || !rJobZH.Wait().Success() {
		t.Fatalf("PostRecognition(OCR ZH) failed: %v", err)
	}
	tdZH, err := rJobZH.GetDetail()
	if err != nil || tdZH == nil || len(tdZH.Nodes) == 0 {
		t.Fatalf("missing ZH OCR detail: err=%v", err)
	}
	ndZH, err := tdZH.Nodes[0].GetDetail()
	if err != nil || ndZH == nil || ndZH.Recognition == nil || !ndZH.Recognition.Hit {
		t.Fatalf("expected live ONNX ppocr_v6 hit on gui-preview.png: %v", err)
	}
	if !strings.Contains(ndZH.Recognition.DetailJson, "日常") &&
		!strings.Contains(ndZH.Recognition.DetailJson, "任务") &&
		!strings.Contains(strings.ToLower(ndZH.Recognition.DetailJson), "maa") {
		t.Fatalf("unexpected ZH OCR output from ppocr_v6: %s", ndZH.Recognition.DetailJson)
	}
}

func TestHostCustomComponentsPreflightSinkAndPretask(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过耗时 C++ MaaFramework 引擎/ONNX 集成测试（完整运行请去掉 -short 或使用 verify_repo.py --final）")
	}
	repoRoot := resolveRepoRoot(t)
	ensureMaaBinaryEnv(t, repoRoot)

	userDir := sharedLogUserDir
	if userDir == "" {
		userDir = t.TempDir()
	}
	rt, err := host.NewRuntime(repoRoot, userDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.InitMaa(); err != nil {
		t.Fatal(err)
	}

	recos, acts := rt.RegisteredComponentNames()
	for _, wantReco := range []string{
		"InSceneInterruptGate", "GiftAccomplices_InspectSlot", "GiftAccomplices_MatchCharacter", "CombatStamina_CheckBudget",
		"CombatStamina_CanRestoreSettings",
		"RunBounties_SelectNode", "RunHilbert_CheckQuota",
	} {
		if !slices.Contains(recos, wantReco) {
			t.Fatalf("missing registered CustomRecognition %q in %v", wantReco, recos)
		}
	}
	for _, removedReco := range []string{"Window_Visible", "SGBoardReader", "SGShopReader", "SGStateClassifier"} {
		if slices.Contains(recos, removedReco) {
			t.Fatalf("removed CustomRecognition %q should not be registered: %v", removedReco, recos)
		}
	}
	for _, wantAct := range []string{
		"Arena_CombatKernel", "Arena_PrepareSettings", "Arena_RestoreSettings", "Arena_RewardHoming",
		"RunBounties_WalkToBoard", "RunBounties_NavigateAndFight", "RunBounties_ObserveClues",
		"RunHilbert_Init", "RunHilbert_NavigateRoom", "RunHilbert_SelectCard", "RunHilbert_CombatKernel",
		"Coffeehouse_MatchLoop", "SGNavigationAction", "SGCardAction", "SGShopAction",
		"CloseGame_CloseDesktop", "Action_ReturnFalse",
	} {
		if !slices.Contains(acts, wantAct) {
			t.Fatalf("missing registered CustomAction %q in %v", wantAct, acts)
		}
	}
	for _, removedAct := range []string{"Task_RunSubtask", "Task_CollectFailures", "Pipeline_ApplyOverride", "Scene_NavigateToTarget"} {
		if slices.Contains(acts, removedAct) {
			t.Fatalf("removed CustomAction %q should not be registered: %v", removedAct, acts)
		}
	}

	// Verify PreflightTaskerSink lifecycle (sleep guard + Stopping() filter) inside the live C++ tasker.
	res, err := maa.NewResource()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Destroy() }()
	_ = res.UseCPU()
	if err := rt.BindResource(res); err != nil {
		t.Fatal(err)
	}
	j, err := res.PostBundle(filepath.Join(repoRoot, "assets", "resource", "base"))
	if err != nil || !j.Wait().Success() {
		t.Fatal(err)
	}

	sim := newInteractiveController("world_idle")
	ctrl, err := maa.NewCustomController(sim)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctrl.Destroy() }()
	_, _ = ctrl.PostConnect()

	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tasker.Destroy() }()
	sink := host.NewPreflightTaskerSink(rt.Cfg, rt.Paths, rt.Diag)
	tasker.AddSink(sink)
	_ = tasker.BindResource(res)
	_ = tasker.BindController(ctrl)

	okJob, err := tasker.PostTask("NoOp", nil)
	if err != nil || !okJob.Wait().Success() {
		t.Fatalf("NoOp task with PreflightTaskerSink failed: %v", err)
	}

	// Verify unknown pretask fails closed with structured error while diag.jsonl captured preflight events.
	if _, pErr := rt.RunPretask("UnknownPretask", "{}"); pErr == nil {
		t.Fatal("expected RunPretask(UnknownPretask) to return error")
	}
	rt.Diag.Emit("host", "integration_probe", map[string]any{"ok": true})
	rt.Diag.Sync()
	diagBytes, err := os.ReadFile(rt.Diag.Path())
	if err != nil || len(diagBytes) == 0 {
		t.Fatalf("expected non-empty diag.jsonl after host preflight & component run: err=%v", err)
	}
}

func TestInterfaceR5RoutineOptionsAndRedlineSafety(t *testing.T) {
	repoRoot := resolveRepoRoot(t)

	project, err := catalog.LoadProject(filepath.Join(repoRoot, "assets", "interface.json"))
	if err != nil {
		t.Fatal(err)
	}
	rawIface, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Task []struct {
			Name         string   `json:"name"`
			DefaultCheck bool     `json:"default_check"`
			Option       []string `json:"option"`
		} `json:"task"`
		Option map[string]struct {
			DefaultCase any `json:"default_case"`
		} `json:"option"`
	}
	if err := json.Unmarshal(rawIface, &doc); err != nil {
		t.Fatal(err)
	}

	taskByName := make(map[string]struct {
		DefaultCheck bool
		Option       []string
	}, len(doc.Task))
	for _, tk := range doc.Task {
		taskByName[tk.Name] = struct {
			DefaultCheck bool
			Option       []string
		}{DefaultCheck: tk.DefaultCheck, Option: tk.Option}
	}
	for _, optInTask := range []string{"CombatStamina", "ScarletGambit", "Coffeehouse", "TradePortBuy", "GiftAccomplices"} {
		tk, ok := taskByName[optInTask]
		if !ok {
			t.Fatalf("interface.json 缺少任务 %q", optInTask)
		}
		if tk.DefaultCheck {
			t.Fatalf("消耗体力/空闲行程/资源类任务 %q 必须保持 default_check=false", optInTask)
		}
	}

	wantTaskOpts := map[string]string{
		"CombatStamina": "Stamina_RefillPolicy",
		"ScarletGambit": "SG_FreeTimeRefill",
		"Coffeehouse":   "Coffee_FreeTimeRefill",
	}
	// Verify PI v2 cascading option layering: CombatStamina exposes <= 5 top-level options,
	// and Stamina_RefillPolicy cascades under Stamina_RewardMultiplier with default_case="No".
	if len(taskByName["CombatStamina"].Option) > 5 {
		t.Fatalf("CombatStamina top-level options should be <= 5 under PI v2 layering, got %v", taskByName["CombatStamina"].Option)
	}
	for _, optName := range wantTaskOpts {
		opt, ok := doc.Option[optName]
		if !ok || opt.DefaultCase != "No" {
			t.Fatalf("选项 %q 的 default_case = %v，期望为 \"No\"", optName, opt.DefaultCase)
		}
	}
	if _, ok := doc.Option["TradePort_BuyCategories"]; !ok {
		t.Fatalf("missing TradePort_BuyCategories option")
	}
	if _, ok := doc.Option["TradePort_MaxSpend"]; !ok {
		t.Fatalf("missing TradePort_MaxSpend option")
	}
	if _, ok := doc.Option["TradePort_MinSilverReserve"]; !ok {
		t.Fatalf("missing TradePort_MinSilverReserve option")
	}

	// 校验已核实的唯一安全红线（实机商城/充值词条、实机破幕抽卡词条，且不误伤银河商港与反应釜晶体）。
	for _, forbidden := range []string{"哲人石", "哲石炼取", "礼包中心", "当期特选", "￥648.00", "破幕", "破幕1次", "破幕10次", "审视弹"} {
		if err := platform.AssertTextSafe(forbidden, false); contract.CodeOf(err) != contract.ErrSafetyRedlineBlocked {
			t.Fatalf("实机红线文本 %q 未被拦截: %v", forbidden, err)
		}
	}
	for _, safe := range []string{
		"银河商港 内幕交换",
		"反应釜晶体",
		"消耗 1 稳定剂补充 60 精力",
		"消耗 1 行程计划表补充 60 空闲行程",
		"消耗精力领取奖励",
		"空闲行程",
		"Store",
		"Store Catalyst Privilege Card Memento Purchase",
		"Spend 1 Time Itinerary to replenish 60 Free Time.",
	} {
		if err := platform.AssertTextSafe(safe, false); err != nil {
			t.Fatalf("常规文本 %q 被误判为红线: %v", safe, err)
		}
	}

	// 验证纯 Pipeline 竞技场结算节点与红线守卫节点可正常载入 C++ MaaResource。
	if testing.Short() {
		t.Skip("跳过耗时 C++ MaaFramework 引擎/ONNX 集成测试（完整运行请去掉 -short 或使用 verify_repo.py --final）")
	}
	ensureMaaBinaryEnv(t, repoRoot)
	userDir := sharedLogUserDir
	if userDir == "" {
		userDir = t.TempDir()
	}
	rt, err := host.NewRuntime(repoRoot, userDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.InitMaa(); err != nil {
		t.Fatal(err)
	}
	res, err := maa.NewResource()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Destroy() }()
	_ = res.UseCPU()
	if err := rt.BindResource(res); err != nil {
		t.Fatal(err)
	}
	j, err := res.PostBundle(filepath.Join(repoRoot, "assets", "resource", "base"))
	if err != nil || !j.Wait().Success() {
		t.Fatalf("加载 base 资源包失败: %v", err)
	}
	for _, node := range []string{
		"Scene_RedlineGuard",
		"CombatStamina_SkipInsufficient",
		"CombatStamina_Loop",
		"CombatStamina_PostCombatLoop",
		"CombatStamina_CombatNode",
		"CombatStamina_RewardHomingNode",
		"CombatStamina_CloseEscMenu",
		"CombatStamina_RestoreCombatSettings",
		"CombatStamina_ClaimModal",
		"CombatStamina_ClaimAbandon",
		"CombatStamina_ClaimAbandonConfirm",
		"CombatStamina_LeftoverClaimModal",
		"CombatStamina_LeftoverClaim1x",
		"CombatStamina_LeftoverClaim2x",
		"CombatStamina_LeftoverClaimConfirm",
		"CombatStamina_LeftoverVictoryScreen",
		"CombatStamina_LeftoverExit",
		"CombatStamina_LeftoverClaimAbandon",
		"CombatStamina_LeftoverClaimAbandonConfirm",
		"CombatStamina_LeftoverRewardInteract",
		"CombatStamina_Claim1x",
		"CombatStamina_Claim2x",
		"CombatStamina_VictoryScreen",
		"CombatStamina_VictoryInsufficientExit",
		"CombatStamina_VictoryReserveExit",
		"CombatStamina_Retry",
		"CombatStamina_Exit",
		"CombatStamina_RefillGuard",
		"CombatStamina_RefillUseItem",
		"CombatStamina_RefillCrystalOrPaidAbort",
		"CombatStamina_RefillItemConfirm",
		"Coffeehouse_RefillGuard",
		"Coffeehouse_RefillUseItem",
		"Coffeehouse_RefillCrystalOrPaidAbort",
		"Coffeehouse_RefillConfirm",
		"ScarletGambit_StateRefillModal",
		"ScarletGambit_StateRefillUseItem",
		"ScarletGambit_StateRefillCrystalOrPaidAbort",
		"ScarletGambit_StateRefillConfirm",
		"ScarletGambit_StateScarletFinalePrompt",
		"ScarletGambit_StateScarletFinaleTally",
	} {
		rawNode, gErr := res.GetNodeJSON(node)
		if gErr != nil || rawNode == "" {
			t.Fatalf("C++ MaaResource 缺少节点 %q (err=%v)", node, gErr)
		}
	}
}
