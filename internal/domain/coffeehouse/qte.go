package coffeehouse

import (
	"image"
	"math"
	"strings"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// DetectHeatMarkY 在 mark_search_roi [880,183,93,354] 中查找「精确火候」暗底白字刻度标中心 Y（14_coffee_stage5.png 实测 y≈299）。
func DetectHeatMarkY(img *image.RGBA, lay UILayout) (float64, bool) {
	if img == nil {
		return 0, false
	}
	roi := contract.RectFromArray(lay.Match.QTE.Heat.MarkSearchROI)
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0, false
	}
	var sumY float64
	var rows int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		var dark, white int
		for x := x0; x < x1; x++ {
			p := off + x*4
			luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
			if luma <= 55 {
				dark++
			} else if luma >= 180 {
				white++
			}
		}
		if dark >= 20 && white >= 8 {
			sumY += float64(y)
			rows++
		}
	}
	if rows < 4 {
		return 0, false
	}
	return sumY / float64(rows), true
}

// DetectHeatRedTopY 扫描火候竖条最高红色前沿 Y 坐标，用于对齐「精确火候」目标刻度松手。
func DetectHeatRedTopY(img *image.RGBA, lay UILayout) (float64, bool) {
	if img == nil {
		return 0, false
	}
	b := img.Bounds()
	x0 := max(lay.Match.QTE.Heat.BarXSlice[0], 0)
	x1 := min(lay.Match.QTE.Heat.BarXSlice[1], b.Dx())
	y0, y1 := max(185, 0), min(525, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0, false
	}
	redMin := uint8(lay.Match.QTE.Heat.ReleaseRedMin)
	width := x1 - x0
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		red := 0
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= redMin && img.Pix[p] > img.Pix[p+1]+35 {
				red++
			}
		}
		if red*5 >= width*2 {
			return float64(y), true
		}
	}
	return 0, false
}

// ShouldReleaseHeat 判断火候红条前沿是否已升至「精确火候」释放区（考虑松手延迟提前 leadPx）。
func ShouldReleaseHeat(img *image.RGBA, lay UILayout, goalY float64, hasGoal bool) (bool, float64) {
	ratio := MeasureHeatRedRatio(img, lay)
	if hasGoal {
		leadPx := 12.0
		if len(lay.Match.QTE.Heat.ReleaseYOffsets) > 0 && lay.Match.QTE.Heat.ReleaseYOffsets[0] > 0 {
			leadPx = float64(lay.Match.QTE.Heat.ReleaseYOffsets[0])
		}
		if topY, okTop := DetectHeatRedTopY(img, lay); okTop && topY <= goalY+leadPx {
			return true, ratio
		}
	}
	return ratio >= lay.Match.QTE.Heat.ReleaseRatioMin, ratio
}

// MeasureHeatRedRatio measures the fraction of vertical pixels in heat.bar_x_slice exceeding release_red_min.
func MeasureHeatRedRatio(img *image.RGBA, lay UILayout) float64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0 := max(lay.Match.QTE.Heat.BarXSlice[0], 0)
	x1 := min(lay.Match.QTE.Heat.BarXSlice[1], b.Dx())
	y0 := max(185, 0)
	y1 := min(525, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	redMin := uint8(lay.Match.QTE.Heat.ReleaseRedMin)
	var redCnt, total int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= redMin && img.Pix[p] > img.Pix[p+1]+35 {
				redCnt++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(redCnt) / float64(total)
}

// DetectFoamGoldBandCenter 在 foam.bar_roi 竖条内定位奶泡 QTE 金色目标带中点 Y，
// 同时过滤左侧宽幅奶金弹窗确认钮（x=730..820 横向大面积高亮）与无暗底竖槽的背景误检。
func DetectFoamGoldBandCenter(img *image.RGBA, lay UILayout) (float64, bool) {
	if img == nil {
		return 0, false
	}
	f := lay.Match.QTE.Foam
	roi := contract.RectFromArray(f.BarROI)
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0, false
	}
	var sumY float64
	var rows, darkTrackRows int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		goldInRow, darkInRow := 0, 0
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			if r >= f.GoldRMin && g >= f.GoldGMin && bl <= f.GoldBMax && r > bl+25 {
				goldInRow++
			}
			if (299*r+587*g+114*bl)/1000 <= 70 {
				darkInRow++
			}
		}
		if darkInRow*2 >= (x1 - x0) {
			darkTrackRows++
		}
		if goldInRow*2 >= (x1-x0) && !isWideModalButtonRow(img, y, x0) {
			sumY += float64(y)
			rows++
		}
	}
	if rows < f.GoldBandMinPx || rows > f.GoldBandMaxPx || darkTrackRows < 60 {
		return 0, false
	}
	return sumY / float64(rows), true
}

