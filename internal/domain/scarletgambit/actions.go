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
	defer a.tracker.InvalidateStateCache()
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
		scfg := SessionConfig{
			Difficulty:      1,
			Character:       "auto",
			Runs:            1,
			ProgressionMode: ProgressionSingle,
			SkipCleared:     true,
			FinaleMode:      "auto",
			ClaimRewards:    true,
			FreeTimeRefill:  "none",
		}
		if arg != nil {
			_ = sess.DecodeActionParams(arg, &scfg)
		}
		a.tracker.Configure(scfg)
		a.tracker.InvalidateStateCache()
		return true
	}
	defer a.tracker.InvalidateStateCache()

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
		a.handleLobby(sess, eng, cat, scfg, completed, clickBtn)

	case "level_select":
		a.handleLevelSelect(sess, eng, cat, scfg, clickBtn)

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
		a.handleDefeatActions(sess, cat, scfg, clickBtn)

	case "refill_modal":
		_ = a.handleRefillModal(sess, eng, cat, scfg, clickBtn)

	case "dismiss_overlay":
		a.handleDismissOverlay(sess, eng, cat, clickBtn)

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

// hasSuspendedRunContinue 判断关卡选择底栏是否呈现未完成残局的「继续游戏」按钮。
func hasSuspendedRunContinue(barTxt string) bool {
	_, ok := vision.ContainsAnyNormalized(barTxt, platform.AllLocaleTerms("scarletgambit.continue_run"))
	return ok
}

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
	if strings.HasSuffix(norm, want) {
		return true
	}
	for _, prefix := range eng.TermList("scarletgambit.difficulty_prefix") {
		p := strings.ToUpper(strings.ReplaceAll(prefix, " ", ""))
		if p != "" && strings.Contains(norm, p+want) {
			return true
		}
	}
	return false
}

