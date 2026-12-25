package platform

import (
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// Virtual key constants (Win32 VK codes used across Win32 and Linux use_win32_vk_code=true controllers).
const (
	VKEscape = 0x1B
	VKSpace  = 0x20
	VKShift  = 0x10
	VKLShift = 0xA0
	VKCtrl   = 0x11
	VKAlt    = 0x12
	VKTab    = 0x09
	VKReturn = 0x0D
	VK1      = 0x31
	VK2      = 0x32
	VK3      = 0x33
	VK4      = 0x34
	VKA      = 0x41
	VKD      = 0x44
	VKE      = 0x45
	VKF      = 0x46
	VKG      = 0x47
	VKM      = 0x4D
	VKQ      = 0x51
	VKS      = 0x53
	VKV      = 0x56
	VKW      = 0x57
	VKF1     = 0x70
	VKF2     = 0x71
	VKF3     = 0x72
	VKF4     = 0x73
)

var namedVKMap = map[string]int{
	"ESC":    VKEscape,
	"ESCAPE": VKEscape,
	"SPACE":  VKSpace,
	"SHIFT":  VKShift,
	"LSHIFT": VKLShift,
	"CTRL":   VKCtrl,
	"ALT":    VKAlt,
	"TAB":    VKTab,
	"ENTER":  VKReturn,
	"RETURN": VKReturn,
	"1":      VK1,
	"2":      VK2,
	"3":      VK3,
	"4":      VK4,
	"A":      VKA,
	"D":      VKD,
	"E":      VKE,
	"F":      VKF,
	"G":      VKG,
	"M":      VKM,
	"Q":      VKQ,
	"S":      VKS,
	"V":      VKV,
	"W":      VKW,
	"F1":     VKF1,
	"F2":     VKF2,
	"F3":     VKF3,
	"F4":     VKF4,
}

func ResolveVK(name string) (int, bool) {
	vk, ok := namedVKMap[strings.ToUpper(strings.TrimSpace(name))]
	return vk, ok
}

type MouseButton string

const (
	MouseLeft   MouseButton = "left"
	MouseRight  MouseButton = "right"
	MouseMiddle MouseButton = "middle"
)

// Xbox 360 virtual gamepad contacts & XUSB button masks (matching maa-framework-go/v4/controller/gamepad).
const (
	GamepadStickLeft    int32 = 0
	GamepadStickRight   int32 = 1
	GamepadTriggerLeft  int32 = 2
	GamepadTriggerRight int32 = 3
)

var gamepadButtons = map[string]int32{
	"A": 0x1000, "B": 0x2000, "X": 0x4000, "Y": 0x8000,
	"LB": 0x0100, "RB": 0x0200, "LS": 0x0040, "RS": 0x0080,
	"START": 0x0010, "BACK": 0x0020,
	"DPAD_UP": 0x0001, "DPAD_DOWN": 0x0002, "DPAD_LEFT": 0x0004, "DPAD_RIGHT": 0x0008,
}

func ResolveGamepadControl(name string) (code int32, isTrigger bool, ok bool) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "LT":
		return GamepadTriggerLeft, true, true
	case "RT":
		return GamepadTriggerRight, true, true
	default:
		b, found := gamepadButtons[strings.ToUpper(strings.TrimSpace(name))]
		return b, false, found
	}
}

// InputBus arbitrates background 2D controller inputs, re-entrant 3D foreground leases,
// and an optional headless virtual Xbox 360 gamepad for zero-mouse-hijack 3D/combat control.
type InputBus struct {
	mu             sync.Mutex
	leaseDepth     int
	gpLeaseDepth   int
	gamepadTouched bool
	heldOSKeys     map[int]bool
	heldOSMouse    map[MouseButton]bool
	restoreFocus   func()
	gameClassRe    string
	gameTitleRe    string
	cfg            config.InputConfig
	gp             virtualGamepad
}

func (b *InputBus) Close() { b.gp.close() }

func (b *InputBus) GamepadAvailable() bool {
	if !b.osInputAllowed() || os.Getenv("MAASP_DISABLE_GAMEPAD") == "1" {
		return false
	}
	if b.cfg.Gamepad3DMode == "" || strings.EqualFold(b.cfg.Gamepad3DMode, "off") {
		return false
	}
	return b.gp.ensureConnected()
}

// WithKBMLease 为 3D 战斗路径显式申请纯键鼠（KBM）前台租约，绝不经过虚拟手柄路径。
func (b *InputBus) WithKBMLease(sess *Session, fn func() error) error {
	return b.WithForegroundLease(sess, fn)
}

