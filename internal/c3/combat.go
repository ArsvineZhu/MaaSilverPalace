package c3

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type CombatOutcome string

const (
	CombatVictory CombatOutcome = "victory"
	CombatDefeat  CombatOutcome = "defeat"
	CombatTimeout CombatOutcome = "timeout"
	CombatStopped CombatOutcome = "stopped"
)

type CombatMode string

const (
	CombatModeSimplifiedAssist CombatMode = "simplified_assist"
	CombatModeClassicRotation  CombatMode = "classic_rotation"
)

type UltMechanic string

const (
	UltMechanicInstant        UltMechanic = "instant"
	UltMechanicTwoStageStance UltMechanic = "two_stage_stance"
	UltMechanicChannel        UltMechanic = "channel"
	UltMechanicBuff           UltMechanic = "buff"
	UltMechanicHeal           UltMechanic = "heal"
)

type SquadSlotRole struct {
	Slot               int         `json:"slot"`
	CharacterID        string      `json:"character_id,omitempty"`
	Archetype          string      `json:"archetype"`
	MinFieldS          float64     `json:"min_field_s"`
	BuffIntervalS      float64     `json:"buff_interval_s"`
	UltMechanic        UltMechanic `json:"ult_mechanic,omitempty"`
	UltStanceDurationS float64     `json:"ult_stance_duration_s,omitempty"`
	UltFinisherDelayS  float64     `json:"ult_finisher_delay_s,omitempty"`
	UltCooldownS       float64     `json:"ult_cooldown_s,omitempty"`
}

type CombatKernelConfig struct {
	Timeout            time.Duration
	Mode               CombatMode
	ArenaMinimap       bool
	MainDPSSlot        int
	MainDPSCharID      string
	ReturnToMainAfterS float64
	LowHPSwapSlot      int
	AllowBuffSwap      bool
	BuffSwapIntervalS  float64
	SquadRoles         []SquadSlotRole
	AvatarMatcher      *vision.AvatarMatcher
	AttackHoldMs       int
	AttackBursts       int
	IncludeSkill       bool
	IncludeUltimate    bool
	CheckTerminal      func(img *image.RGBA, tick int) (CombatOutcome, bool)
}

// CombatKernel runs a non-blocking 25Hz atomic-action loop cooperating with Simplified Mode
// (or optional classic_rotation) using QTESensor, RadarSensor, and zero-OCR CombatHUDSensor.
type CombatKernel struct {
	act          *Actuators
	qte          *QTESensor
	radar        *RadarSensor
	servo        *CameraServo
	hud          *CombatHUDSensor
	cfg          config.C3CombatConfig
	captureFn    func() (*image.RGBA, error)
	qteFn        func(*image.RGBA) QTEKind
	parryFn      func() error
	dodgeFn      func() error
	executeFn    func() error
	attackFn     func(int) error
	skillFn      func() error
	ultFn        func() error
	swapFn       func(int) error
	gapCloseFn   func(float64) error
	sleepFn      func(time.Duration) error
	nowFn        func() time.Time
	activeCharFn func(*image.RGBA) string
	activeSlotFn func(*image.RGBA) int
}

func NewCombatKernel(act *Actuators, qte *QTESensor, radar *RadarSensor, servo *CameraServo, cfg config.C3CombatConfig) *CombatKernel {
	lay := DefaultLayout()
	if act != nil {
		lay = act.Layout()
	}
	return &CombatKernel{act: act, qte: qte, radar: radar, servo: servo, hud: NewCombatHUDSensor(lay), cfg: cfg}
}

type combatTickState struct {
	lastGapClose        time.Time
	lastRadarDef        time.Time
	lastSurvivalSwap    time.Time
	lastBuffSwap        time.Time
	offMainSince        time.Time
	lastMainReturn      time.Time
	ultStage            int
	ultCastAt           time.Time
	ultSuppressUntil    time.Time
	activeSlot          int
	pendingSlot         int
	pendingSlotHits     int
	mainReturnFails     int
	mainSlotUnavailable bool
	activeCharID        string
	lockedOnce          bool
	pendingCounter      bool
	hudMissStreak       int
	roleIdx             int
}

