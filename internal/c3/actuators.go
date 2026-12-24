package c3

import (
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type MoveDir string

const (
	MoveForward  MoveDir = "forward"
	MoveBackward MoveDir = "backward"
	MoveLeft     MoveDir = "left"
	MoveRight    MoveDir = "right"
)

// Actuators executes 3D character locomotion, camera turns, and combat actions.
// Prefers headless Xbox 360 virtual gamepad when ViGEmBus is available (zero mouse hijack),
// falling back transparently to OS foreground KBM/Mouse inputs.
type Actuators struct {
	bus        *platform.InputBus
	layout     Layout
	cfg        config.C3Config
	combatMode CombatMode
}

func NewActuators(bus *platform.InputBus, cfg config.C3Config, layout Layout) *Actuators {
	return &Actuators{bus: bus, cfg: cfg, layout: layout, combatMode: CombatModeSimplifiedAssist}
}

func (a *Actuators) Layout() Layout             { return a.layout }
func (a *Actuators) SetCombatMode(m CombatMode) { a.combatMode = m }
func (a *Actuators) UsingGamepad() bool         { return a.bus != nil && a.bus.GamepadAvailable() }

func (a *Actuators) gpCombat() GamepadCombatSpec {
	if a.combatMode == CombatModeClassicRotation {
		return a.layout.GamepadKeymap.ClassicCombat
	}
	return a.layout.GamepadKeymap.SimplifiedCombat
}

func (a *Actuators) WithLease(sess *platform.Session, fn func() error) error {
	return a.bus.With3DLease(sess, fn)
}

func (a *Actuators) tapKeyOrPad(sess *platform.Session, padBtn string, vk, holdMs int) error {
	if padBtn != "" && a.bus.GamepadTap(padBtn, holdMs) {
		return nil
	}
	return a.bus.WithForegroundLease(sess, func() error { return a.bus.TapKey(sess, vk, holdMs) })
}

func (a *Actuators) clickBtnOrPad(sess *platform.Session, padBtn, mouseBtn string, holdMs int) error {
	if padBtn != "" && a.bus.GamepadTap(padBtn, holdMs) {
		return nil
	}
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.ClickMouseButton(sess, platform.MouseButton(mouseBtn), holdMs)
	})
}

func (a *Actuators) StepMove(sess *platform.Session, dir MoveDir, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	if a.UsingGamepad() {
		var sx, sy int32
		switch dir {
		case MoveBackward:
			sy = -32767
		case MoveLeft:
			sx = -32767
		case MoveRight:
			sx = 32767
		default:
			sy = 32767
		}
		if a.bus.GamepadHoldStick(platform.GamepadStickLeft, sx, sy, time.Duration(holdMs)*time.Millisecond, sess) {
			return nil
		}
	}
	return a.bus.WithForegroundLease(sess, func() error { return a.bus.HoldKey(sess, a.vkForDir(dir), time.Duration(holdMs)*time.Millisecond) })
}

// MoveAngle drives continuous 360-degree locomotion relative to camera heading (0=forward, +90=right)
// via Xbox LeftStick when available, falling back to cardinal StepMove on KBM.
func (a *Actuators) MoveAngle(sess *platform.Session, relDeg, speedFrac float64, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	if a.UsingGamepad() {
		sp := clampFloat(speedFrac, 0.25, 1.0)
		rad := relDeg * math.Pi / 180.0
		sx := int32(math.Round(math.Sin(rad) * 32767.0 * sp))
		sy := int32(math.Round(math.Cos(rad) * 32767.0 * sp))
		if a.bus.GamepadHoldStick(platform.GamepadStickLeft, sx, sy, time.Duration(holdMs)*time.Millisecond, sess) {
			return nil
		}
	}
	norm := ShortestAngleDiff(0, relDeg)
	switch {
	case norm >= 45 && norm <= 135:
		return a.StepMove(sess, MoveRight, holdMs)
	case norm <= -45 && norm >= -135:
		return a.StepMove(sess, MoveLeft, holdMs)
	case norm > 135 || norm < -135:
		return a.StepMove(sess, MoveBackward, holdMs)
	default:
		return a.StepMove(sess, MoveForward, holdMs)
	}
}

func (a *Actuators) SprintForward(sess *platform.Session, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	if a.UsingGamepad() && a.bus.GamepadHoldStickWithButton(
		platform.GamepadStickLeft, 0, 32767, a.layout.GamepadKeymap.Overworld.Sprint,
		time.Duration(holdMs)*time.Millisecond, 0, false, sess,
	) {
		return nil
	}
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.HoldChord(sess, a.layout.Keymap.Forward, a.layout.Keymap.Sprint, time.Duration(holdMs)*time.Millisecond)
	})
}

func (a *Actuators) Vault(sess *platform.Session) error {
	hold, jumpDelay := time.Duration(a.cfg.Locomotion.VaultHoldMs)*time.Millisecond, time.Duration(a.layout.Timing.VaultJumpDelayMs)*time.Millisecond
	if a.UsingGamepad() && a.bus.GamepadHoldStickWithButton(
		platform.GamepadStickLeft, 0, 32767, a.layout.GamepadKeymap.Overworld.Jump,
		hold, jumpDelay, true, sess,
	) {
		return nil
	}
	return a.bus.WithForegroundLease(sess, func() error {
		if err := sess.KeyDown(a.layout.Keymap.Forward); err != nil {
			return err
		}
		defer func() { _ = sess.KeyUp(a.layout.Keymap.Forward) }()
		if err := sess.SleepInterruptible(jumpDelay); err != nil {
			return err
		}
		if err := a.bus.TapKey(sess, a.layout.Keymap.Jump, a.layout.Timing.VaultJumpHoldMs); err != nil {
			return err
		}
		if hold > jumpDelay {
			return sess.SleepInterruptible(hold - jumpDelay)
		}
		return nil
	})
}