func isWideModalButtonRow(img *image.RGBA, y, barX0 int) bool {
	lx0 := max(barX0-125, 0)
	lx1 := max(barX0-35, lx0)
	if lx1 <= lx0 {
		return false
	}
	off := y * img.Stride
	warm, total := 0, 0
	for x := lx0; x < lx1; x += 2 {
		p := off + x*4
		r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
		if r >= 175 && g >= 145 && bl <= 205 && r > bl+15 {
			warm++
		}
		total++
	}
	return total > 0 && warm*2 >= total
}

// DetectFoamArrowY estimates the moving indicator arrow Y in foam.arrow_search_roi by brightest horizontal row.
func DetectFoamArrowY(img *image.RGBA, lay UILayout) (float64, bool) {
	if img == nil {
		return 0, false
	}
	roi := contract.RectFromArray(lay.Match.QTE.Foam.ArrowSearchROI)
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0, false
	}
	bestY := -1
	bestBright := 0
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		bright := 0
		for x := x0; x < x1; x++ {
			p := off + x*4
			luma := (int(img.Pix[p]) + int(img.Pix[p+1]) + int(img.Pix[p+2])) / 3
			if luma >= 210 {
				bright++
			}
		}
		if bright > bestBright {
			bestBright = bright
			bestY = y
		}
	}
	if bestBright < 5 {
		return 0, false
	}
	return float64(bestY), true
}

// ShouldTriggerFoamSpace predicts next-frame arrow position with clipped velocity lead.
func ShouldTriggerFoamSpace(goldY, curArrowY, prevArrowY float64, hasPrev bool, lay UILayout) bool {
	f := lay.Match.QTE.Foam
	vel := 0.0
	if hasPrev {
		vel = curArrowY - prevArrowY
		if vel > f.SpeedClipPx {
			vel = f.SpeedClipPx
		} else if vel < -f.SpeedClipPx {
			vel = -f.SpeedClipPx
		}
	}
	predicted := curArrowY + vel*f.LeadFactor
	return math.Abs(predicted-goldY) <= f.TriggerTolerancePx
}

func hasRedSettlementCost(img *image.RGBA, lay UILayout) bool {
	g := lay.Match.Guards
	roi := contract.RectFromArray(g.SettlementCostRedROI)
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var redPx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if int(img.Pix[p]) >= g.RedChannelMin && int(img.Pix[p+1]) <= g.GreenChannelMax {
				redPx++
			}
		}
	}
	return redPx >= g.RedMinPixels
}

// MatchAction implements SP_Coffee_MatchLoop CustomAction.
type MatchAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewMatchAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *MatchAction {
	return &MatchAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*MatchAction)(nil)

type matchOrderState struct {
	hasBaseline    bool
	avatarFP       [128]uint8
	slot0FP        [128]uint8
	lastMask       [4]bool
	steadyFrames   int
	steadyWaitAt   time.Time
	beanSlot       int
	cupSlot        int
	step1Templates []CachedTileTemplate
	totalOccupied  int
	orderSpan      *platform.PerfSpan
}

