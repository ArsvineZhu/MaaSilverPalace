package vision

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func makeTexturedFrame(w, h, shiftX, shiftY int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := y - shiftY
		for x := range w {
			sx := x - shiftX
			v := 128.0 +
				48.0*math.Sin(float64(sx)*0.11+float64(sy)*0.07) +
				36.0*math.Cos(float64(sx)*0.05-float64(sy)*0.13) +
				24.0*math.Sin(float64(sx+sy)*0.19)
			// Add deterministic checker blocks for strong local corners.
			if ((sx+500)/16+(sy+500)/16)%2 == 0 {
				v += 18
			} else {
				v -= 18
			}
			u := uint8(min(max(int(math.Round(v)), 0), 255))
			img.SetRGBA(x, y, color.RGBA{R: u, G: u, B: u, A: 255})
		}
	}
	return img
}

func TestEstimateShift2D_KnownTranslation(t *testing.T) {
	prev := makeTexturedFrame(240, 180, 0, 0)
	curr := makeTexturedFrame(240, 180, 14, -8)
	roi := contract.Rect{X: 20, Y: 20, W: 200, H: 140}

	dx, dy, conf := EstimateShift2D(prev, curr, roi, 24)
	if math.Abs(dx-14.0) > 1.5 || math.Abs(dy-(-8.0)) > 1.5 || conf < 0.6 {
		t.Fatalf("EstimateShift2D = (dx=%.2f, dy=%.2f, conf=%.3f), want dx≈14 dy≈-8 conf>=0.6", dx, dy, conf)
	}
}

func TestEstimateShift2D_StaticFrame(t *testing.T) {
	frame := makeTexturedFrame(200, 160, 0, 0)
	roi := contract.Rect{X: 16, Y: 16, W: 168, H: 128}

	dx, dy, conf := EstimateShift2D(frame, CloneRGBA(frame), roi, 20)
	if math.Abs(dx) > 1.0 || math.Abs(dy) > 1.0 || conf < 0.8 {
		t.Fatalf("EstimateShift2D(static) = (dx=%.2f, dy=%.2f, conf=%.3f), want ~0, ~0, conf>=0.8", dx, dy, conf)
	}
}

func TestEstimateShift2D_FlatFeatureless(t *testing.T) {
	flat := image.NewRGBA(image.Rect(0, 0, 120, 100))
	for y := range 100 {
		for x := range 120 {
			flat.SetRGBA(x, y, color.RGBA{R: 90, G: 90, B: 90, A: 255})
		}
	}
	_, _, conf := EstimateShift2D(flat, CloneRGBA(flat), contract.Rect{X: 10, Y: 10, W: 100, H: 80}, 16)
	if conf > 0.1 {
		t.Fatalf("expected near-zero confidence on flat image, got %.3f", conf)
	}
}
