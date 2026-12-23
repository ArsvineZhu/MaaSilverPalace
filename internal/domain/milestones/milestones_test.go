package milestones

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

type fakeMilestonesDriver struct {
	img      *image.RGBA
	gotos    []ariadne.StateURI
	clicks   [][2]int
	keys     []int
	district int
	claimed  map[string]bool
}

func (d *fakeMilestonesDriver) Capture() (*image.RGBA, error) { return d.img, nil }
func (d *fakeMilestonesDriver) Stopping() bool                { return false }
func (d *fakeMilestonesDriver) Sleep(time.Duration) error     { return nil }
func (d *fakeMilestonesDriver) Goto(u ariadne.StateURI) error {
	d.gotos = append(d.gotos, u)
	return nil
}
func (d *fakeMilestonesDriver) TapKey(vk int) error {
	d.keys = append(d.keys, vk)
	return nil
}
func (d *fakeMilestonesDriver) ClickRef(x, y int, _ contract.AnchorMode, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	if x == 270 && y == 558 {
		d.district++
	}
	return nil
}
func (d *fakeMilestonesDriver) ClickActual(x, y int, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	return nil
}
func (d *fakeMilestonesDriver) OCR(_ *image.RGBA, roi contract.Rect, _ contract.AnchorMode) ([]vision.OCRLine, error) {
	switch {
	case roi.X == 68 && roi.Y == 530:
		names := []string{"临河区", "福荣区", "临河区"}
		return []vision.OCRLine{{Text: names[min(d.district, len(names)-1)], Box: roi}}, nil
	case roi.X == 40 && roi.Y == 520:
		if !d.claimed["stage"] {
			d.claimed["stage"] = true
			return []vision.OCRLine{
				{Text: "前往", Box: contract.Rect{X: 200, Y: 540, W: 80, H: 30}},
				{Text: "领取", Box: contract.Rect{X: 500, Y: 540, W: 80, H: 30}},
			}, nil
		}
	case roi.X == 1110 && roi.Y == 140:
		if !d.claimed["ach"] {
			d.claimed["ach"] = true
			return []vision.OCRLine{
				{Text: "2026/12/13", Box: contract.Rect{X: 1120, Y: 180, W: 100, H: 25}},
				{Text: "领取", Box: contract.Rect{X: 1140, Y: 260, W: 80, H: 30}},
			}, nil
		}
	}
	return nil, nil
}

func fillBox(img *image.RGBA, center [2]int, half int, v uint8) {
	for y := center[1] - half; y <= center[1]+half; y++ {
		for x := center[0] - half; x <= center[0]+half; x++ {
			img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
}

func TestExplorationBoxGlowGateAndAllThreeScopes(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	fillBox(img, lay.ExplorationBoxes[0], lay.BoxGlowHalfPx, 80)  // claimed/locked ~80
	fillBox(img, lay.ExplorationBoxes[1], lay.BoxGlowHalfPx, 200) // glowing 40% box ~197.5
	fillBox(img, lay.ExplorationBoxes[2], lay.BoxGlowHalfPx, 82)
	fillBox(img, lay.ExplorationBoxes[3], lay.BoxGlowHalfPx, 78)

	if IsExplorationBoxClaimable(img, lay.ExplorationBoxes[0], lay) {
		t.Fatal("box 0 (v=80) must not be detected as claimable")
	}
	if !IsExplorationBoxClaimable(img, lay.ExplorationBoxes[1], lay) {
		t.Fatal("box 1 (v=200) must be detected as claimable")
	}

	drv := &fakeMilestonesDriver{img: img, claimed: map[string]bool{}}
	res, err := Execute(drv, lay, DefaultParams())
	if err != nil || !res.Succeeded {
		t.Fatalf("Execute failed: %+v err=%v", res, err)
	}
	if res.ExplorationClaimed == 0 || res.StagePlanClaimed != 1 || res.AchievementsClaimed != 1 {
		t.Fatalf("expected claims across all 3 scopes, got %+v", res)
	}
	for _, c := range drv.clicks {
		if c[0] == 240 && c[1] == 555 {
			t.Fatalf("must never click 前往 button in stage plan, clicks=%v", drv.clicks)
		}
	}
}
