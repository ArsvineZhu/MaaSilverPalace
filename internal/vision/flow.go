package vision

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// FingerprintROI computes a 16x8 4-bit quantized luma hash (128 bytes) strictly inside roi
// (or the full frame when roi is empty) so background animations outside a static UI ROI
// do not invalidate OCR memoization.
func FingerprintROI(src *image.RGBA, roi contract.Rect) [128]uint8 {
	var fp [128]uint8
	if src == nil {
		return fp
	}
	b := src.Bounds()
	if roi.Empty() {
		roi = contract.Rect{X: 0, Y: 0, W: b.Dx(), H: b.Dy()}
	}
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, b.Dx())
	y1 := min(roi.Y+roi.H, b.Dy())
	rw, rh := x1-x0, y1-y0
	if rw <= 0 || rh <= 0 {
		return fp
	}
	const cols, rows = 16, 8
	for r := range rows {
		ry0 := y0 + r*rh/rows
		ry1 := max(y0+(r+1)*rh/rows, ry0+1)
		for c := range cols {
			rx0 := x0 + c*rw/cols
			rx1 := max(x0+(c+1)*rw/cols, rx0+1)
			var sum, cnt int
			for y := ry0; y < ry1 && y < y1; y++ {
				rowOff := y * src.Stride
				for x := rx0; x < rx1 && x < x1; x++ {
					p := rowOff + x*4
					luma := (299*int(src.Pix[p]) + 587*int(src.Pix[p+1]) + 114*int(src.Pix[p+2])) / 1000
					sum += luma
					cnt++
				}
			}
			if cnt > 0 {
				fp[r*cols+c] = uint8((sum / cnt) >> 4)
			}
		}
	}
	return fp
}

// EstimateShift2D estimates the 2D translational shift (dx, dy) in pixels such that
// curr(x + dx, y + dy) ≈ prev(x, y) over roi, returning zero-mean normalized correlation conf in [0, 1].
func EstimateShift2D(prev, curr *image.RGBA, roi contract.Rect, maxShiftPx int) (float64, float64, float64) {
	if prev == nil || curr == nil {
		return 0, 0, 0
	}
	if prev == curr {
		return 0, 0, 1
	}
	pb, cb := prev.Bounds(), curr.Bounds()
	w := min(pb.Dx(), cb.Dx())
	h := min(pb.Dy(), cb.Dy())
	if w <= 8 || h <= 8 {
		return 0, 0, 0
	}
	if roi.Empty() {
		roi = contract.Rect{X: 0, Y: 0, W: w, H: h}
	}
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, w)
	y1 := min(roi.Y+roi.H, h)
	rw, rh := x1-x0, y1-y0
	if rw < 16 || rh < 16 {
		return 0, 0, 0
	}
	if maxShiftPx <= 0 {
		maxShiftPx = 24
	}
	maxShift := min(maxShiftPx, min(rw, rh)/3)
	if maxShift < 1 {
		return 0, 0, 0
	}

	pFull := extractGrayPlane(prev, x0, y0, rw, rh)
	cFull := extractGrayPlane(curr, x0, y0, rw, rh)

	bestDX, bestDY := 0, 0
	if rw >= 64 && rh >= 64 && maxShift >= 4 {
		cw, ch := rw/2, rh/2
		pCoarse := downsampleGray2x(pFull, rw, rh)
		cCoarse := downsampleGray2x(cFull, rw, rh)
		cMax := max(maxShift/2, 1)
		cdx, cdy, cScore := searchShiftZNCC(pCoarse, cCoarse, cw, ch, cMax, -cMax, cMax, -cMax, cMax, 2)
		if cScore <= 0 {
			return 0, 0, 0
		}
		bestDX, bestDY = cdx*2, cdy*2
		// Fine full-resolution refinement in +/-2px around coarse peak.
		fdx, fdy, fScore := searchShiftZNCC(pFull, cFull, rw, rh, maxShift, bestDX-2, bestDX+2, bestDY-2, bestDY+2, 2)
		if fScore <= 0 {
			return 0, 0, 0
		}
		subDX, subDY := refineSubpixelZNCC(pFull, cFull, rw, rh, maxShift, fdx, fdy, fScore, 2)
		return subDX, subDY, min(max(fScore, 0), 1)
	}

	fdx, fdy, fScore := searchShiftZNCC(pFull, cFull, rw, rh, maxShift, -maxShift, maxShift, -maxShift, maxShift, 1)
	if fScore <= 0 {
		return 0, 0, 0
	}
	subDX, subDY := refineSubpixelZNCC(pFull, cFull, rw, rh, maxShift, fdx, fdy, fScore, 1)
	return subDX, subDY, min(max(fScore, 0), 1)
}

