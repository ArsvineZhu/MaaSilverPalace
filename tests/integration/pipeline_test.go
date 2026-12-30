package integration_test

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

var sharedLogUserDir string

func TestMain(m *testing.M) {
	_ = os.Setenv("MAASP_DISABLE_OS_INPUT", "1")
	dir, err := os.MkdirTemp("", "maasp-integration-*")
	if err == nil {
		sharedLogUserDir = dir
	}
	code := m.Run()
	host.ReleaseMaa()
	if sharedLogUserDir != "" {
		_ = os.RemoveAll(sharedLogUserDir)
	}
	os.Exit(code)
}

func resolveRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func ensureMaaBinaryEnv(t *testing.T, repoRoot string) {
	t.Helper()
	if os.Getenv("MAAFW_BINARY_PATH") != "" {
		return
	}
	for _, cand := range []string{
		filepath.Join(repoRoot, ".toolchains", "maafw-linux-x86_64"),
		filepath.Join(filepath.Dir(repoRoot), ".toolchains", "maafw-linux-x86_64"),
		filepath.Join(repoRoot, "install", "maafw"),
	} {
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			t.Setenv("MAAFW_BINARY_PATH", cand)
			return
		}
	}
	t.Skip("MaaFramework C++ shared libraries not staged; set MAAFW_BINARY_PATH to run live C++ integration tests")
}

type clickTransition struct {
	fromStates []string
	x0, x1     int32
	y0, y1     int32
	nextState  string
}

var homeStates = []string{
	"mail", "estate", "events", "pass_page", "todo_roam",
	"trials_ready", "trials_daily_prep", "trial_pin", "trial_arena_outside",
	"city_trends", "affairs", "sg_pin", "cf_pin",
	"bounty_records", "accomplices", "trade_port",
}

var sceneClickRules = []clickTransition{
	{homeStates, 1160, 1195, 25, 60, "world_idle"},
	{[]string{"newspaper_board"}, 1215, 1245, 25, 55, "esc_p2"},
	{[]string{"sg_lobby"}, 1215, 1245, 25, 55, "world_idle"},
	{[]string{"coffee_lobby"}, 1215, 1245, 25, 55, "cf_exit_confirm"},
	{[]string{"cf_exit_confirm"}, 730, 775, 405, 445, "world_idle"},
	{[]string{"esc_p1"}, 925, 965, 195, 235, "mail"},
	{[]string{"esc_p1"}, 860, 950, 345, 425, "estate"},
	{[]string{"esc_p1"}, 200, 360, 260, 350, "events"},
	{[]string{"esc_p1"}, 925, 1035, 265, 345, "pass_page"},
	{[]string{"esc_p1"}, 245, 320, 375, 415, "city_trends"},
	{[]string{"esc_p1"}, 350, 395, 285, 325, "todo_roam"},
	{[]string{"esc_p1"}, 1105, 1145, 335, 375, "esc_p2"},
	{[]string{"esc_p2"}, 280, 340, 300, 345, "bounty_records"},
	{[]string{"esc_p2"}, 620, 680, 360, 410, "newspaper_board"},
	{[]string{"esc_p1"}, 450, 510, 360, 410, "accomplices"},
	{[]string{"esc_p1"}, 955, 1005, 365, 410, "trade_port"},
	{[]string{"todo_roam"}, 350, 500, 130, 185, "trials_ready"},
	{[]string{"trials_ready"}, 170, 330, 135, 180, "todo_roam"},
	{[]string{"trials_ready"}, 180, 330, 260, 315, "trials_daily_prep"},
	{[]string{"trials_daily_prep"}, 1055, 1115, 285, 325, "trial_pin"},
	{[]string{"trial_pin"}, 1045, 1125, 635, 675, "trial_arena_outside"},
	{[]string{"city_trends"}, 620, 660, 245, 285, "affairs"},
	{[]string{"city_trends", "affairs"}, 485, 565, 375, 435, "sg_pin"},
	{[]string{"city_trends", "affairs"}, 100, 140, 380, 420, "cf_pin"},
	{[]string{"sg_pin"}, 1055, 1095, 635, 675, "sg_walk"},
	{[]string{"cf_pin"}, 1055, 1095, 635, 675, "cf_walk"},
	{[]string{"cf_rules_modal"}, 885, 925, 205, 245, "coffee_lobby"},
}

