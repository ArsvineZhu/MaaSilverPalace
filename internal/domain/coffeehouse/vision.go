package coffeehouse

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type TileObservation struct {
	Index    int
	Center   contract.Point
	Selected bool
	BestSlot int
	Score    float64
}

// ClassifyState determines the active lobby, in-match, or settlement state in <0.5ms using pure pixel statistics.
func ClassifyState(img *image.RGBA, lay UILayout) State {
	if img == nil {
		return StateUnknown
	}
	if isSettlementScreen(img, lay) {
		return StateSettlementReward
	}
	if IsRefillGuardFrame(img, lay) {
		return StateRefillGuard
	}
	if IsExitConfirmModal(img, lay) {
		return StateMatchEndConfirm
	}
	if IsLobbyPeak(img, lay) {
		return StateLobbyPeak
	}
	if isMatchStepPanel(img, lay) {
		step := lay.Match.StepDetector
		row0 := vision.MeanLuma(img, contract.RectFromArray(step.Row0LabelROI))
		row2 := maxRow2LabelLuma(img, contract.RectFromArray(step.Row2LabelROI))
		if row0 >= step.Row0MeanMin {
			if row2 >= step.Row2MixMeanMin {
				return StateMatchStepMix
			}
			return StateMatchStepBeans
		}
	}
	if IsHeatQTEActive(img, lay) {
		return StateMatchQTEHeat
	}
	if _, ok := DetectFoamGoldBandCenter(img, lay); ok {
		return StateMatchQTEFoam
	}
	if IsLobbyDaily(img, lay) {
		return StateLobbyDaily
	}
	return StateUnknown
}

// isMatchStepPanel 校验右侧暗灰底抽屉面板的上下与左侧边界（实测 14e/14f/14i topDark>=0.84、sideDark>=0.83；
// 14j_back_world.png 加载帧顶部天空 topDark=0.00、sideDark=0.33，避免暗屋顶+亮天误判为 Step1 选豆面板）。
func isMatchStepPanel(img *image.RGBA, lay UILayout) bool {
	step := lay.Match.StepDetector
	panelDark := vision.MeanLuma(img, contract.RectFromArray(step.PanelDarkROI))
	if step.PanelDarkMeanMax > 0 && panelDark > step.PanelDarkMeanMax {
		return false
	}
	return darkFraction(img, contract.Rect{X: 970, Y: 95, W: 250, H: 30}, 48, 1) >= 0.60 &&
		darkFraction(img, contract.Rect{X: 958, Y: 120, W: 10, H: 500}, 52, 4) >= 0.60
}

func darkFraction(img *image.RGBA, roi contract.Rect, lumaMax, stepY int) float64 {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.Right(), b.Dx()), min(roi.Bottom(), b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	stepY = max(stepY, 1)
	var dark, total int
	for y := y0; y < y1; y += stepY {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			l := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
			if l <= lumaMax {
				dark++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(dark) / float64(total)
}

// IsExitConfirmModal 基于 14g_exit_modal.png 像素特征识别「结束经营」退出确认弹窗，
// 防止其奶金色「确认」按钮 (754,428) 重叠 foam.bar_roi 导致误判为奶泡 QTE。
func IsExitConfirmModal(img *image.RGBA, _ UILayout) bool {
	if img == nil {
		return false
	}
	if countGoldClaimPixels(img, contract.Rect{X: 655, Y: 412, W: 195, H: 30}, 115) < 1800 {
		return false
	}
	if vision.MeanLuma(img, contract.Rect{X: 425, Y: 412, W: 195, H: 30}) > 42.0 {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(580, 0), max(265, 0)
	x1, y1 := min(700, b.Dx()), min(305, b.Dy())
	var whitePx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= 180 && img.Pix[p+1] >= 180 && img.Pix[p+2] >= 180 {
				whitePx++
			}
		}
	}
	return whitePx >= 60
}

// IsRefillGuardFrame 基于实机标定识别「空闲行程补充」弹窗（同时兼容步骤 1 选卡页 y≈503 与步骤 2 兑换次数确认页 y≈478）：
// 右下确认钮为高饱和奶金色（>=1500 px）、左下取消钮暗底（mean<=42）、顶部「空闲行程补充」区存在白字（>=100 px）。
func IsRefillGuardFrame(img *image.RGBA, _ UILayout) bool {
	if img == nil {
		return false
	}
	step1Btns := countGoldClaimPixels(img, contract.Rect{X: 655, Y: 488, W: 195, H: 30}, 115) >= 1500 &&
		vision.MeanLuma(img, contract.Rect{X: 425, Y: 488, W: 195, H: 30}) <= 42.0
	step2Btns := countGoldClaimPixels(img, contract.Rect{X: 655, Y: 463, W: 195, H: 30}, 115) >= 1500 &&
		vision.MeanLuma(img, contract.Rect{X: 425, Y: 463, W: 195, H: 30}) <= 42.0
	if !step1Btns && !step2Btns {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(310, 0), max(178, 0)
	x1, y1 := min(530, b.Dx()), min(244, b.Dy())
	var whitePx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= 185 && img.Pix[p+1] >= 185 && img.Pix[p+2] >= 185 {
				whitePx++
			}
		}
	}
	return whitePx >= 100
}

