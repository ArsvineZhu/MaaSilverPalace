package gifting

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type fakeGiftingDriver struct {
	img        *image.RGBA
	stage      string
	roster     []string
	rosterIdx  int
	modalText  string
	quotaText  string
	paidText   string
	selected   bool
	clicks     [][2]int
	wheels     []int
	keys       []int
	gotos      []ariadne.StateURI
	sentClicks int
}

func (d *fakeGiftingDriver) Capture() (*image.RGBA, error) { return d.img, nil }
func (d *fakeGiftingDriver) Stopping() bool                { return false }
func (d *fakeGiftingDriver) Sleep(time.Duration) error     { return nil }
func (d *fakeGiftingDriver) Goto(u ariadne.StateURI) error {
	d.gotos = append(d.gotos, u)
	if u == ariadne.URIMenuAccomplices {
		d.stage = "accomplices"
	}
	return nil
}
func (d *fakeGiftingDriver) DragRef(_, _, _, _ int, _ contract.AnchorMode, _ time.Duration, _ int, _ bool) error {
	return nil
}
func (d *fakeGiftingDriver) MouseWheel(delta int) error {
	d.wheels = append(d.wheels, delta)
	return nil
}
func (d *fakeGiftingDriver) TapKey(vk int) error {
	d.keys = append(d.keys, vk)
	if vk == platform.VKE && d.stage == "accomplices" && len(d.roster) > 0 {
		d.rosterIdx = (d.rosterIdx + 1) % len(d.roster)
	}
	if vk == platform.VKF && d.stage == "agency" {
		d.stage = "talk_menu"
	}
	return nil
}
func (d *fakeGiftingDriver) ClickRef(x, y int, _ contract.AnchorMode, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	switch {
	case x == 544 && y == 195:
		d.stage = "teleport_modal"
	case x == 754 && y == 428:
		d.stage = "agency"
	case x == 1015 && y == 375:
		d.stage = "gift_drawer"
	case y == 594:
		d.selected = true
	case x == 1170 && y == 665:
		d.sentClicks++
		d.selected = false
	case x == 1179 && y == 42:
		d.stage = "world"
	}
	return nil
}
func (d *fakeGiftingDriver) OCR(_ *image.RGBA, roi contract.Rect, _ contract.AnchorMode) ([]vision.OCRLine, error) {
	if roi.X == 300 && roi.Y == 150 && d.paidText != "" {
		return []vision.OCRLine{{Text: d.paidText, Box: roi}}, nil
	}
	switch d.stage {
	case "accomplices":
		if roi.X == 40 && roi.Y == 15 {
			return []vision.OCRLine{{Text: "侧写", Box: roi}}, nil
		}
		if roi.X == 180 && roi.Y == 192 && len(d.roster) > 0 {
			return []vision.OCRLine{{Text: d.roster[d.rosterIdx], Box: roi}}, nil
		}
	case "teleport_modal":
		if roi.X == 440 {
			txt := d.modalText
			if txt == "" {
				txt = "是否返回事务所，向厄什栗赠送礼物？"
			}
			return []vision.OCRLine{{Text: txt, Box: roi}}, nil
		}
	case "agency":
		if roi.X == 660 {
			return []vision.OCRLine{{Text: "互动 对话", Box: roi}}, nil
		}
	case "talk_menu":
		if roi.X == 925 {
			return []vision.OCRLine{{Text: "赠送礼物", Box: roi}}, nil
		}
	case "gift_drawer":
		if roi.X == 40 && roi.Y == 15 {
			return []vision.OCRLine{{Text: "赠送礼物", Box: roi}}, nil
		}
		if roi.X == 1115 {
			return []vision.OCRLine{{Text: d.quotaText, Box: roi}}, nil
		}
		if roi.X == 1085 {
			if d.selected {
				return []vision.OCRLine{{Text: "赠送", Box: roi}}, nil
			}
			return []vision.OCRLine{{Text: "请选择要赠送的礼物", Box: roi}}, nil
		}
	}
	return nil, nil
}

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
	// Slot 0 (cx=72): Liked ♥ + Gold High-Rarity bar (live RGB 218,178,81)
	fillRect(img, 52, 572, 40, 44, color.RGBA{R: 80, G: 80, B: 85, A: 255})
	fillRect(img, 48, 568, 10, 10, color.RGBA{R: 230, G: 30, B: 45, A: 255}) // Heart ♥ (100 red px)
	fillRect(img, 48, 613, 48, 6, color.RGBA{R: 218, G: 178, B: 81, A: 255}) // Gold bar
	// Slot 1 (cx=135): Active Low-Rarity Purple bar (live RGB 132,110,189, no heart)
	fillRect(img, 115, 572, 40, 44, color.RGBA{R: 75, G: 75, B: 80, A: 255})
	fillRect(img, 111, 613, 48, 6, color.RGBA{R: 132, G: 110, B: 189, A: 255})
	// Slot 2 (cx=198): Dimmed / Disliked (⊘)
	fillRect(img, 178, 572, 40, 44, color.RGBA{R: 45, G: 45, B: 48, A: 255})
	fillRect(img, 174, 613, 48, 6, color.RGBA{R: 75, G: 70, B: 70, A: 255})
	// Slots 3..15 remain dark empty (luma=0 <= 32) -> dynamic stop!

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

func TestGifting_FullRosterNamedSearchDualModalsAndRedlines(t *testing.T) {
	dataDir := filepath.Join("..", "..", "..", "data")
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	roster, err := LoadCharacterRoster(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	fillRect(img, 52, 572, 40, 44, color.RGBA{R: 85, G: 85, B: 90, A: 255})
	fillRect(img, 48, 568, 10, 10, color.RGBA{R: 230, G: 30, B: 45, A: 255})
	fillRect(img, 48, 613, 48, 6, color.RGBA{R: 220, G: 175, B: 45, A: 255})

	// Named target search via E key across roster + non-resident teleport modal.
	drv := &fakeGiftingDriver{
		img:       img,
		stage:     "accomplices",
		roster:    []string{"厄什栗", "阿芙", "馨西亚二世"},
		modalText: "馨西亚二世暂未被邀请来访，是否前往事务所门口向馨西亚二世赠送礼物？",
		quotaText: "今日可接受 3/3 今日可赠送: 12",
	}
	p := DefaultParams()
	p.Target = "cynthia_ii"
	res, err := Execute(drv, lay, roster, nil, p)
	if err != nil || !res.Succeeded || res.GiftsSent != 1 || res.TargetCharacter != "cynthia_ii" {
		t.Fatalf("named roster E-walk failed: %+v err=%v", res, err)
	}

	// Quota exhausted & paid redline guards.
	drvQuota := &fakeGiftingDriver{img: img, stage: "gift_drawer", quotaText: "今日可接受 0/3"}
	resQ, err := Execute(drvQuota, lay, roster, nil, DefaultParams())
	if err != nil || !resQ.Succeeded || resQ.StopReason != "quota_exhausted" {
		t.Fatalf("expected quota_exhausted, got %+v err=%v", resQ, err)
	}
	drvPaid := &fakeGiftingDriver{img: img, stage: "gift_drawer", quotaText: "今日可接受 3/3", paidText: "前往商城购买礼物"}
	if _, err := Execute(drvPaid, lay, roster, nil, DefaultParams()); !contract.IsRedline(err) {
		t.Fatalf("expected SAFETY_REDLINE_BLOCKED on paid modal, got %v", err)
	}
}