type interactiveController struct {
	mu     sync.Mutex
	state  string
	frames map[string]*image.RGBA
}

func newInteractiveController(initial string) *interactiveController {
	return &interactiveController{state: initial, frames: make(map[string]*image.RGBA)}
}

func (c *interactiveController) getState() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *interactiveController) setState(st string) {
	c.mu.Lock()
	c.state = st
	c.mu.Unlock()
}

func (c *interactiveController) onPoint(x, y int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, rule := range sceneClickRules {
		if slices.Contains(rule.fromStates, c.state) && x >= rule.x0 && x <= rule.x1 && y >= rule.y0 && y <= rule.y1 {
			c.state = rule.nextState
			return
		}
	}
}

func (c *interactiveController) onKey(vk int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case vk == 27 && (c.state == "world_idle" || c.state == "esc_p1" || c.state == "esc_p2"):
		if c.state == "world_idle" {
			c.state = "esc_p1"
		} else {
			c.state = "world_idle"
		}
	case vk == 113 && c.state == "world_idle":
		c.state = "todo_roam"
	case vk == 70 && (c.state == "sg_prompt" || c.state == "cf_prompt"):
		if c.state == "sg_prompt" {
			c.state = "sg_lobby"
		} else {
			c.state = "cf_rules_modal"
		}
	case vk == 87 && (c.state == "sg_walk" || c.state == "cf_walk"):
		if c.state == "sg_walk" {
			c.state = "sg_prompt"
		} else {
			c.state = "cf_prompt"
		}
	}
}

func (c *interactiveController) Connect() bool                          { return true }
func (c *interactiveController) Connected() bool                        { return true }
func (c *interactiveController) RequestUUID() (string, bool)            { return "maasp-sim-ctrl", true }
func (c *interactiveController) GetFeature() maa.ControllerFeature      { return maa.ControllerFeatureNone }
func (c *interactiveController) StartApp(_ string) bool                 { return true }
func (c *interactiveController) StopApp(_ string) bool                  { return true }
func (c *interactiveController) Click(x, y int32) bool                  { c.onPoint(x, y); return true }
func (c *interactiveController) Swipe(_, _, x2, y2, _ int32) bool       { c.onPoint(x2, y2); return true }
func (c *interactiveController) TouchDown(_, x, y, _ int32) bool        { c.onPoint(x, y); return true }
func (c *interactiveController) TouchMove(_, _, _, _ int32) bool        { return true }
func (c *interactiveController) TouchUp(_ int32) bool                   { return true }
func (c *interactiveController) ClickKey(vk int32) bool                 { c.onKey(vk); return true }
func (c *interactiveController) InputText(_ string) bool                { return true }
func (c *interactiveController) KeyDown(vk int32) bool                  { c.onKey(vk); return true }
func (c *interactiveController) KeyUp(_ int32) bool                     { return true }
func (c *interactiveController) Scroll(_, _ int32) bool                 { return true }
func (c *interactiveController) RelativeMove(_, _ int32) bool           { return true }
func (c *interactiveController) Shell(_ string, _ int64) (string, bool) { return "", true }
func (c *interactiveController) Inactive() bool                         { return true }
func (c *interactiveController) GetInfo() (string, bool)                { return "{}", true }
func (c *interactiveController) Screencap() (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if img, ok := c.frames[c.state]; ok {
		return img, true
	}
	var stateHash uint32 = 2166136261
	for i := 0; i < len(c.state); i++ {
		stateHash = (stateHash ^ uint32(c.state[i])) * 16777619
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			cell := uint32((x/8)*13 + (y/8)*29)
			shift := (cell ^ stateHash) % 24
			bucket := ((stateHash >> shift) ^ cell) & 7
			shade := uint8(136 + bucket*16)
			img.SetRGBA(x, y, color.RGBA{R: shade, G: shade, B: min(shade+2, 255), A: 255})
		}
	}
	c.frames[c.state] = img
	return img, true
}

type sceneMatchReco struct{ ctrl *interactiveController }

type sceneMatchParam struct {
	States []string `json:"states"`
	Box    [4]int   `json:"box"`
}

