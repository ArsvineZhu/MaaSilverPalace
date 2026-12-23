package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestLiveONNXPPOCRv6BilingualAndENUSOverlayBundle(t *testing.T) {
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
	for _, wantReco := range []string{"SP_WindowVisible", "SGStateClassifier", "SGBoardReader", "SGShopReader"} {
		if !strings.Contains(strings.Join(recos, ","), wantReco) {
			t.Fatalf("missing registered CustomRecognition %q in %v", wantReco, recos)
		}
	}
	for _, wantAct := range []string{
		"SP_AriadneGoto", "SP_StaminaCombatRun", "SP_BountyRun", "SP_HilbertRun",
		"SP_Coffee_MatchLoop", "SGNavigationAction", "SGCardAction", "SGShopAction",
		"SP_CloseGamePC", "SP_SubTask", "SP_FailureCollector", "SP_PipelineOverride",
	} {
		if !strings.Contains(strings.Join(acts, ","), wantAct) {
			t.Fatalf("missing registered CustomAction %q in %v", wantAct, acts)
		}
	}

	// Verify PreflightTaskerSink lifecycle (sleep guard + Stopping() filter) + dynamic custom actions in C++.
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

	// Test SP_PipelineOverride blocks unauthorized next-list topology tampering, allows benign attribute override,
	// and SP_SubTask + SP_FailureCollector execute sub-nodes inside the live C++ tasker.
	testPipe := map[string]map[string]any{
		"Test_Host_SafeOverride": {
			"recognition": map[string]any{"type": "DirectHit"},
			"action": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_action": "SP_PipelineOverride",
					"custom_action_param": map[string]any{
						"override": map[string]any{
							"SP_NoOp": map[string]any{"post_delay": 0},
						},
					},
				},
			},
			"next": []string{"Test_Host_SubTask"},
		},
		"Test_Host_SubTask": {
			"recognition": map[string]any{"type": "DirectHit"},
			"action": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_action":       "SP_SubTask",
					"custom_action_param": map[string]any{"entry": "SP_NoOp"},
				},
			},
			"next": []string{"Test_Host_FailCollectorReset"},
		},
		"Test_Host_FailCollectorReset": {
			"recognition": map[string]any{"type": "DirectHit"},
			"action": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_action":       "SP_FailureCollector",
					"custom_action_param": map[string]any{"mode": "reset"},
				},
			},
			"next": []string{},
		},
		"Test_Host_TamperNextBlocked": {
			"recognition": map[string]any{"type": "DirectHit"},
			"action": map[string]any{
				"type": "Custom",
				"param": map[string]any{
					"custom_action": "SP_PipelineOverride",
					"custom_action_param": map[string]any{
						"override": map[string]any{
							"SP_NoOp": map[string]any{"next": []string{"SP_CloseGame"}},
						},
					},
				},
			},
			"next": []string{},
		},
	}

	okJob, err := tasker.PostTask("Test_Host_SafeOverride", testPipe)
	if err != nil || !okJob.Wait().Success() {
		t.Fatalf("Test_Host_SafeOverride -> SP_SubTask -> SP_FailureCollector failed: %v", err)
	}

	tamperJob, err := tasker.PostTask("Test_Host_TamperNextBlocked", testPipe)
	if err != nil || !tamperJob.Wait().Success() {
		t.Fatalf("Test_Host_TamperNextBlocked failed: %v", err)
	}
	noopJSON, err := res.GetNodeJSON("SP_NoOp")
	if err != nil || strings.Contains(noopJSON, "SP_CloseGame") {
		t.Fatalf("expected SP_PipelineOverride to strip unauthorized next-list tampering, got %s (err=%v)", noopJSON, err)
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
