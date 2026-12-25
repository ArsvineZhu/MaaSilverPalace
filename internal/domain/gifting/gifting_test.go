package gifting

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fillRect(img *image.RGBA, x0, y0, w, h int, col color.RGBA) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
}

func TestGiftBarClassificationHeartGoldLowDimmedAndDynamicStop(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	// Slot 0 (cx=72): Liked + Gold High-Rarity bar (live RGB 218,178,81)
	fillRect(img, 52, 562, 40, 44, color.RGBA{R: 80, G: 80, B: 85, A: 255})
	fillRect(img, 56, 576, 12, 12, color.RGBA{R: 255, G: 112, B: 112, A: 255})
	fillRect(img, 48, 613, 48, 6, color.RGBA{R: 218, G: 178, B: 81, A: 255})
	// Slot 1 (cx=136): Active Low-Rarity Purple bar (live RGB 194,152,251, no heart)
	fillRect(img, 116, 562, 40, 44, color.RGBA{R: 75, G: 75, B: 80, A: 255})
	fillRect(img, 112, 613, 48, 6, color.RGBA{R: 194, G: 152, B: 251, A: 255})
	// Slot 2 (cx=200): Dimmed / Disliked
	fillRect(img, 180, 562, 40, 44, color.RGBA{R: 45, G: 45, B: 48, A: 255})
	fillRect(img, 176, 613, 48, 6, color.RGBA{R: 84, G: 74, B: 46, A: 255})
	// Slot 3 (cx=264): Empty slot over translucent dark background (~36 luma, bottom bar <=31)
	fillRect(img, 244, 562, 40, 44, color.RGBA{R: 36, G: 36, B: 38, A: 255})
	fillRect(img, 240, 613, 48, 6, color.RGBA{R: 25, G: 24, B: 26, A: 255})

	slots := ScanGiftBar(img, lay)
	if len(slots) != 3 {
		t.Fatalf("expected dynamic scan to stop at 3 owned slots, got %d", len(slots))
	}
	if slots[0].Preference != PrefLiked || slots[0].Rarity != RarityHigh {
		t.Fatalf("slot 0 want liked+high, got %+v", slots[0])
	}
	if slots[1].Preference != PrefNeutral || slots[1].Rarity != RarityLow || slots[1].PurplePx < lay.GiftBar.PurpleHSV.MinPixels {
		t.Fatalf("slot 1 want neutral+low purple, got %+v", slots[1])
	}
	if slots[2].Preference != PrefDisliked {
		t.Fatalf("slot 2 want disliked, got %+v", slots[2])
	}
	if low := SelectGiftCandidates(slots, "low_only"); len(low) != 1 || low[0].Index != 1 {
		t.Fatalf("low_only want slot 1, got %+v", low)
	}
	if high := SelectGiftCandidates(slots, "high_only"); len(high) != 1 || high[0].Index != 0 {
		t.Fatalf("high_only want slot 0, got %+v", high)
	}
}

func TestGiftingRosterResolutionAndTargetCommittedPipelineNoFallback(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	roster, err := LoadCharacterRoster(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := roster.ResolveName("馨西亚二世"); !ok || id != "cynthia_ii" {
		t.Fatalf("expected 馨西亚二世 -> cynthia_ii, got %q (ok=%v)", id, ok)
	}
	if !IsAnyLikedTarget("any_liked") || IsAnyLikedTarget("cynthia_ii") {
		t.Fatalf("IsAnyLikedTarget unexpected")
	}

	pipePath := filepath.Join("..", "..", "..", "assets", "resource", "base", "pipeline", "domains", "gifting", "gifting_flow.json")
	raw, err := os.ReadFile(pipePath)
	if err != nil {
		t.Fatalf("read gifting_flow.json: %v", err)
	}
	var pipe map[string]map[string]any
	if err := json.Unmarshal(raw, &pipe); err != nil {
		t.Fatalf("parse gifting_flow.json: %v", err)
	}
	// Enforce R4.3 targetCommitted invariant: once target is clicked/entered, no downstream node
	// may route back to SP_Gifting_SelectTargetLoop or SP_Gifting_RosterNextE.
	for _, committedNode := range []string{
		"SP_Gifting_TargetCommittedWait",
		"SP_Gifting_CommitTimeoutAbort",
		"SP_Gifting_GiftDrawerReady",
		"SP_Gifting_DrawerLoop",
		"SP_Gifting_NoSelectableGift",
		"SP_Gifting_QuotaExhausted",
	} {
		node, ok := pipe[committedNode]
		if !ok {
			t.Fatalf("missing required targetCommitted node %q in gifting_flow.json", committedNode)
		}
		nodeBytes, _ := json.Marshal(node)
		if strings.Contains(string(nodeBytes), "SP_Gifting_RosterNextE") || strings.Contains(string(nodeBytes), "SP_Gifting_SelectTargetLoop") {
			t.Fatalf("R4.3 violation: committed node %q must never route back to roster/E advance: %s", committedNode, string(nodeBytes))
		}
	}
}

func TestInspectGiftSlotBrightBackgroundEmptyGuard(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	// Adversarial bright/warm background at Slot 0 & Slot 1 exceeding MeanLuma > 32 and barMean >= 48,
	// without a real card's bottom rarity edge contrast (barMean - outMean < 18).
	cx0 := lay.GiftBar.X0
	fillRect(img, cx0-30, 555, 160, 75, color.RGBA{R: 195, G: 175, B: 110, A: 255})
	s0 := InspectGiftSlot(img, 0, lay)
	if !s0.Empty {
		t.Fatalf("expected bright-background empty slot 0 to be classified Empty, got %+v", s0)
	}
	s1 := InspectGiftSlot(img, 1, lay)
	if !s1.Empty {
		t.Fatalf("expected bright-background empty slot 1 to be classified Empty, got %+v", s1)
	}
	if got := ScanGiftBar(img, lay); len(got) != 0 {
		t.Fatalf("expected ScanGiftBar to return 0 slots on bright empty background, got %d", len(got))
	}
}
