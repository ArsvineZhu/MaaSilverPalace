package c3

import (
	"image"
	"math"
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
	AudioTap           AudioTapReader
	FlashClassifier    FlashClassifier
	Diag               *platform.DiagStream
	CheckTerminal      func(img *image.RGBA, tick int) (CombatOutcome, bool)
}

// CombatKernel 运行非阻塞高频事件驱动战斗状态树，协同简化模式（或经典轮切），
// 融合 QTESensor、BattleAlertSensor（正交十字闪光 + 进程音频预警）、RadarSensor 与 CombatHUDSensor。
type CombatKernel struct {
	act                       *Actuators
	qte                       *QTESensor
	radar                     *RadarSensor
	servo                     *CameraServo
	hud                       *CombatHUDSensor
	alerts                    *BattleAlertSensor
	cfg                       config.C3CombatConfig
	captureFn                 func() (*image.RGBA, error)
	qteFn                     func(*image.RGBA) QTEKind
	parryFn                   func() error
	dodgeFn                   func() error
	executeFn                 func() error
	attackFn                  func(int) error
	skillFn                   func() error
	ultFn                     func() error
	swapFn                    func(int) error
	gapCloseFn                func(float64) error
	lockOnFn                  func() error
	lockedOnFn                func(*image.RGBA) bool
	beginForwardFn            func() error
	endForwardFn              func() error
	sleepFn                   func(time.Duration) error
	nowFn                     func() time.Time
	activeCharFn              func(*image.RGBA) string
	activeSlotFn              func(*image.RGBA) int
	skipCaptureTerminalBypass bool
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
	lowHPProtectedUntil time.Time
	lastDamageDodgeAt   time.Time
	lastReviveEscAt     time.Time
	lastSwapTryAt       time.Time
	lastSwapTarget      int
	inSurvivalSwap      bool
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
	downedSlots         [5]bool
	activeCharID        string
	lastLockAttempt     time.Time
	holdingForward      bool
	holdForwardUntil    time.Time
	holdingAttack       bool
	pendingCounter      bool
	hudMissStreak       int
	lastEnemySeenAt     time.Time
	lastSlowTermCheck   time.Time
	lastHP              float64
	hasLastHP           bool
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
	diag := kcfg.Diag
	if diag == nil && sess != nil {
		diag = sess.Diag()
	}

	outcome := CombatTimeout
	body := func() error {
		if ck.act != nil {
			ck.act.SetCombatMode(mode)
		}
		ck.alerts = NewBattleAlertSensor(kcfg.AudioTap)
		if kcfg.FlashClassifier != nil {
			ck.alerts.SetFlashClassifier(kcfg.FlashClassifier)
		}
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && ck.swapFn == nil {
			_ = ck.execSwap(sess, kcfg.MainDPSSlot)
		}
		var st combatTickState
		defer ck.stopAttackHold(sess, &st)
		defer ck.stopMoveHold(sess, &st)
		st.activeCharID = kcfg.MainDPSCharID
		st.lastMainReturn = ck.now()
		st.lastEnemySeenAt = ck.now()
		for tick := 0; time.Now().Before(deadline); tick++ {
			if sess != nil && sess.Stopping() {
				outcome = CombatStopped
				return nil
			}
			tickSpan := platform.StartPerfSpan(diag, "combat.tick")
			capStart := time.Now()
			img, err := ck.execCapture(sess)
			capDur := time.Since(capStart)
			tickSpan.AddCapture(capDur)
			if err != nil {
				tickSpan.End("capture_error")
				outcome = CombatStopped
				return err
			}
			var vp viewportMapper
			if sess != nil {
				vp = sess.Viewport()
			}
			ck.refreshActiveChar(img, vp, tick, kcfg, &st)
			ck.observeHUDAndReviveEsc(sess, img, vp, &st)
			if out, done := ck.checkTerminalDue(img, tick, kcfg, diag, &st); done {
				tickSpan.End(string(out))
				outcome = out
				return nil
			}
			fc := ck.observeBattleFrame(img, vp, kcfg, capDur, holdMs, poll, &st)
			label := ck.dispatchBattleState(sess, fc, kcfg, mode, diag, &st)
			tickSpan.End(label)
		}
		return nil
	}
	if ck.act != nil {
		ck.act.SetForceKBM(true)
		defer ck.act.SetForceKBM(false)
	}
	if sess != nil && ck.act != nil {
		return outcome, ck.act.WithKBMLease(sess, body)
	}
	return outcome, body()
}

