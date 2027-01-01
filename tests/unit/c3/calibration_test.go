package c3_test

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestYawCalibrationDue(t *testing.T) {
	loc := time.FixedZone("local", 8*60*60)
	measured := time.Date(2026, 12, 28, 23, 50, 0, 0, loc)
	nextDay := measured.Add(20 * time.Minute)
	nextWeek := measured.AddDate(0, 0, 7)
	for _, tc := range []struct {
		policy, session string
		now             time.Time
		want            bool
	}{
		{"startup", "game:1", nextDay, false},
		{"startup", "game:2", measured, true},
		{"daily", "game:1", nextDay, true},
		{"weekly", "game:1", nextDay, false},
		{"weekly", "game:1", nextWeek, true},
		{"once", "game:2", nextWeek, false},
	} {
		if got := c3.YawCalibrationDue(tc.policy, measured, "game:1", tc.session, tc.now); got != tc.want {
			t.Errorf("%s %s: due=%v, want %v", tc.policy, tc.session, got, tc.want)
		}
	}
	if !c3.YawCalibrationDue("once", time.Time{}, "", "game:1", measured) {
		t.Fatal("首次使用应执行标定")
	}
}

func TestMotionCalibratorRebuildsOldProfileInPlace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config", "c3_calibration.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"yaw_deg_per_px":0.045,"calibrated":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mc := c3.NewMotionCalibrator(dir, config.Default().C3.Calibration)
	if mc.Profile().Calibrated || !mc.Profile().YawMeasuredAt.IsZero() {
		t.Fatal("旧标定不应被加载")
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte(`"yaw_measured_at"`)) {
		t.Fatalf("旧标定未在原路径重建: %s, %v", raw, err)
	}
}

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
	mc := c3.NewMotionCalibrator(dir, cfg)

	if math.Abs(mc.Profile().YawDegPerPx-0.0554) > 1e-6 {
		t.Fatalf("默认 YawDegPerPx = %.5f，期望 0.0554", mc.Profile().YawDegPerPx)
	}
	if math.Abs(mc.SpeedFor(c3.MoveWalk)-1.67) > 1e-3 || math.Abs(mc.SpeedFor(c3.MoveMountGallop)-11.6) > 1e-3 {
		t.Fatalf("默认移动速度异常: walk=%.2f gallop=%.2f", mc.SpeedFor(c3.MoveWalk), mc.SpeedFor(c3.MoveMountGallop))
	}

	// 记录 2.0s 跑完 10m（5.0 m/s），按 EWMA（alpha=0.25）平滑更新为 0.75*4.67 + 0.25*5.0。
	mc.RecordLeg(c3.MoveRun, 10.0, 2*time.Second)
	wantRun := 0.75*4.67 + 0.25*5.0
	if math.Abs(mc.SpeedFor(c3.MoveRun)-wantRun) > 0.02 {
		t.Fatalf("EWMA 奔跑速度 = %.4f，期望 %.4f", mc.SpeedFor(c3.MoveRun), wantRun)
	}
	mc.SetYawDegPerPx(0.046)
	mc.SetActiveCharacter("ashley")
	mc.RecordLeg(c3.MoveRun, 11.0, 2*time.Second)
	if err := mc.Save(); err != nil {
		t.Fatalf("Save() 失败: %v", err)
	}

	reloaded := c3.NewMotionCalibrator(dir, cfg)
	if math.Abs(reloaded.Profile().YawDegPerPx-0.046) > 1e-6 {
		t.Fatalf("重载 YawDegPerPx = %.5f，期望 0.046", reloaded.Profile().YawDegPerPx)
	}
	if math.Abs(reloaded.SpeedFor(c3.MoveRun)-wantRun) > 0.02 {
		t.Fatalf("重载全局奔跑速度 = %.4f，期望 %.4f", reloaded.SpeedFor(c3.MoveRun), wantRun)
	}
	reloaded.SetActiveCharacter("ashley")
	if reloaded.SpeedFor(c3.MoveRun) <= wantRun {
		t.Fatalf("重载角色独立奔跑速度 = %.4f，应高于全局速度 %.4f", reloaded.SpeedFor(c3.MoveRun), wantRun)
	}

	// 验证 CameraServo 共享单一 c3_calibration.json，且绝不生成历史遗留的 camera_calibration.json。
	def := config.Default()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, c3.DefaultLayout())
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3.DefaultLayout()), def.C3.Camera, dir)
	if math.Abs(servo.DegPerPx()-0.046) > 1e-6 || !servo.Calibrated() {
		t.Fatalf("CameraServo 未从 c3_calibration.json 加载校准增益: rate=%.5f cal=%v", servo.DegPerPx(), servo.Calibrated())
	}
	if _, statErr := os.Stat(filepath.Join(dir, "config", "camera_calibration.json")); !os.IsNotExist(statErr) {
		t.Fatalf("不得生成已废弃的 camera_calibration.json: %v", statErr)
	}
}

