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
		MaxRooms:              3,
		MainDPSSlot:           1,
		PreferredCardIndex:    1,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		CombatTimeoutS:        150.0,
		SessionTimeoutS:       600.0,
	}
}

type RunResult struct {
	Succeeded    bool   `json:"succeeded"`
	RoomsCleared int    `json:"rooms_cleared"`
	StopReason   string `json:"stop_reason,omitempty"`
}

func Execute(sess *platform.Session, bus *platform.InputBus, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || sess == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false
	applyGuardOnWorld := func() {
		if !p.UseSettingsGuard || sgApplied {
			return
		}
		sg, _ = ariadne.NewSettingsGuard()
		if sg != nil {
			snap, _ = sg.Apply(eng, bus, true, true)
			sgApplied = true
		}
	}
	defer func() {
		if sgApplied && p.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, bus, snap, true, true)
		}
	}()

	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), c3.NewRadarSensor(c3Lay), servo, sess.Config().C3.Combat)
	router, _ := ariadne.NewRouter(sess.Config().Navigation)

	deadline := time.Now().Add(time.Duration(max(p.SessionTimeoutS, 30.0) * float64(time.Second)))
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 100)) * time.Millisecond
	var res RunResult
	exitingRun := false
	transitionSteps := 0

	for time.Now().Before(deadline) {
		if sess.Stopping() {
			res.StopReason = "stopped"
			res.Succeeded = true
			return res, nil
		}
		img, err := sess.Capture()
		if err != nil {
			return res, err
		}

		if done := hilbertStep(sess, bus, eng, act, kernel, router, img, lay, p, applyGuardOnWorld, &res, &exitingRun, &transitionSteps, &sgApplied); done {
			return res, nil
		}
		_ = sess.SleepInterruptible(poll)
	}
	res.Succeeded = res.RoomsCleared > 0
	res.StopReason = "session_timeout"
	return res, nil
}

func hilbertStep(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	kernel *c3.CombatKernel,
	router *ariadne.Router,
	img *image.RGBA,
	lay Layout,
	p RunParams,
	applyGuardOnWorld func(),
	res *RunResult,
	exitingRun *bool,
	transitionSteps *int,
	sgApplied *bool,
) bool {
	switch {
	case matchKWAt(eng, img, lay.ROIs["loading"], contract.AnchorProportional, lay.OCRKeywords["loading"]):
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["weekly_title"], lay.OCRKeywords["weekly_modal"]):
		xy := lay.ClickPoints["close_x"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["settlement"]) ||
		matchKW(eng, img, lay.ROIs["banner"], lay.OCRKeywords["settlement"]):
		handleSettlement(sess, bus, eng, img, lay, exitingRun)
	case matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["defeat_settle"]):
		xy := lay.ClickPoints["defeat_settle"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
		*exitingRun = true
	case matchKW(eng, img, lay.ROIs["exit_confirm_title"], lay.OCRKeywords["exit_confirm"]):
		xy := lay.ClickPoints["exit_confirm_ok"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["pause_actions"], lay.OCRKeywords["pause_menu"]):
		xy := lay.ClickPoints["pause_exit"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["catalyst_pick"]) ||
		matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["courtesy_pick"]):
		*transitionSteps = 0
		handleCardPick(sess, bus, lay, p.PreferredCardIndex)
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["shop_or_event"]):
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(700 * time.Millisecond)
	case matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]):
		*transitionSteps = 0
		_, _ = kernel.Run(sess, c3.CombatKernelConfig{
			Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
			Mode:            c3.CombatModeSimplifiedAssist,
			ArenaMinimap:    true,
			MainDPSSlot:     p.MainDPSSlot,
			IncludeSkill:    true,
			IncludeUltimate: true,
			CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
				if !matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
					return c3.CombatVictory, true
				}
				return "", false
			},
		})
		res.RoomsCleared++
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		if res.RoomsCleared >= max(p.MaxRooms, 1) {
			*exitingRun = true
		}
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_transition"]):
		handleRoomTransition(sess, bus, eng, act, img, lay, p, res.RoomsCleared, exitingRun, transitionSteps)
	case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_idle"]) ||
		matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_idle"]):
		*transitionSteps = 0
		if *exitingRun || res.RoomsCleared >= max(p.MaxRooms, 1) {
			*exitingRun = true
			_ = bus.TapKey(sess, platform.VKEscape, 0)
			_ = sess.SleepInterruptible(700 * time.Millisecond)
		} else {
			if !matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_idle"]) &&
				!matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]) {
				_ = act.StepMove(sess, c3.MoveForward, 550)
			}
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
		}
	case matchKWAt(eng, img, lay.ROIs["checkin_action"], contract.AnchorRight, lay.OCRKeywords["tier_select"]):
		handleTierSelect(sess, bus, eng, img, lay, p, *exitingRun)
	case matchKWAt(eng, img, lay.ROIs["zone_left_rail"], contract.AnchorLeft, lay.OCRKeywords["zone_lobby"]):
		if *exitingRun {
			xy := lay.ClickPoints["close_x"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
		} else if len(lay.TierPositions) > 0 {
			tIdx := min(max(p.Tier-1, 0), len(lay.TierPositions)-1)
			tXY := lay.TierPositions[tIdx]
			_ = bus.ClickRef(sess, tXY[0], tXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(800 * time.Millisecond)
		}
	case matchKWAt(eng, img, [4]int{950, 620, 260, 70}, contract.AnchorRight, []string{"快速移动", "fasttravel"}):
		_ = bus.ClickRef(sess, 1083, 658, contract.AnchorRight, false)
		_ = sess.SleepInterruptible(2000 * time.Millisecond)
	case matchKW(eng, img, lay.ROIs["todo_tab_bar"], lay.OCRKeywords["todo_panel"]):
		tabXY := lay.ClickPoints["hilbert_tab"]
		_ = bus.ClickRef(sess, tabXY[0], tabXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(700 * time.Millisecond)
		cardXY := lay.ClickPoints["hilbert_card"]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
	case matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]):
		*transitionSteps = 0
		if *exitingRun {
			res.Succeeded = res.RoomsCleared > 0
			res.StopReason = "settled"
			return true
		}
		if !*sgApplied && p.UseSettingsGuard {
			applyGuardOnWorld()
			return false
		}
		switch {
		case matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]):
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1000 * time.Millisecond)
		case router != nil && router.Goto(eng, bus, ariadne.URIMenuTodo) == nil:
			return false
		default:
			_ = bus.TapKey(sess, platform.VKF2, 0)
			_ = sess.SleepInterruptible(1000 * time.Millisecond)
		}
	case matchKW(eng, img, [4]int{200, 280, 920, 200}, []string{"城中大事", "脱离卡死", "侦探联盟", "City Events", "Unstuck"}):
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
	}
	return false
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

