package c3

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

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestCombatHUDSensor_HPBarAndUltGlow(t *testing.T) {
	lay := DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	hud := NewCombatHUDSensor(lay)

	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 25, G: 25, B: 30, A: 255})
		}
	}
	// Paint bottom-center HP bar [524, 668, 232, 6]: 50% filled left half (bright white), right half dark red/brown.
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
		t.Fatalf("ReadHPPercent = (%.3f, %v), want ~0.50, true", hp, valid)
	}
	if !hud.InCombatHUD(frame, vp) {
		t.Fatal("expected InCombatHUD=true when active HP bar is rendered")
	}
	if hud.UltReady(frame, vp) {
		t.Fatal("expected UltReady=false before glow ring painted")
	}

	// Paint orange/gold Ult glow ring inside [1100, 610, 56, 56].
	for y := 618; y < 632; y++ {
		for x := 1110; x < 1140; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: 240, G: 135, B: 25, A: 255})
		}
	}
	if !hud.UltReady(frame, vp) {
		t.Fatal("expected UltReady=true when orange glow ring is present")
	}
	// Paint bright outer halo ring (r in [22..31]) around Slot 4 center (198, 592).
	for dy := -31; dy <= 31; dy++ {
		for dx := -31; dx <= 31; dx++ {
			if d2 := dx*dx + dy*dy; d2 >= 22*22 && d2 <= 31*31 {
				frame.SetRGBA(198+dx, 592+dy, color.RGBA{R: 235, G: 230, B: 215, A: 255})
			}
		}
	}
	if got := hud.ActiveSlot(frame, vp); got != 4 {
		t.Fatalf("ActiveSlot = %d, want 4 for bright outer halo around slot 4", got)
	}
}

