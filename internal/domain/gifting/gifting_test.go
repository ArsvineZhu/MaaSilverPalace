package gifting

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type fakeGiftingDriver struct {
	img        *image.RGBA
	stage      string
	quotaText  string
	paidText   string
	selected   bool
	rejectChar bool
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
	return nil
}
func (d *fakeGiftingDriver) MouseWheel(delta int) error {
	d.wheels = append(d.wheels, delta)
	return nil
}
func (d *fakeGiftingDriver) TapKey(vk int) error {
	d.keys = append(d.keys, vk)
	if d.stage == "agency" {
		d.stage = "talk_menu"
	}
	return nil
}
func (d *fakeGiftingDriver) ClickRef(x, y int, _ contract.AnchorMode, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	switch {
	case x == 410 && y == 42:
		d.rejectChar = false
	case x == 544 && y == 195:
		d.stage = "teleport_modal"
	case x == 754 && y == 428:
		d.stage = "agency"
	case x == 1015 && y == 375:
		d.stage = "gift_drawer"
	case y == 594:
		if !d.rejectChar {
			d.selected = true
		}
	case x == 1170 && y == 665:
		d.sentClicks++
		d.selected = false
	case x == 1179 && y == 42:
		d.stage = "accomplices"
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
	case "teleport_modal":
		if roi.X == 440 {
			return []vision.OCRLine{{Text: "是否返回事务所赠送礼物", Box: roi}}, nil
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

func paintCard(img *image.RGBA, cx, cy, half int, col color.RGBA) {
	for y := cy - half; y <= cy+half; y++ {
		for x := cx - half; x <= cx+half; x++ {
			img.SetRGBA(x, y, col)
		}
	}
}

func TestGifting_SkipsRedBadgedDislikedGiftsAndFullAgencyFlow(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	// Slot 0 has red prohibited badge (R>150, G<70, B<70) -> must skip!
	paintCard(img, 72, 594, 14, color.RGBA{R: 210, G: 30, B: 30, A: 255})
	// Slot 1 is a valid neutral/bright owned gift -> must pick!
	paintCard(img, 135, 594, 14, color.RGBA{R: 160, G: 170, B: 185, A: 255})

	if !IsDislikedGiftCard(img, lay.GiftSlots[0], lay) {
		t.Fatal("expected slot 0 red badge to be detected as disliked")
	}
	if IsDislikedGiftCard(img, lay.GiftSlots[1], lay) {
		t.Fatal("expected slot 1 neutral card to be eligible")
	}

	drv := &fakeGiftingDriver{img: img, stage: "accomplices", quotaText: "今日可接受 3/3 今日可赠送: 12"}
	res, err := Execute(drv, lay, DefaultParams())
	if err != nil || !res.Succeeded || res.GiftsSent != 1 {
		t.Fatalf("unexpected gifting result: %+v err=%v", res, err)
	}
	if len(drv.wheels) == 0 || drv.wheels[0] != -120 {
		t.Fatalf("expected MouseWheel(-120) to select 对话, got %v", drv.wheels)
	}
	for _, c := range drv.clicks {
		if c == lay.GiftSlots[0] {
			t.Fatalf("must never click disliked red-badged slot 0, clicks=%v", drv.clicks)
		}
	}
}

func TestGifting_QuotaExhaustedAndPaidGuardAbort(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	drvQuota := &fakeGiftingDriver{img: img, stage: "gift_drawer", quotaText: "今日可接受 0/3"}
	res, err := Execute(drvQuota, lay, DefaultParams())
	if err != nil || !res.Succeeded || res.StopReason != "quota_exhausted" || res.GiftsSent != 0 {
		t.Fatalf("expected clean quota_exhausted exit, got %+v err=%v", res, err)
	}

	drvPaid := &fakeGiftingDriver{img: img, stage: "gift_drawer", quotaText: "今日可接受 3/3", paidText: "前往商城购买礼物"}
	_, err = Execute(drvPaid, lay, DefaultParams())
	if !contract.IsRedline(err) {
		t.Fatalf("expected SAFETY_REDLINE_BLOCKED on paid/buy prompt, got %v", err)
	}

	// All slots rejected on accomplice 1 -> cycles to slot_2 (410,42) and succeeds.
	paintCard(img, 72, 594, 14, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	drvCycle := &fakeGiftingDriver{img: img, stage: "gift_drawer", quotaText: "今日可接受 3/3", rejectChar: true}
	resC, err := Execute(drvCycle, lay, DefaultParams())
	if err != nil || !resC.Succeeded || resC.GiftsSent != 1 || resC.SkippedBad == 0 {
		t.Fatalf("expected accomplice cycle to slot_2 and succeed, got %+v err=%v", resC, err)
	}
}
