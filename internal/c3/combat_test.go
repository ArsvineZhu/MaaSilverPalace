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