func TestCombatKernel_SimplifiedAssistNonBlockingPriority(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	radar := NewRadarSensor(lay)
	qte := NewQTESensor(nil, lay)
	kernel := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)

	// Synthesize 4 ticks:
	// tick 0: QTEParry -> must fire parry immediately (no blocking burst)
	// tick 1: QTEExecute -> must fire interact [F]
	// tick 2: Low HP (<30%) -> must trigger survival swap to slot 2
	// tick 3: Normal combat -> single atomic LMB tap (MUST NOT spam E or Q in simplified_assist!)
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
	kernel.captureFn = func() (*image.RGBA, error) {
		defer func() { tickIdx++ }()
		if tickIdx == 2 {
			return lowHPFrame, nil
		}
		return normalFrame, nil
	}
	kernel.qteFn = func(_ *image.RGBA) QTEKind {
		switch tickIdx {
		case 1:
			return QTEParry
		case 2:
			return QTEExecute
		default:
			return QTENone
		}
	}
	kernel.parryFn = func() error { log = append(log, "parry"); return nil }
	kernel.dodgeFn = func() error { log = append(log, "dodge"); return nil }
	kernel.executeFn = func() error { log = append(log, "execute"); return nil }
	kernel.attackFn = func(_ int) error { log = append(log, "lmb"); return nil }
	kernel.skillFn = func() error { log = append(log, "skill"); return nil }
	kernel.ultFn = func() error { log = append(log, "ult"); return nil }
	kernel.swapFn = func(slot int) error { log = append(log, "swap"); return nil }
	kernel.sleepFn = func(_ time.Duration) error { return nil }

	outcome, err := kernel.Run(nil, CombatKernelConfig{
		Timeout:         2 * time.Second,
		Mode:            CombatModeSimplifiedAssist,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		LowHPSwapSlot:   2,
		IncludeSkill:    true,
		IncludeUltimate: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			if tick >= 4 {
				return CombatVictory, true
			}
			return "", false
		},
	})
	if err != nil || outcome != CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v), want victory (log=%v)", outcome, err, log)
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
			t.Fatalf("simplified_assist must NOT spam %q and interrupt simplified auto-combos (log=%v)", a, log)
		}
	}
	if !hasParry || !hasExec || !hasSwap || !hasLMB {
		t.Fatalf("missing expected priority actions in simplified_assist: log=%v", log)
	}

	// Verify outer-rim YELLOW arc -> gap_close toward enemy (NEVER dodge/parry), while outer-rim RED arc -> dodge.
	rimYellow := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rimRed := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	cx, cy := lay.Minimap.ArenaCenter[0], lay.Minimap.ArenaCenter[1]
	for r := int(lay.Minimap.Radar.RimInnerRadiusPx) + 1; r <= int(lay.Minimap.Radar.RimOuterRadiusPx)-1; r++ {
		for dx := -10; dx <= 10; dx++ {
			rimYellow.SetRGBA(cx+dx, cy+r, color.RGBA{R: 250, G: 210, B: 30, A: 255})
			rimRed.SetRGBA(cx+dx, cy+r, color.RGBA{R: 245, G: 30, B: 25, A: 255})
		}
	}
	var yLog []string
	kY := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kY.captureFn, kY.qteFn = func() (*image.RGBA, error) { return rimYellow, nil }, func(_ *image.RGBA) QTEKind { return QTENone }
	kY.parryFn, kY.dodgeFn = func() error { yLog = append(yLog, "parry"); return nil }, func() error { yLog = append(yLog, "dodge"); return nil }
	kY.attackFn, kY.sleepFn = func(_ int) error { return nil }, func(_ time.Duration) error { return nil }
	kY.gapCloseFn = func(b float64) error {
		if math.Abs(ShortestAngleDiff(b, 180.0)) <= 15.0 {
			yLog = append(yLog, "gap_close")
		}
		return nil
	}
	_, _ = kY.Run(nil, CombatKernelConfig{Timeout: time.Second, Mode: CombatModeSimplifiedAssist, ArenaMinimap: true, CheckTerminal: func(_ *image.RGBA, tk int) (CombatOutcome, bool) { return CombatVictory, tk >= 2 }})
	if len(yLog) == 0 || yLog[0] != "gap_close" {
		t.Fatalf("yellow rim arc must trigger gap_close and NEVER dodge/parry, got %v", yLog)
	}
	var rDodged bool
	kR := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kR.captureFn, kR.qteFn = func() (*image.RGBA, error) { return rimRed, nil }, func(_ *image.RGBA) QTEKind { return QTENone }
	kR.dodgeFn, kR.attackFn, kR.sleepFn = func() error { rDodged = true; return nil }, func(_ int) error { return nil }, func(_ time.Duration) error { return nil }
	_, _ = kR.Run(nil, CombatKernelConfig{Timeout: time.Second, Mode: CombatModeSimplifiedAssist, ArenaMinimap: true, CheckTerminal: func(_ *image.RGBA, tk int) (CombatOutcome, bool) { return CombatVictory, tk >= 2 }})
	if !rDodged {
		t.Fatal("outer-rim red arc must trigger reactive dodge")
	}
}

