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

type BurstPlan struct {
	LockOn       bool
	Parry        bool
	Dodge        bool
	AttackClicks int
	AttackHoldMs int
	AttackGapMs  int
	CastSkill    bool
	CastUlt      bool
}

// Actuators executes 3D character locomotion, camera turns, and combat combos under ForegroundLease.
type Actuators struct {
	bus    *platform.InputBus
	layout Layout
	cfg    config.C3Config
}

func NewActuators(bus *platform.InputBus, cfg config.C3Config, layout Layout) *Actuators {
	return &Actuators{bus: bus, cfg: cfg, layout: layout}
}

func (a *Actuators) Layout() Layout { return a.layout }

func (a *Actuators) WithLease(sess *platform.Session, fn func() error) error {
	return a.bus.WithForegroundLease(sess, fn)
}

func (a *Actuators) StepMove(sess *platform.Session, dir MoveDir, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Locomotion.StepHoldMs
	}
	vk := a.vkForDir(dir)
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.HoldKey(sess, vk, time.Duration(holdMs)*time.Millisecond)
	})
}

func (a *Actuators) Vault(sess *platform.Session) error {
	hold := time.Duration(a.cfg.Locomotion.VaultHoldMs) * time.Millisecond
	jumpDelay := time.Duration(a.layout.Timing.VaultJumpDelayMs) * time.Millisecond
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
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.TapKey(sess, a.layout.Keymap.Interact, a.layout.Timing.InteractHoldMs)
	})
}

func (a *Actuators) SwitchPartySlot(sess *platform.Session, slot1Based int) error {
	if slot1Based < 1 || slot1Based > 4 {
		return nil
	}
	vk := a.layout.Keymap.Party[slot1Based-1]
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.TapKey(sess, vk, a.layout.Timing.PartySwitchHoldMs)
	})
}

func (a *Actuators) TapParry(sess *platform.Session) error {
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.ClickMouseButton(sess, platform.MouseButton(a.layout.Keymap.ParryButton), a.layout.Timing.ParryHoldMs)
	})
}

func (a *Actuators) TapDodge(sess *platform.Session) error {
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.TapKey(sess, a.layout.Keymap.Sprint, a.layout.Timing.DodgeHoldMs)
	})
}

func (a *Actuators) TapAttack(sess *platform.Session, holdMs int) error {
	if holdMs <= 0 {
		holdMs = a.cfg.Combat.BurstClickHoldMs
	}
	return a.bus.WithForegroundLease(sess, func() error {
		return a.bus.ClickMouseButton(sess, platform.MouseButton(a.layout.Keymap.AttackButton), holdMs)
	})
}

func (a *Actuators) RotateCamera(sess *platform.Session, dx, dy int) error {
	return a.bus.WithForegroundLease(sess, func() error {
		if err := a.bus.RotateCameraDelta(sess, dx, dy); err != nil {
			return err
		}
		settle := time.Duration(a.layout.Timing.TurnSettleS * float64(time.Second))
		return sess.SleepInterruptible(settle)
	})
}

func (a *Actuators) CombatBurst(sess *platform.Session, plan BurstPlan) error {
	clicks := plan.AttackClicks
	if clicks < 0 {
		clicks = a.cfg.Combat.BurstClicks
	}
	holdMs := plan.AttackHoldMs
	if holdMs <= 0 {
		holdMs = a.cfg.Combat.BurstClickHoldMs
	}
	gap := time.Duration(plan.AttackGapMs) * time.Millisecond
	if plan.AttackGapMs <= 0 {
		gap = time.Duration(a.cfg.Combat.BurstClickGapMs) * time.Millisecond
	}

	return a.bus.WithForegroundLease(sess, func() error {
		if plan.LockOn {
			_ = a.bus.ClickMouseButton(sess, platform.MouseButton(a.layout.Keymap.LockOnButton), a.layout.Timing.LockOnHoldMs)
		}
		if plan.Parry {
			if err := a.bus.ClickMouseButton(sess, platform.MouseButton(a.layout.Keymap.ParryButton), a.layout.Timing.ParryHoldMs); err != nil {
				return err
			}
		}
		if plan.Dodge {
			if plan.Parry {
				_ = sess.SleepInterruptible(40 * time.Millisecond)
			}
			if err := a.bus.TapKey(sess, a.layout.Keymap.Sprint, a.layout.Timing.DodgeHoldMs); err != nil {
				return err
			}
		}
		for i := range clicks {
			if sess.Stopping() {
				return nil
			}
			if err := a.bus.ClickMouseButton(sess, platform.MouseButton(a.layout.Keymap.AttackButton), holdMs); err != nil {
				return err
			}
			if i+1 < clicks {
				if err := sess.SleepInterruptible(gap); err != nil {
					return err
				}
			}
		}
		if plan.CastSkill {
			_ = a.bus.TapKey(sess, a.layout.Keymap.Skill, a.layout.Timing.SkillHoldMs)
		}
		if plan.CastUlt {
			_ = a.bus.TapKey(sess, a.layout.Keymap.Ult, a.layout.Timing.UltHoldMs)
		}
		return nil
	})
}

func (a *Actuators) vkForDir(dir MoveDir) int {
	switch dir {
	case MoveBackward:
		return a.layout.Keymap.Backward
	case MoveLeft:
		return a.layout.Keymap.Left
	case MoveRight:
		return a.layout.Keymap.Right
	default:
		return a.layout.Keymap.Forward
	}
}
