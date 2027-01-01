package dailies_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/dailies"
)

func TestLookupTaskAliasesAndDefaultProfile(t *testing.T) {
	prof := dailies.DefaultProfile()
	if !prof.ReturnWorld || len(prof.Tasks) == 0 {
		t.Fatalf("DefaultProfile invalid: %+v", prof)
	}
	for _, alias := range []string{"mail", "ClaimMail_Start", "estate", "todo", "pass", "events", "stamina"} {
		if _, ok := dailies.LookupTask(alias); !ok {
			t.Fatalf("expected LookupTask(%q) to succeed", alias)
		}
	}

	// 默认日常包含历练，执行时需要明确授权体力消耗。
	if _, err := dailies.CompilePlan(prof, nil, false); contract.CodeOf(err) != contract.ErrSafetyRedlineBlocked {
		t.Fatalf("expected stamina authorization, got %v", err)
	}
	steps, err := dailies.CompilePlan(prof, nil, true)
	if err != nil || len(steps) == 0 {
		t.Fatalf("CompilePlan(DefaultProfile, allowStamina=true) failed: steps=%d err=%v", len(steps), err)
	}
	last := steps[len(steps)-1]
	if last.TaskName != "CloseGame" || last.Entry != "CloseGame_Start" {
		t.Fatalf("expected the enabled close-game task to finish the daily plan, got %+v", last)
	}
}

func TestBuiltinTasksMatchInterfaceManifest(t *testing.T) {
	assetsDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "assets"))
	rawIface, err := os.ReadFile(filepath.Join(assetsDir, "interface.json"))
	if err != nil {
		t.Fatalf("read interface.json: %v", err)
	}
	var iface struct {
		Import []string `json:"import"`
	}
	if err := json.Unmarshal(rawIface, &iface); err != nil {
		t.Fatalf("parse interface.json: %v", err)
	}
	byName := make(map[string]dailies.TaskSpec, len(dailies.BuiltinTasks))
	for _, spec := range dailies.BuiltinTasks {
		byName[spec.TaskName] = spec
	}
	seen := map[string]bool{}
	for _, imp := range iface.Import {
		rawTask, err := os.ReadFile(filepath.Join(assetsDir, imp))
		if err != nil {
			t.Fatalf("read imported %s: %v", imp, err)
		}
		var doc struct {
			Task []struct {
				Name         string `json:"name"`
				Entry        string `json:"entry"`
				DefaultCheck bool   `json:"default_check"`
			} `json:"task"`
		}
		if err := json.Unmarshal(rawTask, &doc); err != nil {
			t.Fatalf("parse %s: %v", imp, err)
		}
		for _, tk := range doc.Task {
			seen[tk.Name] = true
			spec, ok := byName[tk.Name]
			if !ok {
				t.Fatalf("interface task %q (%s) missing from dailies.BuiltinTasks", tk.Name, tk.Entry)
			}
			if spec.Entry != tk.Entry {
				t.Fatalf("task %q entry mismatch: BuiltinTasks=%q interface=%q", tk.Name, spec.Entry, tk.Entry)
			}
			if spec.DefaultEnabled != tk.DefaultCheck {
				t.Fatalf("task %q DefaultEnabled=%v, interface default_check=%v", tk.Name, spec.DefaultEnabled, tk.DefaultCheck)
			}
		}
	}
	for _, spec := range dailies.BuiltinTasks {
		if !seen[spec.TaskName] {
			t.Fatalf("stale BuiltinTasks entry %q not declared in assets/interface.json", spec.TaskName)
		}
	}
}

func TestCompilePlanBlocksStaminaWhenUnauthorized(t *testing.T) {
	on := true
	prof := dailies.DailyProfile{
		SchemaVersion: 1,
		ReturnWorld:   false,
		Tasks: []dailies.ProfileTask{
			{Name: "stamina", Enabled: &on},
		},
	}
	_, err := dailies.CompilePlan(prof, nil, false)
	if contract.CodeOf(err) != contract.ErrSafetyRedlineBlocked {
		t.Fatalf("expected CompilePlan with enabled stamina and allowStamina=false to return redline fault, got %v", err)
	}
	steps, err := dailies.CompilePlan(prof, nil, true)
	if err != nil || len(steps) != 1 {
		t.Fatalf("CompilePlan with allowStamina=true failed: steps=%d err=%v", len(steps), err)
	}
}

func TestProfileDiskRoundTripAndDryRunExecution(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "daily_profile.json")
	orig := dailies.DefaultProfile()
	if err := dailies.WriteProfile(dst, orig, false); err != nil {
		t.Fatalf("WriteProfile failed: %v", err)
	}
	if err := dailies.WriteProfile(dst, orig, false); err == nil {
		t.Fatal("expected WriteProfile with overwrite=false on existing file to fail")
	}
	loaded, err := dailies.LoadProfile(dst)
	if err != nil || len(loaded.Tasks) != len(orig.Tasks) {
		t.Fatalf("LoadProfile mismatch: len=%d err=%v", len(loaded.Tasks), err)
	}

	steps, err := dailies.CompilePlan(loaded, []string{"mail", "estate"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[len(steps)-1].TaskName != "ReturnMainWorld" {
		t.Fatalf("CompilePlan(mail, estate) unexpected steps: %+v", steps)
	}
}