func (r *sceneMatchReco) Run(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	p := sceneMatchParam{Box: [4]int{80, 30, 40, 20}}
	if arg != nil && arg.CustomRecognitionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomRecognitionParam), &p)
	}
	cur := r.ctrl.getState()
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{p.Box[0], p.Box[1], p.Box[2], p.Box[3]},
		Detail: `{"state":"` + cur + `"}`,
	}, slices.Contains(p.States, cur)
}

var nodeStates = map[string][]string{
	"Scene_RedlineGuard":                  {},
	"Interface_InScene_Interrupts":        {},
	"Scene_AnyEnterWorld":                 {"world_idle"},
	"Wait_LoadingExit":                    {},
	"StartGame_ClickMonthlyCard":          {},
	"StartGame_ClickToStart":              {},
	"StartGame_TitleIdleWake":             {},
	"StartGame_DismissOverlay":            {},
	"GameBoot_MonthlyCardInterrupt":       {},
	"Scene_InMainWorld":                   {"world_idle"},
	"Scene_InMenu":                        {"esc_p1"},
	"ClaimPass_ChroniclesReady":           {"pass_page"},
	"ClaimPass_RewardsReady":              {"pass_page"},
	"ClaimPass_ClickClaimAllSafe":         {},
	"ClaimPass_ClickClaimAllSafeRewards":  {},
	"ClaimEvents_Check14DayActive":        {"events"},
	"ClaimEvents_Tab14Day":                {},
	"ClaimEvents_Claim14Day":              {},
	"ClaimEvents_TabOpening":              {},
	"ClaimEvents_ClaimOpening":            {},
	"Popup_Dismiss":                       {},
	"Scene_Page1Ready":                    {"esc_p1"},
	"__ScenePrivateMenuPage2Ready":        {"esc_p2"},
	"__ScenePrivateNextMenuPage":          {"esc_p1"},
	"__ScenePrivatePreviousMenuPage":      {"esc_p2"},
	"__ScenePrivatePressEscInWorld":       {"world_idle"},
	"__ScenePrivateOpenTodo":              {"esc_p1"},
	"__ScenePrivateTodoReady":             {"todo_roam", "trials_ready"},
	"__ScenePrivateExitMenuToWorld":       {"esc_p1", "esc_p2"},
	"__ScenePrivateReturnHome":            homeStates,
	"ScarletGambit_LobbyReached":          {"sg_lobby"},
	"ScarletGambit_ClickExitX":            {"sg_lobby"},
	"ScarletGambit_MenuClickCityTrends":   {"esc_p1"},
	"ScarletGambit_TrendsClickAffairs":    {"city_trends"},
	"ScarletGambit_AffairsClickSG":        {"affairs"},
	"ScarletGambit_MapPinFastTravel":      {"sg_pin"},
	"ScarletGambit_WalkToTable":           {"sg_walk"},
	"ScarletGambit_InteractPrompt":        {"sg_prompt"},
	"Coffeehouse_LobbyReached":            {"coffee_lobby"},
	"Coffeehouse_ClickExitX":              {"coffee_lobby"},
	"Coffeehouse_ConfirmExit":             {"cf_exit_confirm"},
	"Coffeehouse_SettlementExit":          {},
	"Coffeehouse_DismissRulesModal":       {"cf_rules_modal"},
	"Coffeehouse_MenuClickCityTrends":     {"esc_p1"},
	"Coffeehouse_TrendsClickAffairs":      {"city_trends"},
	"Coffeehouse_AffairsClickCoffeehouse": {"affairs"},
	"Coffeehouse_MapPinFastTravel":        {"cf_pin"},
	"Coffeehouse_WalkToCounter":           {"cf_walk"},
	"Coffeehouse_InteractPrompt":          {"cf_prompt"},
	"CombatStamina_SwitchToTrialsTab":     {"todo_roam"},
	"CombatStamina_TrialsReady":           {"trials_ready", "trials_daily_prep"},
	"CombatStamina_CatDailyPrep":          {"trials_ready"},
	"CombatStamina_DailyPrepReady":        {"trials_daily_prep"},
	"CombatStamina_StageAutoDefault":      {"trials_daily_prep"},
	"CombatStamina_RefillGuard":           {},
	"CombatStamina_MapPinFastTravel":      {"trial_pin"},
	"CombatStamina_WeeklyEnterTrial":      {},
	"CombatStamina_RestoreCombatSettings": {"world_idle"},
	"ClaimMail_EnterFromMenu":             {"esc_p1"},
	"ClaimMail_PageReady":                 {"mail"},
	"ClaimMail_ClickClaimAll":             {},
	"ClaimEstate_EnterFromMenu":           {"esc_p1"},
	"ClaimEstate_DismissTutorialConfirm":  {},
	"ClaimEstate_PageReady":               {"estate"},
	"ClaimEstate_ClickNormalIncome":       {},
	"ClaimEstate_AssistDispatchEntry":     {},
	"ClaimEstate_AssistOneClick":          {},
	"ClaimEstate_AssistStillOverview":     {},
	"ClaimEstate_StagePlanEntry":          {},
	"ClaimEstate_StagePlanToastGuard":     {},
	"ClaimEstate_StagePlanStillOverview":  {},
	"ClaimEstate_StagePlanClaim":          {},
	"ClaimTodo_SwitchToRoamTab":           {"trials_ready"},
	"ClaimTodo_RoamReady":                 {"todo_roam"},
	"ClaimTodo_WorldReady":                {"world_idle"},
	"ClaimTodo_ClaimTaskRow":              {},
	"ClaimPass_EnterFromMenu":             {"esc_p1"},
	"ClaimPass_PageReady":                 {"pass_page"},
	"ClaimEvents_EnterFromMenu":           {"esc_p1"},
	"ClaimEvents_PageReady":               {"events"},
	"RunBounties_ClickEscTile":            {"esc_p2"},
	"RunBounties_RecordsReady":            {"bounty_records"},
	"PublishNewspaper_ClickEscTile":       {"esc_p2"},
	"PublishNewspaper_BoardReady":         {"newspaper_board"},
	"GiftAccomplices_ClickEscTile":        {"esc_p1"},
	"GiftAccomplices_AccomplicesReady":    {"accomplices"},
	"ClaimMilestones_ExpClickTile":        {"esc_p2"},
	"ClaimMilestones_StagePlanClickTile":  {"esc_p1"},
	"ClaimMilestones_AchClickTile":        {"esc_p2"},
	"TradePortBuy_ClickEscTile":           {"esc_p1"},
	"TradePortBuy_PageReady":              {"trade_port"},
}