// IsHeatQTEActive 检测「Step3 布粉/火候控制」QTE 界面：
// 要求命中右侧「精确火候」暗底刻度标，且竖槽 [205..520] 由纯黑空槽与暖黄/红色蓄力条组成（避免奶泡 QTE 红闪误串态，也避免暖黄条升过 22% 时误判退出）。
func IsHeatQTEActive(img *image.RGBA, lay UILayout) bool {
	if img == nil {
		return false
	}
	if _, ok := DetectHeatMarkY(img, lay); !ok {
		return false
	}
	b := img.Bounds()
	x0 := max(lay.Match.QTE.Heat.BarXSlice[0], 0)
	x1 := min(lay.Match.QTE.Heat.BarXSlice[1], b.Dx())
	y0, y1 := max(205, 0), min(520, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	redMin := uint8(lay.Match.QTE.Heat.ReleaseRedMin)
	var trackPx, darkPx, fillPx, total int
	for y := y0; y < y1; y += 2 {
		off := y * img.Stride
		for x := x0 + 2; x < x1-2; x++ {
			p := off + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			mx := max(r, max(g, bl))
			mn := min(r, min(g, bl))
			switch {
			case mx <= 45:
				darkPx++
				trackPx++
			case isHeatFillPixel(r, g, bl, redMin) || isHeatMeniscusPixel(r, g, bl):
				fillPx++
				trackPx++
			case mx-mn <= 22 && mx <= 185:
				// 竖槽内与「精确火候」齐平的中性灰白刻度线。
				trackPx++
			}
			total++
		}
	}
	if total == 0 || float64(trackPx)/float64(total) < 0.72 {
		return false
	}
	return float64(darkPx)/float64(total) >= 0.15 || float64(fillPx)/float64(total) >= 0.10
}

func isSettlementScreen(img *image.RGBA, lay UILayout) bool {
	sd := lay.Match.SettlementDetector
	skipMean := vision.MeanLuma(img, contract.RectFromArray(sd.SkipBtnROI))
	if sd.SkipMeanMax > 0 && skipMean > sd.SkipMeanMax {
		return false
	}
	mr, mg, mb := meanRGB(img, contract.RectFromArray(sd.GoldClaimROI))
	if mr >= sd.GoldRMin && mg >= sd.GoldGMin && mb >= sd.GoldBMin {
		return true
	}
	// 兼容 2 钮结算页（领取奖励居中 x≈803，跨 [695..910]）与 3 钮结算页（x≈865，跨 [755..975]），
	// 按金像素总数判定，避免右侧暗背景或深色按钮文字拉低均值导致漏检。
	return countGoldClaimPixels(img, contract.Rect{X: 705, Y: 640, W: 265, H: 38}, 115) >= 2000
}

// IsThreeButtonSettlement 区分 3 钮结算页（14w_check.png：跳过并退出 322 / 重新挑战 640 / 领取奖励 865）
// 与 2 钮结算页（14z_stage5_result.png：跳过 485 / 领取奖励 803）；3 钮右侧 [915,644,50,28] 实测 1366 金像素，2 钮为 0。
func IsThreeButtonSettlement(img *image.RGBA, _ UILayout) bool {
	if img == nil {
		return false
	}
	return countGoldClaimPixels(img, contract.Rect{X: 915, Y: 644, W: 50, H: 28}, 120) >= 400
}

// IsStageSelected checks the bright green selected-stage left border in the coffeehouse lobby.
func IsStageSelected(img *image.RGBA, lay UILayout, stageIdx int) bool {
	lb := lay.Lobby
	if img == nil || lb.SelectedBorderXSlice[1] <= lb.SelectedBorderXSlice[0] || lb.SelectedBorderGreenMin <= 0 {
		return false
	}
	cy := int(math.Round(lb.StageCardY0 + float64(stageIdx)*lb.StageCardDY))
	b := img.Bounds()
	x0, x1 := max(lb.SelectedBorderXSlice[0], 0), min(lb.SelectedBorderXSlice[1], b.Dx())
	y0, y1 := max(cy-lb.SelectedBorderYHalf, 0), min(cy+lb.SelectedBorderYHalf, b.Dy())
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			if int(img.Pix[off+x*4+1]) >= lb.SelectedBorderGreenMin {
				return true
			}
		}
	}
	return false
}

// IsStageUnlocked 基于左侧关卡卡面亮度判定日常营业关卡是否已解锁（实机标定：已解锁 ~208–215 vs 未解锁 ~104，阈值 155）。
func IsStageUnlocked(img *image.RGBA, lay UILayout, stageIdx int) bool {
	if img == nil || stageIdx < 0 || stageIdx >= lay.Lobby.StageCount {
		return false
	}
	lb := lay.Lobby
	if lb.UnlockedXSlice[1] <= lb.UnlockedXSlice[0] || lb.UnlockedMeanMin <= 0 {
		return stageIdx == 0
	}
	yCenter := int(math.Round(lb.StageCardY0 + float64(stageIdx)*lb.StageCardDY))
	cardROI := contract.Rect{
		X: lb.UnlockedXSlice[0],
		Y: yCenter + lb.UnlockedYOffsets[0],
		W: lb.UnlockedXSlice[1] - lb.UnlockedXSlice[0],
		H: max(lb.UnlockedYOffsets[1]-lb.UnlockedYOffsets[0], 12),
	}
	return vision.MeanLuma(img, cardROI) >= lb.UnlockedMeanMin
}

// DetectHighestUnlockedStage 扫描全部日常营业关卡卡片，返回当前已解锁的最高关卡索引（0-based，至少返回 0）。
func DetectHighestUnlockedStage(img *image.RGBA, lay UILayout) int {
	for i := lay.Lobby.StageCount - 1; i >= 0; i-- {
		if IsStageUnlocked(img, lay, i) {
			return i
		}
	}
	return 0
}

