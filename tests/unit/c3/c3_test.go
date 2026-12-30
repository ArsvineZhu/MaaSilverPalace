package c3_test

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestCompassAndRadarMinimapSensors(t *testing.T) {
	lay := c3.DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	compass := c3.NewCompassSensor(lay)
	radar := c3.NewRadarSensor(lay)

	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]

	// 在深色小地图上合成指向正东（90 度）的白色相机视野扇形。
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
	if !ok || conf <= 0 || math.Abs(c3.ShortestAngleDiff(yaw, 90.0)) > 12.0 {
		t.Fatalf("CompassSensor 期望约 90 度正东偏航角，实际 yaw=%.1f conf=%.2f ok=%v", yaw, conf, ok)
	}

	// 内圈红点表示正在攻击的敌方目标（不是外环受击预警）。
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			frame.SetRGBA(cx+dx, cy+24+dy, color.RGBA{R: 245, G: 30, B: 25, A: 255})
		}
	}
	if rdInner := radar.ReadMode(frame, vp, true); rdInner.Cue != c3.RadarCueTarget || !rdInner.Attacking {
		t.Fatalf("内圈红色敌方圆点应返回攻击中 RadarCueTarget，实际: %+v", rdInner)
	}

	// 内圈橙色精英/首领点（H 在 [8..21]）同样应报告 HasEnemy=true 与正确方位角。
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
	if rdOrange := radar.ReadMode(innerOrange, vp, true); rdOrange.Cue != c3.RadarCueTarget || !rdOrange.HasEnemy || math.Abs(c3.ShortestAngleDiff(rdOrange.BearingDeg, 180.0)) > 15.0 {
		t.Fatalf("内圈橙色首领点应返回 RadarCueTarget + HasEnemy=true + 约 180 度方位角，实际: %+v", rdOrange)
	}

	// 外环正南（180 度）红色弧段表示真实来袭预警，黄色弧段表示远距敌人方位。
	rimRed := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rimYellow := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	rIn, rOut := int(lay.Minimap.Radar.RimInnerRadiusPx)+1, int(lay.Minimap.Radar.RimOuterRadiusPx)-1
	for r := rIn; r <= rOut; r++ {
		for dx := -10; dx <= 10; dx++ {
			rimRed.SetRGBA(cx+dx, cy+r, color.RGBA{R: 245, G: 30, B: 25, A: 255})
			rimYellow.SetRGBA(cx+dx, cy+r, color.RGBA{R: 250, G: 210, B: 30, A: 255})
		}
	}
	if rd := radar.ReadMode(rimRed, vp, true); rd.Cue != c3.RadarCueAttackAlert || !rd.Attacking {
		t.Fatalf("外环红弧应触发 RadarCueAttackAlert，实际: %+v", rd)
	}
	if rd := radar.ReadMode(rimYellow, vp, true); rd.Cue != c3.RadarCueTarget || !rd.HasDistantEnemy || rd.InMelee || math.Abs(c3.ShortestAngleDiff(rd.BearingDeg, 180.0)) > 15.0 {
		t.Fatalf("外环黄弧应报告约 180 度远距敌人方位（不得误报预警），实际: %+v", rd)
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
		got := c3.ShortestAngleDiff(tc.from, tc.to)
		if math.Abs(got-tc.want) > 1e-6 && !(math.Abs(tc.want) == 180 && math.Abs(math.Abs(got)-180) < 1e-6) {
			t.Fatalf("ShortestAngleDiff(%.1f, %.1f) = %.2f，期望 %.2f", tc.from, tc.to, got, tc.want)
		}
	}

	def := config.Default()
	locoCfg := def.C3.Locomotion
	locoCfg.StuckStreakLimit = 2
	bus := platform.NewInputBus(def.Input, "^UnrealWindow$", "^SilverPalace\\s*$")
	act := c3.NewActuators(bus, def.C3, c3.DefaultLayout())
	unstuck := c3.NewUnstuckSkill(act, locoCfg)

	pt := contract.Point{X: 640, Y: 300}
	if a1, _ := unstuck.ObserveAndRecoverMode(nil, pt, false); a1 != c3.UnstuckNone {
		t.Fatalf("首次观测应仅初始化基线，实际动作: %v", a1)
	}
	_, _ = unstuck.ObserveAndRecoverMode(nil, pt, false)
	a3, _ := unstuck.ObserveAndRecoverMode(nil, pt, false)
	if a3 == c3.UnstuckNone {
		t.Fatalf("连续静止达到 StuckStreakLimit 后应触发脱困动作")
	}
	unstuck.Reset()
	if aReset, _ := unstuck.ObserveAndRecoverMode(nil, contract.Point{X: 700, Y: 300}, false); aReset != c3.UnstuckNone {
		t.Fatalf("Reset 后首次观测应返回 UnstuckNone，实际: %v", aReset)
	}

	if got := c3.AdaptiveApproachHoldMs(360, 13, 166, 720); got < 500 {
		t.Fatalf("13 米距离应输出较长前进脉冲，实际 %dms", got)
	}
	if got := c3.AdaptiveApproachHoldMs(360, -1, 130, 720); got > 250 {
		t.Fatalf("无距离读数且贴近顶环时应输出短微调脉冲，实际 %dms", got)
	}
	excludes := c3.HomingHUDExcludes(c3.DefaultLayout(), 1280, 720)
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
		t.Fatalf("HomingHUDExcludes 屏蔽区域异常: topRight=%v center=%v", excludedTopRight, excludedCenter)
	}
}

