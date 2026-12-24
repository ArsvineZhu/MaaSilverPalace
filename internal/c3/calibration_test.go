package c3

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func makeFlowTestFrame(shiftY int) *image.RGBA {
	const w, h = 640, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := y - shiftY
		for x := range w {
			sx := x
			v := 128.0 +
				45.0*math.Sin(float64(sx)*0.09+float64(sy)*0.06) +
				35.0*math.Cos(float64(sx)*0.05-float64(sy)*0.11)
			if ((sx+400)/16+(sy+400)/16)%2 == 0 {
				v += 20
			} else {
				v -= 20
			}
			u := uint8(min(max(int(math.Round(v)), 0), 255))
			img.SetRGBA(x, y, color.RGBA{R: u, G: u, B: u, A: 255})
		}
	}
	return img
}

func TestMotionCalibrator_PersistenceAndEWMA(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default().C3.Calibration
	mc := NewMotionCalibrator(dir, cfg)

	if math.Abs(mc.Profile().YawDegPerPx-0.0554) > 1e-6 {
		t.Fatalf("default YawDegPerPx = %.5f, want 0.0554", mc.Profile().YawDegPerPx)
	}
	if math.Abs(mc.SpeedFor(MoveWalk)-1.67) > 1e-3 || math.Abs(mc.SpeedFor(MoveMountGallop)-11.6) > 1e-3 {
		t.Fatalf("unexpected default speeds: walk=%.2f gallop=%.2f", mc.SpeedFor(MoveWalk), mc.SpeedFor(MoveMountGallop))
	}

	// Record a 10m run in 2.0s => 5.0 m/s; EWMA (alpha=0.25): 0.75*4.67 + 0.25*5.0 = 4.7525
	mc.RecordLeg(MoveRun, 10.0, 2*time.Second)
	wantRun := 0.75*4.67 + 0.25*5.0
	if math.Abs(mc.SpeedFor(MoveRun)-wantRun) > 0.02 {
		t.Fatalf("EWMA run speed = %.4f, want %.4f", mc.SpeedFor(MoveRun), wantRun)
	}
	mc.SetYawDegPerPx(0.046)
	mc.SetActiveCharacter("ashley")
	mc.RecordLeg(MoveRun, 11.0, 2*time.Second)
	if err := mc.Save(); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	reloaded := NewMotionCalibrator(dir, cfg)
	if math.Abs(reloaded.Profile().YawDegPerPx-0.046) > 1e-6 {
		t.Fatalf("reloaded YawDegPerPx = %.5f, want 0.046", reloaded.Profile().YawDegPerPx)
	}
	if math.Abs(reloaded.SpeedFor(MoveRun)-wantRun) > 0.02 {
		t.Fatalf("reloaded run speed = %.4f, want %.4f", reloaded.SpeedFor(MoveRun), wantRun)
	}
	reloaded.SetActiveCharacter("ashley")
	if reloaded.SpeedFor(MoveRun) <= wantRun {
		t.Fatalf("reloaded per-char run speed = %.4f, want > global %.4f", reloaded.SpeedFor(MoveRun), wantRun)
	}
}

func TestMovementEstimator_StraightRunNotStuck(t *testing.T) {
	cfg := config.Default().C3
	mc := NewMotionCalibrator(t.TempDir(), cfg.Calibration)
	est := NewMovementEstimator(mc, cfg.Locomotion.StuckStreakLimit)

	// Review Focus #3: clean forward run produces optical flow + shrinking distance;
	// even if 2D marker stays dead-center, Stuck must stay false.
	f0 := makeFlowTestFrame(0)
	f1 := makeFlowTestFrame(10)
	f2 := makeFlowTestFrame(20)
	f3 := makeFlowTestFrame(30)

	m1 := est.Observe(f0, f1, 20.0, true, 90.0, MoveRun, 500*time.Millisecond)
	m2 := est.Observe(f1, f2, 17.5, true, 90.0, MoveRun, 500*time.Millisecond)
	m3 := est.Observe(f2, f3, 15.0, true, 90.0, MoveRun, 500*time.Millisecond)
	if m1.Stuck || m2.Stuck || m3.Stuck {
		t.Fatalf("clean forward run falsely flagged stuck: m1=%+v m2=%+v m3=%+v", m1, m2, m3)
	}
	if m2.FlowMag < 3.0 {
		t.Fatalf("expected strong optical flow magnitude on moving frame, got %.2f", m2.FlowMag)
	}

	// Now simulate a true wall stall: identical frames + unchanged distance for StuckStreakLimit ticks.
	var stalled MotionEstimate
	for range cfg.Locomotion.StuckStreakLimit + 1 {
		stalled = est.Observe(f3, CloneRGBAForTest(f3), 15.0, true, 90.0, MoveRun, 500*time.Millisecond)
	}
	if !stalled.Stuck {
		t.Fatalf("expected true wall stall to trigger Stuck=true, got %+v", stalled)
	}
}

func CloneRGBAForTest(src *image.RGBA) *image.RGBA {
	return vision.CloneRGBA(src)
}