// With3DLease 为非战斗 3D 移动/视角申请输入租约；默认关闭手柄时直接复用纯键鼠前台租约。
func (b *InputBus) With3DLease(sess *Session, fn func() error) error {
	if !b.GamepadAvailable() {
		return b.WithForegroundLease(sess, fn)
	}
	b.mu.Lock()
	firstAcquire := b.gpLeaseDepth == 0 && b.leaseDepth == 0
	b.gpLeaseDepth++
	if firstAcquire && b.osInputAllowed() {
		b.restoreFocus = acquireOSForeground(b.gameClassRe, b.gameTitleRe, time.Duration(b.cfg.ForegroundSettleMs)*time.Millisecond)
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.gpLeaseDepth--
		releaseNow := b.gpLeaseDepth == 0 && b.leaseDepth == 0
		restore := b.restoreFocus
		if releaseNow {
			b.restoreFocus = nil
		}
		b.mu.Unlock()
		if releaseNow {
			b.wakeKBMFor2D(sess)
			if restore != nil {
				restore()
			}
		}
	}()
	return fn()
}

func (b *InputBus) GamepadTap(name string, holdMs int) bool {
	code, isTrig, ok := ResolveGamepadControl(name)
	if !ok || !b.GamepadAvailable() {
		return false
	}
	b.markGamepadTouched()
	if isTrig {
		return b.gp.tapTrigger(code, holdMs)
	}
	return b.gp.tapButton(code, holdMs)
}

func (b *InputBus) GamepadHoldStick(stick, x, y int32, hold time.Duration, sess *Session) bool {
	if !b.GamepadAvailable() {
		return false
	}
	b.markGamepadTouched()
	var sleepFn func(time.Duration) error
	if sess != nil {
		sleepFn = sess.SleepInterruptible
	}
	return b.gp.holdStick(stick, x, y, hold, sleepFn)
}

func (b *InputBus) GamepadHoldStickWithButton(stick, x, y int32, btnName string, hold, btnDelay time.Duration, tapOnly bool, sess *Session) bool {
	btn, isTrig, ok := ResolveGamepadControl(btnName)
	if !ok || isTrig || !b.GamepadAvailable() {
		return false
	}
	b.markGamepadTouched()
	var sleepFn func(time.Duration) error
	if sess != nil {
		sleepFn = sess.SleepInterruptible
	}
	return b.gp.holdStickWithButton(stick, x, y, btn, hold, btnDelay, tapOnly, sleepFn)
}

func (b *InputBus) markGamepadTouched() {
	b.mu.Lock()
	b.gamepadTouched = true
	b.mu.Unlock()
}

func NewInputBus(cfg config.InputConfig, gameClassRe, gameTitleRe string) *InputBus {
	return &InputBus{
		cfg:         cfg,
		gameClassRe: gameClassRe,
		gameTitleRe: gameTitleRe,
		heldOSKeys:  make(map[int]bool),
		heldOSMouse: make(map[MouseButton]bool),
	}
}

func (b *InputBus) osInputAllowed() bool {
	return os.Getenv("MAASP_DISABLE_OS_INPUT") != "1" &&
		b.gameClassRe != "" && b.gameClassRe != "^$" &&
		b.gameTitleRe != "" && b.gameTitleRe != "^$"
}

// WithForegroundLease acquires a re-entrant foreground OS window lease for 3D camera/scancode actions,
// clears topmost collisions, calls PostInactive() on release, and restores the user's prior foreground window.
func (b *InputBus) WithForegroundLease(sess *Session, fn func() error) error {
	b.mu.Lock()
	firstAcquire := b.leaseDepth == 0
	b.leaseDepth++
	if firstAcquire && b.osInputAllowed() {
		b.restoreFocus = acquireOSForeground(b.gameClassRe, b.gameTitleRe, time.Duration(b.cfg.ForegroundSettleMs)*time.Millisecond)
	}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		b.leaseDepth--
		releaseNow := b.leaseDepth == 0
		restore := b.restoreFocus
		var stuckOS []int
		var stuckBtns []MouseButton
		if releaseNow {
			b.restoreFocus = nil
			for vk, held := range b.heldOSKeys {
				if held {
					stuckOS = append(stuckOS, vk)
					delete(b.heldOSKeys, vk)
				}
			}
			for btn, held := range b.heldOSMouse {
				if held {
					stuckBtns = append(stuckBtns, btn)
					delete(b.heldOSMouse, btn)
				}
			}
		}
		b.mu.Unlock()
		if releaseNow {
			for _, vk := range stuckOS {
				_ = sendOSScancodeUp(vk)
			}
			for _, btn := range stuckBtns {
				_ = sendOSMouseUp(btn)
			}
			if sess != nil {
				sess.Inactive()
			}
			if restore != nil {
				restore()
			}
		}
	}()

	return fn()
}

