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

// HUDState 表示零 OCR、语系无关的 3D/2D 界面状态分类。
type HUDState string

const (
	HUDUnknown     HUDState = "unknown"      // 2D 菜单、弹窗、过场动画或黑屏加载
	HUDOverworld   HUDState = "overworld"    // 大世界漫游（彩色地形小地图 + 四人轮盘 + 无血条）
	HUDInstanceNav HUDState = "instance_nav" // 旅馆/副本非战走廊（有血条与轮盘，但无战斗雷达与战斗技能）
	HUDCombat      HUDState = "combat"       // 真实战斗态（血条 + 轮盘/早期技能 + 暗底战斗雷达或战斗技能图标）
)

// HUDSnapshot 汇总单帧零 OCR 战斗/漫游界面采样结果（<0.3ms）。
type HUDSnapshot struct {
	State           HUDState
	HasHP           bool
	HPPercent       float64
	HasRadialWheel  bool
	RadialPortraits int
	BezelEdgePct    int
	HasCombatRadar  bool
	HasWorldMinimap bool
	MinimapMeanV    float64
	MinimapDarkPct  int
	HasSkillBadge   bool
}

// CombatHUDSensor 负责零 OCR 战斗遥测：底部血条、绝技光环、技能就绪、左下轮盘与左上小地图模式判定。
type CombatHUDSensor struct {
	spec          CombatHUDSpec
	minimapCenter [2]int
	minimapAnchor contract.AnchorMode
	bezelRadius   float64
}

// NewCombatHUDSensor 基于 C3 布局创建零 OCR 战斗 HUD 传感器。
func NewCombatHUDSensor(lay Layout) *CombatHUDSensor {
	center := lay.Minimap.CenterFor(false)
	anchor := lay.Minimap.Anchor
	if anchor == "" {
		anchor = contract.AnchorLeft
	}
	bezelR := lay.Minimap.BezelRadiusPx
	if bezelR <= 0 {
		bezelR = 55.7
	}
	return &CombatHUDSensor{
		spec:          lay.CombatHUD,
		minimapCenter: center,
		minimapAnchor: anchor,
		bezelRadius:   bezelR,
	}
}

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

// ReadHPPercent 扫描底部居中血条 [524,668,232,6]（跳过中央数字区），兼容受击暖边与金色护盾层。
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
	var filledCols, validCols, brightPx, totalPx int
	rows := y1 - y0
	for x := x0; x < x1; x++ {
		if x >= igMin && x <= igMax {
			continue
		}
		var colFilled, colEmpty int
		for y := y0; y < y1; y++ {
			p := y*img.Stride + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			totalPx++
			if int(r) >= 245 && int(g) >= 245 && int(bl) >= 245 {
				brightPx++
			}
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
	// 全屏过曝白闪帧返回 Unknown，同时保留暗底 HUD 下 100% 满血白条识别。
	if totalPx > 0 && brightPx*100 > totalPx*95 {
		var marginWhite, marginTotal int
		pad := max(rows, 4)
		for _, my := range []int{y0 - pad, y0 - 2, y1 + 1, y1 + pad - 1} {
			if my < 0 || my >= b.Dy() {
				continue
			}
			for x := x0; x < x1; x += 2 {
				p := my*img.Stride + x*4
				marginTotal++
				if int(img.Pix[p]) >= 245 && int(img.Pix[p+1]) >= 245 && int(img.Pix[p+2]) >= 245 {
					marginWhite++
				}
			}
		}
		if marginTotal > 0 && marginWhite*100 > marginTotal*90 {
			return 0, false
		}
	}
	if validCols < 20 || filledCols == 0 {
		return 0, false
	}
	if !hasHPBarDarkFrame(img, x0, y0, x1, y1, igMin, igMax) {
		return 0, false
	}
	return float64(filledCols) / float64(validCols), true
}

// HPBarRedTinted 判断底部血条是否被大招红屏整体染色。正常白条/金盾不会整条发红。
func (s *CombatHUDSensor) HPBarRedTinted(img *image.RGBA, vp viewportMapper) bool {
	if img == nil {
		return false
	}
	x0, y0, x1, y1 := s.mapROI(img, vp, s.spec.HPBarROI, contract.AnchorCenter)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	var red, total int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			total++
			if r >= 120 && int(r) > int(g)+35 && int(r) > int(bl)+35 {
				red++
			}
		}
	}
	return total > 0 && red*100 >= total*45
}

