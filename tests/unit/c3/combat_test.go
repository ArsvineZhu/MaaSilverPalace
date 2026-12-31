package c3_test

import (
	"image"
	"image/color"
	"image/draw"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// paintTestSquadWheel 在 1280x720 合成帧左下角绘制深色圆心与 4 个亮色角色槽位，
// 用于满足 HasRadialWheel 与 InCombatHUD 严格判据。
func paintTestSquadWheel(img *image.RGBA) {
	for dy := -14; dy <= 14; dy++ {
		for dx := -14; dx <= 14; dx++ {
			if dx*dx+dy*dy <= 14*14 {
				img.SetRGBA(138+dx, 595+dy, color.RGBA{R: 20, G: 22, B: 26, A: 255})
			}
		}
	}
	for _, sl := range c3.DefaultLayout().CombatHUD.RadialSlots {
		for dy := -12; dy <= 12; dy++ {
			for dx := -12; dx <= 12; dx++ {
				if dx*dx+dy*dy <= 12*12 {
					img.SetRGBA(sl[0]+dx, sl[1]+dy, color.RGBA{R: 205, G: 190, B: 175, A: 255})
				}
			}
		}
	}
}

func TestCombatHUDSensor_HPBarAndUltGlow(t *testing.T) {
	lay := c3.DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	hud := c3.NewCombatHUDSensor(lay)

	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 25, G: 25, B: 30, A: 255})
		}
	}
	paintTestSquadWheel(frame)
	// 绘制底部中央血条 [524, 668, 232, 6]：左半亮白（50% 血量），右半暗红底槽。
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			if x < 524+116 {
				frame.SetRGBA(x, y, color.RGBA{R: 232, G: 232, B: 235, A: 255})
			} else {
				frame.SetRGBA(x, y, color.RGBA{R: 60, G: 28, B: 24, A: 255})
			}
		}
	}
	hp, valid := hud.ReadHPPercent(frame, vp)
	if !valid || math.Abs(hp-0.50) > 0.08 {
		t.Fatalf("ReadHPPercent = (%.3f, %v)，期望 (~0.50, true)", hp, valid)
	}
	if !hud.InCombatHUD(frame, vp) {
		t.Fatal("渲染了有效血条与轮盘时 InCombatHUD 应为 true")
	}
	if hud.UltReady(frame, vp) {
		t.Fatal("绘制充能光环前 UltReady 应为 false")
	}

	// 在 [1100, 610, 56, 56] 内绘制橙金色大招就绪光环。
	for y := 618; y < 632; y++ {
		for x := 1110; x < 1140; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: 240, G: 135, B: 25, A: 255})
		}
	}
	if !hud.UltReady(frame, vp) {
		t.Fatal("存在橙金光环时 UltReady 应为 true")
	}
	// 在 4 号槽中心 (198, 592) 外围 [22..31] 半径环绘制亮色出战光圈。
	for dy := -31; dy <= 31; dy++ {
		for dx := -31; dx <= 31; dx++ {
			if d2 := dx*dx + dy*dy; d2 >= 22*22 && d2 <= 31*31 {
				frame.SetRGBA(198+dx, 592+dy, color.RGBA{R: 235, G: 230, B: 215, A: 255})
			}
		}
	}
	if got := hud.ActiveSlot(frame, vp); got != 4 {
		t.Fatalf("ActiveSlot = %d，期望 4", got)
	}
}

