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

// Actuators 负责 3D 角色移动、视角旋转与战斗按键/鼠标执行。
// 战斗路径强制使用纯键鼠（KBM）方案；仅当显式启用且非强制 KBM 时允许大世界使用虚拟手柄。
type Actuators struct {
	bus        *platform.InputBus
	layout     Layout
	cfg        config.C3Config
	combatMode CombatMode
	forceKBM   bool
}

func NewActuators(bus *platform.InputBus, cfg config.C3Config, layout Layout) *Actuators {
	return &Actuators{bus: bus, cfg: cfg, layout: layout, combatMode: CombatModeSimplifiedAssist}
}

func (a *Actuators) Layout() Layout             { return a.layout }
func (a *Actuators) SetCombatMode(m CombatMode) { a.combatMode = m }
func (a *Actuators) SetForceKBM(v bool)         { a.forceKBM = v }
func (a *Actuators) UsingGamepad() bool {
	return !a.forceKBM && a.bus != nil && a.bus.GamepadAvailable()
}

// WithKBMLease 为战斗与纯键鼠 3C 阶段强制申请键鼠前台租约，绝不经过虚拟手柄路径。
func (a *Actuators) WithKBMLease(sess *platform.Session, fn func() error) error {
	return a.bus.WithKBMLease(sess, fn)
}

func (a *Actuators) WithLease(sess *platform.Session, fn func() error) error {
	if a.forceKBM {
		return a.bus.WithKBMLease(sess, fn)
	}
	return a.bus.With3DLease(sess, fn)
}

func (a *Actuators) tapKBM(sess *platform.Session, vk, holdMs int) error {
	return a.bus.WithForegroundLease(sess, func() error { return a.bus.TapKey(sess, vk, holdMs) })
}

func (a *Actuators) clickKBM(sess *platform.Session, mouseBtn string, holdMs int) error {
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.ClickMouseButton(sess, platform.MouseButton(mouseBtn), holdMs)
	})
}

func (a *Actuators) tapKeyOrPad(sess *platform.Session, padBtn string, vk, holdMs int) error {
	if a.UsingGamepad() && padBtn != "" && a.bus.GamepadTap(padBtn, holdMs) {
		return nil
	}
	return a.tapKBM(sess, vk, holdMs)
}

func (a *Actuators) BeginMoveHold(sess *platform.Session, dir MoveDir) error {
	if a.bus == nil {
		return nil
	}
	return a.bus.BeginHoldKey(sess, a.vkForDir(dir))
}

func (a *Actuators) EndMoveHold(sess *platform.Session, dir MoveDir) error {
	if a.bus == nil {
		return nil
	}
	return a.bus.EndHoldKey(sess, a.vkForDir(dir))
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

// MoveAngle drives 360-degree locomotion relative to camera heading (0=forward, +90=right):
// Tier 1: Xbox LeftStick with XInput radial anti-deadzone (dz=7849/32767=0.2395) when enabled;
// Tier 2/3: KBM 8-chord WASD (including diagonals W+D, W+A, S+D, S+A) with zero PWM jitter.
func (a *Actuators) MoveAngle(sess *platform.Session, relDeg, speedFrac float64, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	if a.UsingGamepad() {
		const xinputDeadzone = 7849.0 / 32767.0
		sp := clampFloat(speedFrac, 0.15, 1.0)
		rOut := xinputDeadzone + (1.0-xinputDeadzone)*sp
		rad := relDeg * math.Pi / 180.0
		sx := int32(math.Round(math.Sin(rad) * 32767.0 * rOut))
		sy := int32(math.Round(math.Cos(rad) * 32767.0 * rOut))
		if a.bus.GamepadHoldStick(platform.GamepadStickLeft, sx, sy, time.Duration(holdMs)*time.Millisecond, sess) {
			return nil
		}
	}
	dirs := ChordForRelAngle(relDeg)
	return a.StepChord(sess, dirs, holdMs)
}

// StepChord holds a 1-key cardinal or 2-key diagonal WASD chord cleanly without 60Hz PWM oscillation.
func (a *Actuators) StepChord(sess *platform.Session, dirs []MoveDir, holdMs int) error {
	if len(dirs) == 0 {
		return nil
	}
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	if len(dirs) == 1 {
		return a.StepMove(sess, dirs[0], holdMs)
	}
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.HoldChord(sess, a.vkForDir(dirs[0]), a.vkForDir(dirs[1]), time.Duration(holdMs)*time.Millisecond)
	})
}

// ChordForRelAngle maps a camera-relative heading (-180..+180 deg) to the nearest 45-deg WASD chord.
func ChordForRelAngle(relDeg float64) []MoveDir {
	norm := ShortestAngleDiff(0, relDeg)
	idx := int(math.Round(norm/45.0)) % 8
	if idx < 0 {
		idx += 8
	}
	switch idx {
	case 0:
		return []MoveDir{MoveForward}
	case 1:
		return []MoveDir{MoveForward, MoveRight}
	case 2:
		return []MoveDir{MoveRight}
	case 3:
		return []MoveDir{MoveBackward, MoveRight}
	case 4:
		return []MoveDir{MoveBackward}
	case 5:
		return []MoveDir{MoveBackward, MoveLeft}
	case 6:
		return []MoveDir{MoveLeft}
	default:
		return []MoveDir{MoveForward, MoveLeft}
	}
}

