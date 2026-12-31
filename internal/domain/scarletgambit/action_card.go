package scarletgambit

import (
	"cmp"
	"image"
	"slices"
	"strings"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// CardAction 实现 SGCardAction 自定义动作：开启 2 倍速、择机使用持有封蜡、
// 基于跨局跟踪上下文调用 ChooseBestTurnAction 求解最优出牌/弃牌组合并批量点击。
type CardAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewCardAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *CardAction {
	return &CardAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*CardAction)(nil)

func (a *CardAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	scfg, _, _ := a.tracker.Snapshot()
	if scfg.DryRun {
		return true
	}
	cat, err := LoadCatalog(a.paths.DataPath())
	if err != nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())

	if a.tracker.NeedsSpeedCheck() {
		a.ensureFastSpeed(sess, eng, img, cat)
	}

	cards, rc, settled := a.captureLegibleHand(sess, eng, img, cat)
	if !settled {
		return true
	}
	a.tracker.SyncBoardContext(&rc, cards, cat)

	// Use held Wax Seals proactively on the board when beneficial, then refresh board snapshot.
	if a.tryUseWaxSeal(sess, eng, img, cards, rc, cat) {
		if fresh, fErr := sess.Capture(); fErr == nil {
			img = fresh
			cards, rc = ReadBoardSnapshot(eng, img, cat)
			a.tracker.SyncBoardContext(&rc, cards, cat)
		}
	}

	dec := ChooseBestTurnAction(cards, rc, cat)
	ranks := make([]int, len(cards))
	clickPoints := make([][2]int, len(cards))
	for i, c := range cards {
		ranks[i] = c.Rank
		clickPoints[i] = [2]int{c.ClickXY.X, c.ClickXY.Y}
	}
	a.diag.Emit("scarletgambit", "turn_decision", map[string]any{
		"round":         rc.RoundNum,
		"plays_left":    rc.PlaysLeft,
		"discards_left": rc.DiscardsLeft,
		"hand_len":      len(cards),
		"ranks":         ranks,
		"click_points":  clickPoints,
		"action":        string(dec.Kind),
		"indices":       dec.Indices,
		"hand_type":     string(dec.Breakdown.HandType),
		"expected_val":  dec.Expected,
	})

	wantSelected := map[int]bool{}
	for _, idx := range dec.Indices {
		wantSelected[idx] = true
	}
	needReset := false
	for i, c := range cards {
		if c.Selected && !wantSelected[i] {
			needReset = true
			break
		}
	}
	if needReset {
		if xy, ok := cat.UI.Buttons["board_reset"]; ok {
			_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(180 * time.Millisecond)
			for i := range cards {
				cards[i].Selected = false
			}
		}
	}

	// Batch-click all desired cards with short cadence, then verify with at most ONE capture.
	for i, c := range cards {
		if c.Selected != wantSelected[i] {
			_ = a.bus.ClickRef(sess, c.ClickXY.X, c.ClickXY.Y, contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(90 * time.Millisecond)
		}
	}
	if len(dec.Indices) > 0 {
		_ = sess.SleepInterruptible(120 * time.Millisecond)
		whiteMin := uint8(max(cat.UI.HandGeometry.WhiteRGBThreshold, 195))
		if checkImg, cErr := sess.Capture(); cErr == nil {
			retried := false
			for _, idx := range dec.Indices {
				if idx >= 0 && idx < len(cards) && !cards[idx].Selected {
					c := cards[idx]
					if !IsCardLifted(checkImg, c.ClickXY.X-24, 48, cat.UI.HandGeometry.LiftYRange, whiteMin) {
						_ = a.bus.ClickRef(sess, c.ClickXY.X, c.ClickXY.Y, contract.AnchorCenter, false)
						_ = sess.SleepInterruptible(110 * time.Millisecond)
						retried = true
					}
				}
			}
			if retried {
				_ = sess.SleepInterruptible(100 * time.Millisecond)
			}
		}
	}

	btnKey := "board_play"
	if dec.Kind == ActionDiscard {
		btnKey = "board_discard"
		a.tracker.RecordDiscard(cards, dec.Indices, rc, cat)
	} else {
		a.tracker.RecordPlay(cards, dec.Indices, dec.Breakdown, rc, cat)
	}
	if xy, ok := cat.UI.Buttons[btnKey]; ok {
		_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1050 * time.Millisecond)
	}
	a.tracker.MarkRunActive()
	a.tracker.ResetShopRerolls()
	return true
}