func TestStepScreenTrackingWithDist_NoPitchCreepAndAnalyzeSquad(t *testing.T) {
	def := config.Default()
	bus := platform.NewInputBus(def.Input, "", "")
	act := c3.NewActuators(bus, def.C3, c3.DefaultLayout())
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3.DefaultLayout()), def.C3.Camera, t.TempDir())
	alignedFar, err := servo.StepScreenTrackingWithDist(nil, contract.Point{X: 810, Y: 150}, contract.Point{X: 610, Y: 310}, -1, false, time.Time{}, def.C3.Calibration)
	if err != nil || alignedFar || servo.PitchAccumPx() != 0 {
		t.Fatalf("偏离中心的信标（errX=200）应原地水平转向且俯仰累计为 0: aligned=%v pitch=%d err=%v", alignedFar, servo.PitchAccumPx(), err)
	}
	alignedClose, err := servo.StepScreenTrackingWithDist(nil, contract.Point{X: 690, Y: 150}, contract.Point{X: 610, Y: 310}, -1, false, time.Time{}, def.C3.Calibration)
	if err != nil || alignedClose || servo.PitchAccumPx() != 0 {
		t.Fatalf("偏离中心 80 像素时应继续转向: aligned=%v pitch=%d err=%v", alignedClose, servo.PitchAccumPx(), err)
	}
	alignedClose, err = servo.StepScreenTrackingWithDist(nil, contract.Point{X: 618, Y: 150}, contract.Point{X: 610, Y: 310}, -1, false, time.Time{}, def.C3.Calibration)
	if err != nil || !alignedClose || servo.PitchAccumPx() != 0 {
		t.Fatalf("居中的信标应返回 aligned=true 且俯仰累计为 0: aligned=%v pitch=%d err=%v", alignedClose, servo.PitchAccumPx(), err)
	}
	plan := c3.AnalyzeSquad([4]vision.AvatarMatch{
		{CharID: "gratia", Hit: true}, {CharID: "ashley", Hit: true}, {CharID: "tinsley", Hit: true},
	}, map[string]int{"gratia": 20, "ashley": 98, "tinsley": 68})
	if plan.ActiveCharID != "gratia" || plan.MainDPSSlot != 2 || plan.MainDPSCharID != "ashley" {
		t.Fatalf("AnalyzeSquad 结果异常: %+v", plan)
	}
}

func TestRadarSensor_ZeroAllocReuseAndCompassReadYawSingleDecode(t *testing.T) {
	lay := c3.DefaultLayout()
	vp := platform.NewViewport(config.Default().Viewport)
	radar := c3.NewRadarSensor(lay)
	cx, cy := lay.Minimap.Center[0], lay.Minimap.Center[1]

	// 合成含内圈黄点的图像，确保每次 ReadMode 均走连通域复用缓冲路径。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 28, G: 32, B: 38, A: 255})
		}
	}
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			frame.SetRGBA(cx+dx, cy+24+dy, color.RGBA{R: 245, G: 205, B: 30, A: 255})
		}
	}

	// 预热工作区缓冲后，验证稳态 ReadMode 实现 0 堆分配。
	var vpIface interface {
		MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
	} = vp
	first := radar.ReadMode(frame, vpIface, true)
	if first.Cue != c3.RadarCueTarget || !first.HasEnemy {
		t.Fatalf("首次 RadarReading 异常: %+v", first)
	}
	allocs := testing.AllocsPerRun(50, func() {
		rd := radar.ReadMode(frame, vpIface, true)
		if rd.Cue != c3.RadarCueTarget || !rd.HasEnemy {
			t.Fatalf("稳态 RadarReading 异常: %+v", rd)
		}
	})
	if allocs != 0 {
		t.Fatalf("RadarSensor.ReadMode 每次调用分配 %.1f 次内存，期望 0", allocs)
	}

	// 验证 CompassSensor.ReadYaw 在未检出扇形退回兜底时仍只调用一次 Decode。
	compass := c3.NewCompassSensor(lay)
	dartFrame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			dartFrame.SetRGBA(x, y, color.RGBA{R: 20, G: 22, B: 26, A: 255})
		}
	}
	ocx, ocy := lay.Minimap.Center[0], lay.Minimap.Center[1]
	for dy := -10; dy <= 5; dy++ {
		for dx := -7; dx <= 7; dx++ {
			fwd := float64(-dy)
			lat := math.Abs(float64(dx))
			if fwd >= -4.5 && fwd <= 10.0 && lat <= (10.5-fwd)*0.48 && !(fwd < -1.0 && lat < (-fwd)*0.85) {
				dartFrame.SetRGBA(ocx+dx, ocy+dy, color.RGBA{R: 248, G: 248, B: 250, A: 255})
			}
		}
	}
	before := compass.DecodeSampleCount()
	_, _, _ = compass.ReadYaw(dartFrame, vp)
	delta := compass.DecodeSampleCount() - before
	if delta != 1 {
		t.Fatalf("CompassSensor.ReadYaw 增加 DecodeSampleCount=%d，期望 1（不得重复调用 Decode）", delta)
	}

	// 再次验证第二个实例在无扇形兜底路径下仍可复用共享模板库且稳定返回。
	compass2 := c3.NewCompassSensor(lay)
	_, _, _ = compass2.ReadYaw(dartFrame, vp)
	if compass2.DecodeSampleCount() != 1 {
		t.Fatalf("第二个 CompassSensor 实例 DecodeSampleCount=%d，期望 1", compass2.DecodeSampleCount())
	}
}
