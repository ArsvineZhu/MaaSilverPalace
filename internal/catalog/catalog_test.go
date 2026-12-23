package catalog

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileOrCheckZeroDriftAndFlattenedReleaseMode(t *testing.T) {
	ifacePath := filepath.Clean(filepath.Join("..", "..", "assets", "interface.json"))
	if err := CompileOrCheck(ifacePath, "", false, true, ""); err != nil {
		t.Fatalf("CompileOrCheck(assets/interface.json, --check) detected drift: %v", err)
	}

	releaseOut := filepath.Join(t.TempDir(), "interface.json")
	const wantVersion = "dev-20261222.2359-abcdef0"
	if err := CompileOrCheck(ifacePath, releaseOut, true, false, wantVersion); err != nil {
		t.Fatalf("CompileOrCheck(--release) failed: %v", err)
	}

	rendered, err := UpgradeAndRender(releaseOut, true, wantVersion)
	if err != nil {
		t.Fatalf("UpgradeAndRender(releaseOut) failed: %v", err)
	}
	rawStr := string(rendered)
	if strings.Contains(rawStr, "{PROJECT_DIR}") {
		t.Fatalf("flattened release interface.json must not contain {PROJECT_DIR}: %s", rawStr[:min(len(rawStr), 400)])
	}
	for _, wantPath := range []string{`"./resource/base"`, `"./resource/zh_cn"`, `"./resource/en_us"`} {
		if !strings.Contains(rawStr, wantPath) {
			t.Fatalf("flattened release interface.json missing %s", wantPath)
		}
	}

	var doc struct {
		Version    string `json:"version"`
		Controller []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"controller"`
		Agent struct {
			ChildExec string `json:"child_exec"`
		} `json:"agent"`
		Option map[string]any `json:"option"`
		Task   []struct {
			Name  string `json:"name"`
			Entry string `json:"entry"`
		} `json:"task"`
	}
	if err := json.Unmarshal(rendered, &doc); err != nil {
		t.Fatalf("unmarshal release interface.json: %v", err)
	}
	if doc.Version != wantVersion {
		t.Fatalf("Version = %q, want %q", doc.Version, wantVersion)
	}
	if doc.Agent.ChildExec != "agent/maasp" {
		t.Fatalf("release Agent.ChildExec = %q, want agent/maasp", doc.Agent.ChildExec)
	}
	if len(doc.Controller) < 6 {
		t.Fatalf("expected multi-OS controllers (Win32, Linux, MacOS, Adb, PlayCover), got %d", len(doc.Controller))
	}
	if _, hasChannelOpt := doc.Option["StartGame_Channel"]; !hasChannelOpt {
		t.Fatal("expected multi-channel 'StartGame_Channel' option in interface.json")
	}
	if _, hasPretaskMode := doc.Option["Pretask_Mode"]; !hasPretaskMode {
		t.Fatal("expected 'Pretask_Mode' option in interface.json")
	}
	if !strings.Contains(rawStr, `"Pretask_Mode"`) || !strings.Contains(rawStr, `"StartGame_Channel"`) {
		t.Fatal("expected LaunchGamePC pretask to declare StartGame_Channel and Pretask_Mode options")
	}
	if len(doc.Task) < len(BuiltinTasks) {
		t.Fatalf("expected >= %d tasks in interface.json, got %d", len(BuiltinTasks), len(doc.Task))
	}
}

func TestBuiltinControllersAndChannelOptions(t *testing.T) {
	ctrls := BuildControllers()
	if len(ctrls) != len(AllControllerNames) {
		t.Fatalf("BuildControllers() count = %d, want %d", len(ctrls), len(AllControllerNames))
	}
	chOpt := BuildChannelOption()
	casesRaw, ok := chOpt["cases"].([]map[string]any)
	if !ok || len(casesRaw) < 3 {
		t.Fatalf("BuildChannelOption() expected >= 3 channel cases, got %T %+v", chOpt["cases"], chOpt)
	}
}
