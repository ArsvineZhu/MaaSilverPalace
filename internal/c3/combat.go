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
	act   *Actuators
	qte   *QTESensor
	radar *RadarSensor
	servo *CameraServo
	hud   *CombatHUDSensor
	cfg   config.C3CombatConfig

	captureFn func() (*image.RGBA, error)
	qteFn     func(*image.RGBA) QTEKind
	parryFn   func() error
	dodgeFn   func() error
	executeFn func() error
	attackFn  func(int) error
	skillFn   func() error
	ultFn     func() error
	swapFn    func(int) error
	sleepFn   func(time.Duration) error
}

func NewCombatKernel(act *Actuators, qte *QTESensor, radar *RadarSensor, servo *CameraServo, cfg config.C3CombatConfig) *CombatKernel {
	lay := DefaultLayout()
	if act != nil {
		lay = act.Layout()
	}
	return &CombatKernel{act: act, qte: qte, radar: radar, servo: servo, hud: NewCombatHUDSensor(lay), cfg: cfg}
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
	holdMs := max(kcfg.AttackHoldMs, ck.cfg.BurstClickHoldMs)
	if kcfg.AttackHoldMs > 0 {
		holdMs = kcfg.AttackHoldMs
	}
	poll := time.Duration(ck.act.Layout().Timing.CombatPollS * float64(time.Second))
	if poll <= 0 {
		poll = 40 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)

	callOr := func(hook func() error, fallback func() error) error {
		if hook != nil {
			return hook()
		}
		return fallback()
	}
	capture := func() (*image.RGBA, error) {
		if ck.captureFn != nil {
			return ck.captureFn()
		}
		return sess.Capture()
	}
	attack := func(ms int) error {
		if ck.attackFn != nil {
			return ck.attackFn(ms)
		}
		return ck.act.TapAttack(sess, ms)
	}
	swap := func(slot int) error {
		if ck.swapFn != nil {
			return ck.swapFn(slot)
		}
		return ck.act.SwitchPartySlot(sess, slot)
	}
	sleep := func(d time.Duration) error {
		if ck.sleepFn != nil {
			return ck.sleepFn(d)
		}
		if sess == nil {
			return nil
		}
		return sess.SleepInterruptible(d)
	}

	outcome := CombatTimeout
	body := func() error {
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && ck.swapFn == nil {
			_ = swap(kcfg.MainDPSSlot)
		}
		var lastGapClose, lastRadarDef, lastSurvivalSwap, lastBuffSwap time.Time
		var pendingCounter bool
		var hudMissStreak, roleIdx int

		for tick := 0; time.Now().Before(deadline); tick++ {
			if sess != nil && sess.Stopping() {
				outcome = CombatStopped
				return nil
			}
			img, err := capture()
			if err != nil {
				outcome = CombatStopped
				return err
			}
			var vp viewportMapper
			if sess != nil {
				vp = sess.Viewport()
			}
			if ck.hud.InCombatHUD(img, vp) {
				hudMissStreak = 0
			} else {
				hudMissStreak++
			}
			if kcfg.CheckTerminal != nil && (ck.captureFn != nil || hudMissStreak >= 4 || tick%30 == 29) {
				if out, done := kcfg.CheckTerminal(img, tick); done {
					outcome = out
					return nil
				}
			}

			cue := QTENone
			if ck.qteFn != nil {
				cue = ck.qteFn(img)
			} else if ck.qte != nil {
				cue = ck.qte.Detect(img)
			}
			switch cue {
			case QTEParry:
				_ = callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
				pendingCounter = true
				continue
			case QTEDodge:
				_ = callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
				pendingCounter = true
				continue
			case QTEExecute:
				pendingCounter = false
				_ = callOr(ck.executeFn, func() error { return ck.act.TapInteract(sess) })
				continue
			case QTEParryPreAlert, QTEDodgePreAlert:
				_ = attack(min(max(holdMs, 35), 45))
				_ = sleep(poll)
				continue
			}

			if pendingCounter {
				pendingCounter = false
				_ = attack(holdMs)
				continue
			}

			rd := ck.radar.ReadMode(img, vp, kcfg.ArenaMinimap)
			if time.Since(lastRadarDef) > 550*time.Millisecond && (rd.Cue == RadarCueParry || rd.Cue == RadarCueDodge) {
				lastRadarDef = time.Now()
				if rd.Cue == RadarCueParry {
					_ = callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
				} else {
					_ = callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
				}
				pendingCounter = true
				continue
			}

			if kcfg.LowHPSwapSlot >= 1 && kcfg.LowHPSwapSlot <= 4 && time.Since(lastSurvivalSwap) > 8*time.Second {
				if hp, ok := ck.hud.ReadHPPercent(img, vp); ok && hp < ck.hud.LowHPThreshold() {
					lastSurvivalSwap = time.Now()
					_ = swap(kcfg.LowHPSwapSlot)
					continue
				}
			}

			if rd.HasEnemy && !rd.InMelee && time.Since(lastGapClose) > 850*time.Millisecond && sess != nil {
				if ck.servo != nil {
					_ = ck.servo.RotateToYaw(sess, rd.BearingDeg)
				}
				_ = callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
				_ = ck.act.StepMove(sess, MoveForward, 200)
				_ = ck.act.TapLockOn(sess)
				lastGapClose = time.Now()
				continue
			}

			if mode == CombatModeClassicRotation {
				if kcfg.IncludeUltimate && ck.hud.UltReady(img, vp) {
					_ = callOr(ck.ultFn, func() error { return ck.act.TapUlt(sess) })
					continue
				}
				if kcfg.IncludeSkill && ck.hud.SkillReady(img, vp) {
					_ = callOr(ck.skillFn, func() error { return ck.act.TapSkill(sess) })
					continue
				}
				if len(kcfg.SquadRoles) > 1 && time.Since(lastBuffSwap) > 6*time.Second {
					roleIdx = (roleIdx + 1) % len(kcfg.SquadRoles)
					lastBuffSwap = time.Now()
					_ = swap(kcfg.SquadRoles[roleIdx].Slot)
					continue
				}
			} else if kcfg.AllowBuffSwap && len(kcfg.SquadRoles) > 1 {
				interval := time.Duration(nonZeroOr(kcfg.BuffSwapIntervalS, 30.0) * float64(time.Second))
				if lastBuffSwap.IsZero() {
					lastBuffSwap = time.Now()
				} else if time.Since(lastBuffSwap) >= interval {
					roleIdx = (roleIdx + 1) % len(kcfg.SquadRoles)
					lastBuffSwap = time.Now()
					_ = swap(kcfg.SquadRoles[roleIdx].Slot)
					continue
				}
			}

			_ = attack(holdMs)
			_ = sleep(poll)
		}
		return nil
	}

	if sess != nil {
		return outcome, ck.act.WithLease(sess, body)
	}
	return outcome, body()
}