func TestCombatKernel_SimplifiedAssistNonBlockingPriority(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	radar := c3.NewRadarSensor(lay)
	qte := c3.NewQTESensor(nil, lay)
	kernel := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)

	// 构造 4 帧优先级序列：化解 -> 处决 -> 低血量切人 -> 简化辅助普攻（绝不乱按 E/Q）。
	normalFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	lowHPFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			normalFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
			if x < 524+35 {
				lowHPFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
			} else {
				lowHPFrame.SetRGBA(x, y, color.RGBA{R: 55, G: 22, B: 20, A: 255})
			}
		}
	}

	var log []string
	tickIdx := 0
	kernel.SetHooks(c3.CombatKernelHooks{
		Capture: func() (*image.RGBA, error) {
			defer func() { tickIdx++ }()
			if tickIdx == 2 {
				return lowHPFrame, nil
			}
			return normalFrame, nil
		},
		QTE: func(_ *image.RGBA) c3.QTEKind {
			switch tickIdx {
			case 1:
				return c3.QTEParry
			case 2:
				return c3.QTEExecute
			default:
				return c3.QTENone
			}
		},
		Parry:   func() error { log = append(log, "parry"); return nil },
		Dodge:   func() error { log = append(log, "dodge"); return nil },
		Execute: func() error { log = append(log, "execute"); return nil },
		Attack:  func(_ int) error { log = append(log, "lmb"); return nil },
		Skill:   func() error { log = append(log, "skill"); return nil },
		Ult:     func() error { log = append(log, "ult"); return nil },
		Swap:    func(_ int) error { log = append(log, "swap"); return nil },
		Sleep:   func(_ time.Duration) error { return nil },
	})

	outcome, err := kernel.Run(nil, c3.CombatKernelConfig{
		Timeout:         2 * time.Second,
		Mode:            c3.CombatModeSimplifiedAssist,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		LowHPSwapSlot:   2,
		IncludeSkill:    true,
		IncludeUltimate: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			if tick >= 4 {
				return c3.CombatVictory, true
			}
			return "", false
		},
	})
	if err != nil || outcome != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 victory (log=%v)", outcome, err, log)
	}
	hasParry, hasExec, hasSwap, hasLMB := false, false, false, false
	for _, a := range log {
		switch a {
		case "parry":
			hasParry = true
		case "execute":
			hasExec = true
		case "swap":
			hasSwap = true
		case "lmb":
			hasLMB = true
		case "skill", "ult":
			t.Fatalf("simplified_assist 不得手动连按 %q 打断游戏内简化连招 (log=%v)", a, log)
		}
	}
	if !hasParry || !hasExec || !hasSwap || !hasLMB {
		t.Fatalf("simplified_assist 缺少预期优先级动作: log=%v", log)
	}

	// 验证外环黄弧触发追击 gap_close（不触发闪避/化解），外环红弧触发响应式闪避。
	rimYellow := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rimRed := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]
	for r := int(lay.Minimap.Radar.RimInnerRadiusPx) + 1; r <= int(lay.Minimap.Radar.RimOuterRadiusPx)-1; r++ {
		for dx := -10; dx <= 10; dx++ {
			rimYellow.SetRGBA(cx+dx, cy+r, color.RGBA{R: 250, G: 210, B: 30, A: 255})
			rimRed.SetRGBA(cx+dx, cy+r, color.RGBA{R: 245, G: 30, B: 25, A: 255})
		}
	}
	var yLog []string
	kY := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kY.SetHooks(c3.CombatKernelHooks{
		Capture: func() (*image.RGBA, error) { return rimYellow, nil },
		QTE:     func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		Parry:   func() error { yLog = append(yLog, "parry"); return nil },
		Dodge:   func() error { yLog = append(yLog, "dodge"); return nil },
		Attack:  func(_ int) error { return nil },
		Sleep:   func(_ time.Duration) error { return nil },
		GapClose: func(b float64) error {
			if math.Abs(c3.ShortestAngleDiff(b, 180.0)) <= 15.0 {
				yLog = append(yLog, "gap_close")
			}
			return nil
		},
	})
	_, _ = kY.Run(nil, c3.CombatKernelConfig{
		Timeout: time.Second, Mode: c3.CombatModeSimplifiedAssist, ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tk int) (c3.CombatOutcome, bool) { return c3.CombatVictory, tk >= 2 },
	})
	if len(yLog) == 0 || yLog[0] != "gap_close" {
		t.Fatalf("外环黄弧必须触发 gap_close 且不得触发闪避/化解，实际: %v", yLog)
	}
	var rDodged bool
	kR := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kR.SetHooks(c3.CombatKernelHooks{
		Capture: func() (*image.RGBA, error) { return rimRed, nil },
		QTE:     func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		Dodge:   func() error { rDodged = true; return nil },
		Attack:  func(_ int) error { return nil },
		Sleep:   func(_ time.Duration) error { return nil },
	})
	_, _ = kR.Run(nil, c3.CombatKernelConfig{
		Timeout: time.Second, Mode: c3.CombatModeSimplifiedAssist, ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tk int) (c3.CombatOutcome, bool) { return c3.CombatVictory, tk >= 2 },
	})
	if !rDodged {
		t.Fatal("外环红弧必须触发响应式闪避")
	}
}

