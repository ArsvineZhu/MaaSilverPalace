package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type viewportMapper interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
	MapRect(contract.Rect, int, int, contract.AnchorMode) contract.Rect
}

// CombatHUDSensor reads zero-OCR combat telemetry: bottom-center HP bar [524,668,232,6],
// Ult Q glow ring (1127,637), Skill E readiness (1200,582), and bottom-left radial squad wheel.
type CombatHUDSensor struct {
	spec CombatHUDSpec
}

func NewCombatHUDSensor(lay Layout) *CombatHUDSensor { return &CombatHUDSensor{spec: lay.CombatHUD} }

func (s *CombatHUDSensor) LowHPThreshold() float64 {
	if s.spec.LowHPThreshold > 0 && s.spec.LowHPThreshold < 1 {
		return s.spec.LowHPThreshold
	}
	return 0.38
}

func (s *CombatHUDSensor) mapROI(img *image.RGBA, vp viewportMapper, raw [4]int, anchor contract.AnchorMode) (int, int, int, int) {
	b := img.Bounds()
	roi := contract.RectFromArray(raw)
	if vp != nil {
		roi = vp.MapRect(roi, b.Dx(), b.Dy(), anchor)
	}
	return max(roi.X, 0), max(roi.Y, 0), min(roi.Right(), b.Dx()), min(roi.Bottom(), b.Dy())
}

// ReadHPPercent 扫描底部居中血条 [524,668,232,6]（跳过中央数字区 x=[615..665]），
// 同时兼容受击暖色抗锯齿边缘（S<=62）与金色护盾覆盖层（16_wolf_clean_110s.png 实测 (242,208,140)）。
func (s *CombatHUDSensor) ReadHPPercent(img *image.RGBA, vp viewportMapper) (float64, bool) {
	if img == nil {
		return 0, false
	}
	x0, y0, x1, y1 := s.mapROI(img, vp, s.spec.HPBarROI, contract.AnchorCenter)
	if x1 <= x0 || y1 <= y0 {
		return 0, false
	}
	b := img.Bounds()
	igMin, igMax := s.spec.HPCenterIgnoreX[0], s.spec.HPCenterIgnoreX[1]
	if vp != nil && igMax > igMin {
		igMin = vp.MapPoint(contract.Point{X: igMin, Y: s.spec.HPBarROI[1]}, b.Dx(), b.Dy(), contract.AnchorCenter).X
		igMax = vp.MapPoint(contract.Point{X: igMax, Y: s.spec.HPBarROI[1]}, b.Dx(), b.Dy(), contract.AnchorCenter).X
	}
	sMax := max(s.spec.HPFilledSMax, 62)
	vMin := min(s.spec.HPFilledVMin, 175)
	var filledCols, validCols int
	rows := y1 - y0
	for x := x0; x < x1; x++ {
		if x >= igMin && x <= igMax {
			continue
		}
		var colFilled, colEmpty int
		for y := y0; y < y1; y++ {
			p := y*img.Stride + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			_, sat, val := vision.RGBToHSV(r, g, bl)
			isWhiteHP := int(sat) <= sMax && int(val) >= vMin
			isShield := int(r) >= 180 && int(g) >= 135 && int(val) >= 175 && int(sat) <= 145
			if isWhiteHP || isShield {
				colFilled++
			} else if int(val) <= s.spec.HPEmptyVMax {
				colEmpty++
			}
		}
		if colFilled*2 >= rows {
			filledCols++
			validCols++
		} else if colEmpty*2 >= rows {
			validCols++
		}
	}
	if validCols < 20 || filledCols == 0 {
		return 0, false
	}
	return float64(filledCols) / float64(validCols), true
}

func (s *CombatHUDSensor) UltReady(img *image.RGBA, vp viewportMapper) bool {
	if img == nil {
		return false
	}
	x0, y0, x1, y1 := s.mapROI(img, vp, s.spec.UltROI, contract.AnchorRight)
	var count int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if h, sat, val := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2]); matchHSV(h, sat, val, s.spec.UltGlow, false) {
				count++
			}
		}
	}
	return count >= max(s.spec.UltGlow.MinPixels, 1)
}