func (a *NavigationAction) handleLobby(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, completed int, clickBtn func(string, bool)) {
	// 二次核验当前确实仍在大厅（避免切入关卡选择页动画期间误入 lobby 逻辑、在关卡选择页右侧空点换人按钮）。
	if preImg, preErr := sess.Capture(); preErr == nil && isLevelSelectTopLeft(eng, preImg, cat) {
		a.diag.Emit("scarletgambit", "lobby_abort_already_level_select", nil)
		return
	}
	if scfg.ProgressionMode == ProgressionSingle {
		if completed >= scfg.Runs {
			_ = sess.OverridePipeline(map[string]any{
				"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}},
			})
			return
		}
		if scfg.Character != "" && scfg.Character != "auto" {
			_, stillLobby := a.selectLobbyCharacter(sess, eng, cat, scfg.Character)
			if !stillLobby {
				return
			}
			if img, cErr := sess.Capture(); cErr == nil {
				if cleared, total, ok := readLobbyClearedProgress(eng, img, cat); ok {
					a.tracker.SetLobbyClearedProgress(cleared, total)
				}
			}
		} else if img, cErr := sess.Capture(); cErr == nil {
			a.detectAndRecordCharacter(eng, img, cat)
			if cleared, total, ok := readLobbyClearedProgress(eng, img, cat); ok {
				a.tracker.SetLobbyClearedProgress(cleared, total)
			}
		}
		clickBtn("lobby_challenge", false)
		_ = sess.SleepInterruptible(750 * time.Millisecond)
		return
	}

	// 连续推图模式（单角色推难度 / 全角色推难度）：自动读取「已通关 N/M」与角色解锁态，跳过已全通或未解锁角色。
	for range 7 {
		if a.tracker.IsProgressionDone() {
			_ = sess.OverridePipeline(map[string]any{
				"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}},
			})
			return
		}
		targetChar := a.tracker.CurrentTargetCharacter()
		if targetChar != "" {
			found, stillLobby := a.selectLobbyCharacter(sess, eng, cat, targetChar)
			if !stillLobby {
				a.diag.Emit("scarletgambit", "lobby_left_during_char_switch", map[string]any{"character": targetChar})
				return
			}
			if !found {
				a.diag.Emit("scarletgambit", "character_not_found_skip", map[string]any{"character": targetChar})
				if !a.tracker.FinishCurrentCharacter() {
					_ = sess.OverridePipeline(map[string]any{"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}}})
					return
				}
				continue
			}
		}
		img, cErr := sess.Capture()
		if cErr == nil {
			if isLevelSelectTopLeft(eng, img, cat) {
				return
			}
			if targetChar == "" {
				a.detectAndRecordCharacter(eng, img, cat)
			}
			if isLobbyChallengeLocked(eng, img) {
				a.diag.Emit("scarletgambit", "character_locked_skip", map[string]any{"character": targetChar})
				if !a.tracker.FinishCurrentCharacter() {
					_ = sess.OverridePipeline(map[string]any{"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}}})
					return
				}
				continue
			}
			if cleared, total, ok := readLobbyClearedProgress(eng, img, cat); ok {
				a.tracker.SetLobbyClearedProgress(cleared, total)
				if scfg.SkipCleared && cleared >= total {
					a.diag.Emit("scarletgambit", "character_all_cleared_skip", map[string]any{"character": targetChar, "cleared": cleared, "total": total})
					if !a.tracker.FinishCurrentCharacter() {
						_ = sess.OverridePipeline(map[string]any{"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}}})
						return
					}
					continue
				}
			}
		}
		clickBtn("lobby_challenge", false)
		_ = sess.SleepInterruptible(750 * time.Millisecond)
		return
	}
	_ = sess.OverridePipeline(map[string]any{"SG_State_Lobby": map[string]any{"next": []string{"SG_Stop"}}})
}

func (a *NavigationAction) handleLevelSelect(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	a.tracker.ResetRun(cat)
	if a.tracker.IsProgressionDone() {
		_ = sess.OverridePipeline(map[string]any{"SG_State_LevelSelect": map[string]any{"next": []string{"SG_Stop"}}})
		return
	}
	// 当前角色难度已全部推完且还有下一位角色：点击右上返回箭头 (1230,42) 回到大厅切人。
	if a.tracker.NeedsCharacterSwitch() {
		a.diag.Emit("scarletgambit", "level_select_back_for_next_char", map[string]any{"next_char": a.tracker.CurrentTargetCharacter()})
		clickBtn("level_select_back", true)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
		return
	}

	// 残局续局优先：若关卡选择底栏已显示「继续游戏」，直接点击「继续游戏」(1168,661) 续打未完成对局。
	img, capErr := sess.Capture()
	if capErr == nil {
		barTxt, _ := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		if hasSuspendedRunContinue(barTxt) {
			a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "active_selection", "bar_text": barTxt})
			clickBtn("level_select_continue", false)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
			return
		}
	}

	maxDiff := min(a.tracker.CurrentCharacterMaxDifficulty(), max(cat.UI.DifficultyButtons.Count, 8))
	if maxDiff < 1 {
		maxDiff = 8
	}
	var vp *platform.Viewport
	if sess != nil {
		v := sess.Viewport()
		vp = &v
	}

	// 单关重复模式启用「自动最高已解锁（Auto MAX）」时：优先依据大厅已通关进度或左侧绿勾圆章定位最高已解锁难度，
	// 若底栏提示未解锁则逐级回落，直至找到当前最高可挑战难度。
	if scfg.ProgressionMode == ProgressionSingle && scfg.AutoMaxDifficulty {
		diff := a.resolveAutoMaxDifficulty(sess, eng, cat, img, capErr == nil, vp, maxDiff)
		if checkImg, cErr := sess.Capture(); cErr == nil {
			barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
			if hasSuspendedRunContinue(barTxt) {
				a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "auto_max", "difficulty": diff, "bar_text": barTxt})
				clickBtn("level_select_continue", false)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
				return
			}
		}
		a.tracker.SetCurrentDifficulty(diff)
		a.diag.Emit("scarletgambit", "level_select_begin", map[string]any{"difficulty": diff, "mode": scfg.ProgressionMode, "auto_max": true})
		clickBtn("level_select_begin", false)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
		return
	}

	diff := clamp(a.tracker.CurrentTargetDifficulty(), 1, maxDiff)

	// 连续推图且启用「跳过已通关」时，基于实机标定的绿勾圆章（H∈[32..68], S>=110, V>=130, ratio>=0.025）跳过已通关难度。
	if scfg.ProgressionMode != ProgressionSingle && scfg.SkipCleared && capErr == nil {
		for diff <= maxDiff && isDifficultyRowCleared(img, vp, cat, diff) {
			a.diag.Emit("scarletgambit", "difficulty_cleared_skip", map[string]any{"difficulty": diff})
			diff++
		}
		if diff > maxDiff {
			if a.tracker.FinishCurrentCharacter() {
				clickBtn("level_select_back", true)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
			} else {
				_ = sess.OverridePipeline(map[string]any{"SG_State_LevelSelect": map[string]any{"next": []string{"SG_Stop"}}})
			}
			return
		}
	}

	pt := difficultyButtonPoint(cat, diff)
	if pt[0] > 0 {
		_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		if fresh, cErr := sess.Capture(); cErr == nil && !matchesDifficultyHeader(eng, fresh, cat, diff) {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(350 * time.Millisecond)
		}
	}
	if checkImg, cErr := sess.Capture(); cErr == nil {
		barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		if hasSuspendedRunContinue(barTxt) {
			a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "target_difficulty", "difficulty": diff, "bar_text": barTxt})
			clickBtn("level_select_continue", false)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
			return
		}
		if isDifficultyLockedText(eng, barTxt) {
			a.diag.Emit("scarletgambit", "difficulty_locked", map[string]any{"difficulty": diff})
			if scfg.ProgressionMode != ProgressionSingle && a.tracker.FinishCurrentCharacter() {
				clickBtn("level_select_back", true)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
				return
			}
			_ = sess.OverridePipeline(map[string]any{"SG_State_LevelSelect": map[string]any{"next": []string{"SG_Stop"}}})
			return
		}
	}
	a.tracker.SetCurrentDifficulty(diff)
	a.diag.Emit("scarletgambit", "level_select_begin", map[string]any{"difficulty": diff, "mode": scfg.ProgressionMode})
	clickBtn("level_select_begin", false)
	_ = sess.SleepInterruptible(650 * time.Millisecond)
}

