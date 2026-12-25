package c3

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestCompassAndRadarMinimapSensors(t *testing.T) {
	lay := DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	compass := NewCompassSensor(lay)
	radar := NewRadarSensor(lay)

	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]

	// Synthesize an East-pointing (90 deg) white camera frustum cone on a dark minimap.
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 28, G: 32, B: 38, A: 255})
		}
	}
	inner := int(lay.Minimap.Frustum.InnerRadiusPx) + 2
	outer := int(lay.Minimap.Frustum.OuterDepthPx) - 2
	for r := inner; r <= outer; r++ {
		for dy := -5; dy <= 5; dy++ {
			frame.SetRGBA(cx+r, cy+dy, color.RGBA{R: 248, G: 248, B: 250, A: 255})
		}
	}
	yaw, conf, ok := compass.ReadYaw(frame, vp)
	if !ok || conf <= 0 || math.Abs(ShortestAngleDiff(yaw, 90.0)) > 12.0 {
		t.Fatalf("CompassSensor expected ~90 deg East yaw, got yaw=%.1f conf=%.2f ok=%v", yaw, conf, ok)
	}

	// Interior red enemy dot = active attacking target (never rim attack alert).
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			frame.SetRGBA(cx+dx, cy+24+dy, color.RGBA{R: 245, G: 30, B: 25, A: 255})
		}
	}
	if rdInner := radar.Read(frame, vp); rdInner.Cue != RadarCueTarget || !rdInner.Attacking {
		t.Fatalf("interior red enemy dot should return attacking RadarCueTarget: %+v", rdInner)
	}

	// Interior orange enemy/boss dot (H in [8..21]) must ALSO yield HasEnemy=true + BearingDeg.
	innerOrange := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			innerOrange.SetRGBA(x, y, color.RGBA{R: 28, G: 32, B: 38, A: 255})
		}
	}
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			innerOrange.SetRGBA(cx+dx, cy+24+dy, color.RGBA{R: 245, G: 115, B: 18, A: 255})
		}
	}
	if rdOrange := radar.Read(innerOrange, vp); rdOrange.Cue != RadarCueTarget || !rdOrange.HasEnemy || math.Abs(ShortestAngleDiff(rdOrange.BearingDeg, 180.0)) > 15.0 {
		t.Fatalf("interior orange boss dot must produce RadarCueTarget + HasEnemy=true + ~180deg bearing, got %+v", rdOrange)
	}

	// Outer-rim RED arc (South 180 deg) = real incoming attack warning (RadarCueAttackAlert).
	rimRed := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rimYellow := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rIn, rOut := int(lay.Minimap.Radar.RimInnerRadiusPx)+1, int(lay.Minimap.Radar.RimOuterRadiusPx)-1
	for r := rIn; r <= rOut; r++ {
		for dx := -10; dx <= 10; dx++ {
			rimRed.SetRGBA(cx+dx, cy+r, color.RGBA{R: 245, G: 30, B: 25, A: 255})
			rimYellow.SetRGBA(cx+dx, cy+r, color.RGBA{R: 250, G: 210, B: 30, A: 255})
		}
	}
	if rd := radar.Read(rimRed, vp); rd.Cue != RadarCueAttackAlert || !rd.Attacking {
		t.Fatalf("outer-rim red arc must trigger RadarCueAttackAlert, got %+v", rd)
	}
	if rd := radar.Read(rimYellow, vp); rd.Cue != RadarCueTarget || !rd.HasDistantEnemy || rd.InMelee || math.Abs(ShortestAngleDiff(rd.BearingDeg, 180.0)) > 15.0 {
		t.Fatalf("outer-rim yellow arc must report distant enemy bearing (~180 deg, never alert), got %+v", rd)
	}
}

