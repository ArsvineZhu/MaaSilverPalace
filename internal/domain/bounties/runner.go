package bounties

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

const clueEyeTemplateRel = "bounties/clue_eye_marker.png"

type Layout struct {
	MarkerTemplate   string              `json:"marker_template"`
	ROIs             map[string][4]int   `json:"rois"`
	ClickPoints      map[string][2]int   `json:"click_points"`
	SubNodePositions [][2]int            `json:"sub_node_positions"`
	OCRKeywords      map[string][]string `json:"ocr_keywords"`
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "bounties", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read bounties layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse bounties layout.json", err)
	}
	return lay, nil
}

type RunParams struct {
	Scope                 string  `json:"scope"` // "all" | "small_only"
	MaxBounties           int     `json:"max_bounties"`
	MaxSmall              int     `json:"max_small"`
	MainDPSSlot           int     `json:"main_dps_slot"`
	UseSettingsGuard      bool    `json:"use_settings_guard"`
	RestoreSettingsOnExit bool    `json:"restore_settings_on_exit"`
	CombatTimeoutS        float64 `json:"combat_timeout_s"`
	SessionTimeoutS       float64 `json:"session_timeout_s"`
	AttackHoldMs          int     `json:"attack_hold_ms"`
	DryRun                bool    `json:"dry_run"`
}

func DefaultParams() RunParams {
	return RunParams{
		Scope:                 "all",
		MaxBounties:           3,
		MaxSmall:              5,
		MainDPSSlot:           1,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		CombatTimeoutS:        120.0,
		SessionTimeoutS:       480.0,
		AttackHoldMs:          70,
	}
}

type RunResult struct {
	Succeeded      bool   `json:"succeeded"`
	SmallCompleted int    `json:"small_completed"`
	BigCompleted   int    `json:"big_completed"`
	StopReason     string `json:"stop_reason,omitempty"`
}

