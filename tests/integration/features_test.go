package integration_test

import (
	"path/filepath"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

func TestLiveMaaFrameworkCPPEngineNewFeaturePipelinesDryRun(t *testing.T) {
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
	for _, runNode := range []string{"SP_Newspaper_Run", "SP_Gifting_Run", "SP_Milestones_Run", "SP_TradePort_Run"} {
		ov[runNode] = map[string]any{"attach": map[string]any{"dry_run": true}}
	}

	for _, entry := range []string{"SP_PublishNewspaper", "SP_GiftAccomplices", "SP_ClaimMilestones", "SP_TradePortBuy"} {
		sim.setState("world_idle", false)
		job, tErr := tasker.PostTask(entry, ov)
		if tErr != nil || !job.Wait().Success() || sim.getState() != "world_idle" {
			t.Fatalf("feature pipeline %s failed: err=%v state=%s", entry, tErr, sim.getState())
		}
	}
}
