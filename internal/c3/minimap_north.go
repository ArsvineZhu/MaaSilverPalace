package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// northFromBezel 用四个方位标记的形状确定边框相位对应的北向。
func northFromBezel(img *image.RGBA, center contract.Point, radius, phase float64) (float64, bool) {
	scale := radius / 55.7
	if scale <= 0 {
		return 0, false
	}
	var scores [4][4]float64
	for k := range 4 {
		angle := (phase + float64(k)*90) * math.Pi / 180
		s, c := math.Sincos(angle)
		x0 := float64(center.X) + 53.7*scale*s
		y0 := float64(center.Y) - 53.7*scale*c
		patch, ok := cardinalPatch(img, x0, y0, scale, s, c)
		if !ok {
			return 0, false
		}
		scores[k] = cardinalGlyphScores(patch)
	}
	best, second, north := -1.0, -1.0, 0.0
	for k := range 4 {
		var score float64
		for label := range 4 {
			score += scores[(k+label)%4][label] / 4
		}
		if score > best {
			second, best, north = best, score, phase+float64(k)*90
		} else if score > second {
			second = score
		}
	}
	return north, best >= 0.75 && best-second >= 0.025
}

// cardinalPatch 按标记的径向方向转正，保留少量边缘供位置微调。
func cardinalPatch(img *image.RGBA, x0, y0, scale, s, c float64) ([169]float64, bool) {
	var patch [169]float64
	for y := -6; y <= 6; y++ {
		for x := -6; x <= 6; x++ {
			px := x0 + scale*(float64(x)*c-float64(y)*s)
			py := y0 + scale*(float64(x)*s+float64(y)*c)
			ix, iy := int(math.Floor(px)), int(math.Floor(py))
			if !image.Pt(ix, iy).In(img.Bounds()) || !image.Pt(ix+1, iy+1).In(img.Bounds()) {
				return patch, false
			}
			fx, fy := px-float64(ix), py-float64(iy)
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
			patch[(y+6)*13+x+6] = v
		}
	}
	return patch, true
}

func cardinalGlyphScores(patch [169]float64) [4]float64 {
	scores := [4]float64{-1, -1, -1, -1}
	for dy := 0; dy <= 4; dy++ {
		for dx := 0; dx <= 4; dx++ {
			var sum, sq float64
			var dot, refSum, refSq [4]float64
			for y := range 9 {
				for x := range 9 {
					v := patch[(y+dy)*13+x+dx]
					sum, sq = sum+v, sq+v*v
					for k := range 4 {
						ref := cardinalGlyphs[k][y*9+x]
						dot[k] += v * ref
						refSum[k] += ref
						refSq[k] += ref * ref
					}
				}
			}
			for k := range 4 {
				den := math.Sqrt(max(0, sq-sum*sum/81) * max(0, refSq[k]-refSum[k]*refSum[k]/81))
				if den > 0 {
					scores[k] = max(scores[k], (dot[k]-sum*refSum[k]/81)/den)
				}
			}
		}
	}
	return scores
}