func TestCombatKernel_TwoStageStanceUltAndMainDPSReturn(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	radar := NewRadarSensor(lay)
	qte := NewQTESensor(nil, lay)

	// Frame with active HP bar + glowing Ult ring on every tick.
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

	// ClassicRotation: Simulate Ashley two_stage_stance (12s stance, 10.5s finisher delay):
	// Ticks at t=0s, 1s, 5s, 9s, 11s, 12s -> Q MUST fire ONLY at t=0s (stage 1) and t=11s (stage 2 finisher).
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	times := []time.Duration{0, 1 * time.Second, 5 * time.Second, 9 * time.Second, 11 * time.Second, 12 * time.Second}
	idx := 0
	var ultTimes []time.Duration
	k := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.nowFn = func() time.Time { return base.Add(times[min(idx, len(times)-1)]) }
	k.captureFn = func() (*image.RGBA, error) { return ultFrame, nil }
	k.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k.activeCharFn = func(_ *image.RGBA) string { return "ashley" }
	k.ultFn = func() error { ultTimes = append(ultTimes, times[min(idx, len(times)-1)]); return nil }
	k.attackFn, k.sleepFn = func(_ int) error { return nil }, func(_ time.Duration) error { return nil }
	_, _ = k.Run(nil, CombatKernelConfig{
		Timeout:         2 * time.Second,
		Mode:            CombatModeClassicRotation,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		MainDPSCharID:   "ashley",
		IncludeUltimate: true,
		SquadRoles: []SquadSlotRole{{
			Slot: 1, CharacterID: "ashley", Archetype: "carry",
			UltMechanic: UltMechanicTwoStageStance, UltStanceDurationS: 12.0, UltFinisherDelayS: 10.5, UltCooldownS: 4.0,
		}},
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			idx = tick
			return CombatVictory, tick >= len(times)
		},
	})
	if len(ultTimes) != 2 || ultTimes[0] != 0 || ultTimes[1] != 11*time.Second {
		t.Fatalf("ClassicRotation Ashley two_stage_stance ult casts = %v, want [0s, 11s]", ultTimes)
	}

	// SimplifiedAssist: 游戏内置简化模式已开启「自动释放大招」，Go 侧绝不重复按 Q 避免提前结算二段大招。
	var simUlts int
	kSim := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	kSim.captureFn = func() (*image.RGBA, error) { return ultFrame, nil }
	kSim.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	kSim.activeCharFn = func(_ *image.RGBA) string { return "ashley" }
	kSim.ultFn = func() error { simUlts++; return nil }
	kSim.attackFn, kSim.sleepFn = func(_ int) error { return nil }, func(_ time.Duration) error { return nil }
	_, _ = kSim.Run(nil, CombatKernelConfig{
		Timeout:         time.Second,
		Mode:            CombatModeSimplifiedAssist,
		ArenaMinimap:    true,
		MainDPSSlot:     1,
		MainDPSCharID:   "ashley",
		IncludeUltimate: true,
		CheckTerminal:   func(_ *image.RGBA, tick int) (CombatOutcome, bool) { return CombatVictory, tick >= 5 },
	})
	if simUlts != 0 {
		t.Fatalf("SimplifiedAssist must delegate ultimate to game auto-ult (avoid premature stage-2), got %d manual Q presses", simUlts)
	}

	// Verify return to MainDPSSlot (1) when auto-swap leaves support "cynthia_ii" on-field >= 3.5s.
	retTimes := []time.Duration{0, 2 * time.Second, 4 * time.Second, 5 * time.Second}
	rIdx := 0
	var swappedSlots []int
	k2 := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k2.nowFn = func() time.Time { return base.Add(retTimes[min(rIdx, len(retTimes)-1)]) }
	k2.captureFn = func() (*image.RGBA, error) { return ultFrame, nil }
	k2.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k2.activeCharFn = func(_ *image.RGBA) string { return "cynthia_ii" }
	k2.swapFn = func(slot int) error { swappedSlots = append(swappedSlots, slot); return nil }
	k2.attackFn, k2.ultFn, k2.sleepFn = func(_ int) error { return nil }, func() error { return nil }, func(_ time.Duration) error { return nil }
	_, _ = k2.Run(nil, CombatKernelConfig{
		Timeout:            2 * time.Second,
		Mode:               CombatModeSimplifiedAssist,
		MainDPSSlot:        1,
		MainDPSCharID:      "ashley",
		ReturnToMainAfterS: 3.5,
		IncludeUltimate:    false,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			rIdx = tick
			return CombatVictory, tick >= len(retTimes)
		},
	})
	if len(swappedSlots) == 0 || swappedSlots[0] != 1 {
		t.Fatalf("expected auto-return swap to MainDPSSlot 1 after off-main delay, got %v", swappedSlots)
	}

	// Verify QTEExecute swaps back to MainDPSSlot (1) BEFORE firing [F] when Slot 4 is active.
	execFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for dy := -31; dy <= 31; dy++ {
		for dx := -31; dx <= 31; dx++ {
			if d2 := dx*dx + dy*dy; d2 >= 22*22 && d2 <= 31*31 {
				execFrame.SetRGBA(198+dx, 592+dy, color.RGBA{R: 240, G: 235, B: 220, A: 255})
			}
		}
	}
	var execSeq []string
	k3 := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k3.captureFn = func() (*image.RGBA, error) { return execFrame, nil }
	k3.qteFn = func(_ *image.RGBA) QTEKind { return QTEExecute }
	k3.swapFn = func(slot int) error {
		if slot == 1 {
			execSeq = append(execSeq, "swap1")
		}
		return nil
	}
	k3.executeFn = func() error { execSeq = append(execSeq, "exec"); return nil }
	k3.sleepFn = func(_ time.Duration) error { return nil }
	_, _ = k3.Run(nil, CombatKernelConfig{
		Timeout: time.Second, Mode: CombatModeSimplifiedAssist, MainDPSSlot: 1,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) { return CombatVictory, tick >= 1 },
	})
	if len(execSeq) < 2 || execSeq[0] != "swap1" || execSeq[1] != "exec" {
		t.Fatalf("QTEExecute off-main sequence = %v, want [swap1 exec]", execSeq)
	}

	// 校验纯键鼠战斗键位映射与强制键鼠标志。
	if lay.Keymap.AttackButton != "left" || lay.Keymap.ParryButton != "right" || lay.Keymap.LockOnButton != "middle" ||
		lay.Keymap.Sprint != platform.VKShift || lay.Keymap.Interact != platform.VKF ||
		lay.Keymap.Skill != platform.VKE || lay.Keymap.Ult != platform.VKQ {
		t.Fatalf("unexpected KBM combat keymap: %+v", lay.Keymap)
	}
	act.SetForceKBM(true)
	if act.UsingGamepad() {
		t.Fatal("SetForceKBM(true) must always disable virtual gamepad in combat")
	}
	act.SetForceKBM(false)
}

