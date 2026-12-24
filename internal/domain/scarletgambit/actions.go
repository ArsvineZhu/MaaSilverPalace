package scarletgambit

import (
	"cmp"
	"encoding/json"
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

// CardAction implements SGCardAction CustomAction (enables 2.0x speed, applies held wax seals,
// selects play/discard cards via ChooseBestTurnAction with tracked RunContext, and batch-clicks).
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
					if !isCardLifted(checkImg, c.ClickXY.X-36, 72, cat.UI.HandGeometry.LiftYRange, whiteMin) {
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
	if !handSnapshotLegible(cards) || rc.PlaysLeft < 1 || (rc.TargetScore > 0 && rc.CurrentScore >= rc.TargetScore) {
		return nil, RunContext{}, false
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

	prevSpans := len(detectWhiteCardSpans(img, band, whiteMin, maxCards))
	curHand, maxHand := readRoundPair(eng, img, cat.UI.ROIs["board_hand_count"])
	if maxHand > 0 && prevSpans == maxHand && curHand == maxHand {
		return img
	}
	// If hand looks partially dealt (e.g. 4-6 spans while maxHand is 8), wait briefly for remaining cards to land.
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
		nextSpans := len(detectWhiteCardSpans(img, band, whiteMin, maxCards))
		curH, maxH := readRoundPair(eng, img, cat.UI.ROIs["board_hand_count"])
		if maxH > 0 && nextSpans == maxH && curH == maxH {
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

// NavigationAction implements SGNavigationAction CustomAction.
type NavigationAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewNavigationAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *NavigationAction {
	return &NavigationAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*NavigationAction)(nil)

func (a *NavigationAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	var cmdParam struct {
		Command string  `json:"command"`
		WaitS   float64 `json:"wait_s"`
	}
	if arg != nil && arg.CustomActionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomActionParam), &cmdParam)
	}

	if cmdParam.Command == "init" {
		scfg := SessionConfig{Difficulty: 1, Character: "auto", Runs: 1, FinaleMode: "auto", ClaimRewards: true}
		if arg != nil {
			_ = sess.DecodeActionParams(arg, &scfg)
		}
		a.tracker.Configure(scfg)
		return true
	}

	scfg, completed, _ := a.tracker.Snapshot()
	if scfg.DryRun {
		return true
	}
	cat, err := LoadCatalog(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	clickBtn := func(name string, allowRedline bool) {
		if xy, ok := cat.UI.Buttons[name]; ok {
			_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, allowRedline)
		}
	}

	switch cmdParam.Command {
	case "lobby":
		if completed >= scfg.Runs {
			_ = sess.OverridePipeline(map[string]any{
				"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}},
			})
			return true
		}
		if scfg.Character != "" && scfg.Character != "auto" {
			a.selectLobbyCharacter(sess, eng, cat, scfg.Character)
		} else if img, cErr := sess.Capture(); cErr == nil {
			a.detectAndRecordCharacter(eng, img, cat)
		}
		clickBtn("lobby_challenge", false)
		_ = sess.SleepInterruptible(500 * time.Millisecond)

	case "level_select":
		a.tracker.ResetRun(cat)
		diff := clamp(scfg.Difficulty, 1, max(cat.UI.DifficultyButtons.Count, 8))
		pt := difficultyButtonPoint(cat, diff)
		if pt[0] > 0 {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(350 * time.Millisecond)
			if img, cErr := sess.Capture(); cErr == nil && !matchesDifficultyHeader(eng, img, cat, diff) {
				_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(350 * time.Millisecond)
			}
		}
		if img, cErr := sess.Capture(); cErr == nil {
			barTxt, _ := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
			if _, locked := vision.ContainsAnyNormalized(barTxt, []string{"完成前置难度后解锁", "unlock"}); locked {
				_ = sess.OverridePipeline(map[string]any{
					"SG_State_LevelSelect": map[string]any{"next": []string{"SG_Stop"}},
				})
				return true
			}
		}
		clickBtn("level_select_begin", false)
		_ = sess.SleepInterruptible(650 * time.Millisecond)

	case "round_start":
		a.tracker.MarkRunActive()
		clickBtn("neutral_continue", false)
		_ = sess.SleepInterruptible(480 * time.Millisecond)

	case "scarlet_finale_prompt":
		wantFinale := scfg.FinaleMode == "finale" || (scfg.FinaleMode == "auto" && scfg.ClaimRewards)
		if wantFinale {
			clickBtn("scarlet_finale_continue", false)
		} else {
			clickBtn("scarlet_finale_tally", false)
		}
		_ = sess.SleepInterruptible(500 * time.Millisecond)

	case "reward_claim":
		a.handleRewardClaim(sess, eng, cat, scfg, clickBtn)

	case "defeat_actions":
		nowDone := a.tracker.IncrementRunOnce()
		if nowDone < scfg.Runs {
			a.tracker.ResetRun(cat)
			clickBtn("defeat_try_again", false)
		} else {
			clickBtn("defeat_exit", false)
		}
		_ = sess.SleepInterruptible(600 * time.Millisecond)

	case "dismiss_overlay":
		a.handleDismissOverlay(sess, eng, cat, clickBtn)

	case "loading", "round_success", "victory_summary", "defeat_summary", "unknown_recover":
		if slices.Contains([]string{"round_success", "victory_summary", "defeat_summary"}, cmdParam.Command) {
			clickBtn("neutral_continue", false)
		}
		wait := cmdParam.WaitS
		if wait <= 0 {
			wait = 0.25
		}
		_ = sess.SleepInterruptible(time.Duration(wait * float64(time.Second)))
	default:
		clickBtn("neutral_continue", false)
	}
	return true
}

func (a *NavigationAction) detectAndRecordCharacter(eng *vision.Engine, img *image.RGBA, cat *Catalog) {
	roi, ok := cat.UI.ROIs["lobby_deck_info"]
	if !ok {
		return
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorLeft, false)
	if err != nil {
		return
	}
	for id, spec := range cat.Characters {
		var kws []string
		for _, v := range spec.Names {
			kws = append(kws, v)
		}
		kws = append(kws, spec.Aliases...)
		if _, hit := vision.ContainsAnyNormalized(txt, kws); hit {
			a.tracker.SetDetectedCharacter(id)
			return
		}
	}
}

var romanNumerals = []string{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII"}

func difficultyButtonPoint(cat *Catalog, diff int) [2]int {
	if diff >= 1 && diff <= len(cat.UI.DifficultyButtons.ExplicitPoints) {
		return cat.UI.DifficultyButtons.ExplicitPoints[diff-1]
	}
	return [2]int{
		cat.UI.DifficultyButtons.BaseX,
		cat.UI.DifficultyButtons.BaseY + (diff-1)*cat.UI.DifficultyButtons.StrideY,
	}
}

func matchesDifficultyHeader(eng *vision.Engine, img *image.RGBA, cat *Catalog, diff int) bool {
	if diff < 1 || diff >= len(romanNumerals) {
		return true
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["level_select_difficulty"]), contract.AnchorRight, false)
	if err != nil {
		return true
	}
	norm := strings.ToUpper(strings.ReplaceAll(txt, " ", ""))
	want := romanNumerals[diff]
	return strings.HasSuffix(norm, want) || strings.Contains(norm, "难度"+want) || strings.Contains(norm, "DIFFICULTY"+want)
}

func (a *NavigationAction) handleRewardClaim(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	hasClaim := false
	if img, cErr := sess.Capture(); cErr == nil {
		barTxt, _ := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		_, hasClaim = vision.ContainsAnyNormalized(barTxt, []string{"领取奖励", "claim rewards"})
	}
	wantClaim := scfg.ClaimRewards && hasClaim && !a.tracker.IsRefillBlocked()
	nowDone := a.tracker.IncrementRunOnce()
	switch {
	case wantClaim:
		clickBtn("reward_claim", false)
		_ = sess.SleepInterruptible(750 * time.Millisecond)
		// If Free Time is exhausted, the game pops "空闲行程补充"; cancel it and exit cleanly without spending items.
		if postImg, pErr := sess.Capture(); pErr == nil && ClassifyFrameState(eng, postImg, cat) == StateRefillModal {
			a.tracker.MarkRefillBlocked()
			clickBtn("refill_cancel", false)
			_ = sess.SleepInterruptible(450 * time.Millisecond)
			if nowDone < scfg.Runs {
				a.tracker.ResetRun(cat)
				clickBtn("reward_try_again", false)
			} else {
				clickBtn("reward_skip_and_exit", false)
			}
			_ = sess.SleepInterruptible(600 * time.Millisecond)
		}
	case !hasClaim && nowDone < scfg.Runs:
		a.tracker.ResetRun(cat)
		clickBtn("defeat_try_again", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	case !hasClaim:
		clickBtn("defeat_exit", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	case nowDone < scfg.Runs:
		a.tracker.ResetRun(cat)
		clickBtn("reward_try_again", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	default:
		clickBtn("reward_skip_and_exit", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	}
}

func (a *NavigationAction) handleDismissOverlay(sess *platform.Session, eng *vision.Engine, cat *Catalog, clickBtn func(string, bool)) {
	img, cErr := sess.Capture()
	if cErr != nil {
		clickBtn("neutral_continue", false)
		return
	}
	// Check StateRefillModal FIRST: NEVER click "确认" on a Free Time refill dialog!
	st := ClassifyFrameState(eng, img, cat)
	if st == StateRefillModal {
		a.tracker.MarkRefillBlocked()
		clickBtn("refill_cancel", false)
		_ = sess.SleepInterruptible(420 * time.Millisecond)
		return
	}
	modalTxt, _ := eng.OCRText(img, contract.Rect{X: 360, Y: 245, W: 560, H: 215}, contract.AnchorCenter, false)
	if _, hit := vision.ContainsAnyNormalized(modalTxt, []string{"未完成", "继续", "确认", "resume", "confirm"}); hit {
		_ = a.bus.ClickRef(sess, 755, 426, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		return
	}
	switch st {
	case StateRulesModal:
		clickBtn("rules_close", false)
	case StateTutorialModal:
		clickBtn("tutorial_confirm", false)
	case StateHandTypesOverlay:
		clickBtn("hand_types_dismiss", false)
	case StatePausedModal:
		clickBtn("paused_continue", false)
	case StateWaxSealTarget:
		clickBtn("wax_seal_cancel", false)
	default:
		clickBtn("neutral_continue", false)
	}
	_ = sess.SleepInterruptible(350 * time.Millisecond)
}

func (a *NavigationAction) selectLobbyCharacter(sess *platform.Session, eng *vision.Engine, cat *Catalog, target string) {
	spec, hasSpec := cat.Characters[target]
	var kws []string
	kws = append(kws, target)
	if hasSpec {
		for _, v := range spec.Names {
			kws = append(kws, v)
		}
		kws = append(kws, spec.Aliases...)
	}
	roi := contract.RectFromArray(cat.UI.ROIs["lobby_deck_info"])
	nextXY, hasNext := cat.UI.Buttons["lobby_next_deck"]
	for range 6 {
		img, err := sess.Capture()
		if err != nil {
			return
		}
		txt, _ := eng.OCRText(img, roi, contract.AnchorLeft, false)
		if _, hit := vision.ContainsAnyNormalized(txt, kws); hit {
			a.tracker.SetDetectedCharacter(target)
			return
		}
		if !hasNext {
			return
		}
		_ = a.bus.ClickRef(sess, nextXY[0], nextXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(300 * time.Millisecond)
	}
}