var customBoxes = map[string][4]int{
	"__ScenePrivateOpenTodo":              {360, 310, 30, 18},
	"ScarletGambit_MenuClickCityTrends":   {265, 385, 35, 20},
	"ScarletGambit_TrendsClickAffairs":    {625, 255, 30, 20},
	"ScarletGambit_AffairsClickSG":        {495, 505, 50, 20},
	"ScarletGambit_MapPinFastTravel":      {1060, 645, 30, 20},
	"Coffeehouse_MenuClickCityTrends":     {265, 385, 35, 20},
	"Coffeehouse_TrendsClickAffairs":      {625, 255, 30, 20},
	"Coffeehouse_AffairsClickCoffeehouse": {105, 500, 30, 20},
	"Coffeehouse_MapPinFastTravel":        {1060, 645, 30, 20},
	"Coffeehouse_ConfirmExit":             {735, 415, 35, 20},
	"CombatStamina_SwitchToTrialsTab":     {410, 146, 30, 20},
	"CombatStamina_CatDailyPrep":          {220, 275, 40, 20},
	"CombatStamina_StageAutoDefault":      {1065, 295, 40, 20},
	"CombatStamina_MapPinFastTravel":      {1060, 645, 30, 20},
	"ClaimMail_EnterFromMenu":             {930, 205, 30, 20},
	"ClaimEstate_EnterFromMenu":           {900, 380, 30, 20},
	"ClaimTodo_SwitchToRoamTab":           {245, 152, 30, 20},
	"ClaimPass_EnterFromMenu":             {970, 300, 30, 20},
	"ClaimEvents_EnterFromMenu":           {275, 300, 30, 20},
	"RunBounties_ClickEscTile":            {298, 320, 30, 20},
	"PublishNewspaper_ClickEscTile":       {640, 380, 30, 20},
	"GiftAccomplices_ClickEscTile":        {475, 380, 30, 20},
	"TradePortBuy_ClickEscTile":           {965, 375, 30, 20},
}