func handleCardPick(sess *platform.Session, bus *platform.InputBus, lay Layout, preferred int) {
	if len(lay.CardPositions) > 0 {
		idx := min(max(preferred, 0), len(lay.CardPositions)-1)
		cardXY := lay.CardPositions[idx]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(400 * time.Millisecond)
	}
	confirmXY := lay.ClickPoints["card_confirm"]
	_ = bus.ClickRef(sess, confirmXY[0], confirmXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(800 * time.Millisecond)
}

func handleRoomTransition(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	img *image.RGBA,
	lay Layout,
	p RunParams,
	roomsCleared int,
	exitingRun *bool,
	transitionSteps *int,
) {
	if *exitingRun || roomsCleared >= max(p.MaxRooms, 1) {
		*exitingRun = true
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return
	}
	_ = act.WithLease(sess, func() error {
		if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_transition"]) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], []string{"门", "进入", "前往", "房间"}) {
			*transitionSteps = 0
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1500 * time.Millisecond)
			_ = act.StepMove(sess, c3.MoveForward, 1100)
			_ = sess.SleepInterruptible(1500 * time.Millisecond)
			return nil
		}
		*transitionSteps++
		if *transitionSteps >= 16 {
			*exitingRun = true
			_ = bus.TapKey(sess, platform.VKEscape, 0)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			return nil
		}
		if *transitionSteps == 1 {
			_ = act.TapInteract(sess)
			_ = act.StepMove(sess, c3.MoveForward, 900)
			_ = sess.SleepInterruptible(600 * time.Millisecond)
			return nil
		}
		_ = act.StepMove(sess, c3.MoveBackward, 650)
		_ = act.RotateCamera(sess, 460, 0)
		_ = act.StepMove(sess, c3.MoveForward, 900)
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return nil
	})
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
		_ = sess.SleepInterruptible(400 * time.Millisecond)
	}
	inXY := lay.ClickPoints["checkin_btn"]
	_ = bus.ClickRef(sess, inXY[0], inXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(1800 * time.Millisecond)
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
