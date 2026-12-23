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
	step := lay.Match.StepDetector
	panelDark := vision.MeanLuma(img, contract.RectFromArray(step.PanelDarkROI))
	isMatchPanel := step.PanelDarkMeanMax <= 0 || panelDark <= step.PanelDarkMeanMax
	if isMatchPanel {
		row0 := vision.MeanLuma(img, contract.RectFromArray(step.Row0LabelROI))
		row2 := vision.MeanLuma(img, contract.RectFromArray(step.Row2LabelROI))
		if row0 >= step.Row0MeanMin {
			if row2 >= step.Row2MixMeanMin {
				return StateMatchStepMix
			}
			return StateMatchStepBeans
		}
	}
	if _, ok := DetectFoamGoldBandCenter(img, lay); ok {
		return StateMatchQTEFoam
	}
	if MeasureHeatRedRatio(img, lay) > 0.05 {
		return StateMatchQTEHeat
	}
	if IsLobbyDaily(img, lay) {
		return StateLobbyDaily
	}
	return StateUnknown
}

func isSettlementScreen(img *image.RGBA, lay UILayout) bool {
	sd := lay.Match.SettlementDetector
	mr, mg, mb := meanRGB(img, contract.RectFromArray(sd.GoldClaimROI))
	skipMean := vision.MeanLuma(img, contract.RectFromArray(sd.SkipBtnROI))
	return mr >= sd.GoldRMin && mg >= sd.GoldGMin && mb >= sd.GoldBMin &&
		(sd.SkipMeanMax <= 0 || skipMean <= sd.SkipMeanMax)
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

// IsLobbyDaily identifies the coffeehouse daily lobby by verifying bright unlocked stage cards
// and a golden bottom-right start button while excluding dark active-match panels.
func IsLobbyDaily(img *image.RGBA, lay UILayout) bool {
	if img == nil {
		return false
	}
	lb := lay.Lobby
	startPt, ok := lb.Points["daily_start"]
	if !ok {
		return false
	}
	goldROI := contract.Rect{X: startPt[0] - 75, Y: startPt[1] - 18, W: 150, H: 36}
	if countGoldClaimPixels(img, goldROI, 180, 165, 115) < 120 {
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

// IsNextButtonActive checks whether the green Serve/Next button is illuminated and clickable.
func IsNextButtonActive(img *image.RGBA, lay UILayout) bool {
	nb := lay.Match.NextButton
	if nb.ActiveROI[2] <= 0 || nb.ActiveROI[3] <= 0 || nb.ActiveGreenMaxMin <= 0 {
		return true
	}
	b := img.Bounds()
	x0, y0 := max(nb.ActiveROI[0], 0), max(nb.ActiveROI[1], 0)
	x1, y1 := min(nb.ActiveROI[0]+nb.ActiveROI[2], b.Dx()), min(nb.ActiveROI[1]+nb.ActiveROI[3], b.Dy())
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

// AnalyzeTiles matches the order-strip slots against the active step's ingredient tiles
// using exact 3-channel RGB zero-mean unit-norm NCC (mirroring e752432 match_order_self_template).
func AnalyzeTiles(img *image.RGBA, lay UILayout, isMixStep bool) []TileObservation {
	grid := lay.Match.TileGrid
	tileCount := grid.StepTileCounts.Beans
	if isMixStep {
		tileCount = grid.StepTileCounts.Mix
	}
	cols := max(grid.Cols, 1)
	scale := lay.Match.SelfTemplateScale
	if scale <= 0 {
		scale = 0.25
	}
	rw := max(int(math.Round(float64(lay.Match.TemplateResizeWH[0])*scale)), 6)
	rh := max(int(math.Round(float64(lay.Match.TemplateResizeWH[1])*scale)), 6)
	trim := 0
	if lay.Match.TemplateTrimPx > 0 {
		trim = max(int(math.Round(float64(lay.Match.TemplateTrimPx)*scale)), 1)
	}
	kh := max(rh-2*trim, 4)
	kw := max(rw-2*trim, 4)

	stripRect := contract.RectFromArray(lay.Match.OrderStripROI)
	stripRaw := vision.CropRGBA(img, stripRect)
	swStrip := max(int(math.Round(float64(stripRect.W)*scale)), kw)
	shStrip := max(int(math.Round(float64(stripRect.H)*scale)), kh)
	stripSmall := vision.ResizeRGBA(stripRaw, swStrip, shStrip)

	startSlot := 0
	if isMixStep {
		startSlot = 1
	}
	slotCount := max(lay.Match.OrderSlotCount, 4)
	strideX := lay.Match.OrderSlotStrideX * scale
	searchOff := int(math.Round(float64(lay.Match.OrderSlotHSVBoxXYWH[0])*scale)) - 4
	if searchOff < 0 {
		searchOff = 0
	}
	searchW := max(int(math.Round(float64(lay.Match.OrderSlotStrideX)*scale*0.6)), 6)

	// Build normalized 3-channel RGB templates for every ingredient tile.
	type rgbVec struct {
		data  []float32
		valid bool
	}
	tpls := make([]rgbVec, tileCount)
	centers := make([]contract.Point, tileCount)
	for idx := range tileCount {
		r := idx / cols
		c := idx % cols
		cx := int(math.Round(grid.OriginXY[0] + float64(c)*grid.StepXY[0]))
		cy := int(math.Round(grid.OriginXY[1] + float64(r)*grid.StepXY[1]))
		centers[idx] = contract.Point{X: cx, Y: cy}
		tileROI := contract.Rect{
			X: cx - grid.HalfSizeXY[0],
			Y: cy - grid.HalfSizeXY[1],
			W: grid.HalfSizeXY[0] * 2,
			H: grid.HalfSizeXY[1] * 2,
		}
		resized := vision.ResizeRGBA(vision.CropRGBA(img, tileROI), rw, rh)
		cropped := vision.CropRGBA(resized, contract.Rect{X: trim, Y: trim, W: kw, H: kh})
		vec, ok := normalizeRGBVec(cropped, kw, kh)
		tpls[idx] = rgbVec{data: vec, valid: ok}
	}

	nxMax := max(swStrip-kw+1, 0)
	nyMax := max(shStrip-kh+1, 0)
	slotScores := make([][]float64, slotCount)
	for s := range slotCount {
		slotScores[s] = make([]float64, tileCount)
	}
	for s := startSlot; s < slotCount; s++ {
		x0 := max(int(math.Round(float64(s)*strideX)), 0)
		x1 := min(int(math.Round(float64(s)*strideX))+searchW, nxMax)
		if s == 0 && searchOff >= 0 {
			x0 = 0
		}
		if x1 <= x0 {
			x1 = min(x0+1, nxMax)
		}
		for y := range nyMax {
			for x := x0; x < x1; x++ {
				pVec, ok := normalizeRGBPatch(stripSmall, x, y, kw, kh)
				if !ok {
					continue
				}
				for idx := range tileCount {
					if !tpls[idx].valid {
						continue
					}
					dot := dotF32(pVec, tpls[idx].data)
					if float64(dot) > slotScores[s][idx] {
						slotScores[s][idx] = float64(dot)
					}
				}
			}
		}
	}

	out := make([]TileObservation, tileCount)
	for idx := range tileCount {
		bestSlot, bestScore := -1, 0.0
		for s := startSlot; s < slotCount; s++ {
			if slotScores[s][idx] > bestScore {
				bestScore = slotScores[s][idx]
				bestSlot = s
			}
		}
		// Enforce slot-role separation on BEANS: primary beans (0..2) match slot 0, cups (3..5) match slots 1..3.
		if !isMixStep {
			if idx < grid.BeansPrimaryCount {
				bestSlot = 0
				bestScore = slotScores[0][idx]
			} else {
				bestSlot, bestScore = -1, 0.0
				for s := 1; s < slotCount; s++ {
					if slotScores[s][idx] > bestScore {
						bestScore = slotScores[s][idx]
						bestSlot = s
					}
				}
			}
		}
		out[idx] = TileObservation{
			Index:    idx,
			Center:   centers[idx],
			Selected: isTileSelected(img, centers[idx].X, centers[idx].Y, lay),
			BestSlot: bestSlot,
			Score:    bestScore,
		}
	}
	return out
}

func normalizeRGBVec(img *image.RGBA, w, h int) ([]float32, bool) {
	return normalizeRGBPatch(img, 0, 0, w, h)
}

func normalizeRGBPatch(img *image.RGBA, x0, y0, w, h int) ([]float32, bool) {
	dim := w * h * 3
	out := make([]float32, dim)
	var sum float64
	k := 0
	for y := y0; y < y0+h; y++ {
		off := y * img.Stride
		for x := x0; x < x0+w; x++ {
			p := off + x*4
			r, g, b := float64(img.Pix[p]), float64(img.Pix[p+1]), float64(img.Pix[p+2])
			out[k] = float32(r)
			out[k+1] = float32(g)
			out[k+2] = float32(b)
			sum += r + g + b
			k += 3
		}
	}
	mean := float32(sum / float64(dim))
	var normSq float64
	for i := range dim {
		v := out[i] - mean
		out[i] = v
		normSq += float64(v * v)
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

// PlanTileClicks decides the next click: enforces exact primary bean match in Step 0 (unselecting wrong primary),
// clicks required unselected tiles, and advances via Next button once satisfied.
func PlanTileClicks(tiles []TileObservation, lay UILayout, isMixStep bool) TileDecision {
	th := lay.Match.Thresholds
	primaryCount := lay.Match.TileGrid.BeansPrimaryCount

	if !isMixStep && len(tiles) >= primaryCount {
		bestPrimary := 0
		bestPrimaryScore := -1.0
		for i := range primaryCount {
			if tiles[i].Score > bestPrimaryScore {
				bestPrimaryScore = tiles[i].Score
				bestPrimary = i
			}
		}
		// Unselect any mistakenly selected wrong primary bean first.
		for i := range primaryCount {
			if i != bestPrimary && tiles[i].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
		if bestPrimaryScore >= th.BeansPrimary && !tiles[bestPrimary].Selected {
			return TileDecision{Kind: DecisionClickTile, TileIndex: bestPrimary, ClickXY: tiles[bestPrimary].Center, Score: bestPrimaryScore}
		}
		for i := primaryCount; i < len(tiles); i++ {
			if tiles[i].Score >= th.BeansSecondary && !tiles[i].Selected {
				return TileDecision{Kind: DecisionClickTile, TileIndex: i, ClickXY: tiles[i].Center, Score: tiles[i].Score}
			}
		}
	} else {
		for i := range tiles {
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

func countGoldClaimPixels(img *image.RGBA, roi contract.Rect, rMin, gMin, bMin uint8) int {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var cnt int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= rMin && img.Pix[p+1] >= gMin && img.Pix[p+2] >= bMin {
				cnt++
			}
		}
	}
	return cnt
}
