package c3_test

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
)

func TestMinimapYawDeltaCancelsStaticMap(t *testing.T) {
	lay := c3.DefaultLayout()
	f := lay.Minimap.Frustum
	frame := func(yaw float64) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]
		for y := -28; y <= 28; y++ {
			for x := -28; x <= 28; x++ {
				r := math.Hypot(float64(x), float64(y))
				angle := math.Mod(math.Atan2(float64(x), -float64(y))*180/math.Pi+360, 360)
				d := math.Abs(c3.ShortestAngleDiff(yaw, angle))
				v := uint8(65 + (x*x+3*y*y)%30)
				if r >= f.InnerRadiusPx && d <= f.HalfAngleDeg {
					proj := r * math.Cos(d*math.Pi/180)
					if proj <= f.OuterDepthPx {
						v += uint8(45 * max(0.1, 1-(proj-f.InnerRadiusPx)/(f.OuterDepthPx-f.InnerRadiusPx+1)))
					}
				}
				img.SetRGBA(cx+x, cy+y, color.RGBA{v, v, v, 255})
			}
		}
		return img
	}
	sensor := c3.NewCompassSensor(lay)
	for _, want := range []float64{-30, -10, 5, 10, 20, 30, 90} {
		delta, confidence, ok := sensor.MinimapYawDelta(frame(30), frame(30+want), nil)
		if !ok || confidence < 0.35 || math.Abs(delta-want) > 2 {
			t.Errorf("want=%.1f delta=%.2f confidence=%.3f valid=%v", want, delta, confidence, ok)
		}
	}
}
