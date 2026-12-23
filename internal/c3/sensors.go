package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// CompassSensor estimates camera yaw [0, 360) from the white frustum cone on the locked-north minimap.
type CompassSensor struct {
	layout    Layout
	side      int
	templates [360][]float32
}

func NewCompassSensor(layout Layout) *CompassSensor {
	rad := max(layout.Minimap.CropRadius, 24)
	side := 2*rad + 1
	cs := &CompassSensor{layout: layout, side: side}
	f := layout.Minimap.Frustum
	halfRad := f.HalfAngleDeg * math.Pi / 180.0
	cx, cy := float64(rad), float64(rad)

	for deg := range 360 {
		vec := make([]float32, side*side)
		ang := float64(deg) * math.Pi / 180.0
		dx0 := math.Sin(ang)
		dy0 := -math.Cos(ang)
		var sum float64
		for y := range side {
			for x := range side {
				rx, ry := float64(x)-cx, float64(y)-cy
				dist := math.Hypot(rx, ry)
				if dist < f.InnerRadiusPx || dist > f.OuterDepthPx {
					continue
				}
				dot := (rx*dx0 + ry*dy0) / dist
				cosHalf := math.Cos(halfRad)
				if dot >= cosHalf {
					w := (dot - cosHalf) / max(1.0-cosHalf, 1e-3)
					vec[y*side+x] = float32(w)
					sum += w
				}
			}
		}
		if sum > 0 {
			mean := float32(sum / float64(side*side))
			var sq float64
			for i := range vec {
				vec[i] -= mean
				sq += float64(vec[i]) * float64(vec[i])
			}
			norm := float32(math.Sqrt(sq))
			if norm > 1e-6 {
				for i := range vec {
					vec[i] /= norm
				}
			}
		}
		cs.templates[deg] = vec
	}
	return cs
}

func (cs *CompassSensor) ReadYaw(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) (float64, float64, bool) {
	if img == nil {
		return 0, 0, false
	}
	b := img.Bounds()
	centerRef := contract.Point{X: cs.layout.Minimap.Center[0], Y: cs.layout.Minimap.Center[1]}
	center := centerRef
	if vp != nil {
		center = vp.MapPoint(centerRef, b.Dx(), b.Dy(), cs.layout.Minimap.Anchor)
	}
	rad := cs.side / 2
	signal := make([]float32, cs.side*cs.side)
	f := cs.layout.Minimap.Frustum
	var active int
	var sigSq float64

	for y := range cs.side {
		sy := center.Y - rad + y
		if sy < 0 || sy >= b.Dy() {
			continue
		}
		off := sy * img.Stride
		for x := range cs.side {
			sx := center.X - rad + x
			if sx < 0 || sx >= b.Dx() {
				continue
			}
			p := off + sx*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			luma := (299*r + 587*g + 114*bl) / 1000
			chroma := max(r, g, bl) - min(r, g, bl)
			if luma >= f.WhiteLumaMin && chroma <= f.WhiteChromaMax {
				val := float32(luma - f.WhiteLumaMin + 16)
				signal[y*cs.side+x] = val
				sigSq += float64(val) * float64(val)
				active++
			}
		}
	}
	if active < 8 || sigSq <= 1e-5 {
		return 0, 0, false
	}
	sigNorm := float32(math.Sqrt(sigSq))

	var scores [360]float64
	bestDeg := 0
	bestScore := -1.0
	for deg := range 360 {
		tpl := cs.templates[deg]
		var dot float32
		for i, v := range signal {
			if v != 0 {
				dot += v * tpl[i]
			}
		}
		sc := float64(dot / sigNorm)
		scores[deg] = sc
		if sc > bestScore {
			bestScore = sc
			bestDeg = deg
		}
	}
	if bestScore < 0.12 {
		return 0, bestScore, false
	}
	prev := scores[(bestDeg+359)%360]
	next := scores[(bestDeg+1)%360]
	denom := 2.0 * (2.0*bestScore - prev - next)
	offset := 0.0
	if math.Abs(denom) > 1e-6 {
		offset = clampFloat((prev-next)/denom, -0.5, 0.5)
	}
	yaw := math.Mod(float64(bestDeg)+offset+360.0, 360.0)
	return yaw, bestScore, true
}

type RadarCueKind string

const (
	RadarCueNone   RadarCueKind = "none"
	RadarCueParry  RadarCueKind = "parry"
	RadarCueDodge  RadarCueKind = "dodge"
	RadarCueTarget RadarCueKind = "target"
)

type RadarReading struct {
	Cue        RadarCueKind
	HasEnemy   bool
	InMelee    bool
	BearingDeg float64
	DistancePx float64
}

// RadarSensor detects enemy and telegraph bearings on the minimap HSV annulus.
type RadarSensor struct {
	layout Layout
}

func NewRadarSensor(layout Layout) *RadarSensor {
	return &RadarSensor{layout: layout}
}

