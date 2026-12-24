package bounties

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestLoadBountiesLayoutAndClueReticleMasking(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatalf("LoadLayout(%s) failed: %v", dataDir, err)
	}
	if len(lay.SubNodePositions) == 0 || len(lay.ROIs) == 0 || len(lay.ClickPoints) == 0 {
		t.Fatalf("incomplete bounties layout: %+v", lay)
	}
	for _, k := range []string{"poster_0", "poster_1", "poster_2", "board_action", "board_records_btn"} {
		if _, ok := lay.ClickPoints[k]; !ok {
			t.Fatalf("missing physical board click point %q", k)
		}
	}
	for _, k := range []string{"poster_wall", "poster_refreshing", "board_accepted"} {
		if _, ok := lay.OCRKeywords[k]; !ok {
			t.Fatalf("missing physical board keyword set %q", k)
		}
	}

	// Build a distinctive 28x28 clue eye template.
	stamp := image.NewRGBA(image.Rect(0, 0, 28, 28))
	for y := range 28 {
		for x := range 28 {
			dx, dy := x-14, y-14
			d2 := dx*dx + dy*dy
			v := uint8(28)
			if (d2 >= 64 && d2 <= 121) || d2 <= 9 {
				v = 240
			}
			stamp.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	tpl := vision.NewGrayTemplate(stamp, 0)

	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 35, G: 38, B: 42, A: 255})
		}
	}
	paste := func(ox, oy int) {
		for y := range 28 {
			for x := range 28 {
				frame.SetRGBA(ox+x, oy+y, stamp.RGBAAt(x, y))
			}
		}
	}
	// Paste inside top-left abort HUD exclusion AND valid clue target at (610, 320).
	paste(1050, 80)
	paste(610, 320)

	pt, score, hit := FindClueReticle(frame, tpl)
	if !hit || score < 0.85 {
		t.Fatalf("FindClueReticle missed valid clue eye: hit=%v score=%.3f", hit, score)
	}
	if pt.X < 610 || pt.X > 640 || pt.Y < 320 || pt.Y > 350 {
		t.Fatalf("FindClueReticle matched %+v instead of world target ~(624, 334)", pt)
	}

	p := DefaultParams()
	p.DryRun = true
	res, err := Execute(nil, nil, lay, p)
	if err != nil || !res.Succeeded || res.StopReason != "dry_run" {
		t.Fatalf("bounties Execute dry-run unexpected: %+v err=%v", res, err)
	}
}