func TestCombatFixes_LockOnRetry_InstantHighConfParry_NonBlockingHold_AndZeroMidCombatOCR(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	if lay.Timing.LockOnHoldMs != 60 || lay.QTEIcons.ConfirmWindowMs != 180 || lay.QTEIcons.ROIBox != [4]int{520, 395, 240, 145} {
		t.Fatalf("c3_layout.json tuning mismatch: lock_on=%d confirm_win=%d roi=%v", lay.Timing.LockOnHoldMs, lay.QTEIcons.ConfirmWindowMs, lay.QTEIcons.ROIBox)
	}

	// 1. IsLockedOn must detect high-altitude boss lock-on reticle (y = 0.12H = 86px) with relaxed darkGap >= 2.
	hud := NewCombatHUDSensor(lay)
	vp := platform.NewViewport(def.Viewport)
	lockFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			lockFrame.SetRGBA(x, y, color.RGBA{R: 120, G: 120, B: 125, A: 255})
		}
	}
	lx, ly := 640, 86 // 0.119H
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
		t.Fatal("IsLockedOn failed to detect high-altitude lock-on reticle at y=0.12H")
	}

	// 2. Single-frame instant QTEParry when parryScore >= 0.72 and contrast >= 0.35.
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
	qte := NewQTESensor(nil, lay)
	// Build GrayTemplate directly using vision via existing template helper:
	// Set threshold fields on QTESensor layout and verify instant single-frame fire!
	qte.parryTpl = vision.NewGrayTemplate(tplRGBA, 0)
	if got := qte.Detect(qteImg); got != QTEParry {
		t.Fatalf("high-confidence parry should fire QTEParry on single frame, got %q", got)
	}

	// 3. Closed-loop lock-on retry + zero attack on PreAlert + non-blocking W hold released on QTE + CheckTerminal gating.
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	radar := NewRadarSensor(lay)

	// Frame with inner orange enemy dot (dist < RimInnerRadiusPx) + HP bar (InCombatHUD=true).
	combatImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatImg.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	cx, cy := lay.Minimap.ArenaCenter[0], lay.Minimap.ArenaCenter[1]
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			combatImg.SetRGBA(cx+dx, cy+30+dy, color.RGBA{R: 245, G: 115, B: 18, A: 255})
		}
	}
	endImg := image.NewRGBA(image.Rect(0, 0, 1280, 720)) // InCombatHUD=false

	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,                       // init
		0,                       // tick 0: gap close + lock-on #1 + begin W hold
		20 * time.Millisecond,   // tick 1: QTEParryPreAlert -> MUST release W and MUST NOT attack!
		30 * time.Millisecond,   // tick 2: QTEParry -> parry!
		40 * time.Millisecond,   // tick 3: pendingCounter -> attack
		1200 * time.Millisecond, // tick 4: >900ms cooldown, still !IsLockedOn -> retry lock-on #2!
		1220 * time.Millisecond, // tick 5: no combat HUD #1
		1240 * time.Millisecond, // tick 6: no combat HUD #2
		1260 * time.Millisecond, // tick 7: no combat HUD #3 -> CheckTerminal runs & finishes!
	}
	tk := 0
	var locks, attacksDuringPreAlert, holdsBegun, holdsEnded, parries, terminalChecks int
	k := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.skipCaptureTerminalBypass = true
	k.nowFn = func() time.Time { return base.Add(times[min(tk, len(times)-1)]) }
	k.captureFn = func() (*image.RGBA, error) {
		defer func() { tk++ }()
		if tk >= 5 {
			return endImg, nil
		}
		return combatImg, nil
	}
	k.qteFn = func(_ *image.RGBA) QTEKind {
		switch tk {
		case 2:
			return QTEParryPreAlert
		case 3:
			return QTEParry
		default:
			return QTENone
		}
	}
	k.lockedOnFn = func(_ *image.RGBA) bool { return false }
	k.lockOnFn = func() error { locks++; return nil }
	k.beginForwardFn = func() error { holdsBegun++; return nil }
	k.endForwardFn = func() error { holdsEnded++; return nil }
	k.parryFn = func() error { parries++; return nil }
	k.attackFn = func(_ int) error {
		if tk == 2 {
			attacksDuringPreAlert++
		}
		return nil
	}
	k.sleepFn = func(_ time.Duration) error { return nil }

	out, err := k.Run(nil, CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			terminalChecks++
			if tick >= 6 {
				return CombatVictory, true
			}
			return "", false
		},
	})
	if err != nil || out != CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v), want victory", out, err)
	}
	if locks < 2 {
		t.Fatalf("expected closed-loop lock-on retry >= 2 when !IsLockedOn, got %d", locks)
	}
	if attacksDuringPreAlert != 0 {
		t.Fatalf("QTEParryPreAlert must NOT trigger attack, got %d attacks", attacksDuringPreAlert)
	}
	if parries != 1 || holdsBegun < 1 || holdsEnded != holdsBegun {
		t.Fatalf("expected parry=1 and balanced non-blocking holds (begun=%d ended=%d)", holdsBegun, holdsEnded)
	}
	if terminalChecks != 1 {
		t.Fatalf("expected CheckTerminal ONLY after 3 !InCombatHUD frames (1 call), got %d", terminalChecks)
	}
}

