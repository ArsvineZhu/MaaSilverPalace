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
	if p.MaxBounties < 1 || !p.UseSettingsGuard || !p.RestoreSettingsOnExit {
		t.Fatalf("DefaultParams invalid: %+v", p)
	}
}

func TestBountyScopeFilteringAndLimits(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	cands := []detailNodeCandidate{
		{Index: 0, Pos: [2]int{640, 580}, HasMarker: true, Completed: false},
		{Index: 2, Pos: [2]int{392, 412}, HasMarker: true, Completed: true},
		{Index: 4, Pos: [2]int{888, 412}, HasMarker: true, Completed: false},
	}

	// small_only must select uncompleted small nodes up to max_small and NEVER select big_bounty_node.
	pSmall := RunParams{Scope: "small_only", MaxBounties: 1, MaxSmall: 1}
	kind, idx, pt, ok := chooseDetailTarget(pSmall, lay, cands, 0, 0, map[int]bool{})
	if !ok || kind != "small" || idx != 0 || pt != [2]int{640, 580} {
		t.Fatalf("expected small node 0, got kind=%s idx=%d pt=%v ok=%v", kind, idx, pt, ok)
	}
	kind, _, _, ok = chooseDetailTarget(pSmall, lay, cands, 1, 0, map[int]bool{0: true})
	if ok || kind == "big" {
		t.Fatalf("small_only must stop once max_small reached and never choose big boss: kind=%s ok=%v", kind, ok)
	}

	// all scope picks remaining small nodes first, then big boss up to max_bounties.
	pAll := RunParams{Scope: "all", MaxBounties: 1, MaxSmall: 2}
	kind, idx, _, ok = chooseDetailTarget(pAll, lay, cands, 1, 0, map[int]bool{0: true})
	if !ok || kind != "small" || idx != 4 {
		t.Fatalf("all scope expected small node 4, got kind=%s idx=%d ok=%v", kind, idx, ok)
	}
	kind, _, pt, ok = chooseDetailTarget(pAll, lay, cands, 2, 0, map[int]bool{0: true, 4: true})
	if !ok || kind != "big" || pt != lay.ClickPoints["big_bounty_node"] {
		t.Fatalf("all scope expected big boss after smalls, got kind=%s pt=%v ok=%v", kind, pt, ok)
	}
	if _, _, _, ok = chooseDetailTarget(pAll, lay, cands, 2, 1, map[int]bool{0: true, 4: true}); ok {
		t.Fatal("all scope must stop once max_bounties reached")
	}
}
