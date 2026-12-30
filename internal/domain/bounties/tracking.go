package bounties

import (
	"image"
	"path/filepath"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// WalkToBoardAction 实现 RunBounties_WalkToBoard CustomAction 原子动作：
// 在大世界向「万事公契栏」前进步行并按 F 打开公契板（待补齐大世界公契栏交互实机截图）。
type WalkToBoardAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

// NewWalkToBoardAction 创建大世界走向公契栏的自定义动作。
func NewWalkToBoardAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *WalkToBoardAction {
	return &WalkToBoardAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*WalkToBoardAction)(nil)

func (a *WalkToBoardAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	act := c3.NewActuators(a.bus, sess.Config().C3, c3.ResolveLayout(sess))

	for step := range 8 {
		if sess.Stopping() {
			return false
		}
		img, cErr := sess.Capture()
		if cErr != nil {
			return false
		}
		if matchKWAt(eng, img, lay.ROIs["detail_header"], contract.AnchorLeft, lay.Keywords("poster_wall")) ||
			matchKW(eng, img, lay.ROIs["board_action"], lay.Keywords("board_accept")) ||
			matchKW(eng, img, lay.ROIs["board_action"], lay.Keywords("board_view")) {
			a.diag.Emit("bounties", "walk_to_board_opened", map[string]any{"step": step})
			return true
		}
		if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.Keywords("poster_wall")) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.Keywords("board_view")) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.Keywords("interact_talk")) {
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1200 * time.Millisecond)
			a.diag.Emit("bounties", "walk_to_board_interact", map[string]any{"step": step})
			return true
		}
		if !matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.Keywords("world_idle")) {
			return false
		}
		_ = act.StepMove(sess, c3.MoveForward, 500)
		_ = sess.SleepInterruptible(260 * time.Millisecond)
	}
	return false
}

// WorldHomingAndEngageAction 实现 RunBounties_NavigateAndFight CustomAction 原子动作：
// 执行大世界 3C 目标趋近、主动开怪与有界战斗内核（CombatKernel）。
type WorldHomingAndEngageAction struct {
	cfg             config.Snapshot
	paths           platform.Paths
	diag            *platform.DiagStream
	bus             *platform.InputBus
	sgMu            sync.Mutex
	sgVerifiedUntil time.Time
}

// NewWorldHomingAndEngageAction 创建大世界 3C 趋近与战斗自定义动作。
func NewWorldHomingAndEngageAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *WorldHomingAndEngageAction {
	return &WorldHomingAndEngageAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*WorldHomingAndEngageAction)(nil)

func (a *WorldHomingAndEngageAction) isSettingsGuardRecentlyVerified(now time.Time) bool {
	a.sgMu.Lock()
	defer a.sgMu.Unlock()
	return now.Before(a.sgVerifiedUntil)
}

func (a *WorldHomingAndEngageAction) markSettingsGuardVerified(now time.Time) {
	a.sgMu.Lock()
	defer a.sgMu.Unlock()
	a.sgVerifiedUntil = now.Add(5 * time.Minute)
}

func (a *WorldHomingAndEngageAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false
	if p.UseSettingsGuard && !a.isSettingsGuardRecentlyVerified(time.Now()) &&
		matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.Keywords("world_idle")) {
		sg, _ = ariadne.NewSettingsGuard()
		if sg != nil {
			snap, _ = sg.Apply(eng, a.bus, true, true)
			sgApplied = true
			if snap.Captured && !snap.MinimapChanged && !snap.CombatChanged && len(snap.AssistsWereOff) == 0 {
				a.markSettingsGuardVerified(time.Now())
			}
			// SettingsGuard 打开并关闭了设置页，重新抓帧以获取当前最新画面。
			if fresh, cErr := sess.Capture(); cErr == nil {
				img = fresh
			} else {
				return false
			}
		}
	}
	defer func() {
		if sgApplied && p.RestoreSettingsOnExit && sg != nil {
			if err := sg.Restore(eng, a.bus, snap, true, true); err != nil {
				a.diag.Emit("bounties", "settings_restore_failed", map[string]any{"err": err.Error()})
			}
		}
	}()

	c3Lay := c3.ResolveLayout(sess)
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	radar := c3.NewRadarSensor(c3Lay)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
	engage := c3.NewEngageCombatSkill(eng, act, servo, radar, sess.Config().C3)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), radar, servo, sess.Config().C3.Combat)
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	ultRolesByID := c3.LoadCharacterUltRoles(a.paths.DataPath())

	var squadRoles []c3.SquadSlotRole
	mainDPSCharID := ""

	if matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) {
		return runBountyCombat(sess, eng, kernel, avatarMatcher, ultRolesByID, c3Lay, lay, img, p, &squadRoles, &mainDPSCharID)
	}

	interacted, _ := homing.Run(sess, c3.HomingOptions{
		MarkerTemplateRel: lay.MarkerTemplate,
		InteractROI:       contract.RectFromArray(lay.ROIs["interact_prompt"]),
		InteractAnchor:    contract.AnchorCenter,
		InteractTerms:     lay.OCRKeywords["interact_talk"],
		FloatingROI:       contract.Rect{},
		MaxSteps:          16,
		SearchYawOnMiss:   true,
		EngageAttackClose: true,
		AllowMount:        true,
	})
	var postImg *image.RGBA
	if !interacted {
		if afterImg, cErr := sess.Capture(); cErr == nil {
			postImg = afterImg
			if !matchKWAt(eng, afterImg, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) &&
				!matchKW(eng, afterImg, lay.ROIs["dialogue_controls"], lay.Keywords("dialogue_controls")) {
				res := engage.Engage(sess, c3.EngageOptions{
					ArenaMinimap:      false,
					OpeningStrikes:    2,
					CombatCheckROI:    contract.RectFromArray(lay.ROIs["combat_objective"]),
					CombatCheckAnchor: contract.AnchorLeft,
					CombatTerms:       lay.OCRKeywords["combat_active"],
				})
				a.diag.Emit("bounties", "world_engage_result", map[string]any{"aggro": res.AggroVerified})
				postImg = nil
			}
		}
	}
	if postImg == nil {
		if fresh, cErr := sess.Capture(); cErr == nil {
			postImg = fresh
		}
	}
	if postImg != nil &&
		matchKWAt(eng, postImg, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) {
		return runBountyCombat(sess, eng, kernel, avatarMatcher, ultRolesByID, c3Lay, lay, postImg, p, &squadRoles, &mainDPSCharID)
	}
	a.diag.Emit("bounties", "world_homing_finished", map[string]any{"interacted": interacted})
	return interacted
}