// GazeAssisted8Chord solves the UE5 zero-RMSE keyboard allocation law: picks the discrete 45-deg
// WASD chord whose required camera yaw offset from idealGazeDeg is smallest (<= 22.5 deg),
// yielding exact continuous heading tracking with 0 Hz key switching.
func GazeAssisted8Chord(desiredWorldDeg, idealGazeDeg float64) (targetCamYawDeg float64, chord []MoveDir, gazeOffsetDeg float64) {
	bestAbs := 999.0
	bestK := 0
	for k := range 8 {
		chordDeg := float64(k * 45)
		camYaw := math.Mod(desiredWorldDeg-chordDeg+360.0, 360.0)
		off := ShortestAngleDiff(idealGazeDeg, camYaw)
		if math.Abs(off) < bestAbs {
			bestAbs = math.Abs(off)
			bestK = k
			targetCamYawDeg = camYaw
			gazeOffsetDeg = off
		}
	}
	return targetCamYawDeg, ChordForRelAngle(float64(bestK * 45)), gazeOffsetDeg
}

// HysteresisWalkAllocator enforces min-dwell (>=140ms) and deadband hysteresis when gaze is rigidly locked.
type HysteresisWalkAllocator struct {
	dwell     time.Duration
	lastChord int
	hasChord  bool
	lastAt    time.Time
}

func NewHysteresisWalkAllocator(dwellMs int) *HysteresisWalkAllocator {
	if dwellMs <= 0 {
		dwellMs = 140
	}
	return &HysteresisWalkAllocator{dwell: time.Duration(dwellMs) * time.Millisecond}
}

func (ha *HysteresisWalkAllocator) Select(relDeg float64, now time.Time) []MoveDir {
	norm := ShortestAngleDiff(0, relDeg)
	rawIdx := (int(math.Round(norm/45.0))%8 + 8) % 8
	if !ha.hasChord {
		ha.lastChord, ha.hasChord, ha.lastAt = rawIdx, true, now
		return ChordForRelAngle(float64(rawIdx * 45))
	}
	if rawIdx == ha.lastChord {
		return ChordForRelAngle(float64(ha.lastChord * 45))
	}
	curCenter := float64(ha.lastChord * 45)
	if math.Abs(ShortestAngleDiff(curCenter, relDeg)) < 30.0 || now.Sub(ha.lastAt) < ha.dwell {
		return ChordForRelAngle(curCenter)
	}
	ha.lastChord, ha.lastAt = rawIdx, now
	return ChordForRelAngle(float64(rawIdx * 45))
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
	return a.tapKBM(sess, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapDodge(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Sprint, a.layout.Timing.DodgeHoldMs)
}
func (a *Actuators) TapSkill(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Skill, a.layout.Timing.SkillHoldMs)
}
func (a *Actuators) TapUlt(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Ult, a.layout.Timing.UltHoldMs)
}
func (a *Actuators) ToggleMount(sess *platform.Session) error {
	return a.tapKeyOrPad(sess, a.layout.GamepadKeymap.Overworld.Mount, a.layout.Keymap.Mount, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) ToggleWalk(sess *platform.Session) error {
	if a.UsingGamepad() {
		return nil
	}
	return a.tapKBM(sess, a.layout.Keymap.WalkToggle, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapParry(sess *platform.Session) error {
	return a.clickKBM(sess, a.layout.Keymap.ParryButton, a.layout.Timing.ParryHoldMs)
}
func (a *Actuators) TapLockOn(sess *platform.Session) error {
	return a.clickKBM(sess, a.layout.Keymap.LockOnButton, a.layout.Timing.LockOnHoldMs)
}

func (a *Actuators) SwitchPartySlot(sess *platform.Session, slot1Based int) error {
	if slot1Based < 1 || slot1Based > 4 {
		return nil
	}
	return a.tapKBM(sess, a.layout.Keymap.Party[slot1Based-1], a.layout.Timing.PartySwitchHoldMs)
}

func (a *Actuators) TapAttack(sess *platform.Session, holdMs int) error {
	return a.clickKBM(sess, a.layout.Keymap.AttackButton, max(holdMs, 0))
}

// BeginAttackHold 在简化模式下按住左键持续触发游戏内置预设连招（不移动光标）。
func (a *Actuators) BeginAttackHold(sess *platform.Session) error {
	if a.bus == nil {
		return nil
	}
	return a.bus.BeginHoldMouseButton(sess, platform.MouseButton(a.layout.Keymap.AttackButton))
}

// EndAttackHold 释放持续普攻按住状态（在化解/闪避/处决/切人/退战前调用）。
func (a *Actuators) EndAttackHold(sess *platform.Session) error {
	if a.bus == nil {
		return nil
	}
	return a.bus.EndHoldMouseButton(sess, platform.MouseButton(a.layout.Keymap.AttackButton))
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