func (a *CardAction) captureLegibleHand(sess *platform.Session, eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]Card, RunContext, bool) {
	img = a.waitForSettledHand(sess, eng, img, cat)
	if !isMatchBoardButtonsReady(eng, img, cat) {
		return nil, RunContext{}, false
	}
	cards, rc := ReadBoardSnapshot(eng, img, cat)
	for retry := 0; !handSnapshotLegible(cards) && retry < 3; retry++ {
		if sess.Stopping() || sess.SleepInterruptible(240*time.Millisecond) != nil {
			return nil, RunContext{}, false
		}
		nextImg, cErr := sess.Capture()
		if cErr != nil || !isMatchBoardButtonsReady(eng, nextImg, cat) {
			return nil, RunContext{}, false
		}
		cards, rc = ReadBoardSnapshot(eng, nextImg, cat)
	}
	if rc.PlaysLeft < 1 || (rc.TargetScore > 0 && rc.CurrentScore >= rc.TargetScore) {
		return nil, RunContext{}, false
	}
	if !handSnapshotLegible(cards) {
		legible := make([]Card, 0, len(cards))
		for _, c := range cards {
			if c.Rank >= 2 && c.Rank <= 14 {
				legible = append(legible, c)
			}
		}
		if len(legible) < 5 {
			a.diag.Emit("scarletgambit", "hand_read_illegible", map[string]any{
				"total_spans": len(cards),
				"legible":     len(legible),
				"plays_left":  rc.PlaysLeft,
			})
			return nil, RunContext{}, false
		}
		a.diag.Emit("scarletgambit", "hand_read_partial", map[string]any{
			"total_spans": len(cards),
			"legible":     len(legible),
			"plays_left":  rc.PlaysLeft,
		})
		return legible, rc, true
	}
	return cards, rc, true
}

func handSnapshotLegible(cards []Card) bool {
	if len(cards) < 5 {
		return false
	}
	for _, c := range cards {
		if c.Rank < 2 || c.Rank > 14 {
			return false
		}
	}
	return true
}

func (a *CardAction) waitForSettledHand(sess *platform.Session, eng *vision.Engine, img *image.RGBA, cat *Catalog) *image.RGBA {
	hg := cat.UI.HandGeometry
	whiteMin := uint8(max(hg.WhiteRGBThreshold, 195))
	band := contract.RectFromArray(hg.ScanBandROI)
	maxCards := max(hg.MaxHandCards, 12)

	curHand, maxHand := readRoundPair(eng, img, cat.UI.ROIs["board_hand_count"])
	prevSpans := len(DetectWhiteCardSpans(img, band, whiteMin, maxCards, curHand, hg.UnselectedCardW))
	if curHand > 0 && prevSpans == curHand && (maxHand == 0 || curHand == maxHand || curHand >= 5) {
		return img
	}
	// If hand looks partially dealt (e.g. 4-6 spans while maxHand is 8/9), wait briefly for remaining cards to land.
	for range 6 {
		if sess.Stopping() {
			return img
		}
		if err := sess.SleepInterruptible(220 * time.Millisecond); err != nil {
			return img
		}
		nextImg, err := sess.Capture()
		if err != nil {
			return img
		}
		img = nextImg
		curH, maxH := readRoundPair(eng, img, cat.UI.ROIs["board_hand_count"])
		nextSpans := len(DetectWhiteCardSpans(img, band, whiteMin, maxCards, curH, hg.UnselectedCardW))
		if curH > 0 && nextSpans == curH && (maxH == 0 || curH == maxH || curH >= 5) {
			return img
		}
		if nextSpans == prevSpans && nextSpans >= 7 {
			return img
		}
		prevSpans = nextSpans
	}
	return img
}

func (a *CardAction) ensureFastSpeed(sess *platform.Session, eng *vision.Engine, img *image.RGBA, cat *Catalog) {
	xy, ok := cat.UI.Buttons["board_speed_toggle"]
	if !ok {
		return
	}
	txt, err := eng.OCRText(img, contract.Rect{X: 112, Y: 22, W: 52, H: 28}, contract.AnchorCenter, false)
	if err != nil {
		return
	}
	norm := strings.ToLower(strings.TrimSpace(txt))
	if strings.Contains(norm, "1") && !strings.Contains(norm, "2") {
		_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(180 * time.Millisecond)
	}
}