func buildFastOverrides(allNodes []string, entry, stopReady string) map[string]map[string]any {
	ov := make(map[string]map[string]any, len(allNodes))
	for _, n := range allNodes {
		ov[n] = map[string]any{
			"pre_delay":         0,
			"post_delay":        0,
			"pre_wait_freezes":  0,
			"post_wait_freezes": 0,
			"rate_limit":        10,
		}
	}
	for name, states := range nodeStates {
		box, ok := customBoxes[name]
		if !ok {
			box = [4]int{80, 30, 40, 20}
		}
		ov[name] = map[string]any{
			"recognition": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_recognition":       "TestSceneMatch",
					"custom_recognition_param": sceneMatchParam{States: states, Box: box},
				},
			},
			"pre_delay":         0,
			"post_delay":        0,
			"pre_wait_freezes":  0,
			"post_wait_freezes": 0,
			"rate_limit":        10,
		}
	}
	// The simulated HUD has no game text or settings screen. Model the restore
	// recognition through scene state and leave task routing to MaaFramework.
	ov["CombatStamina_RestoreCombatSettings"]["action"] = map[string]any{"type": "DoNothing"}
	if stopReady != "" {
		ov[stopReady]["next"] = []string{}
	}
	if entry != "" {
		if existing, ok := ov[entry]; ok {
			existing["rate_limit"] = 10
			existing["timeout"] = 5000
		} else {
			ov[entry] = map[string]any{"rate_limit": 10, "timeout": 5000}
		}
	}
	return ov
}

func executedActions(t *testing.T, job *maa.TaskJob) []string {
	t.Helper()
	td, err := job.GetDetail()
	if err != nil || td == nil {
		return nil
	}
	var names []string
	for _, nr := range td.Nodes {
		nd, dErr := nr.GetDetail()
		if dErr == nil && nd != nil && nd.Action != nil && nd.Action.Success {
			names = append(names, nd.Name)
		}
	}
	return names
}

