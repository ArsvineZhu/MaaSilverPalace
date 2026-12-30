package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

func (ck *CombatKernel) pickSurvivalSwapSlot(kcfg CombatKernelConfig, st *combatTickState) int {
	isValid := func(slot int) bool {
		return slot >= 1 && slot <= 4 && slot != st.activeSlot && !st.downedSlots[slot]
	}
	if isValid(kcfg.LowHPSwapSlot) {
		return kcfg.LowHPSwapSlot
	}
	for _, r := range kcfg.SquadRoles {
		if (r.Archetype == "sustain" || r.Archetype == "support") && isValid(r.Slot) {
			return r.Slot
		}
	}
	for _, r := range kcfg.SquadRoles {
		if isValid(r.Slot) {
			return r.Slot
		}
	}
	for slot := 1; slot <= 4; slot++ {
		if slot != kcfg.MainDPSSlot && isValid(slot) {
			return slot
		}
	}
	return 0
}

// checkSurvivalAndEmergencyDodge 监测血量骤降与低血阈值：优先切出存活辅助/备用槽位保命，
// 若切人处于冷却或无可用替补则主动 Shift 闪避脱离连续受击，防止站桩挨打致死。
func (ck *CombatKernel) checkSurvivalAndEmergencyDodge(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, st *combatTickState) bool {
	// 大招红屏会把血条染红，读数会突然掉下去；此时不能据此切人或闪避。
	if combatRedOverlay(img) || ck.hud.HPBarRedTinted(img, vp) {
		return false
	}
	hp, ok := ck.hud.ReadHPPercent(img, vp)
	if !ok {
		return false
	}
	now := ck.now()
	sharpDrop := st.hasLastHP && (st.lastHP-hp >= 0.08)
	lowHP := hp < ck.hud.LowHPThreshold()
	st.lastHP = hp
	st.hasLastHP = true

	if lowHP {
		if target := ck.pickSurvivalSwapSlot(kcfg, st); target > 0 &&
			(st.lastSurvivalSwap.IsZero() || now.Sub(st.lastSurvivalSwap) > 8*time.Second) {
			ck.stopAttackHold(sess, st)
			ck.stopMoveHold(sess, st)
			st.lastSurvivalSwap = now
			st.lowHPProtectedUntil = now.Add(12 * time.Second)
			st.offMainSince = now
			st.inSurvivalSwap = true
			st.ultStage = 0
			st.hasLastHP = false
			_ = ck.execSwapWithTrack(sess, target, st)
			return true
		}
	}
	if (sharpDrop || lowHP) && (st.lastDamageDodgeAt.IsZero() || now.Sub(st.lastDamageDodgeAt) > 900*time.Millisecond) {
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
		st.lastDamageDodgeAt = now
		_ = ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		return true
	}
	return false
}

func (ck *CombatKernel) stepGapCloseAndLockOn(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, rd RadarReading, st *combatTickState) bool {
	now := ck.now()
	// 仅用 W 键纯键鼠非阻塞贴近（禁止按 Shift 冲刺，白银之城中 Shift 会直接触发闪避）。
	if rd.HasEnemy && !rd.InMelee && now.Sub(st.lastGapClose) > 1100*time.Millisecond {
		if ck.gapCloseFn != nil {
			_ = ck.gapCloseFn(rd.BearingDeg)
			st.lastGapClose = now
			return true
		}
		if sess != nil || ck.beginForwardFn != nil {
			bigTurn := false
			if sess != nil && ck.servo != nil && ck.servo.compass != nil {
				if yaw, _, ok := ck.servo.compass.ReadYawMode(img, vp, kcfg.ArenaMinimap); ok {
					relDeg := ShortestAngleDiff(yaw, rd.BearingDeg)
					if relDeg > 18.0 || relDeg < -18.0 {
						_ = ck.servo.TurnByDeg(sess, relDeg*0.85)
						bigTurn = relDeg > 60 || relDeg < -60
					}
				}
			}
			ck.beginMoveHold(sess, st, 160*time.Millisecond)
			if !ck.isLockedOn(img, vp) && (bigTurn || now.Sub(st.lastLockAttempt) >= 900*time.Millisecond) {
				ck.execLockOn(sess, st)
			}
			st.lastGapClose = now
			return true
		}
	}
	// 闭环重锁：雷达有敌人每 900ms 补锁，雷达瞬时遮挡但仍处于战斗 HUD 时每 1400ms 兜底重锁。
	needRetry := (rd.HasEnemy && now.Sub(st.lastLockAttempt) >= 900*time.Millisecond) ||
		(!rd.HasEnemy && ck.inCombatHUD(img, vp, kcfg) && now.Sub(st.lastLockAttempt) >= 1400*time.Millisecond)
	if (sess != nil || ck.lockOnFn != nil) && needRetry && !ck.isLockedOn(img, vp) {
		if rd.HasEnemy && sess != nil && ck.servo != nil && ck.servo.compass != nil {
			if yaw, _, ok := ck.servo.compass.ReadYawMode(img, vp, kcfg.ArenaMinimap); ok {
				if relDeg := ShortestAngleDiff(yaw, rd.BearingDeg); math.Abs(relDeg) > 45.0 {
					_ = ck.servo.TurnByDeg(sess, relDeg*0.85)
					_ = ck.execSleep(sess, st, 40*time.Millisecond)
				}
			}
		}
		ck.execLockOn(sess, st)
		return true
	}
	return false
}

