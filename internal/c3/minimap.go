package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// MinimapMode classifies the four live Silver Palace minimap states.
type MinimapMode string

const (
	MinimapNorthLocked      MinimapMode = "north_locked"
	MinimapCameraLocked     MinimapMode = "camera_locked"
	MinimapTransparentArena MinimapMode = "transparent_arena"
	MinimapAbsent           MinimapMode = "map_absent"
)

// MinimapReading holds the unified multi-channel minimap decode output.
type MinimapReading struct {
	Mode             MinimapMode
	CameraYawDeg     float64
	BodyYawDeg       float64
	Confidence       float64
	PSR              float64
	HasCameraYaw     bool
	HasBodyYaw       bool
	MeanV            float64
	CardinalAngleDeg float64
}

// minimapDecoder owns temporal min-background and precomputed 72-bin player dart kernels.
type minimapDecoder struct {
	layout      Layout
	bgSide      int
	minBg       []float32
	bgSamples   int
	dartRad     int
	dartKernels [72][]float32
}

func newMinimapDecoder(layout Layout) *minimapDecoder {
	rad := max(layout.Minimap.CropRadius, 28)
	d := &minimapDecoder{
		layout:  layout,
		bgSide:  2*rad + 1,
		dartRad: 14,
	}
	d.initDartKernels()
	return d
}

func (d *minimapDecoder) ResetBackground() {
	d.minBg = nil
	d.bgSamples = 0
}

// initDartKernels builds 72 zero-mean unit-norm twin-wing dart templates (5 deg step)
// matching Silver Palace's bright white core + swallowtail notch player marker.
func (d *minimapDecoder) initDartKernels() {
	side := 2*d.dartRad + 1
	c := float64(d.dartRad)
	for bin := range 72 {
		ang := float64(bin*5) * math.Pi / 180.0
		sinA, cosA := math.Sin(ang), math.Cos(ang)
		k := make([]float32, side*side)
		var sum, cnt float64
		for y := range side {
			for x := range side {
				rx, ry := float64(x)-c, float64(y)-c
				if rx*rx+ry*ry > float64(d.dartRad*d.dartRad) {
					continue
				}
				// Local dart frame: fwd along heading, lat perpendicular right.
				fwd := rx*sinA - ry*cosA
				lat := math.Abs(rx*cosA + ry*sinA)
				var v float64
				switch {
				case fwd >= -4.5 && fwd <= 10.0 && lat <= (10.5-fwd)*0.48 && !(fwd < -1.0 && lat < (-fwd)*0.85):
					v = 1.0 // bright white twin-wing dart interior
				case fwd >= -6.5 && fwd <= 12.0 && lat <= (12.5-fwd)*0.56:
					v = -0.6 // dark olive-gold outline contrast ring
				}
				k[y*side+x] = float32(v)
				sum += v
				cnt++
			}
		}
		if cnt > 0 {
			mean := sum / cnt
			var sq float64
			for y := range side {
				for x := range side {
					rx, ry := float64(x)-c, float64(y)-c
					if rx*rx+ry*ry > float64(d.dartRad*d.dartRad) {
						k[y*side+x] = 0
						continue
					}
					v := float64(k[y*side+x]) - mean
					k[y*side+x] = float32(v)
					sq += v * v
				}
			}
			if norm := float32(math.Sqrt(sq)); norm > 1e-6 {
				for i := range k {
					k[i] /= norm
				}
			}
		}
		d.dartKernels[bin] = k
	}
}

func (d *minimapDecoder) centerAndScale(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) (contract.Point, float64) {
	b := img.Bounds()
	cArr := d.layout.Minimap.CenterFor(arena)
	pt := contract.Point{X: cArr[0], Y: cArr[1]}
	if vp != nil {
		pt = vp.MapPoint(pt, b.Dx(), b.Dy(), d.layout.Minimap.Anchor)
	}
	scale := float64(b.Dy()) / 720.0
	if scale <= 0 {
		scale = 1.0
	}
	return pt, scale
}