func TestQTESensor_PreservesDebounceAcrossSingleFrameFlicker(t *testing.T) {
	lay := DefaultLayout()
	// Make confirm_frames=2 and parryThreshold=0.66, preAlert=0.56.
	qte := NewQTESensor(nil, lay)

	// Synthesize frame 1 (borderline 0.68 -> PreAlert, pendingHits=1),
	// frame 2 (VFX flicker 0.58 >= preAlert -> must preserve pendingHits=1),
	// frame 3 (borderline 0.68 within 180ms -> must fire QTEParry!).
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
	qte.parryTpl = vision.NewGrayTemplate(tplRGBA, 0)

	// Blend template with orthogonal noise to pick exact borderline [0.665..0.71] and PreAlert flicker [0.57..0.64] frames.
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
			sc := vision.MatchTemplateNCC(cand, roi, qte.parryTpl, 0.4, nil, 1).Score
			if sc >= lo && sc <= hi {
				return cand
			}
		}
		t.Fatalf("failed to construct synthetic frame in NCC band [%.2f, %.2f]", lo, hi)
		return nil
	}

	borderline := pickFrameInBand(0.745, 0.775)
	flicker := pickFrameInBand(0.685, 0.73)

	if got1 := qte.Detect(borderline); got1 != QTEParryPreAlert {
		t.Fatalf("frame 1 borderline should emit QTEParryPreAlert, got %q", got1)
	}
	if qte.pendingHits != 1 || qte.pendingCue != QTEParry {
		t.Fatalf("expected pendingHits=1 after frame 1, got hits=%d cue=%q", qte.pendingHits, qte.pendingCue)
	}
	if got2 := qte.Detect(flicker); got2 != QTEParryPreAlert {
		t.Fatalf("frame 2 flicker should emit QTEParryPreAlert without wiping buffer, got %q", got2)
	}
	if qte.pendingHits != 1 || qte.pendingCue != QTEParry {
		t.Fatalf("transient pre-alert flicker wiped pendingHits/pendingCue: hits=%d cue=%q", qte.pendingHits, qte.pendingCue)
	}
	if got3 := qte.Detect(borderline); got3 != QTEParry {
		t.Fatalf("expected frame 3 within 180ms after single-frame flicker to confirm QTEParry, got %q", got3)
	}
}