func extractGrayPlane(img *image.RGBA, x0, y0, rw, rh int) []float32 {
	out := make([]float32, rw*rh)
	for y := range rh {
		srcOff := (y0+y)*img.Stride + x0*4
		dstOff := y * rw
		for x := range rw {
			p := srcOff + x*4
			out[dstOff+x] = 0.299*float32(img.Pix[p]) + 0.587*float32(img.Pix[p+1]) + 0.114*float32(img.Pix[p+2])
		}
	}
	return out
}

func downsampleGray2x(src []float32, w, h int) []float32 {
	dw, dh := w/2, h/2
	out := make([]float32, dw*dh)
	for y := range dh {
		r0 := (y * 2) * w
		r1 := r0 + w
		dst := y * dw
		for x := range dw {
			sx := x * 2
			out[dst+x] = 0.25 * (src[r0+sx] + src[r0+sx+1] + src[r1+sx] + src[r1+sx+1])
		}
	}
	return out
}

func searchShiftZNCC(prev, curr []float32, w, h, margin, minDX, maxDX, minDY, maxDY, sampleStep int) (int, int, float64) {
	minDX = max(minDX, -margin)
	maxDX = min(maxDX, margin)
	minDY = max(minDY, -margin)
	maxDY = min(maxDY, margin)
	if sampleStep < 1 {
		sampleStep = 1
	}
	bestScore := -1.0
	bestDX, bestDY := 0, 0
	for dy := minDY; dy <= maxDY; dy++ {
		for dx := minDX; dx <= maxDX; dx++ {
			sc := evalZNCC(prev, curr, w, h, margin, dx, dy, sampleStep)
			if sc > bestScore {
				bestScore = sc
				bestDX = dx
				bestDY = dy
			}
		}
	}
	return bestDX, bestDY, bestScore
}

func evalZNCC(prev, curr []float32, w, h, margin, dx, dy, step int) float64 {
	var sumP, sumC, sumPP, sumCC, sumPC float64
	var n float64
	for y := margin; y < h-margin; y += step {
		pRow := y * w
		cRow := (y + dy) * w
		for x := margin; x < w-margin; x += step {
			pv := float64(prev[pRow+x])
			cv := float64(curr[cRow+x+dx])
			sumP += pv
			sumC += cv
			sumPP += pv * pv
			sumCC += cv * cv
			sumPC += pv * cv
			n++
		}
	}
	if n < 16 {
		return -1.0
	}
	varP := sumPP - (sumP*sumP)/n
	varC := sumCC - (sumC*sumC)/n
	if varP <= 1e-3 || varC <= 1e-3 {
		return -1.0
	}
	cov := sumPC - (sumP*sumC)/n
	return cov / math.Sqrt(varP*varC)
}

func refineSubpixelZNCC(prev, curr []float32, w, h, margin, dx, dy int, center float64, sampleStep int) (float64, float64) {
	rx, ry := float64(dx), float64(dy)
	if dx > -margin && dx < margin {
		l := evalZNCC(prev, curr, w, h, margin, dx-1, dy, sampleStep)
		r := evalZNCC(prev, curr, w, h, margin, dx+1, dy, sampleStep)
		if denom := 2.0 * (2.0*center - l - r); math.Abs(denom) > 1e-6 {
			rx += min(max((l-r)/denom, -0.5), 0.5)
		}
	}
	if dy > -margin && dy < margin {
		u := evalZNCC(prev, curr, w, h, margin, dx, dy-1, sampleStep)
		d := evalZNCC(prev, curr, w, h, margin, dx, dy+1, sampleStep)
		if denom := 2.0 * (2.0*center - u - d); math.Abs(denom) > 1e-6 {
			ry += min(max((u-d)/denom, -0.5), 0.5)
		}
	}
	return rx, ry
}
