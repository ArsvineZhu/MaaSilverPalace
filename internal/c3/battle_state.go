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
	Silver []platform.SilverCueEvent
	Radar  RadarReading
}

// observeBattleFrame 集中完成单帧 QTE、SilverCue 视听预警与小地图雷达观测。
func (ck *CombatKernel) observeBattleFrame(img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, capDur time.Duration, holdMs int, poll time.Duration, st *combatTickState) BattleFrameContext {
	now := ck.now()
	inHUD := st.hudMissStreak == 0
	cue := QTENone
	if ck.qteFn != nil {
		cue = ck.qteFn(img)
	} else if ck.qte != nil {
		cue = ck.qte.Detect(img)
	}
	// 大招红屏或战斗 HUD 暂时消失时，中央闪避模板容易误匹配，不能当成真正的闪避提示。
	if cue == QTEDodge || cue == QTEDodgePreAlert {
		if !inHUD || combatRedOverlay(img) {
			cue = QTENone
		}
	}
	var silverEvs []platform.SilverCueEvent
	if len(st.pendingWakeCues) > 0 {
		silverEvs = append(silverEvs, st.pendingWakeCues...)
		st.pendingWakeCues = nil
	}
	if ck.silverCue != nil && ck.silverCue.Available() && inHUD {
		silverEvs = append(silverEvs, ck.silverCue.ObserveFrame(img)...)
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
		Silver: silverEvs,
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
	_ = ck.execSleep(sess, st, fc.Poll)
	return "attack"
}

// combatRedOverlay 检测大招等全屏红染：战斗可视区里大面积像素变成红通道明显占优。
// 真正的 [Shift] 提示只占中央一小块，不会让整片战场变红。
func combatRedOverlay(img *image.RGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 320 || h < 180 {
		return false
	}
	x0, x1 := w*160/1280, w*1120/1280
	y0, y1 := h*90/720, h*620/720
	var red, total int
	for y := y0; y < y1; y += 8 {
		off := y * img.Stride
		for x := x0; x < x1; x += 8 {
			p := off + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			total++
			if r >= 140 && int(r) > int(g)+40 && int(r) > int(bl)+40 {
				red++
			}
		}
	}
	return total > 0 && red*100 >= total*32
}

func (ck *CombatKernel) handleP0Defensive(sess *platform.Session, fc BattleFrameContext, kcfg CombatKernelConfig, diag *platform.DiagStream, st *combatTickState) (bool, string) {
	// C++20 sp_native SilverCue (48kHz WASAPI + 320x180 cross-line causal fusion) arbitrated via SingleConsumerArbiter.
	if len(fc.Silver) > 0 {
		batch := make([]WarningEvent, 0, len(fc.Silver))
		for _, ev := range fc.Silver {
			src := WarningSourceSilverCueRed
			if ev.Color == platform.SilverCueYellow {
				src = WarningSourceSilverCueYellow
			}
			batch = append(batch, WarningEvent{
				Source:    src,
				Priority:  PriorityForWarningSource(src),
				Timestamp: fc.Now,
				Detail:    ev.Reason.String(),
			})
		}
		if win, ok := ck.arbiter.ConsumeBatch(batch); ok {
			if win.Action == "parry" {
				ck.emitDefensiveAction(sess, diag, fc, st, "silver_cue_parry", func() error {
					return ck.callOr(ck.parryFn, func() error { return ck.act.TapParry(sess) })
				})
				return true, "silver_cue_parry"
			}
			ck.emitDefensiveAction(sess, diag, fc, st, "silver_cue_dodge", func() error {
				return ck.callOr(ck.dodgeFn, func() error { return ck.act.TapDodge(sess) })
			})
			return true, "silver_cue_dodge"
		}
	}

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
		// 切回主 C 槽位后再按 [F] 处决，确保主 C 吃满爆发伤害与能量。
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && st.activeSlot != 0 && st.activeSlot != kcfg.MainDPSSlot {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
			_ = ck.execSleep(sess, st, 60*time.Millisecond)
		}
		_ = ck.callOr(ck.executeFn, func() error { return ck.act.TapExecute(sess) })
		qteSpan.End("execute")
		return true, "qte_execute"
	case QTEParryPreAlert, QTEDodgePreAlert:
		// QTE 预警帧严禁反手普攻或长休眠；<=10ms 内立即重采样确认。
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
		_ = ck.execSleep(sess, st, min(fc.Poll, 10*time.Millisecond))
		return true, "qte_pre_alert"
	case QTENone:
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
	_ = exec()
	st.pendingCounter = true
	span.End(kind)
}

func (ck *CombatKernel) handleP1ForwardAndSurvival(sess *platform.Session, fc BattleFrameContext, kcfg CombatKernelConfig, st *combatTickState) bool {
	if st.holdingForward {
		if fc.Now.After(st.holdForwardUntil) || fc.Radar.InMelee || !fc.Radar.HasEnemy {
			ck.stopMoveHold(sess, st)
		} else if (sess != nil || ck.lockOnFn != nil) && !ck.isLockedOn(fc.Img, fc.VP) && fc.Now.Sub(st.lastLockAttempt) >= 900*time.Millisecond {
			ck.execLockOn(sess, st)
		}
	}
	return ck.checkSurvivalAndEmergencyDodge(sess, fc.Img, fc.VP, kcfg, st)
}
