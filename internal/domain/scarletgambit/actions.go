package scarletgambit

import (
	"encoding/json"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type SessionConfig struct {
	Difficulty        int    `json:"difficulty"`
	Character         string `json:"character"`
	Runs              int    `json:"runs"`
	FinaleMode        string `json:"finale_mode"`
	ClaimRewards      bool   `json:"claim_rewards"`
	ReorderInformants bool   `json:"reorder_informants"`
	DryRun            bool   `json:"dry_run"`
}

// RuntimeTracker holds run-scoped Scarlet Gambit configuration and round counters across pipeline ticks.
type RuntimeTracker struct {
	mu               sync.Mutex
	cfg              SessionConfig
	runsCompleted    int
	rerollsInShop    int
	runCounted       bool
	lastShopSlot     int
	lastShopInfo     int
	lastShopAttempts int
	shopBlacklist    map[int]bool
}

func NewRuntimeTracker() *RuntimeTracker {
	return &RuntimeTracker{
		cfg: SessionConfig{
			Difficulty:   1,
			Character:    "auto",
			Runs:         1,
			FinaleMode:   "auto",
			ClaimRewards: true,
		},
		lastShopSlot:  -1,
		shopBlacklist: map[int]bool{},
	}
}

func (rt *RuntimeTracker) Configure(cfg SessionConfig) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if cfg.Difficulty <= 0 {
		cfg.Difficulty = 1
	}
	if cfg.Runs <= 0 {
		cfg.Runs = 1
	}
	if cfg.Character == "" {
		cfg.Character = "auto"
	}
	if cfg.FinaleMode == "" {
		cfg.FinaleMode = "auto"
	}
	rt.cfg = cfg
	rt.runsCompleted = 0
	rt.rerollsInShop = 0
	rt.runCounted = false
	rt.lastShopSlot = -1
	rt.lastShopAttempts = 0
	rt.shopBlacklist = map[int]bool{}
}

func (rt *RuntimeTracker) RecordShopBuyAttempt(slot, insiderInfo int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if slot == rt.lastShopSlot && insiderInfo == rt.lastShopInfo {
		rt.lastShopAttempts++
		if rt.lastShopAttempts >= 2 {
			rt.shopBlacklist[slot] = true
			return false
		}
		return true
	}
	rt.lastShopSlot = slot
	rt.lastShopInfo = insiderInfo
	rt.lastShopAttempts = 1
	return true
}

func (rt *RuntimeTracker) IsShopSlotBlocked(slot int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.shopBlacklist[slot]
}

func (rt *RuntimeTracker) Snapshot() (SessionConfig, int, int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.cfg, rt.runsCompleted, rt.rerollsInShop
}

func (rt *RuntimeTracker) MarkRunActive() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.runCounted = false
}

func (rt *RuntimeTracker) IncrementRunOnce() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.runCounted {
		rt.runsCompleted++
		rt.runCounted = true
		rt.rerollsInShop = 0
	}
	return rt.runsCompleted
}

func (rt *RuntimeTracker) IncrementReroll() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.rerollsInShop++
}

func (rt *RuntimeTracker) ResetShopRerolls() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.rerollsInShop = 0
	rt.lastShopSlot = -1
	rt.lastShopAttempts = 0
	rt.shopBlacklist = map[int]bool{}
}

// CardAction implements SGCardAction CustomAction (selects play/discard cards via ChooseBestTurnAction and clicks Play/Discard).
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
	cards, rc := ReadBoardSnapshot(eng, img, cat)
	if scfg.Character != "" && scfg.Character != "auto" {
		rc.CharacterID = scfg.Character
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
			_ = sess.SleepInterruptible(260 * time.Millisecond)
			for i := range cards {
				cards[i].Selected = false
			}
		}
	}
	whiteMin := uint8(max(cat.UI.HandGeometry.WhiteRGBThreshold, 195))
	for i, c := range cards {
		if c.Selected != wantSelected[i] {
			_ = a.bus.ClickRef(sess, c.ClickXY.X, c.ClickXY.Y, contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(130 * time.Millisecond)
			if wantSelected[i] {
				if checkImg, cErr := sess.Capture(); cErr == nil {
					if !isCardLifted(checkImg, c.ClickXY.X-36, 72, cat.UI.HandGeometry.LiftYRange, whiteMin) {
						_ = a.bus.ClickRef(sess, c.ClickXY.X, c.ClickXY.Y, contract.AnchorCenter, false)
						_ = sess.SleepInterruptible(140 * time.Millisecond)
					}
				}
			}
		}
	}

	btnKey := "board_play"
	if dec.Kind == ActionDiscard {
		btnKey = "board_discard"
	}
	if xy, ok := cat.UI.Buttons[btnKey]; ok {
		_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(700 * time.Millisecond)
	}
	a.tracker.MarkRunActive()
	a.tracker.ResetShopRerolls()
	return true
}