// IsLobbyPeak 识别咖啡工坊「峰值营业」页签大厅（实机标定：峰值页签白底亮度 ~210、白像素 ~3900，日常页签暗底亮度 ~10）。
func IsLobbyPeak(img *image.RGBA, lay UILayout) bool {
	if img == nil {
		return false
	}
	peakROI := rectOrDefault(lay.Lobby.TabPeakROI, contract.Rect{X: 210, Y: 62, W: 145, H: 36})
	dailyROI := rectOrDefault(lay.Lobby.TabDailyROI, contract.Rect{X: 50, Y: 62, W: 145, H: 36})
	if vision.MeanLuma(img, peakROI) < 150.0 || vision.MeanLuma(img, dailyROI) > 45.0 {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(peakROI.X, 0), max(peakROI.Y, 0)
	x1, y1 := min(peakROI.Right(), b.Dx()), min(peakROI.Bottom(), b.Dy())
	var whitePx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= 185 && img.Pix[p+1] >= 185 && img.Pix[p+2] >= 185 {
				whitePx++
			}
		}
	}
	return whitePx >= 1500
}

// IsPeakStartUnlocked 判断峰值营业右下「开始制作」按钮是否为已解锁金色（实机标定：已解锁 ~4779 金色像素 vs 未解锁红底 ~136）。
func IsPeakStartUnlocked(img *image.RGBA, lay UILayout) bool {
	if img == nil {
		return false
	}
	startPt, ok := lay.Lobby.Points["peak_start"]
	if !ok {
		startPt = [2]int{1097, 627}
	}
	goldROI := contract.Rect{X: startPt[0] - 75, Y: startPt[1] - 18, W: 150, H: 36}
	return countGoldClaimPixels(img, goldROI, 115) >= 1200
}

func rectOrDefault(arr [4]int, def contract.Rect) contract.Rect {
	if arr[2] > 0 && arr[3] > 0 {
		return contract.RectFromArray(arr)
	}
	return def
}

// IsLobbyDaily identifies the coffeehouse daily lobby by verifying bright unlocked stage cards
// and a golden bottom-right start button while excluding dark active-match panels.
func IsLobbyDaily(img *image.RGBA, lay UILayout) bool {
	if img == nil || IsLobbyPeak(img, lay) {
		return false
	}
	lb := lay.Lobby
	startPt, ok := lb.Points["daily_start"]
	if !ok {
		return false
	}
	goldROI := contract.Rect{X: startPt[0] - 75, Y: startPt[1] - 18, W: 150, H: 36}
	if countGoldClaimPixels(img, goldROI, 115) < 120 {
		return false
	}
	if lb.UnlockedXSlice[1] > lb.UnlockedXSlice[0] && lb.UnlockedMeanMin > 0 {
		yCenter := int(math.Round(lb.StageCardY0))
		cardROI := contract.Rect{
			X: lb.UnlockedXSlice[0],
			Y: yCenter + lb.UnlockedYOffsets[0],
			W: lb.UnlockedXSlice[1] - lb.UnlockedXSlice[0],
			H: max(lb.UnlockedYOffsets[1]-lb.UnlockedYOffsets[0], 12),
		}
		if vision.MeanLuma(img, cardROI) < lb.UnlockedMeanMin*0.65 {
			return false
		}
	}
	return true
}

// IsNextButtonActive checks whether the Serve/Next button text is illuminated and clickable.
func IsNextButtonActive(img *image.RGBA, lay UILayout) bool {
	nb := lay.Match.NextButton
	if nb.ActiveROI[2] <= 0 || nb.ActiveROI[3] <= 0 || nb.ActiveGreenMaxMin <= 0 {
		return true
	}
	b := img.Bounds()
	x0, y0 := max(nb.ActiveROI[0], 0), max(nb.ActiveROI[1]-10, 0)
	x1, y1 := min(nb.ActiveROI[0]+nb.ActiveROI[2]+8, b.Dx()), min(nb.ActiveROI[1]+nb.ActiveROI[3]+20, b.Dy())
	var brightGreen int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if int(img.Pix[p+1]) >= nb.ActiveGreenMaxMin {
				brightGreen++
			}
		}
	}
	return brightGreen >= 10
}

// AnalyzeTiles matches occupied order-strip slots against the active step's ingredient tiles
// using 3-channel RGB NCC fused with 2D HSV color histograms and one-winner-per-slot assignment.
func AnalyzeTiles(img *image.RGBA, lay UILayout, isMixStep bool) []TileObservation {
	return AnalyzeTilesWithOrder(img, lay, isMixStep, nil).Tiles
}

type tileAnalysisSpec struct {
	tileCount  int
	cols       int
	scale      float64
	rw, rh     int
	trim       int
	kw, kh     int
	startSlot  int
	slotCount  int
	strideX    float64
	searchOff  int
	searchW    int
	isMixStep  bool
	minSat     float64
	cupThresh  float64
	primaryCnt int
}

