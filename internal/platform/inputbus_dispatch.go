package platform

import (
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// TapKey 短按单个虚拟键码；前台租约下优先走 OS 扫描码，否则回退至 Session.ClickKey。
func (b *InputBus) TapKey(sess *Session, vk int, holdMs int) error {
	if holdMs <= 0 {
		holdMs = b.cfg.KeyTapHoldMs
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	tapFn := b.keyTapFn
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before TapKey")
		}
		if tapFn != nil && tapFn(vk, time.Duration(holdMs)*time.Millisecond) {
			return nil
		}
	}
	if sess == nil {
		return nil
	}
	return sess.ClickKey(vk)
}

// BeginHoldKey 按下并登记持续按键归属，失焦时中止并释放自有按键。
func (b *InputBus) BeginHoldKey(sess *Session, vk int) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	downFn := b.keyDownFn
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before BeginHoldKey")
		}
		if downFn != nil && downFn(vk) {
			b.mu.Lock()
			if b.heldKeys == nil {
				b.heldKeys = make(map[int]struct{})
			}
			b.heldKeys[vk] = struct{}{}
			b.mu.Unlock()
			return nil
		}
	}
	if sess == nil {
		return nil
	}
	return sess.KeyDown(vk)
}

// EndHoldKey 抬起指定持续按键并移出自有登记表。
func (b *InputBus) EndHoldKey(sess *Session, vk int) error {
	b.mu.Lock()
	_, owned := b.heldKeys[vk]
	if owned {
		delete(b.heldKeys, vk)
	}
	upFn := b.keyUpFn
	b.mu.Unlock()

	if owned && b.osInputAllowed() && upFn != nil && upFn(vk) {
		return nil
	}
	if sess == nil {
		return nil
	}
	return sess.KeyUp(vk)
}

// HoldKeyDuration 持续按住 vk 指定时长（回退 Session 路径时支持中断）。
func (b *InputBus) HoldKeyDuration(sess *Session, vk int, hold time.Duration) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	holdFn := b.keyHoldFn
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before HoldKeyDuration")
		}
		if holdFn != nil && holdFn(vk, hold) {
			return nil
		}
	}
	if sess == nil {
		return nil
	}
	if err := sess.KeyDown(vk); err != nil {
		return err
	}
	defer func() { _ = sess.KeyUp(vk) }()
	return sess.SleepInterruptible(hold)
}

// BeginHoldMouseRef 在前台租约下移动光标至基准坐标并按住指定鼠标键。
func (b *InputBus) BeginHoldMouseRef(sess *Session, refX, refY int, anchor contract.AnchorMode, btn MouseButton) error {
	if sess == nil {
		return nil
	}
	w, h := sess.FrameSize()
	if w <= 0 || h <= 0 {
		return nil
	}
	p := sess.Viewport().MapPoint(contract.Point{X: refX, Y: refY}, w, h, anchor)
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	downAtFn := b.mouseDownAtFn
	b.mu.Unlock()
	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before BeginHoldMouseRef")
		}
		if downAtFn != nil && downAtFn(b.gameClassRe, b.gameTitleRe, float64(p.X)/float64(w), float64(p.Y)/float64(h), btn) {
			b.mu.Lock()
			if b.heldMouse == nil {
				b.heldMouse = make(map[string]struct{})
			}
			b.heldMouse[string(btn)] = struct{}{}
			b.mu.Unlock()
		}
	}
	return nil
}

// EndHoldMouseRef 仅释放当前归本总线持有的鼠标按键。
func (b *InputBus) EndHoldMouseRef(_ *Session, btn MouseButton) error {
	b.mu.Lock()
	_, owned := b.heldMouse[string(btn)]
	if owned {
		delete(b.heldMouse, string(btn))
	}
	upFn := b.mouseUpFn
	b.mu.Unlock()
	if owned && upFn != nil {
		_ = upFn(btn)
	}
	return nil
}

// BeginHoldMouseButton 在不移动光标的前提下按下指定鼠标按键并登记归属。
func (b *InputBus) BeginHoldMouseButton(_ *Session, btn MouseButton) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	_, already := b.heldMouse[string(btn)]
	downFn := b.mouseDownFn
	b.mu.Unlock()
	if already {
		return nil
	}
	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before BeginHoldMouseButton")
		}
		if downFn != nil && downFn(btn) {
			b.mu.Lock()
			if b.heldMouse == nil {
				b.heldMouse = make(map[string]struct{})
			}
			b.heldMouse[string(btn)] = struct{}{}
			b.mu.Unlock()
		}
	}
	return nil
}

// EndHoldMouseButton 抬起 BeginHoldMouseButton 登记的鼠标按键。
func (b *InputBus) EndHoldMouseButton(sess *Session, btn MouseButton) error {
	return b.EndHoldMouseRef(sess, btn)
}

// ClickMouseButton 执行一次鼠标点击。
func (b *InputBus) ClickMouseButton(sess *Session, btn MouseButton, holdMs int) error {
	if holdMs <= 0 {
		holdMs = b.cfg.MouseHoldMs
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	btnFn := b.mouseBtnFn
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before ClickMouseButton")
		}
		if btnFn != nil && btnFn(btn, time.Duration(holdMs)*time.Millisecond) {
			return nil
		}
	}
	if sess == nil {
		return nil
	}
	w, h := sess.FrameSize()
	return sess.ClickActual(w/2, h/2, false)
}

