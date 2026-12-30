package c3

import (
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

// Actuators 负责 3D 角色移动、视角旋转与战斗纯键鼠（KBM）按键/鼠标执行。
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

// WithKBMLease 为战斗与纯键鼠 3C 阶段强制申请键鼠前台租约。
func (a *Actuators) WithKBMLease(sess *platform.Session, fn func() error) error {
	return a.bus.WithKBMLease(sess, fn)
}

func (a *Actuators) WithLease(sess *platform.Session, fn func() error) error {
	return a.bus.WithForegroundLease(sess, fn)
}

func (a *Actuators) tapKBM(sess *platform.Session, vk, holdMs int) error {
	return a.bus.WithForegroundLease(sess, func() error { return a.bus.TapKey(sess, vk, holdMs) })
}

func (a *Actuators) clickKBM(sess *platform.Session, mouseBtn string, holdMs int) error {
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.ClickMouseButton(sess, platform.MouseButton(mouseBtn), holdMs)
	})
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
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.HoldKeyDuration(sess, a.vkForDir(dir), time.Duration(holdMs)*time.Millisecond)
	})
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

func (a *Actuators) SprintForward(sess *platform.Session, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.HoldChord(sess, a.layout.Keymap.Forward, a.layout.Keymap.Sprint, time.Duration(holdMs)*time.Millisecond)
	})
}

func (a *Actuators) Vault(sess *platform.Session) error {
	hold, jumpDelay := time.Duration(a.cfg.Locomotion.VaultHoldMs)*time.Millisecond, time.Duration(a.layout.Timing.VaultJumpDelayMs)*time.Millisecond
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
	return a.tapKBM(sess, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapExecute(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) TapDodge(sess *platform.Session) error {
	vk := a.layout.Keymap.Dodge
	if vk <= 0 {
		vk = a.layout.Keymap.Sprint
	}
	return a.tapKBM(sess, vk, a.layout.Timing.DodgeHoldMs)
}
func (a *Actuators) TapSkill(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Skill, a.layout.Timing.SkillHoldMs)
}
func (a *Actuators) TapUlt(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Ult, a.layout.Timing.UltHoldMs)
}
func (a *Actuators) ToggleMount(sess *platform.Session) error {
	return a.tapKBM(sess, a.layout.Keymap.Mount, a.layout.Timing.InteractHoldMs)
}
func (a *Actuators) ToggleWalk(sess *platform.Session) error {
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
	_, _, err := a.rotateCameraTimed(sess, dx, dy)
	return err
}

func (a *Actuators) rotateCameraTimed(sess *platform.Session, dx, dy int) (start, end time.Time, err error) {
	err = a.bus.WithForegroundLease(sess, func() error {
		start = time.Now()
		if err := a.bus.RotateCameraDelta(sess, dx, dy); err != nil {
			return err
		}
		end = time.Now()
		return sess.SleepInterruptible(time.Duration(a.layout.Timing.TurnSettleS * float64(time.Second)))
	})
	return
}

func (a *Actuators) vkForDir(dir MoveDir) int {
	m := map[MoveDir]int{MoveBackward: a.layout.Keymap.Backward, MoveLeft: a.layout.Keymap.Left, MoveRight: a.layout.Keymap.Right}
	if vk, ok := m[dir]; ok {
		return vk
	}
	return a.layout.Keymap.Forward
}
