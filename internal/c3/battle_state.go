package c3

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// BattleFrameContext 汇聚单帧全部实时战斗感知结果，将“感知层”与“事件驱动状态树执行层”解耦。
type BattleFrameContext struct {
	Now    time.Time
	Img    *image.RGBA
	VP     viewportMapper
	CapDur time.Duration
	HoldMs int
	Poll   time.Duration
	InHUD  bool
	QTE    QTEKind
	Alert  BattleAlert
	Radar  RadarReading
}

// observeBattleFrame 集中完成单帧 QTE、音画十字预警与小地图雷达观测。
func (ck *CombatKernel) observeBattleFrame(img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, capDur time.Duration, holdMs int, poll time.Duration, st *combatTickState) BattleFrameContext {
	now := ck.now()
	inHUD := st.hudMissStreak == 0
	cue := QTENone
	if ck.qteFn != nil {
		cue = ck.qteFn(img)
	} else if ck.qte != nil {
		cue = ck.qte.Detect(img)
	}
	var alert BattleAlert
	if ck.alerts != nil {
		alert = ck.alerts.Observe(img, inHUD, now)
	}
	rd := ck.radar.ReadMode(img, vp, kcfg.ArenaMinimap)
	if rd.HasEnemy || ck.isLockedOn(img, vp) {
		st.lastEnemySeenAt = now
	}
	return BattleFrameContext{
		Now:    now,
		Img:    img,
		VP:     vp,
		CapDur: capDur,
		HoldMs: holdMs,
		Poll:   poll,
		InHUD:  inHUD,
		QTE:    cue,
		Alert:  alert,
		Radar:  rd,
	}
}

// dispatchBattleState 按优先级执行事件驱动战斗状态树：
// P0: QTE / 音画十字预警 / 雷达弧防反 -> P1: 生存保命与骤降闪避 -> P2: 贴近与锁敌 -> P3: 模式与角色连招策略。
func (ck *CombatKernel) dispatchBattleState(sess *platform.Session, fc BattleFrameContext, kcfg CombatKernelConfig, mode CombatMode, diag *platform.DiagStream, st *combatTickState) string {
	if handled, label := ck.handleP0Defensive(sess, fc, kcfg, diag, st); handled {
		return label
	}
	if ck.handleP1ForwardAndSurvival(sess, fc, kcfg, st) {
		return "survival_or_move"
	}
	if ck.stepGapCloseAndLockOn(sess, fc.Img, fc.VP, kcfg, fc.Radar, st) {
		return "gap_close_or_lock"
	}
	if ck.stepModeAction(sess, fc.Img, fc.VP, kcfg, mode, st) {
		return "mode_action"
	}
	ck.ensureAttackAction(sess, mode, fc.HoldMs, st)
	_ = ck.execSleep(sess, fc.Poll)
	return "attack"
}

