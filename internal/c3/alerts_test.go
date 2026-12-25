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

type stubAudioTap struct {
	sr  int
	pcm []float32
}

func (s *stubAudioTap) SampleRate() int { return s.sr }

func (s *stubAudioTap) SnapshotRecent(dst []float32) (int, int64) {
	n := min(len(dst), len(s.pcm))
	copy(dst[:n], s.pcm[len(s.pcm)-n:])
	return n, int64(len(s.pcm))
}

func makeCombatCanvas() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			img.SetRGBA(x, y, color.RGBA{R: 28, G: 32, B: 42, A: 255})
		}
	}
	// 绘制正常血条与左下暗圆盘
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	return img
}

func paintCrossFlash(img *image.RGBA, cx, cy int, halo color.RGBA) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	// 水平光束 + 光晕
	for x := w / 20; x < w*19/20; x++ {
		for dy := -12; dy <= 12; dy++ {
			y := cy + dy
			if y < 0 || y >= h {
				continue
			}
			if dy >= -2 && dy <= 2 {
				img.SetRGBA(x, y, color.RGBA{R: 252, G: 250, B: 245, A: 255})
			} else {
				img.SetRGBA(x, y, halo)
			}
		}
	}
	// 垂直光束 + 光晕
	for y := h / 20; y < h*19/20; y++ {
		for dx := -12; dx <= 12; dx++ {
			x := cx + dx
			if x < 0 || x >= w {
				continue
			}
			if dx >= -2 && dx <= 2 {
				img.SetRGBA(x, y, color.RGBA{R: 252, G: 250, B: 245, A: 255})
			} else {
				img.SetRGBA(x, y, halo)
			}
		}
	}
}

func TestDetectOrthogonalCrossFlash_GoldRedAndNegativeSlash(t *testing.T) {
	// 1. 全屏正交金光十字 -> FlashGoldParry
	goldImg := makeCombatCanvas()
	paintCrossFlash(goldImg, 675, 270, color.RGBA{R: 245, G: 195, B: 55, A: 255})
	detG := DetectOrthogonalCrossFlash(goldImg)
	if detG.Kind != FlashGoldParry || detG.HCov < 0.80 || detG.VCov < 0.70 {
		t.Fatalf("gold cross flash = %+v, want FlashGoldParry", detG)
	}

	// 2. 全屏正交红光十字 -> FlashRedDodge
	redImg := makeCombatCanvas()
	paintCrossFlash(redImg, 640, 340, color.RGBA{R: 240, G: 35, B: 30, A: 255})
	detR := DetectOrthogonalCrossFlash(redImg)
	if detR.Kind != FlashRedDodge || detR.HCov < 0.80 || detR.VCov < 0.70 {
		t.Fatalf("red cross flash = %+v, want FlashRedDodge", detR)
	}

	// 3. 仅有水平剑气红光（模拟厄什栗自身暴击斩击 f_0204，无纵向贯穿光束）-> 必须判为 FlashNone
	slashImg := makeCombatCanvas()
	for x := 80; x < 1200; x++ {
		for dy := -8; dy <= 8; dy++ {
			slashImg.SetRGBA(x, 380+dy, color.RGBA{R: 248, G: 85, B: 70, A: 255})
		}
	}
	if detS := DetectOrthogonalCrossFlash(slashImg); detS.Kind != FlashNone {
		t.Fatalf("horizontal-only player slash must not trigger cross-flash, got %+v", detS)
	}
}

func TestCombatHUDSensor_RejectsFullScreenUltFireCutscene(t *testing.T) {
	hud := NewCombatHUDSensor(DefaultLayout())
	vp := platform.NewViewport(config.Default().Viewport)

	// 模拟厄什栗大招过场全屏橙金火光（左下轮盘与血条均被过场特效覆盖）
	ultCutscene := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			ultCutscene.SetRGBA(x, y, color.RGBA{R: 245, G: 175, B: 110, A: 255})
		}
	}
	if hud.HasRadialWheel(ultCutscene, vp) {
		t.Fatal("full-screen bright fire cutscene must report HasRadialWheel=false")
	}
	if hud.InCombatHUD(ultCutscene, vp) {
		t.Fatal("full-screen bright fire Ult cutscene must NOT report InCombatHUD=true")
	}
}

func TestAnalyzeAudioChimePCM_DetectsSilverPalaceChimeAndRejectsBroadbandNoise(t *testing.T) {
	const sr = 48000
	const totalSamples = sr * 45 / 100 // 450ms

	// 1. 背景平稳低噪 + 末段 30ms 9.0kHz 金属预警清脆正弦波
	chimePCM := make([]float32, totalSamples)
	for i := range totalSamples {
		tSec := float64(i) / float64(sr)
		// 低频战斗底噪
		val := 0.015 * math.Sin(2*math.Pi*450*tSec)
		if i >= totalSamples-sr*30/1000 {
			val += 0.08 * math.Sin(2*math.Pi*8600*tSec)
			val += 0.06 * math.Sin(2*math.Pi*9400*tSec)
		}
		chimePCM[i] = float32(val)
	}
	det := AnalyzeAudioChimePCM(chimePCM, sr)
	if !det.Triggered || det.JumpRatio < 45.0 || det.Purity < 0.45 {
		t.Fatalf("expected Silver Palace 8.6-9.4kHz chime trigger, got %+v", det)
	}

	// 2. 中低频宽带爆炸冲击（1.5kHz–2.5kHz 能量远高于 8-10kHz）-> 纯度不足，禁止误报
	boomPCM := make([]float32, totalSamples)
	for i := range totalSamples {
		tSec := float64(i) / float64(sr)
		val := 0.01 * math.Sin(2*math.Pi*400*tSec)
		if i >= totalSamples-sr*30/1000 {
			val += 0.35 * math.Sin(2*math.Pi*1200*tSec)
			val += 0.30 * math.Sin(2*math.Pi*2000*tSec)
			val += 0.015 * math.Sin(2*math.Pi*8600*tSec)
		}
		boomPCM[i] = float32(val)
	}
	if detB := AnalyzeAudioChimePCM(boomPCM, sr); detB.Triggered {
		t.Fatalf("broadband low/mid explosion must not trigger high-purity chime alert, got %+v", detB)
	}
}

