package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// MinimapYawDelta 从两帧小地图估计有符号转角。
// 旋转地图对齐底图，固定地图使用视锥差分。
func (cs *CompassSensor) MinimapYawDelta(before, after *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) (float64, float64, bool) {
	if cs == nil || before == nil || after == nil || before.Bounds() != after.Bounds() {
		return 0, 0, false
	}
	b := before.Bounds()
	center := contract.Point{X: cs.layout.Minimap.Center[0], Y: cs.layout.Minimap.Center[1]}
	if vp != nil {
		center = vp.MapPoint(center, b.Dx(), b.Dy(), cs.layout.Minimap.Anchor)
	}
	scale := float64(b.Dy()) / 720
	if scale <= 0 {
		return 0, 0, false
	}
	// 旋转地图的方位字母随底图转动，直接比较两帧北向可测量超过纹理搜索范围的转角。
	bezelRadius := cs.layout.Minimap.BezelRadiusPx * scale
	if isRotatingMinimap(before, after, center, bezelRadius) {
		return rotatingMinimapDelta(before, after, center, bezelRadius, scale)
	}
	if delta, confidence, ok := matchRotatedMinimap(before, after, center, scale); ok {
		return delta, confidence, true
	}
	f := cs.layout.Minimap.Frustum
	radius := float64(cs.layout.Minimap.CropRadius) - 1.5
	if radius <= f.InnerRadiusPx || f.OuterDepthPx <= f.InnerRadiusPx {
		return 0, 0, false
	}
	type pixel struct{ angle, radius, diff float64 }
	pixels := make([]pixel, 0, 1800)
	var norm float64
	for y := -int(radius); y <= int(radius); y++ {
		for x := -int(radius); x <= int(radius); x++ {
			r := math.Hypot(float64(x), float64(y))
			if r < f.InnerRadiusPx || r > radius {
				continue
			}
			px := center.X + int(math.Round(float64(x)*scale))
			py := center.Y + int(math.Round(float64(y)*scale))
			if !image.Pt(px, py).In(b) {
				continue
			}
			i, j := before.PixOffset(px, py), after.PixOffset(px, py)
			ar, ag, ab := float64(after.Pix[j]), float64(after.Pix[j+1]), float64(after.Pix[j+2])
			if r <= f.ArrowMaskRadiusPx && ar > 165 && ag > 155 && ar-ab > 28 {
				continue
			}
			d := (ar + ag + ab - float64(before.Pix[i]) - float64(before.Pix[i+1]) - float64(before.Pix[i+2])) / 3
			angle := math.Mod(math.Atan2(float64(x), -float64(y))*180/math.Pi+360, 360)
			pixels = append(pixels, pixel{angle, r, d})
			norm += d * d
		}
	}
	if math.Sqrt(norm) < 25 {
		return 0, 0, false
	}
	// 同时拟合新旧视锥之差。小角度时两个视锥重叠，独立寻找正负峰会偏向非重叠边缘。
	type cone struct {
		values    []float64
		norm, dot float64
	}
	var cones [360]*cone
	getCone := func(yaw int) *cone {
		yaw = (yaw%360 + 360) % 360
		if cones[yaw] != nil {
			return cones[yaw]
		}
		c := &cone{values: make([]float64, len(pixels))}
		for i, p := range pixels {
			d := math.Abs(ShortestAngleDiff(float64(yaw), p.angle))
			if d > f.HalfAngleDeg {
				continue
			}
			proj := p.radius * math.Cos(d*math.Pi/180)
			if proj > f.OuterDepthPx {
				continue
			}
			v := max(0.1, min(1.0, 1-(proj-f.InnerRadiusPx)/(f.OuterDepthPx-f.InnerRadiusPx+1)))
			c.values[i] = v
			c.norm += v * v
			c.dot += v * p.diff
		}
		cones[yaw] = c
		return c
	}
	score := func(old, next int) float64 {
		if old == next {
			return -1
		}
		a, b := getCone(old), getCone(next)
		var cross float64
		for i, v := range a.values {
			cross += v * b.values[i]
		}
		den := (a.norm + b.norm - 2*cross) * norm
		if den <= 1e-6 {
			return -1
		}
		return (b.dot - a.dot) / math.Sqrt(den)
	}
	old, next, quality := 0, 0, -1.0
	var deltaScores [360]float64
	for i := range deltaScores {
		deltaScores[i] = -1
	}
	for a := 0; a < 360; a += 5 {
		for b := 0; b < 360; b += 5 {
			q := score(a, b)
			d := (b - a + 360) % 360
			deltaScores[d] = max(deltaScores[d], q)
			if q > quality {
				old, next, quality = a, b, q
			}
		}
	}
	coarseOld, coarseNext := old, next
	for a := coarseOld - 5; a <= coarseOld+5; a++ {
		for b := coarseNext - 5; b <= coarseNext+5; b++ {
			if q := score(a, b); q > quality {
				old, next, quality = a, b, q
			}
		}
	}
	delta := ShortestAngleDiff(float64(old), float64(next))
	runnerUp := -1.0
	for d, q := range deltaScores {
		if math.Abs(ShortestAngleDiff(delta, float64(d))) >= 15 {
			runnerUp = max(runnerUp, q)
		}
	}
	conf := min(max(quality, 0), 1)
	return delta, conf, conf >= 0.35 && quality-runnerUp >= 0.025
}

func isRotatingMinimap(before, after *image.RGBA, center contract.Point, radius float64) bool {
	if radius <= 0 {
		return false
	}
	beforePhase, beforePSR := detectCardinalBezel(before, center, radius)
	afterPhase, afterPSR := detectCardinalBezel(after, center, radius)
	rotating := false
	if beforePSR >= 2.5 && afterPSR >= 2.5 {
		beforeNorth, beforeOK := northFromBezel(before, center, radius, beforePhase)
		afterNorth, afterOK := northFromBezel(after, center, radius, afterPhase)
		if beforeOK && afterOK {
			rotating = math.Abs(ShortestAngleDiff(0, beforeNorth)) > 4 ||
				math.Abs(ShortestAngleDiff(0, afterNorth)) > 4
		}
	}
	phaseDelta := math.Mod(afterPhase-beforePhase+405, 90) - 45
	rotating = rotating || (beforePSR >= 2.8 && afterPSR >= 2.8 && math.Abs(phaseDelta) >= 4)
	return rotating
}