// estimateAutoMaxCandidate 依据大厅进度与关卡选择页绿勾圆章推算最高已解锁难度候选值。
func estimateAutoMaxCandidate(img *image.RGBA, vp *platform.Viewport, cat *Catalog, maxDiff int, lobbyCleared int, hasLobby bool) int {
	if maxDiff < 1 {
		maxDiff = 1
	}
	highestCleared := 0
	if img != nil {
		for d := maxDiff; d >= 1; d-- {
			if isDifficultyRowCleared(img, vp, cat, d) {
				highestCleared = d
				break
			}
		}
	}
	if hasLobby && lobbyCleared > highestCleared {
		highestCleared = lobbyCleared
	}
	if highestCleared > 0 {
		return clamp(highestCleared+1, 1, maxDiff)
	}
	if hasLobby {
		return 1
	}
	return maxDiff
}

func (a *NavigationAction) resolveAutoMaxDifficulty(sess *platform.Session, eng *vision.Engine, cat *Catalog, img *image.RGBA, hasImg bool, vp *platform.Viewport, maxDiff int) int {
	lobbyCleared, hasLobby := a.tracker.LobbyClearedProgress()
	var frame *image.RGBA
	if hasImg {
		frame = img
	}
	candidate := estimateAutoMaxCandidate(frame, vp, cat, maxDiff, lobbyCleared, hasLobby)
	for diff := candidate; diff >= 1; diff-- {
		pt := difficultyButtonPoint(cat, diff)
		if pt[0] > 0 {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(320 * time.Millisecond)
		}
		checkImg, cErr := sess.Capture()
		if cErr != nil {
			return diff
		}
		barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		if !isDifficultyLockedText(eng, barTxt) {
			a.diag.Emit("scarletgambit", "auto_max_resolved", map[string]any{
				"difficulty":    diff,
				"candidate":     candidate,
				"max_diff":      maxDiff,
				"lobby_cleared": lobbyCleared,
				"has_lobby":     hasLobby,
			})
			return diff
		}
	}
	return 1
}

