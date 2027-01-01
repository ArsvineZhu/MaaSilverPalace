package platform

import (
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// Win32 虚拟键码常量（供 Win32 与 Linux use_win32_vk_code=true 控制器复用）。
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

// ResolveVK 将常见按键名解析为 Win32 虚拟键码。
func ResolveVK(name string) (int, bool) {
	vk, ok := namedVKMap[strings.ToUpper(strings.TrimSpace(name))]
	return vk, ok
}

// MouseButton 表示鼠标按键枚举。
type MouseButton string

const (
	MouseLeft   MouseButton = "left"
	MouseRight  MouseButton = "right"
	MouseMiddle MouseButton = "middle"
)

// InputBusHooks 允许测试覆盖底层 OS 输入与前台检测钩子（未设置的字段保持默认实现）。
type InputBusHooks struct {
	KeyDown      func(vk int) bool
	KeyUp        func(vk int) bool
	KeyTap       func(vk int, hold time.Duration) bool
	KeyHoldChord func(primaryVK, modVK int, hold time.Duration) bool
	MouseDown    func(btn MouseButton) bool
	MouseUp      func(btn MouseButton) bool
	MouseMoveRel func(dx, dy, quantum int) bool
	MouseWheel   func(delta int) bool
	ParkCursor   func(classRe, titleRe string)
	Foreground   func() bool
	AcquireFG    func(classRe, titleRe string, settle time.Duration) func()
}

// InputBus 仲裁前台安全的键鼠输入注入，严格跟踪本进程持有键位，确保 ReleaseOwned 仅释放自有按键。
type InputBus struct {
	mu                  sync.Mutex
	leaseDepth          int
	heldKeys            map[int]struct{}
	heldMouse           map[string]struct{}
	restoreFocus        func()
	gameClassRe         string
	gameTitleRe         string
	compiledClassRe     *regexp.Regexp
	compiledTitleRe     *regexp.Regexp
	compiledRegexFailed bool
	cfg                 config.InputConfig

	keyDownFn      func(vk int) bool
	keyUpFn        func(vk int) bool
	keyTapFn       func(vk int, hold time.Duration) bool
	keyHoldFn      func(vk int, hold time.Duration) bool
	keyHoldChordFn func(primaryVK, modVK int, hold time.Duration) bool
	mouseDownFn    func(btn MouseButton) bool
	mouseUpFn      func(btn MouseButton) bool
	mouseBtnFn     func(btn MouseButton, hold time.Duration) bool
	mouseDownAtFn  func(classRe, titleRe string, rx, ry float64, btn MouseButton) bool
	mouseMoveRelFn func(dx, dy, quantum int) bool
	mouseWheelFn   func(delta int) bool
	parkCursorFn   func(classRe, titleRe string)
	dragFn         func(classRe, titleRe string, x1, y1, x2, y2 float64, dur time.Duration) bool
	foregroundFn   func() bool
	acquireFGFn    func(classRe, titleRe string, settle time.Duration) func()
}

// NewInputBus 创建键鼠输入总线并预编译目标窗口类名/标题正则。
func NewInputBus(cfg config.InputConfig, gameClassRe, gameTitleRe string) *InputBus {
	var compiledClassRe, compiledTitleRe *regexp.Regexp
	var regexFailed bool
	if gameClassRe != "" {
		if re, err := regexp.Compile(gameClassRe); err != nil {
			regexFailed = true
		} else {
			compiledClassRe = re
		}
	}
	if gameTitleRe != "" {
		if re, err := regexp.Compile(gameTitleRe); err != nil {
			regexFailed = true
		} else {
			compiledTitleRe = re
		}
	}
	b := &InputBus{
		cfg:                 cfg,
		gameClassRe:         gameClassRe,
		gameTitleRe:         gameTitleRe,
		compiledClassRe:     compiledClassRe,
		compiledTitleRe:     compiledTitleRe,
		compiledRegexFailed: regexFailed,
		heldKeys:            make(map[int]struct{}),
		heldMouse:           make(map[string]struct{}),
	}
	b.keyDownFn = sendOSScancodeDown
	b.keyUpFn = sendOSScancodeUp
	b.keyTapFn = sendOSScancodeTap
	b.keyHoldFn = sendOSScancodeHold
	b.keyHoldChordFn = sendOSScancodeHoldChord
	b.mouseDownFn = sendOSMouseDown
	b.mouseUpFn = sendOSMouseUp
	b.mouseBtnFn = sendOSMouseButton
	b.mouseDownAtFn = sendOSMouseDownAt
	b.mouseMoveRelFn = sendOSRelativeMouseMove
	b.mouseWheelFn = sendOSMouseWheel
	b.parkCursorFn = parkOSCursorInWindow
	b.dragFn = sendOSDrag
	b.foregroundFn = func() bool {
		if b.compiledRegexFailed {
			return false
		}
		return isOSWindowForeground(b.compiledClassRe, b.compiledTitleRe)
	}
	b.acquireFGFn = acquireOSForeground
	return b
}

// SetHooks 替换指定底层 OS 输入钩子（供离线单元测试注入）。
func (b *InputBus) SetHooks(h InputBusHooks) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if h.KeyDown != nil {
		b.keyDownFn = h.KeyDown
	}
	if h.KeyUp != nil {
		b.keyUpFn = h.KeyUp
	}
	if h.KeyTap != nil {
		b.keyTapFn = h.KeyTap
	}
	if h.KeyHoldChord != nil {
		b.keyHoldChordFn = h.KeyHoldChord
	}
	if h.MouseDown != nil {
		b.mouseDownFn = h.MouseDown
	}
	if h.MouseUp != nil {
		b.mouseUpFn = h.MouseUp
	}
	if h.MouseMoveRel != nil {
		b.mouseMoveRelFn = h.MouseMoveRel
	}
	if h.MouseWheel != nil {
		b.mouseWheelFn = h.MouseWheel
	}
	if h.ParkCursor != nil {
		b.parkCursorFn = h.ParkCursor
	}
	if h.Foreground != nil {
		b.foregroundFn = h.Foreground
	}
	if h.AcquireFG != nil {
		b.acquireFGFn = h.AcquireFG
	}
}

