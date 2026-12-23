package vision

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	avatarSize             = 64
	avatarMaskRadFrac      = 0.72
	avatarDefaultThreshold = 0.48
)

// AvatarMatch reports the top character/variant match for a circular portrait crop.
type AvatarMatch struct {
	CharID  string
	Variant string
	Score   float64
	NCC     float64
	HSV     float64
	Hit     bool
}

type avatarTemplate struct {
	charID  string
	variant string
	gray    []float32
	hsv     [144]float32
}

// AvatarMatcher recognizes characters across screens (同谋 strip, Combat Radial Wheel) using
// circularly masked NCC + 18x8 HSV histogram correlation over multi-variant skin templates.
type AvatarMatcher struct {
	templates []avatarTemplate
	maskIdx   [][2]int
	threshold float64
}

// LoadAvatarMatcher loads all avatars/<char_id>/*.png templates from avatarsDir.
func LoadAvatarMatcher(avatarsDir string) (*AvatarMatcher, error) {
	entries, err := os.ReadDir(avatarsDir)
	if err != nil {
		return nil, fmt.Errorf("read avatars dir %s: %w", avatarsDir, err)
	}
	maskIdx := buildCircleMaskIdx(avatarSize, avatarMaskRadFrac)
	m := &AvatarMatcher{maskIdx: maskIdx, threshold: avatarDefaultThreshold}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		charID := entry.Name()
		files, fErr := os.ReadDir(filepath.Join(avatarsDir, charID))
		if fErr != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.EqualFold(filepath.Ext(f.Name()), ".png") {
				continue
			}
			rgba, lErr := loadPNGAsRGBA(filepath.Join(avatarsDir, charID, f.Name()))
			if lErr != nil {
				continue
			}
			b := rgba.Bounds()
			gray, hsv := extractMaskedCircleFeatures(rgba, float64(b.Dx())*0.5, float64(b.Dy())*0.5, float64(min(b.Dx(), b.Dy()))*0.5, maskIdx)
			variant := strings.TrimSuffix(f.Name(), filepath.Ext(f.Name()))
			m.templates = append(m.templates, avatarTemplate{charID: charID, variant: variant, gray: gray, hsv: hsv})
		}
	}
	sort.Slice(m.templates, func(i, j int) bool {
		if m.templates[i].charID != m.templates[j].charID {
			return m.templates[i].charID < m.templates[j].charID
		}
		return m.templates[i].variant < m.templates[j].variant
	})
	if len(m.templates) == 0 {
		return nil, fmt.Errorf("no avatar PNG templates found in %s", avatarsDir)
	}
	return m, nil
}

func (m *AvatarMatcher) Count() int         { return len(m.templates) }
func (m *AvatarMatcher) Threshold() float64 { return m.threshold }

// MatchCircle crops a circular portrait around (cx, cy, radius), searches ±4px shifts, and returns the best match.
func (m *AvatarMatcher) MatchCircle(img *image.RGBA, cx, cy, radius int) AvatarMatch {
	if m == nil || img == nil || radius <= 0 || len(m.templates) == 0 {
		return AvatarMatch{}
	}
	shifts := [...]int{-4, -2, 0, 2, 4}
	best := AvatarMatch{Score: -1}
	r := float64(radius)
	for _, dy := range shifts {
		for _, dx := range shifts {
			gray, hsv := extractMaskedCircleFeatures(img, float64(cx+dx), float64(cy+dy), r, m.maskIdx)
			for i := range m.templates {
				tpl := &m.templates[i]
				ncc := dotFloat32(gray, tpl.gray)
				hc := CorrelateHist(hsv, tpl.hsv)
				score := 0.55*ncc + 0.45*hc
				if score > best.Score {
					best = AvatarMatch{CharID: tpl.charID, Variant: tpl.variant, Score: score, NCC: ncc, HSV: hc, Hit: score >= m.threshold}
				}
			}
		}
	}
	return best
}

func buildCircleMaskIdx(size int, radFrac float64) [][2]int {
	half := float64(size) * 0.5
	r2 := (radFrac * half) * (radFrac * half)
	out := make([][2]int, 0, size*size)
	for y := range size {
		dy := float64(y) + 0.5 - half
		for x := range size {
			dx := float64(x) + 0.5 - half
			if dx*dx+dy*dy <= r2 {
				out = append(out, [2]int{x, y})
			}
		}
	}
	return out
}

func extractMaskedCircleFeatures(img *image.RGBA, cx, cy, radius float64, maskIdx [][2]int) ([]float32, [144]float32) {
	gray := make([]float32, len(maskIdx))
	var hist [144]float32
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || len(maskIdx) == 0 {
		return gray, hist
	}
	x0, y0, span := cx-radius, cy-radius, 2.0*radius
	for i, pt := range maskIdx {
		sx := x0 + (float64(pt[0])+0.5)*span/float64(avatarSize) - 0.5
		sy := y0 + (float64(pt[1])+0.5)*span/float64(avatarSize) - 0.5
		r, g, bl := sampleBilinearRGB(img, w, h, sx, sy)
		gray[i] = float32(0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl))
		hv, sv, _ := RGBToHSV(r, g, bl)
		hist[min(int(hv)*18/181, 17)*8+min(int(sv)*8/256, 7)]++
	}
	normalizeVec(gray)
	normalizeVec(hist[:])
	return gray, hist
}

func normalizeVec(v []float32) {
	if len(v) == 0 {
		return
	}
	var sum float32
	for _, x := range v {
		sum += x
	}
	mean := sum / float32(len(v))
	var sq float64
	for i := range v {
		v[i] -= mean
		sq += float64(v[i]) * float64(v[i])
	}
	if norm := float32(math.Sqrt(sq)); norm > 1e-6 {
		for i := range v {
			v[i] /= norm
		}
	}
}

func sampleBilinearRGB(img *image.RGBA, w, h int, sx, sy float64) (uint8, uint8, uint8) {
	sx = min(max(sx, 0), float64(w-1))
	sy = min(max(sy, 0), float64(h-1))
	x0, y0 := int(sx), int(sy)
	x1, y1 := min(x0+1, w-1), min(y0+1, h-1)
	fx, fy := sx-float64(x0), sy-float64(y0)
	w00, w10 := (1-fx)*(1-fy), fx*(1-fy)
	w01, w11 := (1-fx)*fy, fx*fy
	p00, p10 := y0*img.Stride+x0*4, y0*img.Stride+x1*4
	p01, p11 := y1*img.Stride+x0*4, y1*img.Stride+x1*4
	pix := img.Pix
	ch := func(off int) uint8 {
		return uint8(math.Round(w00*float64(pix[p00+off]) + w10*float64(pix[p10+off]) + w01*float64(pix[p01+off]) + w11*float64(pix[p11+off])))
	}
	return ch(0), ch(1), ch(2)
}

func dotFloat32(a, b []float32) float64 {
	var sum float32
	for i := range min(len(a), len(b)) {
		sum += a[i] * b[i]
	}
	return float64(sum)
}

func loadPNGAsRGBA(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba, nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst, nil
}