func loadLiveRGBA(t *testing.T, rel string) *image.RGBA {
	t.Helper()
	p := filepath.Join("..", "..", "docs", "captures", filepath.FromSlash(rel))
	f, err := os.Open(p)
	if err != nil {
		t.Skipf("live capture %s unavailable: %v", p, err)
		return nil
	}
	defer func() { _ = f.Close() }()
	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", p, err)
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func TestCombatHUDSensor_AndRadar_LiveCaptures(t *testing.T) {
	lay := DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	hud := NewCombatHUDSensor(lay)
	radar := NewRadarSensor(lay)

	// 1. 04_wolf_live_90s.png: 7505/7505 满血 + 槽位 1 出战（地面火光特效不应干扰成槽位 3）。
	if img04 := loadLiveRGBA(t, "combat_live/04_wolf_live_90s.png"); img04 != nil {
		hp, ok := hud.ReadHPPercent(img04, vp)
		if !ok || hp < 0.90 {
			t.Fatalf("04_wolf_live_90s ReadHPPercent = (%.3f, %v), want >=0.90, true", hp, ok)
		}
		if slot := hud.ActiveSlot(img04, vp); slot != 1 {
			t.Fatalf("04_wolf_live_90s ActiveSlot = %d, want 1", slot)
		}
	}

	// 2. 14_full_auto_110s.png: 4258/5064 (~84%) + 槽位 2 出战。
	if img14 := loadLiveRGBA(t, "combat_live/14_full_auto_110s.png"); img14 != nil {
		hp, ok := hud.ReadHPPercent(img14, vp)
		if !ok || hp < 0.72 || hp > 0.92 {
			t.Fatalf("14_full_auto_110s ReadHPPercent = (%.3f, %v), want ~0.84, true", hp, ok)
		}
		if slot := hud.ActiveSlot(img14, vp); slot != 2 {
			t.Fatalf("14_full_auto_110s ActiveSlot = %d, want 2", slot)
		}
	}

	// 3. 16_wolf_clean_110s.png: 金色护盾条 + 贴身 Boss（小地图部分像素落入 d<11px）。
	if img16 := loadLiveRGBA(t, "combat_live/16_wolf_clean_110s.png"); img16 != nil {
		hp, ok := hud.ReadHPPercent(img16, vp)
		if !ok || hp < 0.85 {
			t.Fatalf("16_wolf_clean_110s (shielded HP) ReadHPPercent = (%.3f, %v), want >=0.85, true", hp, ok)
		}
		if !hud.InCombatHUD(img16, vp) {
			t.Fatal("16_wolf_clean_110s InCombatHUD = false, want true")
		}
		if rd := radar.ReadMode(img16, vp, true); !rd.HasEnemy || !rd.InMelee {
			t.Fatalf("16_wolf_clean_110s point-blank enemy RadarReading = %+v, want HasEnemy=true, InMelee=true", rd)
		}
	}

	// 4. burst_015.png: 绝技过场无血条时必须返回 false，避免误判。
	if img15 := loadLiveRGBA(t, "c3_combat_study/burst_015.png"); img15 != nil {
		if _, ok := hud.ReadHPPercent(img15, vp); ok {
			t.Fatal("burst_015 cutscene frame should return ReadHPPercent ok=false")
		}
	}
}

func TestCombatKernel_AntiDeath_SurvivalFallback_DodgeOnHPDrop_AndNoPingPong(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	radar := NewRadarSensor(lay)
	qte := NewQTESensor(nil, lay)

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
		0,                       // tick 0: 90% HP (slot 1)
		100 * time.Millisecond,  // tick 1: sharp HP drop -> 74% HP (-16%) => emergency Shift dodge!
		200 * time.Millisecond,  // tick 2: 28% HP (<38%) with LowHPSwapSlot=0 => fallback swap to slot 2!
		6500 * time.Millisecond, // tick 3: activeSlot=2 confirmed #1, still <12s => MUST NOT return to slot 1!
		6700 * time.Millisecond, // tick 4: activeSlot=2 confirmed #2, still <12s => MUST NOT return to slot 1!
		13 * time.Second,        // tick 5: >=12s => may now attempt return to slot 1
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
	k := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.nowFn = func() time.Time { return base.Add(times[min(max(idx-1, 0), len(times)-1)]) }
	k.captureFn = func() (*image.RGBA, error) {
		f := frames[min(idx, len(frames)-1)]
		idx++
		return f, nil
	}
	k.activeSlotFn = func(f *image.RGBA) int { return k.hud.ActiveSlot(f, nil) }
	k.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k.dodgeFn = func() error { dodges++; return nil }
	k.swapFn = func(slot int) error { swaps = append(swaps, slot); return nil }
	k.attackFn = func(_ int) error { return nil }
	k.sleepFn = func(_ time.Duration) error { return nil }

	out, err := k.Run(nil, CombatKernelConfig{
		Timeout:            2 * time.Second,
		Mode:               CombatModeSimplifiedAssist,
		MainDPSSlot:        1,
		LowHPSwapSlot:      0, // Deliberately unset to test living-slot fallback!
		ReturnToMainAfterS: 3.5,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			return CombatVictory, tick >= len(frames)
		},
	})
	if err != nil || out != CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v), want victory", out, err)
	}
	if dodges < 1 {
		t.Fatalf("expected emergency Shift dodge on sharp 16%% HP drop, got dodges=%d", dodges)
	}
	if len(swaps) != 2 || swaps[0] != 2 || swaps[1] != 1 {
		t.Fatalf("expected survival fallback swap to slot 2 and NO premature return before 12s (return only at 13s), got swaps=%v", swaps)
	}
}