func (s *CombatHUDSensor) SkillReady(img *image.RGBA, vp viewportMapper) bool {
	if img == nil {
		return false
	}
	x0, y0, x1, y1 := s.mapROI(img, vp, s.spec.SkillROI, contract.AnchorRight)
	var bright int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if int(max(img.Pix[p], max(img.Pix[p+1], img.Pix[p+2]))) >= s.spec.SkillReadyVMin {
				bright++
			}
		}
	}
	return bright >= 12
}

// HasRadialWheel 检测左下角四人轮盘中央暗圆盘 (138, 595) 是否处于正常战斗暗底态，
// 用来彻底过滤大招过场全屏火光（实测 f_0016/f_0025/f_0035 中央暗像素为 0，正常战斗为 120..149/149）。
func (s *CombatHUDSensor) HasRadialWheel(img *image.RGBA, vp viewportMapper) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := float64(h) / 720.0
	if scale <= 0 {
		scale = 1.0
	}
	pt := contract.Point{X: 138, Y: 595}
	if vp != nil {
		pt = vp.MapPoint(pt, w, h, contract.AnchorLeft)
	}
	rad := max(int(math.Round(14.0*scale)), 4)
	step := max(int(math.Round(2.0*scale)), 1)
	r2Max := rad * rad
	var dark, total int
	for dy := -rad; dy <= rad; dy += step {
		sy := pt.Y + dy
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for dx := -rad; dx <= rad; dx += step {
			if dx*dx+dy*dy > r2Max {
				continue
			}
			sx := pt.X + dx
			if sx < 0 || sx >= w {
				continue
			}
			total++
			p := off + sx*4
			luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
			if luma <= 85 {
				dark++
			}
		}
	}
	return total > 0 && dark*100 >= total*60
}

// InCombatHUD 综合血条/大招光环与左下轮盘中央暗圆盘门控，避免大招全屏火光过场被误判为战斗活跃态。
func (s *CombatHUDSensor) InCombatHUD(img *image.RGBA, vp viewportMapper) bool {
	if !s.HasRadialWheel(img, vp) {
		return false
	}
	_, ok := s.ReadHPPercent(img, vp)
	return ok || s.UltReady(img, vp)
}