func TestCombatKernel_TwoStageStanceUltAndMainDPSReturn(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	radar := c3.NewRadarSensor(lay)
	qte := c3.NewQTESensor(nil, lay)

	ultFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			ultFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	for y := 618; y < 632; y++ {
		for x := 1110; x < 1140; x++ {
			ultFrame.SetRGBA(x, y, color.RGBA{R: 210, G: 70, B: 240, A: 255})
		}
	}

	// 经典轮切模式下验证厄什栗二段姿态大招（仅在 0s 开启与 11s 终结释放，期间绝不提前结算）。
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	times := []time.Duration{0, 1 * time.Second, 5 * time.Second, 9 * time.Second, 11 * time.Second, 12 * time.Second}
	idx := 0
	var ultTimes []time.Duration
	k := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		Now:        func() time.Time { return base.Add(times[min(idx, len(times)-1)]) },
		Capture:    func() (*image.RGBA, error) { return ultFrame, nil },
		QTE:        func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		ActiveChar: func(_ *image.RGBA) string { return "ashley" },
		Ult:        func() error { ultTimes = append(ultTimes, times[min(idx, len(times)-1)]); return nil },
		Attack:     func(_ int) error { return nil },
		Sleep:      func(_ time.Duration) error { return nil },
	})
	_, _ = k.Run(nil, c3.CombatKernelConfig{
		Timeout:         2 * time.Second,
		Mode:            c3.CombatModeClassicRotation,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		MainDPSCharID:   "ashley",
		IncludeUltimate: true,
		SquadRoles: []c3.SquadSlotRole{{
			Slot: 1, CharacterID: "ashley", Archetype: "carry",
			UltMechanic: c3.UltMechanicTwoStageStance, UltStanceDurationS: 12.0, UltFinisherDelayS: 10.5, UltCooldownS: 4.0,
		}},
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			idx = tick
			return c3.CombatVictory, tick >= len(times)
		},
	})
	if len(ultTimes) != 2 || ultTimes[0] != 0 || ultTimes[1] != 11*time.Second {
		t.Fatalf("经典轮切厄什栗二段大招释放时刻 = %v，期望 [0s, 11s]", ultTimes)
	}

	// 简化辅助模式下由游戏内置自动大招接管，Go 侧绝不重复按 Q。
	var simUlts int
	kSim := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kSim.SetHooks(c3.CombatKernelHooks{
		Capture:    func() (*image.RGBA, error) { return ultFrame, nil },
		QTE:        func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		ActiveChar: func(_ *image.RGBA) string { return "ashley" },
		Ult:        func() error { simUlts++; return nil },
		Attack:     func(_ int) error { return nil },
		Sleep:      func(_ time.Duration) error { return nil },
	})
	_, _ = kSim.Run(nil, c3.CombatKernelConfig{
		Timeout:         time.Second,
		Mode:            c3.CombatModeSimplifiedAssist,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		MainDPSCharID:   "ashley",
		IncludeUltimate: true,
		CheckTerminal:   func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) { return c3.CombatVictory, tick >= 5 },
	})
	if simUlts != 0 {
		t.Fatalf("简化辅助模式不得手动按 Q 干扰自动大招，实际按下 %d 次", simUlts)
	}

	// 辅助角色驻场达到 3.5s 后应自动切回主 C 槽位 1。
	retTimes := []time.Duration{0, 2 * time.Second, 4 * time.Second, 5 * time.Second}
	rIdx := 0
	var swappedSlots []int
	k2 := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k2.SetHooks(c3.CombatKernelHooks{
		Now:        func() time.Time { return base.Add(retTimes[min(rIdx, len(retTimes)-1)]) },
		Capture:    func() (*image.RGBA, error) { return ultFrame, nil },
		QTE:        func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		ActiveChar: func(_ *image.RGBA) string { return "cynthia_ii" },
		Swap:       func(slot int) error { swappedSlots = append(swappedSlots, slot); return nil },
		Attack:     func(_ int) error { return nil },
		Ult:        func() error { return nil },
		Sleep:      func(_ time.Duration) error { return nil },
	})
	_, _ = k2.Run(nil, c3.CombatKernelConfig{
		Timeout:            2 * time.Second,
		Mode:               c3.CombatModeSimplifiedAssist,
		MainDPSSlot:        1,
		MainDPSCharID:      "ashley",
		ReturnToMainAfterS: 3.5,
		IncludeUltimate:    false,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			rIdx = tick
			return c3.CombatVictory, tick >= len(retTimes)
		},
	})
	if len(swappedSlots) == 0 || swappedSlots[0] != 1 {
		t.Fatalf("非主 C 驻场超时后应自动切回 1 号主 C，实际切换序列: %v", swappedSlots)
	}

	// 非主 C 槽位（4 号）在场时触发 QTEExecute，必须先切回主 C 再按 F 处决。
	execFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for dy := -31; dy <= 31; dy++ {
		for dx := -31; dx <= 31; dx++ {
			if d2 := dx*dx + dy*dy; d2 >= 22*22 && d2 <= 31*31 {
				execFrame.SetRGBA(198+dx, 592+dy, color.RGBA{R: 240, G: 235, B: 220, A: 255})
			}
		}
	}
	var execSeq []string
	k3 := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k3.SetHooks(c3.CombatKernelHooks{
		Capture: func() (*image.RGBA, error) { return execFrame, nil },
		QTE:     func(_ *image.RGBA) c3.QTEKind { return c3.QTEExecute },
		Swap: func(slot int) error {
			if slot == 1 {
				execSeq = append(execSeq, "swap1")
			}
			return nil
		},
		Execute: func() error { execSeq = append(execSeq, "exec"); return nil },
		Sleep:   func(_ time.Duration) error { return nil },
	})
	_, _ = k3.Run(nil, c3.CombatKernelConfig{
		Timeout: time.Second, Mode: c3.CombatModeSimplifiedAssist, MainDPSSlot: 1,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) { return c3.CombatVictory, tick >= 1 },
	})
	if len(execSeq) < 2 || execSeq[0] != "swap1" || execSeq[1] != "exec" {
		t.Fatalf("非主 C 处决序列 = %v，期望 [swap1 exec]", execSeq)
	}

	// 校验默认纯键鼠战斗键位映射。
	if lay.Keymap.AttackButton != "left" || lay.Keymap.ParryButton != "right" || lay.Keymap.LockOnButton != "middle" ||
		lay.Keymap.Sprint != platform.VKShift || lay.Keymap.Interact != platform.VKF ||
		lay.Keymap.Skill != platform.VKE || lay.Keymap.Ult != platform.VKQ {
		t.Fatalf("默认键鼠键位异常: %+v", lay.Keymap)
	}
}