func TestCombatHUD_DarkLoadingFrameAndZeroGamepadEnforcement(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	vp := platform.NewViewport(def.Viewport)
	hud := NewCombatHUDSensor(lay)

	// 1. 全黑加载帧 ReadHPPercent 必须返回 (0, false) 且 InCombatHUD=false。
	darkFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			darkFrame.SetRGBA(x, y, color.RGBA{R: 5, G: 5, B: 6, A: 255})
		}
	}
	if hp, ok := hud.ReadHPPercent(darkFrame, vp); ok || hp != 0 {
		t.Fatalf("dark loading frame ReadHPPercent = (%.3f, %v), want (0, false)", hp, ok)
	}
	if hud.InCombatHUD(darkFrame, vp) {
		t.Fatal("dark loading frame must not report InCombatHUD=true")
	}

	// 2. 即使配置与环境变量试图开启手柄，CombatKernel.Run 期间必须强制纯键鼠（UsingGamepad=false）。
	t.Setenv("MAASP_ENABLE_GAMEPAD", "1")
	gpCfg := def.Input
	gpCfg.Gamepad3DMode = "hybrid"
	bus := platform.NewInputBus(gpCfg, "^UnrealWindow$", "^SilverPalace\\s*$")
	act := NewActuators(bus, def.C3, lay)
	k := NewCombatKernel(act, NewQTESensor(nil, lay), NewRadarSensor(lay), nil, def.C3.Combat)
	k.captureFn = func() (*image.RGBA, error) { return darkFrame, nil }
	k.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k.attackFn = func(_ int) error {
		if act.UsingGamepad() {
			t.Fatal("UsingGamepad() became true inside CombatKernel.Run!")
		}
		return nil
	}
	k.sleepFn = func(_ time.Duration) error { return nil }
	_, err := k.Run(nil, CombatKernelConfig{
		Timeout: time.Second,
		Mode:    CombatModeSimplifiedAssist,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			return CombatVictory, tick >= 1
		},
	})
	if err != nil {
		t.Fatalf("CombatKernel.Run failed: %v", err)
	}
	if act.UsingGamepad() {
		// Outside Run, SetForceKBM(false) is restored cleanly (OS input disabled in tests if MAASP_DISABLE_OS_INPUT=1).
		t.Log("UsingGamepad restored outside CombatKernel.Run as expected")
	}
}