// RefineMatchDecision 在原始选格决策上执行多单安全守卫：
//   - 当存在当前步骤占用的订单槽位但命中数为 0（或 Step 1 未选定任何咖啡豆）时，严禁点击「下一步」出餐；
//   - 当同一格连续误点/卡死（sameTileStreak >= 3 或 stepTileClicks >= 6）时，触发重置按钮 (↺) 而不强行出餐。
func RefineMatchDecision(st State, lay UILayout, analysis TileAnalysisResult, dec TileDecision, orderCtx *OrderContext, stepTileClicks, sameTileStreak int) (TileDecision, int, int) {
	selectedCnt, matchedCnt := 0, 0
	th := lay.Match.Thresholds
	primaryCount := lay.Match.TileGrid.BeansPrimaryCount
	for _, t := range analysis.Tiles {
		if t.Selected {
			selectedCnt++
		}
		minScore := th.MixItem
		if st == StateMatchStepBeans {
			if t.Index < primaryCount {
				minScore = th.BeansPrimary
			} else {
				minScore = th.BeansSecondary
			}
		}
		if t.BestSlot >= 0 && t.Score >= minScore {
			matchedCnt++
		}
	}
	stepOccupied := 0
	for s, occ := range analysis.OccupiedMask {
		if !occ {
			continue
		}
		if st == StateMatchStepBeans {
			if s == 0 || (orderCtx != nil && s == orderCtx.CupSlot) {
				stepOccupied++
			}
		} else {
			if s == 0 || (orderCtx != nil && (s == orderCtx.BeanSlot || s == orderCtx.CupSlot)) {
				continue
			}
			stepOccupied++
		}
	}
	if dec.Kind == DecisionClickTile && (stepTileClicks >= 6 || sameTileStreak >= 3) {
		return TileDecision{Kind: DecisionResetOrder, TileIndex: -1}, selectedCnt, matchedCnt
	}
	if dec.Kind == DecisionServeNext {
		if stepOccupied > 0 && matchedCnt == 0 {
			return TileDecision{Kind: DecisionWait, TileIndex: -1}, selectedCnt, matchedCnt
		}
		if st == StateMatchStepBeans && len(analysis.OccupiedMask) > 0 && analysis.OccupiedMask[0] {
			beanSelected := false
			for i := 0; i < min(3, len(analysis.Tiles)); i++ {
				if analysis.Tiles[i].Selected {
					beanSelected = true
					break
				}
			}
			if !beanSelected {
				return TileDecision{Kind: DecisionWait, TileIndex: -1}, selectedCnt, matchedCnt
			}
		}
	}
	return dec, selectedCnt, matchedCnt
}

