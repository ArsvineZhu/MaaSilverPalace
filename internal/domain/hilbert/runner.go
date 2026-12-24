package hilbert

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type Layout struct {
	ROIs                map[string][4]int   `json:"rois"`
	ClickPoints         map[string][2]int   `json:"click_points"`
	TierPositions       [][2]int            `json:"tier_positions"`
	DifficultyPositions [][2]int            `json:"difficulty_positions"`
	CardPositions       [][2]int            `json:"card_positions"`
	CardBoxes           [][4]int            `json:"card_boxes"`
	ShopCourtesySlots   [][2]int            `json:"shop_courtesy_slots"`
	ShopCatalystSlots   [][2]int            `json:"shop_catalyst_slots"`
	OCRKeywords         map[string][]string `json:"ocr_keywords"`
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "hilbert", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read hilbert layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse hilbert layout.json", err)
	}
	return lay, nil
}

type RunParams struct {
	Tier                  int     `json:"tier"`
	Difficulty            int     `json:"difficulty"`
	MaxRooms              int     `json:"max_rooms"`
	MainDPSSlot           int     `json:"main_dps_slot"`
	PreferredCardIndex    int     `json:"preferred_card_index"`
	RouteStrategy         string  `json:"route_strategy"` // "balanced" | "fast_safe" | "combat_max"
	UseCatalystRefresh    bool    `json:"use_catalyst_refresh"`
	UseShop               bool    `json:"use_shop"`
	UseSettingsGuard      bool    `json:"use_settings_guard"`
	RestoreSettingsOnExit bool    `json:"restore_settings_on_exit"`
	CombatTimeoutS        float64 `json:"combat_timeout_s"`
	SessionTimeoutS       float64 `json:"session_timeout_s"`
	DryRun                bool    `json:"dry_run"`
}

func DefaultParams() RunParams {
	return RunParams{
		Tier:                  1,
		Difficulty:            1,
		MaxRooms:              8,
		MainDPSSlot:           0,
		PreferredCardIndex:    0,
		RouteStrategy:         "balanced",
		UseCatalystRefresh:    true,
		UseShop:               true,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		CombatTimeoutS:        180.0,
		SessionTimeoutS:       900.0,
	}
}

type RunResult struct {
	Succeeded    bool   `json:"succeeded"`
	RoomsCleared int    `json:"rooms_cleared"`
	StopReason   string `json:"stop_reason,omitempty"`
}

type runState struct {
	res           RunResult
	exitingRun    bool
	sgApplied     bool
	squadScanned  bool
	carry         CharacterSynergy
	mainSlot      int
	mainCharID    string
	squadRoles    []c3.SquadSlotRole
	avatarMatcher *vision.AvatarMatcher
	nav           NavState
	shopDoneRoom  int
	lastRoomNum   int
	unknownStreak int
}

