package vision

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// GrayTemplate stores a pre-normalized zero-mean, unit-L2-norm grayscale template for TM_CCOEFF_NORMED matching.
type GrayTemplate struct {
	W     int
	H     int
	Norm  []float32
	Valid bool
}

type MatchResult struct {
	Hit    bool
	Score  float64
	Box    contract.Rect
	Center contract.Point
}

// NewGrayTemplate builds a pre-normalized TM_CCOEFF_NORMED template, optionally trimming trimPx from each border.
func NewGrayTemplate(src *image.RGBA, trimPx int) *GrayTemplate {
	if src == nil {
		return &GrayTemplate{}
	}
	b := src.Bounds()
	x0 := trimPx
	y0 := trimPx
	x1 := b.Dx() - trimPx
	y1 := b.Dy() - trimPx
	if x1 <= x0 || y1 <= y0 {
		return &GrayTemplate{}
	}
	w, h := x1-x0, y1-y0
	n := w * h
	vals := make([]float64, n)
	var sum float64
	idx := 0
	for y := y0; y < y1; y++ {
		off := y * src.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			g := 0.299*float64(src.Pix[p]) + 0.587*float64(src.Pix[p+1]) + 0.114*float64(src.Pix[p+2])
			vals[idx] = g
			sum += g
			idx++
		}
	}
	mean := sum / float64(n)
	var sqSum float64
	for i := range vals {
		vals[i] -= mean
		sqSum += vals[i] * vals[i]
	}
	norm := math.Sqrt(sqSum)
	if norm < 1e-6 {
		return &GrayTemplate{W: w, H: h, Valid: false}
	}
	out := make([]float32, n)
	for i, v := range vals {
		out[i] = float32(v / norm)
	}
	return &GrayTemplate{W: w, H: h, Norm: out, Valid: true}
}

// MatchTemplateNCC evaluates OpenCV-equivalent TM_CCOEFF_NORMED across roi, skipping any candidate
// whose center falls inside an exclude rectangle.
func MatchTemplateNCC(img *image.RGBA, roi contract.Rect, tpl *GrayTemplate, threshold float64, exclude []contract.Rect, stride int) MatchResult {
	if img == nil || tpl == nil || !tpl.Valid || tpl.W <= 0 || tpl.H <= 0 {
		return MatchResult{}
	}
	if stride <= 0 {
		stride = 1
	}
	b := img.Bounds()
	if roi.Empty() {
		roi = contract.Rect{X: 0, Y: 0, W: b.Dx(), H: b.Dy()}
	}
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, b.Dx())
	y1 := min(roi.Y+roi.H, b.Dy())
	rw, rh := x1-x0, y1-y0
	if rw < tpl.W || rh < tpl.H {
		return MatchResult{}
	}

	// Precompute grayscale plane + integral images (sum and sum-of-squares) over ROI for fast variance lookup.
	gray := make([]float32, rw*rh)
	intSum := make([]float64, (rw+1)*(rh+1))
	intSq := make([]float64, (rw+1)*(rh+1))
	iw := rw + 1

	for y := range rh {
		srcOff := (y0+y)*img.Stride + x0*4
		gOff := y * rw
		var rowS, rowQ float64
		for x := range rw {
			p := srcOff + x*4
			g := 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
			gray[gOff+x] = float32(g)
			rowS += g
			rowQ += g * g
			intSum[(y+1)*iw+x+1] = intSum[y*iw+x+1] + rowS
			intSq[(y+1)*iw+x+1] = intSq[y*iw+x+1] + rowQ
		}
	}

	area := float64(tpl.W * tpl.H)
	bestScore := -1.0
	bestX, bestY := x0, y0

	for ry := 0; ry <= rh-tpl.H; ry += stride {
		for rx := 0; rx <= rw-tpl.W; rx += stride {
			cx := x0 + rx + tpl.W/2
			cy := y0 + ry + tpl.H/2
			if isExcluded(cx, cy, exclude) {
				continue
			}
			ay1 := (ry + tpl.H) * iw
			ay0 := ry * iw
			ax1 := rx + tpl.W
			s := intSum[ay1+ax1] - intSum[ay0+ax1] - intSum[ay1+rx] + intSum[ay0+rx]
			sq := intSq[ay1+ax1] - intSq[ay0+ax1] - intSq[ay1+rx] + intSq[ay0+rx]
			variance := sq - (s*s)/area
			if variance <= 1e-5 {
				continue
			}
			var dot float32
			tOff := 0
			for ty := range tpl.H {
				gRow := (ry+ty)*rw + rx
				tRow := tpl.Norm[tOff : tOff+tpl.W]
				pRow := gray[gRow : gRow+tpl.W]
				for tx := range tpl.W {
					dot += pRow[tx] * tRow[tx]
				}
				tOff += tpl.W
			}
			// Since sum(tpl.Norm) == 0, dot(patch - mean, tpl.Norm) == dot(patch, tpl.Norm).
			score := float64(dot) / math.Sqrt(variance)
			if score > bestScore {
				bestScore = score
				bestX = x0 + rx
				bestY = y0 + ry
			}
		}
	}

	box := contract.Rect{X: bestX, Y: bestY, W: tpl.W, H: tpl.H}
	return MatchResult{
		Hit:    bestScore >= threshold,
		Score:  bestScore,
		Box:    box,
		Center: box.Center(),
	}
}

func isExcluded(x, y int, rects []contract.Rect) bool {
	for _, rc := range rects {
		if rc.Contains(x, y) {
			return true
		}
	}
	return false
}