func TestShortestAngleDiffAndUnstuckProgression(t *testing.T) {
	cases := []struct {
		from, to, want float64
	}{
		{350, 10, 20},
		{10, 350, -20},
		{0, 180, 180},
		{90, 270, 180},
	}
	for _, tc := range cases {
		got := ShortestAngleDiff(tc.from, tc.to)
		if math.Abs(got-tc.want) > 1e-6 && !(math.Abs(tc.want) == 180 && math.Abs(math.Abs(got)-180) < 1e-6) {
			t.Fatalf("ShortestAngleDiff(%.1f, %.1f) = %.2f, want %.2f", tc.from, tc.to, got, tc.want)
		}
	}

	def := config.Default()
	locoCfg := def.C3.Locomotion
	locoCfg.StuckStreakLimit = 2
	bus := platform.NewInputBus(def.Input, "^UnrealWindow$", "^SilverPalace\\s*$")
	act := NewActuators(bus, def.C3, DefaultLayout())
	unstuck := NewUnstuckSkill(act, locoCfg)

	pt := contract.Point{X: 640, Y: 300}
	if a1, _ := unstuck.ObserveAndRecover(nil, pt); a1 != UnstuckNone {
		t.Fatalf("first observation should initialize baseline without recovery, got %v", a1)
	}
	_, _ = unstuck.ObserveAndRecover(nil, pt)
	a3, _ := unstuck.ObserveAndRecover(nil, pt)
	if a3 == UnstuckNone {
		t.Fatalf("expected UnstuckSkill recovery action after stationary streak >= StuckStreakLimit")
	}
	unstuck.Reset()
	if aReset, _ := unstuck.ObserveAndRecover(nil, contract.Point{X: 700, Y: 300}); aReset != UnstuckNone {
		t.Fatalf("after Reset(), first observation should be UnstuckNone, got %v", aReset)
	}

	if got := adaptiveApproachHoldMs(360, 13, 166, 720); got < 500 {
		t.Fatalf("expected brisk step at 13m, got %dms", got)
	}
	if got := adaptiveApproachHoldMs(360, -1, 130, 720); got > 250 {
		t.Fatalf("expected short close-range nudge when no distance + clamped top ring, got %dms", got)
	}
	excludes := homingHUDExcludes(DefaultLayout(), 1280, 720)
	excludedTopRight := false
	excludedCenter := false
	for _, rc := range excludes {
		if rc.Contains(1248, 17) {
			excludedTopRight = true
		}
		if rc.Contains(834, 166) {
			excludedCenter = true
		}
	}
	if !excludedTopRight || excludedCenter {
		t.Fatalf("homingHUDExcludes wrong: topRight=%v center=%v", excludedTopRight, excludedCenter)
	}
}

func TestStepScreenTracking2D_NoPitchCreepAndAnalyzeSquad(t *testing.T) {
	def := config.Default()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, DefaultLayout())
	servo := NewCameraServo(act, NewCompassSensor(DefaultLayout()), def.C3.Camera, t.TempDir())
	alignedFar, err := servo.StepScreenTracking2D(nil, contract.Point{X: 810, Y: 150}, contract.Point{X: 610, Y: 310}, def.C3.Calibration)
	if err != nil || alignedFar || servo.pitchAccumPx != 0 {
		t.Fatalf("off-center marker (errX=200) must turn in place with zero pitch: aligned=%v pitch=%d err=%v", alignedFar, servo.pitchAccumPx, err)
	}
	alignedClose, err := servo.StepScreenTracking2D(nil, contract.Point{X: 690, Y: 150}, contract.Point{X: 610, Y: 310}, def.C3.Calibration)
	if err != nil || !alignedClose || servo.pitchAccumPx != 0 {
		t.Fatalf("centered marker (errX=80) must return aligned=true with zero pitch: aligned=%v pitch=%d err=%v", alignedClose, servo.pitchAccumPx, err)
	}
	plan := AnalyzeSquad([4]vision.AvatarMatch{
		{CharID: "gratia", Hit: true}, {CharID: "ashley", Hit: true}, {CharID: "tinsley", Hit: true},
	}, map[string]int{"gratia": 20, "ashley": 98, "tinsley": 68})
	if plan.ActiveCharID != "gratia" || plan.MainDPSSlot != 2 || plan.MainDPSCharID != "ashley" {
		t.Fatalf("AnalyzeSquad unexpected: %+v", plan)
	}
}