func TestMovementEstimator_StraightRunNotStuck(t *testing.T) {
	cfg := config.Default().C3
	mc := c3.NewMotionCalibrator(t.TempDir(), cfg.Calibration)
	est := c3.NewMovementEstimator(mc, cfg.Locomotion.StuckStreakLimit)

	// 正常直线前跑产生光流与距离递减，即使二维信标居中也不得误判卡死。
	f0 := makeFlowTestFrame(0)
	f1 := makeFlowTestFrame(10)
	f2 := makeFlowTestFrame(20)
	f3 := makeFlowTestFrame(30)

	m1 := est.Observe(f0, f1, 20.0, true, 90.0, c3.MoveRun, 500*time.Millisecond)
	m2 := est.Observe(f1, f2, 17.5, true, 90.0, c3.MoveRun, 500*time.Millisecond)
	m3 := est.Observe(f2, f3, 15.0, true, 90.0, c3.MoveRun, 500*time.Millisecond)
	if m1.Stuck || m2.Stuck || m3.Stuck {
		t.Fatalf("正常前跑被误报卡死: m1=%+v m2=%+v m3=%+v", m1, m2, m3)
	}
	if m2.FlowMag < 3.0 {
		t.Fatalf("运动帧应检出显著光流幅值，实际 %.2f", m2.FlowMag)
	}

	// 模拟真实撞墙停滞：连续多帧画面静止且距离不变，必须触发 Stuck=true。
	var stalled c3.MotionEstimate
	for range cfg.Locomotion.StuckStreakLimit + 1 {
		stalled = est.Observe(f3, vision.CloneRGBA(f3), 15.0, true, 90.0, c3.MoveRun, 500*time.Millisecond)
	}
	if !stalled.Stuck {
		t.Fatalf("真实撞墙停滞应触发 Stuck=true，实际: %+v", stalled)
	}
}

func TestLowSensitivityCalibrationReload(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cal := c3.NewMotionCalibrator(dir, cfg.C3.Calibration)
	cal.SetYawDegPerPx(0.006)
	if err := cal.Save(); err != nil {
		t.Fatal(err)
	}
	act := c3.NewActuators(platform.NewInputBus(cfg.Input, "", ""), cfg.C3, c3.DefaultLayout())
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3.DefaultLayout()), cfg.C3.Camera, dir)
	if !servo.Calibrated() || math.Abs(servo.DegPerPx()-0.006) > 1e-6 {
		t.Fatalf("标定重载错误: %.5f", servo.DegPerPx())
	}
	if got := servo.PxForDeg(6); got != 1000 {
		t.Fatalf("6 度对应 %d 鼠标单位，期望 1000", got)
	}
}

func TestMovementEstimatorRejectsDistanceJump(t *testing.T) {
	cfg := config.Default().C3
	cal := c3.NewMotionCalibrator(t.TempDir(), cfg.Calibration)
	est := c3.NewMovementEstimator(cal, 3)
	base := cal.SpeedFor(c3.MoveRun)
	est.Observe(nil, nil, 20, true, math.NaN(), c3.MoveRun, 0)
	jump := est.Observe(nil, nil, 3, true, math.NaN(), c3.MoveRun, time.Second)
	if jump.HasDist || cal.SpeedFor(c3.MoveRun) != base {
		t.Fatalf("异常距离影响状态或速度: %+v", jump)
	}
}