func isDifficultyLockedText(eng *vision.Engine, barTxt string) bool {
	_, locked := eng.HasTerm(barTxt, "scarletgambit.difficulty_locked")
	return locked
}

func (a *NavigationAction) handleDefeatActions(sess *platform.Session, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	// 失败自动重试：未超过单关重试上限时直接点「再来一局」，不计入完成局数也不切走当前难度。
	if ok, attempt := a.tracker.TryConsumeDefeatRetry(); ok {
		a.diag.Emit("scarletgambit", "defeat_auto_retry", map[string]any{
			"attempt":     attempt,
			"max_retries": scfg.MaxRetriesOnDefeat,
			"difficulty":  a.tracker.CurrentTargetDifficulty(),
		})
		a.tracker.ResetRun(cat)
		clickBtn("defeat_try_again", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return
	}
	if scfg.ProgressionMode != ProgressionSingle {
		hasMore := a.tracker.FinishCurrentCharacter()
		a.diag.Emit("scarletgambit", "progression_defeat_exhausted", map[string]any{
			"difficulty":     a.tracker.CurrentTargetDifficulty(),
			"next_character": a.tracker.CurrentTargetCharacter(),
			"has_more":       hasMore,
		})
		clickBtn("defeat_exit", false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return
	}
	nowDone := a.tracker.IncrementRunOnce()
	if nowDone < scfg.Runs {
		a.tracker.ResetRun(cat)
		clickBtn("defeat_try_again", false)
	} else {
		clickBtn("defeat_exit", false)
	}
	_ = sess.SleepInterruptible(600 * time.Millisecond)
}

// isDifficultyRowCleared 识别关卡选择页左侧难度行中的亮绿色通关对勾圆章（实机 3 帧标定：已通 0.0667 vs 未通 0.0000）。
func isDifficultyRowCleared(img *image.RGBA, vp *platform.Viewport, cat *Catalog, diff int) bool {
	if img == nil || diff < 1 {
		return false
	}
	pt := difficultyButtonPoint(cat, diff)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	refROI := contract.Rect{X: 50, Y: pt[1] - 22, W: 40, H: 44}
	roi := refROI
	if vp != nil {
		roi = vp.MapRect(refROI, w, h, contract.AnchorLeft)
	} else if w != 1280 || h != 720 {
		roi = contract.Rect{
			X: refROI.X * w / 1280,
			Y: refROI.Y * h / 720,
			W: max(refROI.W*w/1280, 1),
			H: max(refROI.H*h/720, 1),
		}
	}
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.Right(), w), min(roi.Bottom(), h)
	var greenPx, totalPx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			hue, sat, val := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			totalPx++
			if hue >= 32 && hue <= 68 && sat >= 110 && val >= 130 {
				greenPx++
			}
		}
	}
	return totalPx > 0 && float64(greenPx)/float64(totalPx) >= 0.025
}

func isLobbyChallengeLocked(eng *vision.Engine, img *image.RGBA) bool {
	if eng == nil || img == nil {
		return false
	}
	txt, err := eng.OCRText(img, contract.Rect{X: 1005, Y: 605, W: 230, H: 46}, contract.AnchorRight, false)
	if err != nil || strings.TrimSpace(txt) == "" {
		return false
	}
	if _, locked := eng.HasTerm(txt, "scarletgambit.character_locked"); locked {
		return true
	}
	return false
}

func readLobbyClearedProgress(eng *vision.Engine, img *image.RGBA, cat *Catalog) (int, int, bool) {
	if eng == nil || img == nil {
		return 0, 0, false
	}
	roi, ok := cat.UI.ROIs["lobby_cleared"]
	if !ok {
		roi = [4]int{1050, 650, 140, 25}
	}
	cur, total := readRoundPair(eng, img, roi)
	if total < 1 || total > 8 {
		return 0, 0, false
	}
	return cur, total, true
}

