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

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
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
		filepath.Join(repoRoot, "dist", "gui", "maafw"),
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

var sceneTexts = map[string][]string{
	"world_idle":          {"功能轮盘"},
	"mail":                {"邮件"},
	"estate":              {"城市地产"},
	"events":              {"城中大事"},
	"pass_page":           {"侦探行令"},
	"todo_roam":           {"城中漫游"},
	"trials_ready":        {"历练"},
	"trials_daily_prep":   {"历练"},
	"trial_pin":           {"快速移动"},
	"trial_arena_outside": {"离开挑战"},
	"esc_p1":              {"脱离卡死", "城中大事"},
	"esc_p2":              {"悬赏缉录", "发报", "城区探索", "成就"},
	"bounty_records":      {"悬赏缉录"},
	"newspaper_board":     {"发报"},
	"accomplices":         {"同谋"},
	"trade_port":          {"银河商港"},
	"city_trends":         {"城中动向"},
	"affairs":             {"万能事务"},
	"sg_pin":              {"快速移动"},
	"cf_pin":              {"快速移动"},
	"sg_walk":             {"功能轮盘"},
	"cf_walk":             {"功能轮盘"},
	"sg_prompt":           {"功能轮盘"},
	"cf_prompt":           {"功能轮盘"},
	"sg_lobby":            {"红藤秘弈"},
	"cf_rules_modal":      {"咖啡工坊"},
	"cf_exit_confirm":     {"咖啡工坊"},
	"coffee_lobby":        {"咖啡工坊"},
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
	mu         sync.Mutex
	state      string
	darkFrames bool
	frames     map[string]*image.RGBA
	frameDark  *image.RGBA
}

func newInteractiveController(initial string) *interactiveController {
	dark := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			dark.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	return &interactiveController{state: initial, frames: make(map[string]*image.RGBA), frameDark: dark}
}