func (ck *CombatKernel) Run(sess *platform.Session, kcfg CombatKernelConfig) (CombatOutcome, error) {
	timeout := kcfg.Timeout
	if timeout <= 0 {
		timeout = time.Duration(ck.cfg.MaxArenaDurationS * float64(time.Second))
	}
	mode := kcfg.Mode
	if mode == "" {
		mode = CombatModeSimplifiedAssist
	}
	holdMs := ck.cfg.BurstClickHoldMs
	if kcfg.AttackHoldMs > 0 {
		holdMs = kcfg.AttackHoldMs
	}
	poll := time.Duration(ck.act.Layout().Timing.CombatPollS * float64(time.Second))
	if poll <= 0 {
		poll = 40 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)

	outcome := CombatTimeout
	body := func() error {
		ck.act.SetCombatMode(mode)
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && ck.swapFn == nil {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
		}
		var st combatTickState
		st.activeCharID = kcfg.MainDPSCharID
		st.lastMainReturn = ck.now()
		for tick := 0; time.Now().Before(deadline); tick++ {
			if sess != nil && sess.Stopping() {
				outcome = CombatStopped
				return nil
			}
			img, err := ck.execCapture(sess)
			if err != nil {
				outcome = CombatStopped
				return err
			}
			var vp viewportMapper
			if sess != nil {
				vp = sess.Viewport()
			}
			ck.refreshActiveChar(img, vp, tick, kcfg, &st)
			if ck.hud.InCombatHUD(img, vp) {
				st.hudMissStreak = 0
			} else {
				st.hudMissStreak++
			}
			if kcfg.CheckTerminal != nil && (ck.captureFn != nil || st.hudMissStreak >= 4 || tick%45 == 44) {
				if out, done := kcfg.CheckTerminal(img, tick); done {
					outcome = out
					return nil
				}
			}
			if ck.stepDefensiveAndPosition(sess, img, vp, kcfg, holdMs, poll, &st) {
				continue
			}
			if ck.stepModeAction(sess, img, vp, kcfg, mode, &st) {
				continue
			}
			ck.execAttackCombo(sess, holdMs)
			_ = ck.execSleep(sess, poll)
		}
		return nil
	}
	if sess != nil {
		return outcome, ck.act.WithLease(sess, body)
	}
	return outcome, body()
}

func (ck *CombatKernel) stepDefensiveAndPosition(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, holdMs int, poll time.Duration, st *combatTickState) bool {
	cue := QTENone
	if ck.qteFn != nil {
		cue = ck.qteFn(img)
	} else if ck.qte != nil {
		cue = ck.qte.Detect(img)
	}
	switch cue {
	case QTEParry:
		_ = ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
		st.pendingCounter = true
		return true
	case QTEDodge:
		_ = ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		st.pendingCounter = true
		return true
	case QTEExecute:
		st.pendingCounter = false
		// Swap to MainDPSSlot before [F] Execution so the main carry lands the burst & gains energy.
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && st.activeSlot != 0 && st.activeSlot != kcfg.MainDPSSlot {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
			_ = ck.execSleep(sess, 80*time.Millisecond)
		}
		_ = ck.callOr(ck.executeFn, func() error { return ck.act.TapExecute(sess) })
		return true
	case QTEParryPreAlert, QTEDodgePreAlert:
		_ = ck.execAttack(sess, min(max(holdMs, 35), 45))
		_ = ck.execSleep(sess, poll)
		return true
	case QTENone:
	}
	if st.pendingCounter {
		st.pendingCounter = false
		_ = ck.execAttack(sess, holdMs)
		return true
	}
	rd := ck.radar.ReadMode(img, vp, kcfg.ArenaMinimap)
	// High-confidence outer-rim crimson attack arc (>=42px) triggers reactive dodge;
	// outer-rim orange parry arc (>=14px) triggers reactive parry (1200ms cooldown).
	if rd.Cue == RadarCueParryAlert && time.Since(st.lastRadarDef) > 1200*time.Millisecond {
		st.lastRadarDef, st.pendingCounter = time.Now(), true
		_ = ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
		return true
	}
	if rd.Cue == RadarCueAttackAlert && time.Since(st.lastRadarDef) > 1200*time.Millisecond {
		st.lastRadarDef, st.pendingCounter = time.Now(), true
		_ = ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		return true
	}
	if kcfg.LowHPSwapSlot >= 1 && kcfg.LowHPSwapSlot <= 4 && ck.now().Sub(st.lastSurvivalSwap) > 8*time.Second {
		if hp, ok := ck.hud.ReadHPPercent(img, vp); ok && hp < ck.hud.LowHPThreshold() {
			st.lastSurvivalSwap = ck.now()
			st.offMainSince = ck.now()
			st.ultStage = 0
			_ = ck.execSwap(sess, kcfg.LowHPSwapSlot)
			return true
		}
	}
	return ck.stepGapCloseAndLockOn(sess, img, vp, kcfg, rd, st)
}