func TestCompassSensor_DualMinimapCenter(t *testing.T) {
	lay := c3.DefaultLayout()
	if lay.Minimap.Center != [2]int{127, 95} {
		t.Fatalf("Minimap.Center = %v，期望 [127 95]", lay.Minimap.Center)
	}
	if lay.Minimap.CenterFor(false) != [2]int{127, 95} || lay.Minimap.CenterFor(true) != [2]int{127, 95} {
		t.Fatalf("CenterFor 不一致: ow=%v arena=%v", lay.Minimap.CenterFor(false), lay.Minimap.CenterFor(true))
	}

	vp := platform.NewViewport(config.Default().Viewport)
	compass := c3.NewCompassSensor(lay)

	paintCone := func(cx, cy int) *image.RGBA {
		frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for y := range 720 {
			for x := range 1280 {
				frame.SetRGBA(x, y, color.RGBA{R: 30, G: 34, B: 40, A: 255})
			}
		}
		for r := 8; r <= 18; r++ {
			for dx := -4; dx <= 4; dx++ {
				// 正北方向（0 度）视野扇形。
				frame.SetRGBA(cx+dx, cy-r, color.RGBA{R: 235, G: 238, B: 242, A: 255})
			}
		}
		return frame
	}

	owFrame := paintCone(127, 95)
	yawOW, _, okOW := compass.ReadYawMode(owFrame, vp, false)
	if !okOW || math.Abs(c3.ShortestAngleDiff(yawOW, 0)) > 15 {
		t.Fatalf("大世界小地图偏航读取失败: yaw=%.1f ok=%v", yawOW, okOW)
	}

	arFrame := paintCone(127, 95)
	yawAR, _, okAR := compass.ReadYawMode(arFrame, vp, true)
	if !okAR || math.Abs(c3.ShortestAngleDiff(yawAR, 0)) > 15 {
		t.Fatalf("副本小地图偏航读取失败: yaw=%.1f ok=%v", yawAR, okAR)
	}
}

func TestCameraServo_FOVNormalizedAndPitchClamp(t *testing.T) {
	def := config.Default()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, c3.DefaultLayout())
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3.DefaultLayout()), def.C3.Camera, t.TempDir())

	if math.Abs(servo.DegPerPx()-0.0554) > 1e-6 {
		t.Fatalf("默认伺服 DegPerPx = %.5f，期望 0.0554", servo.DegPerPx())
	}
	// 验证针孔模型下鼠标水平位移与 DegPerPx 成反比，且近距离越肩瞄准点向左偏移。
	dxDefault := servo.ComputeDeltaXFromDeg(18.0)
	servo.SetDegPerPx(0.1108)
	dxHalf := servo.ComputeDeltaXFromDeg(18.0)
	if dxDefault <= dxHalf {
		t.Fatalf("更小的 degPerPx 应输出更大的鼠标水平增量: default=%d half=%d", dxDefault, dxHalf)
	}
	if aimClose := servo.OverShoulderAimX(1280, 720, 3.0); aimClose >= 600 || aimClose <= 480 {
		t.Fatalf("OverShoulderAimX(3.0m) = %.1f，期望落在 (480,600) 左侧偏移区", aimClose)
	}

	// 验证非对称俯仰限幅（下俯上限 +1500 / 上仰上限 -2000）。
	if dy := c3.ClampPitchDelta(1400, 500, def.C3.Camera.ServoMaxStepDx, def.C3.Calibration); dy != 100 {
		t.Fatalf("下俯限幅 = %d，期望 100", dy)
	}
	if dy := c3.ClampPitchDelta(-1900, -400, def.C3.Camera.ServoMaxStepDx, def.C3.Calibration); dy != -100 {
		t.Fatalf("上仰限幅 = %d，期望 -100", dy)
	}
}

func TestEngageCombatSkill_BehindEnemyOpeningStrike(t *testing.T) {
	def := config.Default()
	lay := c3.DefaultLayout()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, lay)
	compass := c3.NewCompassSensor(lay)
	servo := c3.NewCameraServo(act, compass, def.C3.Camera, t.TempDir())
	radar := c3.NewRadarSensor(lay)

	// 模拟第 0 帧大世界待机无战斗 HUD，第 1 帧起手攻击后出现血条与小队轮盘。
	idleFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	combatFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	paintTestSquadWheel(combatFrame)
	for y := 668; y < 674; y++ {
		for x := 524; x < 756; x++ {
			combatFrame.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}

	var actions []string
	captures := 0
	skill := c3.NewEngageCombatSkill(nil, act, servo, radar, def.C3)
	skill.SetHooks(c3.EngageHooks{
		Capture: func() (*image.RGBA, error) {
			captures++
			if captures <= 1 {
				return idleFrame, nil
			}
			return combatFrame, nil
		},
		LockOn:  func() error { actions = append(actions, "lock"); return nil },
		StepFwd: func(_ int) error { actions = append(actions, "fwd"); return nil },
		Attack:  func(_ int) error { actions = append(actions, "attack"); return nil },
		Sleep:   func(_ time.Duration) error { return nil },
	})

	res := skill.Engage(nil, c3.EngageOptions{OpeningStrikes: 2, ArenaMinimap: true})
	if !res.Engaged || !res.AggroVerified {
		t.Fatalf("起手宣战后应确认进入仇恨态，实际: %+v (actions=%v)", res, actions)
	}
	if len(actions) < 3 || actions[0] != "lock" {
		t.Fatalf("期望执行锁敌 + 前冲 + 普攻序列，实际: %v", actions)
	}
}