func (ck *CombatKernel) isLockedOn(img *image.RGBA, vp viewportMapper) bool {
	if ck.lockedOnFn != nil {
		return ck.lockedOnFn(img)
	}
	return ck.hud.IsLockedOn(img, vp)
}

func (ck *CombatKernel) execLockOn(sess *platform.Session, st *combatTickState) {
	st.lastLockAttempt = ck.now()
	if ck.lockOnFn != nil {
		_ = ck.lockOnFn()
		return
	}
	if ck.act != nil {
		_ = ck.act.TapLockOn(sess)
	}
}

func (ck *CombatKernel) beginMoveHold(sess *platform.Session, st *combatTickState, dur time.Duration) {
	if st.holdingForward {
		st.holdForwardUntil = ck.now().Add(dur)
		return
	}
	var err error
	if ck.beginForwardFn != nil {
		err = ck.beginForwardFn()
	} else if ck.act != nil {
		err = ck.act.BeginMoveHold(sess, MoveForward)
	}
	if err == nil {
		st.holdingForward = true
		st.holdForwardUntil = ck.now().Add(dur)
	}
}

func (ck *CombatKernel) stopMoveHold(sess *platform.Session, st *combatTickState) {
	if !st.holdingForward {
		return
	}
	st.holdingForward = false
	st.holdForwardUntil = time.Time{}
	if ck.endForwardFn != nil {
		_ = ck.endForwardFn()
		return
	}
	if ck.act != nil {
		_ = ck.act.EndMoveHold(sess, MoveForward)
	}
}

// ensureAttackAction 在简化模式下维持不间断长按左键，仅在经典模式或单测注入 attackFn 时回退原子点按。
func (ck *CombatKernel) ensureAttackAction(sess *platform.Session, mode CombatMode, holdMs int, st *combatTickState) {
	if ck.attackFn != nil {
		_ = ck.attackFn(holdMs)
		return
	}
	if mode == CombatModeSimplifiedAssist && ck.act != nil {
		if !st.holdingAttack && ck.act.BeginAttackHold(sess) == nil {
			st.holdingAttack = true
		}
		return
	}
	_ = ck.act.TapAttack(sess, min(max(holdMs, 38), 50))
}

func (ck *CombatKernel) stopAttackHold(sess *platform.Session, st *combatTickState) {
	if !st.holdingAttack {
		return
	}
	st.holdingAttack = false
	if ck.act != nil {
		_ = ck.act.EndAttackHold(sess)
	}
}

func (ck *CombatKernel) execSwapWithTrack(sess *platform.Session, slot int, st *combatTickState) error {
	if st != nil {
		ck.stopAttackHold(sess, st)
	}
	return ck.execSwap(sess, slot)
}

func (ck *CombatKernel) now() time.Time {
	if ck.nowFn != nil {
		return ck.nowFn()
	}
	return time.Now()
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

func (ck *CombatKernel) execSleep(sess *platform.Session, st *combatTickState, d time.Duration) error {
	if ck.silverCue != nil && ck.silverCue.Available() {
		evs, err := ck.silverCue.SleepWithCuePoll(sess, d, ck.sleepFn)
		if len(evs) > 0 && st != nil {
			st.pendingWakeCues = append(st.pendingWakeCues, evs...)
		}
		return err
	}
	if ck.sleepFn != nil {
		return ck.sleepFn(d)
	}
	if sess == nil {
		return nil
	}
	return sess.SleepInterruptible(d)
}
