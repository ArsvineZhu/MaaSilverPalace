package c3

import (
	"image"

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
	return 0.30
}

func (s *CombatHUDSensor) mapROI(img *image.RGBA, vp viewportMapper, raw [4]int, anchor contract.AnchorMode) (int, int, int, int) {
	b := img.Bounds()
	roi := contract.RectFromArray(raw)
	if vp != nil {
		roi = vp.MapRect(roi, b.Dx(), b.Dy(), anchor)
	}
	return max(roi.X, 0), max(roi.Y, 0), min(roi.Right(), b.Dx()), min(roi.Bottom(), b.Dy())
}

// ReadHPPercent scans the bottom-center active HP bar ignoring center digits x=[615..665].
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
	var filledCols, validCols int
	rows := y1 - y0
	for x := x0; x < x1; x++ {
		if x >= igMin && x <= igMax {
			continue
		}
		var colFilled, colEmpty int
		for y := y0; y < y1; y++ {
			p := y*img.Stride + x*4
			_, sat, val := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			if int(sat) <= s.spec.HPFilledSMax && int(val) >= s.spec.HPFilledVMin {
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

func (s *CombatHUDSensor) InCombatHUD(img *image.RGBA, vp viewportMapper) bool {
	_, ok := s.ReadHPPercent(img, vp)
	return ok || s.UltReady(img, vp)
}

func (s *CombatHUDSensor) ActiveSlot(img *image.RGBA, vp viewportMapper) int {
	if img == nil {
		return 1
	}
	b := img.Bounds()
	bestSlot, bestLuma := 1, -1.0
	for i, c := range s.spec.RadialSlots {
		pt := contract.Point{X: c[0], Y: c[1]}
		if vp != nil {
			pt = vp.MapPoint(pt, b.Dx(), b.Dy(), contract.AnchorLeft)
		}
		if luma := vision.MeanLuma(img, contract.Rect{X: pt.X - 10, Y: pt.Y - 10, W: 20, H: 20}); luma > bestLuma {
			bestLuma, bestSlot = luma, i+1
		}
	}
	return bestSlot
}