// FindClueReticle locates the clue-observation eye reticle via TM_CCOEFF_NORMED >= 0.58 while masking out
// top-right HUD (x>=0.73w, y<0.39h) and bottom-right controls (x>=0.84w, y>=0.87h).
func FindClueReticle(img *image.RGBA, tpl *vision.GrayTemplate) (contract.Point, float64, bool) {
	if img == nil || tpl == nil || !tpl.Valid {
		return contract.Point{}, 0, false
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	hudMaskX := int(float64(w) * 0.73)
	hudMaskH := int(float64(h) * 0.39)
	ctrlMaskX := int(float64(w) * 0.84)
	ctrlMaskY := int(float64(h) * 0.87)
	excludes := []contract.Rect{
		{X: hudMaskX, Y: 0, W: w - hudMaskX, H: hudMaskH},
		{X: ctrlMaskX, Y: ctrlMaskY, W: w - ctrlMaskX, H: h - ctrlMaskY},
	}
	res := vision.MatchTemplateNCC(img, contract.Rect{X: 0, Y: 0, W: w, H: h}, tpl, 0.58, excludes, 2)
	return res.Center, res.Score, res.Hit
}

func Execute(sess *platform.Session, bus *platform.InputBus, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || sess == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false
	applyGuardOnWorld := func() bool {
		if !p.UseSettingsGuard || sgApplied {
			return false
		}
		sg, _ = ariadne.NewSettingsGuard()
		if sg != nil {
			snap, _ = sg.Apply(eng, bus, true, true)
			sgApplied = true
			return true
		}
		return false
	}
	defer func() {
		if sgApplied && p.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, bus, snap, true, true)
		}
	}()

	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	radar := c3.NewRadarSensor(c3Lay)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
	engage := c3.NewEngageCombatSkill(eng, act, servo, radar, sess.Config().C3)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), radar, servo, sess.Config().C3.Combat)
	router, _ := ariadne.NewRouter(sess.Config().Navigation)
	clueTpl, _ := eng.LoadTemplate(clueEyeTemplateRel, 0)
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(sess.Paths().ResourceRoot(), "base", "image", "avatars"))
	ultRolesByID := c3.LoadCharacterUltRoles(sess.Paths().DataPath())
	var squadRoles []c3.SquadSlotRole
	mainDPSCharID := ""

	deadline := time.Now().Add(time.Duration(max(p.SessionTimeoutS, 30.0) * float64(time.Second)))
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 100)) * time.Millisecond
	var res RunResult
	subIdx := 0
	boardCycles := 0
	boardSkips := 0
	skipCurrentBoardCard := false
	triedBigOnDetail := false
	subSweepMisses := 0
	seekingBoard := false
	acceptedOnBoard := false
	trackingActive := false
	posterIdx := 0
	boardWalkSteps := 0
	panStep := 0
	unknownStreak := 0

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

		switch {
		case matchKWAt(eng, img, lay.ROIs["loading"], contract.AnchorProportional, lay.OCRKeywords["loading"]):
			unknownStreak = 0
			_ = sess.SleepInterruptible(800 * time.Millisecond)

		case matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["bounty_complete"]):
			unknownStreak = 0
			res.BigCompleted++
			if res.BigCompleted >= max(p.MaxBounties, 1) {
				retXY := lay.ClickPoints["complete_return"]
				_ = bus.ClickRef(sess, retXY[0], retXY[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(1200 * time.Millisecond)
				res.Succeeded = true
				res.StopReason = "quota_reached"
				return res, nil
			}
			otherXY := lay.ClickPoints["complete_other"]
			_ = bus.ClickRef(sess, otherXY[0], otherXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(1500 * time.Millisecond)

		case matchKW(eng, img, lay.ROIs["banner"], lay.OCRKeywords["defeat_banner"]):
			unknownStreak = 0
			revXY := lay.ClickPoints["defeat_revive"]
			_ = bus.ClickRef(sess, revXY[0], revXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(3000 * time.Millisecond)

		case isSmallVictory(eng, img, lay):
			unknownStreak = 0
			res.SmallCompleted++
			gotoXY := lay.ClickPoints["victory_goto"]
			_ = bus.ClickRef(sess, gotoXY[0], gotoXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(1500 * time.Millisecond)

		case matchKW(eng, img, lay.ROIs["clue_hud"], lay.OCRKeywords["clue_observe"]) ||
			matchKW(eng, img, lay.ROIs["clue_finish_btn"], lay.OCRKeywords["clue_complete"]):
			unknownStreak = 0
			panStep = handleBountyClue(sess, bus, eng, act, img, clueTpl, lay, panStep)

		case matchKW(eng, img, lay.ROIs["dialogue_controls"], lay.OCRKeywords["dialogue_controls"]):
			unknownStreak = 0
			handleBountyDialogue(sess, bus, eng, img, lay)

		case matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]):
			unknownStreak = 0
			runBountyCombat(sess, eng, kernel, avatarMatcher, ultRolesByID, c3Lay, lay, img, p, &squadRoles, &mainDPSCharID)

		case matchKWAt(eng, img, lay.ROIs["target_panel_action"], contract.AnchorRight, lay.OCRKeywords["map_fast_travel"]):
			unknownStreak = 0
			if matchKWAt(eng, img, lay.ROIs["map_pin_title"], contract.AnchorRight, lay.OCRKeywords["poster_wall"]) {
				seekingBoard, trackingActive, boardWalkSteps = true, false, 0
			} else {
				seekingBoard, trackingActive = false, true
			}
			xy := lay.ClickPoints["map_fast_travel"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(2200 * time.Millisecond)

		case matchKWAt(eng, img, lay.ROIs["target_panel_action"], contract.AnchorRight, lay.OCRKeywords["panel_track"]):
			unknownStreak = 0
			triedBigOnDetail = false
			subSweepMisses = 0
			trackingActive = true
			seekingBoard = false
			xy := lay.ClickPoints["panel_track"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(1200 * time.Millisecond)

		case matchKW(eng, img, lay.ROIs["records_center"], lay.OCRKeywords["records_page"]):
			unknownStreak = 0
			triedBigOnDetail = false
			subSweepMisses = 0
			seekingBoard = true
			acceptedOnBoard = false
			trackingActive = false
			clickGotoBoard(sess, bus, eng, img, lay)

		case matchKWAt(eng, img, lay.ROIs["detail_header"], contract.AnchorLeft, lay.OCRKeywords["poster_wall"]):
			unknownStreak = 0
			seekingBoard = false
			boardWalkSteps = 0
			if done, resOut := handlePosterWall(sess, bus, eng, img, lay, &res, &acceptedOnBoard, &posterIdx); done {
				return resOut, nil
			}

		case matchKWAt(eng, img, lay.ROIs["detail_header"], contract.AnchorLeft, lay.OCRKeywords["detail_page"]):
			unknownStreak = 0
			acceptedOnBoard = false
			done, resOut := handleDetailPage(sess, bus, eng, img, lay, p, &res, &subIdx, &boardSkips, &skipCurrentBoardCard, &triedBigOnDetail, &subSweepMisses)
			if done {
				return resOut, nil
			}

		default:
			triedBigOnDetail = false
			subSweepMisses = 0
			if !sgApplied && matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]) && applyGuardOnWorld() {
				unknownStreak = 0
				continue
			}
			var handled bool
			boardCycles, handled = handleBountyBoardAndWorld(sess, bus, eng, act, homing, engage, router, img, lay, res.SmallCompleted, boardCycles, &skipCurrentBoardCard, &seekingBoard, &acceptedOnBoard, &trackingActive, &boardWalkSteps)
			if handled {
				unknownStreak = 0
			} else {
				unknownStreak++
				if unknownStreak == 4 {
					xy := lay.ClickPoints["close_x"]
					_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, true)
					_ = sess.SleepInterruptible(700 * time.Millisecond)
				} else if unknownStreak >= 6 {
					_ = bus.TapKey(sess, platform.VKEscape, 0)
					_ = sess.SleepInterruptible(600 * time.Millisecond)
					unknownStreak = 0
				}
			}
		}
		_ = sess.SleepInterruptible(poll)
	}
	res.Succeeded = res.SmallCompleted > 0 || res.BigCompleted > 0
	res.StopReason = "session_timeout"
	return res, nil
}

