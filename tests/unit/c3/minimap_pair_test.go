package c3_test

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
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

func TestMinimapYawDeltaRotatingBezel(t *testing.T) {
	lay := c3.DefaultLayout()
	frame := func(phase float64) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]
		s, c := math.Sincos(-phase * math.Pi / 180)
		for y := -45; y <= 45; y++ {
			for x := -45; x <= 45; x++ {
				if math.Hypot(float64(x), float64(y)) > 45 {
					continue
				}
				u, v := float64(x)*c-float64(y)*s, float64(x)*s+float64(y)*c
				l := uint8(120 + 40*math.Sin(0.4*u) + 35*math.Cos(0.29*v) + 20*math.Sin(0.17*(u+v)))
				img.SetRGBA(cx+x, cy+y, color.RGBA{l, l, l, 255})
			}
		}
		for k := range 4 {
			a := (phase + float64(90*k)) * math.Pi / 180
			x0 := int(math.Round(float64(cx) + lay.Minimap.BezelRadiusPx*math.Sin(a)))
			y0 := int(math.Round(float64(cy) - lay.Minimap.BezelRadiusPx*math.Cos(a)))
			for y := -7; y <= 7; y++ {
				for x := -7; x <= 7; x++ {
					r := math.Hypot(float64(x), float64(y))
					if r >= 4 && r <= 6 {
						img.SetRGBA(x0+x, y0+y, color.RGBA{220, 185, 110, 255})
					}
				}
			}
		}
		return img
	}
	sensor := c3.NewCompassSensor(lay)
	for _, tc := range []struct{ before, after, want float64 }{
		{10, 25, -15}, {85, 5, -10}, {5, 85, 10}, {40, 20, 20},
	} {
		delta, confidence, ok := sensor.MinimapYawDelta(frame(tc.before), frame(tc.before-tc.want), nil)
		if !ok || math.Abs(delta-tc.want) > 2 {
			t.Errorf("phase %.0f -> %.0f: delta %.2f, confidence %.3f, valid %v", tc.before, tc.after, delta, confidence, ok)
		}
	}
}

func TestRotatingMinimapResolvesNorth(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "minimap_camera_locked_720p.png"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	crop, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	sensor := c3.NewCompassSensor(c3.DefaultLayout())
	var base *image.RGBA
	for _, rotation := range []float64{0, 30, 90, 135, 180, 270, 315} {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		draw.Draw(img, image.Rect(55, 23, 199, 167), crop, image.Point{}, draw.Src)
		s, c := math.Sincos(-rotation * math.Pi / 180)
		for y := -62; y <= 62; y++ {
			for x := -62; x <= 62; x++ {
				if x*x+y*y > 62*62 {
					continue
				}
				sx := 72 + int(math.Round(float64(x)*c-float64(y)*s))
				sy := 72 + int(math.Round(float64(x)*s+float64(y)*c))
				img.Set(127+x, 95+y, crop.At(sx, sy))
			}
		}
		yaw, confidence, ok := sensor.ReadYaw(img, nil)
		want := math.Mod(360-53.4-rotation+720, 360)
		if !ok || math.Abs(c3.ShortestAngleDiff(want, yaw)) > 4 {
			t.Errorf("rotation %.0f: yaw %.1f, want %.1f, confidence %.2f, valid %v", rotation, yaw, want, confidence, ok)
		}
		if rotation == 0 {
			base = img
		} else if rotation != 180 {
			delta, _, valid := sensor.MinimapYawDelta(base, img, nil)
			if !valid || math.Abs(c3.ShortestAngleDiff(-rotation, delta)) > 4 {
				t.Errorf("rotation %.0f: delta %.1f, valid %v", rotation, delta, valid)
			}
		}
	}
}