// Close 释放当前输入总线持有的全部按键与鼠标键。
func (b *InputBus) Close() {
	b.ReleaseOwned()
}

func (b *InputBus) osInputAllowed() bool {
	return os.Getenv("MAASP_DISABLE_OS_INPUT") != "1" &&
		b.gameClassRe != "" && b.gameClassRe != "^$" &&
		b.gameTitleRe != "" && b.gameTitleRe != "^$"
}

// VerifyForeground 确认目标游戏窗口当前位于桌面最前台。
func (b *InputBus) VerifyForeground() bool {
	b.mu.Lock()
	fn := b.foregroundFn
	b.mu.Unlock()
	if fn == nil {
		return false
	}
	return fn()
}

// ReleaseKey 仅当 vk 当前归本总线持有时发送抬键事件。
func (b *InputBus) ReleaseKey(vk int) error {
	b.mu.Lock()
	_, owned := b.heldKeys[vk]
	if owned {
		delete(b.heldKeys, vk)
	}
	upFn := b.keyUpFn
	b.mu.Unlock()

	if !owned {
		return nil
	}
	if upFn != nil {
		_ = upFn(vk)
	}
	return nil
}

// ReleaseOwned 仅向当前登记在 heldKeys / heldMouse 中的自有键位发送抬键，严禁盲发全局抬键。
func (b *InputBus) ReleaseOwned() {
	b.mu.Lock()
	keys := make([]int, 0, len(b.heldKeys))
	for vk := range b.heldKeys {
		keys = append(keys, vk)
		delete(b.heldKeys, vk)
	}
	btns := make([]string, 0, len(b.heldMouse))
	for btn := range b.heldMouse {
		btns = append(btns, btn)
		delete(b.heldMouse, btn)
	}
	upKeyFn := b.keyUpFn
	upMouseFn := b.mouseUpFn
	b.mu.Unlock()

	for _, vk := range keys {
		if upKeyFn != nil {
			_ = upKeyFn(vk)
		}
	}
	for _, btn := range btns {
		if upMouseFn != nil {
			_ = upMouseFn(MouseButton(btn))
		}
	}
}

// WithKBMLease 获取前台键鼠租约。
func (b *InputBus) WithKBMLease(sess *Session, fn func() error) error {
	return b.WithForegroundLease(sess, fn)
}

// WithForegroundLease 获取可重入的前台窗口租约，退出或 panic 时释放自有按键并恢复原焦点。
func (b *InputBus) WithForegroundLease(sess *Session, fn func() error) error {
	if sess != nil && sess.Paths().Controller.Name == "Win32-Background" {
		return contract.NewFault(contract.ErrControllerFailed, LocaleMessage(sess.Paths().ClientLocale(), "input.foreground_required"))
	}
	b.mu.Lock()
	firstAcquire := b.leaseDepth == 0
	b.leaseDepth++
	if firstAcquire && b.osInputAllowed() && b.acquireFGFn != nil {
		b.restoreFocus = b.acquireFGFn(b.gameClassRe, b.gameTitleRe, time.Duration(b.cfg.ForegroundSettleMs)*time.Millisecond)
	}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		b.leaseDepth--
		releaseNow := b.leaseDepth == 0
		restore := b.restoreFocus
		if releaseNow {
			b.restoreFocus = nil
		}
		b.mu.Unlock()
		if releaseNow {
			b.ReleaseOwned()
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
