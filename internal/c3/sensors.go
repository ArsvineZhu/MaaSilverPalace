package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// CompassSensor estimates camera yaw [0, 360) via unified 4-mode minimap decoding
// (CAMERA_LOCKED 4-cardinal bezel, NORTH_LOCKED/ARENA Gia 90-deg orthogonal frustum + template fallback).
type CompassSensor struct {
	layout    Layout
	side      int
	templates [360][]float32
	decoder   *minimapDecoder
}

func NewCompassSensor(layout Layout) *CompassSensor {
	rad := max(layout.Minimap.CropRadius, 24)
	side := 2*rad + 1
	cs := &CompassSensor{layout: layout, side: side, decoder: newMinimapDecoder(layout)}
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

func (cs *CompassSensor) Decode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) MinimapReading {
	if cs.decoder == nil {
		return MinimapReading{Mode: MinimapAbsent}
	}
	return cs.decoder.Decode(img, vp, false)
}

func (cs *CompassSensor) ResetBackground() {
	if cs.decoder != nil {
		cs.decoder.ResetBackground()
	}
}

func (cs *CompassSensor) ReadYaw(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) (float64, float64, bool) {
	if cs.decoder != nil {
		if mr := cs.decoder.Decode(img, vp, false); mr.HasCameraYaw {
			return mr.CameraYawDeg, mr.Confidence, true
		}
	}
	return cs.ReadYawMode(img, vp, false)
}