func (a *CardAction) tryUseWaxSeal(sess *platform.Session, eng *vision.Engine, img *image.RGBA, cards []Card, rc RunContext, cat *Catalog) bool {
	sealID, ok := a.tracker.FirstWaxSeal()
	if !ok || len(cards) == 0 {
		return false
	}
	spec, hasSpec := cat.WaxSeals[sealID]
	if !hasSpec {
		return false
	}
	// Verify at least 1 wax seal is actually present on screen before clicking slot 0.
	if cntROI, hasROI := cat.UI.ROIs["board_wax_seals_count"]; hasROI {
		if readROIInt(eng, img, cntROI, 0) <= 0 {
			return false
		}
	}
	if spec.EffectKind == "gain_insider_info" && rc.InsiderInfo < 10 {
		return false
	}
	if len(cat.UI.WaxSealSlots.Board) == 0 {
		return false
	}

	slotXY := cat.UI.WaxSealSlots.Board[0]
	useXY := cat.UI.WaxSealSlots.PopupUse
	if useXY[0] == 0 {
		useXY = [2]int{1071, 267}
	}
	_ = a.bus.ClickRef(sess, slotXY[0], slotXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(260 * time.Millisecond)
	_ = a.bus.ClickRef(sess, useXY[0], useXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(320 * time.Millisecond)

	if spec.TargetCardsMax <= 0 {
		a.tracker.RecordWaxSealUsed(spec, nil, cat)
		return true
	}

	targetIdxs := chooseWaxSealTargets(cards, spec, rc, cat)
	if len(targetIdxs) < max(spec.TargetCardsMin, 1) {
		if cancelXY, ok := cat.UI.Buttons["wax_seal_cancel"]; ok {
			_ = a.bus.ClickRef(sess, cancelXY[0], cancelXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(250 * time.Millisecond)
		}
		return false
	}
	var chosen []Card
	for _, idx := range targetIdxs {
		c := cards[idx]
		chosen = append(chosen, c)
		_ = a.bus.ClickRef(sess, c.ClickXY.X, c.ClickXY.Y, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(90 * time.Millisecond)
	}
	if confirmXY, ok := cat.UI.Buttons["wax_seal_confirm"]; ok {
		_ = a.bus.ClickRef(sess, confirmXY[0], confirmXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(420 * time.Millisecond)
	}
	a.tracker.RecordWaxSealUsed(spec, chosen, cat)
	return true
}

func chooseWaxSealTargets(cards []Card, spec WaxSealSpec, rc RunContext, cat *Catalog) []int {
	n := len(cards)
	if n == 0 {
		return nil
	}
	limit := min(max(spec.TargetCardsMax, 1), n)
	order := make([]int, n)
	for i := range n {
		order[i] = i
	}
	switch spec.EffectKind {
	case "destroy_cards":
		// Destroy lowest-value unenhanced cards (or face cards when owning Mole).
		wantFace := rc.HasInformant("mole")
		slices.SortFunc(order, func(a, b int) int {
			if wantFace && cards[a].IsFace() != cards[b].IsFace() {
				if cards[a].IsFace() {
					return -1
				}
				return 1
			}
			return cmp.Compare(cards[a].Rank, cards[b].Rank)
		})
		return order[:limit]
	case "change_suit":
		// Convert highest-rank cards NOT already of TargetSuit.
		var cands []int
		for i, c := range cards {
			if c.Suit != spec.TargetSuit {
				cands = append(cands, i)
			}
		}
		slices.SortFunc(cands, func(a, b int) int { return cmp.Compare(cards[b].Rank, cards[a].Rank) })
		if len(cands) > limit {
			cands = cands[:limit]
		}
		return cands
	default:
		// Buff highest-value cards (preferring build-synergy face/odd/even ranks).
		bp := analyzeBuildProfile(rc, cat)
		scoreCard := func(c Card) int {
			s := c.Rank * 2
			if bp.tags["face_cards"] > 0 && c.IsFace() {
				s += 20
			}
			if bp.tags["odd_ranks"] > 0 && rankMatchesToken(c.Rank, "odd", false) {
				s += 15
			}
			if bp.tags["even_ranks"] > 0 && rankMatchesToken(c.Rank, "even", false) {
				s += 15
			}
			return s
		}
		slices.SortFunc(order, func(a, b int) int { return cmp.Compare(scoreCard(cards[b]), scoreCard(cards[a])) })
		return order[:limit]
	}
}