func buildTileAnalysisSpec(lay UILayout, isMixStep bool) tileAnalysisSpec {
	grid := lay.Match.TileGrid
	tileCount := grid.StepTileCounts.Beans
	if isMixStep {
		tileCount = grid.StepTileCounts.Mix
	}
	scale := lay.Match.SelfTemplateScale
	if scale <= 0 {
		scale = 0.50
	}
	rw := max(int(math.Round(float64(lay.Match.TemplateResizeWH[0])*scale)), 6)
	rh := max(int(math.Round(float64(lay.Match.TemplateResizeWH[1])*scale)), 6)
	trim := 0
	if lay.Match.TemplateTrimPx > 0 {
		trim = max(int(math.Round(float64(lay.Match.TemplateTrimPx)*scale)), 1)
	}
	startSlot := 0
	if isMixStep {
		startSlot = 1
	}
	searchOff := max(int(math.Round(float64(lay.Match.OrderSlotHSVBoxXYWH[0])*scale))-4, 0)
	minSat := lay.Match.Thresholds.HSVMinSaturationMean
	if minSat <= 0 {
		minSat = 18.0
	}
	cupThresh := lay.Match.Thresholds.BeansSecondary
	if cupThresh <= 0 {
		cupThresh = 0.71
	}
	return tileAnalysisSpec{
		tileCount:  tileCount,
		cols:       max(grid.Cols, 1),
		scale:      scale,
		rw:         rw,
		rh:         rh,
		trim:       trim,
		kw:         max(rw-2*trim, 4),
		kh:         max(rh-2*trim, 4),
		startSlot:  startSlot,
		slotCount:  max(lay.Match.OrderSlotCount, 4),
		strideX:    lay.Match.OrderSlotStrideX * scale,
		searchOff:  searchOff,
		searchW:    max(int(math.Round(float64(lay.Match.OrderSlotStrideX)*scale*0.6)), 6),
		isMixStep:  isMixStep,
		minSat:     minSat,
		cupThresh:  cupThresh,
		primaryCnt: grid.BeansPrimaryCount,
	}
}

func buildSkipSlotMask(slotCount int, isMixStep bool, orderCtx *OrderContext) []bool {
	skipSlot := make([]bool, slotCount)
	if !isMixStep || orderCtx == nil {
		return skipSlot
	}
	if orderCtx.BeanSlot >= 0 && orderCtx.BeanSlot < slotCount {
		skipSlot[orderCtx.BeanSlot] = true
	}
	if orderCtx.CupSlot >= 0 && orderCtx.CupSlot < slotCount {
		skipSlot[orderCtx.CupSlot] = true
	}
	for _, s := range orderCtx.SkipSlots {
		if s >= 0 && s < slotCount {
			skipSlot[s] = true
		}
	}
	return skipSlot
}

func scanOrderSlots(img *image.RGBA, lay UILayout, slotCount, startSlot int, skipSlot []bool) ([]bool, int, [][]float64, []float64) {
	stripRect := contract.RectFromArray(lay.Match.OrderStripROI)
	hsvBox := lay.Match.OrderSlotHSVBoxXYWH
	slotOccupied := make([]bool, slotCount)
	slotHSV := make([][]float64, slotCount)
	slotSat := make([]float64, slotCount)
	occupiedCount := 0
	for s := range slotCount {
		sx := stripRect.X + int(math.Round(float64(s)*lay.Match.OrderSlotStrideX))
		box := contract.Rect{X: sx + hsvBox[0], Y: stripRect.Y + hsvBox[1], W: hsvBox[2], H: hsvBox[3]}
		slotOccupied[s] = isOrderSlotOccupied(img, box)
		if slotOccupied[s] {
			occupiedCount++
			if s >= startSlot && !skipSlot[s] {
				slotHSV[s], slotSat[s] = tileHSVHist(img, box)
			}
		}
	}
	return slotOccupied, occupiedCount, slotHSV, slotSat
}

func scoreOrderSlot(
	stripSmall *image.RGBA,
	s int,
	spec tileAnalysisSpec,
	tpls, step1Templates []CachedTileTemplate,
	slotHSV []float64,
	slotSat float64,
) []float64 {
	nxMax := max(stripSmall.Bounds().Dx()-spec.kw+1, 0)
	nyMax := max(stripSmall.Bounds().Dy()-spec.kh+1, 0)
	scores := make([]float64, spec.tileCount)
	x0 := max(int(math.Round(float64(s)*spec.strideX)), 0)
	if s == 0 && spec.searchOff >= 0 {
		x0 = 0
	}
	x1 := min(int(math.Round(float64(s)*spec.strideX))+spec.searchW, nxMax)
	if x1 <= x0 {
		x1 = min(x0+1, nxMax)
	}
	step1Best := make([]float64, len(step1Templates))
	for y := range nyMax {
		for x := x0; x < x1; x++ {
			pVec, ok := normalizeRGBPatch(stripSmall, x, y, spec.kw, spec.kh)
			if !ok {
				continue
			}
			updateMaxTileDots(pVec, tpls, scores)
			if spec.isMixStep && len(step1Templates) > 0 {
				updateMaxTileDots(pVec, step1Templates, step1Best)
			}
		}
	}
	bestMix := fuseSlotScores(scores, tpls, slotHSV, slotSat, spec.minSat, spec.isMixStep, spec.primaryCnt)
	if spec.isMixStep && len(step1Templates) > 0 && isStep1SlotMatch(step1Best, step1Templates, slotHSV, slotSat, spec.minSat, spec.cupThresh, bestMix, spec.primaryCnt) {
		clear(scores)
	}
	return scores
}

func updateMaxTileDots(pVec []float32, tpls []CachedTileTemplate, maxDots []float64) {
	for idx, tpl := range tpls {
		if !tpl.Valid || tpl.IsLocked || len(tpl.RGB) != len(pVec) {
			continue
		}
		if dot := float64(dotF32(pVec, tpl.RGB)); dot > maxDots[idx] {
			maxDots[idx] = dot
		}
	}
}

func fuseSlotScores(scores []float64, tpls []CachedTileTemplate, slotHSV []float64, slotSat, minSat float64, isMixStep bool, primaryCnt int) float64 {
	best := 0.0
	for idx, ncc := range scores {
		if ncc <= 0 {
			continue
		}
		// Step 1 第 2 排杯型（小杯/中杯/大杯）为低饱和灰黑玻璃轮廓，跨暖棕订单底与纯黑面板做 HSV 融合会产生误惩罚，直接采用纯 RGB 形状 NCC。
		fused := ncc
		if isMixStep || idx < primaryCnt {
			fused = fuseNCCHSV(ncc, slotSat, tpls[idx].MeanSat, cosineSim(slotHSV, tpls[idx].HSV), minSat)
		}
		scores[idx] = fused
		if fused > best {
			best = fused
		}
	}
	return best
}