func (b *InputBus) TapKey(sess *Session, vk int, holdMs int) error {
	if holdMs <= 0 {
		holdMs = b.cfg.KeyTapHoldMs
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() && sendOSScancodeTap(vk, time.Duration(holdMs)*time.Millisecond) {
		return nil
	}
	return sess.ClickKey(vk)
}

func (b *InputBus) BeginHoldKey(sess *Session, vk int) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() && sendOSScancodeDown(vk) {
		b.mu.Lock()
		if b.heldOSKeys == nil {
			b.heldOSKeys = make(map[int]bool)
		}
		b.heldOSKeys[vk] = true
		b.mu.Unlock()
		return nil
	}
	if sess == nil {
		return nil
	}
	return sess.KeyDown(vk)
}

func (b *InputBus) EndHoldKey(sess *Session, vk int) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	wasHeldOS := b.heldOSKeys[vk]
	if wasHeldOS {
		delete(b.heldOSKeys, vk)
	}
	b.mu.Unlock()

	if (inForeground || wasHeldOS) && b.osInputAllowed() && sendOSScancodeUp(vk) {
		return nil
	}
	if sess == nil {
		return nil
	}
	return sess.KeyUp(vk)
}

func (b *InputBus) HoldKey(sess *Session, vk int, hold time.Duration) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() && sendOSScancodeHold(vk, hold) {
		return nil
	}
	if err := sess.KeyDown(vk); err != nil {
		return err
	}
	defer func() { _ = sess.KeyUp(vk) }()
	return sess.SleepInterruptible(hold)
}

// BeginHoldMouseRef 在前台租约下对指定参考坐标发起非阻塞鼠标长按（需配合 EndHoldMouseRef 成对释放）。
func (b *InputBus) BeginHoldMouseRef(sess *Session, refX, refY int, anchor contract.AnchorMode, btn MouseButton) error {
	if sess == nil {
		return nil
	}
	w, h := sess.FrameSize()
	if w <= 0 || h <= 0 {
		return nil
	}
	p := sess.Viewport().MapPoint(contract.Point{X: refX, Y: refY}, w, h, anchor)
	if err := sess.Viewport().AssertClickSafe(p.X, p.Y, w, h, false); err != nil {
		return err
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()
	if inForeground && b.osInputAllowed() && sendOSMouseDownAt(b.gameClassRe, b.gameTitleRe, float64(p.X)/float64(w), float64(p.Y)/float64(h), btn) {
		b.mu.Lock()
		if b.heldOSMouse == nil {
			b.heldOSMouse = make(map[MouseButton]bool)
		}
		b.heldOSMouse[btn] = true
		b.mu.Unlock()
		return nil
	}
	return nil
}

// EndHoldMouseRef 释放 BeginHoldMouseRef 按下的鼠标按键。
func (b *InputBus) EndHoldMouseRef(_ *Session, btn MouseButton) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	wasHeld := b.heldOSMouse[btn]
	if wasHeld {
		delete(b.heldOSMouse, btn)
	}
	b.mu.Unlock()
	if (inForeground || wasHeld) && b.osInputAllowed() {
		_ = sendOSMouseUp(btn)
	}
	return nil
}

// BeginHoldMouseButton 在前台 3D 锁定光标下发起不移动光标的非阻塞鼠标长按（用于简化模式持续连招）。
func (b *InputBus) BeginHoldMouseButton(_ *Session, btn MouseButton) error {
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	already := b.heldOSMouse[btn]
	b.mu.Unlock()
	if already {
		return nil
	}
	if inForeground && b.osInputAllowed() && sendOSMouseDown(btn) {
		b.mu.Lock()
		if b.heldOSMouse == nil {
			b.heldOSMouse = make(map[MouseButton]bool)
		}
		b.heldOSMouse[btn] = true
		b.mu.Unlock()
	}
	return nil
}

// EndHoldMouseButton 释放 BeginHoldMouseButton 按下的鼠标按键。
func (b *InputBus) EndHoldMouseButton(sess *Session, btn MouseButton) error {
	return b.EndHoldMouseRef(sess, btn)
}

