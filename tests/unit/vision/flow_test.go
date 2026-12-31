package vision_test

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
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

// TestEstimateShift2D_KnownTranslation 校验二维平移光流估计精度。
func TestEstimateShift2D_KnownTranslation(t *testing.T) {
	prev := makeTexturedFrame(240, 180, 0, 0)
	curr := makeTexturedFrame(240, 180, 14, -8)
	roi := contract.Rect{X: 20, Y: 20, W: 200, H: 140}

	dx, dy, conf := vision.EstimateShift2D(prev, curr, roi, 24)
	if math.Abs(dx-14.0) > 1.5 || math.Abs(dy-(-8.0)) > 1.5 || conf < 0.6 {
		t.Fatalf("EstimateShift2D = (dx=%.2f, dy=%.2f, conf=%.3f), want dx≈14 dy≈-8 conf>=0.6", dx, dy, conf)
	}
}

// TestEstimateShift2D_StaticFrame 校验静止帧光流估计收敛至零位移。
func TestEstimateShift2D_StaticFrame(t *testing.T) {
	frame := makeTexturedFrame(200, 160, 0, 0)
	roi := contract.Rect{X: 16, Y: 16, W: 168, H: 128}

	dx, dy, conf := vision.EstimateShift2D(frame, vision.CloneRGBA(frame), roi, 20)
	if math.Abs(dx) > 1.0 || math.Abs(dy) > 1.0 || conf < 0.8 {
		t.Fatalf("EstimateShift2D(static) = (dx=%.2f, dy=%.2f, conf=%.3f), want ~0, ~0, conf>=0.8", dx, dy, conf)
	}
}

// TestEstimateShift2D_FlatFeatureless 校验无纹理纯色帧输出极低置信度。
func TestEstimateShift2D_FlatFeatureless(t *testing.T) {
	flat := image.NewRGBA(image.Rect(0, 0, 120, 100))
	for y := range 100 {
		for x := range 120 {
			flat.SetRGBA(x, y, color.RGBA{R: 90, G: 90, B: 90, A: 255})
		}
	}
	_, _, conf := vision.EstimateShift2D(flat, vision.CloneRGBA(flat), contract.Rect{X: 10, Y: 10, W: 100, H: 80}, 16)
	if conf > 0.1 {
		t.Fatalf("expected near-zero confidence on flat image, got %.3f", conf)
	}
}

// TestDetectDoorways_IgnoresAvatarHairAndFindsTruePortal 校验门洞检测剔除主角发丝干扰并命中真实开启门洞。
func TestDetectDoorways_IgnoresAvatarHairAndFindsTruePortal(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			img.SetRGBA(x, y, color.RGBA{R: 110, G: 110, B: 112, A: 255})
		}
	}
	for y := 220; y < 540; y++ {
		for x := 300; x < 440; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 235, G: 170, B: 55, A: 255})
		}
	}
	for y := 260; y < 410; y++ {
		for x := 590; x < 650; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 35, G: 42, B: 48, A: 255})
		}
	}
	for y := 410; y < 436; y++ {
		for x := 590; x < 650; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 220, G: 175, B: 70, A: 255})
		}
	}
	doors := vision.DetectDoorways(img, vision.DefaultAvatarMask(1280, 720))
	if len(doors) != 1 || math.Abs(float64(doors[0].CenterX-620)) > 20 {
		t.Fatalf("DetectDoorways = %+v, want 1 doorway near x=620 (hair ignored)", doors)
	}
}

// TestDetectOffscreenIndicator_AsymmetricEllipse 校验非对称轨道椭圆上的屏外路标识别。
func TestDetectOffscreenIndicator_AsymmetricEllipse(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			img.SetRGBA(x, y, color.RGBA{R: 45, G: 52, B: 60, A: 255})
		}
	}
	for y := 352; y <= 368; y++ {
		for x := 1102; x <= 1118; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 215, G: 235, B: 240, A: 255})
		}
	}
	for y := 356; y <= 364; y++ {
		for x := 1122; x <= 1130; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 250, G: 252, B: 255, A: 255})
		}
	}
	ind := vision.DetectOffscreenIndicator(img, vision.DefaultOffscreenEllipseSpec())
	if !ind.Hit || !ind.Clamped || math.Abs(float64(ind.Center.X-1110)) > 16 {
		t.Fatalf("DetectOffscreenIndicator = %+v, want Hit near (1110,360)", ind)
	}
	spec := vision.DefaultOffscreenEllipseSpec()
	spec.Exclude = []contract.Rect{{X: 1080, Y: 320, W: 80, H: 80}}
	if got := vision.DetectOffscreenIndicator(img, spec); got.Hit {
		t.Fatalf("excluded indicator = %+v, want no hit", got)
	}
}