func TestCombatFixes_LockOnRetry_InstantHighConfParry_NonBlockingHold_AndZeroMidCombatOCR(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	if lay.Timing.LockOnHoldMs != 60 || lay.QTEIcons.ConfirmWindowMs != 180 || lay.QTEIcons.ROIBox != [4]int{520, 395, 240, 145} {
		t.Fatalf("c3_layout.json 调参不一致: lock_on=%d confirm_win=%d roi=%v", lay.Timing.LockOnHoldMs, lay.QTEIcons.ConfirmWindowMs, lay.QTEIcons.ROIBox)
	}

	// 1. 验证高空首领锁敌准星（y=0.12H）可被 IsLockedOn 检出。
	hud := c3.NewCombatHUDSensor(lay)
	vp := platform.NewViewport(def.Viewport)
	lockFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			lockFrame.SetRGBA(x, y, color.RGBA{R: 120, G: 120, B: 125, A: 255})
		}
	}
	lx, ly := 640, 86
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			if dx*dx+dy*dy <= 9 {
				lockFrame.SetRGBA(lx+dx, ly+dy, color.RGBA{R: 250, G: 250, B: 250, A: 255})
			}
		}
	}
	for r := 13.0; r <= 19.0; r += 1.0 {
		for deg := -15.0; deg <= 15.0; deg += 3.0 {
			for _, baseDeg := range []float64{0, 180} {
				ang := (baseDeg + deg) * math.Pi / 180.0
				sx := lx + int(math.Round(r*math.Sin(ang)))
				sy := ly - int(math.Round(r*math.Cos(ang)))
				lockFrame.SetRGBA(sx, sy, color.RGBA{R: 245, G: 245, B: 245, A: 255})
			}
		}
	}
	if !hud.IsLockedOn(lockFrame, vp) {
		t.Fatal("IsLockedOn 未检出 y=0.12H 高空首领锁敌准星")
	}

	// 2. 高置信度单帧即时化解（无需等待第二帧确认）。
	tplRGBA := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			v := uint8(40)
			if (x >= 4 && x < 20 && (y == 4 || y == 19)) || (y >= 4 && y < 20 && (x == 4 || x == 19)) || x == y {
				v = 240
			}
			tplRGBA.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	qteImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			qteImg.SetRGBA(x, y, color.RGBA{R: 30, G: 30, B: 35, A: 255})
		}
	}
	for y := range 24 {
		for x := range 24 {
			qteImg.SetRGBA(620+x, 420+y, tplRGBA.RGBAAt(x, y))
		}
	}
	qte := c3.NewQTESensor(nil, lay)
	qte.SetParryTemplate(vision.NewGrayTemplate(tplRGBA, 0))
	if got := qte.Detect(qteImg); got != c3.QTEParry {
		t.Fatalf("高置信度化解应单帧直接触发 QTEParry，实际: %q", got)
	}

	// 3. 闭环重锁 + 预警期间停手不普攻 + 非阻塞 W 键在 QTE 时释放 + 战斗中零终态 OCR。
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	radar := c3.NewRadarSensor(lay)

	combatImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	paintTestSquadWheel(combatImg)
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatImg.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			combatImg.SetRGBA(cx+dx, cy+30+dy, color.RGBA{R: 245, G: 115, B: 18, A: 255})
		}
	}
	endImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,
		0,
		20 * time.Millisecond,
		30 * time.Millisecond,
		40 * time.Millisecond,
		1200 * time.Millisecond,
		1220 * time.Millisecond,
		1240 * time.Millisecond,
		1260 * time.Millisecond,
	}
	tk := 0
	var locks, attacksDuringPreAlert, holdsBegun, holdsEnded, parries, terminalChecks int
	k := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		SkipCaptureTerminalBypass: true,
		Now:                       func() time.Time { return base.Add(times[min(tk, len(times)-1)]) },
		Capture: func() (*image.RGBA, error) {
			defer func() { tk++ }()
			if tk >= 5 {
				return endImg, nil
			}
			return combatImg, nil
		},
		QTE: func(_ *image.RGBA) c3.QTEKind {
			switch tk {
			case 2:
				return c3.QTEParryPreAlert
			case 3:
				return c3.QTEParry
			default:
				return c3.QTENone
			}
		},
		LockedOn:     func(_ *image.RGBA) bool { return false },
		LockOn:       func() error { locks++; return nil },
		BeginForward: func() error { holdsBegun++; return nil },
		EndForward:   func() error { holdsEnded++; return nil },
		Parry:        func() error { parries++; return nil },
		Attack: func(_ int) error {
			if tk == 2 {
				attacksDuringPreAlert++
			}
			return nil
		},
		Sleep: func(_ time.Duration) error { return nil },
	})

	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         c3.CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			terminalChecks++
			if tick >= 6 {
				return c3.CombatVictory, true
			}
			return "", false
		},
	})
	if err != nil || out != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 victory", out, err)
	}
	if locks < 2 {
		t.Fatalf("未锁敌状态下期望至少重试锁敌 2 次，实际 %d 次", locks)
	}
	if attacksDuringPreAlert != 0 {
		t.Fatalf("QTEParryPreAlert 期间不得出刀，实际攻击 %d 次", attacksDuringPreAlert)
	}
	if parries != 1 || holdsBegun < 1 || holdsEnded != holdsBegun {
		t.Fatalf("期望 parry=1 且 W 键按下/松开完全配平（begun=%d ended=%d）", holdsBegun, holdsEnded)
	}
	if terminalChecks != 1 {
		t.Fatalf("期望仅在连续 3 帧无 HUD 后调用 1 次 CheckTerminal，实际 %d 次", terminalChecks)
	}
}