func TestCombatKernel_BattleAlertPriority_RedDodgeAndGoldParryArming(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)

	normalFrame := makeCombatCanvas()
	redCrossFrame := makeCombatCanvas()
	paintCrossFlash(redCrossFrame, 640, 320, color.RGBA{R: 240, G: 35, B: 30, A: 255})
	goldCrossFrame := makeCombatCanvas()
	paintCrossFlash(goldCrossFrame, 675, 270, color.RGBA{R: 245, G: 195, B: 55, A: 255})

	// 场景 A: 十字红光立即闪避 + 十字金光先进入 armed_wait（不普攻）并在 280ms 后主动化解。
	base := time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)
	times := []time.Duration{
		0,                       // tick 0: redCross -> immediate dodge!
		100 * time.Millisecond,  // tick 1: counter attack
		800 * time.Millisecond,  // tick 2: goldCross -> AlertArmedWait (NO attack!)
		1080 * time.Millisecond, // tick 3: +280ms -> AlertParryNow -> proactive parry!
	}
	frames := []*image.RGBA{redCrossFrame, normalFrame, goldCrossFrame, normalFrame}
	idx := 0
	var events []string
	k := NewCombatKernel(act, NewQTESensor(nil, lay), NewRadarSensor(lay), nil, def.C3.Combat)
	k.nowFn = func() time.Time { return base.Add(times[min(max(idx-1, 0), len(times)-1)]) }
	k.captureFn = func() (*image.RGBA, error) {
		f := frames[min(idx, len(frames)-1)]
		idx++
		return f, nil
	}
	k.qteFn = func(_ *image.RGBA) QTEKind { return QTENone }
	k.dodgeFn = func() error { events = append(events, "dodge"); return nil }
	k.parryFn = func() error { events = append(events, "parry"); return nil }
	k.attackFn = func(_ int) error { events = append(events, "attack"); return nil }
	k.sleepFn = func(_ time.Duration) error { return nil }

	out, err := k.Run(nil, CombatKernelConfig{
		Timeout:      2 * time.Second,
		Mode:         CombatModeSimplifiedAssist,
		ArenaMinimap: true,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			return CombatVictory, tick >= len(frames)
		},
	})
	if err != nil || out != CombatVictory {
		t.Fatalf("CombatKernel.Run = (%q, %v), want victory (events=%v)", out, err, events)
	}
	want := []string{"dodge", "attack", "parry"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events[%d] = %q, want %q (all=%v)", i, events[i], want[i], events)
		}
	}

	// 场景 B: 纯声学 9kHz 预警进入短暂 armed_wait 后被 QTEParry 截获，绝不二次补按化解。
	const sr = 48000
	chimePCM := make([]float32, sr*45/100)
	for i := range chimePCM {
		tSec := float64(i) / float64(sr)
		val := 0.01 * math.Sin(2*math.Pi*400*tSec)
		if i >= len(chimePCM)-sr*30/1000 {
			val += 0.09 * math.Sin(2*math.Pi*9000*tSec)
		}
		chimePCM[i] = float32(val)
	}
	tap := &stubAudioTap{sr: sr, pcm: chimePCM}
	var parries, attacks int
	tk := 0
	k2 := NewCombatKernel(act, NewQTESensor(nil, lay), NewRadarSensor(lay), nil, def.C3.Combat)
	k2.nowFn = func() time.Time { return base.Add(time.Duration(tk*50) * time.Millisecond) }
	k2.captureFn = func() (*image.RGBA, error) { tk++; return normalFrame, nil }
	k2.qteFn = func(_ *image.RGBA) QTEKind {
		if tk == 2 {
			return QTEParry
		}
		return QTENone
	}
	k2.parryFn = func() error { parries++; return nil }
	k2.attackFn = func(_ int) error { attacks++; return nil }
	k2.sleepFn = func(_ time.Duration) error { return nil }
	_, _ = k2.Run(nil, CombatKernelConfig{
		Timeout:  time.Second,
		Mode:     CombatModeSimplifiedAssist,
		AudioTap: tap,
		CheckTerminal: func(_ *image.RGBA, tick int) (CombatOutcome, bool) {
			return CombatVictory, tick >= 3
		},
	})
	if parries != 1 {
		t.Fatalf("audio chime + QTEParry must trigger exactly 1 parry, got %d (attacks=%d)", parries, attacks)
	}
}