func (ck *CombatKernel) handleP0Defensive(sess *platform.Session, fc BattleFrameContext, kcfg CombatKernelConfig, diag *platform.DiagStream, st *combatTickState) (bool, string) {
	switch fc.QTE {
	case QTEParry:
		ck.emitDefensiveAction(sess, diag, fc, st, "qte_parry", func() error {
			return ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
		})
		return true, "qte_parry"
	case QTEDodge:
		ck.emitDefensiveAction(sess, diag, fc, st, "qte_dodge", func() error {
			return ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		})
		return true, "qte_dodge"
	case QTEExecute:
		qteSpan := platform.StartPerfSpan(diag, "combat.qte_latency")
		qteSpan.AddCapture(fc.CapDur)
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
		st.pendingCounter = false
		if ck.alerts != nil {
			ck.alerts.NotifyDefensiveActionHandled(fc.Now)
		}
		// 切回主 C 槽位后再按 [F] 处决，确保主 C 吃满爆发伤害与能量。
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && st.activeSlot != 0 && st.activeSlot != kcfg.MainDPSSlot {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
			_ = ck.execSleep(sess, 60*time.Millisecond)
		}
		_ = ck.callOr(ck.executeFn, func() error { return ck.act.TapExecute(sess) })
		qteSpan.End("execute")
		return true, "qte_execute"
	case QTEParryPreAlert, QTEDodgePreAlert:
		// QTE 预警帧严禁反手普攻或长休眠；<=10ms 内立即重采样确认。
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
		_ = ck.execSleep(sess, min(fc.Poll, 10*time.Millisecond))
		return true, "qte_pre_alert"
	case QTENone:
	}

	// 音画融合预警通道：全屏十字红光立即闪避；十字金光 260ms 触发主动化解，前期 <=10ms 高频抢抓 [RMB]。
	switch fc.Alert.Action {
	case AlertDodgeNow:
		ck.emitAlertDiag(diag, fc.Alert, "dodge_now")
		ck.emitDefensiveAction(sess, diag, fc, st, "alert_dodge", func() error {
			return ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		})
		return true, "alert_dodge"
	case AlertParryNow:
		ck.emitAlertDiag(diag, fc.Alert, "parry_now")
		ck.emitDefensiveAction(sess, diag, fc, st, "alert_parry", func() error {
			return ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
		})
		return true, "alert_parry"
	case AlertArmedWait:
		ck.emitAlertDiag(diag, fc.Alert, "armed_wait")
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
		_ = ck.execSleep(sess, min(fc.Poll, 10*time.Millisecond))
		return true, "alert_armed_wait"
	case AlertNone:
	}

	if st.pendingCounter {
		st.pendingCounter = false
		_ = ck.execAttack(sess, fc.HoldMs)
		return true, "counter_attack"
	}

	// 小地图外圈橙/红预警弧兜底（1200ms 冷却）。
	if fc.Radar.Cue == RadarCueParryAlert && fc.Now.Sub(st.lastRadarDef) > 1200*time.Millisecond {
		st.lastRadarDef = fc.Now
		ck.emitDefensiveAction(sess, diag, fc, st, "radar_parry", func() error {
			return ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
		})
		return true, "radar_parry"
	}
	if fc.Radar.Cue == RadarCueAttackAlert && fc.Now.Sub(st.lastRadarDef) > 1200*time.Millisecond {
		st.lastRadarDef = fc.Now
		ck.emitDefensiveAction(sess, diag, fc, st, "radar_dodge", func() error {
			return ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
		})
		return true, "radar_dodge"
	}
	return false, ""
}

func (ck *CombatKernel) emitDefensiveAction(sess *platform.Session, diag *platform.DiagStream, fc BattleFrameContext, st *combatTickState, kind string, exec func() error) {
	span := platform.StartPerfSpan(diag, "combat.qte_latency")
	span.AddCapture(fc.CapDur)
	ck.stopAttackHold(sess, st)
	ck.stopMoveHold(sess, st)
	if ck.alerts != nil {
		ck.alerts.NotifyDefensiveActionHandled(fc.Now)
	}
	_ = exec()
	st.pendingCounter = true
	span.End(kind)
}

func (ck *CombatKernel) emitAlertDiag(diag *platform.DiagStream, a BattleAlert, decision string) {
	if diag == nil {
		return
	}
	diag.Emit("combat", "battle_alert", map[string]any{
		"decision":   decision,
		"source":     a.Source,
		"flash_kind": a.Flash.Kind,
		"h_cov":      a.Flash.HCov,
		"v_cov":      a.Flash.VCov,
		"gold_ratio": a.Flash.GoldRatio,
		"red_ratio":  a.Flash.RedRatio,
		"audio_hit":  a.Audio.Triggered,
		"audio_jump": a.Audio.JumpRatio,
		"audio_pur":  a.Audio.Purity,
	})
}

func (ck *CombatKernel) handleP1ForwardAndSurvival(sess *platform.Session, fc BattleFrameContext, kcfg CombatKernelConfig, st *combatTickState) bool {
	if st.holdingForward {
		if fc.Now.After(st.holdForwardUntil) || fc.Radar.InMelee || !fc.Radar.HasEnemy {
			ck.stopMoveHold(sess, st)
		} else {
			if (sess != nil || ck.lockOnFn != nil) && !ck.isLockedOn(fc.Img, fc.VP) && fc.Now.Sub(st.lastLockAttempt) >= 900*time.Millisecond {
				ck.execLockOn(sess, st)
			}
			_ = ck.execSleep(sess, min(max(fc.Poll, 10*time.Millisecond), 20*time.Millisecond))
			return true
		}
	}
	return ck.checkSurvivalAndEmergencyDodge(sess, fc.Img, fc.VP, kcfg, st)
}