func TestCompassSensor_DualMinimapCenter(t *testing.T) {
	lay := DefaultLayout()
	if lay.Minimap.OverworldCenter != [2]int{127, 95} {
		t.Fatalf("OverworldCenter = %v, want [127 95]", lay.Minimap.OverworldCenter)
	}
	if lay.Minimap.ArenaCenter != [2]int{127, 95} {
		t.Fatalf("ArenaCenter = %v, want [127 95]", lay.Minimap.ArenaCenter)
	}

	vp := platform.NewViewport(config.Default().Viewport)
	compass := NewCompassSensor(lay)

	paintCone := func(cx, cy int) *image.RGBA {
		frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for y := range 720 {
			for x := range 1280 {
				frame.SetRGBA(x, y, color.RGBA{R: 30, G: 34, B: 40, A: 255})
			}
		}
		for r := 8; r <= 18; r++ {
			for dx := -4; dx <= 4; dx++ {
				// North-pointing cone (0 deg)
				frame.SetRGBA(cx+dx, cy-r, color.RGBA{R: 235, G: 238, B: 242, A: 255})
			}
		}
		return frame
	}

	owFrame := paintCone(127, 95)
	yawOW, _, okOW := compass.ReadYawMode(owFrame, vp, false)
	if !okOW || math.Abs(ShortestAngleDiff(yawOW, 0)) > 15 {
		t.Fatalf("overworld center compass failed: yaw=%.1f ok=%v", yawOW, okOW)
	}

	arFrame := paintCone(127, 95)
	yawAR, _, okAR := compass.ReadYawMode(arFrame, vp, true)
	if !okAR || math.Abs(ShortestAngleDiff(yawAR, 0)) > 15 {
		t.Fatalf("arena center compass failed: yaw=%.1f ok=%v", yawAR, okAR)
	}
}

func TestCameraServo_FOVNormalizedAndPitchClamp(t *testing.T) {
	def := config.Default()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, DefaultLayout())
	servo := NewCameraServo(act, NewCompassSensor(DefaultLayout()), def.C3.Camera, t.TempDir())

	if math.Abs(servo.DegPerPx()-0.0554) > 1e-6 {
		t.Fatalf("default servo DegPerPx = %.5f, want 0.0554", servo.DegPerPx())
	}
	// Verify pinhole delta scales inversely with DegPerPx and OverShoulderAimX shifts left at close range.
	dxDefault := servo.computeDeltaXFromDeg(18.0)
	servo.degPerPx = 0.1108
	dxHalf := servo.computeDeltaXFromDeg(18.0)
	if dxDefault <= dxHalf {
		t.Fatalf("expected smaller degPerPx to command larger mouse dx: default=%d half=%d", dxDefault, dxHalf)
	}
	if aimClose := servo.OverShoulderAimX(1280, 720, 3.0); aimClose >= 600 || aimClose <= 480 {
		t.Fatalf("OverShoulderAimX(3.0m) = %.1f, want left-shifted in (480,600)", aimClose)
	}
	// Verify GazeAssisted8Chord keeps gaze offset <= 22.5 deg and BeliefFilter6D tracks yaw.
	_, chord, off := GazeAssisted8Chord(20.0, 0.0)
	if len(chord) == 0 || math.Abs(off) > 22.51 {
		t.Fatalf("GazeAssisted8Chord(20,0) = chord=%v off=%.2f, want |off|<=22.5", chord, off)
	}
	bf := NewBeliefFilter6D()
	bf.UpdateCameraYaw(120.0, 6.0)
	bf.Predict(100*time.Millisecond, 0, 0, 15.0, 0)
	if math.Abs(ShortestAngleDiff(bf.State.YawCamDeg, 135.0)) > 1.0 {
		t.Fatalf("BeliefFilter6D yaw = %.2f, want 135.0", bf.State.YawCamDeg)
	}

	// Verify asymmetric pitch clamping (+1500 down / -2000 up).
	servo.pitchAccumPx = 1400
	if dy := servo.clampPitchStep(500, def.C3.Calibration); dy != 100 {
		t.Fatalf("downward pitch clamp = %d, want 100", dy)
	}
	servo.pitchAccumPx = -1900
	if dy := servo.clampPitchStep(-400, def.C3.Calibration); dy != -100 {
		t.Fatalf("upward pitch clamp = %d, want -100", dy)
	}
}

func TestEngageCombatSkill_BehindEnemyOpeningStrike(t *testing.T) {
	def := config.Default()
	lay := DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := NewActuators(bus, def.C3, lay)
	compass := NewCompassSensor(lay)
	servo := NewCameraServo(act, compass, def.C3.Camera, t.TempDir())
	radar := NewRadarSensor(lay)

	// Simulate frame 0 (world idle, no combat HUD) -> frame 1 (after opening strike, HP bar appears).
	idleFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	combatFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}

	var actions []string
	captures := 0
	skill := NewEngageCombatSkill(nil, act, servo, radar, def.C3)
	skill.captureFn = func() (*image.RGBA, error) {
		captures++
		if captures <= 1 {
			return idleFrame, nil
		}
		return combatFrame, nil
	}
	skill.lockOnFn = func() error { actions = append(actions, "lock"); return nil }
	skill.stepFwdFn = func(ms int) error { actions = append(actions, "fwd"); return nil }
	skill.attackFn = func(ms int) error { actions = append(actions, "attack"); return nil }
	skill.sleepFn = func(_ time.Duration) error { return nil }

	res := skill.Engage(nil, EngageOptions{OpeningStrikes: 2, ArenaMinimap: true})
	if !res.Engaged || !res.AggroVerified {
		t.Fatalf("expected Engage to verify aggro after opening strikes, got %+v (actions=%v)", res, actions)
	}
	if len(actions) < 3 || actions[0] != "lock" {
		t.Fatalf("expected lock-on + lunge + LMB opening strike sequence, got %v", actions)
	}
}