func (a *Actuators) TapInteract(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.layout.GamepadKeymap.Overworld.Interact, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapExecute(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.gpCombat().Execute, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapDodge(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.gpCombat().Dodge, a.layout.Keymap.Sprint, a.layout.Timing.DodgeHoldMs)
}
func (a *Actuators) TapSkill(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.gpCombat().Skill, a.layout.Keymap.Skill, a.layout.Timing.SkillHoldMs)
}
func (a *Actuators) TapUlt(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.gpCombat().Ult, a.layout.Keymap.Ult, a.layout.Timing.UltHoldMs)
}
func (a *Actuators) ToggleMount(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.layout.GamepadKeymap.Overworld.Mount, a.layout.Keymap.Mount, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) ToggleWalk(sess *platform.Session) error {
	if a.UsingGamepad() {
		return nil
	}
	return a.bus.WithForegroundLease(sess, func() error { return a.bus.TapKey(sess, a.layout.Keymap.WalkToggle, a.layout.Timing.InteractHoldMs) })
}
func (a *Actuators) TapParry(sess *platform.Session) error {
	return a.clickBtnOrPad(sess, a.gpCombat().Parry, a.layout.Keymap.ParryButton, a.layout.Timing.ParryHoldMs)
}
func (a *Actuators) TapLockOn(sess *platform.Session) error {
	return a.clickBtnOrPad(sess, a.gpCombat().LockOn, a.layout.Keymap.LockOnButton, a.layout.Timing.LockOnHoldMs)
}

func (a *Actuators) SwitchPartySlot(sess *platform.Session, slot1Based int) error {
	if slot1Based < 1 || slot1Based > 4 {
		return nil
	}
	return a.tapKeyOrPad(sess, a.layout.GamepadKeymap.Party[slot1Based-1], a.layout.Keymap.Party[slot1Based-1], a.layout.Timing.PartySwitchHoldMs)
}

func (a *Actuators) TapAttack(sess *platform.Session, holdMs int) error {
	return a.clickBtnOrPad(sess, a.gpCombat().Attack, a.layout.Keymap.AttackButton, max(holdMs, 0))
}

func (a *Actuators) RotateCamera(sess *platform.Session, dx, dy int) error {
	if a.UsingGamepad() {
		rate := a.cfg.Calibration.DefaultYawDegPerPx
		if rate <= 0 {
			rate = 0.0445
		}
		return a.RotateCameraDeg(sess, float64(dx)*rate, -float64(dy)*rate*0.65)
	}
	return a.bus.WithForegroundLease(sess, func() error {
		if err := a.bus.RotateCameraDelta(sess, dx, dy); err != nil {
			return err
		}
		return sess.SleepInterruptible(time.Duration(a.layout.Timing.TurnSettleS * float64(time.Second)))
	})
}

// RotateCameraDeg rotates camera yaw (+right/-left) and pitch (+up/-down) using the live-calibrated
// Xbox RightStick ramp curve (250ms = 7.0deg, steady-state 206 deg/s) with zero mouse cursor movement.
func (a *Actuators) RotateCameraDeg(sess *platform.Session, yawDeg, pitchDeg float64) error {
	if math.Abs(yawDeg) < 0.5 && math.Abs(pitchDeg) < 0.5 {
		return nil
	}
	if !a.UsingGamepad() {
		rate := max(a.cfg.Calibration.DefaultYawDegPerPx, 0.008)
		return a.RotateCamera(sess, int(math.Round(yawDeg/rate)), int(math.Round(-pitchDeg/rate)))
	}
	rampMs := float64(max(a.cfg.Calibration.GamepadYawRampMs, 100))
	rampDeg := a.cfg.Calibration.GamepadYawRampDeg
	if rampDeg <= 0 {
		rampDeg = 7.0
	}
	rateDegS := a.cfg.Calibration.GamepadYawRateDegPerS
	if rateDegS <= 10 {
		rateDegS = 206.0
	}
	durFor := func(deg float64) time.Duration {
		absD := math.Abs(deg)
		var ms float64
		if absD <= rampDeg {
			ms = 110.0 + (absD/rampDeg)*(rampMs-110.0)
		} else {
			ms = rampMs + ((absD-rampDeg)/rateDegS)*1000.0
		}
		return time.Duration(clampFloat(ms, 100, 1150)) * time.Millisecond
	}
	if math.Abs(yawDeg) >= 0.5 {
		sx := int32(32767)
		if yawDeg < 0 {
			sx = -32767
		}
		_ = a.bus.GamepadHoldStick(platform.GamepadStickRight, sx, 0, durFor(yawDeg), sess)
	}
	if math.Abs(pitchDeg) >= 0.5 {
		sy := int32(24000)
		if pitchDeg < 0 {
			sy = -24000
		}
		_ = a.bus.GamepadHoldStick(platform.GamepadStickRight, 0, sy, durFor(pitchDeg), sess)
	}
	if sess != nil {
		return sess.SleepInterruptible(time.Duration(a.layout.Timing.TurnSettleS * float64(time.Second)))
	}
	return nil
}

func (a *Actuators) vkForDir(dir MoveDir) int {
	m := map[MoveDir]int{MoveBackward: a.layout.Keymap.Backward, MoveLeft: a.layout.Keymap.Left, MoveRight: a.layout.Keymap.Right}
	if vk, ok := m[dir]; ok {
		return vk
	}
	return a.layout.Keymap.Forward
}