func (a *MatchAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	params := DefaultSessionParams()
	if arg != nil {
		_ = sess.DecodeActionParams(arg, &params)
	}
	if params.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("coffeehouse", "layout_error", map[string]any{"err": err.Error()})
		return false
	}

	if params.FreeTimeRefill == "" {
		params.FreeTimeRefill = "none"
	}
	runsTarget := max(params.Runs, 1)
	a.diag.Emit("coffeehouse", "match_started", map[string]any{
		"mode":             params.Mode,
		"stage_index":      params.StageIndex,
		"runs_target":      runsTarget,
		"claim_rewards":    params.ClaimRewards,
		"free_time_refill": params.FreeTimeRefill,
	})
	completed := 0
	enteredMatch := false
	lastLoggedState := State("")
	prevStep := StateUnknown
	unknownStreak := 0
	lobbyRetries := 0
	stepTileClicks := 0
	lastClickedTile := -1
	sameTileStreak := 0
	nextWaitStreak := 0
	emptyWaitStreak := 0
	ord := &matchOrderState{beanSlot: 0, cupSlot: -1}
	deadline := time.Now().Add(time.Duration(runsTarget*220) * time.Second)
	var prevFoamY float64
	var hasPrevFoam bool

	defer func() {
		if ord.orderSpan != nil {
			ord.orderSpan.End("aborted")
			ord.orderSpan = nil
		}
	}()

	for time.Now().Before(deadline) {
		if sess.Stopping() {
			return true
		}
		frameSpan := platform.StartPerfSpan(a.diag, "coffee.frame")
		capStart := time.Now()
		img, capErr := sess.Capture()
		frameSpan.AddCapture(time.Since(capStart))
		if capErr != nil {
			frameSpan.End("capture_error")
			return false
		}
		st := ClassifyState(img, lay)
		if st != lastLoggedState {
			a.diag.Emit("coffeehouse", "state_changed", map[string]any{
				"from":          lastLoggedState,
				"to":            st,
				"completed":     completed,
				"entered_match": enteredMatch,
			})
			lastLoggedState = st
		}
		switch st {
		case StateLobbyDaily:
			hasPrevFoam = false
			prevStep = StateUnknown
			unknownStreak = 0
			*ord = matchOrderState{beanSlot: 0, cupSlot: -1}
			if done, ok := a.handleLobbyState(sess, img, lay, params, completed, runsTarget, &lobbyRetries); done {
				frameSpan.End("lobby_done")
				return ok
			}
			frameSpan.End("lobby")

		case StateMatchStepBeans, StateMatchStepMix:
			hasPrevFoam = false
			enteredMatch = true
			unknownStreak = 0
			lobbyRetries = 0
			a.handleMatchStep(sess, img, lay, st, &prevStep, &stepTileClicks, &lastClickedTile, &sameTileStreak, &nextWaitStreak, &emptyWaitStreak, ord)
			frameSpan.End(string(st))

		case StateMatchQTEHeat:
			enteredMatch = true
			prevStep = StateUnknown
			unknownStreak = 0
			a.runHeatQTE(sess, img, lay)
			frameSpan.End("qte_heat")

		case StateMatchQTEFoam:
			enteredMatch = true
			prevStep = StateUnknown
			unknownStreak = 0
			goldY, okG := DetectFoamGoldBandCenter(img, lay)
			arrowY, okA := DetectFoamArrowY(img, lay)
			if okG && okA && ShouldTriggerFoamSpace(goldY, arrowY, prevFoamY, hasPrevFoam, lay) {
				_ = a.bus.TapKey(sess, lay.Match.QTE.Foam.KeyVK, 40)
				a.diag.Emit("coffeehouse", "qte_foam_tap", map[string]any{
					"gold_y":  goldY,
					"arrow_y": arrowY,
				})
				hasPrevFoam = false
				_ = sess.SleepInterruptible(160 * time.Millisecond)
			} else {
				if okA {
					prevFoamY = arrowY
					hasPrevFoam = true
				}
				_ = sess.SleepInterruptible(18 * time.Millisecond)
			}
			frameSpan.End("qte_foam")

		case StateSettlementReward:
			if ord.orderSpan != nil {
				ord.orderSpan.End("settlement")
				ord.orderSpan = nil
			}
			*ord = matchOrderState{beanSlot: 0, cupSlot: -1}
			prevStep = StateUnknown
			unknownStreak = 0
			redCost := hasRedSettlementCost(img, lay)
			threeBtn := IsThreeButtonSettlement(img, lay)
			claimKey, skipKey := "settlement_single_claim", "settlement_single_skip"
			if threeBtn {
				claimKey, skipKey = "settlement_claim", "settlement_skip_exit"
			}
			a.diag.Emit("coffeehouse", "settlement", map[string]any{
				"claim_rewards": params.ClaimRewards,
				"red_cost":      redCost,
				"three_button":  threeBtn,
				"completed":     completed + 1,
			})
			if params.ClaimRewards && !redCost {
				if pt, ok := buttonPoint(lay.Match.Buttons, claimKey); ok {
					_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
					_ = sess.SleepInterruptible(1500 * time.Millisecond)
				}
				if pt, ok := buttonPoint(lay.Match.Buttons, skipKey); ok {
					_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
				}
			} else if pt, ok := buttonPoint(lay.Match.Buttons, skipKey); ok {
				_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
			}
			completed++
			frameSpan.End("settlement")
			_ = sess.SleepInterruptible(3000 * time.Millisecond)

		case StateRefillGuard:
			prevStep = StateUnknown
			unknownStreak = 0
			if a.handleRefillGuard(sess, img, lay, params.FreeTimeRefill) {
				frameSpan.End("refill_cancelled")
				return completed > 0
			}
			frameSpan.End("refill_confirmed")

		case StateMatchEndConfirm:
			prevStep = StateUnknown
			unknownStreak = 0
			_ = a.bus.ClickRef(sess, 524, 428, contract.AnchorCenter, false)
			a.diag.Emit("coffeehouse", "exit_confirm_cancelled", map[string]any{"x": 524, "y": 428})
			_ = sess.SleepInterruptible(350 * time.Millisecond)
			frameSpan.End("exit_confirm_cancelled")

		default:
			prevStep = StateUnknown
			if a.handleUnknownState(sess, img, lay, enteredMatch, params.FreeTimeRefill, &unknownStreak) {
				frameSpan.End("refill_cancelled")
				return completed > 0
			}
			frameSpan.End("unknown")
		}
	}
	a.diag.Emit("coffeehouse", "runs_finished", map[string]any{"completed": completed, "target": runsTarget})
	return completed > 0
}

