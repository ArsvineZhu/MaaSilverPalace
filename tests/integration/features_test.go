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

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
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
	for _, ariadneNode := range []string{
		"SP_Newspaper_Ariadne_ReturnWorld",
		"SP_Gifting_Ariadne_ReturnWorld",
		"SP_Milestones_Ariadne_ReturnWorld",
		"SP_TradePort_Ariadne_ReturnWorld",
	} {
		ov[ariadneNode] = map[string]any{"enabled": false}
	}
	ov["SP_Newspaper_ConfirmLeave"] = map[string]any{"enabled": false}
	// Newspaper: verify ESC p1 -> p2 via SP_Newspaper_EscNextPage -> SP_Newspaper_ClickEscTile -> AlreadyPublished -> ReturnWorld.
	ov["SP_Newspaper_AlreadyPublished"] = map[string]any{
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
	// Gifting: verify targetCommitted flow enters SP_Gifting_ReturnWorld without falling back to E.
	ov["SP_Gifting_Run"] = map[string]any{
		"attach": map[string]any{"dry_run": true},
		"next":   []string{"SP_Gifting_ReturnWorld"},
	}
	// Milestones & TradePort: pure pipeline dry-run paths returning cleanly to world_idle.
	ov["SP_Milestones_Exploration_Entry"] = map[string]any{"enabled": false}
	ov["SP_Milestones_StagePlan_Entry"] = map[string]any{"enabled": false}
	ov["SP_Milestones_Achievements_Entry"] = map[string]any{"enabled": false}
	ov["SP_TradePort_Run"] = map[string]any{
		"attach": map[string]any{"dry_run": true},
		"next":   []string{"SP_TradePort_ReturnWorld"},
	}

	for _, entry := range []string{"SP_PublishNewspaper", "SP_GiftAccomplices", "SP_ClaimMilestones", "SP_TradePortBuy"} {
		sim.setState("world_idle", false)
		job, tErr := tasker.PostTask(entry, ov)
		if tErr != nil || !job.Wait().Success() || sim.getState() != "world_idle" {
			t.Fatalf("feature pipeline %s failed: err=%v state=%s", entry, tErr, sim.getState())
		}
		if entry == "SP_PublishNewspaper" {
			exec := executedActions(t, job)
			if !slices.Contains(exec, "SP_Newspaper_EscNextPage") || !slices.Contains(exec, "SP_Newspaper_ClickEscTile") {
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
	for _, nodeName := range []string{"SP_Events_Claim14Day", "SP_Events_ClaimOpening"} {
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

func TestLiveHilbertPauseAndSettlementRecognitionAndAriadne(t *testing.T) {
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

	vp := platform.NewViewport(rt.Cfg.Viewport)
	ocrFn := func(img *image.RGBA, roi contract.Rect, onlyRec bool) ([]vision.OCRLine, error) {
		b := img.Bounds()
		mapped := vp.MapRect(roi, b.Dx(), b.Dy(), contract.AnchorProportional)
		param := &maa.OCRParam{OnlyRec: onlyRec}
		if !mapped.Empty() {
			param.ROI = maa.NewTargetRect(maa.Rect{mapped.X, mapped.Y, mapped.W, mapped.H})
		}
		rJob, rErr := tasker.PostRecognition(maa.RecognitionTypeOCR, param, img)
		if rErr != nil || !rJob.Wait().Success() {
			return nil, rErr
		}
		td, dErr := rJob.GetDetail()
		if dErr != nil || td == nil || len(td.Nodes) == 0 {
			return nil, dErr
		}
		nd, nErr := td.Nodes[0].GetDetail()
		if nErr != nil || nd == nil || nd.Recognition == nil || nd.Recognition.Results == nil {
			return nil, nErr
		}
		srcList := nd.Recognition.Results.Filtered
		if len(srcList) == 0 {
			srcList = nd.Recognition.Results.All
		}
		out := make([]vision.OCRLine, 0, len(srcList))
		for _, item := range srcList {
			if item == nil {
				continue
			}
			if ocrRes, ok := item.AsOCR(); ok && ocrRes != nil {
				out = append(out, vision.OCRLine{
					Text:  ocrRes.Text,
					Score: ocrRes.Score,
					Box:   contract.Rect{X: ocrRes.Box[0], Y: ocrRes.Box[1], W: ocrRes.Box[2], H: ocrRes.Box[3]},
				})
			}
		}
		return out, nil
	}

	router, err := ariadne.NewRouter(rt.Cfg.Navigation)
	if err != nil {
		t.Fatal(err)
	}
	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrFn)

	// 1. Verify 14_hilbert_esc.png: SP_Hilbert_暂停保留进度 hits 保留进度 AND Ariadne classifies as hilbert/pause (not combat/pause).
	sim.setState("hilbert_pause", false)
	pauseJob, err := tasker.PostTask("SP_Hilbert_暂停保留进度", map[string]map[string]any{
		"SP_Hilbert_暂停保留进度": {"next": []string{}, "post_delay": 0},
	})
	if err != nil || !pauseJob.Wait().Success() {
		t.Fatalf("SP_Hilbert_暂停保留进度 failed on 14_hilbert_esc.png: %v", err)
	}
	if td, dErr := pauseJob.GetDetail(); dErr == nil && td != nil && len(td.Nodes) > 0 {
		nd, _ := td.Nodes[0].GetDetail()
		if nd == nil || nd.Recognition == nil || !nd.Recognition.Hit {
			t.Fatalf("expected SP_Hilbert_暂停保留进度 recognition hit on 14_hilbert_esc.png")
		}
		box := nd.Recognition.Box
		if box.X() < 40 || box.X() > 240 || box.Y() < 560 || box.Y() > 635 {
			t.Fatalf("SP_Hilbert_暂停保留进度 box out of 保留进度 ROI: %+v", box)
		}
	}
	obsPause, err := router.Observe(eng, pauseImg, nil)
	if err != nil || obsPause != ariadne.URIMinigameHilbertPause {
		t.Fatalf("Ariadne.Observe(14_hilbert_esc.png) = %q (err=%v), want %q", obsPause, err, ariadne.URIMinigameHilbertPause)
	}

	// 2. Verify 04_hilbert_loaded.png: SP_Hilbert_大世界按F入馆 hits directly with zero movement.
	if _, ok := sim.frames["hilbert_loaded"]; ok {
		sim.setState("hilbert_loaded", false)
		loadJob, lErr := tasker.PostTask("SP_Hilbert_大世界按F入馆", map[string]map[string]any{
			"SP_Hilbert_大世界按F入馆": {"next": []string{}, "post_delay": 0},
		})
		if lErr != nil || !loadJob.Wait().Success() {
			t.Fatalf("SP_Hilbert_大世界按F入馆 failed on 04_hilbert_loaded.png: %v", lErr)
		}
	}

	// 3. Optional real 住宿中止 screenshot replay (when MAASP_TEST_HILBERT_SETTLEMENT_IMG is supplied).
	if settleImg != nil {
		sim.setState("hilbert_settlement", false)
		settleJob, sErr := tasker.PostTask("SP_Hilbert_结算页面离店", map[string]map[string]any{
			"SP_Hilbert_结算页面离店": {"next": []string{}, "post_delay": 0},
		})
		if sErr != nil || !settleJob.Wait().Success() {
			t.Fatalf("SP_Hilbert_结算页面离店 failed on settlement capture: %v", sErr)
		}
		td, dErr := settleJob.GetDetail()
		if dErr != nil || td == nil || len(td.Nodes) == 0 {
			t.Fatalf("missing settlement detail: err=%v", dErr)
		}
		nd, nErr := td.Nodes[0].GetDetail()
		if nErr != nil || nd == nil || nd.Recognition == nil || !nd.Recognition.Hit {
			t.Fatalf("expected SP_Hilbert_结算页面离店 hit on settlement capture")
		}
		box := nd.Recognition.Box
		if box.X() < 320 || box.X() > 640 || box.Y() < 610 || box.Y() > 700 {
			t.Fatalf("SP_Hilbert_结算页面离店 hit wrong box (must be 退出, not 重新挑战): %+v", box)
		}
		obsSettle, oErr := router.Observe(eng, settleImg, nil)
		if oErr != nil || obsSettle != ariadne.URIMinigameHilbertSettlement {
			t.Fatalf("Ariadne.Observe(settlement) = %q (err=%v), want %q", obsSettle, oErr, ariadne.URIMinigameHilbertSettlement)
		}
	}
}
