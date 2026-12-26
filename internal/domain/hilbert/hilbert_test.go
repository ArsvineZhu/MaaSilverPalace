package hilbert

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
)

func TestLoadHilbertLayoutAndDefaultDryRun(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatalf("LoadLayout(%s) failed: %v", dataDir, err)
	}
	for _, requiredROI := range []string{"world_hud", "combat_objective", "door_scan", "refresh_meta", "refill_modal"} {
		if _, ok := lay.ROIs[requiredROI]; !ok {
			t.Fatalf("missing required Hilbert ROI %q in data/hilbert/layout.json", requiredROI)
		}
	}
	if len(lay.CardPositions) == 0 || len(lay.TierPositions) == 0 || len(lay.DifficultyPositions) == 0 {
		t.Fatalf("expected non-empty tier, difficulty, and card coordinates in Hilbert layout: %+v", lay)
	}

	p := DefaultParams()
	if p.Tier < 1 || p.Difficulty < 1 || p.MaxRooms < 1 || !p.UseSettingsGuard || !p.RestoreSettingsOnExit || !p.UseCatalystRefresh {
		t.Fatalf("DefaultParams invalid defaults: %+v", p)
	}
}

func TestHilbertCardScoringRefreshAndGoldenPortalDetection(t *testing.T) {
	carry := CharacterSynergy{ID: "ashley", Element: "ignis", CarryPriority: 98}
	up := scoreCardText(0, "2/3 Lv1 > Lv2 发烟硫 普攻触发燃烧 高频", "blue", carry, true)
	plain := scoreCardText(1, "1/3 Lv1 寒水方 凝结 低频", "blue", carry, true)
	if up.Score <= plain.Score || !up.IsUpgrade {
		t.Fatalf("expected catalyst upgrade+element match to outscore plain card: up=%+v plain=%+v", up, plain)
	}
	enBurn := scoreCardText(0, "Ignis Crit Attack", "blue", carry, false)
	enPlain := scoreCardText(1, "Frost", "blue", carry, false)
	if enBurn.Score <= enPlain.Score {
		t.Fatalf("expected English ignis+crit card to outscore plain frost card: enBurn=%+v enPlain=%+v", enBurn, enPlain)
	}
	gold := scoreCardText(0, "冰镇潘趣 所有伤害均被视为暴击", "gold", carry, false)
	purple := scoreCardText(1, "行进的号角 攻击力提升", "purple", carry, false)
	if gold.Score <= purple.Score {
		t.Fatalf("expected gold courtesy card to outscore purple: gold=%+v purple=%+v", gold, purple)
	}

	cost, rem, ok := ParseRefreshInfo("20 剩余次数: 2/2", "R 刷新", []string{"刷新"})
	if !ok || cost != 20 || rem != 2 {
		t.Fatalf("ParseRefreshInfo unexpected: cost=%d rem=%d ok=%v", cost, rem, ok)
	}
	if !ShouldRefreshCatalyst(plain, 200, cost, rem) || ShouldRefreshCatalyst(up, 200, cost, rem) {
		t.Fatalf("ShouldRefreshCatalyst unexpected for plain=%+v up=%+v", plain, up)
	}

	if DoorPriority("首领", "balanced") <= DoorPriority("补给商店", "balanced") ||
		DoorPriority("补给商店", "balanced") <= DoorPriority("战斗", "balanced") ||
		DoorPriority("Boss", "balanced") <= DoorPriority("Shop", "balanced") ||
		DoorPriority("Supply", "balanced") <= DoorPriority("Combat", "balanced") {
		t.Fatalf("DoorPriority balanced order broken")
	}

	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 260; y < 480; y++ {
		for x := 760; x < 840; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 225, G: 185, B: 85, A: 255})
		}
	}
	portals := FindGoldenPortals(img)
	if len(portals) != 1 || portals[0].CenterX < 760 || portals[0].CenterX > 840 {
		t.Fatalf("FindGoldenPortals unexpected: %+v", portals)
	}

	// Interference check: bright golden avatar hair in [180..540, 160..720] must be masked out,
	// while an off-center right-side doorway remains detectable.
	occluded := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 220; y < 520; y++ {
		for x := 250; x < 420; x++ {
			occluded.SetRGBA(x, y, color.RGBA{R: 240, G: 185, B: 60, A: 255})
		}
	}
	for y := 280; y < 440; y++ {
		for x := 900; x < 960; x++ {
			occluded.SetRGBA(x, y, color.RGBA{R: 225, G: 180, B: 80, A: 255})
		}
	}
	occPortals := FindGoldenPortals(occluded)
	if len(occPortals) != 1 || occPortals[0].CenterX < 890 {
		t.Fatalf("FindGoldenPortals with avatar hair interference = %+v, want single right-side doorway", occPortals)
	}
}

func TestHilbertRuntimeTrackerQuotaAndRoomReset(t *testing.T) {
	rt := NewRuntimeTracker()
	rt.Reset(1)
	if reached, cleared, maxR := rt.QuotaReached(); reached || cleared != 0 || maxR != 1 {
		t.Fatalf("initial quota = (%v, %d, %d), want (false, 0, 1)", reached, cleared, maxR)
	}
	rt.WithNav(func(nav *NavState) bool {
		nav.GrappleUsed = true
		nav.WalkSteps = 5
		return true
	})
	if !rt.SyncRoomNumber(2) {
		t.Fatalf("expected SyncRoomNumber(2) to detect room transition")
	}
	rt.WithNav(func(nav *NavState) bool {
		if nav.GrappleUsed || nav.WalkSteps != 0 {
			t.Fatalf("expected nav reset on room transition, got %+v", nav)
		}
		return true
	})
	cleared, maxR := rt.RecordCombatVictory()
	if cleared != 1 || maxR != 1 {
		t.Fatalf("RecordCombatVictory = (%d, %d), want (1, 1)", cleared, maxR)
	}
	if reached, _, _ := rt.QuotaReached(); !reached {
		t.Fatalf("expected quota reached after 1/1 combat victory")
	}
	rt.Reset(3)
	if reached, cleared, maxR := rt.QuotaReached(); reached || cleared != 0 || maxR != 3 {
		t.Fatalf("after Reset(3): quota = (%v, %d, %d), want (false, 0, 3)", reached, cleared, maxR)
	}
}
