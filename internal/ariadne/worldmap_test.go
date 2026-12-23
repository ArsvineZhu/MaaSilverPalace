package ariadne

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestWorldMap_DisambigListAndWrongPinRecovery(t *testing.T) {
	cfg := config.Default().Navigation
	scene := "map_open"
	var wheelDeltas []int
	var refClicks, actualClicks [][2]int

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch scene {
		case "map_open":
			if r.X <= 50 && r.Y <= 25 {
				return []vision.OCRLine{{Text: "临河区探索度57%", Score: 0.99, Box: r}}, nil
			}
			if r.X >= 200 && r.W >= 500 {
				return []vision.OCRLine{{Text: "咖啡工坊", Score: 0.98, Box: contract.Rect{X: 350, Y: 540, W: 60, H: 24}}}, nil
			}
		case "disambig":
			if r.X >= 200 && r.W >= 500 {
				return []vision.OCRLine{
					{Text: "传声管咖啡厅", Score: 0.98, Box: contract.Rect{X: 860, Y: 370, W: 160, H: 30}},
					{Text: "咖啡工坊", Score: 0.99, Box: contract.Rect{X: 860, Y: 410, W: 160, H: 30}},
				}, nil
			}
		case "wrong_drawer":
			if r.X >= 860 && r.Y <= 30 {
				return []vision.OCRLine{{Text: "木炭烤吧", Score: 0.99, Box: r}}, nil
			}
			if r.Y >= 620 {
				return []vision.OCRLine{{Text: "前往", Score: 0.99, Box: r}}, nil
			}
		case "right_drawer":
			if r.X >= 860 && r.Y <= 30 {
				return []vision.OCRLine{{Text: "咖啡工坊", Score: 0.99, Box: r}}, nil
			}
			if r.Y >= 620 {
				return []vision.OCRLine{{Text: "快速移动", Score: 0.99, Box: r}}, nil
			}
		}
		return nil, nil
	})

	wm := NewWorldMap(eng, nil, cfg)
	sceneImgs := map[string]*image.RGBA{
		"map_open":     makeSolidRGBA(color.RGBA{R: 110, G: 120, B: 135, A: 255}),
		"disambig":     makeSolidRGBA(color.RGBA{R: 140, G: 150, B: 165, A: 255}),
		"wrong_drawer": makeSolidRGBA(color.RGBA{R: 175, G: 185, B: 195, A: 255}),
		"right_drawer": makeSolidRGBA(color.RGBA{R: 210, G: 220, B: 230, A: 255}),
	}
	wm.captureFn = func() (*image.RGBA, error) { return sceneImgs[scene], nil }
	wm.wheelFn = func(d int) error { wheelDeltas = append(wheelDeltas, d); return nil }
	wm.sleepFn = func(_ time.Duration) error { return nil }
	wm.tapKeyFn = func(_ int) error { return nil }
	wm.dragFn = func(_, _, _, _ int) error { return nil }
	wm.clickRefFn = func(x, y int, _ contract.AnchorMode, _ bool) error {
		refClicks = append(refClicks, [2]int{x, y})
		if scene == "wrong_drawer" && x == wm.layout.EmptyDismissXY[0] {
			scene = "map_open"
		}
		return nil
	}
	clickStep := 0
	wm.clickActualFn = func(x, y int, _ bool) error {
		actualClicks = append(actualClicks, [2]int{x, y})
		clickStep++
		switch clickStep {
		case 1:
			scene = "disambig"
		case 2:
			scene = "wrong_drawer" // First pick hits wrong drawer; must dismiss & retry.
		case 3:
			scene = "right_drawer"
		}
		return nil
	}

	err := wm.TeleportTo(nil, MapTarget{
		PinKeywords: map[string][]string{"zh_cn": {"咖啡工坊"}, "en_us": {"Coffeehouse"}},
		Action:      MapActionFastTravel,
		ResetZoom:   true,
	})
	if err != nil {
		t.Fatalf("TeleportTo failed: %v (refClicks=%v actualClicks=%v)", err, refClicks, actualClicks)
	}
	if len(wheelDeltas) < cfg.MapZoomResetTicks {
		t.Fatalf("expected deterministic zoom reset wheel ticks >= %d, got %v", cfg.MapZoomResetTicks, wheelDeltas)
	}
	foundFastTravel := false
	wantXY := wm.layout.Buttons[MapActionFastTravel].XY
	for _, c := range refClicks {
		if c == wantXY {
			foundFastTravel = true
		}
	}
	if !foundFastTravel {
		t.Fatalf("expected fast_travel click %v, got refClicks=%v", wantXY, refClicks)
	}
}