// Decode classifies the minimap mode and extracts camera yaw and player dart body yaw.
func (d *minimapDecoder) Decode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) MinimapReading {
	if img == nil {
		return MinimapReading{Mode: MinimapAbsent}
	}
	center, scale := d.centerAndScale(img, vp, arena)
	meanV := sampleInnerRingMeanV(img, center, 18.0*scale, 50.0*scale)
	bodyYaw, dartScore := d.readBodyYaw(img, center, scale)
	bezelR := d.layout.Minimap.BezelRadiusPx
	if bezelR <= 0 {
		bezelR = 55.7
	}
	cardDeg, cardPSR := detectCardinalBezel(img, center, bezelR*scale)
	arenaVMax := d.layout.Minimap.ArenaVMax
	if arenaVMax <= 0 {
		arenaVMax = 45.0
	}

	out := MinimapReading{
		BodyYawDeg:       bodyYaw,
		HasBodyYaw:       dartScore >= 0.34,
		MeanV:            meanV,
		CardinalAngleDeg: cardDeg,
	}

	switch {
	case cardPSR >= 2.8 && meanV >= arenaVMax:
		if math.Abs(ShortestAngleDiff(0, cardDeg)) > 4.0 {
			out.Mode = MinimapCameraLocked
			out.CameraYawDeg = math.Mod(-cardDeg+360.0, 360.0)
			out.HasCameraYaw = true
			out.Confidence = min(cardPSR/8.0, 1.0)
			out.PSR = cardPSR
			if out.HasBodyYaw {
				out.BodyYawDeg = math.Mod(out.CameraYawDeg+bodyYaw, 360.0)
			}
			return out
		}
		out.Mode = MinimapNorthLocked
	case meanV < arenaVMax && dartScore >= 0.45:
		out.Mode = MinimapTransparentArena
	case meanV >= arenaVMax && dartScore >= 0.36:
		out.Mode = MinimapNorthLocked
	default:
		out.Mode = MinimapAbsent
		return out
	}

	// For NORTH_LOCKED & TRANSPARENT_ARENA, decode 90-deg orthogonal signed-step frustum.
	yaw, psr, ok := d.readPolarFrustum90(img, center, scale)
	if ok {
		out.CameraYawDeg = yaw
		out.HasCameraYaw = true
		out.PSR = psr
		out.Confidence = min(psr/6.0, 1.0)
	}
	return out
}

// detectCardinalBezel locates the 90-degree periodic 4-cardinal (N/E/S/W) bezel ticks on the minimap rim.
func detectCardinalBezel(img *image.RGBA, center contract.Point, r float64) (float64, float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var energy [180]float64
	for i := range 180 {
		ang := float64(i*2) * math.Pi / 180.0
		sx := center.X + int(math.Round(r*math.Sin(ang)))
		sy := center.Y - int(math.Round(r*math.Cos(ang)))
		if sx < 3 || sx >= w-3 || sy < 3 || sy >= h-3 {
			continue
		}
		var maxL, minL float64 = 0, 255
		for dy := -2; dy <= 2; dy++ {
			off := (sy + dy) * img.Stride
			for dx := -2; dx <= 2; dx++ {
				p := off + (sx+dx)*4
				l := 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
				if l > maxL {
					maxL = l
				}
				if l < minL {
					minL = l
				}
			}
		}
		// Crisp high-contrast bright glyph on dark bezel ring.
		if maxL >= 175 {
			energy[i] = (maxL - minL) * (maxL / 255.0)
		}
	}
	var scores [180]float64
	bestIdx := 0
	bestVal := -1.0
	for i := range 180 {
		s := 0.25 * (energy[i] + energy[(i+45)%180] + energy[(i+90)%180] + energy[(i+135)%180])
		scores[i] = s
		if s > bestVal {
			bestVal = s
			bestIdx = i
		}
	}
	if bestVal <= 12.0 {
		return 0, 0
	}
	var sideSum, sideSq, sideCnt float64
	for i := range 180 {
		dIdx := min(absInt(i-bestIdx), 180-absInt(i-bestIdx))
		// Exclude 4-fold symmetric peaks (+/- 8 bins = 16 deg around each 90-deg lobe).
		if dIdx%45 <= 8 || 45-(dIdx%45) <= 8 {
			continue
		}
		sideSum += scores[i]
		sideSq += scores[i] * scores[i]
		sideCnt++
	}
	if sideCnt < 10 {
		return float64(bestIdx * 2), 0
	}
	mean := sideSum / sideCnt
	std := math.Sqrt(max(sideSq/sideCnt-mean*mean, 1e-6))
	psr := (bestVal - mean) / std
	return float64(bestIdx * 2), psr
}