func handleDetailPage(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	img *image.RGBA,
	lay Layout,
	p RunParams,
	res *RunResult,
	subIdx, boardSkips *int,
	skipCurrentBoardCard, triedBigOnDetail *bool,
	subSweepMisses *int,
) (bool, RunResult) {
	if p.Scope == "small_only" && res.SmallCompleted >= max(p.MaxSmall, 1) {
		homeXY := lay.ClickPoints["home_exit"]
		_ = bus.ClickRef(sess, homeXY[0], homeXY[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		res.Succeeded = true
		res.StopReason = "small_quota_reached"
		return true, *res
	}
	if matchKW(eng, img, lay.ROIs["detail_big_complete"], lay.OCRKeywords["node_complete"]) {
		return switchNextBountyOnDetail(sess, bus, lay, res, boardSkips, skipCurrentBoardCard, triedBigOnDetail, subSweepMisses)
	}
	if matchKW(eng, img, lay.ROIs["detail_left_rail"], lay.OCRKeywords["reward_claimable"]) {
		rewXY := lay.ClickPoints["left_reward_node"]
		_ = bus.ClickRef(sess, rewXY[0], rewXY[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
		return false, *res
	}
	if p.Scope != "small_only" && !*triedBigOnDetail {
		*triedBigOnDetail = true
		bigXY := lay.ClickPoints["big_bounty_node"]
		_ = bus.ClickRef(sess, bigXY[0], bigXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(750 * time.Millisecond)
		return false, *res
	}
	if n := len(lay.SubNodePositions); n > 0 {
		for range n {
			pos := lay.SubNodePositions[*subIdx%n]
			*subIdx++
			nodeROI := [4]int{max(pos[0]-70, 0), max(pos[1]-45, 0), 140, 90}
			if matchKW(eng, img, nodeROI, lay.OCRKeywords["node_complete"]) {
				continue
			}
			*subSweepMisses++
			_ = bus.ClickRef(sess, pos[0], pos[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(750 * time.Millisecond)
			if *subSweepMisses <= n {
				return false, *res
			}
			break
		}
		return switchNextBountyOnDetail(sess, bus, lay, res, boardSkips, skipCurrentBoardCard, triedBigOnDetail, subSweepMisses)
	}
	return false, *res
}

func switchNextBountyOnDetail(
	sess *platform.Session,
	bus *platform.InputBus,
	lay Layout,
	res *RunResult,
	boardSkips *int,
	skipCurrentBoardCard, triedBigOnDetail *bool,
	subSweepMisses *int,
) (bool, RunResult) {
	*boardSkips++
	*triedBigOnDetail = false
	*subSweepMisses = 0
	if *boardSkips >= 4 {
		homeXY := lay.ClickPoints["home_exit"]
		_ = bus.ClickRef(sess, homeXY[0], homeXY[1], contract.AnchorRight, true)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		res.Succeeded = true
		res.StopReason = "all_bounties_complete"
		return true, *res
	}
	*skipCurrentBoardCard = true
	viewXY := lay.ClickPoints["view_bounty_btn"]
	_ = bus.ClickRef(sess, viewXY[0], viewXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(1200 * time.Millisecond)
	return false, *res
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

// BountyRunAction implements SP_BountyRun CustomAction.
type BountyRunAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewBountyRunAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *BountyRunAction {
	return &BountyRunAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*BountyRunAction)(nil)

func (a *BountyRunAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := DefaultParams()
	_ = sess.DecodeActionParams(arg, &p)
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("bounties", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	res, runErr := Execute(sess, a.bus, lay, p)
	if runErr != nil {
		a.diag.Emit("bounties", "run_error", map[string]any{"err": runErr.Error()})
		return false
	}
	a.diag.Emit("bounties", "run_finished", map[string]any{"small": res.SmallCompleted, "big": res.BigCompleted, "reason": res.StopReason})
	return res.Succeeded
}

func runBountyCombat(
	sess *platform.Session,
	eng *vision.Engine,
	kernel *c3.CombatKernel,
	avatarMatcher *vision.AvatarMatcher,
	ultRolesByID map[string]c3.SquadSlotRole,
	c3Lay c3.Layout,
	lay Layout,
	img *image.RGBA,
	p RunParams,
	squadRoles *[]c3.SquadSlotRole,
	mainDPSCharID *string,
) {
	mainSlot := p.MainDPSSlot
	if len(*squadRoles) == 0 && avatarMatcher != nil {
		matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
		*squadRoles = c3.RolesFromWheelMatches(matches, ultRolesByID)
		if mainSlot < 1 || mainSlot > 4 {
			mainSlot = 1
		}
		if matches[mainSlot-1].Hit {
			*mainDPSCharID = matches[mainSlot-1].CharID
		}
	}
	if mainSlot < 1 || mainSlot > 4 {
		mainSlot = 1
	}
	_, _ = kernel.Run(sess, c3.CombatKernelConfig{
		Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
		Mode:            c3.CombatModeSimplifiedAssist,
		ArenaMinimap:    false,
		MainDPSSlot:     mainSlot,
		MainDPSCharID:   *mainDPSCharID,
		SquadRoles:      *squadRoles,
		AvatarMatcher:   avatarMatcher,
		AttackHoldMs:    p.AttackHoldMs,
		IncludeSkill:    true,
		IncludeUltimate: true,
		CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			if !matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
				return c3.CombatVictory, true
			}
			return "", false
		},
	})
	_ = sess.SleepInterruptible(900 * time.Millisecond)
}

func isSmallVictory(eng *vision.Engine, img *image.RGBA, lay Layout) bool {
	if matchKW(eng, img, lay.ROIs["settlement_actions"], lay.OCRKeywords["challenge_success"]) {
		return true
	}
	return matchKW(eng, img, lay.ROIs["banner"], lay.OCRKeywords["victory_banner"]) &&
		!matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_accept"]) &&
		!matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_view"])
}

func handleBountyDialogue(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout) {
	lines, _ := eng.OCR(img, contract.RectFromArray(lay.ROIs["dialogue_choice_roi"]), contract.AnchorRight, false)
	if len(lines) > 0 {
		c := lines[0].Box.Center()
		_ = sess.ClickActual(c.X, c.Y, false)
	} else {
		_ = bus.TapKey(sess, platform.VKSpace, 0)
	}
	_ = sess.SleepInterruptible(500 * time.Millisecond)
}

func handleBountyClue(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	img *image.RGBA,
	clueTpl *vision.GrayTemplate,
	lay Layout,
	panStep int,
) int {
	if matchKW(eng, img, lay.ROIs["clue_finish_btn"], lay.OCRKeywords["clue_complete"]) ||
		matchKW(eng, img, lay.ROIs["clue_hud"], lay.OCRKeywords["clue_complete"]) {
		finXY := lay.ClickPoints["clue_finish"]
		_ = bus.ClickRef(sess, finXY[0], finXY[1], contract.AnchorRight, false)
		return panStep
	}
	if pt, _, hit := FindClueReticle(img, clueTpl); hit {
		_ = sess.ClickActual(pt.X, pt.Y, false)
		_ = sess.SleepInterruptible(250 * time.Millisecond)
		_ = sess.ClickActual(pt.X, pt.Y, false)
		return panStep
	}
	dir := c3.MoveForward
	if panStep%5 < 2 {
		dir = c3.MoveBackward
	}
	_ = act.StepMove(sess, dir, 620)
	return panStep + 1
}

func clickGotoBoard(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout) {
	if lines, err := eng.OCR(img, contract.RectFromArray(lay.ROIs["records_center"]), contract.AnchorCenter, false); err == nil {
		for _, ln := range lines {
			if _, ok := vision.ContainsAnyNormalized(ln.Text, []string{"前往万事公契栏", "gotobountyboard"}); ok {
				c := ln.Box.Center()
				_ = sess.ClickActual(c.X, c.Y, false)
				_ = sess.SleepInterruptible(1400 * time.Millisecond)
				return
			}
		}
	}
	xy := lay.ClickPoints["goto_board"]
	_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(1400 * time.Millisecond)
}

func handlePosterWall(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	img *image.RGBA,
	lay Layout,
	res *RunResult,
	acceptedOnBoard *bool,
	posterIdx *int,
) (bool, RunResult) {
	if *acceptedOnBoard || matchKW(eng, img, lay.ROIs["board_toast"], lay.OCRKeywords["board_accepted"]) {
		*acceptedOnBoard = false
		recXY := lay.ClickPoints["board_records_btn"]
		if recXY[0] <= 0 {
			recXY = [2]int{100, 628}
		}
		_ = bus.ClickRef(sess, recXY[0], recXY[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(1300 * time.Millisecond)
		return false, *res
	}
	posterKeys := []string{"poster_0", "poster_1", "poster_2"}
	for offset := range len(posterKeys) {
		k := posterKeys[(*posterIdx+offset)%len(posterKeys)]
		pt, ok := lay.ClickPoints[k]
		if !ok {
			continue
		}
		cdROI := [4]int{max(pt[0]-130, 0), 505, 260, 75}
		if matchKW(eng, img, cdROI, lay.OCRKeywords["poster_refreshing"]) {
			continue
		}
		*posterIdx = (*posterIdx + offset + 1) % len(posterKeys)
		_ = bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
		return false, *res
	}
	// All 3 posters are on refresh cooldown -> close board cleanly and finish.
	closeXY := lay.ClickPoints["close_x"]
	_ = bus.ClickRef(sess, closeXY[0], closeXY[1], contract.AnchorRight, true)
	_ = sess.SleepInterruptible(1000 * time.Millisecond)
	res.Succeeded = true
	res.StopReason = "all_bounties_on_cooldown"
	return true, *res
}

func handleBountyBoardAndWorld(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	homing *c3.WorldMarkerHomingSkill,
	engage *c3.EngageCombatSkill,
	router *ariadne.Router,
	img *image.RGBA,
	lay Layout,
	smallDone, boardCycles int,
	skipCurrentBoardCard, seekingBoard, acceptedOnBoard, trackingActive *bool,
	boardWalkSteps *int,
) (int, bool) {
	switch {
	case matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_accept"]):
		*skipCurrentBoardCard = false
		*acceptedOnBoard = true
		*seekingBoard = false
		xy := lay.ClickPoints["board_action"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1300 * time.Millisecond)
		return boardCycles + 1, true
	case matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_view"]):
		if *skipCurrentBoardCard {
			*skipCurrentBoardCard = false
			nextXY := lay.ClickPoints["board_next"]
			_ = bus.ClickRef(sess, nextXY[0], nextXY[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			return boardCycles, true
		}
		xy := lay.ClickPoints["board_action"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		return boardCycles, true
	case matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]):
		if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["poster_wall"]) {
			*boardWalkSteps = 0
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1500 * time.Millisecond)
			return boardCycles, true
		}
		if (*seekingBoard || matchKW(eng, img, lay.ROIs["board_world_label"], lay.OCRKeywords["poster_wall"])) && *boardWalkSteps < 6 {
			*boardWalkSteps++
			_ = act.StepMove(sess, c3.MoveForward, 650)
			_ = sess.SleepInterruptible(400 * time.Millisecond)
			return boardCycles, true
		}
		*seekingBoard = false
		*boardWalkSteps = 0
		if *trackingActive || smallDone > 0 || boardCycles > 0 {
			interacted, _ := homing.Run(sess, c3.HomingOptions{
				MarkerTemplateRel: lay.MarkerTemplate,
				InteractROI:       contract.RectFromArray(lay.ROIs["interact_prompt"]),
				InteractAnchor:    contract.AnchorCenter,
				InteractTerms:     map[string][]string{"zh_cn": lay.OCRKeywords["interact_talk"], "en_us": lay.OCRKeywords["interact_talk"]},
				FloatingROI:       contract.Rect{},
				MaxSteps:          16,
				SearchYawOnMiss:   true,
				EngageAttackClose: true,
				AllowMount:        true,
			})
			// Passive enemies facing away require lock-on + opening LMB ("宣战") + aggro verification.
			if !interacted {
				if afterImg, cErr := sess.Capture(); cErr == nil &&
					!matchKWAt(eng, afterImg, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) &&
					!matchKW(eng, afterImg, lay.ROIs["dialogue_controls"], lay.OCRKeywords["dialogue_controls"]) && engage != nil {
					res := engage.Engage(sess, c3.EngageOptions{
						ArenaMinimap:      false,
						OpeningStrikes:    2,
						CombatCheckROI:    contract.RectFromArray(lay.ROIs["combat_objective"]),
						CombatCheckAnchor: contract.AnchorLeft,
						CombatTerms:       map[string][]string{"zh_cn": lay.OCRKeywords["combat_active"], "en_us": lay.OCRKeywords["combat_active"]},
					})
					if !res.AggroVerified {
						*trackingActive = false
					}
				}
			}
		} else {
			if router != nil && router.Goto(eng, bus, ariadne.URIMenuBounties) == nil {
				boardCycles++
				return boardCycles, true
			}
			_ = bus.TapKey(sess, platform.VKEscape, 0)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			boardCycles++
		}
		return boardCycles, true
	}
	return boardCycles, false
}
