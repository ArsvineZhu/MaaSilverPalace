package c3_test

import (
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestRewardMarkerAtEveryPixelPhase(t *testing.T) {
	path := filepath.Join("..", "..", "..", "assets", "resource", "base", "image", "stamina", "reward_book_marker.png")
	marker, err := vision.LoadImageRGBA(path)
	if err != nil {
		t.Fatal(err)
	}
	tpl := vision.NewGrayTemplate(marker, 0)
	for y := 20; y <= 21; y++ {
		for x := 30; x <= 31; x++ {
			frame := image.NewRGBA(image.Rect(0, 0, 100, 80))
			draw.Draw(frame, frame.Bounds(), &image.Uniform{C: color.RGBA{R: 35, G: 42, B: 49, A: 255}}, image.Point{}, draw.Src)
			box := marker.Bounds().Add(image.Pt(x, y))
			draw.Draw(frame, box, marker, marker.Bounds().Min, draw.Src)
			match := vision.MatchTemplateNCC(frame, contract.Rect{}, tpl, 0.6, nil, 1)
			want := contract.Point{X: x + tpl.W/2, Y: y + tpl.H/2}
			if !match.Hit || match.Center != want {
				t.Fatalf("marker at (%d,%d): got %+v, want center %+v", x, y, match, want)
			}
		}
	}
}

func TestRewardMarkerNearCenterCanAdvance(t *testing.T) {
	cfg := config.Default().C3
	servo := c3.NewCameraServo(nil, nil, cfg.Camera, "")
	aim := contract.Point{X: 640, Y: 360}
	for _, tc := range []struct {
		x       int
		aligned bool
	}{{617, true}, {615, false}} {
		aligned, err := servo.StepScreenTrackingWithDist(nil, contract.Point{X: tc.x, Y: 187}, aim, -1, false, time.Time{}, cfg.Calibration)
		if err != nil || aligned != tc.aligned {
			t.Fatalf("x=%d: aligned=%v err=%v, want %v", tc.x, aligned, err, tc.aligned)
		}
	}
}