func (a *MatchAction) runHeatQTE(sess *platform.Session, initImg *image.RGBA, lay UILayout) {
	goalY, hasGoal := DetectHeatMarkY(initImg, lay)
	timeout := time.Duration(max(lay.Match.QTE.Heat.HoldTimeoutS, 2.5) * float64(time.Second))
	holdPt, okBtn := buttonPoint(lay.Match.Buttons, "heat_hold_xy")
	if !okBtn {
		holdPt = contract.Point{X: 1116, Y: 560}
	}

	// 优先尝试 Space 蓄力；若 220ms 后红条仍未升起（如火候控制仅响应鼠标长按），自动切换为长按右下「火候控制」按钮。
	mode := "space"
	_ = sess.KeyDown(lay.Match.QTE.Heat.KeyVK)
	spaceDown := true
	defer func() {
		if spaceDown {
			_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
		}
	}()

	start := time.Now()
	for time.Since(start) < timeout && !sess.Stopping() {
		_ = sess.SleepInterruptible(20 * time.Millisecond)
		cur, err := sess.Capture()
		if err != nil {
			break
		}
		if !hasGoal {
			goalY, hasGoal = DetectHeatMarkY(cur, lay)
		}
		if done, ratio := ShouldReleaseHeat(cur, lay, goalY, hasGoal); done || !IsHeatQTEActive(cur, lay) {
			a.diag.Emit("coffeehouse", "qte_heat_release", map[string]any{
				"mode":      mode,
				"red_ratio": ratio,
				"goal_y":    goalY,
				"hold_ms":   time.Since(start).Milliseconds(),
			})
			_ = sess.SleepInterruptible(160 * time.Millisecond)
			return
		}
		if spaceDown && time.Since(start) >= 220*time.Millisecond && MeasureHeatRedRatio(cur, lay) <= 0.02 {
			_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
			spaceDown = false
			mode = "mouse_hold"
			mouseStart := time.Now()
			_ = a.bus.WithForegroundLease(sess, func() error {
				if bErr := a.bus.BeginHoldMouseRef(sess, holdPt.X, holdPt.Y, contract.AnchorCenter, platform.MouseLeft); bErr != nil {
					return bErr
				}
				defer func() { _ = a.bus.EndHoldMouseRef(sess, platform.MouseLeft) }()
				for time.Since(start) < timeout && !sess.Stopping() {
					_ = sess.SleepInterruptible(20 * time.Millisecond)
					mImg, mErr := sess.Capture()
					if mErr != nil {
						return mErr
					}
					if !hasGoal {
						goalY, hasGoal = DetectHeatMarkY(mImg, lay)
					}
					if done, ratio := ShouldReleaseHeat(mImg, lay, goalY, hasGoal); done || !IsHeatQTEActive(mImg, lay) {
						a.diag.Emit("coffeehouse", "qte_heat_release", map[string]any{
							"mode":      mode,
							"red_ratio": ratio,
							"goal_y":    goalY,
							"hold_ms":   time.Since(mouseStart).Milliseconds(),
						})
						return nil
					}
				}
				return nil
			})
			_ = sess.SleepInterruptible(160 * time.Millisecond)
			return
		}
	}
}

