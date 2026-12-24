package c3

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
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

	// Simulate Ashley two_stage_stance (12s stance, 10.5s finisher delay):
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
		Mode:            CombatModeSimplifiedAssist,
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
		t.Fatalf("Ashley two_stage_stance ult casts = %v, want [0s, 11s]", ultTimes)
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

	// Verify official live-calibrated Xbox 360 gamepad keymap (simplified vs classic) & control resolution.
	gp := lay.GamepadKeymap
	if gp.SimplifiedCombat.Parry != "LB" || gp.SimplifiedCombat.Dodge != "A" ||
		gp.SimplifiedCombat.Skill != "Y" || gp.SimplifiedCombat.Ult != "RB" ||
		gp.SimplifiedCombat.Execute != "B" || gp.SimplifiedCombat.Attack != "X" {
		t.Fatalf("unexpected simplified_combat gamepad keymap: %+v", gp.SimplifiedCombat)
	}
	if gp.ClassicCombat.Skill != "LT" || gp.ClassicCombat.Parry != "RT" || gp.ClassicCombat.Execute != "B" {
		t.Fatalf("unexpected classic_combat gamepad keymap: %+v", gp.ClassicCombat)
	}
	for _, btn := range []string{gp.SimplifiedCombat.Parry, gp.SimplifiedCombat.Dodge, gp.SimplifiedCombat.Skill, gp.SimplifiedCombat.Ult, gp.SimplifiedCombat.Execute, gp.ClassicCombat.Skill, gp.ClassicCombat.Parry, gp.Party[0], gp.Party[1], gp.Party[2], gp.Party[3]} {
		if _, _, ok := platform.ResolveGamepadControl(btn); !ok {
			t.Fatalf("ResolveGamepadControl(%q) failed", btn)
		}
	}
}
