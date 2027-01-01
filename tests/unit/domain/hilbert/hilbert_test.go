package hilbert_test

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/hilbert"
)

func TestContinuousRunsRequireCompletedRoomQuota(t *testing.T) {
	tracker := hilbert.NewRuntimeTracker()
	p := hilbert.DefaultParams()
	p.MaxRooms, p.Continuous, p.Runs = 2, true, 2
	tracker.Start(p)
	tracker.RecordRoomCleared("combat")
	if _, again := tracker.FinishRun(); again {
		t.Fatal("an interrupted run must not restart")
	}
	tracker.Start(p)
	for run := 1; run <= 2; run++ {
		tracker.RecordRoomCleared("combat")
		tracker.RecordRoomCleared("event")
		done, again := tracker.FinishRun()
		if done != run || again != (run < 2) {
			t.Fatalf("run %d: completed=%d continue=%v", run, done, again)
		}
		if again && !tracker.BeginNextRun() {
			t.Fatal("expected next run to begin")
		}
	}
}

func TestSettlementRetryOnlyWithinRunBudget(t *testing.T) {
	tracker := hilbert.NewRuntimeTracker()
	p := hilbert.DefaultParams()
	p.MaxRooms, p.Continuous, p.Runs = 2, true, 3
	tracker.Start(p)
	if tracker.CanRepeatAfterCurrentRun() {
		t.Fatal("an incomplete run must not be retried")
	}
	for run := 1; run <= 3; run++ {
		tracker.RecordRoomCleared("combat")
		tracker.RecordRoomCleared("combat")
		if got := tracker.CanRepeatAfterCurrentRun(); got != (run < 3) {
			t.Fatalf("run %d: retry = %v", run, got)
		}
		completed, again := tracker.FinishRun()
		if completed != run || again != (run < 3) {
			t.Fatalf("run %d: completed = %d, continue = %v", run, completed, again)
		}
		if again && !tracker.BeginNextRun() {
			t.Fatal("expected next run to begin")
		}
	}
}

func TestLoadHilbertLayoutAndDefaultDryRun(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	lay, err := hilbert.LoadLayout(dataDir)
	if err != nil {
		t.Fatalf("LoadLayout(%s) failed: %v", dataDir, err)
	}
	for _, requiredROI := range []string{"world_hud", "combat_objective", "door_scan", "refresh_meta", "refill_modal"} {
		if _, ok := lay.ROIs[requiredROI]; !ok {
			t.Fatalf("missing required Hilbert ROI %q in data/hilbert/layout.json", requiredROI)
		}
	}
	if len(lay.CardPositions) == 0 {
		t.Fatalf("expected non-empty card coordinates in Hilbert layout: %+v", lay)
	}

	p := hilbert.DefaultParams()
	if p.Tier < 1 || p.Difficulty < 1 || p.MaxRooms < 1 || !p.UseCatalystRefresh {
		t.Fatalf("DefaultParams invalid defaults: %+v", p)
	}
}

func TestHilbertCardScoringRefreshAndGoldenPortalDetection(t *testing.T) {
	carry := hilbert.CharacterSynergy{ID: "ashley", Element: "ignis", CarryPriority: 98}
	up := hilbert.ScoreCardText(0, "2/3 Lv1 > Lv2 发烟硫 普攻触发燃烧 高频", "blue", carry, true)
	plain := hilbert.ScoreCardText(1, "1/3 Lv1 寒水方 凝结 低频", "blue", carry, true)
	if up.Score <= plain.Score || !up.IsUpgrade {
		t.Fatalf("expected catalyst upgrade+element match to outscore plain card: up=%+v plain=%+v", up, plain)
	}
	enBurn := hilbert.ScoreCardText(0, "Ignis Crit Attack", "blue", carry, false)
	enPlain := hilbert.ScoreCardText(1, "Frost", "blue", carry, false)
	if enBurn.Score <= enPlain.Score {
		t.Fatalf("expected English ignis+crit card to outscore plain frost card: enBurn=%+v enPlain=%+v", enBurn, enPlain)
	}
	gold := hilbert.ScoreCardText(0, "冰镇潘趣 所有伤害均被视为暴击", "gold", carry, false)
	purple := hilbert.ScoreCardText(1, "行进的号角 攻击力提升", "purple", carry, false)
	if gold.Score <= purple.Score {
		t.Fatalf("expected gold courtesy card to outscore purple: gold=%+v purple=%+v", gold, purple)
	}

	cost, rem, ok := hilbert.ParseRefreshInfo("20 剩余次数: 2/2", "R 刷新", []string{"刷新"})
	if !ok || cost != 20 || rem != 2 {
		t.Fatalf("ParseRefreshInfo(zh) 异常: cost=%d rem=%d ok=%v", cost, rem, ok)
	}
	// 校验英文实机按钮「Refresh」与剩余次数解析。
	enCost, enRem, enOK := hilbert.ParseRefreshInfo("20 Remaining: 2/2", "R Refresh", []string{"Refresh"})
	if !enOK || enCost != 20 || enRem != 2 {
		t.Fatalf("ParseRefreshInfo(en) 异常: cost=%d rem=%d ok=%v", enCost, enRem, enOK)
	}
	if !hilbert.ShouldRefreshCatalyst(plain, 200, cost, rem) || hilbert.ShouldRefreshCatalyst(up, 200, cost, rem) {
		t.Fatalf("ShouldRefreshCatalyst unexpected for plain=%+v up=%+v", plain, up)
	}

	if hilbert.DoorPriority("首领", "balanced") <= hilbert.DoorPriority("补给商店", "balanced") ||
		hilbert.DoorPriority("补给商店", "balanced") <= hilbert.DoorPriority("战斗", "balanced") ||
		hilbert.DoorPriority("Boss", "balanced") <= hilbert.DoorPriority("Supplies Shop", "balanced") ||
		hilbert.DoorPriority("Supplies Shop", "balanced") <= hilbert.DoorPriority("Combat", "balanced") {
		t.Fatalf("DoorPriority 均衡策略优先级顺序异常")
	}

	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 260; y < 480; y++ {
		for x := 760; x < 840; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 225, G: 185, B: 85, A: 255})
		}
	}
	portals := hilbert.FindGoldenPortals(img)
	if len(portals) != 1 || portals[0].CenterX < 760 || portals[0].CenterX > 840 {
		t.Fatalf("FindGoldenPortals unexpected: %+v", portals)
	}

	// 干扰校验：角色金色头发区域 [180..540, 160..720] 必须被屏蔽，右侧偏移门洞保持可检测。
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
	occPortals := hilbert.FindGoldenPortals(occluded)
	if len(occPortals) != 1 || occPortals[0].CenterX < 890 {
		t.Fatalf("FindGoldenPortals with avatar hair interference = %+v, want single right-side doorway", occPortals)
	}
}

func TestHilbertRuntimeTrackerQuotaAndRoomReset(t *testing.T) {
	rt := hilbert.NewRuntimeTracker()
	rt.Reset(1)
	if reached, cleared, maxR := rt.QuotaReached(); reached || cleared != 0 || maxR != 1 {
		t.Fatalf("initial quota = (%v, %d, %d), want (false, 0, 1)", reached, cleared, maxR)
	}
	rt.WithNav(func(nav *hilbert.NavState) bool {
		nav.GrappleUsed = true
		nav.WalkSteps = 5
		return true
	})
	if !rt.SyncRoomNumber(2) {
		t.Fatalf("expected SyncRoomNumber(2) to detect room transition")
	}
	rt.WithNav(func(nav *hilbert.NavState) bool {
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