func isStep1SlotMatch(step1Best []float64, step1Templates []CachedTileTemplate, slotHSV []float64, slotSat, minSat, cupThresh, bestMix float64, primaryCnt int) bool {
	bestStep1 := 0.0
	for j, stpl := range step1Templates {
		if step1Best[j] <= 0 {
			continue
		}
		fused := step1Best[j]
		if j < primaryCnt {
			fused = fuseNCCHSV(step1Best[j], slotSat, stpl.MeanSat, cosineSim(slotHSV, stpl.HSV), minSat)
		}
		if fused > bestStep1 {
			bestStep1 = fused
		}
	}
	return bestStep1 >= cupThresh && bestStep1 >= bestMix*0.98
}

func detectCupSlot(bestTileScore []float64, bestTileSlot []int, spec tileAnalysisSpec) int {
	if spec.isMixStep {
		return -1
	}
	cupSlot := -1
	bestCupScore := 0.0
	for idx := spec.primaryCnt; idx < spec.tileCount; idx++ {
		if bestTileSlot[idx] >= 1 && bestTileScore[idx] >= spec.cupThresh && bestTileScore[idx] > bestCupScore {
			bestCupScore = bestTileScore[idx]
			cupSlot = bestTileSlot[idx]
		}
	}
	return cupSlot
}

func buildTileObservations(img *image.RGBA, lay UILayout, tpls []CachedTileTemplate, bestScore []float64, bestSlot []int) []TileObservation {
	out := make([]TileObservation, len(tpls))
	for idx, tpl := range tpls {
		score, slot, selected := bestScore[idx], bestSlot[idx], false
		if tpl.IsLocked {
			score, slot = 0, -1
		} else {
			selected = isTileSelected(img, tpl.Center.X, tpl.Center.Y, lay)
		}
		out[idx] = TileObservation{
			Index:    idx,
			Center:   tpl.Center,
			Selected: selected,
			BestSlot: slot,
			Score:    score,
		}
	}
	return out
}

// AnalyzeTilesWithOrder 执行 Step 1/Step 2 订单栏匹配，维护每单 Step 1 槽位状态、
// Step 2 咖啡豆/杯型模板消歧，并抑制带锁配料格。
func AnalyzeTilesWithOrder(img *image.RGBA, lay UILayout, isMixStep bool, orderCtx *OrderContext) TileAnalysisResult {
	spec := buildTileAnalysisSpec(lay, isMixStep)
	stripRect := contract.RectFromArray(lay.Match.OrderStripROI)
	swStrip := max(int(math.Round(float64(stripRect.W)*spec.scale)), spec.kw)
	shStrip := max(int(math.Round(float64(stripRect.H)*spec.scale)), spec.kh)
	stripSmall := vision.ResizeRGBA(vision.CropRGBA(img, stripRect), swStrip, shStrip)

	skipSlot := buildSkipSlotMask(spec.slotCount, isMixStep, orderCtx)
	slotOccupied, occupiedCount, slotHSV, slotSat := scanOrderSlots(img, lay, spec.slotCount, spec.startSlot, skipSlot)
	tpls := ExtractTileTemplates(img, lay, spec.tileCount, spec.cols, spec.rw, spec.rh, spec.trim, spec.kw, spec.kh)

	var step1Templates []CachedTileTemplate
	if orderCtx != nil {
		step1Templates = orderCtx.Step1Templates
	}
	slotScores := make([][]float64, spec.slotCount)
	for s := range spec.slotCount {
		if s >= spec.startSlot && slotOccupied[s] && !skipSlot[s] {
			slotScores[s] = scoreOrderSlot(stripSmall, s, spec, tpls, step1Templates, slotHSV[s], slotSat[s])
		} else {
			slotScores[s] = make([]float64, spec.tileCount)
		}
	}

	bestTileScore, bestTileSlot := assignSlotWinners(slotScores, slotOccupied, spec.tileCount, spec.startSlot, spec.primaryCnt, isMixStep)
	res := TileAnalysisResult{
		Tiles:         buildTileObservations(img, lay, tpls, bestTileScore, bestTileSlot),
		OccupiedMask:  slotOccupied,
		OccupiedCount: occupiedCount,
		CupSlot:       detectCupSlot(bestTileScore, bestTileSlot, spec),
	}
	if !isMixStep {
		res.Step1Templates = tpls
	}
	return res
}

// ExtractTileTemplates 裁剪、归一化当前面板全部格子模板并检测锁定状态。
func ExtractTileTemplates(img *image.RGBA, lay UILayout, tileCount, cols, rw, rh, trim, kw, kh int) []CachedTileTemplate {
	grid := lay.Match.TileGrid
	out := make([]CachedTileTemplate, tileCount)
	for idx := range tileCount {
		r := idx / cols
		c := idx % cols
		cx := int(math.Round(grid.OriginXY[0] + float64(c)*grid.StepXY[0]))
		cy := int(math.Round(grid.OriginXY[1] + float64(r)*grid.StepXY[1]))
		tileROI := contract.Rect{
			X: cx - grid.HalfSizeXY[0],
			Y: cy - grid.HalfSizeXY[1],
			W: grid.HalfSizeXY[0] * 2,
			H: grid.HalfSizeXY[1] * 2,
		}
		locked := isTileLocked(img, cx, cy, lay)
		resized := vision.ResizeRGBA(vision.CropRGBA(img, tileROI), rw, rh)
		cropped := vision.CropRGBA(resized, contract.Rect{X: trim, Y: trim, W: kw, H: kh})
		vec, ok := normalizeRGBVec(cropped, kw, kh)
		innerHalfX := max(grid.HalfSizeXY[0]-8, 12)
		innerHalfY := max(grid.HalfSizeXY[1]-9, 12)
		hsv, sat := tileHSVHist(img, contract.Rect{
			X: cx - innerHalfX, Y: cy - innerHalfY, W: innerHalfX * 2, H: innerHalfY * 2,
		})
		out[idx] = CachedTileTemplate{
			Index:    idx,
			Center:   contract.Point{X: cx, Y: cy},
			RGB:      vec,
			Valid:    ok,
			HSV:      hsv,
			MeanSat:  sat,
			IsLocked: locked,
		}
	}
	return out
}