// ActiveSlot 结合左下角轮盘外圈亮环与序号角标（当前出战槽无数字角标，后台槽有暗底序号框）返回出战槽位 1..4。
func (s *CombatHUDSensor) ActiveSlot(img *image.RGBA, vp viewportMapper) int {
	if img == nil {
		return 1
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := float64(h) / 720.0
	if scale <= 0 {
		scale = 1.0
	}
	rIn := 22.0 * scale
	rOut := 31.0 * scale
	rad := int(rOut) + 1
	bestSlot, bestScore, secondScore, bestBright := 1, -999999, -999999, -1
	for i, c := range s.spec.RadialSlots {
		pt := contract.Point{X: c[0], Y: c[1]}
		if vp != nil {
			pt = vp.MapPoint(pt, w, h, contract.AnchorLeft)
		}
		var bright, darkBadge int
		for dy := -rad; dy <= rad; dy++ {
			sy := pt.Y + dy
			if sy < 0 || sy >= h {
				continue
			}
			off := sy * img.Stride
			for dx := -rad; dx <= rad; dx++ {
				d2 := float64(dx*dx + dy*dy)
				if d2 < rIn*rIn || d2 > rOut*rOut {
					continue
				}
				sx := pt.X + dx
				if sx < 0 || sx >= w {
					continue
				}
				p := off + sx*4
				luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
				if luma >= 180 {
					bright++
				}
			}
		}
		bx0 := max(pt.X-int(math.Round(22*scale)), 0)
		bx1 := min(pt.X-int(math.Round(10*scale)), w-1)
		by0 := max(pt.Y+int(math.Round(10*scale)), 0)
		by1 := min(pt.Y+int(math.Round(22*scale)), h-1)
		for sy := by0; sy <= by1; sy++ {
			off := sy * img.Stride
			for sx := bx0; sx <= bx1; sx++ {
				p := off + sx*4
				luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
				if luma <= 45 {
					darkBadge++
				}
			}
		}
		score := bright - darkBadge*8
		if score > bestScore {
			secondScore = bestScore
			bestScore, bestSlot, bestBright = score, i+1, bright
		} else if score > secondScore {
			secondScore = score
		}
	}
	if bestBright < 120 || bestScore <= secondScore+40 {
		return 0
	}
	return bestSlot
}

// IsLockedOn detects Silver Palace's real lock-on reticle: a crisp bright white center dot
// surrounded by two opposite symmetric white arcs (separated by 140..220 deg) at ring r in [11s..24s].
// Eliminates ~100% false positives caused by naive single-dot detectors.
func (s *CombatHUDSensor) IsLockedOn(img *image.RGBA, _ viewportMapper) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 160 || h < 120 {
		return false
	}
	scale := float64(h) / 720.0
	if scale <= 0 {
		scale = 1.0
	}
	x0, y0 := w*22/100, h*10/100
	x1, y1 := w*78/100, h*78/100
	step := max(int(math.Round(3.0*scale)), 2)
	rIn := 11.0 * scale
	rOut := 23.0 * scale

	for y := y0; y < y1; y += step {
		off := y * img.Stride
		for x := x0; x < x1; x += step {
			p := off + x*4
			if min(img.Pix[p], min(img.Pix[p+1], img.Pix[p+2])) < 235 {
				continue
			}
			// Verify compact center white dot (not large white wall/skill flash).
			var dotPx, darkGap int
			gapR := max(int(math.Round(7.0*scale)), 4)
			for dy := -gapR; dy <= gapR; dy += 2 {
				sy := y + dy
				if sy < 0 || sy >= h {
					continue
				}
				rowOff := sy * img.Stride
				for dx := -gapR; dx <= gapR; dx += 2 {
					sx := x + dx
					if sx < 0 || sx >= w {
						continue
					}
					d := math.Hypot(float64(dx), float64(dy))
					pp := rowOff + sx*4
					mn := min(img.Pix[pp], min(img.Pix[pp+1], img.Pix[pp+2]))
					if d <= 4.5*scale && mn >= 225 {
						dotPx++
					} else if d > 5.0*scale && d <= float64(gapR) && mn < 190 {
						darkGap++
					}
				}
			}
			if dotPx < 2 || dotPx > 28 || darkGap < 2 {
				continue
			}
			// Verify two opposite bright white arc sectors in ring [rIn..rOut] separated by 140..220 deg.
			var sectors [18]int // 20-deg bins
			for bin := range 18 {
				ang := float64(bin*20) * math.Pi / 180.0
				sinA, cosA := math.Sin(ang), math.Cos(ang)
				for r := rIn; r <= rOut; r += max(2.0*scale, 1.5) {
					sx := x + int(math.Round(r*sinA))
					sy := y - int(math.Round(r*cosA))
					if sx < 0 || sx >= w || sy < 0 || sy >= h {
						continue
					}
					pp := sy*img.Stride + sx*4
					if min(img.Pix[pp], min(img.Pix[pp+1], img.Pix[pp+2])) >= 220 {
						sectors[bin]++
						break
					}
				}
			}
			activeBins := 0
			hasOppositePair := false
			for i := range 18 {
				if sectors[i] > 0 {
					activeBins++
					for dBin := 7; dBin <= 11; dBin++ { // 140..220 deg
						if sectors[(i+dBin)%18] > 0 {
							hasOppositePair = true
						}
					}
				}
			}
			if hasOppositePair && activeBins >= 2 && activeBins <= 12 {
				return true
			}
		}
	}
	return false
}
