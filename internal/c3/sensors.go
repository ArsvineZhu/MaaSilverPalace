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
	yawOW, scOW, okOW := cs.ReadYawMode(img, vp, false)
	yawAR, scAR, okAR := cs.ReadYawMode(img, vp, true)
	if okAR && (!okOW || scAR > scOW) {
		return yawAR, scAR, true
	}
	return yawOW, scOW, okOW
}

// ReadYawMode reads camera yaw using the live-calibrated Overworld (134,103) or Arena (127,95) minimap center.
func (cs *CompassSensor) ReadYawMode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) (float64, float64, bool) {
	if img == nil {
		return 0, 0, false
	}
	b := img.Bounds()
	cArr := cs.layout.Minimap.CenterFor(arena)
	centerRef := contract.Point{X: cArr[0], Y: cArr[1]}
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
	bestDeg, bestScore := 0, -1.0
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
			bestScore, bestDeg = sc, deg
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
	RadarCueNone        RadarCueKind = "none"
	RadarCueAttackAlert RadarCueKind = "attack_alert"
	RadarCueTarget      RadarCueKind = "target"
)

type RadarReading struct {
	Cue             RadarCueKind
	HasEnemy        bool
	HasDistantEnemy bool
	Attacking       bool
	InMelee         bool
	BearingDeg      float64
	DistancePx      float64
}

// RadarSensor enforces unified minimap semantics across interior + outer rim:
// RED = attacking / incoming attack (outer-rim red arc -> AttackAlert; interior red dot -> priority attacking target),
// YELLOW/GOLD = enemy position / off-minimap distant enemy bearing ONLY (never triggers parry/dodge).
type RadarSensor struct {
	layout Layout
}

func NewRadarSensor(layout Layout) *RadarSensor {
	return &RadarSensor{layout: layout}
}

func (rs *RadarSensor) Read(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) RadarReading {
	return rs.ReadMode(img, vp, true)
}

func (rs *RadarSensor) ReadMode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) RadarReading {
	if img == nil {
		return RadarReading{Cue: RadarCueNone}
	}
	b := img.Bounds()
	cArr := rs.layout.Minimap.CenterFor(arena)
	center := contract.Point{X: cArr[0], Y: cArr[1]}
	if vp != nil {
		center = vp.MapPoint(center, b.Dx(), b.Dy(), rs.layout.Minimap.Anchor)
	}
	rad := int(math.Ceil(rs.layout.Minimap.Radar.RimOuterRadiusPx)) + 2
	side, spec := 2*rad+1, rs.layout.Minimap.Radar
	rimRedMask, innerRedMask := make([]uint8, side*side), make([]uint8, side*side)
	innerYellowMask, rimYellowMask := make([]uint8, side*side), make([]uint8, side*side)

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
			dist := math.Hypot(float64(x-rad), float64(y-rad))
			if dist < spec.InnerExcludeRadiusPx || dist > spec.RimOuterRadiusPx {
				continue
			}
			p := off + sx*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			idx := y*side + x
			isRed := matchHSV(h, s, v, spec.DodgeRed, true)
			isYellow := !isRed && (matchHSV(h, s, v, spec.CalmYellow, false) || matchHSV(h, s, v, spec.RimArcGold, false))
			switch {
			case dist >= spec.RimInnerRadiusPx && isRed:
				rimRedMask[idx] = 1
			case dist >= spec.RimInnerRadiusPx && isYellow:
				rimYellowMask[idx] = 1
			case isRed:
				innerRedMask[idx] = 1
			case isYellow:
				innerYellowMask[idx] = 1
			}
		}
	}

	if c := vision.ConnectedComponents8(rimRedMask, side, side, spec.DodgeRed.MinPixels); len(c) > 0 {
		rd := componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueAttackAlert)
		rd.Attacking, rd.InMelee = true, false
		return rd
	}
	if c := vision.ConnectedComponents8(innerRedMask, side, side, spec.CalmYellow.MinPixels); len(c) > 0 {
		rd := componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueTarget)
		rd.Attacking = true
		return rd
	}
	if c := vision.ConnectedComponents8(innerYellowMask, side, side, spec.CalmYellow.MinPixels); len(c) > 0 {
		return componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueTarget)
	}
	if c := vision.ConnectedComponents8(rimYellowMask, side, side, spec.RimArcGold.MinPixels); len(c) > 0 {
		rd := componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueTarget)
		rd.HasDistantEnemy, rd.InMelee = true, false
		return rd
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
	dx, dy := c.CentroidX-center, c.CentroidY-center
	dist := math.Hypot(dx, dy)
	return RadarReading{
		Cue: cue, HasEnemy: true, InMelee: dist <= meleeRad,
		BearingDeg: math.Mod(math.Atan2(dx, -dy)*180.0/math.Pi+360.0, 360.0), DistancePx: dist,
	}
}

