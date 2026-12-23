package vision

import (
	"image"
	"image/color"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func TestIntegralImageNCCWithMaskExclusion(t *testing.T) {
	canvas := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := range 120 {
		for x := range 200 {
			canvas.SetRGBA(x, y, color.RGBA{R: 30, G: 32, B: 36, A: 255})
		}
	}
	stamp := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			val := uint8(40)
			if (x >= 4 && x < 20 && (y == 4 || y == 19)) || (y >= 4 && y < 20 && (x == 4 || x == 19)) || (x == y) {
				val = 235
			}
			stamp.SetRGBA(x, y, color.RGBA{R: val, G: val, B: val, A: 255})
		}
	}
	drawPatch := func(ox, oy int) {
		for y := range 24 {
			for x := range 24 {
				canvas.SetRGBA(ox+x, oy+y, stamp.RGBAAt(x, y))
			}
		}
	}
	drawPatch(10, 10)
	drawPatch(130, 64)

	tpl := NewGrayTemplate(stamp, 0)
	excludes := []contract.Rect{{X: 0, Y: 0, W: 60, H: 60}}
	res := MatchTemplateNCC(canvas, contract.Rect{X: 0, Y: 0, W: 200, H: 120}, tpl, 0.85, excludes, 1)
	if !res.Hit {
		t.Fatalf("expected NCC hit on unmasked target, score=%.3f", res.Score)
	}
	if res.Box.X != 130 || res.Box.Y != 64 {
		t.Fatalf("NCC matched %+v instead of unmasked (130, 64)", res.Box)
	}
}

func TestHSVHistogramAndConnectedComponents8(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 40, 40))
	imgB := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			imgA.SetRGBA(x, y, color.RGBA{R: 230, G: 140, B: 25, A: 255})
			imgB.SetRGBA(x, y, color.RGBA{R: 25, G: 120, B: 235, A: 255})
		}
	}
	roi := contract.Rect{X: 0, Y: 0, W: 40, H: 40}
	hA, satA := Hist2DHSV18x8(imgA, roi)
	hA2, _ := Hist2DHSV18x8(CloneRGBA(imgA), roi)
	hB, _ := Hist2DHSV18x8(imgB, roi)
	if satA < 100 || CorrelateHist(hA, hA2) < 0.999 {
		t.Fatalf("identical HSV histograms should correlate ~1.0, sat=%.1f corr=%.4f", satA, CorrelateHist(hA, hA2))
	}
	if CorrelateHist(hA, hB) > 0.1 {
		t.Fatalf("opposite hues should have low correlation, got %.4f", CorrelateHist(hA, hB))
	}

	mask := make([]uint8, 10*10)
	for _, pt := range [][2]int{{1, 1}, {2, 2}, {3, 3}, {4, 3}, {8, 8}} {
		mask[pt[1]*10+pt[0]] = 1
	}
	comps := ConnectedComponents8(mask, 10, 10, 3)
	if len(comps) != 1 || comps[0].Area != 4 {
		t.Fatalf("ConnectedComponents8 expected 1 diagonal component of area 4, got %+v", comps)
	}
}

func TestFingerprintMeanLumaAndOCRNormalization(t *testing.T) {
	dark := image.NewRGBA(image.Rect(0, 0, 128, 72))
	for i := 3; i < len(dark.Pix); i += 4 {
		dark.Pix[i] = 255
	}
	bright := ResizeRGBA(dark, 64, 36)
	for y := range 36 {
		for x := range 64 {
			bright.SetRGBA(x, y, color.RGBA{R: 220, G: 220, B: 220, A: 255})
		}
	}
	if luma := MeanLuma(dark, contract.Rect{X: 0, Y: 0, W: 128, H: 72}); luma != 0 {
		t.Fatalf("dark MeanLuma = %.2f, want 0", luma)
	}
	if dist := FingerprintL1(Fingerprint32x18(dark), Fingerprint32x18(bright)); dist < 12.0 {
		t.Fatalf("FingerprintL1 between black and white should exceed 200, got %.1f", dist)
	}

	if got := NormalizeText("  Café  Élite — 城中 漫游 "); got != "caféélite城中漫游" {
		t.Fatalf("NormalizeText() = %q", got)
	}
	lc := NewLocaleChain(contract.LocaleENUS)
	terms := lc.Terms(map[string][]string{
		"zh_cn": {"功能轮盘"},
		"en_us": {"Function Wheel"},
	})
	if len(terms) != 2 || terms[0] != "Function Wheel" || terms[1] != "功能轮盘" {
		t.Fatalf("LocaleChain priority order wrong: %v", terms)
	}

	calls := 0
	eng := NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]OCRLine, error) {
		calls++
		return []OCRLine{{Text: "侦探行令", Score: 0.98, Box: r}}, nil
	})
	roi := contract.Rect{X: 40, Y: 20, W: 160, H: 40}
	_, kw, hit1 := eng.MatchKeywords(bright, roi, contract.AnchorLeft, map[string][]string{"zh_cn": {"侦探行令"}})
	_, _, hit2 := eng.MatchKeywords(bright, roi, contract.AnchorLeft, map[string][]string{"zh_cn": {"侦探"}})
	if !hit1 || !hit2 || kw != "侦探行令" || calls != 1 {
		t.Fatalf("expected memoized single OCR call, calls=%d hit1=%v hit2=%v", calls, hit1, hit2)
	}
}

