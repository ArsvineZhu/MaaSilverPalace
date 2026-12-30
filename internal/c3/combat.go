package c3

import (
	"image"
	"path/filepath"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// CombatOutcome 表示单场战斗循环的终态结果。
type CombatOutcome string

const (
	CombatVictory CombatOutcome = "victory"
	CombatPaused  CombatOutcome = "paused"
	CombatDefeat  CombatOutcome = "defeat"
	CombatTimeout CombatOutcome = "timeout"
	CombatStopped CombatOutcome = "stopped"
)

// CombatMode 表示战斗内核协同策略模式。
type CombatMode string

const (
	CombatModeSimplifiedAssist CombatMode = "simplified_assist"
	CombatModeClassicRotation  CombatMode = "classic_rotation"
)

// UltMechanic 描述角色大招机制类别（瞬发、二段强化态、引导等）。
type UltMechanic string

const (
	UltMechanicInstant        UltMechanic = "instant"
	UltMechanicTwoStageStance UltMechanic = "two_stage_stance"
	UltMechanicChannel        UltMechanic = "channel"
	UltMechanicBuff           UltMechanic = "buff"
	UltMechanicHeal           UltMechanic = "heal"
)

// SquadSlotRole 描述单个编队槽位的角色定位与技能节奏参数。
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

// CombatKernelConfig 汇总战斗主循环的超时、模式、编队与终态回调参数。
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
	SilverCue          *SilverCueSensor
	Scheme             *ComboScheme
	Diag               *platform.DiagStream
	CheckTerminal      func(img *image.RGBA, tick int) (CombatOutcome, bool)
	DetectPause        func(img *image.RGBA) (resume func() error, paused bool)
	FastTerminalCheck  bool
	AllowSingleCharHUD bool
}

// CombatKernelHooks 为离线单元测试提供可注入的战斗感知与执行回调。
type CombatKernelHooks struct {
	Capture                   func() (*image.RGBA, error)
	QTE                       func(*image.RGBA) QTEKind
	Parry                     func() error
	Dodge                     func() error
	Execute                   func() error
	Attack                    func(int) error
	Skill                     func() error
	Ult                       func() error
	Swap                      func(int) error
	GapClose                  func(float64) error
	LockOn                    func() error
	LockedOn                  func(*image.RGBA) bool
	BeginForward              func() error
	EndForward                func() error
	Sleep                     func(time.Duration) error
	Now                       func() time.Time
	ActiveChar                func(*image.RGBA) string
	ActiveSlot                func(*image.RGBA) int
	SkipCaptureTerminalBypass bool
}