// readPolarFrustum90 extracts camera yaw via temporal min-background subtraction and
// Gia 90-degree signed-step orthogonal angular correlation (immune to roads/icons/buildings).
func (d *minimapDecoder) readPolarFrustum90(img *image.RGBA, center contract.Point, scale float64) (float64, float64, bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rad := d.bgSide / 2
	nPix := d.bgSide * d.bgSide
	curLuma := make([]float32, nPix)
	satMask := make([]bool, nPix)
	// Sample normalized 720p-equivalent patch around center using scale.
	for y := range d.bgSide {
		sy := center.Y + int(math.Round(float64(y-rad)*scale))
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for x := range d.bgSide {
			sx := center.X + int(math.Round(float64(x-rad)*scale))
			if sx < 0 || sx >= w {
				continue
			}
			p := off + sx*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			idx := y*d.bgSide + x
			curLuma[idx] = 0.299*float32(r) + 0.587*float32(g) + 0.114*float32(bl)
			_, s, _ := vision.RGBToHSV(r, g, bl)
			if s > 140 {
				satMask[idx] = true
			}
		}
	}
	// Update rolling temporal minimum background (cap adaptation after 16 frames to avoid stale lock).
	if len(d.minBg) != nPix {
		d.minBg = make([]float32, nPix)
		copy(d.minBg, curLuma)
		d.bgSamples = 1
	} else {
		d.bgSamples++
		for i, v := range curLuma {
			if v < d.minBg[i] {
				d.minBg[i] = v
			} else if d.bgSamples > 12 {
				d.minBg[i] = 0.96*d.minBg[i] + 0.04*v
			}
		}
	}

	// Build foreground brightness delta D_t in polar coordinates (360 deg x radial rings).
	f := d.layout.Minimap.Frustum
	rMin := max(int(math.Ceil(max(f.ArrowMaskRadiusPx, f.InnerRadiusPx))), 10)
	rMax := min(int(math.Floor(max(f.OuterDepthPx, 24.0))), rad-1)
	if rMax <= rMin+2 {
		return 0, 0, false
	}
	var ringProf [360]float64
	useBg := d.bgSamples >= 3
	for deg := range 360 {
		ang := float64(deg) * math.Pi / 180.0
		sinA, cosA := math.Sin(ang), math.Cos(ang)
		var sum, cnt float64
		for r := rMin; r <= rMax; r++ {
			px := rad + int(math.Round(float64(r)*sinA))
			py := rad - int(math.Round(float64(r)*cosA))
			if px < 0 || px >= d.bgSide || py < 0 || py >= d.bgSide {
				continue
			}
			idx := py*d.bgSide + px
			if satMask[idx] {
				continue
			}
			val := float64(curLuma[idx])
			if useBg {
				val = max(val-float64(d.minBg[idx]), 0)
			}
			sum += val
			cnt++
		}
		if cnt > 0 {
			ringProf[deg] = sum / cnt
		}
	}

	// Compute angular signed derivatives L(theta) and R(theta), mutually inhibit, and correlate at 90-deg span.
	var lPos, rNeg [360]float64
	for deg := range 360 {
		prev := ringProf[(deg+357)%360]
		next := ringProf[(deg+3)%360]
		grad := next - prev
		if grad > 4.0 {
			lPos[deg] = grad - 4.0
		} else if grad < -4.0 {
			rNeg[deg] = -grad - 4.0
		}
	}
	var qScore [360]float64
	bestDeg, bestQ := 0, -1.0
	for deg := range 360 {
		leftEdge := lPos[(deg+315)%360]
		var sum float64
		for delta := -3; delta <= 3; delta++ {
			wTri := float64(4-absInt(delta)) / 4.0
			rightEdge := rNeg[(deg+45+delta+360)%360]
			sum += wTri * leftEdge * rightEdge
		}
		qScore[deg] = sum
		if sum > bestQ {
			bestQ = sum
			bestDeg = deg
		}
	}
	if bestQ <= 1e-3 {
		return 0, 0, false
	}
	var sSum, sSq, sCnt float64
	for deg := range 360 {
		if math.Abs(ShortestAngleDiff(float64(deg), float64(bestDeg))) <= 20.0 {
			continue
		}
		sSum += qScore[deg]
		sSq += qScore[deg] * qScore[deg]
		sCnt++
	}
	mean := sSum / max(sCnt, 1)
	std := math.Sqrt(max(sSq/max(sCnt, 1)-mean*mean, 1e-6))
	psr := (bestQ - mean) / std
	if psr < 2.2 {
		return 0, psr, false
	}
	prevQ := qScore[(bestDeg+359)%360]
	nextQ := qScore[(bestDeg+1)%360]
	offset := 0.0
	if denom := 2.0 * (2.0*bestQ - prevQ - nextQ); math.Abs(denom) > 1e-6 {
		offset = clampFloat((prevQ-nextQ)/denom, -0.5, 0.5)
	}
	return math.Mod(float64(bestDeg)+offset+360.0, 360.0), psr, true
}

