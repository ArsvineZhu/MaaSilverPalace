package coffeehouse

import (
	"image"
	"math"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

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

// DetectFoamGoldBandCenter finds the vertical midpoint of the gold target band in foam.bar_roi.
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
	var rows int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		goldInRow := 0
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			if r >= f.GoldRMin && g >= f.GoldGMin && bl <= f.GoldBMax && r > bl+25 {
				goldInRow++
			}
		}
		if goldInRow*2 >= (x1 - x0) {
			sumY += float64(y)
			rows++
		}
	}
	if rows < f.GoldBandMinPx || rows > f.GoldBandMaxPx {
		return 0, false
	}
	return sumY / float64(rows), true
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

	runsTarget := max(params.Runs, 1)
	a.diag.Emit("coffeehouse", "match_started", map[string]any{
		"mode":          params.Mode,
		"stage_index":   params.StageIndex,
		"runs_target":   runsTarget,
		"claim_rewards": params.ClaimRewards,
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
	deadline := time.Now().Add(time.Duration(runsTarget*180) * time.Second)
	var prevFoamY float64
	var hasPrevFoam bool
	holdingHeat := false
	heatStart := time.Time{}

	defer func() {
		if holdingHeat {
			_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
		}
	}()

	for time.Now().Before(deadline) {
		if sess.Stopping() {
			return true
		}
		img, capErr := sess.Capture()
		if capErr != nil {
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
			if holdingHeat {
				_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
				holdingHeat = false
			}
			hasPrevFoam = false
			prevStep = StateUnknown
			unknownStreak = 0
			if done, ok := a.handleLobbyState(sess, img, lay, params, completed, runsTarget, &lobbyRetries); done {
				return ok
			}

		case StateMatchStepBeans, StateMatchStepMix:
			if holdingHeat {
				_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
				holdingHeat = false
			}
			hasPrevFoam = false
			enteredMatch = true
			unknownStreak = 0
			lobbyRetries = 0
			a.handleMatchStep(sess, img, lay, st, &prevStep, &stepTileClicks, &lastClickedTile, &sameTileStreak, &nextWaitStreak)

		case StateMatchQTEHeat:
			enteredMatch = true
			prevStep = StateUnknown
			unknownStreak = 0
			ratio := MeasureHeatRedRatio(img, lay)
			switch {
			case !holdingHeat:
				_ = sess.KeyDown(lay.Match.QTE.Heat.KeyVK)
				holdingHeat = true
				heatStart = time.Now()
			case ratio >= lay.Match.QTE.Heat.ReleaseRatioMin || time.Since(heatStart).Seconds() >= lay.Match.QTE.Heat.HoldTimeoutS:
				_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
				a.diag.Emit("coffeehouse", "qte_heat_release", map[string]any{
					"red_ratio": ratio,
					"hold_ms":   time.Since(heatStart).Milliseconds(),
				})
				holdingHeat = false
				_ = sess.SleepInterruptible(140 * time.Millisecond)
			default:
				_ = sess.SleepInterruptible(20 * time.Millisecond)
			}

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

		case StateSettlementReward:
			if holdingHeat {
				_ = sess.KeyUp(lay.Match.QTE.Heat.KeyVK)
				holdingHeat = false
			}
			prevStep = StateUnknown
			unknownStreak = 0
			redCost := hasRedSettlementCost(img, lay)
			a.diag.Emit("coffeehouse", "settlement", map[string]any{
				"claim_rewards": params.ClaimRewards,
				"red_cost":      redCost,
				"completed":     completed + 1,
			})
			if params.ClaimRewards && !redCost {
				if pt, ok := buttonPoint(lay.Match.Buttons, "settlement_claim"); ok {
					_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
					_ = sess.SleepInterruptible(1500 * time.Millisecond)
				}
				if pt, ok := buttonPoint(lay.Match.Buttons, "settlement_skip_exit"); ok {
					_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
				}
			} else if pt, ok := buttonPoint(lay.Match.Buttons, "settlement_skip_exit"); ok {
				_ = a.bus.ClickRef(sess, pt.X, pt.Y, contract.AnchorCenter, false)
			}
			completed++
			_ = sess.SleepInterruptible(3000 * time.Millisecond)

		default:
			prevStep = StateUnknown
			a.handleUnknownState(sess, img, lay, enteredMatch, &unknownStreak)
		}
	}
	a.diag.Emit("coffeehouse", "runs_finished", map[string]any{"completed": completed, "target": runsTarget})
	return completed > 0
}

func (a *MatchAction) handleMatchStep(
	sess *platform.Session,
	img *image.RGBA,
	lay UILayout,
	st State,
	prevStep *State,
	stepTileClicks, lastClickedTile, sameTileStreak, nextWaitStreak *int,
) {
	if st != *prevStep {
		*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak = 0, -1, 0, 0
		if st == StateMatchStepBeans {
			*prevStep = st
			_ = sess.SleepInterruptible(220 * time.Millisecond)
			return
		}
	}
	*prevStep = st
	tiles := AnalyzeTiles(img, lay, st == StateMatchStepMix)
	dec := PlanTileClicks(tiles, lay, st == StateMatchStepMix)
	selectedCnt, matchedCnt := 0, 0
	for _, t := range tiles {
		if t.Selected {
			selectedCnt++
		}
		if t.BestSlot >= 0 {
			matchedCnt++
		}
	}
	if dec.Kind == DecisionClickTile {
		if dec.TileIndex == *lastClickedTile {
			*sameTileStreak++
		} else {
			*lastClickedTile, *sameTileStreak = dec.TileIndex, 1
		}
		if *stepTileClicks >= 6 || *sameTileStreak >= 3 {
			nxt := lay.Match.NextButton.ClickXY
			dec = TileDecision{Kind: DecisionServeNext, TileIndex: -1, ClickXY: contract.Point{X: nxt[0], Y: nxt[1]}}
		}
	}
	nextActive := IsNextButtonActive(img, lay)
	a.diag.Emit("coffeehouse", "step_decision", map[string]any{
		"step":             st,
		"decision":         dec.Kind,
		"tile_index":       dec.TileIndex,
		"score":            dec.Score,
		"selected_tiles":   selectedCnt,
		"matched_tiles":    matchedCnt,
		"step_clicks":      *stepTileClicks,
		"same_tile_streak": *sameTileStreak,
		"next_active":      nextActive,
	})
	if dec.Kind == DecisionServeNext && !nextActive {
		*nextWaitStreak++
		if st != StateMatchStepMix || *nextWaitStreak < 3 {
			_ = sess.SleepInterruptible(160 * time.Millisecond)
			return
		}
	}
	_ = a.bus.ClickRef(sess, dec.ClickXY.X, dec.ClickXY.Y, contract.AnchorCenter, false)
	if dec.Kind == DecisionServeNext {
		*stepTileClicks, *lastClickedTile, *sameTileStreak, *nextWaitStreak = 0, -1, 0, 0
		if st == StateMatchStepBeans {
			_ = sess.SleepInterruptible(450 * time.Millisecond)
		} else {
			_ = sess.SleepInterruptible(1100 * time.Millisecond)
		}
		return
	}
	*stepTileClicks++
	*nextWaitStreak = 0
	_ = sess.SleepInterruptible(160 * time.Millisecond)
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
	stageIdx := min(max(params.StageIndex, 0), max(lay.Lobby.StageCount-1, 0))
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

func (a *MatchAction) handleUnknownState(sess *platform.Session, img *image.RGBA, lay UILayout, enteredMatch bool, unknownStreak *int) {
	if enteredMatch || *unknownStreak >= 4 {
		*unknownStreak++
		if *unknownStreak >= 6 {
			eng := vision.NewEngine(sess, a.paths.ActiveLocale())
			hdr, _ := eng.OCRText(img, contract.Rect{X: 460, Y: 110, W: 360, H: 330}, contract.AnchorCenter, false)
			if _, failed := vision.ContainsAnyNormalized(hdr, []string{"营业失败", "确认后退出", "failed"}); failed {
				a.diag.Emit("coffeehouse", "unknown_recovery", map[string]any{"action": "exit_failed_modal", "ocr": hdr})
				_ = a.bus.ClickRef(sess, 470, 658, contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(2500 * time.Millisecond)
				*unknownStreak = 0
				return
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
		return
	}
	*unknownStreak++
	_ = sess.SleepInterruptible(400 * time.Millisecond)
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