func Execute(sess *platform.Session, bus *platform.InputBus, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || sess == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	st := &runState{carry: CharacterSynergy{ElementCN: "燃烧"}, mainSlot: max(p.MainDPSSlot, 1)}
	applyGuardOnWorld := func() {
		if !p.UseSettingsGuard || st.sgApplied {
			return
		}
		sg, _ = ariadne.NewSettingsGuard()
		if sg != nil {
			snap, _ = sg.Apply(eng, bus, true, true)
			st.sgApplied = true
		}
	}
	defer func() {
		if st.sgApplied && p.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, bus, snap, true, true)
		}
	}()

	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), c3.NewRadarSensor(c3Lay), servo, sess.Config().C3.Combat)
	router, _ := ariadne.NewRouter(sess.Config().Navigation)
	syns := LoadCharacterSynergies(sess.Paths().DataPath())
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(sess.Paths().ResourceRoot(), "base", "image", "avatars"))
	st.avatarMatcher = avatarMatcher

	deadline := time.Now().Add(time.Duration(max(p.SessionTimeoutS, 30.0) * float64(time.Second)))
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 100)) * time.Millisecond

	for time.Now().Before(deadline) {
		if sess.Stopping() {
			st.res.StopReason = "stopped"
			st.res.Succeeded = true
			return st.res, nil
		}
		img, err := sess.Capture()
		if err != nil {
			return st.res, err
		}
		if matchKW(eng, img, lay.ROIs["refill_modal"], lay.OCRKeywords["refill_guard"]) {
			xy := lay.ClickPoints["refill_cancel"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(400 * time.Millisecond)
			_ = bus.TapKey(sess, platform.VKEscape, 0)
			st.exitingRun = true
			continue
		}
		if !st.squadScanned && avatarMatcher != nil &&
			(matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]) ||
				matchKWAt(eng, img, lay.ROIs["combat_hud"], contract.AnchorRight, lay.OCRKeywords["combat_active"]) ||
				matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_idle"])) {
			st.squadScanned = true
			matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
			st.squadRoles = BuildSquadRolesFromSynergies(syns, matches)
			slot, syn := DetectCarrySynergy(img, avatarMatcher, syns, c3Lay)
			st.carry = syn
			if p.MainDPSSlot <= 0 {
				st.mainSlot = slot
			}
			if st.mainSlot >= 1 && st.mainSlot <= 4 && matches[st.mainSlot-1].Hit {
				st.mainCharID = matches[st.mainSlot-1].CharID
			} else if syn.ID != "" {
				st.mainCharID = syn.ID
			}
		}
		if done := hilbertStep(sess, bus, eng, act, servo, kernel, router, img, lay, p, applyGuardOnWorld, st); done {
			return st.res, nil
		}
		_ = sess.SleepInterruptible(poll)
	}
	st.res.Succeeded = st.res.RoomsCleared > 0
	st.res.StopReason = "session_timeout"
	return st.res, nil
}

func hilbertStep(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	servo *c3.CameraServo,
	kernel *c3.CombatKernel,
	router *ariadne.Router,
	img *image.RGBA,
	lay Layout,
	p RunParams,
	applyGuardOnWorld func(),
	st *runState,
) bool {
	if progTxt, err := eng.OCRText(img, contract.RectFromArray(lay.ROIs["room_progress"]), contract.AnchorLeft, false); err == nil {
		if cur, _, ok := ParseProgress(progTxt); ok && cur != st.lastRoomNum {
			st.lastRoomNum = cur
			st.nav.Reset()
		}
	}

	if handleHilbertOverlaysAndModals(sess, bus, eng, img, lay, p, st) {
		return false
	}

	switch {
	case matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]):
		st.unknownStreak = 0
		st.nav.Reset()
		_, _ = kernel.Run(sess, c3.CombatKernelConfig{
			Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
			Mode:            c3.CombatModeSimplifiedAssist,
			ArenaMinimap:    true,
			MainDPSSlot:     st.mainSlot,
			MainDPSCharID:   st.mainCharID,
			SquadRoles:      st.squadRoles,
			AvatarMatcher:   st.avatarMatcher,
			IncludeSkill:    true,
			IncludeUltimate: true,
			CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
				if !matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
					return c3.CombatVictory, true
				}
				return "", false
			},
		})
		st.res.RoomsCleared++
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		if p.MaxRooms > 0 && st.res.RoomsCleared >= p.MaxRooms {
			st.exitingRun = true
		}
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_checkout"]):
		st.unknownStreak = 0
		StepRoomObjectApproach(sess, eng, act, servo, img, lay, []string{"退房离店", "退房", "结算"}, &st.nav)
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_event"]):
		st.unknownStreak = 0
		StepRoomObjectApproach(sess, eng, act, servo, img, lay, []string{"随机事件", "事件"}, &st.nav)
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_transition"]):
		st.unknownStreak = 0
		handleRoomTransitionState(sess, bus, eng, act, servo, img, lay, p, st)
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_idle"]) ||
		matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_idle"]):
		st.unknownStreak = 0
		if st.exitingRun || (p.MaxRooms > 0 && st.res.RoomsCleared >= p.MaxRooms) {
			st.exitingRun = true
			_ = bus.TapKey(sess, platform.VKEscape, 0)
			_ = sess.SleepInterruptible(800 * time.Millisecond)
		} else {
			StepRoomObjectApproach(sess, eng, act, servo, img, lay, []string{"战斗", "开启战斗"}, &st.nav)
		}
	case matchKWAt(eng, img, lay.ROIs["checkin_action"], contract.AnchorRight, lay.OCRKeywords["tier_select"]):
		st.unknownStreak = 0
		handleTierSelect(sess, bus, eng, img, lay, p, st.exitingRun)
	case matchKWAt(eng, img, lay.ROIs["zone_left_rail"], contract.AnchorLeft, lay.OCRKeywords["zone_lobby"]):
		st.unknownStreak = 0
		handleZoneLobby(sess, bus, lay, p, st.exitingRun)
	case matchKWAt(eng, img, [4]int{950, 620, 260, 70}, contract.AnchorRight, []string{"快速移动", "fasttravel"}):
		st.unknownStreak = 0
		_ = bus.ClickRef(sess, 1083, 658, contract.AnchorRight, false)
		_ = sess.SleepInterruptible(2000 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["todo_tab_bar"], lay.OCRKeywords["todo_panel"]):
		st.unknownStreak = 0
		tabXY := lay.ClickPoints["hilbert_tab"]
		_ = bus.ClickRef(sess, tabXY[0], tabXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(700 * time.Millisecond)
		cardXY := lay.ClickPoints["hilbert_card"]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1800 * time.Millisecond)
	case matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]):
		return handleHilbertWorldIdle(sess, bus, eng, act, router, img, lay, p, applyGuardOnWorld, st)
	case matchKW(eng, img, [4]int{200, 280, 920, 200}, []string{"城中大事", "脱离卡死", "侦探联盟", "City Events", "Unstuck"}):
		st.unknownStreak = 0
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
	default:
		handleEventDialogueOrIdle(sess, bus, eng, img, lay, st)
	}
	return false
}

