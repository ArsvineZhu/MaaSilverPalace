package vision

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// RGBToHSV converts 8-bit RGB to OpenCV-compatible HSV (H in [0..180], S in [0..255], V in [0..255]).
func RGBToHSV(r, g, b uint8) (uint8, uint8, uint8) {
	rf, gf, bf := float64(r), float64(g), float64(b)
	cMax := max(rf, gf, bf)
	cMin := min(rf, gf, bf)
	delta := cMax - cMin

	var h float64
	if delta > 0 {
		switch cMax {
		case rf:
			h = 30.0 * math.Mod((gf-bf)/delta+6.0, 6.0)
		case gf:
			h = 30.0 * ((bf-rf)/delta + 2.0)
		default:
			h = 30.0 * ((rf-gf)/delta + 4.0)
		}
	}
	var s float64
	if cMax > 0 {
		s = (delta / cMax) * 255.0
	}
	return uint8(math.Round(h)), uint8(math.Round(s)), uint8(math.Round(cMax))
}

// Hist2DHSV18x8 computes an 18x8 2D (Hue x Saturation) normalized histogram and mean saturation [0..255].
func Hist2DHSV18x8(img *image.RGBA, roi contract.Rect) ([144]float32, float64) {
	var hist [144]float32
	if img == nil {
		return hist, 0
	}
	b := img.Bounds()
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, b.Dx())
	y1 := min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return hist, 0
	}
	var satSum float64
	var count int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			h, s, _ := RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			hb := min(int(h)*18/181, 17)
			sb := min(int(s)*8/256, 7)
			hist[hb*8+sb]++
			satSum += float64(s)
			count++
		}
	}
	if count == 0 {
		return hist, 0
	}
	var mean float32
	for i := range hist {
		mean += hist[i]
	}
	mean /= 144.0
	var normSq float64
	for i := range hist {
		hist[i] -= mean
		normSq += float64(hist[i]) * float64(hist[i])
	}
	norm := float32(math.Sqrt(normSq))
	if norm > 1e-6 {
		for i := range hist {
			hist[i] /= norm
		}
	}
	return hist, satSum / float64(count)
}

// CorrelateHist returns the Pearson correlation [-1..1] between two normalized 18x8 histograms.
func CorrelateHist(a, b [144]float32) float64 {
	var dot float32
	for i := range 144 {
		dot += a[i] * b[i]
	}
	return float64(dot)
}
