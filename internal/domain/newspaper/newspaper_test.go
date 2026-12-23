package newspaper

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type fakeNewspaperDriver struct {
	drags        [][4]int
	clicks       [][2]int
	gotos        []ariadne.StateURI
	incomplete   bool
	leaveModal   bool
	publishHits  int
	completeHits int
	img          *image.RGBA
}

func (d *fakeNewspaperDriver) Capture() (*image.RGBA, error) { return d.img, nil }
func (d *fakeNewspaperDriver) Stopping() bool                { return false }
func (d *fakeNewspaperDriver) Sleep(time.Duration) error     { return nil }
func (d *fakeNewspaperDriver) Goto(u ariadne.StateURI) error {
	d.gotos = append(d.gotos, u)
	return nil
}
func (d *fakeNewspaperDriver) ClickRef(x, y int, _ contract.AnchorMode, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	if x == 1080 && y == 668 {
		d.publishHits++
	}
	if x == 1140 && y == 658 {
		d.completeHits++
	}
	return nil
}
func (d *fakeNewspaperDriver) DragRef(x1, y1, x2, y2 int, _ contract.AnchorMode, _ time.Duration, _ int, _ bool) error {
	d.drags = append(d.drags, [4]int{x1, y1, x2, y2})
	if len(d.drags) >= 4 {
		d.incomplete = false
	}
	return nil
}
func (d *fakeNewspaperDriver) OCR(_ *image.RGBA, roi contract.Rect, _ contract.AnchorMode) ([]vision.OCRLine, error) {
	switch roi.X {
	case 40:
		return []vision.OCRLine{{Text: "发报", Box: roi}}, nil
	case 945:
		if roi.Y == 642 {
			if d.incomplete {
				return []vision.OCRLine{{Text: "未完成版面选稿", Box: roi}}, nil
			}
			return []vision.OCRLine{{Text: "发布报纸", Box: roi}}, nil
		}
		return []vision.OCRLine{{Text: "待选讯息", Box: roi}}, nil
	case 1030:
		if d.publishHits > 0 && d.completeHits == 0 {
			return []vision.OCRLine{{Text: "完成工作", Box: roi}}, nil
		}
	case 360:
		if d.completeHits > 0 {
			return []vision.OCRLine{{Text: "已获得 20000 点击空白区域关闭", Box: roi}}, nil
		}
	case 540:
		if d.leaveModal {
			return []vision.OCRLine{{Text: "离开印版", Box: roi}}, nil
		}
	}
	return nil, nil
}

func TestLoadLayoutAndDragPublishFlow(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatalf("LoadLayout failed: %v", err)
	}
	if len(lay.DropSlots) != 4 || len(lay.CandidateCards) < 4 {
		t.Fatalf("expected 4 drop slots and >=4 candidate cards, got %d / %d", len(lay.DropSlots), len(lay.CandidateCards))
	}

	drv := &fakeNewspaperDriver{incomplete: true, img: image.NewRGBA(image.Rect(0, 0, 1280, 720))}
	res, err := Execute(drv, lay, DefaultParams())
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if !res.Succeeded || !res.Published || res.SlotsFilled != 4 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(drv.drags) != 4 || drv.publishHits != 1 || drv.completeHits != 1 {
		t.Fatalf("expected 4 drags, 1 publish, 1 complete_work click, got drags=%d pub=%d cw=%d", len(drv.drags), drv.publishHits, drv.completeHits)
	}
	last := drv.clicks[len(drv.clicks)-1]
	if last != lay.ClickPoints["overlay_dismiss"] {
		t.Fatalf("expected post-publish reward dismiss %v (direct to world), got %v", lay.ClickPoints["overlay_dismiss"], last)
	}
}

func TestPublishNewspaper_AbortsCleanlyWithLeaveConfirm(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	drv := &fakeNewspaperDriver{incomplete: true, leaveModal: true, img: image.NewRGBA(image.Rect(0, 0, 1280, 720))}
	// Override DragRef behavior by zeroing drag count check via incomplete staying true.
	res, err := Execute(&alwaysIncompleteDriver{fakeNewspaperDriver: drv}, lay, DefaultParams())
	if err != nil {
		t.Fatalf("expected clean exit on incomplete board, got err=%v", err)
	}
	if res.Published {
		t.Fatalf("must not click publish when CTA remains 未完成版面选稿: %+v", res)
	}
	foundConfirm := false
	for _, c := range drv.clicks {
		if c == lay.ClickPoints["leave_confirm"] {
			foundConfirm = true
		}
	}
	if !foundConfirm {
		t.Fatalf("expected leave_confirm click on 离开印版 modal, clicks=%v", drv.clicks)
	}
}

type alwaysIncompleteDriver struct{ *fakeNewspaperDriver }

func (d *alwaysIncompleteDriver) DragRef(x1, y1, x2, y2 int, a contract.AnchorMode, dur time.Duration, s int, r bool) error {
	d.drags = append(d.drags, [4]int{x1, y1, x2, y2})
	return nil
}