func TestQTESensor_PreservesDebounceAcrossSingleFrameFlicker(t *testing.T) {
	lay := c3.DefaultLayout()
	qte := c3.NewQTESensor(nil, lay)

	tplRGBA := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			v := uint8(40)
			if (x >= 4 && x < 20 && (y == 4 || y == 19)) || (y >= 4 && y < 20 && (x == 4 || x == 19)) || x == y {
				v = 240
			}
			tplRGBA.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	tpl := vision.NewGrayTemplate(tplRGBA, 0)
	qte.SetParryTemplate(tpl)

	makeBlended := func(alpha float64) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for y := range 720 {
			for x := range 1280 {
				img.SetRGBA(x, y, color.RGBA{R: 30, G: 30, B: 35, A: 255})
			}
		}
		for y := range 24 {
			for x := range 24 {
				c := tplRGBA.RGBAAt(x, y)
				noise := uint8(30)
				if (x*7+y*13)%3 == 0 {
					noise = 210
				}
				blend := uint8(alpha*float64(c.R) + (1.0-alpha)*float64(noise))
				img.SetRGBA(620+x, 420+y, color.RGBA{R: blend, G: blend, B: blend, A: 255})
			}
		}
		return img
	}
	pickFrameInBand := func(lo, hi float64) *image.RGBA {
		roi := contract.RectFromArray(lay.QTEIcons.ROIBox)
		for a := 0.35; a <= 0.65; a += 0.01 {
			cand := makeBlended(a)
			sc := vision.MatchTemplateNCC(cand, roi, tpl, 0.4, nil, 1).Score
			if sc >= lo && sc <= hi {
				return cand
			}
		}
		t.Fatalf("未能构造落入 NCC 区间 [%.2f, %.2f] 的合成测试帧", lo, hi)
		return nil
	}

	borderline := pickFrameInBand(0.745, 0.775)
	flicker := pickFrameInBand(0.685, 0.73)

	// 帧 1 临界命中 -> 预警；帧 2 特效闪烁 -> 保持预警且不清空累计；帧 3 临界命中 -> 180ms 内确认化解。
	if got1 := qte.Detect(borderline); got1 != c3.QTEParryPreAlert {
		t.Fatalf("第 1 帧临界分值应输出 QTEParryPreAlert，实际 %q", got1)
	}
	if got2 := qte.Detect(flicker); got2 != c3.QTEParryPreAlert {
		t.Fatalf("第 2 帧单帧闪烁应保持 QTEParryPreAlert，实际 %q", got2)
	}
	if got3 := qte.Detect(borderline); got3 != c3.QTEParry {
		t.Fatalf("单帧闪烁后的第 3 帧应在 180ms 窗口内确认 QTEParry，实际 %q", got3)
	}
}