func TestCombatKernel_SlowTerminalCheckOnWeeklyBossKillWithPersistentHPBar(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	radar := NewRadarSensor(lay)
	qte := NewQTESensor(nil, lay)

	// Synthesize weekly-boss post-kill frame (16h_combat_weekly_boss_fixed.png):
	// bottom HP bar stays visible (InCombatHUD=true) while minimap/enemy disappears (!rd.HasEnemy).
	postKillFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			postKillFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}

	base := time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,
		500 * time.Millisecond,
		2600 * time.Millisecond, // >=2500ms without enemy/lock -> slowTermDue MUST run CheckTerminal!
	}
	idx := 0
	termCalls := 0
	k := NewCombatKernel(act, qte, radar, nil, def.C3.Combat)
	k.skipCaptureTerminalBypass = true
	k.nowFn = func() time.Time { return base.Add(times[min(max(idx-1, 0), len(times)-1)]) }
	k.captureFn = func() (*image.RGBA, error) {
		idx++
		return postKillFrame, nil
	}
	k.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k.attackFn = func(_ int) error { return nil }
	k.lockOnFn = func() error { return nil }
	k.sleepFn = func(_ time.Duration) error { return nil }

	out, err := k.Run(nil, CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, _ int) (CombatOutcome, bool) {
			termCalls++
			return CombatVictory, true
		},
	})
	if err != nil || out != CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v), want CombatVictory", out, err)
	}
	if termCalls != 1 {
		t.Fatalf("expected slow-tick CheckTerminal to fire once after 1.5s without enemy, got %d", termCalls)
	}
}