// ShopAction implements SGShopAction CustomAction.
type ShopAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewShopAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *ShopAction {
	return &ShopAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

func (a *ShopAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	scfg, _, rerolls := a.tracker.Snapshot()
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
	offers, rerollCost, rc := ReadShopOffers(eng, img, cat)
	for i := range offers {
		if a.tracker.IsShopSlotBlocked(offers[i].SlotIndex) {
			offers[i].SoldOut = true
		}
	}
	if scfg.Character != "" && scfg.Character != "auto" {
		rc.CharacterID = scfg.Character
	}
	dec := PlanShopStep(offers, rerollCost, rerolls, rc, cat)
	if dec.BuySlotIndex >= 0 && dec.BuySlotIndex < len(cat.UI.ShopSlots) {
		if a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, rc.InsiderInfo) {
			pt := cat.UI.ShopSlots[dec.BuySlotIndex].PurchasePoint
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(550 * time.Millisecond)
			return true
		}
	}
	if dec.Reroll {
		if xy, ok := cat.UI.Buttons["shop_reroll"]; ok {
			a.tracker.IncrementReroll()
			_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(550 * time.Millisecond)
			return true
		}
	}
	if xy, ok := cat.UI.Buttons["shop_next_round"]; ok {
		a.tracker.ResetShopRerolls()
		_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(700 * time.Millisecond)
	}
	return true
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
		}
		clickBtn("lobby_challenge", false)
		_ = sess.SleepInterruptible(700 * time.Millisecond)

	case "level_select":
		a.tracker.MarkRunActive()
		diff := clamp(scfg.Difficulty, 1, max(cat.UI.DifficultyButtons.Count, 8))
		pt := difficultyButtonPoint(cat, diff)
		if pt[0] > 0 {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(450 * time.Millisecond)
			if img, cErr := sess.Capture(); cErr == nil && !matchesDifficultyHeader(eng, img, cat, diff) {
				_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(450 * time.Millisecond)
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
		_ = sess.SleepInterruptible(900 * time.Millisecond)

	case "round_start":
		a.tracker.MarkRunActive()
		clickBtn("neutral_continue", false)
		_ = sess.SleepInterruptible(500 * time.Millisecond)

	case "scarlet_finale_prompt":
		wantFinale := scfg.FinaleMode == "finale" || (scfg.FinaleMode == "auto" && scfg.ClaimRewards)
		if wantFinale {
			clickBtn("scarlet_finale_continue", false)
		} else {
			clickBtn("scarlet_finale_tally", false)
		}
		_ = sess.SleepInterruptible(700 * time.Millisecond)

	case "reward_claim":
		a.handleRewardClaim(sess, eng, cat, scfg, clickBtn)

	case "defeat_actions":
		nowDone := a.tracker.IncrementRunOnce()
		if nowDone < scfg.Runs {
			clickBtn("defeat_try_again", false)
		} else {
			clickBtn("defeat_exit", false)
		}
		_ = sess.SleepInterruptible(800 * time.Millisecond)

	case "dismiss_overlay":
		a.handleDismissOverlay(sess, eng, cat, clickBtn)

	case "loading", "round_success", "victory_summary", "defeat_summary", "unknown_recover":
		if slices.Contains([]string{"round_success", "victory_summary", "defeat_summary"}, cmdParam.Command) {
			clickBtn("neutral_continue", false)
		}
		wait := cmdParam.WaitS
		if wait <= 0 {
			wait = 0.45
		}
		_ = sess.SleepInterruptible(time.Duration(wait * float64(time.Second)))
	default:
		clickBtn("neutral_continue", false)
	}
	return true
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
	nowDone := a.tracker.IncrementRunOnce()
	switch {
	case scfg.ClaimRewards && hasClaim:
		clickBtn("reward_claim", false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
	case !hasClaim && nowDone < scfg.Runs:
		clickBtn("defeat_try_again", false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case !hasClaim:
		clickBtn("defeat_exit", false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case nowDone < scfg.Runs:
		clickBtn("reward_try_again", false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	default:
		clickBtn("reward_skip_and_exit", false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	}
}

func (a *NavigationAction) handleDismissOverlay(sess *platform.Session, eng *vision.Engine, cat *Catalog, clickBtn func(string, bool)) {
	img, cErr := sess.Capture()
	if cErr != nil {
		clickBtn("neutral_continue", false)
		return
	}
	modalTxt, _ := eng.OCRText(img, contract.Rect{X: 360, Y: 245, W: 560, H: 215}, contract.AnchorCenter, false)
	if _, hit := vision.ContainsAnyNormalized(modalTxt, []string{"未完成", "继续", "确认", "resume", "confirm"}); hit {
		_ = a.bus.ClickRef(sess, 755, 426, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return
	}
	switch ClassifyFrameState(eng, img, cat) {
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
	_ = sess.SleepInterruptible(500 * time.Millisecond)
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
			return
		}
		if !hasNext {
			return
		}
		_ = a.bus.ClickRef(sess, nextXY[0], nextXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(400 * time.Millisecond)
	}
}