func loadLiveRGBA(t *testing.T, rel string) *image.RGBA {
	t.Helper()
	p := filepath.Join("..", "..", "..", "docs", "captures", filepath.FromSlash(rel))
	f, err := os.Open(p)
	if err != nil {
		t.Skipf("实机截图 %s 不可用: %v", p, err)
		return nil
	}
	defer func() { _ = f.Close() }()
	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("解码 %s 失败: %v", p, err)
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func TestCombatHUDSensor_AndRadar_LiveCaptures(t *testing.T) {
	lay := c3.DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	hud := c3.NewCombatHUDSensor(lay)
	radar := c3.NewRadarSensor(lay)

	if img04 := loadLiveRGBA(t, "combat_live/04_wolf_live_90s.png"); img04 != nil {
		hp, ok := hud.ReadHPPercent(img04, vp)
		if !ok || hp < 0.90 {
			t.Fatalf("04_wolf_live_90s ReadHPPercent = (%.3f, %v)，期望 >=0.90, true", hp, ok)
		}
		if slot := hud.ActiveSlot(img04, vp); slot != 1 {
			t.Fatalf("04_wolf_live_90s ActiveSlot = %d，期望 1", slot)
		}
	}

	if img14 := loadLiveRGBA(t, "combat_live/14_full_auto_110s.png"); img14 != nil {
		hp, ok := hud.ReadHPPercent(img14, vp)
		if !ok || hp < 0.72 || hp > 0.92 {
			t.Fatalf("14_full_auto_110s ReadHPPercent = (%.3f, %v)，期望约 0.84, true", hp, ok)
		}
		if slot := hud.ActiveSlot(img14, vp); slot != 2 {
			t.Fatalf("14_full_auto_110s ActiveSlot = %d，期望 2", slot)
		}
	}

	if img16 := loadLiveRGBA(t, "combat_live/16_wolf_clean_110s.png"); img16 != nil {
		hp, ok := hud.ReadHPPercent(img16, vp)
		if !ok || hp < 0.85 {
			t.Fatalf("16_wolf_clean_110s 护盾血条 ReadHPPercent = (%.3f, %v)，期望 >=0.85, true", hp, ok)
		}
		if !hud.InCombatHUD(img16, vp) {
			t.Fatal("16_wolf_clean_110s InCombatHUD = false，期望 true")
		}
		if rd := radar.ReadMode(img16, vp, true); !rd.HasEnemy || !rd.InMelee {
			t.Fatalf("16_wolf_clean_110s 贴身首领雷达读数 = %+v，期望 HasEnemy=true, InMelee=true", rd)
		}
	}

	if img15 := loadLiveRGBA(t, "c3_combat_study/burst/burst_015.png"); img15 != nil {
		if _, ok := hud.ReadHPPercent(img15, vp); ok {
			t.Fatal("burst_015 绝技过场帧应返回 ReadHPPercent ok=false")
		}
	}
}

func TestCombatKernel_AntiDeath_SurvivalFallback_DodgeOnHPDrop_AndNoPingPong(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	radar := c3.NewRadarSensor(lay)
	qte := c3.NewQTESensor(nil, lay)
	hud := c3.NewCombatHUDSensor(lay)

	makeHPFrame := func(frac float64, activeSlot int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		fillEnd := 524 + int(math.Round(frac*232.0))
		for y := 668; y < 674; y++ {
			for x := 524; x < 756; x++ {
				if x < fillEnd {
					img.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
				} else {
					img.SetRGBA(x, y, color.RGBA{R: 50, G: 24, B: 22, A: 255})
				}
			}
		}
		if activeSlot >= 1 && activeSlot <= 4 {
			c := lay.CombatHUD.RadialSlots[activeSlot-1]
			for dy := -31; dy <= 31; dy++ {
				for dx := -31; dx <= 31; dx++ {
					if d2 := dx*dx + dy*dy; d2 >= 22*22 && d2 <= 31*31 {
						img.SetRGBA(c[0]+dx, c[1]+dy, color.RGBA{R: 240, G: 235, B: 220, A: 255})
					}
				}
			}
		}
		return img
	}

	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,
		100 * time.Millisecond,
		200 * time.Millisecond,
		6500 * time.Millisecond,
		6700 * time.Millisecond,
		13 * time.Second,
	}
	frames := []*image.RGBA{
		makeHPFrame(0.90, 1),
		makeHPFrame(0.74, 1),
		makeHPFrame(0.28, 1),
		makeHPFrame(0.90, 2),
		makeHPFrame(0.90, 2),
		makeHPFrame(0.90, 2),
	}

	idx := 0
	var dodges int
	var swaps []int
	k := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		Now: func() time.Time { return base.Add(times[min(max(idx-1, 0), len(times)-1)]) },
		Capture: func() (*image.RGBA, error) {
			f := frames[min(idx, len(frames)-1)]
			idx++
			return f, nil
		},
		ActiveSlot: func(f *image.RGBA) int { return hud.ActiveSlot(f, nil) },
		QTE:        func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		Dodge:      func() error { dodges++; return nil },
		Swap:       func(slot int) error { swaps = append(swaps, slot); return nil },
		Attack:     func(_ int) error { return nil },
		Sleep:      func(_ time.Duration) error { return nil },
	})

	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:            2 * time.Second,
		Mode:               c3.CombatModeSimplifiedAssist,
		MainDPSSlot:        1,
		LowHPSwapSlot:      0, // 故意留空以验证存活替补槽位自动兜底。
		ReturnToMainAfterS: 3.5,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			return c3.CombatVictory, tick >= len(frames)
		},
	})
	if err != nil || out != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 victory", out, err)
	}
	if dodges < 1 {
		t.Fatalf("血量骤降 16%% 应触发紧急闪避，实际 dodges=%d", dodges)
	}
	if len(swaps) != 2 || swaps[0] != 2 || swaps[1] != 1 {
		t.Fatalf("期望保命切到 2 号位且在 12s 冷却前不切回（13s 才切回 1 号位），实际 swaps=%v", swaps)
	}
}

