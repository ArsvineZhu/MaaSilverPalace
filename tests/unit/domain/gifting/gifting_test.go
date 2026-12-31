package gifting_test

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/gifting"
)

func TestPlanGiftsUsesEligibleStacksInOrder(t *testing.T) {
	slots := []gifting.GiftSlotInfo{
		{Index: 0, Preference: gifting.PrefLiked, Rarity: gifting.RarityHigh},
		{Index: 1, Preference: gifting.PrefLiked, Rarity: gifting.RarityLow},
		{Index: 2, Preference: gifting.PrefLiked, Rarity: gifting.RarityHigh},
		{Index: 3, Preference: gifting.PrefDisliked, Rarity: gifting.RarityHigh},
	}
	candidates := gifting.SelectGiftCandidates(slots, "high_only")
	plan := gifting.PlanGifts(candidates, map[int]int{0: 1, 1: 5, 2: 4, 3: 9}, 3)
	if len(plan) != 3 || plan[0].Index != 0 || plan[1].Index != 2 || plan[2].Index != 2 {
		t.Fatalf("unexpected gift allocation: %+v", plan)
	}
}

func fillRect(img *image.RGBA, x0, y0, w, h int, col color.RGBA) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
}

func TestGiftBarClassificationHeartGoldLowDimmedAndDynamicStop(t *testing.T) {
	lay, err := gifting.LoadLayout(filepath.Join("..", "..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	// 槽位 0 (cx=72)：心形喜爱标记 + 金色高稀有度底条（实机 RGB 218,178,81）。
	fillRect(img, 52, 562, 40, 44, color.RGBA{R: 80, G: 80, B: 85, A: 255})
	fillRect(img, 56, 576, 12, 12, color.RGBA{R: 255, G: 112, B: 112, A: 255})
	fillRect(img, 48, 613, 48, 6, color.RGBA{R: 218, G: 178, B: 81, A: 255})
	// 槽位 1 (cx=136)：活跃低稀有度紫色底条（实机 RGB 194,152,251，无心形）。
	fillRect(img, 116, 562, 40, 44, color.RGBA{R: 75, G: 75, B: 80, A: 255})
	fillRect(img, 112, 613, 48, 6, color.RGBA{R: 194, G: 152, B: 251, A: 255})
	// 槽位 2 (cx=200)：暗化/不喜欢状态。
	fillRect(img, 180, 562, 40, 44, color.RGBA{R: 45, G: 45, B: 48, A: 255})
	fillRect(img, 176, 613, 48, 6, color.RGBA{R: 84, G: 74, B: 46, A: 255})
	// 槽位 3 (cx=264)：半透明暗底空槽位（亮度约 36，底条 <=31）。
	fillRect(img, 244, 562, 40, 44, color.RGBA{R: 36, G: 36, B: 38, A: 255})
	fillRect(img, 240, 613, 48, 6, color.RGBA{R: 25, G: 24, B: 26, A: 255})

	slots := gifting.ScanGiftBar(img, lay)
	if len(slots) != 3 {
		t.Fatalf("expected dynamic scan to stop at 3 owned slots, got %d", len(slots))
	}
	if slots[0].Preference != gifting.PrefLiked || slots[0].Rarity != gifting.RarityHigh {
		t.Fatalf("slot 0 want liked+high, got %+v", slots[0])
	}
	if slots[1].Preference != gifting.PrefNeutral || slots[1].Rarity != gifting.RarityLow || slots[1].PurplePx < lay.GiftBar.PurpleHSV.MinPixels {
		t.Fatalf("slot 1 want neutral+low purple, got %+v", slots[1])
	}
	if slots[2].Preference != gifting.PrefDisliked {
		t.Fatalf("slot 2 want disliked, got %+v", slots[2])
	}
	if low := gifting.SelectGiftCandidates(slots, "low_only"); len(low) != 1 || low[0].Index != 1 {
		t.Fatalf("low_only want slot 1, got %+v", low)
	}
	if high := gifting.SelectGiftCandidates(slots, "high_only"); len(high) != 1 || high[0].Index != 0 {
		t.Fatalf("high_only want slot 0, got %+v", high)
	}
}

func TestGiftingRosterResolutionAndTargetCommittedPipelineNoFallback(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "..", "data")
	roster, err := gifting.LoadCharacterRoster(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := roster.ResolveName("馨西亚二世"); !ok || id != "cynthia_ii" {
		t.Fatalf("expected 馨西亚二世 -> cynthia_ii, got %q (ok=%v)", id, ok)
	}
	if !gifting.IsAnyLikedTarget("any_liked") || gifting.IsAnyLikedTarget("cynthia_ii") {
		t.Fatalf("IsAnyLikedTarget unexpected")
	}

	pipePath := filepath.Join("..", "..", "..", "..", "assets", "resource", "base", "pipeline", "domains", "gifting", "gifting_flow.json")
	raw, err := os.ReadFile(pipePath)
	if err != nil {
		t.Fatalf("read gifting_flow.json: %v", err)
	}
	var pipe map[string]map[string]any
	if err := json.Unmarshal(raw, &pipe); err != nil {
		t.Fatalf("parse gifting_flow.json: %v", err)
	}
	// 强制约束 targetCommitted 不变量：一旦已点击进入目标，后续任何节点不得回退至选人循环或 E 键切人节点。
	for _, committedNode := range []string{
		"GiftAccomplices_TargetCommittedWait",
		"GiftAccomplices_CommitTimeoutAbort",
		"GiftAccomplices_GiftDrawerReady",
		"GiftAccomplices_DrawerLoop",
		"GiftAccomplices_NoSelectableGift",
		"GiftAccomplices_QuotaExhausted",
	} {
		node, ok := pipe[committedNode]
		if !ok {
			t.Fatalf("missing required targetCommitted node %q in gifting_flow.json", committedNode)
		}
		nodeBytes, _ := json.Marshal(node)
		if strings.Contains(string(nodeBytes), "GiftAccomplices_RosterNextE") || strings.Contains(string(nodeBytes), "GiftAccomplices_SelectTargetLoop") {
			t.Fatalf("R4.3 violation: committed node %q must never route back to roster/E advance: %s", committedNode, string(nodeBytes))
		}
	}
}

func TestInspectGiftSlotBrightBackgroundEmptyGuard(t *testing.T) {
	lay, err := gifting.LoadLayout(filepath.Join("..", "..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	// 构造高亮度暖色背景（MeanLuma > 32 且 barMean >= 48），但缺少真实卡牌底条边缘对比度（barMean - outMean < 18）。
	cx0 := lay.GiftBar.X0
	fillRect(img, cx0-30, 555, 160, 75, color.RGBA{R: 195, G: 175, B: 110, A: 255})
	s0 := gifting.InspectGiftSlot(img, 0, lay)
	if !s0.Empty {
		t.Fatalf("expected bright-background empty slot 0 to be classified Empty, got %+v", s0)
	}
	s1 := gifting.InspectGiftSlot(img, 1, lay)
	if !s1.Empty {
		t.Fatalf("expected bright-background empty slot 1 to be classified Empty, got %+v", s1)
	}
	if got := gifting.ScanGiftBar(img, lay); len(got) != 0 {
		t.Fatalf("expected ScanGiftBar to return 0 slots on bright empty background, got %d", len(got))
	}
}

func TestMatchTargetCharacterAnyLikedShortCircuit(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "..", "data")
	lay, err := gifting.LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	roster, err := gifting.LoadCharacterRoster(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// any_liked / 空串 / auto 目标必须零识别调用直接短路命中。
	for _, target := range []string{"any_liked", "", "auto"} {
		identifyCalls := 0
		box, rawDetail, matched, ok := gifting.MatchTargetCharacter(gifting.RunParams{Target: target}, lay, func() (string, gifting.CharacterRoster, bool) {
			identifyCalls++
			return "ashley", roster, true
		})
		if !ok {
			t.Fatalf("target=%q expected hit=true", target)
		}
		if identifyCalls != 0 {
			t.Fatalf("target=%q expected 0 identify calls, got %d", target, identifyCalls)
		}
		wantROI := lay.ROIs["gift_entry_btn"]
		if box[0] != wantROI[0] || box[1] != wantROI[1] || box[2] != wantROI[2] || box[3] != wantROI[3] {
			t.Fatalf("target=%q box = %v, want %v", target, box, wantROI)
		}
		if matched != "" {
			t.Fatalf("target=%q expected empty matched_char on short-circuit, got %q", target, matched)
		}
		var detail struct {
			Target          string `json:"target"`
			MatchedChar     string `json:"matched_char"`
			TargetCommitted bool   `json:"target_committed"`
		}
		if err := json.Unmarshal([]byte(rawDetail), &detail); err != nil {
			t.Fatalf("unmarshal detail: %v", err)
		}
		if !detail.TargetCommitted || detail.Target != target || detail.MatchedChar != "" {
			t.Fatalf("unexpected match detail: %+v", detail)
		}
	}

	// 指定角色名必须触发角色识别并严格匹配角色 ID。
	identifyCalls := 0
	_, rawDetail, matched, ok := gifting.MatchTargetCharacter(gifting.RunParams{Target: "馨西亚二世"}, lay, func() (string, gifting.CharacterRoster, bool) {
		identifyCalls++
		return "cynthia_ii", roster, true
	})
	if !ok || identifyCalls != 1 || matched != "cynthia_ii" || !strings.Contains(rawDetail, `"target_committed":true`) {
		t.Fatalf("specific target match failed: ok=%v calls=%d matched=%q detail=%s", ok, identifyCalls, matched, rawDetail)
	}

	if _, _, _, hit := gifting.MatchTargetCharacter(gifting.RunParams{Target: "cynthia_ii"}, lay, func() (string, gifting.CharacterRoster, bool) {
		return "ashley", roster, true
	}); hit {
		t.Fatal("mismatched character must return ok=false")
	}
}
