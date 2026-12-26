package combat

import (
	"fmt"
	"image"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var reStaminaSlash = regexp.MustCompile(`(\d{1,3})\s*/\s*\d{2,3}`)

type RunParams struct {
	Enabled                   bool     `json:"enabled"`
	Category                  string   `json:"category"`
	StageID                   string   `json:"stage_id"`
	CombatMode                string   `json:"combat_mode"`
	SquadCharacters           []string `json:"squad_characters,omitempty"`
	LowHPSwapSlot             int      `json:"low_hp_swap_slot"`
	MaxRuns                   int      `json:"max_runs"`
	MinStaminaReserve         int      `json:"min_stamina_reserve"`
	UseSettingsGuard          bool     `json:"use_settings_guard"`
	RestoreSettingsOnExit     bool     `json:"restore_settings_on_exit"`
	SimplifiedCombat          bool     `json:"simplified_combat"`
	MinimapLockNorth          bool     `json:"minimap_lock_north"`
	AllowWeeklyWithoutRewards bool     `json:"allow_weekly_without_rewards"`
	CombatTimeoutS            float64  `json:"combat_timeout_s"`
	MaxDefeats                int      `json:"max_defeats"`
	AttackHoldMs              int      `json:"attack_hold_ms"`
	AttackBursts              int      `json:"attack_bursts"`
	IncludeSkill              bool     `json:"include_skill"`
	IncludeUltimate           bool     `json:"include_ultimate"`
	RewardMultiplier          int      `json:"reward_multiplier"`
	RefillPolicy              string   `json:"refill_policy"`
	ClaimRewards              bool     `json:"claim_rewards"`
	MainDPSSlot               int      `json:"main_dps_slot"`
	DryRun                    bool     `json:"dry_run"`
	InitialStamina            *int     `json:"initial_stamina,omitempty"`
	WeeklyAttemptsRemaining   *int     `json:"weekly_attempts_remaining,omitempty"`
}

func DefaultRunParams(safety config.SafetyConfig) RunParams {
	return RunParams{
		Enabled:               true,
		Category:              "daily_prep",
		StageID:               "fund_raising",
		CombatMode:            string(c3.CombatModeSimplifiedAssist),
		MaxRuns:               1,
		MinStaminaReserve:     safety.DefaultMinStaminaReserve,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		SimplifiedCombat:      true,
		MinimapLockNorth:      true,
		CombatTimeoutS:        150.0,
		MaxDefeats:            2,
		AttackHoldMs:          70,
		AttackBursts:          4,
		IncludeSkill:          true,
		IncludeUltimate:       true,
		RewardMultiplier:      1,
		RefillPolicy:          "none",
		ClaimRewards:          true,
		MainDPSSlot:           1,
	}
}

type RunResult struct {
	Succeeded     bool   `json:"succeeded"`
	StageID       string `json:"stage_id"`
	RunsCompleted int    `json:"runs_completed"`
	Defeats       int    `json:"defeats"`
	StopReason    string `json:"stop_reason,omitempty"`
}

const rewardBookMarkerRel = "stamina/reward_book_marker.png"

// RunBoundedArena executes bounded stamina trials with reserve checks, SettingsGuard, and 25Hz CombatKernel.
// When entered directly after arena_entry.json (fast travel / tier entry), it skips redundant menu navigation
// and runs the full arena state machine including post-combat reward-book homing.
func RunBoundedArena(sess *platform.Session, bus *platform.InputBus, cat *Catalog, p RunParams) (RunResult, error) {
	if !p.Enabled {
		return RunResult{Succeeded: true, StopReason: "disabled"}, nil
	}
	stage, ok := cat.FindStage(p.Category, p.StageID)
	if !ok {
		return RunResult{}, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown stamina stage %q (category %q)", p.StageID, p.Category))
	}
	mult := max(min(p.RewardMultiplier, 2), 1)
	costPerRun := stage.StaminaCost * mult
	if costPerRun <= 0 && sess != nil {
		costPerRun = sess.Config().Safety.SingleTrialMinStamina * mult
	}
	if stage.WeeklyRewardLimit != nil && p.WeeklyAttemptsRemaining != nil && *p.WeeklyAttemptsRemaining <= 0 && !p.AllowWeeklyWithoutRewards {
		return RunResult{Succeeded: true, StageID: stage.ID, StopReason: "weekly_limit_exhausted"}, nil
	}
	if p.InitialStamina != nil && *p.InitialStamina-costPerRun < p.MinStaminaReserve {
		return RunResult{Succeeded: true, StageID: stage.ID, StopReason: "stamina_reserve_guard"}, nil
	}
	if p.DryRun || sess == nil {
		return RunResult{Succeeded: true, StageID: stage.ID, StopReason: "dry_run"}, nil
	}

	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	arenaSpan := platform.StartPerfSpan(sess.Diag(), "combat.arena_run")
	arenaUI := cat.UILayout.ArenaUI
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false

	applyGuardOnWorld := func(frame *image.RGBA) {
		if !p.UseSettingsGuard || sgApplied {
			return
		}
		if !hasAnyTermAt(eng, frame, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.OCRKeywords["world_idle"]) {
			return
		}
		sg, _ = ariadne.NewSettingsGuard()
		if sg != nil {
			snap, _ = sg.Apply(eng, bus, p.MinimapLockNorth, p.SimplifiedCombat)
			sgApplied = true
		}
	}
	defer func() {
		if sgApplied && p.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, bus, snap, p.MinimapLockNorth, p.SimplifiedCombat)
		}
	}()

	lay := c3.DefaultLayout()
	act := c3.NewActuators(bus, sess.Config().C3, lay)
	compass := c3.NewCompassSensor(lay)
	radar := c3.NewRadarSensor(lay)
	servo := c3.NewCameraServo(act, compass, sess.Config().C3.Camera, sess.Paths().UserDataDir)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
	engage := c3.NewEngageCombatSkill(eng, act, servo, radar, sess.Config().C3)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, lay), radar, servo, sess.Config().C3.Combat)
	var squadRoles []c3.SquadSlotRole
	reg, _ := LoadProfiles(sess.Paths().DataPath())
	if reg != nil && len(p.SquadCharacters) > 0 {
		squadRoles = reg.BuildSquadRoles(p.SquadCharacters)
		if p.LowHPSwapSlot <= 0 {
			p.LowHPSwapSlot = FirstSustainSlot(squadRoles)
		}
	}
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(sess.Paths().ResourceRoot(), "base", "image", "avatars"))
	squadScanned := false
	mainDPSCharID := ""

	maxRuns := p.MaxRuns
	if maxRuns <= 0 {
		maxRuns = 99
	}
	res := RunResult{StageID: stage.ID}
	deadline := time.Now().Add(time.Duration(max(p.CombatTimeoutS, 45.0)*float64(maxRuns)+90.0) * time.Second)
	combated := false
	rewardClaimed := false
	approachSteps := 0
	homingAttempts := 0
	unknownStreak := 0
	exiting := false

	for time.Now().Before(deadline) {
		if sess.Stopping() {
			res.StopReason = "stopped"
			res.Succeeded = true
			arenaSpan.End("stopped", map[string]any{"runs": res.RunsCompleted})
			return res, nil
		}
		capStart := time.Now()
		img, capErr := sess.Capture()
		arenaSpan.AddCapture(time.Since(capStart))
		if capErr != nil {
			arenaSpan.End("capture_error", map[string]any{"runs": res.RunsCompleted})
			return res, capErr
		}
		if hasAnyTerm(eng, img, arenaUI.ROIs["refill_modal"], arenaUI.OCRKeywords["refill_guard"]) {
			dismissRefillAndExitVictory(sess, bus, eng, arenaUI)
			res.StopReason = "stamina_refill_cancelled"
			res.Succeeded = true
			arenaSpan.End(res.StopReason, map[string]any{"runs": res.RunsCompleted})
			return res, nil
		}
		if curStam, okStam := readStaminaCounter(eng, img, arenaUI.ROIs["stamina_counter"]); okStam {
			if !combated && curStam-costPerRun < p.MinStaminaReserve {
				res.StopReason = "stamina_reserve_guard"
				res.Succeeded = true
				arenaSpan.End(res.StopReason, map[string]any{"runs": res.RunsCompleted})
				return res, nil
			}
		}

		maybeDetectSquad(&squadScanned, eng, img, avatarMatcher, reg, lay, arenaUI, homing, &p, &squadRoles, &mainDPSCharID)

		done, kErr := arenaStep(sess, bus, eng, act, homing, engage, kernel, avatarMatcher, squadRoles, mainDPSCharID, cat, stage, arenaUI, img, p, mult, maxRuns, applyGuardOnWorld, &res, &combated, &rewardClaimed, &approachSteps, &homingAttempts, &unknownStreak, &exiting)
		if kErr != nil {
			arenaSpan.End("error", map[string]any{"runs": res.RunsCompleted})
			return res, kErr
		}
		if done {
			arenaSpan.End(res.StopReason, map[string]any{"runs": res.RunsCompleted})
			return res, nil
		}
	}
	res.Succeeded = res.RunsCompleted > 0 || res.StopReason == "stamina_reserve_guard"
	if res.StopReason == "" {
		res.StopReason = "arena_timeout"
	}
	arenaSpan.End(res.StopReason, map[string]any{"runs": res.RunsCompleted})
	return res, nil
}