// hasHPBarDarkFrame rejects bright solid 2D menu panels crossing y=668..674 (ESC menu, shop, pass, city trends):
// real HP bars always sit inside a thin dark frame 2-3px above/below [y0..y1) (real combat >=12%, bright menus 0%).
func hasHPBarDarkFrame(img *image.RGBA, x0, y0, x1, y1, igMin, igMax int) bool {
	h := img.Bounds().Dy()
	var borderDark, borderTotal int
	for _, by := range []int{y0 - 3, y0 - 2, y1 + 1, y1 + 2} {
		if by < 0 || by >= h {
			continue
		}
		off := by * img.Stride
		for x := x0 + 4; x < x1-4; x += 2 {
			if x >= igMin && x <= igMax {
				continue
			}
			p := off + x*4
			luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
			borderTotal++
			if luma <= 90 {
				borderDark++
			}
		}
	}
	return borderTotal == 0 || borderDark*100 >= borderTotal*6
}

// UltReady 检测右下角绝技图标是否呈现充能完成光环。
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

// SkillReady 检测右下角战技 E 图标亮度是否处于可用状态。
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

// ObserveHUD 综合血条、左下轮盘、左上小地图边框底态与可选战斗技能图标，给出互斥 HUD 状态。
func (s *CombatHUDSensor) ObserveHUD(img *image.RGBA, vp viewportMapper, hasSkillBadge bool) HUDSnapshot {
	if img == nil {
		return HUDSnapshot{State: HUDUnknown}
	}
	hp, hasHP := s.ReadHPPercent(img, vp)
	centerDark := s.hasRadialCenterDark(img, vp)
	portraits, slot0Solo := s.inspectRadialSlots(img, vp)
	hasWheel := centerDark && (portraits >= 2 || slot0Solo)
	meanV, darkPct := s.SampleMinimapBackground(img, vp)
	bezelEdgePct := s.minimapBezelEdgePct(img, vp)
	hasWorldMap := isOverworldMinimapStats(meanV, darkPct) && bezelEdgePct >= 55
	hasCombatRadar := isCombatRadarStats(meanV, darkPct)

	state := HUDUnknown
	switch {
	case hasHP && hasWheel && (hasCombatRadar || hasSkillBadge):
		state = HUDCombat
	case hasHP && hasSkillBadge && !hasWorldMap:
		state = HUDCombat
	case !hasHP && hasWheel && hasWorldMap:
		state = HUDOverworld
	case hasHP && hasWheel:
		state = HUDInstanceNav
	}
	return HUDSnapshot{
		State:           state,
		HasHP:           hasHP,
		HPPercent:       hp,
		HasRadialWheel:  hasWheel,
		RadialPortraits: portraits,
		BezelEdgePct:    bezelEdgePct,
		HasCombatRadar:  hasCombatRadar,
		HasWorldMinimap: hasWorldMap,
		MinimapMeanV:    meanV,
		MinimapDarkPct:  darkPct,
		HasSkillBadge:   hasSkillBadge,
	}
}

// InCombatHUD 判断当前帧是否同时具备左下轮盘与底部血条。
func (s *CombatHUDSensor) InCombatHUD(img *image.RGBA, vp viewportMapper) bool {
	if !s.HasRadialWheel(img, vp) {
		return false
	}
	_, ok := s.ReadHPPercent(img, vp)
	return ok
}
