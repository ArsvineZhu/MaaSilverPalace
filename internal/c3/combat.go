package c3

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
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

type SquadSlotRole struct {
	Slot          int     `json:"slot"`
	CharacterID   string  `json:"character_id,omitempty"`
	Archetype     string  `json:"archetype"`
	MinFieldS     float64 `json:"min_field_s"`
	BuffIntervalS float64 `json:"buff_interval_s"`
}

type CombatKernelConfig struct {
	Timeout           time.Duration
	Mode              CombatMode
	ArenaMinimap      bool
	MainDPSSlot       int
	LowHPSwapSlot     int
	AllowBuffSwap     bool
	BuffSwapIntervalS float64
	SquadRoles        []SquadSlotRole
	AttackHoldMs      int
	AttackBursts      int
	IncludeSkill      bool
	IncludeUltimate   bool
	CheckTerminal     func(img *image.RGBA, tick int) (CombatOutcome, bool)
}

// CombatKernel runs a non-blocking 25Hz atomic-action loop cooperating with Simplified Mode
// (or optional classic_rotation) using QTESensor, RadarSensor, and zero-OCR CombatHUDSensor.
type CombatKernel struct {
	act        *Actuators
	qte        *QTESensor
	radar      *RadarSensor
	servo      *CameraServo
	hud        *CombatHUDSensor
	cfg        config.C3CombatConfig
	captureFn  func() (*image.RGBA, error)
	qteFn      func(*image.RGBA) QTEKind
	parryFn    func() error
	dodgeFn    func() error
	executeFn  func() error
	attackFn   func(int) error
	skillFn    func() error
	ultFn      func() error
	swapFn     func(int) error
	gapCloseFn func(float64) error
	sleepFn    func(time.Duration) error
}

func NewCombatKernel(act *Actuators, qte *QTESensor, radar *RadarSensor, servo *CameraServo, cfg config.C3CombatConfig) *CombatKernel {
	lay := DefaultLayout()
	if act != nil {
		lay = act.Layout()
	}
	return &CombatKernel{act: act, qte: qte, radar: radar, servo: servo, hud: NewCombatHUDSensor(lay), cfg: cfg}
}

type combatTickState struct {
	lastGapClose     time.Time
	lastRadarDef     time.Time
	lastSurvivalSwap time.Time
	lastBuffSwap     time.Time
	lockedOnce       bool
	pendingCounter   bool
	hudMissStreak    int
	roleIdx          int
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
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && ck.swapFn == nil {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
		}
		var st combatTickState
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
		_ = ck.callOr(ck.executeFn, func() error { return ck.act.TapInteract(sess) })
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
	// High-confidence outer-rim crimson attack arc (>=42px, S>=165, V>=170) triggers reactive dodge (1200ms cooldown).
	if rd.Cue == RadarCueAttackAlert && time.Since(st.lastRadarDef) > 1200*time.Millisecond {
		st.lastRadarDef, st.pendingCounter = time.Now(), true
		_ = ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		return true
	}
	if kcfg.LowHPSwapSlot >= 1 && kcfg.LowHPSwapSlot <= 4 && time.Since(st.lastSurvivalSwap) > 8*time.Second {
		if hp, ok := ck.hud.ReadHPPercent(img, vp); ok && hp < ck.hud.LowHPThreshold() {
			st.lastSurvivalSwap = time.Now()
			_ = ck.execSwap(sess, kcfg.LowHPSwapSlot)
			return true
		}
	}
	// Gap-close with W ONLY (never SHIFT sprint, which triggers dodge in Silver Palace!) and one-shot calibrated turn.
	if rd.HasEnemy && !rd.InMelee && time.Since(st.lastGapClose) > 1100*time.Millisecond {
		if ck.gapCloseFn != nil {
			_ = ck.gapCloseFn(rd.BearingDeg)
			st.lastGapClose = time.Now()
			return true
		}
		if sess != nil {
			bigTurn := false
			if ck.servo != nil && ck.servo.compass != nil {
				if yaw, _, ok := ck.servo.compass.ReadYawMode(img, vp, kcfg.ArenaMinimap); ok {
					errDeg := ShortestAngleDiff(yaw, rd.BearingDeg)
					if errDeg > 18 || errDeg < -18 {
						_ = ck.servo.TurnByDeg(sess, errDeg*0.85)
						bigTurn = errDeg > 60 || errDeg < -60
					}
				}
			}
			_ = ck.act.StepMove(sess, MoveForward, 160)
			// Only tap lock-on once at combat entry or after a large re-facing turn (avoid toggling lock-on off!).
			if !st.lockedOnce || bigTurn {
				_ = ck.act.TapLockOn(sess)
				st.lockedOnce = true
			}
			st.lastGapClose = time.Now()
			return true
		}
	}
	return false
}

func (ck *CombatKernel) stepModeAction(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, mode CombatMode, st *combatTickState) bool {
	if mode == CombatModeClassicRotation {
		if kcfg.IncludeUltimate && ck.hud.UltReady(img, vp) {
			_ = ck.callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
			return true
		}
		if kcfg.IncludeSkill && ck.hud.SkillReady(img, vp) {
			_ = ck.callOr(ck.skillFn, func() error { return ck.act.TapSkill(sess) })
			return true
		}
		if len(kcfg.SquadRoles) > 1 && time.Since(st.lastBuffSwap) > 6*time.Second {
			st.roleIdx = (st.roleIdx + 1) % len(kcfg.SquadRoles)
			st.lastBuffSwap = time.Now()
			_ = ck.execSwap(sess, kcfg.SquadRoles[st.roleIdx].Slot)
			return true
		}
		return false
	}
	if kcfg.IncludeUltimate && ck.hud.UltReady(img, vp) {
		_ = ck.callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
		return true
	}
	if kcfg.AllowBuffSwap && len(kcfg.SquadRoles) > 1 {
		interval := time.Duration(nonZeroOr(kcfg.BuffSwapIntervalS, 30.0) * float64(time.Second))
		if st.lastBuffSwap.IsZero() {
			st.lastBuffSwap = time.Now()
		} else if time.Since(st.lastBuffSwap) >= interval {
			st.roleIdx = (st.roleIdx + 1) % len(kcfg.SquadRoles)
			st.lastBuffSwap = time.Now()
			_ = ck.execSwap(sess, kcfg.SquadRoles[st.roleIdx].Slot)
			return true
		}
	}
	return false
}

func (ck *CombatKernel) execAttackCombo(sess *platform.Session, holdMs int) {
	if ck.attackFn != nil {
		_ = ck.attackFn(holdMs)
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
