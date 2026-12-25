package integration_test

import (
	"path/filepath"
	"slices"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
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
		filepath.Join(repoRoot, "assets", "resource", "zh_cn"),
	} {
		j, bErr := res.PostBundle(b)
		if bErr != nil || !j.Wait().Success() {
			t.Fatalf("PostBundle(%s) failed: %v", b, bErr)
		}
	}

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
