package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func rotatingMinimapDelta(before, after *image.RGBA, center contract.Point, radius, scale float64) (float64, float64, bool) {
	pa, sa := detectCardinalBezel(before, center, radius)
	pb, sb := detectCardinalBezel(after, center, radius)
	na, oka := northFromBezel(before, center, radius, pa)
	nb, okb := northFromBezel(after, center, radius, pb)
	if oka && okb && sa >= 2.5 && sb >= 2.5 {
		delta := ShortestAngleDiff(nb, na)
		return delta, min(1, min(sa, sb)/8), math.Abs(delta) >= 3
	}
	return matchRotatedMinimap(before, after, center, scale)
}

// matchRotatedMinimap 对齐旋转小地图的底图，返回镜头的有符号转角。
func matchRotatedMinimap(before, after *image.RGBA, center contract.Point, scale float64) (float64, float64, bool) {
	type sample struct{ x, y, value float64 }
	var samples []sample
	luma := func(img *image.RGBA, x, y float64) (float64, bool) {
		ix, iy := int(math.Floor(x)), int(math.Floor(y))
		if !image.Pt(ix, iy).In(img.Bounds()) || !image.Pt(ix+1, iy+1).In(img.Bounds()) {
			return 0, false
		}
		fx, fy := x-float64(ix), y-float64(iy)
		var v float64
		for dy := range 2 {
			for dx := range 2 {
				wx, wy := 1-fx, 1-fy
				if dx == 1 {
					wx = fx
				}
				if dy == 1 {
					wy = fy
				}
				i := img.PixOffset(ix+dx, iy+dy)
				v += wx * wy * (0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2]))
			}
		}
		return v, true
	}
	for y := -45; y <= 45; y += 2 {
		for x := -45; x <= 45; x += 2 {
			r := math.Hypot(float64(x), float64(y))
			if r < 22 || r > 45 {
				continue
			}
			dx, dy := float64(x)*scale, float64(y)*scale
			if v, ok := luma(before, float64(center.X)+dx, float64(center.Y)+dy); ok {
				samples = append(samples, sample{dx, dy, v})
			}
		}
	}
	if len(samples) < 100 {
		return 0, 0, false
	}
	score := func(deg float64) float64 {
		s, c := math.Sincos(-deg * math.Pi / 180)
		var a, b, aa, bb, ab, count float64
		for _, p := range samples {
			v, ok := luma(after, float64(center.X)+p.x*c-p.y*s, float64(center.Y)+p.x*s+p.y*c)
			if !ok {
				continue
			}
			a, b = a+p.value, b+v
			aa, bb, ab = aa+p.value*p.value, bb+v*v, ab+p.value*v
			count++
		}
		if count < 100 {
			return -1
		}
		den := math.Sqrt(max(0, aa-a*a/count) * max(0, bb-b*b/count))
		if den < 1e-6 {
			return -1
		}
		return (ab - a*b/count) / den
	}
	best, angle := -1.0, 0.0
	var scores [91]float64
	for d := -45; d <= 45; d++ {
		v := score(float64(d))
		scores[d+45] = v
		if v > best {
			best, angle = v, float64(d)
		}
	}
	coarse := angle
	for i := -4; i <= 4; i++ {
		d := coarse + float64(i)/4
		if v := score(d); v > best {
			best, angle = v, d
		}
	}
	runner := -1.0
	for i, v := range scores {
		if math.Abs(float64(i-45)-angle) >= 4 {
			runner = max(runner, v)
		}
	}
	// 静止底图的视锥变化应交给视锥差分，旋转匹配必须明显优于零位移。
	return angle, best, math.Abs(angle) >= 3 && best >= 0.65 && best-runner >= 0.03 && best-score(0) >= 0.03
}