func arenaStep(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	homing *c3.WorldMarkerHomingSkill,
	engage *c3.EngageCombatSkill,
	kernel *c3.CombatKernel,
	avatarMatcher *vision.AvatarMatcher,
	squadRoles []c3.SquadSlotRole,
	mainDPSCharID string,
	cat *Catalog,
	stage StageSpec,
	arenaUI arenaUISpec,
	img *image.RGBA,
	p RunParams,
	mult, maxRuns int,
	applyGuardOnWorld func(*image.RGBA),
	res *RunResult,
	combated, rewardClaimed *bool,
	approachSteps, homingAttempts, unknownStreak *int,
	exiting *bool,
) (bool, error) {
	switch {
	case hasAnyTermAt(eng, img, arenaUI.ROIs["loading"], contract.AnchorProportional, arenaUI.OCRKeywords["loading"]):
		*unknownStreak = 0
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	case isClaimRewardsModal(eng, img, arenaUI):
		*unknownStreak = 0
		handleClaimRewardsModal(sess, bus, arenaUI, p.ClaimRewards, mult, maxRuns, res, combated, rewardClaimed, exiting)
	case hasAnyTerm(eng, img, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["defeat"]):
		*unknownStreak = 0
		return handleArenaDefeat(sess, bus, arenaUI, p.MaxDefeats, res), nil
	case hasAnyTerm(eng, img, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["victory"]) ||
		hasAnyTerm(eng, img, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["retry"]) ||
		hasAnyTermAt(eng, img, arenaUI.ROIs["combat_objective"], contract.AnchorLeft, arenaUI.OCRKeywords["victory"]):
		*unknownStreak = 0
		return handleArenaVictory(sess, bus, eng, img, arenaUI, maxRuns, *exiting, res, combated, rewardClaimed, approachSteps), nil
	case hasAnyTermAt(eng, img, cat.UILayout.ROIs["weekly_enter_trial"], contract.AnchorRight, arenaUI.OCRKeywords["tier_enter"]):
		*unknownStreak = 0
		xy := cat.UILayout.ClickPoints["weekly_enter_trial"]
		_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(1800 * time.Millisecond)
	case hasAnyTermAt(eng, img, arenaUI.ROIs["combat_objective"], contract.AnchorLeft, arenaUI.OCRKeywords["combat_active"]) ||
		hasAnyTermAt(eng, img, arenaUI.ROIs["combat_hud"], contract.AnchorRight, arenaUI.OCRKeywords["combat_active"]):
		*unknownStreak = 0
		outcome, kErr := runArenaCombatKernel(sess, eng, kernel, avatarMatcher, squadRoles, mainDPSCharID, arenaUI, p)
		if kErr != nil {
			return false, kErr
		}
		if outcome != c3.CombatDefeat {
			*combated = true
			_ = sess.SleepInterruptible(900 * time.Millisecond)
		}
	case hasAnyTerm(eng, img, arenaUI.ROIs["interact_prompt"], arenaUI.OCRKeywords["reward_beacon_interact"]):
		*unknownStreak = 0
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
	case hasAnyTerm(eng, img, arenaUI.ROIs["interact_prompt"], arenaUI.OCRKeywords["interact_start"]):
		*unknownStreak = 0
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
	case hasAnyTermAt(eng, img, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.OCRKeywords["world_idle"]):
		*unknownStreak = 0
		applyGuardOnWorld(img)
		done, outRes := handleArenaWorldIdle(sess, bus, eng, act, homing, engage, cat, stage, arenaUI, p, maxRuns, *exiting, res, combated, approachSteps, homingAttempts, *rewardClaimed)
		*res = outRes
		return done, nil
	case hasAnyTerm(eng, img, [4]int{200, 280, 920, 200}, eng.TermList("common.esc_menu")):
		*unknownStreak = 0
		_ = bus.TapKey(sess, platform.VKEscape, 0)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
	default:
		*unknownStreak++
		if *unknownStreak >= 6 {
			xy := arenaUI.ClickPoints["neutral_dismiss"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
			*unknownStreak = 0
		}
		_ = sess.SleepInterruptible(500 * time.Millisecond)
	}
	return false, nil
}

type arenaUISpec struct {
	ROIs        map[string][4]int   `json:"rois"`
	ClickPoints map[string][2]int   `json:"click_points"`
	OCRKeywords map[string][]string `json:"ocr_keywords"`
}

func handleClaimRewardsModal(sess *platform.Session, bus *platform.InputBus, arenaUI arenaUISpec, claim bool, mult, maxRuns int, res *RunResult, combated, rewardClaimed, exiting *bool) {
	if claim {
		radio := arenaUI.ClickPoints["claim_1x_radio"]
		if mult == 2 {
			radio = arenaUI.ClickPoints["claim_2x_radio"]
		}
		_ = bus.ClickRef(sess, radio[0], radio[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(250 * time.Millisecond)
		claimXY := arenaUI.ClickPoints["claim_rewards"]
		_ = bus.ClickRef(sess, claimXY[0], claimXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		*rewardClaimed = true
	} else {
		abandonXY := arenaUI.ClickPoints["claim_abandon"]
		_ = bus.ClickRef(sess, abandonXY[0], abandonXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(900 * time.Millisecond)
	}
	res.RunsCompleted++
	*combated = false
	if res.RunsCompleted >= maxRuns {
		*exiting = true
	}
}

func handleArenaDefeat(sess *platform.Session, bus *platform.InputBus, arenaUI arenaUISpec, maxDefeats int, res *RunResult) bool {
	res.Defeats++
	if res.Defeats > max(maxDefeats, 0) {
		exitXY := arenaUI.ClickPoints["exit"]
		_ = bus.ClickRef(sess, exitXY[0], exitXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		res.StopReason = "max_defeats_exceeded"
		return true
	}
	retryXY := arenaUI.ClickPoints["retry"]
	_ = bus.ClickRef(sess, retryXY[0], retryXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(1400 * time.Millisecond)
	return false
}

func handleArenaVictory(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, arenaUI arenaUISpec, maxRuns int, exiting bool, res *RunResult, combated, rewardClaimed *bool, approachSteps *int) bool {
	// Red "消耗: 30" above 再来一次 means stamina is insufficient for another run -> exit via 退出历练 cleanly!
	if hasRedRetryCost(img, arenaUI) {
		if res.RunsCompleted == 0 {
			res.RunsCompleted = 1
		}
		exitVictoryScreen(sess, bus, eng, arenaUI)
		res.Succeeded = true
		res.StopReason = "stamina_insufficient_exit"
		return true
	}
	if exiting || res.RunsCompleted >= maxRuns {
		exitVictoryScreen(sess, bus, eng, arenaUI)
		res.Succeeded = res.RunsCompleted > 0
		res.StopReason = "completed"
		return true
	}
	if !*combated {
		res.RunsCompleted++
		if res.RunsCompleted >= maxRuns {
			exitVictoryScreen(sess, bus, eng, arenaUI)
			res.Succeeded = true
			res.StopReason = "completed"
			return true
		}
	}
	retryXY := arenaUI.ClickPoints["retry"]
	_ = bus.ClickRef(sess, retryXY[0], retryXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(1400 * time.Millisecond)
	*combated = false
	*rewardClaimed = false
	*approachSteps = 0
	return false
}

func hasRedRetryCost(img *image.RGBA, arenaUI arenaUISpec) bool {
	if img == nil {
		return false
	}
	raw := arenaUI.ROIs["retry_cost_red"]
	if raw[2] <= 0 || raw[3] <= 0 {
		raw = [4]int{760, 608, 160, 42}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	x0, y0 := max(raw[0]*w/1280, 0), max(raw[1]*h/720, 0)
	x1, y1 := min((raw[0]+raw[2])*w/1280, w), min((raw[1]+raw[3])*h/720, h)
	var redPx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			if r >= 150 && g <= 90 && bl <= 90 && r-g >= 70 {
				redPx++
			}
		}
	}
	return redPx >= 10
}

func dismissRefillAndExitVictory(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, arenaUI arenaUISpec) {
	cancelPt := arenaUI.ClickPoints["refill_cancel"]
	if cancelPt[0] <= 0 {
		cancelPt = [2]int{525, 509}
	}
	_ = bus.ClickRef(sess, cancelPt[0], cancelPt[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(500 * time.Millisecond)
	if after, aErr := sess.Capture(); aErr == nil &&
		(hasAnyTerm(eng, after, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["victory"]) ||
			hasAnyTerm(eng, after, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["exit"])) {
		exitVictoryScreen(sess, bus, eng, arenaUI)
		return
	}
	_ = bus.TapKey(sess, platform.VKEscape, 0)
}

func exitVictoryScreen(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, arenaUI arenaUISpec) {
	exitXY := arenaUI.ClickPoints["exit"]
	_ = sess.SleepInterruptible(900 * time.Millisecond)
	for range 3 {
		_ = bus.ClickRef(sess, exitXY[0], exitXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1600 * time.Millisecond)
		check, cErr := sess.Capture()
		if cErr != nil {
			return
		}
		if !hasAnyTerm(eng, check, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["victory"]) &&
			!hasAnyTerm(eng, check, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["exit"]) {
			return
		}
	}
}

func arenaCheckTerminal(eng *vision.Engine, frame *image.RGBA, arenaUI arenaUISpec) (c3.CombatOutcome, bool) {
	if frame == nil || eng == nil {
		return "", false
	}
	if hasAnyTerm(eng, frame, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["defeat"]) {
		return c3.CombatDefeat, true
	}
	if isClaimRewardsModal(eng, frame, arenaUI) ||
		hasAnyTerm(eng, frame, arenaUI.ROIs["banner"], arenaUI.OCRKeywords["victory"]) ||
		hasAnyTerm(eng, frame, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["retry"]) ||
		hasAnyTerm(eng, frame, arenaUI.ROIs["interact_prompt"], arenaUI.OCRKeywords["reward_beacon_interact"]) ||
		hasAnyTermAt(eng, frame, arenaUI.ROIs["combat_objective"], contract.AnchorLeft, arenaUI.OCRKeywords["victory"]) {
		return c3.CombatVictory, true
	}
	if hasAnyTermAt(eng, frame, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.OCRKeywords["world_idle"]) &&
		!hasAnyTermAt(eng, frame, arenaUI.ROIs["combat_objective"], contract.AnchorLeft, arenaUI.OCRKeywords["combat_active"]) {
		return c3.CombatVictory, true
	}
	return "", false
}

func startGameAudioTap(sess *platform.Session) *platform.ProcessAudioTap {
	if sess == nil {
		return nil
	}
	ch, _ := sess.Config().ChannelByID("")
	pid, ok := platform.FindWindowPID(ch.WindowClassRegex, ch.WindowTitleRegex)
	if !ok {
		return nil
	}
	tap, err := platform.StartProcessAudioTap(pid)
	if err != nil {
		sess.Diag().Emit("combat", "audio_tap_unavailable", map[string]any{"pid": pid, "err": err.Error()})
		return nil
	}
	sess.Diag().Emit("combat", "audio_tap_started", map[string]any{"pid": pid, "sample_rate": tap.SampleRate()})
	return tap
}

func runArenaCombatKernel(sess *platform.Session, eng *vision.Engine, kernel *c3.CombatKernel, avatarMatcher *vision.AvatarMatcher, squadRoles []c3.SquadSlotRole, mainDPSCharID string, arenaUI arenaUISpec, p RunParams) (c3.CombatOutcome, error) {
	mode := c3.CombatMode(p.CombatMode)
	if mode == "" {
		if p.SimplifiedCombat {
			mode = c3.CombatModeSimplifiedAssist
		} else {
			mode = c3.CombatModeClassicRotation
		}
	}
	var diag *platform.DiagStream
	if sess != nil {
		diag = sess.Diag()
	}
	var audioTap c3.AudioTapReader
	if tap := startGameAudioTap(sess); tap != nil {
		defer tap.Close()
		audioTap = tap
	}
	span := platform.StartPerfSpan(diag, "combat.arena_kernel")
	out, err := kernel.Run(sess, c3.CombatKernelConfig{
		Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
		Mode:            mode,
		ArenaMinimap:    true,
		MainDPSSlot:     p.MainDPSSlot,
		MainDPSCharID:   mainDPSCharID,
		LowHPSwapSlot:   p.LowHPSwapSlot,
		SquadRoles:      squadRoles,
		AvatarMatcher:   avatarMatcher,
		AttackHoldMs:    p.AttackHoldMs,
		AttackBursts:    p.AttackBursts,
		IncludeSkill:    p.IncludeSkill,
		IncludeUltimate: p.IncludeUltimate,
		AudioTap:        audioTap,
		Diag:            diag,
		CheckTerminal: func(frame *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			return arenaCheckTerminal(eng, frame, arenaUI)
		},
	})
	resLabel := string(out)
	if err != nil {
		resLabel = "error"
	}
	span.End(resLabel)
	return out, err
}

func handleArenaWorldIdle(
	sess *platform.Session,
	bus *platform.InputBus,
	eng *vision.Engine,
	act *c3.Actuators,
	homing *c3.WorldMarkerHomingSkill,
	engage *c3.EngageCombatSkill,
	cat *Catalog,
	stage StageSpec,
	arenaUI arenaUISpec,
	p RunParams,
	maxRuns int,
	exiting bool,
	res *RunResult,
	combated *bool,
	approachSteps, homingAttempts *int,
	rewardClaimed bool,
) (bool, RunResult) {
	if exiting {
		res.Succeeded = res.RunsCompleted > 0
		res.StopReason = "completed"
		return true, *res
	}
	if *combated && p.ClaimRewards && !rewardClaimed {
		homed, _ := runRewardBookHomingOnce(sess, eng, homing, arenaUI)
		if homed {
			*homingAttempts = 0
			_ = sess.SleepInterruptible(1000 * time.Millisecond)
			return false, *res
		}
		_ = act.TapInteract(sess)
		*homingAttempts++
		if *homingAttempts >= 3 {
			res.StopReason = "homing_exhausted"
			res.Succeeded = false
			return true, *res
		}
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return false, *res
	}
	if *combated && !p.ClaimRewards {
		res.RunsCompleted++
		*combated = false
		if res.RunsCompleted >= maxRuns {
			res.Succeeded = true
			res.StopReason = "completed"
			return true, *res
		}
	}
	if *approachSteps < 6 {
		*approachSteps++
		_ = act.StepMove(sess, c3.MoveForward, 450)
		if *approachSteps >= 2 && engage != nil {
			_ = engage.Engage(sess, c3.EngageOptions{
				ArenaMinimap:      true,
				OpeningStrikes:    2,
				CombatCheckROI:    contract.RectFromArray(arenaUI.ROIs["combat_objective"]),
				CombatCheckAnchor: contract.AnchorLeft,
				CombatTerms:       map[string][]string{"zh_cn": arenaUI.OCRKeywords["combat_active"], "en_us": arenaUI.OCRKeywords["combat_active"]},
			})
		}
		_ = sess.SleepInterruptible(250 * time.Millisecond)
		return false, *res
	}
	if router, rErr := ariadne.NewRouter(sess.Config().Navigation); rErr == nil {
		_ = router.Goto(eng, bus, ariadne.URICombatTrialMenu)
		if catSpec, hasCat := cat.FindCategory(stage.CategoryID); hasCat {
			_ = bus.ClickRef(sess, catSpec.TabClickXY[0], catSpec.TabClickXY[1], contract.AnchorLeft, false)
			_ = sess.SleepInterruptible(600 * time.Millisecond)
		}
		_ = bus.ClickRef(sess, stage.GotoClickXY[0], stage.GotoClickXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(1200 * time.Millisecond)
		if stage.EntryRoute == "direct_difficulty_select" {
			xy := cat.UILayout.ClickPoints["weekly_enter_trial"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
		} else {
			xy := cat.UILayout.ClickPoints["map_fast_travel"]
			_ = bus.ClickRef(sess, xy[0], xy[1], contract.AnchorRight, false)
		}
		_ = sess.SleepInterruptible(2200 * time.Millisecond)
		*approachSteps = 0
	}
	return false, *res
}

func maybeDetectSquad(scanned *bool, eng *vision.Engine, img *image.RGBA, matcher *vision.AvatarMatcher, reg *ProfileRegistry, lay c3.Layout, arenaUI arenaUISpec, homing *c3.WorldMarkerHomingSkill, p *RunParams, squadRoles *[]c3.SquadSlotRole, mainDPSCharID *string) {
	if *scanned || matcher == nil {
		return
	}
	if !hasAnyTermAt(eng, img, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.OCRKeywords["world_idle"]) &&
		!hasAnyTermAt(eng, img, arenaUI.ROIs["combat_hud"], contract.AnchorRight, arenaUI.OCRKeywords["combat_active"]) {
		return
	}
	*scanned = true
	matches := c3.ScanSquadWheel(img, matcher, lay)
	var prios map[string]int
	if reg != nil {
		prios = reg.CarryPriorities()
	}
	plan := c3.AnalyzeSquad(matches, prios)
	if plan.ActiveCharID != "" && homing != nil {
		homing.SetActiveCharacter(plan.ActiveCharID)
	}
	if p.MainDPSSlot <= 0 && plan.MainDPSSlot >= 1 && plan.MainDPSSlot <= 4 {
		p.MainDPSSlot = plan.MainDPSSlot
	}
	if p.MainDPSSlot >= 1 && p.MainDPSSlot <= 4 && matches[p.MainDPSSlot-1].Hit {
		*mainDPSCharID = matches[p.MainDPSSlot-1].CharID
	} else if plan.MainDPSCharID != "" {
		*mainDPSCharID = plan.MainDPSCharID
	}
	if len(*squadRoles) == 0 && reg != nil {
		ids := make([]string, 0, 4)
		for _, m := range matches {
			if m.Hit {
				ids = append(ids, m.CharID)
			}
		}
		if len(ids) > 0 {
			*squadRoles = reg.BuildSquadRoles(ids)
			if p.LowHPSwapSlot <= 0 {
				p.LowHPSwapSlot = FirstSustainSlot(*squadRoles)
			}
		}
	}
}

func isClaimRewardsModal(eng *vision.Engine, img *image.RGBA, arenaUI arenaUISpec) bool {
	if !hasAnyTerm(eng, img, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["claim_rewards"]) {
		return false
	}
	if hasAnyTerm(eng, img, arenaUI.ROIs["interact_prompt"], arenaUI.OCRKeywords["reward_beacon_interact"]) {
		return false
	}
	if _, hasModalStam := readStaminaCounter(eng, img, arenaUI.ROIs["reward_modal_stamina"]); hasModalStam {
		return true
	}
	return hasAnyTerm(eng, img, arenaUI.ROIs["settlement_actions"], arenaUI.OCRKeywords["claim_exclude"])
}

func readStaminaCounter(eng *vision.Engine, img *image.RGBA, roi [4]int) (int, bool) {
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorRight, false)
	if err != nil {
		return 0, false
	}
	m := reStaminaSlash.FindStringSubmatch(txt)
	if len(m) != 2 {
		return 0, false
	}
	val, err := strconv.Atoi(m[1])
	return val, err == nil
}

func hasAnyTerm(eng *vision.Engine, img *image.RGBA, roi [4]int, terms []string) bool {
	return hasAnyTermAt(eng, img, roi, contract.AnchorCenter, terms)
}

func hasAnyTermAt(eng *vision.Engine, img *image.RGBA, roi [4]int, anchor contract.AnchorMode, terms []string) bool {
	if len(terms) == 0 {
		return false
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), anchor, false)
	if err != nil {
		return false
	}
	_, ok := vision.ContainsAnyNormalized(txt, terms)
	return ok
}

func runRewardBookHomingOnce(sess *platform.Session, _ *vision.Engine, homing *c3.WorldMarkerHomingSkill, arenaUI arenaUISpec) (bool, error) {
	return homing.Run(sess, c3.HomingOptions{
		MarkerTemplateRel:       rewardBookMarkerRel,
		InteractROI:             contract.RectFromArray(arenaUI.ROIs["interact_prompt"]),
		InteractAnchor:          contract.AnchorCenter,
		InteractTerms:           map[string][]string{"zh_cn": arenaUI.OCRKeywords["reward_beacon_interact"], "en_us": arenaUI.OCRKeywords["reward_beacon_interact"]},
		FloatingROI:             contract.Rect{},
		StepHoldMs:              360,
		MaxSteps:                42,
		MaxConsecutiveMisses:    12,
		RequireGoldRing:         false,
		SearchYawOnMiss:         true,
		DisableVault:            true,
		FallbackMobiusBillboard: true,
	})
}

// ArenaCombatKernelAction 为纯 Pipeline 历练流程提供 SP_Arena_CombatKernel 自定义动作入口。
type ArenaCombatKernelAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewArenaCombatKernelAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ArenaCombatKernelAction {
	return &ArenaCombatKernelAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*ArenaCombatKernelAction)(nil)

func (a *ArenaCombatKernelAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	params := DefaultRunParams(a.cfg.Safety)
	_ = sess.DecodeActionParams(arg, &params)
	if params.DryRun {
		return true
	}
	cat, err := LoadCatalog(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("combat", "catalog_error", map[string]any{"err": err.Error()})
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	arenaUI := cat.UILayout.ArenaUI

	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false
	if params.UseSettingsGuard {
		if frame, capErr := sess.Capture(); capErr == nil {
			if hasAnyTermAt(eng, frame, arenaUI.ROIs["world_hud"], contract.AnchorRight, arenaUI.OCRKeywords["world_idle"]) {
				sg, _ = ariadne.NewSettingsGuard()
				if sg != nil {
					snap, _ = sg.Apply(eng, a.bus, params.MinimapLockNorth, params.SimplifiedCombat)
					sgApplied = true
				}
			}
		}
	}
	defer func() {
		if sgApplied && params.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, a.bus, snap, params.MinimapLockNorth, params.SimplifiedCombat)
		}
	}()

	lay := c3.DefaultLayout()
	act := c3.NewActuators(a.bus, sess.Config().C3, lay)
	compass := c3.NewCompassSensor(lay)
	radar := c3.NewRadarSensor(lay)
	servo := c3.NewCameraServo(act, compass, sess.Config().C3.Camera, sess.Paths().UserDataDir)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, lay), radar, servo, sess.Config().C3.Combat)

	var squadRoles []c3.SquadSlotRole
	reg, _ := LoadProfiles(a.paths.DataPath())
	if reg != nil && len(params.SquadCharacters) > 0 {
		squadRoles = reg.BuildSquadRoles(params.SquadCharacters)
		if params.LowHPSwapSlot <= 0 {
			params.LowHPSwapSlot = FirstSustainSlot(squadRoles)
		}
	}
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	mainDPSCharID := ""
	if frame, capErr := sess.Capture(); capErr == nil {
		scanned := false
		maybeDetectSquad(&scanned, eng, frame, avatarMatcher, reg, lay, arenaUI, homing, &params, &squadRoles, &mainDPSCharID)
	}

	outcome, kErr := runArenaCombatKernel(sess, eng, kernel, avatarMatcher, squadRoles, mainDPSCharID, arenaUI, params)
	a.diag.Emit("combat", "arena_kernel_finished", map[string]any{
		"stage":   params.StageID,
		"outcome": outcome,
		"err":     errMsg(kErr),
	})
	return kErr == nil && outcome == c3.CombatVictory
}

// ArenaRewardHomingAction 为战后 3D 奖励书寻路交互提供 SP_Arena_RewardHoming 自定义动作入口。
type ArenaRewardHomingAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewArenaRewardHomingAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ArenaRewardHomingAction {
	return &ArenaRewardHomingAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*ArenaRewardHomingAction)(nil)

func (a *ArenaRewardHomingAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	params := DefaultRunParams(a.cfg.Safety)
	_ = sess.DecodeActionParams(arg, &params)
	if params.DryRun {
		return true
	}
	cat, err := LoadCatalog(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("combat", "catalog_error", map[string]any{"err": err.Error()})
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	arenaUI := cat.UILayout.ArenaUI
	span := platform.StartPerfSpan(a.diag, "combat.reward_homing")

	lay := c3.DefaultLayout()
	act := c3.NewActuators(a.bus, sess.Config().C3, lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)

	for attempt := range 3 {
		if sess.Stopping() {
			span.End("stopped")
			return false
		}
		if img, cErr := sess.Capture(); cErr == nil {
			if isClaimRewardsModal(eng, img, arenaUI) {
				span.End("claim_modal_open", map[string]any{"attempt": attempt})
				return true
			}
			if hasAnyTerm(eng, img, arenaUI.ROIs["interact_prompt"], arenaUI.OCRKeywords["reward_beacon_interact"]) {
				_ = act.TapInteract(sess)
				_ = sess.SleepInterruptible(900 * time.Millisecond)
				span.End("interacted_direct", map[string]any{"attempt": attempt})
				return true
			}
		}
		homed, hErr := runRewardBookHomingOnce(sess, eng, homing, arenaUI)
		if hErr != nil {
			span.End("error", map[string]any{"attempt": attempt})
			return false
		}
		if homed {
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			span.End("homed", map[string]any{"attempt": attempt})
			a.diag.Emit("combat", "reward_homing_finished", map[string]any{"homed": true, "attempts": attempt + 1})
			return true
		}
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(500 * time.Millisecond)
	}
	span.End("exhausted")
	a.diag.Emit("combat", "reward_homing_finished", map[string]any{"homed": false})
	return false
}

func errMsg(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