func (ck *CombatKernel) stepGapCloseAndLockOn(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, rd RadarReading, st *combatTickState) bool {
	// Gap-close with W ONLY (never SHIFT sprint, which triggers dodge in Silver Palace!) and one-shot calibrated turn.
	if rd.HasEnemy && !rd.InMelee && time.Since(st.lastGapClose) > 1100*time.Millisecond {
		if ck.gapCloseFn != nil {
			_ = ck.gapCloseFn(rd.BearingDeg)
			st.lastGapClose = time.Now()
			return true
		}
		if sess != nil {
			bigTurn, relDeg, hasRel := false, 0.0, false
			if ck.servo != nil && ck.servo.compass != nil {
				if yaw, _, ok := ck.servo.compass.ReadYawMode(img, vp, kcfg.ArenaMinimap); ok {
					relDeg, hasRel = ShortestAngleDiff(yaw, rd.BearingDeg), true
					turnThresh := 18.0
					if ck.act.UsingGamepad() {
						turnThresh = 45.0
					}
					if relDeg > turnThresh || relDeg < -turnThresh {
						_ = ck.servo.TurnByDeg(sess, relDeg*0.85)
						bigTurn = relDeg > 60 || relDeg < -60
						relDeg *= 0.15
					}
				}
			}
			if ck.act.UsingGamepad() && hasRel {
				_ = ck.act.MoveAngle(sess, relDeg, 1.0, 220)
			} else {
				_ = ck.act.StepMove(sess, MoveForward, 160)
			}
			// Only tap lock-on when dual-arc reticle confirms we are NOT already locked (avoids toggling lock-on off!).
			if (!st.lockedOnce || bigTurn) && !ck.hud.IsLockedOn(img, vp) {
				_ = ck.act.TapLockOn(sess)
				st.lockedOnce = true
			} else if ck.hud.IsLockedOn(img, vp) {
				st.lockedOnce = true
			}
			st.lastGapClose = time.Now()
			return true
		}
	}
	// If combat just started and dual-arc reticle is still absent while an enemy is on radar, acquire lock-on once.
	if sess != nil && !st.lockedOnce && rd.HasEnemy && !ck.hud.IsLockedOn(img, vp) {
		_ = ck.act.TapLockOn(sess)
		st.lockedOnce = true
		return true
	}
	return false
}

func (ck *CombatKernel) stepModeAction(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, mode CombatMode, st *combatTickState) bool {
	if mode == CombatModeClassicRotation {
		if kcfg.IncludeUltimate && ck.tryCastUltimate(sess, img, vp, kcfg, st) {
			return true
		}
		if kcfg.IncludeSkill && ck.hud.SkillReady(img, vp) {
			_ = ck.callOr(ck.skillFn, func() error { return ck.act.TapSkill(sess) })
			return true
		}
		if len(kcfg.SquadRoles) > 1 && ck.now().Sub(st.lastBuffSwap) > 6*time.Second {
			st.roleIdx = (st.roleIdx + 1) % len(kcfg.SquadRoles)
			st.lastBuffSwap = ck.now()
			_ = ck.execSwap(sess, kcfg.SquadRoles[st.roleIdx].Slot)
			return true
		}
		return false
	}
	if ck.maybeReturnToMainDPS(sess, img, vp, kcfg, st) {
		return true
	}
	if kcfg.IncludeUltimate && ck.tryCastUltimate(sess, img, vp, kcfg, st) {
		return true
	}
	if kcfg.AllowBuffSwap && len(kcfg.SquadRoles) > 1 {
		interval := time.Duration(nonZeroOr(kcfg.BuffSwapIntervalS, 30.0) * float64(time.Second))
		if st.lastBuffSwap.IsZero() {
			st.lastBuffSwap = ck.now()
		} else if ck.now().Sub(st.lastBuffSwap) >= interval {
			st.roleIdx = (st.roleIdx + 1) % len(kcfg.SquadRoles)
			st.lastBuffSwap = ck.now()
			_ = ck.execSwap(sess, kcfg.SquadRoles[st.roleIdx].Slot)
			return true
		}
	}
	return false
}