func handleHilbertOverlaysAndModals(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, p RunParams, st *runState) bool {
	switch {
	case matchKWAt(eng, img, lay.ROIs["loading"], contract.AnchorProportional, lay.OCRKeywords["loading"]):
		st.unknownStreak = 0
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["weekly_title"], lay.OCRKeywords["weekly_modal"]):
		st.unknownStreak = 0
		xy := lay.ClickPoints["close_x"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["settlement"]) ||
		matchKW(eng, img, lay.ROIs["banner"], lay.OCRKeywords["settlement"]):
		st.unknownStreak = 0
		handleSettlement(sess, bus, eng, img, lay, &st.exitingRun)
	case matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["defeat_settle"]):
		st.unknownStreak = 0
		xy := lay.ClickPoints["defeat_settle"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
		st.exitingRun = true
	case matchKW(eng, img, lay.ROIs["exit_confirm_title"], lay.OCRKeywords["exit_confirm"]):
		st.unknownStreak = 0
		xy := lay.ClickPoints["exit_confirm_ok"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["pause_actions"], lay.OCRKeywords["pause_menu"]):
		st.unknownStreak = 0
		xy := lay.ClickPoints["pause_exit"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["catalyst_reforge"]):
		st.unknownStreak = 0
		st.nav.Reset()
		xy := lay.ClickPoints["card_confirm"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(1600 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["catalyst_pick"]):
		st.unknownStreak = 0
		st.nav.Reset()
		handleSmartCardPick(sess, bus, eng, img, lay, p, st.carry, true)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["courtesy_pick"]) ||
		matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["souvenir_pick"]):
		st.unknownStreak = 0
		st.nav.Reset()
		handleSmartCardPick(sess, bus, eng, img, lay, p, st.carry, false)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["shop_screen"]):
		st.unknownStreak = 0
		handleShopModal(sess, bus, eng, lay, st.carry)
		if st.lastRoomNum > 0 {
			st.shopDoneRoom = st.lastRoomNum
		}
	default:
		return false
	}
	return true
}