func (c *interactiveController) getState() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *interactiveController) setState(st string, dark bool) {
	c.mu.Lock()
	c.state = st
	c.darkFrames = dark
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
	if c.darkFrames {
		return c.frameDark, true
	}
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
	"SP_MainWorld_Reached":               {"world_idle"},
	"SP_StartGame_WaitLoading":           {},
	"SP_StartGame_ClickMonthlyCard":      {},
	"SP_StartGame_ClickToStart":          {},
	"SP_StartGame_TitleIdleWake":         {},
	"SP_StartGame_DismissOverlay":        {},
	"SP_Boot_MonthlyCardInterrupt":       {},
	"SP_InMainWorld_Check":               {"world_idle"},
	"SP_InEscMenu_Check":                 {"esc_p1"},
	"SP_Pass_ChroniclesReady":            {"pass_page"},
	"SP_Pass_RewardsReady":               {"pass_page"},
	"SP_Pass_Weekly_Tab":                 {},
	"SP_Pass_Season_Tab":                 {},
	"SP_Pass_ClickClaimAllSafe":          {},
	"SP_Pass_ClickClaimAllSafe_Weekly":   {},
	"SP_Pass_ClickClaimAllSafe_Season":   {},
	"SP_Pass_ClickClaimAllSafe_Rewards":  {},
	"SP_Events_Check14DayActive":         {"events"},
	"SP_Events_Tab14Day":                 {},
	"SP_Events_Claim14Day":               {},
	"SP_Events_TabOpening":               {},
	"SP_Events_ClaimOpening":             {},
	"SP_Overlay_Dismiss":                 {},
	"SP_EscMenu_Page1_Ready":             {"esc_p1"},
	"SP_EscMenu_ExitToWorld":             {"esc_p1", "esc_p2"},
	"SP_ReturnWorld_HomeIcon":            homeStates,
	"SP_EscMenu_Page2_Back":              {},
	"SP_EscMenu_FromMainWorld":           {"world_idle"},
	"SP_SG_LobbyReached":                 {"sg_lobby"},
	"SP_SG_ClickExitX":                   {"sg_lobby"},
	"SP_SG_Menu_ClickCityTrends":         {"esc_p1"},
	"SP_SG_Trends_ClickAffairs":          {"city_trends"},
	"SP_SG_Affairs_ClickSG":              {"affairs"},
	"SP_SG_MapPin_FastTravel":            {"sg_pin"},
	"SP_SG_WalkToTable":                  {"sg_walk"},
	"SP_SG_InteractPrompt":               {"sg_prompt"},
	"SP_Coffee_LobbyReached":             {"coffee_lobby"},
	"SP_Coffee_ClickExitX":               {"coffee_lobby"},
	"SP_Coffee_ConfirmExit":              {"cf_exit_confirm"},
	"SP_Coffee_DismissRulesModal":        {"cf_rules_modal"},
	"SP_Coffee_Menu_ClickCityTrends":     {"esc_p1"},
	"SP_Coffee_Trends_ClickAffairs":      {"city_trends"},
	"SP_Coffee_Affairs_ClickCoffeehouse": {"affairs"},
	"SP_Coffee_MapPin_FastTravel":        {"cf_pin"},
	"SP_Coffee_WalkToCounter":            {"cf_walk"},
	"SP_Coffee_InteractPrompt":           {"cf_prompt"},
	"SP_Stamina_OpenEscFromWorld":        {"world_idle"},
	"SP_Stamina_ClickTodoTile":           {"esc_p1"},
	"SP_Stamina_SwitchToTrialsTab":       {"todo_roam"},
	"SP_Stamina_TrialsReady":             {"trials_ready", "trials_daily_prep"},
	"SP_Stamina_Cat_DailyPrep":           {"trials_ready"},
	"SP_Stamina_DailyPrep_Ready":         {"trials_daily_prep"},
	"SP_Stamina_RefillGuard":             {},
	"SP_Stamina_MapPin_FastTravel":       {"trial_pin"},
	"SP_Stamina_Weekly_EnterTrial":       {},
	"SP_Mail_EnterFromMenu":              {"esc_p1"},
	"SP_Mail_PageReady":                  {"mail"},
	"SP_Mail_ClickClaimAll":              {},
	"SP_Estate_EnterFromMenu":            {"esc_p1"},
	"SP_Estate_DismissTutorialConfirm":   {},
	"SP_Estate_PageReady":                {"estate"},
	"SP_Estate_ClickNormalIncome":        {},
	"SP_Estate_AssistDispatch_Entry":     {},
	"SP_Estate_Assist_OneClick":          {},
	"SP_Estate_Assist_StillOverview":     {},
	"SP_Estate_StagePlan_Entry":          {},
	"SP_Estate_StagePlan_ToastGuard":     {},
	"SP_Estate_StagePlan_StillOverview":  {},
	"SP_Estate_StagePlan_Claim":          {},
	"SP_Todo_OpenEscFromWorld":           {"world_idle"},
	"SP_Todo_ClickTodoTile":              {"esc_p1"},
	"SP_Todo_SwitchToRoamTab":            {"trials_ready"},
	"SP_Todo_RoamReady":                  {"todo_roam"},
	"SP_Todo_ClaimTaskRow":               {},
	"SP_Pass_EnterFromMenu":              {"esc_p1"},
	"SP_Pass_PageReady":                  {"pass_page"},
	"SP_Events_EnterFromMenu":            {"esc_p1"},
	"SP_Events_PageReady":                {"events"},
	"SP_Bounty_EscNextPage":              {"esc_p1"},
	"SP_Bounty_ClickEscTile":             {"esc_p2"},
	"SP_Bounty_RecordsReady":             {"bounty_records"},
	"SP_Newspaper_EscNextPage":           {"esc_p1"},
	"SP_Newspaper_ClickEscTile":          {"esc_p2"},
	"SP_Newspaper_BoardReady":            {"newspaper_board"},
	"SP_Gifting_ClickEscTile":            {"esc_p1"},
	"SP_Gifting_AccomplicesReady":        {"accomplices"},
	"SP_Milestones_EscNextPage":          {"esc_p1"},
	"SP_Milestones_Exp_ClickTile":        {"esc_p2"},
	"SP_Milestones_StagePlan_ClickTile":  {"esc_p1"},
	"SP_Milestones_Ach_ClickTile":        {"esc_p2"},
	"SP_TradePort_ClickEscTile":          {"esc_p1"},
	"SP_TradePort_PageReady":             {"trade_port"},
}