// ClueObserveAction 实现 RunBounties_ObserveClues CustomAction 原子动作：
// 基于模板匹配定位线索观察准星，未命中时前后微调站位推进观察进度（待补齐线索观察实机截图）。
type ClueObserveAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

// NewClueObserveAction 创建线索观察自定义动作。
func NewClueObserveAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ClueObserveAction {
	return &ClueObserveAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*ClueObserveAction)(nil)

func (a *ClueObserveAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	act := c3.NewActuators(a.bus, sess.Config().C3, c3.ResolveLayout(sess))
	clueTpl, _ := eng.LoadTemplate(clueEyeTemplateRel, 0)

	for step := range 10 {
		if sess.Stopping() {
			return false
		}
		img, cErr := sess.Capture()
		if cErr != nil {
			return false
		}
		if matchKW(eng, img, lay.ROIs["clue_finish_btn"], lay.Keywords("clue_complete")) ||
			matchKW(eng, img, lay.ROIs["clue_hud"], lay.Keywords("clue_complete")) {
			finXY := lay.ClickPoints["clue_finish"]
			_ = a.bus.ClickRef(sess, finXY[0], finXY[1], contract.AnchorRight, false)
			a.diag.Emit("bounties", "clue_completed", map[string]any{"steps": step})
			return true
		}
		if !matchKW(eng, img, lay.ROIs["clue_hud"], lay.Keywords("clue_observe")) {
			return true
		}
		if pt, score, hit := FindClueReticle(img, clueTpl); hit {
			_ = sess.ClickActual(pt.X, pt.Y, false)
			_ = sess.SleepInterruptible(250 * time.Millisecond)
			_ = sess.ClickActual(pt.X, pt.Y, false)
			a.diag.Emit("bounties", "clue_reticle_clicked", map[string]any{"x": pt.X, "y": pt.Y, "score": score})
			_ = sess.SleepInterruptible(300 * time.Millisecond)
			continue
		}
		dir := c3.MoveForward
		if step%5 < 2 {
			dir = c3.MoveBackward
		}
		_ = act.StepMove(sess, dir, 620)
		_ = sess.SleepInterruptible(250 * time.Millisecond)
	}
	return true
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

// CheckTerminal 根据战斗横幅与大世界 HUD 状态判定悬赏战斗是否结束。
func CheckTerminal(eng *vision.Engine, f *image.RGBA, lay Layout) (c3.CombatOutcome, bool) {
	if f == nil || eng == nil {
		return "", false
	}
	if matchKW(eng, f, lay.ROIs["banner"], lay.Keywords("defeat_banner")) {
		return c3.CombatDefeat, true
	}
	if matchKW(eng, f, lay.ROIs["banner"], lay.Keywords("victory_banner")) ||
		matchKW(eng, f, lay.ROIs["banner"], lay.Keywords("challenge_success")) ||
		matchKW(eng, f, lay.ROIs["banner"], lay.Keywords("bounty_complete")) ||
		matchKW(eng, f, lay.ROIs["settlement_actions"], lay.Keywords("bounty_complete")) {
		return c3.CombatVictory, true
	}
	if matchKWAt(eng, f, lay.ROIs["world_hud"], contract.AnchorRight, lay.Keywords("world_idle")) &&
		!matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) {
		return c3.CombatVictory, true
	}
	return "", false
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
) bool {
	mainSlot := p.MainDPSSlot
	if len(*squadRoles) == 0 && avatarMatcher != nil {
		matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
		*squadRoles = c3.RolesFromWheelMatches(matches, ultRolesByID)
		if mainSlot < 1 || mainSlot > 4 {
			mainSlot = 1
		}
		for i, m := range matches {
			if i == mainSlot-1 && m.Hit {
				*mainDPSCharID = m.CharID
				break
			}
		}
	}
	if mainSlot < 1 || mainSlot > 4 {
		mainSlot = 1
	}
	cue := c3.StartLiveSilverCueSensor(sess)
	if cue != nil {
		defer cue.Close()
	}
	outcome, err := kernel.Run(sess, c3.CombatKernelConfig{
		SilverCue:       cue,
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
			return CheckTerminal(eng, f, lay)
		},
	})
	return err == nil && outcome == c3.CombatVictory
}