func TestCombatHUD_DarkLoadingFrame(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	vp := platform.NewViewport(def.Viewport)
	hud := c3.NewCombatHUDSensor(lay)

	darkFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			darkFrame.SetRGBA(x, y, color.RGBA{R: 5, G: 5, B: 6, A: 255})
		}
	}
	if hp, ok := hud.ReadHPPercent(darkFrame, vp); ok || hp != 0 {
		t.Fatalf("全黑加载帧 ReadHPPercent = (%.3f, %v)，期望 (0, false)", hp, ok)
	}
	if hud.InCombatHUD(darkFrame, vp) {
		t.Fatal("全黑加载帧不得报告 InCombatHUD=true")
	}
}

func TestCombatKernel_SlowTerminalCheckOnWeeklyBossKillWithPersistentHPBar(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	radar := c3.NewRadarSensor(lay)
	qte := c3.NewQTESensor(nil, lay)

	// 模拟周本击杀后血条与轮盘仍残留、但雷达已无敌人的画面。
	postKillFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	paintTestSquadWheel(postKillFrame)
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			postKillFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}

	base := time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,
		500 * time.Millisecond,
		2600 * time.Millisecond,
	}
	idx := 0
	termCalls := 0
	k := c3.NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		SkipCaptureTerminalBypass: true,
		Now:                       func() time.Time { return base.Add(times[min(max(idx-1, 0), len(times)-1)]) },
		Capture: func() (*image.RGBA, error) {
			idx++
			return postKillFrame, nil
		},
		QTE:    func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		Attack: func(_ int) error { return nil },
		LockOn: func() error { return nil },
		Sleep:  func(_ time.Duration) error { return nil },
	})

	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         c3.CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			termCalls++
			return c3.CombatVictory, true
		},
	})
	if err != nil || out != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 CombatVictory", out, err)
	}
	if termCalls != 1 {
		t.Fatalf("无敌持续 1.5s 后慢速终态探测应触发 1 次 CheckTerminal，实际 %d 次", termCalls)
	}
}

func TestCombatHUDSensor_RejectsFullScreenUltFireCutscene(t *testing.T) {
	hud := c3.NewCombatHUDSensor(c3.DefaultLayout())
	vp := platform.NewViewport(config.Default().Viewport)

	ultCutscene := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			ultCutscene.SetRGBA(x, y, color.RGBA{R: 245, G: 175, B: 110, A: 255})
		}
	}
	if hud.HasRadialWheel(ultCutscene, vp) {
		t.Fatal("全屏大招火光过场帧 HasRadialWheel 必须为 false")
	}
	if hud.InCombatHUD(ultCutscene, vp) {
		t.Fatal("全屏大招火光过场帧 InCombatHUD 必须为 false")
	}
}

func TestCombatKernel_SilverCueWakeCuesConsumedNextFrame(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)

	combatFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			combatFrame.SetRGBA(x, y, color.RGBA{R: 28, G: 32, B: 42, A: 255})
		}
	}
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}

	// 场景 1：休眠轮询期间产生的黄闪/红闪唤醒事件必须排队并在下一帧被消费触发化解/闪避。
	base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	tickTimes := []time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		320 * time.Millisecond,
		340 * time.Millisecond,
		360 * time.Millisecond,
	}
	var pollCalls, frameIdx int
	cueSensor := c3.NewInjectedSilverCueSensorWithPoll(nil, func() []platform.SilverCueEvent {
		pollCalls++
		switch pollCalls {
		case 1:
			return []platform.SilverCueEvent{{
				TimestampMs: 12,
				Color:       platform.SilverCueYellow,
				Reason:      platform.SilverCueReasonAudio,
			}}
		case 2:
			return []platform.SilverCueEvent{{
				TimestampMs: 330,
				Color:       platform.SilverCueRed,
				Reason:      platform.SilverCueReasonAudio,
			}}
		default:
			return nil
		}
	})

	var actions []string
	k := c3.NewCombatKernel(act, c3.NewQTESensor(nil, lay), c3.NewRadarSensor(lay), nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		Now: func() time.Time { return base.Add(tickTimes[min(max(frameIdx-1, 0), len(tickTimes)-1)]) },
		Capture: func() (*image.RGBA, error) {
			frameIdx++
			return combatFrame, nil
		},
		QTE:      func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		LockedOn: func(_ *image.RGBA) bool { return true },
		Parry:    func() error { actions = append(actions, "parry"); return nil },
		Dodge:    func() error { actions = append(actions, "dodge"); return nil },
		Attack:   func(_ int) error { actions = append(actions, "attack"); return nil },
		Sleep:    func(_ time.Duration) error { return nil },
	})

	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         c3.CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		SilverCue:    cueSensor,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			return c3.CombatVictory, tick >= 5
		},
	})
	if err != nil || out != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 victory (actions=%v)", out, err, actions)
	}
	want := []string{"attack", "parry", "attack", "attack", "dodge"}
	if len(actions) != len(want) {
		t.Fatalf("唤醒事件驱动的动作序列 = %v，期望 %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("actions[%d] = %q，期望 %q (all=%v)", i, actions[i], want[i], actions)
		}
	}

	// 场景 2：真实 4ms 轮询休眠路径收到音频预警后必须提前唤醒（<80ms）并返回黄色唤醒事件。
	var realPolls int
	earlySensor := c3.NewInjectedSilverCueSensorWithPoll(nil, func() []platform.SilverCueEvent {
		realPolls++
		if realPolls == 2 {
			return []platform.SilverCueEvent{{
				TimestampMs: 8,
				Color:       platform.SilverCueYellow,
				Reason:      platform.SilverCueReasonAudio,
			}}
		}
		return nil
	})
	tStart := time.Now()
	wokeCues, wakeErr := earlySensor.SleepWithCuePoll(nil, 120*time.Millisecond, nil)
	if wakeErr != nil {
		t.Fatalf("SleepWithCuePoll 返回错误: %v", wakeErr)
	}
	if elapsed := time.Since(tStart); elapsed >= 80*time.Millisecond {
		t.Fatalf("SleepWithCuePoll 未在音频预警到达时提前唤醒: elapsed=%v", elapsed)
	}
	if len(wokeCues) != 1 || wokeCues[0].Color != platform.SilverCueYellow {
		t.Fatalf("唤醒事件异常: %+v，期望 1 条黄色预警", wokeCues)
	}
}

