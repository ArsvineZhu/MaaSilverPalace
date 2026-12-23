package dailies

import (
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func TestLookupTaskAliasesAndDefaultProfileZeroSpend(t *testing.T) {
	prof := DefaultProfile()
	if !prof.ReturnWorld || len(prof.Tasks) == 0 {
		t.Fatalf("DefaultProfile invalid: %+v", prof)
	}
	for _, alias := range []string{"mail", "SP_ClaimMail", "estate", "todo", "pass", "events", "stamina"} {
		if _, ok := LookupTask(alias); !ok {
			t.Fatalf("expected LookupTask(%q) to succeed", alias)
		}
	}

	// Default plan compilation without --allow-stamina must succeed because stamina spend tasks default to disabled.
	steps, err := CompilePlan(prof, nil, false)
	if err != nil || len(steps) == 0 {
		t.Fatalf("CompilePlan(DefaultProfile, allowStamina=false) failed: steps=%d err=%v", len(steps), err)
	}
	last := steps[len(steps)-1]
	if last.Entry != "SP_EnsureMainWorld" {
		t.Fatalf("expected trailing return_world step SP_EnsureMainWorld, got %+v", last)
	}
}

func TestCompilePlanBlocksStaminaWhenUnauthorized(t *testing.T) {
	on := true
	prof := DailyProfile{
		SchemaVersion: 1,
		ReturnWorld:   false,
		Tasks: []ProfileTask{
			{Name: "stamina", Enabled: &on},
		},
	}
	_, err := CompilePlan(prof, nil, false)
	if !contract.IsRedline(err) {
		t.Fatalf("expected CompilePlan with enabled stamina and allowStamina=false to return redline fault, got %v", err)
	}
	steps, err := CompilePlan(prof, nil, true)
	if err != nil || len(steps) != 1 {
		t.Fatalf("CompilePlan with allowStamina=true failed: steps=%d err=%v", len(steps), err)
	}
}

func TestProfileDiskRoundTripAndDryRunExecution(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "daily_profile.json")
	orig := DefaultProfile()
	if err := WriteProfile(dst, orig, false); err != nil {
		t.Fatalf("WriteProfile failed: %v", err)
	}
	if err := WriteProfile(dst, orig, false); err == nil {
		t.Fatal("expected WriteProfile with overwrite=false on existing file to fail")
	}
	loaded, err := LoadProfile(dst)
	if err != nil || len(loaded.Tasks) != len(orig.Tasks) {
		t.Fatalf("LoadProfile mismatch: len=%d err=%v", len(loaded.Tasks), err)
	}

	steps, err := CompilePlan(loaded, []string{"mail", "estate"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := ExecutePlan(nil, steps, true)
	if err != nil || !rep.DryRun || len(rep.Planned) != len(steps) {
		t.Fatalf("ExecutePlan dry-run unexpected report: %+v err=%v", rep, err)
	}
}