func handleHilbertWorldIdle(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, act *c3.Actuators, router *ariadne.Router, img *image.RGBA, lay Layout, p RunParams, applyGuardOnWorld func(), st *runState) bool {
	st.unknownStreak = 0
	st.nav.Reset()
	if st.exitingRun {
		st.res.Succeeded = st.res.RoomsCleared > 0
		st.res.StopReason = "settled"
		return true
	}
	if !st.sgApplied && p.UseSettingsGuard {
		applyGuardOnWorld()
		return false
	}
	switch {
	case matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]):
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(3200 * time.Millisecond)
	case router != nil && router.Goto(eng, bus, ariadne.URIMenuTodo) == nil:
		return false
	default:
		_ = bus.TapKey(sess, platform.VKF2, 0)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
	}
	return false
}

func handleRoomTransitionState(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	servo *c3.CameraServo,
	img *image.RGBA,
	lay Layout,
	p RunParams,
	st *runState,
) {
	if st.exitingRun || (p.MaxRooms > 0 && st.res.RoomsCleared >= p.MaxRooms) {
		st.exitingRun = true
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return
	}
	// Inside Supply Shop room (4/8 etc.): heal 100% and shop once before walking through exit door.
	if p.UseShop && st.lastRoomNum > 0 && st.shopDoneRoom != st.lastRoomNum &&
		(matchKW(eng, img, lay.ROIs["door_scan"], lay.OCRKeywords["room_shop"]) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_shop"])) {
		if matchKW(eng, img, lay.ROIs["interact_prompt"], []string{"恢复生命值", "购买"}) {
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			return
		}
		StepRoomObjectApproach(sess, eng, act, servo, img, lay, lay.OCRKeywords["room_shop"], &st.nav)
		return
	}
	if st.nav.BlindTurns >= 14 {
		st.exitingRun = true
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return
	}
	StepRoomDoorTransition(sess, eng, act, servo, img, lay, p.RouteStrategy, &st.nav)
}

