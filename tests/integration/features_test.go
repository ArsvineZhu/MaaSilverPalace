package integration_test

import (
	"encoding/json"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestLiveMaaFrameworkCPPEngineNewFeaturePipelinesDryRun(t *testing.T) {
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
	assertEventsClaimExpectedMatchesPending(t, res)

	sim := newInteractiveController("esc_p1")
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
	ov := buildFastOverrides(allNodes, "", "")
	ov["PublishNewspaper_ConfirmLeave"] = map[string]any{"enabled": false}
	// Newspaper: verify ESC p1 -> p2 via __ScenePrivateNextMenuPage -> PublishNewspaper_ClickEscTile -> AlreadyPublished -> ReturnWorld.
	ov["PublishNewspaper_AlreadyPublished"] = map[string]any{
		"enabled": true,
		"recognition": map[string]any{
			"type": "Custom",
			"param": map[string]any{
				"custom_recognition":       "TestSceneMatch",
				"custom_recognition_param": sceneMatchParam{States: []string{"newspaper_board"}, Box: [4]int{960, 100, 100, 40}},
			},
		},
		"pre_delay":  0,
		"post_delay": 0,
		"rate_limit": 10,
	}
	// Gifting: verify targetCommitted flow enters GiftAccomplices_ReturnWorld without falling back to E.
	ov["GiftAccomplices_Run"] = map[string]any{
		"attach": map[string]any{"dry_run": true},
		"next":   []string{"GiftAccomplices_ReturnWorld"},
	}
	// Milestones & TradePort: pure pipeline dry-run paths returning cleanly to world_idle.
	ov["ClaimMilestones_ExplorationEntry"] = map[string]any{"enabled": false}
	ov["ClaimMilestones_StagePlanEntry"] = map[string]any{"enabled": false}
	ov["ClaimMilestones_AchievementsEntry"] = map[string]any{"enabled": false}
	ov["TradePortBuy_Run"] = map[string]any{
		"attach": map[string]any{"dry_run": true},
		"next":   []string{"TradePortBuy_ReturnWorld"},
	}

	for _, entry := range []string{"PublishNewspaper_Start", "GiftAccomplices_Start", "ClaimMilestones_Start", "TradePortBuy_Start"} {
		sim.setState("world_idle")
		job, tErr := tasker.PostTask(entry, ov)
		if tErr != nil || !job.Wait().Success() || sim.getState() != "world_idle" {
			t.Fatalf("feature pipeline %s failed: err=%v state=%s", entry, tErr, sim.getState())
		}
		if entry == "PublishNewspaper_Start" {
			exec := executedActions(t, job)
			if !slices.Contains(exec, "__ScenePrivateNextMenuPage") || !slices.Contains(exec, "PublishNewspaper_ClickEscTile") {
				t.Fatalf("R4.2 newspaper must flip to ESC page 2 before clicking tile; executed=%v", exec)
			}
		}
	}
}

func assertEventsClaimExpectedMatchesPending(t *testing.T, res *maa.Resource) {
	t.Helper()
	type ocrNode struct {
		Recognition struct {
			Type  string `json:"type"`
			Param struct {
				Expected []string `json:"expected"`
			} `json:"param"`
		} `json:"recognition"`
	}
	for _, nodeName := range []string{"ClaimEvents_Claim14Day", "ClaimEvents_ClaimOpening"} {
		raw, err := res.GetNodeJSON(nodeName)
		if err != nil {
			t.Fatalf("GetNodeJSON(%s) failed: %v", nodeName, err)
		}
		var doc ocrNode
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("unmarshal %s JSON failed: %v (raw=%s)", nodeName, err, raw)
		}
		if doc.Recognition.Type != "OCR" || len(doc.Recognition.Param.Expected) == 0 {
			t.Fatalf("%s missing OCR expected list: %s", nodeName, raw)
		}
		matches := func(text string) bool {
			for _, pat := range doc.Recognition.Param.Expected {
				re, rErr := regexp.Compile(pat)
				if rErr != nil {
					t.Fatalf("%s invalid regex %q: %v", nodeName, pat, rErr)
				}
				if re.MatchString(text) {
					return true
				}
			}
			return false
		}
		if !matches("待领取") {
			t.Fatalf("%s must match 待领取; expected=%v", nodeName, doc.Recognition.Param.Expected)
		}
		for _, reject := range []string{"已领取", "待签到", "明日可领"} {
			if matches(reject) {
				t.Fatalf("%s must not match %q; expected=%v", nodeName, reject, doc.Recognition.Param.Expected)
			}
		}
	}
}