func TestCombatKernel_CutscenePauseLockReleasesAttackAndMoveHold(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)

	// 帧 0：存在敌人且有战斗 HUD -> 触发非阻塞 W 键按住前冲；
	// 帧 1~3：进入过场/无 HUD -> 闪烁保护 PauseLockTimer 立即释放前冲按住。
	combatImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	paintTestSquadWheel(combatImg)
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatImg.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			combatImg.SetRGBA(cx+dx, cy+30+dy, color.RGBA{R: 245, G: 115, B: 18, A: 255})
		}
	}
	endImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	base := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	var tickIdx, moveBegun, moveEnded, releasedAtTick int
	k := c3.NewCombatKernel(act, c3.NewQTESensor(nil, lay), c3.NewRadarSensor(lay), nil, def.C3.Combat)
	k.SetHooks(c3.CombatKernelHooks{
		SkipCaptureTerminalBypass: true,
		Now:                       func() time.Time { return base.Add(time.Duration(tickIdx*20) * time.Millisecond) },
		Capture: func() (*image.RGBA, error) {
			defer func() { tickIdx++ }()
			if tickIdx == 0 {
				return combatImg, nil
			}
			return endImg, nil
		},
		QTE:          func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
		LockedOn:     func(_ *image.RGBA) bool { return true },
		BeginForward: func() error { moveBegun++; return nil },
		EndForward: func() error {
			moveEnded++
			if releasedAtTick == 0 {
				releasedAtTick = tickIdx
			}
			return nil
		},
		Attack: func(_ int) error { return nil },
		Sleep:  func(_ time.Duration) error { return nil },
	})

	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         c3.CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (c3.CombatOutcome, bool) {
			return c3.CombatVictory, tick >= 3
		},
	})
	if err != nil || out != c3.CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v)，期望 CombatVictory", out, err)
	}
	if moveBegun != 1 || moveEnded != 1 || releasedAtTick != 2 {
		t.Fatalf("PauseLockTimer 应在首帧无 HUD（tickIdx=2）时立即释放前冲按住: begun=%d ended=%d releasedAtTick=%d",
			moveBegun, moveEnded, releasedAtTick)
	}
}

func TestCheckTerminalDue_PauseClicksContinueInsteadOfEnding(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	k := c3.NewCombatKernel(act, c3.NewQTESensor(nil, lay), c3.NewRadarSensor(lay), nil, def.C3.Combat)
	resumed := 0
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	k.SetHooks(c3.CombatKernelHooks{
		Capture: func() (*image.RGBA, error) { return img, nil },
		QTE:     func(_ *image.RGBA) c3.QTEKind { return c3.QTENone },
	})
	out, err := k.Run(nil, c3.CombatKernelConfig{
		Timeout:           80 * time.Millisecond,
		FastTerminalCheck: true,
		CheckTerminal: func(_ *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			return c3.CombatPaused, true
		},
		DetectPause: func(_ *image.RGBA) (func() error, bool) {
			return func() error {
				resumed++
				return nil
			}, true
		},
	})
	if err != nil {
		t.Fatalf("paused combat resume returned error: %v", err)
	}
	if out == c3.CombatPaused {
		t.Fatal("paused combat should click continue instead of ending")
	}
	if resumed < 1 {
		t.Fatalf("expected continue click at least once, got %d", resumed)
	}
}