// isTileLocked 检测暗化背景上居中的白色锁头图标
// （720p 第 1 关 Step 2 实测：bodyWhite ∈ [32..43]、ringBright ∈ [202..242]；未锁定格 ringBright >= 569）。
func isTileLocked(img *image.RGBA, cx, cy int, _ UILayout) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(cx-26, 0), max(cy-26, 0)
	x1, y1 := min(cx+26, b.Dx()), min(cy+26, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	var bodyWhite, ringBright int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			R, G, B := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			mn := min(R, min(G, B))
			mx := max(R, max(G, B))
			if x >= cx-5 && x <= cx+5 && y >= cy-1 && y <= cy+7 {
				if mn >= 205 && mx-mn <= 25 {
					bodyWhite++
				}
			} else if x < cx-5 || x > cx+5 || y < cy-8 || y > cy+7 {
				l := (299*R + 587*G + 114*B) / 1000
				if l >= 120 {
					ringBright++
				}
			}
		}
	}
	return bodyWhite >= 24 && ringBright <= 360
}

// OrderStripSignature 计算顾客头像指纹、0 号槽位指纹及占槽掩码，用于切单稳态门控。
func OrderStripSignature(img *image.RGBA, lay UILayout) (avatarFP, slot0FP [128]uint8, mask [4]bool) {
	if img == nil {
		return avatarFP, slot0FP, mask
	}
	strip := lay.Match.OrderStripROI
	avatarROI := contract.Rect{
		X: max(strip[0]-55, 0),
		Y: max(strip[1]+10, 0),
		W: 52,
		H: 56,
	}
	avatarFP = vision.FingerprintROI(img, avatarROI)
	hsvBox := lay.Match.OrderSlotHSVBoxXYWH
	slot0ROI := contract.Rect{X: strip[0] + hsvBox[0], Y: strip[1] + hsvBox[1], W: hsvBox[2], H: hsvBox[3]}
	slot0FP = vision.FingerprintROI(img, slot0ROI)
	for s := range 4 {
		sx := strip[0] + int(math.Round(float64(s)*lay.Match.OrderSlotStrideX))
		box := contract.Rect{X: sx + hsvBox[0], Y: strip[1] + hsvBox[1], W: hsvBox[2], H: hsvBox[3]}
		mask[s] = isOrderSlotOccupied(img, box)
	}
	return avatarFP, slot0FP, mask
}

func OrderFingerprintsClose(a1, a2, s1, s2 [128]uint8) bool {
	var diffA, diffS int
	for i := range 128 {
		dA := int(a1[i]) - int(a2[i])
		if dA < 0 {
			dA = -dA
		}
		dS := int(s1[i]) - int(s2[i])
		if dS < 0 {
			dS = -dS
		}
		diffA += dA
		diffS += dS
	}
	return float64(diffA)/128.0 <= 2.2 && float64(diffS)/128.0 <= 2.2
}

// FindResetUndoPoint 根据总占槽数与局部按钮像素特征动态扫描 (↺) 重置按钮
// （reset_undo_xs: [231, 319, 407], y=645；其中 231 已由 14e 实测、319 已由 14i 实测，407 待 4 槽实机校验）。
func FindResetUndoPoint(img *image.RGBA, lay UILayout, totalOccupiedSlots int) contract.Point {
	xs, y := resetUndoCandidates(lay)
	if len(xs) == 0 {
		return contract.Point{X: 231, Y: 645}
	}
	prefIdx := 0
	if totalOccupiedSlots == 3 {
		prefIdx = 1
	} else if totalOccupiedSlots >= 4 {
		prefIdx = 2
	}
	prefIdx = min(prefIdx, len(xs)-1)

	if img != nil {
		b := img.Bounds()
		isResetIcon := func(cx int) bool {
			var bright, dark int
			for yy := max(y-14, 0); yy <= min(y+14, b.Dy()-1); yy++ {
				off := yy * img.Stride
				for xx := max(cx-14, 0); xx <= min(cx+14, b.Dx()-1); xx++ {
					p := off + xx*4
					l := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
					if l >= 180 {
						bright++
					} else if l <= 75 {
						dark++
					}
				}
			}
			return bright >= 20 && bright <= 190 && dark >= 280
		}
		if isResetIcon(xs[prefIdx]) {
			return contract.Point{X: xs[prefIdx], Y: y}
		}
		for _, cx := range xs {
			if isResetIcon(cx) {
				return contract.Point{X: cx, Y: y}
			}
		}
	}
	return contract.Point{X: xs[prefIdx], Y: y}
}