func (b *InputBus) ClickMouseButton(sess *Session, btn MouseButton, holdMs int) error {
	if holdMs <= 0 {
		holdMs = b.cfg.MouseHoldMs
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()

	if inForeground && b.osInputAllowed() && sendOSMouseButton(btn, time.Duration(holdMs)*time.Millisecond) {
		return nil
	}
	// Fallback to safe center-of-screen background click for LMB when running headless/non-Win32.
	w, h := sess.FrameSize()
	return sess.ClickActual(w/2, h/2, false)
}

func (b *InputBus) RotateCameraDelta(sess *Session, dx, dy int) error {
	if dx == 0 && dy == 0 {
		return nil
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()

	quantum := 0
	if sess != nil {
		quantum = sess.Config().C3.Calibration.MouseStepQuantumPx
	}
	if inForeground && b.osInputAllowed() && sendOSRelativeMouseMove(dx, dy, quantum) {
		return nil
	}
	// Headless / CustomController fallback: swipe from viewport center.
	w, h := sess.FrameSize()
	cx, cy := w/2, h/2
	tx := clampInt(cx+dx/4, 64, max(w-64, 65))
	ty := clampInt(cy+dy/4, 96, max(h-64, 97))
	return sess.SwipeActual(cx, cy, tx, ty, 60*time.Millisecond, false)
}

func (b *InputBus) ClickRef(sess *Session, refX, refY int, anchor contract.AnchorMode, allowRedline bool) error {
	b.wakeKBMFor2D(sess)
	return sess.ClickRef(refX, refY, anchor, allowRedline)
}

// wakeKBMFor2D 仅在 2D UI 输入前或退出 3D 手柄租约时，将游戏 HUD 从手柄键位切回键鼠布局
// （切勿在 3D 移动/战斗中途触发，避免鼠标模式反复闪烁；100ms 稳定等待待实机确认）。
func (b *InputBus) wakeKBMFor2D(sess *Session) {
	b.mu.Lock()
	touched := b.gamepadTouched && b.gpLeaseDepth == 0
	if touched {
		b.gamepadTouched = false
	}
	b.mu.Unlock()
	if touched && sess != nil {
		_ = sess.ClickKey(VKShift)
		_ = sess.SleepInterruptible(100 * time.Millisecond)
	}
}

// MouseWheel parks the cursor inside the game window center and dispatches a vertical wheel scroll delta.
func (b *InputBus) MouseWheel(sess *Session, delta int) error {
	if delta == 0 || sess == nil {
		return nil
	}
	b.wakeKBMFor2D(sess)
	if !b.osInputAllowed() {
		return nil
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()
	if inForeground {
		parkOSCursorInWindow(b.gameClassRe, b.gameTitleRe)
		_ = sendOSMouseWheel(delta)
		return nil
	}
	return b.WithForegroundLease(sess, func() error {
		parkOSCursorInWindow(b.gameClassRe, b.gameTitleRe)
		_ = sendOSMouseWheel(delta)
		return nil
	})
}

// DragRef maps reference endpoints under anchor, enforces the top-right redline guard on both
// endpoints, performs a smooth OS SendInput drag under ForegroundLease (required by UE5 Slate
// drag-and-drop and World Map panning; falls back to SwipeActual on headless/non-Windows),
// and waits settleMs to let UI inertia subside.
func (b *InputBus) DragRef(sess *Session, x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error {
	if sess == nil {
		return nil
	}
	b.wakeKBMFor2D(sess)
	w, h := sess.FrameSize()
	vp := sess.Viewport()
	p1 := vp.MapPoint(contract.Point{X: x1, Y: y1}, w, h, anchor)
	p2 := vp.MapPoint(contract.Point{X: x2, Y: y2}, w, h, anchor)
	if err := vp.AssertClickSafe(p1.X, p1.Y, w, h, allowRedline); err != nil {
		return err
	}
	if err := vp.AssertClickSafe(p2.X, p2.Y, w, h, allowRedline); err != nil {
		return err
	}
	if dur <= 0 {
		dur = 320 * time.Millisecond
	}
	draggedOS := false
	if b.osInputAllowed() && w > 0 && h > 0 {
		rx1, ry1 := float64(p1.X)/float64(w), float64(p1.Y)/float64(h)
		rx2, ry2 := float64(p2.X)/float64(w), float64(p2.Y)/float64(h)
		_ = b.WithForegroundLease(sess, func() error {
			draggedOS = sendOSDrag(b.gameClassRe, b.gameTitleRe, rx1, ry1, rx2, ry2, dur)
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

// HoldChord holds modVK alongside primaryVK for hold duration (e.g. W + Shift sprint).
func (b *InputBus) HoldChord(sess *Session, primaryVK, modVK int, hold time.Duration) error {
	if modVK == 0 || modVK == primaryVK {
		return b.HoldKey(sess, primaryVK, hold)
	}
	b.mu.Lock()
	inForeground := b.leaseDepth > 0
	b.mu.Unlock()
	if inForeground && b.osInputAllowed() && sendOSScancodeHoldChord(primaryVK, modVK, hold) {
		return nil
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