// RotateCameraDelta 注入相对鼠标位移以旋转 3D 镜头，非前台模式回退至屏幕滑动。
func (b *InputBus) RotateCameraDelta(sess *Session, dx, dy int) error {
	if dx == 0 && dy == 0 {
		return nil
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	moveRelFn := b.mouseMoveRelFn
	b.mu.Unlock()

	quantum := 0
	if sess != nil {
		quantum = sess.Config().C3.Calibration.MouseStepQuantumPx
	}
	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before RotateCameraDelta")
		}
		if moveRelFn != nil && moveRelFn(dx, dy, quantum) {
			return nil
		}
		b.ReleaseOwned()
		return contract.NewFault(contract.ErrControllerFailed, "relative mouse input failed; check game and agent privilege levels")
	}
	if sess == nil {
		return nil
	}
	w, h := sess.FrameSize()
	cx, cy := w/2, h/2
	tx := clampInt(cx+dx/4, 64, max(w-64, 65))
	ty := clampInt(cy+dy/4, 96, max(h-64, 97))
	return sess.SwipeActual(cx, cy, tx, ty, 60*time.Millisecond, false)
}

// ClickRef 按基准坐标与锚点点击游戏界面。
func (b *InputBus) ClickRef(sess *Session, refX, refY int, anchor contract.AnchorMode, allowRedline bool) error {
	if sess == nil {
		return nil
	}
	return sess.ClickRef(refX, refY, anchor, allowRedline)
}

// MouseWheel 将光标停靠至游戏窗口中央并发送垂直滚轮增量。
func (b *InputBus) MouseWheel(sess *Session, delta int) error {
	if delta == 0 || sess == nil {
		return nil
	}
	if !b.osInputAllowed() {
		return nil
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	parkFn := b.parkCursorFn
	wheelFn := b.mouseWheelFn
	b.mu.Unlock()
	if inForeground {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before MouseWheel")
		}
		if parkFn != nil {
			parkFn(b.gameClassRe, b.gameTitleRe)
		}
		if wheelFn != nil {
			_ = wheelFn(delta)
		}
		return nil
	}
	return b.WithForegroundLease(sess, func() error {
		if parkFn != nil {
			parkFn(b.gameClassRe, b.gameTitleRe)
		}
		if wheelFn != nil {
			_ = wheelFn(delta)
		}
		return nil
	})
}

// DragRef 按锚点映射起止基准坐标并执行平滑 OS 拖拽（非 Windows 或无头回退至 SwipeActual）。
func (b *InputBus) DragRef(sess *Session, x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error {
	if sess == nil {
		return nil
	}
	w, h := sess.FrameSize()
	vp := sess.Viewport()
	p1 := vp.MapPoint(contract.Point{X: x1, Y: y1}, w, h, anchor)
	p2 := vp.MapPoint(contract.Point{X: x2, Y: y2}, w, h, anchor)
	if dur <= 0 {
		dur = 320 * time.Millisecond
	}
	b.mu.Lock()
	dragFn := b.dragFn
	b.mu.Unlock()
	draggedOS := false
	if b.osInputAllowed() && w > 0 && h > 0 && dragFn != nil {
		rx1, ry1 := float64(p1.X)/float64(w), float64(p1.Y)/float64(h)
		rx2, ry2 := float64(p2.X)/float64(w), float64(p2.Y)/float64(h)
		_ = b.WithForegroundLease(sess, func() error {
			if !b.VerifyForeground() {
				b.ReleaseOwned()
				return nil
			}
			draggedOS = dragFn(b.gameClassRe, b.gameTitleRe, rx1, ry1, rx2, ry2, dur)
			return nil
		})
	}
	if !draggedOS {
		if err := sess.SwipeActual(p1.X, p1.Y, p2.X, p2.Y, dur, allowRedline); err != nil {
			return err
		}
	}
	if settleMs > 0 {
		return sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
	}
	return nil
}

// HoldChord 同时按住修饰键 modVK 与主键 primaryVK 指定时长（如 W + Shift 冲刺）。
func (b *InputBus) HoldChord(sess *Session, primaryVK, modVK int, hold time.Duration) error {
	if modVK == 0 || modVK == primaryVK {
		return b.HoldKeyDuration(sess, primaryVK, hold)
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	chordFn := b.keyHoldChordFn
	b.mu.Unlock()
	if inForeground && b.osInputAllowed() {
		if !b.VerifyForeground() {
			b.ReleaseOwned()
			return contract.NewFault(contract.ErrControllerFailed, "foreground window focus lost before HoldChord")
		}
		if chordFn != nil && chordFn(primaryVK, modVK, hold) {
			return nil
		}
	}
	if sess == nil {
		return nil
	}
	if err := sess.KeyDown(modVK); err != nil {
		return err
	}
	defer func() { _ = sess.KeyUp(modVK) }()
	if err := sess.KeyDown(primaryVK); err != nil {
		return err
	}
	defer func() { _ = sess.KeyUp(primaryVK) }()
	return sess.SleepInterruptible(hold)
}
