package coffeehouse

import (
	"math"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// MatchAction implements Coffeehouse_MatchLoop CustomAction.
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

	if params.FreeTimeRefill == "" {
		params.FreeTimeRefill = "none"
	}
	if params.SpendRemaining {
		params.ClaimRewards = true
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
	settlementPending := false
	lastBalance := -1
	enteredMatch := false
	refillExhausted := false
	refillCancels := 0
	lastLoggedState := State("")
	prevStep := StateUnknown
	unknownStreak := 0
	lobbyRetries := 0
	stepTileClicks := 0
	nextWaitStreak := 0
	emptyWaitStreak := 0
	ord := &matchOrderState{beanSlot: 0, cupSlot: -1}
	deadline := time.Now().Add(220 * time.Second)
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
		case StateLobbyDaily, StateLobbyPeak:
			if settlementPending {
				completed++
				settlementPending = false
				deadline = time.Now().Add(220 * time.Second)
				if params.SpendRemaining {
					balance, known, _, _ := a.readLobbyFreeTimeAndCost(sess, img, lay, st == StateLobbyPeak)
					if !known || (lastBalance >= 0 && balance >= lastBalance) {
						a.diag.Emit("coffeehouse", "settlement_unconfirmed", map[string]any{"remaining": balance, "previous": lastBalance})
						frameSpan.End("settlement_unconfirmed")
						return false
					}
				}
			}
			hasPrevFoam = false
			prevStep = StateUnknown
			unknownStreak = 0
			*ord = matchOrderState{beanSlot: 0, cupSlot: -1}
			if refillExhausted {
				a.diag.Emit("coffeehouse", "stopped_insufficient_freetime", map[string]any{"completed": completed, "state": st})
				frameSpan.End("lobby_stopped_freetime")
				return true
			}
			if done, ok := a.handleLobbyState(sess, img, lay, st, params, completed, runsTarget, refillExhausted, &lobbyRetries, &lastBalance); done {
				frameSpan.End("lobby_done")
				return ok
			}
			frameSpan.End("lobby")

		case StateMatchStepBeans, StateMatchStepMix:
			hasPrevFoam = false
			enteredMatch = true
			unknownStreak = 0
			lobbyRetries = 0
			a.handleMatchStep(sess, img, lay, st, &prevStep, &stepTileClicks, &nextWaitStreak, &emptyWaitStreak, ord)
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
			a.handleSettlementReward(sess, img, lay, params, ord, &prevStep, &unknownStreak, &settlementPending, &refillExhausted, frameSpan)

		case StateRefillGuard:
			prevStep = StateUnknown
			unknownStreak = 0
			if a.handleRefillGuard(sess, img, lay, params.FreeTimeRefill) {
				refillExhausted = true
				refillCancels++
				frameSpan.End("refill_cancelled")
				if !enteredMatch || refillCancels >= 4 {
					return true
				}
				continue
			}
			frameSpan.End("refill_confirmed")

		case StateMatchEndConfirm:
			prevStep = StateUnknown
			unknownStreak = 0
			_ = a.bus.ClickRef(sess, 524, 428, contract.AnchorCenter, false)
			a.diag.Emit("coffeehouse", "exit_confirm_cancelled", map[string]any{"x": 524, "y": 428})
			_ = sess.SleepInterruptible(260 * time.Millisecond)
			frameSpan.End("exit_confirm_cancelled")

		default:
			prevStep = StateUnknown
			if a.handleUnknownState(sess, img, lay, enteredMatch, params, &settlementPending, &refillExhausted, &unknownStreak) {
				refillExhausted = true
				refillCancels++
				frameSpan.End("refill_cancelled")
				if !enteredMatch || refillCancels >= 2 {
					return true
				}
				continue
			}
			frameSpan.End("unknown")
		}
	}
	a.diag.Emit("coffeehouse", "runs_finished", map[string]any{"completed": completed, "target": runsTarget})
	return false
}

// ButtonPoint 从布局按钮表解析 720p 基准坐标点。
func ButtonPoint(m map[string]any, key string) (contract.Point, bool) {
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

// finishSpending 把玩家需要的结算摘要同时交给框架节点通知和诊断记录。
func (a *MatchAction) finishSpending(sess *platform.Session, completed, remaining, cost int) {
	a.diag.Emit("coffeehouse", "runs_finished", map[string]any{"completed": completed, "remaining": remaining, "next_cost": cost, "reason": "insufficient_freetime"})
	const node = "Coffeehouse_SpendingResult"
	msg := platform.LocaleMessage(sess.Paths().ClientLocale(), "coffeehouse.session_summary", completed, remaining, cost)
	_, _ = sess.RunTask(node, map[string]any{node: map[string]any{"focus": map[string]any{"Node.Action.Succeeded": msg}}})
}