// observeHUDAndReviveEsc 监测战斗 HUD 存活态；切人后若连续 2 帧 HUD 消失则视为触发复苏弹窗并立即按 ESC 脱困。
func (ck *CombatKernel) observeHUDAndReviveEsc(sess *platform.Session, img *image.RGBA, vp viewportMapper, st *combatTickState) {
	if ck.hud.InCombatHUD(img, vp) {
		st.hudMissStreak = 0
		return
	}
	st.hudMissStreak++
	now := ck.now()
	if st.hudMissStreak == 2 && !st.lastSwapTryAt.IsZero() &&
		now.Sub(st.lastSwapTryAt) < 2*time.Second &&
		(st.lastReviveEscAt.IsZero() || now.Sub(st.lastReviveEscAt) > 1500*time.Millisecond) {
		if st.lastSwapTarget >= 1 && st.lastSwapTarget <= 4 {
			st.downedSlots[st.lastSwapTarget] = true
		}
		st.lastReviveEscAt = now
		if sess != nil {
			_ = ck.act.WithKBMLease(sess, func() error {
				return sess.ClickKey(platform.VKEscape)
			})
		}
	}
}

// checkTerminalDue 在 HUD 消失、无敌人超过 1.5s 或单测直通时触发终态 OCR 检查。
func (ck *CombatKernel) checkTerminalDue(img *image.RGBA, tick int, kcfg CombatKernelConfig, diag *platform.DiagStream, st *combatTickState) (CombatOutcome, bool) {
	if kcfg.CheckTerminal == nil {
		return "", false
	}
	now := ck.now()
	slowTermDue := !st.lastEnemySeenAt.IsZero() &&
		now.Sub(st.lastEnemySeenAt) >= 2500*time.Millisecond &&
		(st.lastSlowTermCheck.IsZero() || now.Sub(st.lastSlowTermCheck) >= 2500*time.Millisecond)
	allowBypass := ck.captureFn != nil && !ck.skipCaptureTerminalBypass
	if !allowBypass && st.hudMissStreak < 3 && !slowTermDue {
		return "", false
	}
	if slowTermDue {
		st.lastSlowTermCheck = now
	}
	ocrSpan := platform.StartPerfSpan(diag, "combat.ocr_terminal")
	ocrSpan.AddOCR(1)
	if out, done := kcfg.CheckTerminal(img, tick); done {
		ocrSpan.End(string(out))
		return out, true
	}
	ocrSpan.End("continue")
	return "", false
}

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
			// 闭环锁敌校验：准星缺失且冷却结束（或大角度转向后）补按中键锁定。
			if !ck.isLockedOn(img, vp) && (bigTurn || now.Sub(st.lastLockAttempt) >= 900*time.Millisecond) {
				ck.execLockOn(sess, st)
			}
			st.lastGapClose = now
			return true
		}
	}
	// 闭环重锁：雷达有敌人每 900ms 补锁，雷达瞬时遮挡但仍处于战斗 HUD 时每 1400ms 兜底重锁。
	needRetry := (rd.HasEnemy && now.Sub(st.lastLockAttempt) >= 900*time.Millisecond) ||
		(!rd.HasEnemy && ck.hud.InCombatHUD(img, vp) && now.Sub(st.lastLockAttempt) >= 1400*time.Millisecond)
	if (sess != nil || ck.lockOnFn != nil) && needRetry && !ck.isLockedOn(img, vp) {
		if rd.HasEnemy && sess != nil && ck.servo != nil && ck.servo.compass != nil {
			if yaw, _, ok := ck.servo.compass.ReadYawMode(img, vp, kcfg.ArenaMinimap); ok {
				if relDeg := ShortestAngleDiff(yaw, rd.BearingDeg); math.Abs(relDeg) > 45.0 {
					_ = ck.servo.TurnByDeg(sess, relDeg*0.85)
					_ = ck.execSleep(sess, 40*time.Millisecond)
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
	if st.inSurvivalSwap && st.activeSlot != 0 && st.activeSlot != kcfg.MainDPSSlot && kcfg.IncludeSkill && ck.hud.SkillReady(img, vp) {
		ck.stopAttackHold(sess, st)
		_ = ck.callOr(ck.skillFn, func() error { return ck.act.TapSkill(sess) })
		return true
	}
	// 简化模式自带游戏内「自动释放大招 = 开」，此处绝不额外手动按 Q，避免在游戏自动进态后立即误按二段大招（如厄什栗提前结算强化态）。
	if kcfg.AllowBuffSwap && len(kcfg.SquadRoles) > 1 {
		interval := time.Duration(nonZeroOr(kcfg.BuffSwapIntervalS, 30.0) * float64(time.Second))
		if st.lastBuffSwap.IsZero() {
			st.lastBuffSwap = ck.now()
		} else if ck.now().Sub(st.lastBuffSwap) >= interval {
			ck.stopAttackHold(sess, st)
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

// maybeReturnToMainDPS 在触发切人保命或被动切人后稳态切回主 C（保命保护期内与主 C 已阵亡时禁止切回送死）。
func (ck *CombatKernel) maybeReturnToMainDPS(sess *platform.Session, img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, st *combatTickState) bool {
	if kcfg.MainDPSSlot < 1 || kcfg.MainDPSSlot > 4 || kcfg.AllowBuffSwap || st.mainSlotUnavailable || st.downedSlots[kcfg.MainDPSSlot] {
		return false
	}
	now := ck.now()
	returnAfter := time.Duration(nonZeroOr(kcfg.ReturnToMainAfterS, 3.5) * float64(time.Second))
	if !st.lastSurvivalSwap.IsZero() && now.Sub(st.lastSurvivalSwap) < 12*time.Second {
		return false
	}
	if !st.lowHPProtectedUntil.IsZero() && now.Before(st.lowHPProtectedUntil) {
		return false
	}
	// 主判定：左下角轮盘当前出战槽位（1..4）。
	if st.activeSlot >= 1 && st.activeSlot <= 4 {
		if st.activeSlot == kcfg.MainDPSSlot {
			st.offMainSince = time.Time{}
			st.mainReturnFails = 0
			st.inSurvivalSwap = false
			return false
		}
		if st.offMainSince.IsZero() {
			st.offMainSince = now
			return false
		}
		if now.Sub(st.offMainSince) >= returnAfter && now.Sub(st.lastMainReturn) >= 2500*time.Millisecond {
			st.lastMainReturn = now
			st.mainReturnFails++
			if st.mainReturnFails >= 2 {
				st.downedSlots[kcfg.MainDPSSlot] = true
				st.mainSlotUnavailable = true
				return false
			}
			_ = ck.execSwapWithTrack(sess, kcfg.MainDPSSlot, st)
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
			_ = ck.execSwapWithTrack(sess, kcfg.MainDPSSlot, st)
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
		_ = ck.execSwapWithTrack(sess, kcfg.MainDPSSlot, st)
		return true
	}
	return false
}

// ensureAttackAction 在简化模式下维持不间断长按左键（由游戏内置预设手法自动连招），
// 仅在经典模式或单测注入 attackFn 时回退为原子点按。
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
		st.lastSwapTryAt = ck.now()
		st.lastSwapTarget = slot
	}
	return ck.execSwap(sess, slot)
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