var customBoxes = map[string][4]int{
	"SP_SG_Affairs_ClickSG":        {493, 512, 64, 18},
	"SP_Stamina_SwitchToTrialsTab": {410, 146, 30, 20},
	"SP_Stamina_Cat_DailyPrep":     {220, 275, 40, 20},
	"SP_Estate_EnterFromMenu":      {900, 380, 30, 20},
	"SP_Todo_SwitchToRoamTab":      {245, 152, 30, 20},
	"SP_Pass_EnterFromMenu":        {970, 300, 30, 20},
	"SP_Events_EnterFromMenu":      {275, 300, 30, 20},
	"SP_Bounty_ClickEscTile":       {298, 320, 30, 20},
	"SP_Newspaper_ClickEscTile":    {640, 380, 30, 20},
	"SP_Gifting_ClickEscTile":      {475, 380, 30, 20},
	"SP_TradePort_ClickEscTile":    {965, 375, 30, 20},
}

func buildFastOverrides(allNodes []string, entry, stopReady string) map[string]map[string]any {
	ov := make(map[string]map[string]any, len(allNodes))
	for _, n := range allNodes {
		ov[n] = map[string]any{"pre_delay": 0, "post_delay": 0, "rate_limit": 10}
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
			"pre_delay":  0,
			"post_delay": 0,
			"rate_limit": 10,
		}
	}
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
		filepath.Join(repoRoot, "assets", "resource", "zh_cn"),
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

	fastCfg := rt.Cfg
	fastCfg.Input.ForegroundSettleMs = 0
	fastCfg.Input.KeyTapHoldMs = 0
	fastCfg.Input.MouseHoldMs = 0
	fastCfg.Input.PollIntervalMs = 1
	fastCfg.Input.ClickJitterRadiusPx = 0
	fastCfg.Navigation.PollIntervalMs = 1
	fastCfg.Navigation.BlankLoadingTTLS = 0
	fastBus := platform.NewInputBus(fastCfg.Input, "^$", "^$")

	var modeMu sync.Mutex
	mode := "primary"
	ariadneCalls := 0

	gotoAct := ariadne.NewGotoAction(fastCfg, rt.Paths, rt.Diag, fastBus).
		WithOCR(func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
			modeMu.Lock()
			curMode := mode
			modeMu.Unlock()
			switch curMode {
			case "fallback":
				return nil, nil
			case "redline":
				return []vision.OCRLine{{Text: "补充精力", Score: 0.99, Box: r}}, nil
			default:
				var out []vision.OCRLine
				for _, txt := range sceneTexts[sim.getState()] {
					out = append(out, vision.OCRLine{Text: txt, Score: 0.99, Box: r})
				}
				return out, nil
			}
		}).
		WithApproachFunc(func(skill string) error {
			if skill == "scarlet_gambit_entry" {
				sim.setState("sg_lobby", false)
			} else {
				sim.setState("cf_rules_modal", false)
			}
			return nil
		})

	_ = res.UnregisterCustomAction("SP_AriadneGoto")
	if err := res.RegisterCustomAction("SP_AriadneGoto", maa.CustomActionFunc(func(ctx *maa.Context, arg *maa.CustomActionArg) bool {
		modeMu.Lock()
		ariadneCalls++
		modeMu.Unlock()
		return gotoAct.Run(ctx, arg)
	})); err != nil {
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
		fallbackHit string
		stopReady   string
	}{
		{"SP_EnsureMainWorld", "mail", "world_idle", "SP_ReturnWorld_HomeIcon", ""},
		{"SP_OpenEscMenu", "world_idle", "esc_p1", "SP_EscMenu_FromMainWorld", ""},
		{"SP_Goto_ScarletGambit", "world_idle", "sg_lobby", "SP_SG_MapPin_FastTravel", ""},
		{"SP_Exit_ScarletGambit", "sg_lobby", "world_idle", "SP_SG_ClickExitX", ""},
		{"SP_Goto_Coffeehouse", "world_idle", "coffee_lobby", "SP_Coffee_MapPin_FastTravel", ""},
		{"SP_Exit_Coffeehouse", "coffee_lobby", "world_idle", "SP_Coffee_ConfirmExit", ""},
		{"SP_Stamina_EnterTrialsLoop", "world_idle", "trials_ready", "SP_Stamina_SwitchToTrialsTab", "SP_Stamina_TrialsReady"},
		{"SP_Stamina_ReturnWorld", "trials_ready", "world_idle", "SP_ReturnWorld_HomeIcon", ""},
		{"SP_ClaimMail_Loop", "world_idle", "mail", "SP_Mail_EnterFromMenu", "SP_Mail_PageReady"},
		{"SP_ClaimEstate_Loop", "world_idle", "estate", "SP_Estate_EnterFromMenu", "SP_Estate_PageReady"},
		{"SP_ClaimTodo_Loop", "trials_ready", "todo_roam", "SP_Todo_SwitchToRoamTab", "SP_Todo_RoamReady"},
		{"SP_ClaimPass_Loop", "world_idle", "pass_page", "SP_Pass_EnterFromMenu", "SP_Pass_PageReady"},
		{"SP_ClaimEvents_Loop", "world_idle", "events", "SP_Events_EnterFromMenu", "SP_Events_PageReady"},
		{"SP_Bounty_ReturnWorld", "mail", "world_idle", "SP_ReturnWorld_HomeIcon", ""},
		{"SP_Hilbert_ReturnWorld", "estate", "world_idle", "SP_ReturnWorld_HomeIcon", ""},
	}

	// Verify local in-world interact prompt takes priority over Ariadne map fast-travel (never teleports in-place).
	for _, localCase := range []struct {
		entry      string
		promptSt   string
		doneSt     string
		expectNode string
	}{
		{"SP_Goto_Coffeehouse", "cf_prompt", "coffee_lobby", "SP_Coffee_InteractPrompt"},
		{"SP_Goto_ScarletGambit", "sg_prompt", "sg_lobby", "SP_SG_InteractPrompt"},
	} {
		t.Run(localCase.entry+"_LocalPromptPriority", func(t *testing.T) {
			ov := buildFastOverrides(allNodes, localCase.entry, "")
			modeMu.Lock()
			ariadneCalls, mode = 0, "primary"
			modeMu.Unlock()
			sim.setState(localCase.promptSt, false)
			jLocal, lErr := tasker.PostTask(localCase.entry, ov)
			if lErr != nil || !jLocal.Wait().Success() || sim.getState() != localCase.doneSt {
				t.Fatalf("local prompt %s failed: err=%v state=%s", localCase.entry, lErr, sim.getState())
			}
			if ariadneCalls != 0 {
				t.Fatalf("local prompt %s triggered Ariadne teleport %d times (expected 0)", localCase.entry, ariadneCalls)
			}
			if !slices.Contains(executedActions(t, jLocal), localCase.expectNode) {
				t.Fatalf("expected %s to run %s, got %v", localCase.entry, localCase.expectNode, executedActions(t, jLocal))
			}
		})
	}

	for _, tc := range chainCases {
		t.Run(tc.entry, func(t *testing.T) {
			ov := buildFastOverrides(allNodes, tc.entry, tc.stopReady)

			modeMu.Lock()
			ariadneCalls, mode = 0, "primary"
			modeMu.Unlock()
			sim.setState(tc.doneState, false)
			j0, err := tasker.PostTask(tc.entry, ov)
			if err != nil || !j0.Wait().Success() || ariadneCalls != 0 {
				t.Fatalf("already-at-goal %s failed: err=%v calls=%d", tc.entry, err, ariadneCalls)
			}

			modeMu.Lock()
			ariadneCalls, mode = 0, "primary"
			modeMu.Unlock()
			sim.setState(tc.initState, false)
			j1, err := tasker.PostTask(tc.entry, ov)
			if err != nil || !j1.Wait().Success() || sim.getState() != tc.doneState {
				t.Fatalf("primary %s failed: err=%v state=%s lastErr=%v", tc.entry, err, sim.getState(), gotoAct.LastError())
			}
			if tc.entry != "SP_Exit_Coffeehouse" && slices.Contains(executedActions(t, j1), tc.fallbackHit) {
				t.Fatalf("primary route unexpectedly executed fallback node %s", tc.fallbackHit)
			}

			modeMu.Lock()
			ariadneCalls, mode = 0, "fallback"
			modeMu.Unlock()
			sim.setState(tc.initState, true)
			j2, err := tasker.PostTask(tc.entry, ov)
			if err != nil || !j2.Wait().Success() || sim.getState() != tc.doneState || !slices.Contains(executedActions(t, j2), tc.fallbackHit) {
				t.Fatalf("fallback %s failed: state=%s executed=%v", tc.entry, sim.getState(), executedActions(t, j2))
			}

			modeMu.Lock()
			ariadneCalls, mode = 0, "redline"
			modeMu.Unlock()
			sim.setState(tc.initState, false)
			j3, err := tasker.PostTask(tc.entry, ov)
			if err != nil || j3.Wait().Success() || !contract.IsRedline(gotoAct.LastError()) {
				t.Fatalf("redline %s did not abort fail-closed: err=%v lastErr=%v", tc.entry, err, gotoAct.LastError())
			}
			if sj, sErr := tasker.PostStop(); sErr == nil && sj != nil {
				sj.Wait()
			}
		})
	}

	modeMu.Lock()
	mode = "primary"
	modeMu.Unlock()
	sim.setState("world_idle", false)
	fullOv := buildFastOverrides(allNodes, "", "")
	fullOv["SP_Arena_WorldReady"] = map[string]any{"recognition": map[string]any{"type": "DirectHit"}, "next": []string{"SP_Arena_Loop"}}
	fullOv["SP_Arena_Loop"] = map[string]any{"next": []string{"SP_Arena_CombatNode"}}
	fullOv["SP_Arena_CombatNode"] = map[string]any{
		"recognition": map[string]any{"type": "DirectHit"},
		"action":      map[string]any{"type": "DoNothing"},
		"attach":      map[string]any{"dry_run": true},
		"next":        []string{"SP_Stamina_ReturnWorld"},
	}
	fullOv["SP_Bounty_Run"] = map[string]any{"attach": map[string]any{"dry_run": true}, "next": []string{"SP_Bounty_ReturnWorld"}}
	fullOv["SP_Hilbert_Run"] = map[string]any{"attach": map[string]any{"dry_run": true}, "next": []string{"SP_Hilbert_ReturnWorld"}}
	for _, taskEntry := range []string{
		"SP_ClaimMail", "SP_ClaimEstate", "SP_ClaimTodo", "SP_ClaimPass",
		"SP_ClaimEvents", "SP_ClaimStamina", "SP_RunBounties", "SP_RunHilbert",
	} {
		j, tErr := tasker.PostTask(taskEntry, fullOv)
		if tErr != nil || !j.Wait().Success() || sim.getState() != "world_idle" {
			t.Fatalf("end-to-end task %s failed: err=%v state=%s", taskEntry, tErr, sim.getState())
		}
	}
}