func (rs *RadarSensor) Read(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) RadarReading {
	if img == nil {
		return RadarReading{Cue: RadarCueNone}
	}
	b := img.Bounds()
	center := contract.Point{X: rs.layout.Minimap.Center[0], Y: rs.layout.Minimap.Center[1]}
	if vp != nil {
		center = vp.MapPoint(center, b.Dx(), b.Dy(), rs.layout.Minimap.Anchor)
	}
	rad := int(math.Ceil(rs.layout.Minimap.Radar.RimOuterRadiusPx)) + 2
	side := 2*rad + 1
	parryMask := make([]uint8, side*side)
	dodgeMask := make([]uint8, side*side)
	enemyMask := make([]uint8, side*side)
	spec := rs.layout.Minimap.Radar

	for y := range side {
		sy := center.Y - rad + y
		if sy < 0 || sy >= b.Dy() {
			continue
		}
		off := sy * img.Stride
		for x := range side {
			sx := center.X - rad + x
			if sx < 0 || sx >= b.Dx() {
				continue
			}
			dx, dy := float64(x-rad), float64(y-rad)
			dist := math.Hypot(dx, dy)
			if dist < spec.InnerExcludeRadiusPx || dist > spec.RimOuterRadiusPx {
				continue
			}
			p := off + sx*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			idx := y*side + x
			// Parry/dodge threat flashes live strictly on the outer minimap rim annulus [RimInner, RimOuter];
			// scanning the minimap interior falsely triggers nonstop dodge on red enemy dots and sunlit roofs.
			if dist >= spec.RimInnerRadiusPx {
				if matchHSV(h, s, v, spec.ParryOrange, false) {
					parryMask[idx] = 1
				}
				if matchHSV(h, s, v, spec.DodgeRed, true) {
					dodgeMask[idx] = 1
				}
			}
			if matchHSV(h, s, v, spec.CalmYellow, false) || matchHSV(h, s, v, spec.RimArcGold, false) {
				enemyMask[idx] = 1
			}
		}
	}

	if comps := vision.ConnectedComponents8(parryMask, side, side, spec.ParryOrange.MinPixels); len(comps) > 0 {
		return componentToRadar(comps[0], float64(rad), spec.MeleeRadiusPx, RadarCueParry)
	}
	if comps := vision.ConnectedComponents8(dodgeMask, side, side, spec.DodgeRed.MinPixels); len(comps) > 0 {
		return componentToRadar(comps[0], float64(rad), spec.MeleeRadiusPx, RadarCueDodge)
	}
	if comps := vision.ConnectedComponents8(enemyMask, side, side, spec.CalmYellow.MinPixels); len(comps) > 0 {
		return componentToRadar(comps[0], float64(rad), spec.MeleeRadiusPx, RadarCueTarget)
	}
	return RadarReading{Cue: RadarCueNone}
}

func matchHSV(h, s, v uint8, rng HSVRange, wrapRed bool) bool {
	if int(s) < rng.SMin || int(v) < rng.VMin {
		return false
	}
	hi := int(h)
	if wrapRed {
		return hi <= rng.HLowMax || hi >= rng.HHighMin
	}
	return hi >= rng.HMin && hi <= rng.HMax
}

func componentToRadar(c vision.Component, center float64, meleeRad float64, cue RadarCueKind) RadarReading {
	dx := c.CentroidX - center
	dy := c.CentroidY - center
	dist := math.Hypot(dx, dy)
	bearing := math.Mod(math.Atan2(dx, -dy)*180.0/math.Pi+360.0, 360.0)
	return RadarReading{
		Cue:        cue,
		HasEnemy:   true,
		InMelee:    dist <= meleeRad,
		BearingDeg: bearing,
		DistancePx: dist,
	}
}

type QTEKind string

const (
	QTENone          QTEKind = "none"
	QTEParry         QTEKind = "parry"
	QTEDodge         QTEKind = "dodge"
	QTEParryPreAlert QTEKind = "parry_pre"
	QTEDodgePreAlert QTEKind = "dodge_pre"
)

// QTESensor matches center-screen parry/dodge QTE icons at 25Hz with cooldown protection.
type QTESensor struct {
	layout   Layout
	eng      *vision.Engine
	parryTpl *vision.GrayTemplate
	dodgeTpl *vision.GrayTemplate
	lastFire time.Time
}

func NewQTESensor(eng *vision.Engine, layout Layout) *QTESensor {
	qs := &QTESensor{layout: layout, eng: eng}
	if eng != nil {
		qs.parryTpl, _ = eng.LoadTemplate(layout.QTEIcons.ParryTemplate, 0)
		qs.dodgeTpl, _ = eng.LoadTemplate(layout.QTEIcons.DodgeTemplate, 0)
	}
	return qs
}

func (qs *QTESensor) Detect(img *image.RGBA) QTEKind {
	if img == nil {
		return QTENone
	}
	cooldown := time.Duration(qs.layout.QTEIcons.CooldownMs) * time.Millisecond
	inCooldown := !qs.lastFire.IsZero() && time.Since(qs.lastFire) < cooldown

	roi := contract.RectFromArray(qs.layout.QTEIcons.ROIBox)
	if qs.eng != nil && qs.eng.Session() != nil {
		b := img.Bounds()
		roi = qs.eng.Session().Viewport().MapRect(roi, b.Dx(), b.Dy(), qs.layout.QTEIcons.Anchor)
	}

	var parryScore, dodgeScore float64
	if qs.parryTpl != nil && qs.parryTpl.Valid {
		parryScore = vision.MatchTemplateNCC(img, roi, qs.parryTpl, qs.layout.QTEIcons.ParryPreAlertThreshold, nil, 1).Score
	}
	if qs.dodgeTpl != nil && qs.dodgeTpl.Valid {
		dodgeScore = vision.MatchTemplateNCC(img, roi, qs.dodgeTpl, qs.layout.QTEIcons.DodgePreAlertThreshold, nil, 1).Score
	}

	if !inCooldown {
		if parryScore >= qs.layout.QTEIcons.ParryThreshold && parryScore >= dodgeScore {
			qs.lastFire = time.Now()
			return QTEParry
		}
		if dodgeScore >= qs.layout.QTEIcons.DodgeThreshold {
			qs.lastFire = time.Now()
			return QTEDodge
		}
	}
	if parryScore >= qs.layout.QTEIcons.ParryPreAlertThreshold {
		return QTEParryPreAlert
	}
	if dodgeScore >= qs.layout.QTEIcons.DodgePreAlertThreshold {
		return QTEDodgePreAlert
	}
	return QTENone
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