func resetUndoCandidates(lay UILayout) ([]int, int) {
	xs := []int{231, 319, 407}
	y := 645
	if rawY, ok := lay.Match.Buttons["reset_undo_y"].(float64); ok && rawY > 0 {
		y = int(math.Round(rawY))
	}
	if rawXs, ok := lay.Match.Buttons["reset_undo_xs"].([]any); ok && len(rawXs) > 0 {
		parsed := make([]int, 0, len(rawXs))
		for _, v := range rawXs {
			if fv, okF := v.(float64); okF {
				parsed = append(parsed, int(math.Round(fv)))
			}
		}
		if len(parsed) > 0 {
			xs = parsed
		}
	}
	return xs, y
}

func assignSlotWinners(slotScores [][]float64, slotOccupied []bool, tileCount, startSlot, primaryCount int, isMixStep bool) ([]float64, []int) {
	bestScore := make([]float64, tileCount)
	bestSlot := make([]int, tileCount)
	for i := range bestSlot {
		bestSlot[i] = -1
	}
	slotCount := len(slotScores)
	if !isMixStep {
		for idx := 0; idx < min(primaryCount, tileCount); idx++ {
			bestSlot[idx], bestScore[idx] = 0, slotScores[0][idx]
		}
		for s := 1; s < slotCount; s++ {
			if !slotOccupied[s] {
				continue
			}
			winIdx, winScore := -1, 0.0
			for idx := primaryCount; idx < tileCount; idx++ {
				if slotScores[s][idx] > winScore {
					winIdx, winScore = idx, slotScores[s][idx]
				}
			}
			if winIdx >= 0 && winScore > bestScore[winIdx] {
				bestScore[winIdx], bestSlot[winIdx] = winScore, s
			}
		}
		return bestScore, bestSlot
	}
	for s := startSlot; s < slotCount; s++ {
		if !slotOccupied[s] {
			continue
		}
		winIdx, winScore := -1, 0.0
		for idx := range tileCount {
			if slotScores[s][idx] > winScore {
				winIdx, winScore = idx, slotScores[s][idx]
			}
		}
		if winIdx >= 0 && winScore > bestScore[winIdx] {
			bestScore[winIdx], bestSlot[winIdx] = winScore, s
		}
	}
	return bestScore, bestSlot
}

func normalizeRGBVec(img *image.RGBA, w, h int) ([]float32, bool) {
	return normalizeRGBPatch(img, 0, 0, w, h)
}

func normalizeRGBPatch(img *image.RGBA, x0, y0, w, h int) ([]float32, bool) {
	dim := w * h * 3
	out := make([]float32, dim)
	cx := float64(w-1) * 0.5
	cy := float64(h-1) * 0.5
	radSq := (min(float64(w), float64(h)) * 0.46)
	radSq *= radSq
	var sum float64
	var active int
	activeMask := make([]bool, w*h)
	k := 0
	for y := range h {
		off := (y0 + y) * img.Stride
		dy := float64(y) - cy
		for x := range w {
			dx := float64(x) - cx
			if dx*dx+dy*dy <= radSq {
				p := off + (x0+x)*4
				r, g, b := float64(img.Pix[p]), float64(img.Pix[p+1]), float64(img.Pix[p+2])
				out[k] = float32(r)
				out[k+1] = float32(g)
				out[k+2] = float32(b)
				sum += r + g + b
				activeMask[y*w+x] = true
				active++
			}
			k += 3
		}
	}
	if active == 0 {
		return nil, false
	}
	mean := float32(sum / float64(active*3))
	var normSq float64
	k = 0
	for i := range w * h {
		if activeMask[i] {
			for c := range 3 {
				v := out[k+c] - mean
				out[k+c] = v
				normSq += float64(v * v)
			}
		}
		k += 3
	}
	if normSq < 1e-4 {
		return nil, false
	}
	inv := float32(1.0 / math.Sqrt(normSq))
	for i := range dim {
		out[i] *= inv
	}
	return out, true
}

func dotF32(a, b []float32) float32 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

