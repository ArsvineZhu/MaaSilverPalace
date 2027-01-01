package platform_test

import (
	"sync"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// TestViewportMultiAspectProjection 校验 16:9 与 21:9 多纵横比锚点坐标映射。
func TestViewportMultiAspectProjection(t *testing.T) {
	vp := platform.NewViewport(config.Default().Viewport)

	// 1080p 16:9 精确 1.5 倍缩放。
	p1080 := vp.MapPoint(contract.Point{X: 640, Y: 360}, 1920, 1080, contract.AnchorCenter)
	if p1080.X != 960 || p1080.Y != 540 {
		t.Fatalf("1080p center = %+v, want (960, 540)", p1080)
	}

	// 21:9 超宽屏 2560x1080：高度缩放 1.5，侧边扩展 320px。
	leftPt := vp.MapPoint(contract.Point{X: 100, Y: 100}, 2560, 1080, contract.AnchorLeft)
	centerPt := vp.MapPoint(contract.Point{X: 640, Y: 360}, 2560, 1080, contract.AnchorCenter)
	rightPt := vp.MapPoint(contract.Point{X: 1180, Y: 40}, 2560, 1080, contract.AnchorRight)
	if leftPt.X != 150 || centerPt.X != 1280 || rightPt.X != 2410 {
		t.Fatalf("21:9 anchor projections unexpected: left=%+v center=%+v right=%+v", leftPt, centerPt, rightPt)
	}
}

// TestInputBusInjectableHooks 校验前台租约下的按键、组合键、镜头相对位移与滚轮派发。
func TestInputBusInjectableHooks(t *testing.T) {
	t.Setenv("MAASP_DISABLE_OS_INPUT", "0")
	bus := platform.NewInputBus(config.Default().Input, "^UnrealWindow$", "^SilverPalace\\s*$")

	var tappedVK, chordPrimary, chordMod, moveDX, moveDY, wheelDelta int
	bus.SetHooks(platform.InputBusHooks{
		Foreground:   func() bool { return true },
		AcquireFG:    func(_, _ string, _ time.Duration) func() { return func() {} },
		KeyTap:       func(vk int, _ time.Duration) bool { tappedVK = vk; return true },
		KeyHoldChord: func(p, m int, _ time.Duration) bool { chordPrimary, chordMod = p, m; return true },
		MouseMoveRel: func(dx, dy, _ int) bool { moveDX, moveDY = dx, dy; return true },
		ParkCursor:   func(_, _ string) {},
		MouseWheel:   func(delta int) bool { wheelDelta = delta; return true },
	})

	if err := bus.WithForegroundLease(nil, func() error {
		if err := bus.TapKey(nil, platform.VKE, 10); err != nil {
			return err
		}
		if err := bus.HoldChord(nil, platform.VKW, platform.VKShift, 10*time.Millisecond); err != nil {
			return err
		}
		if err := bus.RotateCameraDelta(nil, 120, -30); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("WithForegroundLease: %v", err)
	}
	if tappedVK != platform.VKE {
		t.Fatalf("tappedVK = %d, want %d", tappedVK, platform.VKE)
	}
	if chordPrimary != platform.VKW || chordMod != platform.VKShift {
		t.Fatalf("chord = (%d,%d), want (%d,%d)", chordPrimary, chordMod, platform.VKW, platform.VKShift)
	}
	if moveDX != 120 || moveDY != -30 {
		t.Fatalf("move = (%d,%d), want (120,-30)", moveDX, moveDY)
	}
	emptySess := &platform.Session{}
	if err := bus.MouseWheel(emptySess, -120); err != nil {
		t.Fatalf("MouseWheel: %v", err)
	}
	if wheelDelta != -120 {
		t.Fatalf("wheelDelta = %d, want -120", wheelDelta)
	}
}

// TestInputBusPrecompilesForegroundRegexes 校验非法窗口正则在构造期快速标记并在前台检测返回 false。
func TestInputBusPrecompilesForegroundRegexes(t *testing.T) {
	badClass := platform.NewInputBus(config.Default().Input, "[invalid", "^SilverPalace$")
	if badClass.VerifyForeground() {
		t.Fatal("非法类名正则下 VerifyForeground 必须返回 false")
	}

	badTitle := platform.NewInputBus(config.Default().Input, "^UnrealWindow$", "[invalid")
	if badTitle.VerifyForeground() {
		t.Fatal("非法标题正则下 VerifyForeground 必须返回 false")
	}
}

// TestInputBusReleaseOwnedOnlyReleasesHeldKeys 校验 ReleaseOwned 仅抬起本进程持有的键鼠按键，不盲发全局抬键。
func TestInputBusReleaseOwnedOnlyReleasesHeldKeys(t *testing.T) {
	t.Setenv("MAASP_DISABLE_OS_INPUT", "0")
	bus := platform.NewInputBus(config.Default().Input, "^UnrealWindow$", "^SilverPalace$")

	var mu sync.Mutex
	var downKeys, upKeys []int
	var upMouse []platform.MouseButton
	fg := true

	bus.SetHooks(platform.InputBusHooks{
		Foreground: func() bool { return fg },
		AcquireFG:  func(_, _ string, _ time.Duration) func() { return func() {} },
		KeyDown: func(vk int) bool {
			mu.Lock()
			downKeys = append(downKeys, vk)
			mu.Unlock()
			return true
		},
		KeyUp: func(vk int) bool {
			mu.Lock()
			upKeys = append(upKeys, vk)
			mu.Unlock()
			return true
		},
		MouseDown: func(_ platform.MouseButton) bool { return true },
		MouseUp: func(btn platform.MouseButton) bool {
			mu.Lock()
			upMouse = append(upMouse, btn)
			mu.Unlock()
			return true
		},
	})

	err := bus.WithForegroundLease(nil, func() error {
		if err := bus.BeginHoldKey(nil, platform.VKW); err != nil {
			t.Fatalf("BeginHoldKey(W) failed: %v", err)
		}
		if err := bus.BeginHoldMouseButton(nil, platform.MouseLeft); err != nil {
			t.Fatalf("BeginHoldMouseButton(Left) failed: %v", err)
		}

		// 未持有的键（VKA）不应发出抬键。
		if err := bus.ReleaseKey(platform.VKA); err != nil {
			t.Fatalf("ReleaseKey(A) failed: %v", err)
		}

		// ReleaseOwned 必须严格仅释放 W 与 MouseLeft 且幂等。
		bus.ReleaseOwned()
		bus.ReleaseOwned()

		// 失焦后 BeginHoldKey 必须中止并返回错误。
		fg = false
		if err := bus.BeginHoldKey(nil, platform.VKW); err == nil {
			t.Fatal("expected BeginHoldKey to fail when foreground focus is lost")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithForegroundLease failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(downKeys) != 1 || downKeys[0] != platform.VKW {
		t.Fatalf("downKeys = %v, want [%d]", downKeys, platform.VKW)
	}
	if len(upKeys) != 1 || upKeys[0] != platform.VKW {
		t.Fatalf("upKeys = %v, want strictly [%d]", upKeys, platform.VKW)
	}
	if len(upMouse) != 1 || upMouse[0] != platform.MouseLeft {
		t.Fatalf("upMouse = %v, want strictly [%s]", upMouse, platform.MouseLeft)
	}
}

func TestTimedKeyHoldExpiresAndEndsOnce(t *testing.T) {
	t.Setenv("MAASP_DISABLE_OS_INPUT", "0")
	bus := platform.NewInputBus(config.Default().Input, "^UnrealWindow$", "^SilverPalace$")
	released := make(chan int, 2)
	bus.SetHooks(platform.InputBusHooks{
		Foreground: func() bool { return true },
		AcquireFG:  func(_, _ string, _ time.Duration) func() { return func() {} },
		KeyDown:    func(int) bool { return true },
		KeyUp:      func(vk int) bool { released <- vk; return true },
	})
	if err := bus.WithForegroundLease(nil, func() error {
		hold, err := bus.BeginTimedHold(nil, platform.VKW, 20*time.Millisecond)
		if err != nil {
			return err
		}
		select {
		case vk := <-released:
			if vk != platform.VKW {
				t.Fatalf("released unexpected key %d", vk)
			}
		case <-time.After(time.Second):
			t.Fatal("timed key was not released")
		}
		if err := hold.End(); err != nil {
			return err
		}
		select {
		case vk := <-released:
			t.Fatalf("released key twice: %d", vk)
		default:
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestInputBusHeldKeyCleanupOnPanic 校验 WithKBMLease 发生 panic 时自动释放已持有按键。
func TestInputBusHeldKeyCleanupOnPanic(t *testing.T) {
	t.Setenv("MAASP_DISABLE_OS_INPUT", "0")
	bus := platform.NewInputBus(config.Default().Input, "^UnrealWindow$", "^SilverPalace$")
	var released []int
	bus.SetHooks(platform.InputBusHooks{
		Foreground: func() bool { return true },
		AcquireFG:  func(_, _ string, _ time.Duration) func() { return func() {} },
		KeyDown:    func(_ int) bool { return true },
		KeyUp: func(vk int) bool {
			released = append(released, vk)
			return true
		},
	})

	func() {
		defer func() { _ = recover() }()
		_ = bus.WithKBMLease(nil, func() error {
			_ = bus.BeginHoldKey(nil, platform.VKW)
			panic("simulated combat abort")
		})
	}()

	if len(released) != 1 || released[0] != platform.VKW {
		t.Fatalf("expected panic cleanup to release VKW once, got %v", released)
	}
}

// TestInputBusOfflineNoOpSafety 校验空 Session/离线模式下的拖拽、滚轮与组合键安全空操作。
func TestInputBusOfflineNoOpSafety(t *testing.T) {
	cfg := config.Default()
	bus := platform.NewInputBus(cfg.Input, "", "")
	sess := &platform.Session{}

	if err := bus.DragRef(sess, 640, 360, 440, 360, contract.AnchorCenter, 0, 0, false); err != nil {
		t.Fatalf("expected safe center DragRef to pass, got %v", err)
	}
	if err := bus.DragRef(sess, 1179, 42, 640, 360, contract.AnchorRight, 0, 0, true); err != nil {
		t.Fatalf("expected allowRedline=true DragRef to pass, got %v", err)
	}
	if err := bus.MouseWheel(nil, -120); err != nil {
		t.Fatalf("expected MouseWheel(nil) safe no-op, got %v", err)
	}
	if err := bus.MouseWheel(sess, -120); err != nil {
		t.Fatalf("expected MouseWheel(offline) safe no-op, got %v", err)
	}
	if err := bus.HoldChord(sess, platform.VKW, platform.VKShift, 0); err != nil {
		t.Fatalf("expected HoldChord with nil ctrl safe no-op, got %v", err)
	}
	if err := bus.BeginHoldKey(sess, platform.VKW); err != nil {
		t.Fatalf("BeginHoldKey with nil ctrl failed: %v", err)
	}
	if err := bus.EndHoldKey(sess, platform.VKW); err != nil {
		t.Fatalf("EndHoldKey with nil ctrl failed: %v", err)
	}
}