// readBodyYaw matches the center player dart via zero-mean local high-pass 72-bin kernels.
func (d *minimapDecoder) readBodyYaw(img *image.RGBA, center contract.Point, scale float64) (float64, float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	side := 2*d.dartRad + 1
	luma := make([]float64, side*side)
	for y := range side {
		sy := center.Y + int(math.Round(float64(y-d.dartRad)*scale))
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for x := range side {
			sx := center.X + int(math.Round(float64(x-d.dartRad)*scale))
			if sx < 0 || sx >= w {
				continue
			}
			p := off + sx*4
			luma[y*side+x] = 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
		}
	}
	// High-pass: subtract 5x5 local mean and zero-mean normalize inside disk r <= dartRad.
	hp := make([]float32, side*side)
	var sum, cnt float64
	for y := range side {
		for x := range side {
			rx, ry := x-d.dartRad, y-d.dartRad
			if rx*rx+ry*ry > d.dartRad*d.dartRad {
				continue
			}
			var ls, lc float64
			for dy := -2; dy <= 2; dy++ {
				yy := min(max(y+dy, 0), side-1)
				for dx := -2; dx <= 2; dx++ {
					xx := min(max(x+dx, 0), side-1)
					ls += luma[yy*side+xx]
					lc++
				}
			}
			v := luma[y*side+x] - ls/lc
			hp[y*side+x] = float32(v)
			sum += v
			cnt++
		}
	}
	if cnt < 16 {
		return 0, 0
	}
	mean := sum / cnt
	var sq float64
	for y := range side {
		for x := range side {
			rx, ry := x-d.dartRad, y-d.dartRad
			if rx*rx+ry*ry > d.dartRad*d.dartRad {
				hp[y*side+x] = 0
				continue
			}
			v := float64(hp[y*side+x]) - mean
			hp[y*side+x] = float32(v)
			sq += v * v
		}
	}
	norm := float32(math.Sqrt(sq))
	if norm < 1e-3 {
		return 0, 0
	}
	var scores [72]float64
	bestBin, bestScore := 0, -1.0
	for bin := range 72 {
		k := d.dartKernels[bin]
		var dot float32
		for i, v := range hp {
			dot += v * k[i]
		}
		sc := float64(dot / norm)
		scores[bin] = sc
		if sc > bestScore {
			bestScore, bestBin = sc, bin
		}
	}
	prevS := scores[(bestBin+71)%72]
	nextS := scores[(bestBin+1)%72]
	off := 0.0
	if denom := 2.0 * (2.0*bestScore - prevS - nextS); math.Abs(denom) > 1e-6 {
		off = clampFloat((prevS-nextS)/denom, -0.5, 0.5)
	}
	return math.Mod((float64(bestBin)+off)*5.0+360.0, 360.0), bestScore
}

func sampleInnerRingMeanV(img *image.RGBA, center contract.Point, rIn, rOut float64) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rad := int(math.Ceil(rOut))
	rIn2, rOut2 := rIn*rIn, rOut*rOut
	var sum float64
	var cnt int
	for dy := -rad; dy <= rad; dy += 2 {
		sy := center.Y + dy
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for dx := -rad; dx <= rad; dx += 2 {
			d2 := float64(dx*dx + dy*dy)
			if d2 < rIn2 || d2 > rOut2 {
				continue
			}
			sx := center.X + dx
			if sx < 0 || sx >= w {
				continue
			}
			p := off + sx*4
			sum += float64(max(img.Pix[p], max(img.Pix[p+1], img.Pix[p+2])))
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

// MinimapTextureValid enforces the 4-quadrant variance gate (overall std >= 0.65, >= 3 quadrants > 0.45)
// before trusting minimap terrain odometry.
func MinimapTextureValid(img *image.RGBA, center contract.Point, rIn, rOut float64) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rad := int(math.Ceil(rOut))
	rIn2, rOut2 := rIn*rIn, rOut*rOut
	var sum, sq, cnt [4]float64
	var allSum, allSq, allCnt float64
	for dy := -rad; dy <= rad; dy += 2 {
		sy := center.Y + dy
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for dx := -rad; dx <= rad; dx += 2 {
			d2 := float64(dx*dx + dy*dy)
			if d2 < rIn2 || d2 > rOut2 {
				continue
			}
			sx := center.X + dx
			if sx < 0 || sx >= w {
				continue
			}
			p := off + sx*4
			v := (0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])) / 255.0 * 16.0
			q := 0
			if dx >= 0 {
				q |= 1
			}
			if dy >= 0 {
				q |= 2
			}
			sum[q] += v
			sq[q] += v * v
			cnt[q]++
			allSum += v
			allSq += v * v
			allCnt++
		}
	}
	if allCnt < 32 {
		return false
	}
	allMean := allSum / allCnt
	allStd := math.Sqrt(max(allSq/allCnt-allMean*allMean, 0))
	if allStd < 0.65 {
		return false
	}
	goodQuads := 0
	for q := range 4 {
		if cnt[q] < 8 {
			continue
		}
		m := sum[q] / cnt[q]
		if math.Sqrt(max(sq[q]/cnt[q]-m*m, 0)) > 0.45 {
			goodQuads++
		}
	}
	return goodQuads >= 3
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