func TestLiveMaaFrameworkCPPEngineAllChainsAndMultiDomainEndToEnd(t *testing.T) {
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
		t.Fatalf("host.NewRuntime failed: %v", err)
	}
	defer rt.Close()
	if err := rt.InitMaa(); err != nil {
		t.Fatalf("rt.InitMaa() failed: %v", err)
	}

	res, err := maa.NewResource()
	if err != nil {
		t.Fatalf("maa.NewResource: %v", err)
	}
	defer func() { _ = res.Destroy() }()
	_ = res.UseCPU()
	if err := rt.BindResource(res); err != nil {
		t.Fatalf("rt.BindResource: %v", err)
	}
	for _, b := range []string{
		filepath.Join(repoRoot, "assets", "resource", "base"),
	} {
		j, bErr := res.PostBundle(b)
		if bErr != nil || !j.Wait().Success() {
			t.Fatalf("PostBundle(%s) failed: %v", b, bErr)
		}
	}

	sim := newInteractiveController("world_idle")
	ctrl, err := maa.NewCustomController(sim)
	if err != nil {
		t.Fatalf("maa.NewCustomController: %v", err)
	}
	defer func() { _ = ctrl.Destroy() }()
	if cj, cErr := ctrl.PostConnect(); cErr != nil || !cj.Wait().Success() {
		t.Fatalf("ctrl.PostConnect failed: %v", cErr)
	}
	if err := res.RegisterCustomRecognition("TestSceneMatch", &sceneMatchReco{ctrl: sim}); err != nil {
		t.Fatal(err)
	}

	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tasker.Destroy() }()
	_ = tasker.BindResource(res)
	_ = tasker.BindController(ctrl)
	allNodes, _ := res.GetNodeList()

	chainCases := []struct {
		entry       string
		initState   string
		doneState   string
		expectedHit string
		stopReady   string
	}{
		{"Interface_Scene_MainWorld", "mail", "world_idle", "__ScenePrivateReturnHome", ""},
		{"Interface_Scene_EscMenuPage1", "world_idle", "esc_p1", "__ScenePrivatePressEscInWorld", ""},
		{"Scene_GotoScarletGambit", "world_idle", "sg_lobby", "ScarletGambit_MapPinFastTravel", ""},
		{"Scene_ExitScarletGambit", "sg_lobby", "world_idle", "ScarletGambit_ClickExitX", ""},
		{"Scene_GotoCoffeehouse", "world_idle", "coffee_lobby", "Coffeehouse_MapPinFastTravel", ""},
		{"Scene_ExitCoffeehouse", "coffee_lobby", "world_idle", "Coffeehouse_ConfirmExit", ""},
		{"CombatStamina_EnterTrialsLoop", "world_idle", "trials_ready", "CombatStamina_SwitchToTrialsTab", "CombatStamina_TrialsReady"},
		{"CombatStamina_ReturnWorld", "trials_ready", "world_idle", "__ScenePrivateReturnHome", ""},
		{"ClaimMail_Loop", "world_idle", "mail", "ClaimMail_EnterFromMenu", "ClaimMail_PageReady"},
		{"ClaimEstate_Loop", "world_idle", "estate", "ClaimEstate_EnterFromMenu", "ClaimEstate_PageReady"},
		{"ClaimTodo_Loop", "trials_ready", "todo_roam", "ClaimTodo_SwitchToRoamTab", "ClaimTodo_RoamReady"},
		{"ClaimPass_Loop", "world_idle", "pass_page", "ClaimPass_EnterFromMenu", "ClaimPass_PageReady"},
		{"ClaimEvents_Loop", "world_idle", "events", "ClaimEvents_EnterFromMenu", "ClaimEvents_PageReady"},
		{"RunBounties_ReturnWorld", "mail", "world_idle", "__ScenePrivateReturnHome", ""},
		{"RunHilbert_ReturnWorld", "estate", "world_idle", "__ScenePrivateReturnHome", ""},
	}

	// 验证大世界近处交互提示优先于地图快速移动。
	for _, localCase := range []struct {
		entry      string
		promptSt   string
		doneSt     string
		expectNode string
	}{
		{"Scene_GotoCoffeehouse", "cf_prompt", "coffee_lobby", "Coffeehouse_InteractPrompt"},
		{"Scene_GotoScarletGambit", "sg_prompt", "sg_lobby", "ScarletGambit_InteractPrompt"},
	} {
		t.Run(localCase.entry+"_LocalPromptPriority", func(t *testing.T) {
			ov := buildFastOverrides(allNodes, localCase.entry, "")
			sim.setState(localCase.promptSt)
			jLocal, lErr := tasker.PostTask(localCase.entry, ov)
			if lErr != nil || !jLocal.Wait().Success() || sim.getState() != localCase.doneSt {
				t.Fatalf("local prompt %s failed: err=%v state=%s", localCase.entry, lErr, sim.getState())
			}
			if !slices.Contains(executedActions(t, jLocal), localCase.expectNode) {
				t.Fatalf("expected %s to run %s, got %v", localCase.entry, localCase.expectNode, executedActions(t, jLocal))
			}
		})
	}

	for _, tc := range chainCases {
		t.Run(tc.entry, func(t *testing.T) {
			ov := buildFastOverrides(allNodes, tc.entry, tc.stopReady)
			if tc.entry == "CombatStamina_ReturnWorld" {
				// Directly exercising the subflow: provide the normal caller continuation.
				ov[tc.entry]["anchor"] = map[string]string{"CombatStamina_ExitOutcome": "NoOp"}
			}

			// 1. 已处于目标状态时应立即完成，不触发多余跳转。
			sim.setState(tc.doneState)
			j0, err := tasker.PostTask(tc.entry, ov)
			if err != nil || !j0.Wait().Success() {
				t.Fatalf("already-at-goal %s failed: err=%v", tc.entry, err)
			}

			// 2. 纯声明式管线从初始状态推进至目标状态。
			sim.setState(tc.initState)
			j1, err := tasker.PostTask(tc.entry, ov)
			if err != nil || !j1.Wait().Success() || sim.getState() != tc.doneState || !slices.Contains(executedActions(t, j1), tc.expectedHit) {
				t.Fatalf("declarative pipeline %s failed: err=%v state=%s executed=%v", tc.entry, err, sim.getState(), executedActions(t, j1))
			}
		})
	}

	t.Run("CombatStamina_Abort", func(t *testing.T) {
		ov := buildFastOverrides(allNodes, "CombatStamina_Abort", "")
		sim.setState("trials_ready")
		job, err := tasker.PostTask("CombatStamina_Abort", ov)
		if err != nil {
			t.Fatal(err)
		}
		job.Wait()
		actions := executedActions(t, job)
		restore := slices.Index(actions, "CombatStamina_RestoreCombatSettings")
		if !job.Failure() || sim.getState() != "world_idle" || restore < 0 || slices.Contains(actions[restore+1:], "CombatStamina_RestoreCombatSettings") {
			t.Fatalf("abort must return to world, restore once and finish through the failure node: state=%s actions=%v", sim.getState(), actions)
		}
	})

	t.Run("CombatStamina_RestoreUnavailable", func(t *testing.T) {
		ov := buildFastOverrides(allNodes, "CombatStamina_ReturnWorld", "")
		ov["CombatStamina_ReturnWorld"]["anchor"] = map[string]string{"CombatStamina_ExitOutcome": "NoOp"}
		ov["CombatStamina_RestoreCombatSettings"]["recognition"] = map[string]any{
			"type":  "Custom",
			"param": map[string]any{"custom_recognition": "TestSceneMatch", "custom_recognition_param": sceneMatchParam{}},
		}
		ov["CombatStamina_WaitRestore"]["timeout"] = 200
		sim.setState("world_idle")
		job, err := tasker.PostTask("CombatStamina_ReturnWorld", ov)
		if err != nil {
			t.Fatal(err)
		}
		job.Wait()
		actions := executedActions(t, job)
		if !job.Failure() || !slices.Contains(actions, "CombatStamina_WaitRestore") || slices.Contains(actions, "CombatStamina_RestoreCombatSettings") || slices.Contains(actions, "Interface_Scene_MainWorld") {
			t.Fatalf("unsafe restore must end without reentering world navigation: actions=%v", actions)
		}
	})

	sim.setState("world_idle")
	fullOv := buildFastOverrides(allNodes, "", "")
	fullOv["CombatStamina_EnsureCamera"]["action"] = map[string]any{"type": "DoNothing"}
	// Model the arena's world HUD without opening actual game settings or calibrating a camera.
	for _, name := range []string{"CombatStamina_WorldReady", "CombatStamina_PrepareCombatSettings", "CombatStamina_SettingsClosed"} {
		fullOv[name]["recognition"] = map[string]any{
			"type":  "Custom",
			"param": map[string]any{"custom_recognition": "TestSceneMatch", "custom_recognition_param": sceneMatchParam{States: []string{"trial_arena_outside"}}},
		}
	}
	fullOv["CombatStamina_PrepareCombatSettings"]["action"] = map[string]any{"type": "DoNothing"}
	fullOv["CombatStamina_Loop"] = map[string]any{"next": []string{"CombatStamina_CombatNode"}}
	fullOv["CombatStamina_CombatNode"] = map[string]any{
		"recognition": map[string]any{"type": "DirectHit"},
		"action":      map[string]any{"type": "DoNothing"},
		"attach":      map[string]any{"dry_run": true},
		"next":        []string{"CombatStamina_ReturnWorld"},
	}
	fullOv["RunBounties_Run"] = map[string]any{"attach": map[string]any{"dry_run": true}, "next": []string{"RunBounties_ReturnWorld"}}
	fullOv["RunHilbert_Run"] = map[string]any{"attach": map[string]any{"dry_run": true}, "next": []string{"RunHilbert_ReturnWorld"}}
	for _, taskEntry := range []string{
		"ClaimMail_Start", "ClaimEstate_Start", "ClaimTodo_Start", "ClaimPass_Start",
		"ClaimEvents_Start", "CombatStamina_Start", "RunBounties_Start", "RunHilbert_Start",
	} {
		j, tErr := tasker.PostTask(taskEntry, fullOv)
		if tErr != nil || !j.Wait().Success() || sim.getState() != "world_idle" {
			t.Fatalf("end-to-end task %s failed: err=%v state=%s actions=%v", taskEntry, tErr, sim.getState(), executedActions(t, j))
		}
	}
}