func (a *NavigationAction) tryClaimRewardWithRefill(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) bool {
	clickBtn("reward_claim", false)
	_ = sess.SleepInterruptible(750 * time.Millisecond)
	postImg, pErr := sess.Capture()
	if pErr != nil || ClassifyFrameState(eng, postImg, cat) != StateRefillModal {
		return true
	}
	if !a.handleRefillModal(sess, eng, cat, scfg, clickBtn) {
		return false
	}
	clickBtn("reward_claim", false)
	_ = sess.SleepInterruptible(750 * time.Millisecond)
	if againImg, aErr := sess.Capture(); aErr == nil && ClassifyFrameState(eng, againImg, cat) == StateRefillModal {
		a.tracker.MarkRefillBlocked()
		clickBtn("refill_cancel", false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		return false
	}
	return true
}

func (a *NavigationAction) handleRewardClaim(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	hasClaim := false
	if img, cErr := sess.Capture(); cErr == nil {
		barTxt, _ := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		_, hasClaim = eng.HasTerm(barTxt, "scarletgambit.claim_rewards")
	}
	wantClaim := scfg.ClaimRewards && hasClaim && !a.tracker.IsRefillBlocked()
	a.tracker.ResetDefeatRetries()
	nowDone := a.tracker.IncrementRunOnce()

	// 连续推图模式胜利后推进难度/角色游标，并统一退出本局回到关卡选择页/大厅切换下一关。
	if scfg.ProgressionMode != ProgressionSingle {
		if wantClaim && a.tryClaimRewardWithRefill(sess, eng, cat, scfg, clickBtn) {
			hasMore := a.tracker.OnProgressionVictory()
			a.diag.Emit("scarletgambit", "progression_victory", map[string]any{
				"claimed":         true,
				"next_difficulty": a.tracker.CurrentTargetDifficulty(),
				"next_character":  a.tracker.CurrentTargetCharacter(),
				"has_more":        hasMore,
			})
			return
		}
		hasMore := a.tracker.OnProgressionVictory()
		a.diag.Emit("scarletgambit", "progression_victory", map[string]any{
			"claimed":         false,
			"next_difficulty": a.tracker.CurrentTargetDifficulty(),
			"next_character":  a.tracker.CurrentTargetCharacter(),
			"has_more":        hasMore,
		})
		if hasClaim {
			clickBtn("reward_skip_and_exit", false)
		} else {
			clickBtn("defeat_exit", false)
		}
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return
	}

	switch {
	case wantClaim:
		if !a.tryClaimRewardWithRefill(sess, eng, cat, scfg, clickBtn) {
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
	// 优先检查是否弹出空闲行程补充弹窗，按策略决定取消或仅安全使用行程计划表
	st := ClassifyFrameState(eng, img, cat)
	if st == StateRefillModal {
		scfg, _, _ := a.tracker.Snapshot()
		_ = a.handleRefillModal(sess, eng, cat, scfg, clickBtn)
		return
	}
	modalTxt, _ := eng.OCRText(img, contract.Rect{X: 360, Y: 245, W: 560, H: 215}, contract.AnchorCenter, false)
	if _, hit := eng.HasTerm(modalTxt, "scarletgambit.overlay_resume"); hit {
		_ = a.bus.ClickRef(sess, 755, 426, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		return
	}
	clickBtn("neutral_continue", false)
	_ = sess.SleepInterruptible(350 * time.Millisecond)
}

// isLevelSelectTopLeft 快速判定左上角是否已处于「关卡选择」界面，防止大厅选人动作误操作关卡选择页。
func isLevelSelectTopLeft(eng *vision.Engine, img *image.RGBA, cat *Catalog) bool {
	if eng == nil || img == nil || cat == nil {
		return false
	}
	roi, ok := cat.UI.ROIs["state_top_left"]
	if !ok {
		return false
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorLeft, false)
	if err != nil {
		return false
	}
	_, hit := eng.HasTerm(txt, "scarletgambit.level_select_title")
	return hit
}

func (a *NavigationAction) selectLobbyCharacter(sess *platform.Session, eng *vision.Engine, cat *Catalog, target string) (found bool, stillInLobby bool) {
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
			return false, true
		}
		if isLevelSelectTopLeft(eng, img, cat) {
			return false, false
		}
		txt, _ := eng.OCRText(img, roi, contract.AnchorLeft, false)
		if _, hit := vision.ContainsAnyNormalized(txt, kws); hit {
			a.tracker.SetDetectedCharacter(target)
			return true, true
		}
		if !hasNext {
			return false, true
		}
		_ = a.bus.ClickRef(sess, nextXY[0], nextXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(320 * time.Millisecond)
	}
	return false, true
}

func evaluateRefillScheduleModal(descTxt, statusTxt, confirmTxt, modalTxt string) (bool, string) {
	allTxt := descTxt + " " + statusTxt + " " + modalTxt
	if kw, paid := vision.ContainsAnyNormalized(allTxt, platform.AllLocaleTerms("refill.blocked_currency")); paid {
		return false, "paid_or_crystal:" + kw
	}
	if _, full := vision.ContainsAnyNormalized(statusTxt+" "+modalTxt, platform.AllLocaleTerms("refill.already_full")); full {
		return false, "already_full"
	}
	if _, hasItem := vision.ContainsAnyNormalized(descTxt, platform.AllLocaleTerms("refill.schedule_item")); !hasItem {
		return false, "missing_schedule_item"
	}
	if _, hasConfirm := vision.ContainsAnyNormalized(confirmTxt, platform.AllLocaleTerms("common.confirm")); !hasConfirm {
		return false, "missing_confirm_btn"
	}
	return true, "schedule_item_ok"
}

func (a *NavigationAction) handleRefillModal(sess *platform.Session, eng *vision.Engine, _ *Catalog, scfg SessionConfig, clickBtn func(string, bool)) bool {
	if !IsScheduleItemRefillAllowed(scfg) || a.tracker.IsRefillBlocked() {
		a.tracker.MarkRefillBlocked()
		clickBtn("refill_cancel", false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		a.diag.Emit("scarletgambit", "refill_blocked", map[string]any{"policy": scfg.FreeTimeRefill, "reason": "policy_none"})
		return false
	}
	// 点击左卡「行程计划表」(592,300) 并核验说明行、状态行与确认按钮（实证自 14d_freetime_refill_modal.png）
	_ = a.bus.ClickRef(sess, 592, 300, contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(260 * time.Millisecond)
	img, err := sess.Capture()
	if err != nil {
		a.tracker.MarkRefillBlocked()
		clickBtn("refill_cancel", false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		return false
	}
	descTxt, _ := eng.OCRText(img, contract.Rect{X: 480, Y: 365, W: 320, H: 36}, contract.AnchorCenter, false)
	statusTxt, _ := eng.OCRText(img, contract.Rect{X: 540, Y: 430, W: 200, H: 40}, contract.AnchorCenter, false)
	confirmTxt, _ := eng.OCRText(img, contract.Rect{X: 648, Y: 483, W: 210, H: 40}, contract.AnchorCenter, false)
	modalTxt, _ := eng.OCRText(img, contract.Rect{X: 310, Y: 180, W: 560, H: 290}, contract.AnchorCenter, false)

	allow, reason := evaluateRefillScheduleModal(descTxt, statusTxt, confirmTxt, modalTxt)
	if !allow {
		a.tracker.MarkRefillBlocked()
		clickBtn("refill_cancel", false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
		a.diag.Emit("scarletgambit", "refill_blocked", map[string]any{"policy": scfg.FreeTimeRefill, "reason": reason})
		return false
	}
	_ = a.bus.ClickRef(sess, 754, 503, contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(600 * time.Millisecond)
	a.diag.Emit("scarletgambit", "refill_schedule_item_confirmed", map[string]any{"policy": scfg.FreeTimeRefill})
	return true
}