func TestMatchTemplateNCCMasked_IgnoresMaskedCorners(t *testing.T) {
	canvas := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := range 90 {
		for x := range 120 {
			canvas.SetRGBA(x, y, color.RGBA{R: 45, G: 48, B: 52, A: 255})
		}
	}
	// Build 20x20 circular icon template on black corners.
	stamp := image.NewRGBA(image.Rect(0, 0, 20, 20))
	mask := make([]bool, 20*20)
	for y := range 20 {
		for x := range 20 {
			dx, dy := float64(x)-9.5, float64(y)-9.5
			if dx*dx+dy*dy <= 7.5*7.5 {
				mask[y*20+x] = true
				val := uint8(70)
				if x == 10 || y == 10 || (x >= 7 && x <= 12 && y >= 7 && y <= 12) {
					val = 235
				}
				stamp.SetRGBA(x, y, color.RGBA{R: val, G: val, B: val, A: 255})
			} else {
				stamp.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}
	// Paste circular interior onto bright noisy background at (54, 32).
	ox, oy := 54, 32
	for y := range 20 {
		for x := range 20 {
			if mask[y*20+x] {
				canvas.SetRGBA(ox+x, oy+y, stamp.RGBAAt(x, y))
			} else {
				canvas.SetRGBA(ox+x, oy+y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
			}
		}
	}

	tpl := NewGrayTemplate(stamp, 0)
	res := MatchTemplateNCCMasked(canvas, tpl, mask, contract.Rect{X: 0, Y: 0, W: 120, H: 90}, 0.90, 1, nil)
	if !res.Hit || res.Box.X != ox || res.Box.Y != oy {
		t.Fatalf("MatchTemplateNCCMasked = %+v, want hit at (%d,%d)", res, ox, oy)
	}
}

func TestOCRCache_KeyedByROI(t *testing.T) {
	img1 := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			img1.SetRGBA(x, y, color.RGBA{R: 120, G: 120, B: 120, A: 255})
		}
	}
	img2 := CloneRGBA(img1)
	// Mutate pixels far outside the queried top-left ROI.
	for y := 100; y < 170; y++ {
		for x := 180; x < 300; x++ {
			img2.SetRGBA(x, y, color.RGBA{R: 245, G: 20, B: 20, A: 255})
		}
	}
	calls := 0
	eng := NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]OCRLine, error) {
		calls++
		return []OCRLine{{Text: "发报", Score: 0.99, Box: r}}, nil
	})
	roi := contract.Rect{X: 10, Y: 10, W: 80, H: 32}
	if _, err := eng.OCR(img1, roi, contract.AnchorLeft, false); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.OCR(img2, roi, contract.AnchorLeft, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected ROI-scoped OCR cache hit when pixels outside ROI changed, got calls=%d", calls)
	}
	// Mutating inside ROI must invalidate the cache.
	img3 := CloneRGBA(img2)
	for y := 12; y < 38; y++ {
		for x := 12; x < 85; x++ {
			img3.SetRGBA(x, y, color.RGBA{R: 15, G: 15, B: 15, A: 255})
		}
	}
	if _, err := eng.OCR(img3, roi, contract.AnchorLeft, false); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected ROI mutation to trigger fresh OCR call, got calls=%d", calls)
	}
}