func handleSmartCardPick(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, p RunParams, carry CharacterSynergy, isCatalyst bool) {
	evals := EvaluateCards(eng, img, lay, carry, isCatalyst)
	best := BestCard(evals, p.PreferredCardIndex)
	if isCatalyst && p.UseCatalystRefresh {
		metaTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_meta"]), contract.AnchorRight, false)
		btnTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_btn"]), contract.AnchorRight, false)
		tkTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_tickets"]), contract.AnchorRight, false)
		if cost, rem, ok := ParseRefreshInfo(metaTxt, btnTxt, lay.OCRKeywords["refresh_btn"]); ok && ShouldRefreshCatalyst(best, ParseTickets(tkTxt), cost, rem) {
			refXY := lay.ClickPoints["card_refresh"]
			_ = bus.ClickRef(sess, refXY[0], refXY[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			return
		}
	}
	if len(lay.CardPositions) > 0 {
		idx := min(max(best.Index, 0), len(lay.CardPositions)-1)
		cardXY := lay.CardPositions[idx]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
	}
	confirmXY := lay.ClickPoints["card_confirm"]
	_ = bus.ClickRef(sess, confirmXY[0], confirmXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(1600 * time.Millisecond)
}

func handleShopModal(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, lay Layout, carry CharacterSynergy) {
	buyXY := lay.ClickPoints["shop_buy"]
	// 1. Buy all affordable Courtesy Cards (zero slot cap, pure passive stats).
	for _, slot := range lay.ShopCourtesySlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(500 * time.Millisecond)
	}
	// 2. Inspect Catalysts and buy any that synergize with carry element or core DPS tags.
	for _, slot := range lay.ShopCatalystSlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		curImg, err := sess.Capture()
		if err != nil {
			break
		}
		desc, _ := eng.OCRText(curImg, contract.RectFromArray(lay.ROIs["shop_desc"]), contract.AnchorRight, false)
		if scoreCardText(0, desc, "blue", carry, true).Score >= 32 {
			_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(500 * time.Millisecond)
		}
	}
	_ = bus.TapKey(sess, platform.VKEscape, 0)
	_ = sess.SleepInterruptible(700 * time.Millisecond)
}

func handleEventDialogueOrIdle(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, st *runState) {
	// Random event right-side choice buttons appear at [840, 270, 340, 260].
	if lines, err := eng.OCR(img, contract.RectFromArray(lay.ROIs["event_choices"]), contract.AnchorRight, false); err == nil && len(lines) > 0 {
		for _, ln := range lines {
			if len([]rune(ln.Text)) >= 2 {
				c := ln.Box.Center()
				_ = sess.ClickActual(c.X, c.Y, false)
				_ = sess.SleepInterruptible(700 * time.Millisecond)
				st.unknownStreak = 0
				return
			}
		}
	}
	// Random event dialogue box at bottom center requires left click (Space does not advance it).
	if dlg, err := eng.OCRText(img, contract.RectFromArray(lay.ROIs["event_dialogue"]), contract.AnchorCenter, false); err == nil && len([]rune(dlg)) >= 6 {
		xy := lay.ClickPoints["event_advance"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
		st.unknownStreak = 0
		return
	}
	st.unknownStreak++
	if st.unknownStreak >= 8 {
		xy := lay.ClickPoints["neutral_dismiss"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		st.unknownStreak = 0
	}
}

func handleZoneLobby(sess *platform.Session, bus *platform.InputBus, lay Layout, p RunParams, exitingRun bool) {
	if exitingRun {
		xy := lay.ClickPoints["close_x"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return
	}
	if len(lay.TierPositions) > 0 {
		tIdx := min(max(p.Tier-1, 0), len(lay.TierPositions)-1)
		tXY := lay.TierPositions[tIdx]
		_ = bus.ClickRef(sess, tXY[0], tXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
	}
}

func handleSettlement(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, exitingRun *bool) {
	if matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["exit_confirm"]) ||
		matchKW(eng, img, lay.ROIs["banner"], lay.OCRKeywords["exit_confirm"]) {
		xy := lay.ClickPoints["exit_confirm_ok"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		*exitingRun = true
		return
	}
	xy := lay.ClickPoints["settlement_close"]
	_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(1200 * time.Millisecond)
	*exitingRun = true
}

func handleTierSelect(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, p RunParams, exitingRun bool) {
	if exitingRun {
		xy := lay.ClickPoints["close_x"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return
	}
	isResume := matchKW(eng, img, lay.ROIs["checkin_action"], []string{"续订客房"})
	if !isResume && len(lay.DifficultyPositions) > 0 {
		dIdx := min(max(p.Difficulty-1, 0), len(lay.DifficultyPositions)-1)
		dXY := lay.DifficultyPositions[dIdx]
		_ = bus.ClickRef(sess, dXY[0], dXY[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(450 * time.Millisecond)
	}
	inXY := lay.ClickPoints["checkin_btn"]
	_ = bus.ClickRef(sess, inXY[0], inXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(2200 * time.Millisecond)
}

func matchKW(eng *vision.Engine, img *image.RGBA, roi [4]int, kws []string) bool {
	return matchKWAt(eng, img, roi, contract.AnchorCenter, kws)
}

func matchKWAt(eng *vision.Engine, img *image.RGBA, roi [4]int, anchor contract.AnchorMode, kws []string) bool {
	if len(kws) == 0 {
		return false
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), anchor, false)
	if err != nil {
		return false
	}
	_, hit := vision.ContainsAnyNormalized(txt, kws)
	return hit
}

// HilbertRunAction implements SP_HilbertRun CustomAction.
type HilbertRunAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewHilbertRunAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *HilbertRunAction {
	return &HilbertRunAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*HilbertRunAction)(nil)

func (a *HilbertRunAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := DefaultParams()
	_ = sess.DecodeActionParams(arg, &p)
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("hilbert", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	res, runErr := Execute(sess, a.bus, lay, p)
	if runErr != nil {
		a.diag.Emit("hilbert", "run_error", map[string]any{"err": runErr.Error()})
		return false
	}
	a.diag.Emit("hilbert", "run_finished", map[string]any{"rooms": res.RoomsCleared, "reason": res.StopReason})
	return res.Succeeded
}