func (ck *CombatKernel) now() time.Time {
	if ck.nowFn != nil {
		return ck.nowFn()
	}
	return time.Now()
}

func (ck *CombatKernel) refreshActiveChar(img *image.RGBA, vp viewportMapper, tick int, kcfg CombatKernelConfig, st *combatTickState) {
	// Fast (<0.1ms) fixed-position radial wheel halo detection gives the exact active slot (1..4).
	slot := 0
	if ck.activeSlotFn != nil {
		slot = ck.activeSlotFn(img)
	} else if tick%10 == 0 {
		slot = ck.hud.ActiveSlot(img, vp)
	}
	if slot >= 1 && slot <= 4 {
		// Require 2 consecutive readings before changing activeSlot so bright ult VFX glare never resets ultStage.
		if st.activeSlot != 0 && st.activeSlot != slot {
			if st.pendingSlot == slot {
				st.pendingSlotHits++
			} else {
				st.pendingSlot, st.pendingSlotHits = slot, 1
			}
			if st.pendingSlotHits < 2 {
				return
			}
			st.ultStage = 0
		}
		st.pendingSlot, st.pendingSlotHits = 0, 0
		st.activeSlot = slot
		for _, r := range kcfg.SquadRoles {
			if r.Slot == slot && r.CharacterID != "" {
				st.activeCharID = r.CharacterID
				return
			}
		}
	}
	if ck.activeCharFn != nil {
		if detected := ck.activeCharFn(img); detected != "" {
			if st.activeCharID != "" && st.activeCharID != detected {
				st.ultStage = 0
			}
			st.activeCharID = detected
		}
	}
}

func (ck *CombatKernel) activeRole(kcfg CombatKernelConfig, st *combatTickState) SquadSlotRole {
	if st.activeCharID != "" {
		for _, r := range kcfg.SquadRoles {
			if r.CharacterID == st.activeCharID {
				return r
			}
		}
	}
	if st.activeSlot >= 1 && st.activeSlot <= 4 {
		for _, r := range kcfg.SquadRoles {
			if r.Slot == st.activeSlot {
				return r
			}
		}
	}
	if kcfg.MainDPSCharID != "" {
		for _, r := range kcfg.SquadRoles {
			if r.CharacterID == kcfg.MainDPSCharID {
				return r
			}
		}
	}
	for _, r := range kcfg.SquadRoles {
		if r.Slot == kcfg.MainDPSSlot {
			return r
		}
	}
	return SquadSlotRole{}
}

// tryCastUltimate enforces per-character ultimate mechanics from profiles.json:
// two_stage_stance characters (e.g. Ashley Quenched 12s) hold stage 2 finisher until ult_finisher_delay_s
// so the enhanced burst state is never cancelled 50ms after activation.
func (ck *CombatKernel) tryCastUltimate(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, st *combatTickState) bool {
	now := ck.now()
	if now.Before(st.ultSuppressUntil) {
		return false
	}
	role := ck.activeRole(kcfg, st)
	if role.UltMechanic == UltMechanicTwoStageStance {
		stanceDur := time.Duration(nonZeroOr(role.UltStanceDurationS, 12.0) * float64(time.Second))
		finisherDelay := time.Duration(nonZeroOr(role.UltFinisherDelayS, 10.5) * float64(time.Second))
		cooldown := time.Duration(nonZeroOr(role.UltCooldownS, 4.0) * float64(time.Second))
		if st.ultStage == 1 {
			elapsed := now.Sub(st.ultCastAt)
			switch {
			case elapsed > stanceDur+1500*time.Millisecond:
				st.ultStage = 0
			case elapsed < finisherDelay:
				return false
			case ck.hud.UltReady(img, vp):
				st.ultStage = 0
				st.ultSuppressUntil = now.Add(cooldown)
				_ = ck.callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
				return true
			default:
				return false
			}
		}
		if ck.hud.UltReady(img, vp) {
			st.ultStage = 1
			st.ultCastAt = now
			st.ultSuppressUntil = now.Add(finisherDelay)
			_ = ck.callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
			return true
		}
		return false
	}
	if !ck.hud.UltReady(img, vp) {
		return false
	}
	cooldown := time.Duration(nonZeroOr(role.UltCooldownS, 2.5) * float64(time.Second))
	st.ultSuppressUntil = now.Add(cooldown)
	_ = ck.callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
	return true
}