// CombatKernel 运行非阻塞高频事件驱动战斗状态树，协同简化模式（或经典轮切），
// 融合 QTESensor、SilverCueSensor、RadarSensor 与 CombatHUDSensor。
type CombatKernel struct {
	act                       *Actuators
	qte                       *QTESensor
	radar                     *RadarSensor
	servo                     *CameraServo
	hud                       *CombatHUDSensor
	silverCue                 *SilverCueSensor
	arbiter                   *SingleConsumerArbiter
	exitGuard                 *ExitGuard
	scheme                    *ComboScheme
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

// NewCombatKernel 创建战斗内核实例并初始化 HUD 传感器、预警仲裁器与退场节流守卫。
func NewCombatKernel(act *Actuators, qte *QTESensor, radar *RadarSensor, servo *CameraServo, cfg config.C3CombatConfig) *CombatKernel {
	lay := DefaultLayout()
	if act != nil {
		lay = act.Layout()
	}
	return &CombatKernel{
		act:       act,
		qte:       qte,
		radar:     radar,
		servo:     servo,
		hud:       NewCombatHUDSensor(lay),
		arbiter:   NewSingleConsumerArbiter(DefaultWarningMergeWindow),
		exitGuard: NewExitGuard(DefaultExitGuardConfig()),
		cfg:       cfg,
	}
}

// SetHooks 注入离线测试钩子以验证状态机分支与防反时序。
func (ck *CombatKernel) SetHooks(h CombatKernelHooks) {
	ck.captureFn = h.Capture
	ck.qteFn = h.QTE
	ck.parryFn = h.Parry
	ck.dodgeFn = h.Dodge
	ck.executeFn = h.Execute
	ck.attackFn = h.Attack
	ck.skillFn = h.Skill
	ck.ultFn = h.Ult
	ck.swapFn = h.Swap
	ck.gapCloseFn = h.GapClose
	ck.lockOnFn = h.LockOn
	ck.lockedOnFn = h.LockedOn
	ck.beginForwardFn = h.BeginForward
	ck.endForwardFn = h.EndForward
	ck.sleepFn = h.Sleep
	ck.nowFn = h.Now
	ck.activeCharFn = h.ActiveChar
	ck.activeSlotFn = h.ActiveSlot
	ck.skipCaptureTerminalBypass = h.SkipCaptureTerminalBypass
}

type combatTickState struct {
	lastGapClose        time.Time
	lastRadarDef        time.Time
	lastSurvivalSwap    time.Time
	lowHPProtectedUntil time.Time
	lastDamageDodgeAt   time.Time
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
	pendingWakeCues     []platform.SilverCueEvent
	hudMissStreak       int
	schemeStepIdx       int
	lastEnemySeenAt     time.Time
	lastSlowTermCheck   time.Time
	lastHP              float64
	hasLastHP           bool
	roleIdx             int
	lastPauseCheck      time.Time
	paused              bool
}

// Run 执行单场战斗主循环直至命中终态（胜利/失败/暂停/停止）或超时。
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

	var ownCue *SilverCueSensor
	switch {
	case kcfg.SilverCue != nil:
		ck.silverCue = kcfg.SilverCue
	case sess != nil:
		ownCue = NewSilverCueSensor(sess.Paths(), diag)
		ck.silverCue = ownCue
	default:
		ck.silverCue = nil
	}
	if ownCue != nil {
		defer ownCue.Close()
	}
	if ck.silverCue != nil {
		ck.silverCue.Reset()
	}
	if kcfg.Scheme != nil {
		ck.scheme = kcfg.Scheme
	} else if sess != nil {
		if loaded, sErr := LoadComboScheme(filepath.Join(sess.Paths().DataPath(), "combat", "schemes", "ashley_cordelia_cynthia_tinsley.json")); sErr == nil {
			ck.scheme = loaded
		}
	}
	if ck.arbiter == nil {
		ck.arbiter = NewSingleConsumerArbiter(DefaultWarningMergeWindow)
	}
	if ck.exitGuard == nil {
		ck.exitGuard = NewExitGuard(DefaultExitGuardConfig())
	}
	ck.exitGuard.ArmActiveAt(ck.now())

	outcome := CombatTimeout
	body := func() error {
		if ck.act != nil {
			ck.act.SetCombatMode(mode)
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
			ck.observeHUD(img, vp, kcfg, &st)
			if ck.resumeIfPaused(sess, img, tick, kcfg, poll, diag, &st) {
				tickSpan.End("pause_resumed")
				continue
			}
			if out, done := ck.checkTerminalDue(sess, img, tick, kcfg, diag, &st); done {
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
	if sess != nil && ck.act != nil {
		return outcome, ck.act.WithKBMLease(sess, body)
	}
	return outcome, body()
}

func (ck *CombatKernel) inCombatHUD(img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig) bool {
	if ck.hud.InCombatHUD(img, vp) {
		return true
	}
	if kcfg.AllowSingleCharHUD {
		_, hasHP := ck.hud.ReadHPPercent(img, vp)
		return hasHP
	}
	return false
}

// observeHUD 记录战斗界面缺失连续帧数，切人与过场演出可能短暂遮挡 HUD。
func (ck *CombatKernel) observeHUD(img *image.RGBA, vp viewportMapper, kcfg CombatKernelConfig, st *combatTickState) {
	if ck.inCombatHUD(img, vp, kcfg) {
		st.hudMissStreak = 0
		return
	}
	st.hudMissStreak++
}

// checkTerminalDue 通过 ExitGuard 节流退场/过场/暂停检测，避免在活跃战斗帧每 tick 触发慢速 OCR。
func (ck *CombatKernel) checkTerminalDue(sess *platform.Session, img *image.RGBA, tick int, kcfg CombatKernelConfig, diag *platform.DiagStream, st *combatTickState) (CombatOutcome, bool) {
	if kcfg.CheckTerminal == nil {
		return "", false
	}
	allowBypass := kcfg.FastTerminalCheck || (ck.captureFn != nil && !ck.skipCaptureTerminalBypass)
	if allowBypass {
		if kcfg.FastTerminalCheck {
			if out, done := kcfg.CheckTerminal(img, tick); done {
				return ck.finishTerminalHit(img, kcfg, diag, out)
			}
			return "", false
		}
		ocrSpan := platform.StartPerfSpan(diag, "combat.ocr_terminal")
		ocrSpan.AddOCR(1)
		if out, done := kcfg.CheckTerminal(img, tick); done {
			ocrSpan.End(string(out))
			return ck.finishTerminalHit(img, kcfg, diag, out)
		}
		ocrSpan.End("continue")
		return "", false
	}
	if ck.exitGuard == nil {
		ck.exitGuard = NewExitGuard(DefaultExitGuardConfig())
	}
	var terminalOut CombatOutcome
	var terminalHit bool
	now := ck.now()
	if st.hudMissStreak == 0 && !st.lastEnemySeenAt.IsZero() && now.Sub(st.lastEnemySeenAt) >= 2500*time.Millisecond &&
		(st.lastSlowTermCheck.IsZero() || now.Sub(st.lastSlowTermCheck) >= 2500*time.Millisecond) {
		st.lastSlowTermCheck = now
		ck.exitGuard.Reset()
	}
	dec := ck.exitGuard.Evaluate(
		now,
		st.hudMissStreak == 0,
		false,
		img,
		func(f *image.RGBA, _ bool) (PauseExitKind, string) {
			ocrSpan := platform.StartPerfSpan(diag, "combat.ocr_terminal")
			ocrSpan.AddOCR(1)
			if out, done := kcfg.CheckTerminal(f, tick); done {
				terminalOut = out
				terminalHit = true
				ocrSpan.End(string(out))
				switch out {
				case CombatVictory:
					return ExitVictory, "Combat_VictoryBanner"
				case CombatDefeat:
					return ExitDefeat, "Combat_DefeatBanner"
				case CombatPaused:
					return ExitPauseResume, "Combat_PauseMenu"
				default:
					return ExitTimeout, string(out)
				}
			}
			ocrSpan.End("continue")
			return ExitNone, ""
		},
	)
	if terminalHit {
		return ck.finishTerminalHit(img, kcfg, diag, terminalOut)
	}
	if dec.PauseLockTimer {
		ck.stopAttackHold(sess, st)
		ck.stopMoveHold(sess, st)
	}
	return "", false
}

// resumeIfPaused 在 HUD 连续消失时识别暂停菜单并点击「继续」，避免把暂停当成战斗结束。
func (ck *CombatKernel) resumeIfPaused(sess *platform.Session, img *image.RGBA, tick int, kcfg CombatKernelConfig, poll time.Duration, diag *platform.DiagStream, st *combatTickState) bool {
	if st.hudMissStreak == 0 {
		st.paused = false
		return false
	}
	if st.hudMissStreak < 3 || kcfg.DetectPause == nil {
		return st.paused
	}
	now := ck.now()
	if !st.lastPauseCheck.IsZero() && now.Sub(st.lastPauseCheck) < time.Second {
		return st.paused
	}
	st.lastPauseCheck = now
	resume, paused := kcfg.DetectPause(img)
	st.paused = paused
	if !paused {
		return false
	}
	ck.stopAttackHold(sess, st)
	ck.stopMoveHold(sess, st)
	st.hasLastHP = false
	resumeErr := error(nil)
	if resume != nil {
		resumeErr = resume()
	}
	errText := ""
	if resumeErr != nil {
		errText = resumeErr.Error()
	}
	if diag != nil {
		diag.Emit("combat", "pause_resumed", map[string]any{"tick": tick, "err": errText})
	}
	_ = ck.execSleep(sess, st, poll)
	return true
}

func (ck *CombatKernel) finishTerminalHit(img *image.RGBA, kcfg CombatKernelConfig, diag *platform.DiagStream, out CombatOutcome) (CombatOutcome, bool) {
	if out == CombatPaused && ck.resumePausedCombat(img, kcfg, diag) {
		return "", false
	}
	return out, true
}

func (ck *CombatKernel) resumePausedCombat(img *image.RGBA, kcfg CombatKernelConfig, diag *platform.DiagStream) bool {
	if kcfg.DetectPause == nil {
		return false
	}
	resume, paused := kcfg.DetectPause(img)
	if !paused || resume == nil {
		return false
	}
	err := resume()
	if diag != nil {
		errText := ""
		if err != nil {
			errText = err.Error()
		}
		diag.Emit("combat", "pause_resumed", map[string]any{"err": errText})
	}
	return true
}