func (a *MatchAction) handleMatchStep(
	sess *platform.Session,
	img *image.RGBA,
	lay UILayout,
	st State,
	prevStep *State,
	stepTileClicks, lastClickedTile, sameTileStreak, nextWaitStreak, emptyWaitStreak *int,
	ord *matchOrderState,
) {
	if st != *prevStep {
		*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak, *emptyWaitStreak = 0, -1, 0, 0, 0
	}
	*prevStep = st

	// 仅在 Step 1（或直接从 Step 2 切入且尚无订单基线）执行切单 2 帧稳态门控，
	// 防止 Step 2 中背景雾气/手臂运动导致订单指纹漂移并丢失已记录的 cupSlot。
	if st == StateMatchStepBeans || !ord.hasBaseline {
		avFP, s0FP, occMask := OrderStripSignature(img, lay)
		if !ord.hasBaseline || !OrderFingerprintsClose(ord.avatarFP, avFP, ord.slot0FP, s0FP) {
			if ord.orderSpan != nil {
				ord.orderSpan.End("switched")
			}
			ord.hasBaseline = true
			ord.avatarFP = avFP
			ord.slot0FP = s0FP
			ord.lastMask = occMask
			ord.steadyFrames = 1
			ord.steadyWaitAt = time.Now()
			ord.beanSlot = 0
			ord.cupSlot = -1
			ord.totalOccupied = 0
			ord.orderSpan = platform.StartPerfSpan(a.diag, "coffee.order_total")
			_ = sess.SleepInterruptible(80 * time.Millisecond)
			return
		}
		if occMask != ord.lastMask || !occMask[0] {
			ord.lastMask = occMask
			ord.steadyFrames = 0
			if time.Since(ord.steadyWaitAt) < 600*time.Millisecond {
				_ = sess.SleepInterruptible(80 * time.Millisecond)
				return
			}
		} else if ord.steadyFrames < 2 {
			ord.steadyFrames++
			if ord.steadyFrames < 2 && time.Since(ord.steadyWaitAt) < 600*time.Millisecond {
				_ = sess.SleepInterruptible(80 * time.Millisecond)
				return
			}
		}
	}

	isMix := st == StateMatchStepMix
	orderCtx := &OrderContext{
		BeanSlot:       ord.beanSlot,
		CupSlot:        ord.cupSlot,
		Step1Templates: ord.step1Templates,
	}
	analysis := AnalyzeTilesWithOrder(img, lay, isMix, orderCtx)
	ord.totalOccupied = max(ord.totalOccupied, analysis.OccupiedCount)
	if !isMix {
		if len(analysis.Step1Templates) > 0 {
			ord.step1Templates = analysis.Step1Templates
		}
		if analysis.CupSlot >= 1 {
			ord.cupSlot = analysis.CupSlot
		}
	}

	rawDec := PlanTileClicks(analysis.Tiles, lay, isMix)
	if rawDec.Kind == DecisionClickTile {
		if rawDec.TileIndex == *lastClickedTile {
			*sameTileStreak++
		} else {
			*lastClickedTile, *sameTileStreak = rawDec.TileIndex, 1
		}
	}
	dec, selectedCnt, matchedCnt := RefineMatchDecision(st, lay, analysis, rawDec, orderCtx, *stepTileClicks, *sameTileStreak)
	nextActive := IsNextButtonActive(img, lay)
	a.diag.Emit("coffeehouse", "step_decision", map[string]any{
		"step":             st,
		"decision":         dec.Kind,
		"tile_index":       dec.TileIndex,
		"score":            dec.Score,
		"selected_tiles":   selectedCnt,
		"matched_tiles":    matchedCnt,
		"occupied_slots":   analysis.OccupiedCount,
		"cup_slot":         ord.cupSlot,
		"step_clicks":      *stepTileClicks,
		"same_tile_streak": *sameTileStreak,
		"next_active":      nextActive,
	})

	if dec.Kind == DecisionWait {
		*emptyWaitStreak++
		if *emptyWaitStreak >= 4 && selectedCnt > 0 {
			undoPt := FindResetUndoPoint(img, lay, ord.totalOccupied)
			_ = a.bus.ClickRef(sess, undoPt.X, undoPt.Y, contract.AnchorCenter, false)
			a.diag.Emit("coffeehouse", "reset_undo_clicked", map[string]any{"x": undoPt.X, "y": undoPt.Y, "reason": "zero_match_recovery"})
			*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak, *emptyWaitStreak = 0, -1, 0, 0, 0
			_ = sess.SleepInterruptible(250 * time.Millisecond)
			return
		}
		if st == StateMatchStepMix && *emptyWaitStreak >= 4 && selectedCnt == 0 && matchedCnt == 0 && nextActive {
			dec = TileDecision{
				Kind:      DecisionServeNext,
				TileIndex: -1,
				ClickXY:   contract.Point{X: lay.Match.NextButton.ClickXY[0], Y: lay.Match.NextButton.ClickXY[1]},
			}
			a.diag.Emit("coffeehouse", "serve_implicit_zero_mix", map[string]any{"occupied_slots": analysis.OccupiedCount})
			*emptyWaitStreak = 0
		} else {
			_ = sess.SleepInterruptible(120 * time.Millisecond)
			return
		}
	}
	*emptyWaitStreak = 0

	if dec.Kind == DecisionResetOrder {
		undoPt := FindResetUndoPoint(img, lay, ord.totalOccupied)
		_ = a.bus.ClickRef(sess, undoPt.X, undoPt.Y, contract.AnchorCenter, false)
		a.diag.Emit("coffeehouse", "reset_undo_clicked", map[string]any{"x": undoPt.X, "y": undoPt.Y, "reason": "stuck_tile_streak"})
		*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak = 0, -1, 0, 0
		_ = sess.SleepInterruptible(250 * time.Millisecond)
		return
	}

	if dec.Kind == DecisionServeNext && !nextActive {
		*nextWaitStreak++
		if st != StateMatchStepMix || *nextWaitStreak < 3 {
			_ = sess.SleepInterruptible(140 * time.Millisecond)
			return
		}
	}
	_ = a.bus.ClickRef(sess, dec.ClickXY.X, dec.ClickXY.Y, contract.AnchorCenter, false)
	if dec.Kind == DecisionServeNext {
		*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak = 0, -1, 0, 0
		if st == StateMatchStepBeans {
			_ = sess.SleepInterruptible(350 * time.Millisecond)
		} else {
			if ord.orderSpan != nil {
				ord.orderSpan.End("served")
				ord.orderSpan = nil
			}
			ord.hasBaseline = false
			_ = sess.SleepInterruptible(350 * time.Millisecond)
		}
		return
	}
	*stepTileClicks++
	*nextWaitStreak = 0
	_ = sess.SleepInterruptible(140 * time.Millisecond)
}

