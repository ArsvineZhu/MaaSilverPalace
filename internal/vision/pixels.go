package vision

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // Register JPEG decoder for image.Decode.
	"image/png"
	"math"
	"os"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// ToRGBA returns img as an *image.RGBA, converting only when necessary.
func ToRGBA(img image.Image) *image.RGBA {
	if img == nil {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds().Min.X == 0 && rgba.Bounds().Min.Y == 0 {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// CloneRGBA makes a deep copy of an *image.RGBA frame so it survives subsequent Session.Capture() buffer reuse.
func CloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

// CropRGBA extracts a clamped sub-rectangle into a compact 0-based *image.RGBA.
func CropRGBA(src *image.RGBA, roi contract.Rect) *image.RGBA {
	if src == nil {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	b := src.Bounds()
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, b.Dx())
	y1 := min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	w, h := x1-x0, y1-y0
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		srcOff := (y0+y)*src.Stride + x0*4
		dstOff := y * dst.Stride
		copy(dst.Pix[dstOff:dstOff+w*4], src.Pix[srcOff:srcOff+w*4])
	}
	return dst
}

// ResizeRGBA performs fast bilinear resizing to (dstW, dstH).
func ResizeRGBA(src *image.RGBA, dstW, dstH int) *image.RGBA {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return image.NewRGBA(image.Rect(0, 0, max(dstW, 1), max(dstH, 1)))
	}
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()
	if srcW == dstW && srcH == dstH {
		return CloneRGBA(src)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for dy := range dstH {
		fy := (float64(dy)+0.5)*yRatio - 0.5
		if fy < 0 {
			fy = 0
		}
		y0 := min(int(fy), srcH-1)
		y1 := min(y0+1, srcH-1)
		wy := fy - float64(y0)

		for dx := range dstW {
			fx := (float64(dx)+0.5)*xRatio - 0.5
			if fx < 0 {
				fx = 0
			}
			x0 := min(int(fx), srcW-1)
			x1 := min(x0+1, srcW-1)
			wx := fx - float64(x0)

			o00 := y0*src.Stride + x0*4
			o10 := y0*src.Stride + x1*4
			o01 := y1*src.Stride + x0*4
			o11 := y1*src.Stride + x1*4
			dOff := dy*dst.Stride + dx*4

			for c := range 3 {
				v0 := float64(src.Pix[o00+c])*(1-wx) + float64(src.Pix[o10+c])*wx
				v1 := float64(src.Pix[o01+c])*(1-wx) + float64(src.Pix[o11+c])*wx
				dst.Pix[dOff+c] = uint8(math.Round(v0*(1-wy) + v1*wy))
			}
			dst.Pix[dOff+3] = 0xff
		}
	}
	return dst
}

// Fingerprint32x18 computes a 32x18 4-bit quantized luma fingerprint (576 bytes) for frame deduplication and stuck checks.
func Fingerprint32x18(src *image.RGBA) [576]uint8 {
	var fp [576]uint8
	if src == nil {
		return fp
	}
	w := src.Bounds().Dx()
	h := src.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return fp
	}
	const cols, rows = 32, 18
	for r := range rows {
		y0 := r * h / rows
		y1 := max((r+1)*h/rows, y0+1)
		for c := range cols {
			x0 := c * w / cols
			x1 := max((c+1)*w/cols, x0+1)
			var sum int
			var cnt int
			for y := y0; y < y1 && y < h; y++ {
				rowOff := y * src.Stride
				for x := x0; x < x1 && x < w; x++ {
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

// FingerprintL1 returns the mean absolute bucket delta across two 32x18 fingerprints.
func FingerprintL1(a, b [576]uint8) float64 {
	var diff int
	for i := range 576 {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		diff += d
	}
	return float64(diff) / 576.0
}

// MeanLuma computes average grayscale luminance [0..255] inside roi.
func MeanLuma(src *image.RGBA, roi contract.Rect) float64 {
	if src == nil {
		return 0
	}
	b := src.Bounds()
	x0 := max(roi.X, 0)
	y0 := max(roi.Y, 0)
	x1 := min(roi.X+roi.W, b.Dx())
	y1 := min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	var sum float64
	var count int
	for y := y0; y < y1; y++ {
		off := y * src.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			sum += 0.299*float64(src.Pix[p]) + 0.587*float64(src.Pix[p+1]) + 0.114*float64(src.Pix[p+2])
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

func LoadImageRGBA(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	return ToRGBA(img), nil
}

func SavePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return png.Encode(f, img)
}