// ReadYawMode reads camera yaw using the unified calibrated minimap center (127,95 @ 720p),
// preferring 4-mode bezel/orthogonal frustum decoding and falling back to cone correlation.
func (cs *CompassSensor) ReadYawMode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) (float64, float64, bool) {
	if img == nil {
		return 0, 0, false
	}
	if cs.decoder != nil {
		if mr := cs.decoder.Decode(img, vp, arena); mr.HasCameraYaw && mr.Mode != MinimapAbsent {
			return mr.CameraYawDeg, mr.Confidence, true
		}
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
	RadarCueParryAlert  RadarCueKind = "parry_alert"
	RadarCueTarget      RadarCueKind = "target"
)

type RadarReading struct {
	Cue             RadarCueKind
	HasEnemy        bool
	HasDistantEnemy bool
	Attacking       bool
	ParryAlert      bool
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
	rimRedMask, rimOrangeMask := make([]uint8, side*side), make([]uint8, side*side)
	innerRedMask, innerYellowMask, rimYellowMask := make([]uint8, side*side), make([]uint8, side*side), make([]uint8, side*side)

	chromaticMinDist := min(spec.InnerExcludeRadiusPx, 4.5)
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
			if dist < chromaticMinDist || dist > spec.RimOuterRadiusPx {
				continue
			}
			p := off + sx*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			idx := y*side + x
			isRed := matchHSV(h, s, v, spec.DodgeRed, true)
			isOrange := !isRed && spec.ParryOrange.MinPixels > 0 && matchHSV(h, s, v, spec.ParryOrange, false)
			isYellow := !isRed && !isOrange && (matchHSV(h, s, v, spec.CalmYellow, false) || matchHSV(h, s, v, spec.RimArcGold, false))
			switch {
			case dist >= spec.RimInnerRadiusPx && isRed:
				rimRedMask[idx] = 1
			case dist >= spec.RimInnerRadiusPx && isOrange:
				rimOrangeMask[idx] = 1
			case dist >= spec.RimInnerRadiusPx && isYellow:
				rimYellowMask[idx] = 1
			case isRed:
				innerRedMask[idx] = 1
			case isOrange || isYellow:
				innerYellowMask[idx] = 1
			}
		}
	}

	if c := vision.ConnectedComponents8(rimRedMask, side, side, spec.DodgeRed.MinPixels); len(c) > 0 {
		rd := componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueAttackAlert)
		rd.Attacking, rd.InMelee = true, false
		return rd
	}
	if spec.ParryOrange.MinPixels > 0 {
		if c := vision.ConnectedComponents8(rimOrangeMask, side, side, spec.ParryOrange.MinPixels); len(c) > 0 {
			rd := componentToRadar(c[0], float64(rad), spec.MeleeRadiusPx, RadarCueParryAlert)
			rd.Attacking, rd.ParryAlert, rd.InMelee = true, true, false
			return rd
		}
	}
	if c := vision.ConnectedComponents8(innerRedMask, side, side, max(spec.DodgeRed.MinPixels, 24)); len(c) > 0 {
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

// QTESensor 在 25-60Hz 频率下匹配屏幕中央纯键鼠化解/闪避/处决 QTE 图标，
// 结合局部对比度门控（>=0.35）、2 帧去抖与冷却保护。
type QTESensor struct {
	layout      Layout
	eng         *vision.Engine
	parryTpl    *vision.GrayTemplate
	dodgeTpl    *vision.GrayTemplate
	executeTpl  *vision.GrayTemplate
	lastFire    time.Time
	pendingCue  QTEKind
	pendingHits int
	pendingAt   time.Time
}

func NewQTESensor(eng *vision.Engine, layout Layout) *QTESensor {
	qs := &QTESensor{layout: layout, eng: eng}
	if eng != nil {
		qs.parryTpl, _ = eng.LoadTemplate(layout.QTEIcons.ParryTemplate, 0)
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
	// 实机测得中央 [RMB] 化解/[Shift] 闪避固定落在 (632,458) 附近，优先对核心窗做 stride=1 精确匹配（约 3 倍提速）。
	tightROI := contract.Rect{X: 590, Y: 415, W: 110, H: 100}
	if qs.eng != nil && qs.eng.Session() != nil {
		b := img.Bounds()
		roi = qs.eng.Session().Viewport().MapRect(roi, b.Dx(), b.Dy(), qs.layout.QTEIcons.Anchor)
		tightROI = qs.eng.Session().Viewport().MapRect(tightROI, b.Dx(), b.Dy(), qs.layout.QTEIcons.Anchor)
	}

	match := func(tpl *vision.GrayTemplate, th float64) float64 {
		if tpl == nil || !tpl.Valid {
			return 0
		}
		if res := vision.MatchTemplateNCC(img, tightROI, tpl, th, nil, 1); res.Score >= th {
			return res.Score
		}
		// 外圈大框先用 stride=2 粗扫（<4ms），命中候选后再对 ±2px 邻域做 stride=1 精配，兼顾速度与像素精度。
		coarseTh := max(th-0.18, 0.35)
		coarse := vision.MatchTemplateNCC(img, roi, tpl, coarseTh, nil, 2)
		if coarse.Score < coarseTh || coarse.Box.W <= 0 || coarse.Box.H <= 0 {
			return coarse.Score
		}
		refineROI := contract.Rect{
			X: max(roi.X, coarse.Box.X-2),
			Y: max(roi.Y, coarse.Box.Y-2),
			W: coarse.Box.W + 4,
			H: coarse.Box.H + 4,
		}
		return max(coarse.Score, vision.MatchTemplateNCC(img, refineROI, tpl, th, nil, 1).Score)
	}
	q := qs.layout.QTEIcons
	minContrast := q.MinContrastRatio
	if minContrast <= 0 {
		minContrast = 0.35
	}
	contrast := roiContrastRatio(img, roi)
	if contrast < minContrast {
		qs.pendingCue, qs.pendingHits = QTENone, 0
		return QTENone
	}
	parryScore := match(qs.parryTpl, q.ParryPreAlertThreshold)
	dodgeScore, execScore := match(qs.dodgeTpl, q.DodgePreAlertThreshold), match(qs.executeTpl, q.ExecuteThreshold)

	if !inCooldown {
		// 高置信度单帧直接触发化解/闪避（实机正样本 parry=0.90..0.95 vs 负样本 <=0.634，零 2 帧去抖延迟）。
		if parryScore >= 0.78 && parryScore >= dodgeScore && contrast >= 0.35 {
			qs.pendingCue, qs.pendingHits = QTENone, 0
			qs.lastFire = time.Now()
			return QTEParry
		}
		if dodgeScore >= 0.74 && dodgeScore > parryScore && contrast >= 0.35 {
			qs.pendingCue, qs.pendingHits = QTENone, 0
			qs.lastFire = time.Now()
			return QTEDodge
		}
		rawCue := QTENone
		switch {
		case parryScore >= q.ParryThreshold && parryScore >= dodgeScore:
			rawCue = QTEParry
		case dodgeScore >= q.DodgeThreshold:
			rawCue = QTEDodge
		case execScore >= q.ExecuteThreshold && q.ExecuteThreshold > 0:
			rawCue = QTEExecute
		}
		if rawCue != QTENone {
			if qs.confirmCue(rawCue) {
				qs.lastFire = time.Now()
				return rawCue
			}
			// While awaiting frame-2 confirmation, emit pre-alert so combat loop stays responsive.
			if rawCue == QTEParry {
				return QTEParryPreAlert
			}
			if rawCue == QTEDodge {
				return QTEDodgePreAlert
			}
			return QTENone
		}
		// 仅当低于预警阈值时才清空去抖缓冲，避免单帧光效抖动把 pendingHits 归零导致漏判。
		if parryScore < q.ParryPreAlertThreshold && dodgeScore < q.DodgePreAlertThreshold {
			qs.pendingCue, qs.pendingHits = QTENone, 0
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

func (qs *QTESensor) confirmCue(cue QTEKind) bool {
	need := qs.layout.QTEIcons.ConfirmFrames
	if need <= 1 {
		qs.pendingCue, qs.pendingHits = QTENone, 0
		return true
	}
	winMs := qs.layout.QTEIcons.ConfirmWindowMs
	if winMs <= 0 {
		winMs = 180
	}
	now := time.Now()
	if qs.pendingCue == cue && now.Sub(qs.pendingAt) <= time.Duration(winMs)*time.Millisecond {
		qs.pendingHits++
	} else {
		qs.pendingCue, qs.pendingHits = cue, 1
	}
	qs.pendingAt = now
	if qs.pendingHits >= need {
		qs.pendingCue, qs.pendingHits = QTENone, 0
		return true
	}
	return false
}

func roiContrastRatio(img *image.RGBA, roi contract.Rect) float64 {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.Right(), b.Dx()), min(roi.Bottom(), b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	minL, maxL := 255.0, 0.0
	for y := y0; y < y1; y += 2 {
		off := y * img.Stride
		for x := x0; x < x1; x += 2 {
			p := off + x*4
			l := 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
			if l < minL {
				minL = l
			}
			if l > maxL {
				maxL = l
			}
		}
	}
	if maxL < 35.0 {
		return 0
	}
	return (maxL - minL) / 255.0
}

func clampFloat(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