func (a *MatchAction) handleLobbyState(
	sess *platform.Session,
	img *image.RGBA,
	lay UILayout,
	params SessionParams,
	completed, runsTarget int,
	lobbyRetries *int,
) (bool, bool) {
	if completed >= runsTarget {
		a.diag.Emit("coffeehouse", "runs_finished", map[string]any{"completed": completed, "target": runsTarget})
		return true, true
	}
	if *lobbyRetries >= 4 {
		a.diag.Emit("coffeehouse", "lobby_start_retries_exhausted", map[string]any{"completed": completed})
		return true, completed > 0
	}
	*lobbyRetries++
	if params.Mode == ModePeak {
		if pt, ok := lay.Lobby.Points["tab_peak"]; ok {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorLeft, false)
			_ = sess.SleepInterruptible(500 * time.Millisecond)
		}
		if pt, ok := lay.Lobby.Points["peak_start"]; ok {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(2200 * time.Millisecond)
		}
		return false, false
	}
	stageIdx := params.StageIndex
	if params.AutoMaxStage || stageIdx < 0 {
		stageIdx = DetectHighestUnlockedStage(img, lay)
		a.diag.Emit("coffeehouse", "auto_max_stage", map[string]any{"stage_index": stageIdx, "stage_number": stageIdx + 1})
	}
	stageIdx = min(max(stageIdx, 0), max(lay.Lobby.StageCount-1, 0))
	if lay.Lobby.StageCardX > 0 && lay.Lobby.StageCardDY > 0 && !IsStageSelected(img, lay, stageIdx) {
		sx := int(math.Round(lay.Lobby.StageCardX))
		sy := int(math.Round(lay.Lobby.StageCardY0 + float64(stageIdx)*lay.Lobby.StageCardDY))
		_ = a.bus.ClickRef(sess, sx, sy, contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(550 * time.Millisecond)
		return false, false
	}
	if pt, ok := lay.Lobby.Points["daily_start"]; ok {
		_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(2500 * time.Millisecond)
	}
	return false, false
}

// ResolveRefillAction 校验空闲行程补充策略与说明行 OCR 文本：
// 仅当策略为 schedule_item 且命中「行程计划表」且不含任何晶体/付费/已满警示词时返回 "confirm"，其余一律返回 "cancel"。
func ResolveRefillAction(policy, descOCR string) string {
	if strings.TrimSpace(strings.ToLower(policy)) != "schedule_item" {
		return "cancel"
	}
	if _, redline := platform.DetectSafetyRedlineText(descOCR, false); redline {
		return "cancel"
	}
	if _, blocked := vision.ContainsAnyNormalized(descOCR, platform.AllLocaleTerms("refill.blocked_currency")); blocked {
		return "cancel"
	}
	if _, full := vision.ContainsAnyNormalized(descOCR, platform.AllLocaleTerms("refill.already_full")); full {
		return "cancel"
	}
	if _, hasItem := vision.ContainsAnyNormalized(descOCR, platform.AllLocaleTerms("refill.schedule_item")); hasItem {
		return "confirm"
	}
	return "cancel"
}

