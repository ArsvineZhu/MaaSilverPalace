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
	if !strings.Contains(rawStr, `"./resource/base"`) {
		t.Fatalf("flattened release interface.json missing \"./resource/base\"")
	}

	var doc struct {
		Version    string `json:"version"`
		Controller []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"controller"`
		Resource []struct {
			Name string   `json:"name"`
			Path []string `json:"path"`
		} `json:"resource"`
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
	if len(doc.Resource) == 0 {
		t.Fatal("expected >= 1 resource profile in interface.json")
	}
	for _, res := range doc.Resource {
		if len(res.Path) == 0 || res.Path[0] != "./resource/base" {
			t.Fatalf("resource %q path = %v, want prefix ./resource/base", res.Name, res.Path)
		}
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
	if !strings.Contains(rawStr, `"Pretask_Mode"`) || !strings.Contains(rawStr, `"StartGame_Channel"`) || !strings.Contains(rawStr, `"Game_ExecutablePath"`) {
		t.Fatal("expected LaunchGamePC pretask to declare StartGame_Channel, Pretask_Mode, and Game_ExecutablePath options")
	}
	if !strings.Contains(rawStr, `"global_option"`) || !strings.Contains(rawStr, `"setting_combat_global"`) {
		t.Fatal("expected global_option and setting sections in interface.json")
	}
	if len(doc.Task) < len(BuiltinTasks) {
		t.Fatalf("expected >= %d tasks in interface.json, got %d", len(BuiltinTasks), len(doc.Task))
	}
	for _, opt := range []string{
		"Coffee_Mode", "Coffee_FreeTimeRefill",
		"SG_FreeTimeRefill",
		"Stamina_CombatMode", "Stamina_RefillPolicy",
		"Newspaper_Strategy", "Gifting_Count", "Milestones_Scopes", "TradePort_Items",
	} {
		if _, has := doc.Option[opt]; !has {
			t.Fatalf("expected option %q in interface.json", opt)
		}
	}
	if !strings.Contains(rawStr, `"build_target"`) {
		t.Fatal("expected build_target case in Stamina_Category")
	}
}

func TestValidateSafeDefaultsBlocksResourceSpendDefaultCheck(t *testing.T) {
	doc := OrderedDoc{
		Group: []map[string]any{{"name": "daily"}, {"name": "events"}, {"name": "tools"}},
		Task: []map[string]any{
			{"name": "GiftAccomplices", "entry": "SP_GiftAccomplices", "default_check": true},
			{"name": "TradePortBuy", "entry": "SP_TradePortBuy", "default_check": true},
		},
	}
	errs := ValidateSafeDefaults(doc)
	foundGift, foundTrade := false, false
	for _, e := range errs {
		if strings.Contains(e, "GiftAccomplices") && strings.Contains(e, "redline") {
			foundGift = true
		}
		if strings.Contains(e, "TradePortBuy") && strings.Contains(e, "redline") {
			foundTrade = true
		}
	}
	if !foundGift || !foundTrade {
		t.Fatalf("expected SpendsResources redline errors for GiftAccomplices and TradePortBuy, got %v", errs)
	}
}

func TestValidateSafeDefaultsEnforcesRefillPolicyNone(t *testing.T) {
	doc := OrderedDoc{
		Group: []map[string]any{{"name": "daily"}, {"name": "events"}, {"name": "tools"}},
		Option: map[string]any{
			"SG_ClaimRewards":       map[string]any{"default_case": "Yes"},
			"Coffee_ClaimRewards":   map[string]any{"default_case": "Yes"},
			"Stamina_RefillPolicy":  map[string]any{"default_case": "Yes"},
			"SG_FreeTimeRefill":     map[string]any{"default_case": "Yes"},
			"Coffee_FreeTimeRefill": map[string]any{"default_case": "Yes"},
		},
	}
	errs := ValidateSafeDefaults(doc)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{"Stamina_RefillPolicy", "SG_FreeTimeRefill", "Coffee_FreeTimeRefill"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected ValidateSafeDefaults to reject non-none default for %s; errs=%v", want, errs)
		}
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

	langs := OrderedLanguages{
		"ko_kr": "locales/interface/ko_kr.json",
		"ja_jp": "locales/interface/ja_jp.json",
		"zh_cn": "locales/interface/zh_cn.json",
	}
	raw, err := json.Marshal(langs)
	if err != nil {
		t.Fatalf("OrderedLanguages.MarshalJSON() failed: %v", err)
	}
	want := `{"zh_cn":"locales/interface/zh_cn.json","ja_jp":"locales/interface/ja_jp.json","ko_kr":"locales/interface/ko_kr.json"}`
	if string(raw) != want {
		t.Fatalf("OrderedLanguages.MarshalJSON() = %s, want %s", raw, want)
	}
}