// maybeReturnToMainDPS swaps back to MainDPSSlot after game auto-swap or low-HP survival swap leaves
// a support/sustain stranded on-field beyond ReturnToMainAfterS (default 3.5s).
func (ck *CombatKernel) maybeReturnToMainDPS(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, st *combatTickState) bool {
	if kcfg.MainDPSSlot < 1 || kcfg.MainDPSSlot > 4 || kcfg.AllowBuffSwap || st.mainSlotUnavailable {
		return false
	}
	now := ck.now()
	returnAfter := time.Duration(nonZeroOr(kcfg.ReturnToMainAfterS, 3.5) * float64(time.Second))
	if !st.lastSurvivalSwap.IsZero() && now.Sub(st.lastSurvivalSwap) < 5*time.Second {
		return false
	}
	// Primary check: fixed-position radial wheel active slot (1..4), works for every character & skin.
	if st.activeSlot >= 1 && st.activeSlot <= 4 {
		if st.activeSlot == kcfg.MainDPSSlot {
			st.offMainSince = time.Time{}
			st.mainReturnFails = 0
			return false
		}
		if st.offMainSince.IsZero() {
			st.offMainSince = now
			return false
		}
		if now.Sub(st.offMainSince) >= returnAfter && now.Sub(st.lastMainReturn) >= 2500*time.Millisecond {
			st.lastMainReturn = now
			st.mainReturnFails++
			if st.mainReturnFails >= 3 {
				st.mainSlotUnavailable = true
				return false
			}
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
			return true
		}
		return false
	}
	if st.activeCharID != "" && kcfg.MainDPSCharID != "" {
		if st.activeCharID == kcfg.MainDPSCharID {
			st.offMainSince = time.Time{}
			return false
		}
		if st.offMainSince.IsZero() {
			st.offMainSince = now
			return false
		}
		if now.Sub(st.offMainSince) >= returnAfter && now.Sub(st.lastMainReturn) >= 2500*time.Millisecond {
			st.lastMainReturn = now
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
			return true
		}
		return false
	}
	if st.ultStage == 1 {
		return false
	}
	if hp, ok := ck.hud.ReadHPPercent(img, vp); ok && hp < ck.hud.LowHPThreshold() {
		return false
	}
	if now.Sub(st.lastMainReturn) >= max(returnAfter+2500*time.Millisecond, 6*time.Second) {
		st.lastMainReturn = now
		_ = ck.execSwap(sess, kcfg.MainDPSSlot)
		return true
	}
	return false
}

func (ck *CombatKernel) execAttackCombo(sess *platform.Session, holdMs int) {
	if ck.attackFn != nil {
		_ = ck.attackFn(holdMs)
		return
	}
	if ck.act.UsingGamepad() {
		// UE5 XInput requires >=65ms button hold to register reliably across 60Hz frames.
		_ = ck.act.TapAttack(sess, 75)
		return
	}
	// Single atomic click per tick keeps QTE sampling at ~15-20Hz so 400-600ms parry/dodge windows are never missed.
	_ = ck.act.TapAttack(sess, min(max(holdMs, 32), 45))
}

func (ck *CombatKernel) callOr(hook, fallback func() error) error {
	if hook != nil {
		return hook()
	}
	return fallback()
}
func (ck *CombatKernel) execCapture(sess *platform.Session) (*image.RGBA, error) {
	if ck.captureFn != nil {
		return ck.captureFn()
	}
	return sess.Capture()
}
func (ck *CombatKernel) execAttack(sess *platform.Session, ms int) error {
	if ck.attackFn != nil {
		return ck.attackFn(ms)
	}
	return ck.act.TapAttack(sess, ms)
}
func (ck *CombatKernel) execSwap(sess *platform.Session, slot int) error {
	if ck.swapFn != nil {
		return ck.swapFn(slot)
	}
	return ck.act.SwitchPartySlot(sess, slot)
}
func (ck *CombatKernel) execSleep(sess *platform.Session, d time.Duration) error {
	if ck.sleepFn != nil {
		return ck.sleepFn(d)
	}
	if sess == nil {
		return nil
	}
	return sess.SleepInterruptible(d)
}