// handleRefillGuard 处理「空闲行程补充」弹窗（14d_freetime_refill_modal.png 实证坐标）；返回 true 表示已取消并应安全退出本轮。
func (a *MatchAction) handleRefillGuard(sess *platform.Session, img *image.RGBA, lay UILayout, policy string) bool {
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	title, _ := eng.OCRText(img, contract.Rect{X: 310, Y: 175, W: 260, H: 80}, contract.AnchorCenter, false)
	if _, isRefill := eng.HasTerm(title, "refill.freetime_modal"); !isRefill {
		_ = sess.SleepInterruptible(250 * time.Millisecond)
		return false
	}

	cancelPt, okCancel := buttonPoint(lay.Match.Buttons, "refill_cancel")
	if !okCancel {
		cancelPt = contract.Point{X: 524, Y: 503}
	}
	cardPt, okCard := buttonPoint(lay.Match.Buttons, "refill_item_card")
	if !okCard {
		cardPt = contract.Point{X: 592, Y: 300}
	}
	confirmPt, okConfirm := buttonPoint(lay.Match.Buttons, "refill_confirm")
	if !okConfirm {
		confirmPt = contract.Point{X: 754, Y: 503}
	}

	descROI := contract.Rect{X: 460, Y: 360, W: 360, H: 48}
	desc, _ := eng.OCRText(img, descROI, contract.AnchorCenter, false)
	if ResolveRefillAction(policy, desc) == "confirm" {
		_ = a.bus.ClickRef(sess, cardPt.X, cardPt.Y, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(220 * time.Millisecond)
		recheckImg, err := sess.Capture()
		if err == nil {
			recheckDesc, _ := eng.OCRText(recheckImg, descROI, contract.AnchorCenter, false)
			if ResolveRefillAction(policy, recheckDesc) == "confirm" {
				_ = a.bus.ClickRef(sess, confirmPt.X, confirmPt.Y, contract.AnchorCenter, false)
				a.diag.Emit("coffeehouse", "refill_used_schedule_item", map[string]any{"ocr": recheckDesc})
				_ = sess.SleepInterruptible(800 * time.Millisecond)
				return false
			}
			desc = recheckDesc
		}
	}

	_ = a.bus.ClickRef(sess, cancelPt.X, cancelPt.Y, contract.AnchorCenter, false)
	a.diag.Emit("coffeehouse", "refill_cancelled", map[string]any{"policy": policy, "ocr": desc})
	_ = sess.SleepInterruptible(450 * time.Millisecond)
	return true
}

func (a *MatchAction) handleUnknownState(sess *platform.Session, img *image.RGBA, lay UILayout, enteredMatch bool, freeTimeRefill string, unknownStreak *int) bool {
	if enteredMatch || *unknownStreak >= 4 {
		*unknownStreak++
		if *unknownStreak >= 4 {
			eng := vision.NewEngine(sess, a.paths.ActiveLocale())
			refillHdr, _ := eng.OCRText(img, contract.Rect{X: 310, Y: 175, W: 260, H: 80}, contract.AnchorCenter, false)
			if _, isRefill := eng.HasTerm(refillHdr, "refill.freetime_modal"); isRefill {
				*unknownStreak = 0
				return a.handleRefillGuard(sess, img, lay, freeTimeRefill)
			}
		}
		if *unknownStreak >= 6 {
			eng := vision.NewEngine(sess, a.paths.ActiveLocale())
			hdr, _ := eng.OCRText(img, contract.Rect{X: 460, Y: 110, W: 360, H: 330}, contract.AnchorCenter, false)
			if _, failed := eng.HasTerm(hdr, "coffeehouse.business_failed"); failed {
				exitPt, okExit := buttonPoint(lay.Match.Buttons, "failed_exit")
				if !okExit {
					exitPt = contract.Point{X: 468, Y: 652}
				}
				a.diag.Emit("coffeehouse", "unknown_recovery", map[string]any{"action": "exit_failed_modal", "x": exitPt.X, "y": exitPt.Y, "ocr": hdr})
				_ = a.bus.ClickRef(sess, exitPt.X, exitPt.Y, contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(2500 * time.Millisecond)
				*unknownStreak = 0
				return false
			}
			if enteredMatch {
				if pt, ok := buttonPoint(lay.Match.Buttons, "rating_continue"); ok {
					a.diag.Emit("coffeehouse", "unknown_recovery", map[string]any{"action": "click_rating_continue"})
					_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
				}
			}
			*unknownStreak = 0
		}
		_ = sess.SleepInterruptible(300 * time.Millisecond)
		return false
	}
	*unknownStreak++
	_ = sess.SleepInterruptible(400 * time.Millisecond)
	return false
}

func buttonPoint(m map[string]any, key string) (contract.Point, bool) {
	raw, ok := m[key]
	if !ok {
		return contract.Point{}, false
	}
	arr, ok := raw.([]any)
	if !ok || len(arr) < 2 {
		return contract.Point{}, false
	}
	x, ok1 := arr[0].(float64)
	y, ok2 := arr[1].(float64)
	if !ok1 || !ok2 {
		return contract.Point{}, false
	}
	return contract.Point{X: int(math.Round(x)), Y: int(math.Round(y))}, true
}