func TestLiveHilbertPauseAndSettlementRecognition(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过耗时 C++ MaaFramework 引擎/ONNX 集成测试（完整运行请去掉 -short 或使用 verify_repo.py --final）")
	}
	repoRoot := resolveRepoRoot(t)
	ensureMaaBinaryEnv(t, repoRoot)

	pausePath := filepath.Join(repoRoot, "docs", "captures", "hilbert", "14_hilbert_esc.png")
	loadedPath := filepath.Join(repoRoot, "docs", "captures", "hilbert", "04_hilbert_loaded.png")
	if _, err := os.Stat(pausePath); err != nil {
		t.Skipf("本地实机截图不存在，跳过希尔伯特实机回放断言: %v", err)
	}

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
	if j, bErr := res.PostBundle(filepath.Join(repoRoot, "assets", "resource", "base")); bErr != nil || !j.Wait().Success() {
		t.Fatalf("PostBundle(base) failed: %v", bErr)
	}

	sim := newInteractiveController("hilbert_pause")
	pauseImg, err := vision.LoadImageRGBA(pausePath)
	if err != nil {
		t.Fatal(err)
	}
	sim.frames["hilbert_pause"] = pauseImg

	if _, statErr := os.Stat(loadedPath); statErr == nil {
		loadedImg, lErr := vision.LoadImageRGBA(loadedPath)
		if lErr != nil {
			t.Fatal(lErr)
		}
		sim.frames["hilbert_loaded"] = loadedImg
	}

	var settleImg *image.RGBA
	if settlePath := os.Getenv("MAASP_TEST_HILBERT_SETTLEMENT_IMG"); settlePath != "" {
		settleImg, err = vision.LoadImageRGBA(settlePath)
		if err != nil {
			t.Fatalf("load settlement capture %s: %v", settlePath, err)
		}
		sim.frames["hilbert_settlement"] = settleImg
	}

	ctrl, err := maa.NewCustomController(sim)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctrl.Destroy() }()
	if cj, cErr := ctrl.PostConnect(); cErr != nil || !cj.Wait().Success() {
		t.Fatalf("ctrl.PostConnect failed: %v", cErr)
	}

	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tasker.Destroy() }()
	_ = tasker.BindResource(res)
	_ = tasker.BindController(ctrl)

	// 1. 验证 14_hilbert_esc.png 中用于结算的「退出战斗」。
	sim.setState("hilbert_pause")
	pauseJob, err := tasker.PostTask("RunHilbert_PauseAndSettle", map[string]map[string]any{
		"RunHilbert_PauseAndSettle": {"next": []string{}, "post_delay": 0},
	})
	if err != nil || !pauseJob.Wait().Success() {
		t.Fatalf("RunHilbert_PauseAndSettle failed on 14_hilbert_esc.png: %v", err)
	}
	if td, dErr := pauseJob.GetDetail(); dErr == nil && td != nil && len(td.Nodes) > 0 {
		nd, _ := td.Nodes[0].GetDetail()
		if nd == nil || nd.Recognition == nil || !nd.Recognition.Hit {
			t.Fatalf("expected RunHilbert_PauseAndSettle recognition hit on 14_hilbert_esc.png")
		}
		box := nd.Recognition.Box
		if box.X() < 40 || box.X() > 240 || box.Y() < 630 || box.Y() > 685 {
			t.Fatalf("RunHilbert_PauseAndSettle box out of 退出战斗 ROI: %+v", box)
		}
	}

	// 2. 验证 04_hilbert_loaded.png：RunHilbert_EnterHotelFromWorld 原地零移动直接命中。
	if _, ok := sim.frames["hilbert_loaded"]; ok {
		sim.setState("hilbert_loaded")
		loadJob, lErr := tasker.PostTask("RunHilbert_EnterHotelFromWorld", map[string]map[string]any{
			"RunHilbert_EnterHotelFromWorld": {"next": []string{}, "post_delay": 0},
		})
		if lErr != nil || !loadJob.Wait().Success() {
			t.Fatalf("RunHilbert_EnterHotelFromWorld failed on 04_hilbert_loaded.png: %v", lErr)
		}
	}

	// 3. 可选实机「住宿中止」结算截图回放（通过 MAASP_TEST_HILBERT_SETTLEMENT_IMG 传入）。
	if settleImg != nil {
		sim.setState("hilbert_settlement")
		settleJob, sErr := tasker.PostTask("RunHilbert_LeaveSettlement", map[string]map[string]any{
			"RunHilbert_LeaveSettlement": {"next": []string{}, "post_delay": 0},
		})
		if sErr != nil || !settleJob.Wait().Success() {
			t.Fatalf("RunHilbert_LeaveSettlement failed on settlement capture: %v", sErr)
		}
		td, dErr := settleJob.GetDetail()
		if dErr != nil || td == nil || len(td.Nodes) == 0 {
			t.Fatalf("missing settlement detail: err=%v", dErr)
		}
		nd, nErr := td.Nodes[0].GetDetail()
		if nErr != nil || nd == nil || nd.Recognition == nil || !nd.Recognition.Hit {
			t.Fatalf("expected RunHilbert_LeaveSettlement hit on settlement capture")
		}
		box := nd.Recognition.Box
		if box.X() < 320 || box.X() > 640 || box.Y() < 610 || box.Y() > 700 {
			t.Fatalf("RunHilbert_LeaveSettlement hit wrong box (must be 退出, not 重新挑战): %+v", box)
		}
	}
}