// PlanTileClicks decides the next click while enforcing radio-group exclusivity:
//   - Step 1 (BEANS): Row 0 (beans 0..2) and Row 1 (cup sizes 3..5) are each single-select radio groups.
//   - Step 2 (MIX): Row 0 (base 0..2) are multi-select checkboxes; Row 1 (syrups 3..5) is a single-select
//     radio group (at most one winner -> prevents infinite ping-pong); Row 2 (snow-top 6) is optional.
func PlanTileClicks(tiles []TileObservation, lay UILayout, isMixStep bool) TileDecision {
	th := lay.Match.Thresholds
	cols := max(lay.Match.TileGrid.Cols, 3)
	primaryCount := lay.Match.TileGrid.BeansPrimaryCount

	if !isMixStep && len(tiles) >= primaryCount {
		bestPrimary := bestInRange(tiles, 0, primaryCount)
		if bestPrimary >= 0 {
			for i := range primaryCount {
				if i != bestPrimary && tiles[i].Selected {
					return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
				}
			}
			if tiles[bestPrimary].Score >= th.BeansPrimary && !tiles[bestPrimary].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: bestPrimary, ClickXY: tiles[bestPrimary].Center, Score: tiles[bestPrimary].Score}
			}
		}
		// 第 2 排杯型（3..5）互斥单选：仅选中最高分杯型，若无达标杯型但有误选杯型则取消。
		bestCup := bestInRange(tiles, primaryCount, len(tiles))
		if bestCup >= 0 && tiles[bestCup].Score >= th.BeansSecondary {
			if !tiles[bestCup].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: bestCup, ClickXY: tiles[bestCup].Center, Score: tiles[bestCup].Score}
			}
		} else {
			for i := primaryCount; i < len(tiles); i++ {
				if tiles[i].Selected {
					return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
				}
			}
		}
	} else {
		// 第 1 排（基础配料：牛奶/冰块/热水）：多选复选框；优先取消因干扰误选的非目标格，再补选缺失配料。
		row1Start := min(cols, len(tiles))
		for i := range row1Start {
			if tiles[i].Selected && tiles[i].Score < th.MixItem*0.80 {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
		for i := range row1Start {
			if tiles[i].Score >= th.MixItem && !tiles[i].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
		// 第 2 排（糖浆：香草/榛果/焦糖）：互斥单选，避免反复横跳；若无达标糖浆却误选则取消。
		row2Start := min(cols*2, len(tiles))
		if bestSyrup := bestInRange(tiles, row1Start, row2Start); bestSyrup >= 0 &&
			tiles[bestSyrup].Score >= th.MixItem && !tiles[bestSyrup].Selected {
			return TileDecision{Kind: DecisionClickTile, TileIndex: bestSyrup, ClickXY: tiles[bestSyrup].Center, Score: tiles[bestSyrup].Score}
		}
		// 第 3 排（雪顶）：可选配料，先取消误选再补选。
		for i := row2Start; i < len(tiles); i++ {
			if tiles[i].Selected && tiles[i].Score < th.MixItem*0.80 {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
		for i := row2Start; i < len(tiles); i++ {
			if tiles[i].Score >= th.MixItem && !tiles[i].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
	}

	nxt := lay.Match.NextButton.ClickXY
	return TileDecision{
		Kind:      DecisionServeNext,
		TileIndex: -1,
		ClickXY:   contract.Point{X: nxt[0], Y: nxt[1]},
	}
}

func bestInRange(tiles []TileObservation, lo, hi int) int {
	lo, hi = max(lo, 0), min(hi, len(tiles))
	bestIdx, bestScore := -1, -1.0
	for i := lo; i < hi; i++ {
		if tiles[i].Score > bestScore {
			bestScore, bestIdx = tiles[i].Score, i
		}
	}
	return bestIdx
}

func maxRow2LabelLuma(img *image.RGBA, base contract.Rect) float64 {
	best := vision.MeanLuma(img, base)
	for _, dy := range []int{-6, 6, 12, 18} {
		r := contract.Rect{X: base.X, Y: max(base.Y+dy, 0), W: base.W, H: base.H}
		if m := vision.MeanLuma(img, r); m > best {
			best = m
		}
	}
	return best
}

func isOrderSlotOccupied(img *image.RGBA, roi contract.Rect) bool {
	if img == nil || roi.Empty() {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	var sumL, sumL2 float64
	var bright, n int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			l := (299*float64(img.Pix[p]) + 587*float64(img.Pix[p+1]) + 114*float64(img.Pix[p+2])) / 1000.0
			sumL += l
			sumL2 += l * l
			if l >= 140.0 {
				bright++
			}
			n++
		}
	}
	if n == 0 {
		return false
	}
	mean := sumL / float64(n)
	std := math.Sqrt(max(sumL2/float64(n)-mean*mean, 0))
	return std >= 20.0 || bright >= 24
}

func tileHSVHist(img *image.RGBA, roi contract.Rect) ([]float64, float64) {
	hist := make([]float64, 18*8)
	if img == nil || roi.Empty() {
		return hist, 0
	}
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var sumS float64
	var n int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			sumS += float64(s)
			n++
			if s < 30 || v < 40 {
				continue
			}
			hb := min(int(h)*18/180, 17)
			sb := min(int(s)*8/256, 7)
			hist[hb*8+sb]++
		}
	}
	var normSq float64
	for _, v := range hist {
		normSq += v * v
	}
	if norm := math.Sqrt(normSq); norm > 1e-6 {
		for i := range hist {
			hist[i] /= norm
		}
	}
	return hist, sumS / float64(max(n, 1))
}

func cosineSim(a, b []float64) float64 {
	var sum float64
	for i := 0; i < len(a) && i < len(b); i++ {
		sum += a[i] * b[i]
	}
	return sum
}

func fuseNCCHSV(ncc, slotSat, tileSat, hsvSim, minSat float64) float64 {
	if slotSat >= minSat {
		if tileSat >= minSat {
			return 0.60*ncc + 0.40*hsvSim
		}
		if slotSat >= minSat*2.0 {
			return ncc * 0.70
		}
		return ncc
	}
	if tileSat >= minSat*2.0 {
		return ncc * 0.80
	}
	return ncc
}

func isTileSelected(img *image.RGBA, cx, cy int, lay UILayout) bool {
	sb := lay.Match.SelectedBadge
	bx := cx + sb.OffsetXY[0]
	by := cy + sb.OffsetXY[1]
	b := img.Bounds()
	var greenPx int
	for y := max(by-sb.HalfSize, 0); y <= min(by+sb.HalfSize, b.Dy()-1); y++ {
		off := y * img.Stride
		for x := max(bx-sb.HalfSize, 0); x <= min(bx+sb.HalfSize, b.Dx()-1); x++ {
			p := off + x*4
			if int(img.Pix[p+1]) > sb.GreenMin {
				greenPx++
			}
		}
	}
	return greenPx >= sb.MinPixels
}

func meanRGB(img *image.RGBA, roi contract.Rect) (float64, float64, float64) {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0, 0, 0
	}
	var sumR, sumG, sumB float64
	var cnt int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			sumR += float64(img.Pix[p])
			sumG += float64(img.Pix[p+1])
			sumB += float64(img.Pix[p+2])
			cnt++
		}
	}
	d := float64(cnt)
	return sumR / d, sumG / d, sumB / d
}

func countGoldClaimPixels(img *image.RGBA, roi contract.Rect, bMin uint8) int {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var cnt int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= 180 && img.Pix[p+1] >= 165 && img.Pix[p+2] >= bMin {
				cnt++
			}
		}
	}
	return cnt
}