type QTEKind string

const (
	QTENone          QTEKind = "none"
	QTEParry         QTEKind = "parry"
	QTEDodge         QTEKind = "dodge"
	QTEExecute       QTEKind = "execute"
	QTEParryPreAlert QTEKind = "parry_pre"
	QTEDodgePreAlert QTEKind = "dodge_pre"
)

// QTESensor matches center-screen parry/dodge/execute QTE icons at 25Hz with cooldown protection.
type QTESensor struct {
	layout          Layout
	eng             *vision.Engine
	parryTpl        *vision.GrayTemplate
	parryGamepadTpl *vision.GrayTemplate
	dodgeTpl        *vision.GrayTemplate
	executeTpl      *vision.GrayTemplate
	lastFire        time.Time
}

func NewQTESensor(eng *vision.Engine, layout Layout) *QTESensor {
	qs := &QTESensor{layout: layout, eng: eng}
	if eng != nil {
		qs.parryTpl, _ = eng.LoadTemplate(layout.QTEIcons.ParryTemplate, 0)
		if layout.QTEIcons.ParryGamepadTemplate != "" {
			qs.parryGamepadTpl, _ = eng.LoadTemplate(layout.QTEIcons.ParryGamepadTemplate, 0)
		}
		qs.dodgeTpl, _ = eng.LoadTemplate(layout.QTEIcons.DodgeTemplate, 0)
		if layout.QTEIcons.ExecuteTemplate != "" {
			qs.executeTpl, _ = eng.LoadTemplate(layout.QTEIcons.ExecuteTemplate, 0)
		}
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

	match := func(tpl *vision.GrayTemplate, th float64) float64 {
		if tpl == nil || !tpl.Valid {
			return 0
		}
		return vision.MatchTemplateNCC(img, roi, tpl, th, nil, 1).Score
	}
	q := qs.layout.QTEIcons
	parryScore := max(match(qs.parryTpl, q.ParryPreAlertThreshold), match(qs.parryGamepadTpl, q.ParryPreAlertThreshold))
	dodgeScore, execScore := match(qs.dodgeTpl, q.DodgePreAlertThreshold), match(qs.executeTpl, q.ExecuteThreshold)

	if !inCooldown {
		if parryScore >= q.ParryThreshold && parryScore >= dodgeScore {
			qs.lastFire = time.Now()
			return QTEParry
		}
		if dodgeScore >= q.DodgeThreshold {
			qs.lastFire = time.Now()
			return QTEDodge
		}
		if execScore >= q.ExecuteThreshold && q.ExecuteThreshold > 0 {
			qs.lastFire = time.Now()
			return QTEExecute
		}
		if cue := qs.detectGamepadCueOCR(img, roi); cue != QTENone {
			qs.lastFire = time.Now()
			return cue
		}
	}
	if parryScore >= q.ParryPreAlertThreshold {
		return QTEParryPreAlert
	}
	if dodgeScore >= q.DodgePreAlertThreshold {
		return QTEDodgePreAlert
	}
	return QTENone
}

// detectGamepadCueOCR runs a cheap (<0.1ms) bright-glyph gate in the center QTE badge area before
// invoking targeted OCR for 闪避/化解/处决, catching Xbox (A)/(B)/[LB] and custom keybind QTE prompts.
func (qs *QTESensor) detectGamepadCueOCR(img *image.RGBA, roi contract.Rect) QTEKind {
	if qs.eng == nil || img == nil {
		return QTENone
	}
	b := img.Bounds()
	cx0 := max(roi.X+roi.W/3, 0)
	cy0 := max(roi.Y+roi.H/3, 0)
	cx1 := min(roi.X+roi.W*2/3, b.Dx())
	cy1 := min(roi.Y+roi.H*5/6, b.Dy())
	bright := 0
	for y := cy0; y < cy1; y += 2 {
		off := y * img.Stride
		for x := cx0; x < cx1; x += 2 {
			p := off + x*4
			if img.Pix[p] >= 215 && img.Pix[p+1] >= 210 && img.Pix[p+2] >= 195 {
				bright++
			}
		}
	}
	if bright < 18 || bright > 260 {
		return QTENone
	}
	txt, err := qs.eng.OCRText(img, roi, qs.layout.QTEIcons.Anchor, false)
	if err != nil || txt == "" {
		return QTENone
	}
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"处决", "execute", "finisher"}); ok {
		return QTEExecute
	}
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"闪避", "dodge", "evade"}); ok {
		return QTEDodge
	}
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"化解", "parry", "counter"}); ok {
		return QTEParry
	}
	return QTENone
}

func clampFloat(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
