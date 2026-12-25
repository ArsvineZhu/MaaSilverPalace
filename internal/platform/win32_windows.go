//go:build windows

package platform

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/MaaXYZ/maa-framework-go/v4/controller/win32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")

	procEnumWindows                   = modUser32.NewProc("EnumWindows")
	procGetClassNameW                 = modUser32.NewProc("GetClassNameW")
	procGetWindowTextW                = modUser32.NewProc("GetWindowTextW")
	procIsWindow                      = modUser32.NewProc("IsWindow")
	procIsWindowVisible               = modUser32.NewProc("IsWindowVisible")
	procIsIconic                      = modUser32.NewProc("IsIconic")
	procShowWindow                    = modUser32.NewProc("ShowWindow")
	procGetForegroundWindow           = modUser32.NewProc("GetForegroundWindow")
	procSetForegroundWindow           = modUser32.NewProc("SetForegroundWindow")
	procGetWindowThreadProcessId      = modUser32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput             = modUser32.NewProc("AttachThreadInput")
	procSetWindowPos                  = modUser32.NewProc("SetWindowPos")
	procGetClientRect                 = modUser32.NewProc("GetClientRect")
	procClientToScreen                = modUser32.NewProc("ClientToScreen")
	procWindowFromPoint               = modUser32.NewProc("WindowFromPoint")
	procMapVirtualKeyW                = modUser32.NewProc("MapVirtualKeyW")
	procSendInput                     = modUser32.NewProc("SendInput")
	procPostMessageW                  = modUser32.NewProc("PostMessageW")
	procIsHungAppWindow               = modUser32.NewProc("IsHungAppWindow")
	procSetCursorPos                  = modUser32.NewProc("SetCursorPos")
	procSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")

	procSetThreadExecutionState = modKernel32.NewProc("SetThreadExecutionState")
	procIsUserAnAdmin           = modShell32.NewProc("IsUserAnAdmin")
	procShellExecuteW           = modShell32.NewProc("ShellExecuteW")

	dpiInitOnce sync.Once
)

func ensurePerMonitorDPIAware() {
	dpiInitOnce.Do(func() {
		if procSetProcessDpiAwarenessContext.Find() == nil {
			// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
			_, _, _ = procSetProcessDpiAwarenessContext.Call(^uintptr(3))
		}
	})
}

const (
	swRestore           = 9
	wmClose             = 0x0010
	hwndNoTopMost       = ^uintptr(1) // (HWND)-2
	swpNoMove           = 0x0002
	swpNoSize           = 0x0001
	swpNoActivate       = 0x0010
	inputMouse          = 0
	inputKeyboard       = 1
	keyeventfKeyUp      = 0x0002
	keyeventfScancode   = 0x0008
	mouseeventfMove     = 0x0001
	mouseeventfLeftDn   = 0x0002
	mouseeventfLeftUp   = 0x0004
	mouseeventfRightDn  = 0x0008
	mouseeventfRightUp  = 0x0010
	mouseeventfMiddleDn = 0x0020
	mouseeventfMiddleUp = 0x0040
	mouseeventfWheel    = 0x0800
	mouseStepQuantumPx  = 60
	esContinuous        = 0x80000000
	esSystemRequired    = 0x00000001
	esDisplayRequired   = 0x00000002
)

type winRect struct{ Left, Top, Right, Bottom int32 }
type winPoint struct{ X, Y int32 }

type keyboardInput struct {
	Type uint32
	Ki   struct {
		WVk         uint16
		WScan       uint16
		DwFlags     uint32
		Time        uint32
		DwExtraInfo uintptr
		_           [8]byte
	}
}

type mouseInput struct {
	Type uint32
	Mi   struct {
		Dx          int32
		Dy          int32
		MouseData   uint32
		DwFlags     uint32
		Time        uint32
		DwExtraInfo uintptr
	}
}

func defaultOSControllerKind() contract.ControllerKind {
	return contract.ControllerWin32
}

// NewWin32GameController attaches a MaaFramework Win32 controller (FramePool + SendMessageWithCursorPos)
// to an existing game HWND and connects it immediately.
func NewWin32GameController(hwnd uintptr, shortSide int32) (*maa.Controller, error) {
	if hwnd == 0 {
		return nil, contract.NewFault(contract.ErrControllerFailed, "invalid zero hwnd")
	}
	scMethod, err := win32.ParseScreencapMethod("FramePool")
	if err != nil {
		return nil, contract.WrapFault(contract.ErrControllerFailed, "parse win32 screencap method", err)
	}
	inMethod, err := win32.ParseInputMethod("SendMessageWithCursorPos")
	if err != nil {
		return nil, contract.WrapFault(contract.ErrControllerFailed, "parse win32 input method", err)
	}
	var hwndPtr unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&hwndPtr)) = hwnd
	ctrl, err := maa.NewWin32Controller(hwndPtr, scMethod, inMethod, inMethod)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrControllerFailed, "create win32 controller", err)
	}
	if shortSide > 0 {
		if err := ctrl.SetScreenshot(maa.WithScreenshotTargetShortSide(shortSide)); err != nil {
			_ = ctrl.Destroy()
			return nil, contract.WrapFault(contract.ErrControllerFailed, "set screenshot target short side", err)
		}
	}
	job, err := ctrl.PostConnect()
	if err != nil {
		_ = ctrl.Destroy()
		return nil, contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("post connect hwnd 0x%x", hwnd), err)
	}
	if !job.Wait().Success() {
		_ = ctrl.Destroy()
		return nil, contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("win32 connect failed for hwnd 0x%x", hwnd))
	}
	return ctrl, nil
}

func IsElevated() bool {
	ret, _, _ := procIsUserAnAdmin.Call()
	return ret != 0
}

type WindowMatch struct {
	HWND      uintptr
	PID       uint32
	ClassName string
	Title     string
	Visible   bool
	Iconic    bool
	Hung      bool
	Width     int
	Height    int
	ExePath   string
}

func FindAllMatchingWindows(classRegex, titleRegex string) []WindowMatch {
	ensurePerMonitorDPIAware()
	classRe, err1 := regexp.Compile(classRegex)
	titleRe, err2 := regexp.Compile(titleRegex)
	if err1 != nil || err2 != nil {
		return nil
	}
	var matches []WindowMatch
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		cls := getWindowString(procGetClassNameW, hwnd)
		if classRegex != "" && !classRe.MatchString(cls) {
			return 1
		}
		title := getWindowString(procGetWindowTextW, hwnd)
		if titleRegex != "" && !titleRe.MatchString(title) {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		ico, _, _ := procIsIconic.Call(hwnd)
		hung, _, _ := procIsHungAppWindow.Call(hwnd)
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		var rc winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		matches = append(matches, WindowMatch{
			HWND:      hwnd,
			PID:       pid,
			ClassName: cls,
			Title:     title,
			Visible:   vis != 0,
			Iconic:    ico != 0,
			Hung:      hung != 0,
			Width:     int(rc.Right - rc.Left),
			Height:    int(rc.Bottom - rc.Top),
			ExePath:   queryProcessImagePath(pid),
		})
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return matches
}

func FindMatchingWindow(classRegex, titleRegex string) (WindowMatch, bool) {
	matches := FindAllMatchingWindows(classRegex, titleRegex)
	if len(matches) == 0 {
		return WindowMatch{}, false
	}
	return matches[0], true
}

func ClickWindowRelative(hwnd uintptr, rx, ry float64, hold time.Duration) bool {
	if hwnd == 0 {
		return false
	}
	valid, _, _ := procIsWindow.Call(hwnd)
	if valid == 0 {
		return false
	}
	ensurePerMonitorDPIAware()
	ico, _, _ := procIsIconic.Call(hwnd)
	if ico != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
		time.Sleep(250 * time.Millisecond)
	}
	prevHWND, _, _ := procGetForegroundWindow.Call()
	curTID := windows.GetCurrentThreadId()
	var prevPID, targetPID uint32
	prevTID, _, _ := procGetWindowThreadProcessId.Call(prevHWND, uintptr(unsafe.Pointer(&prevPID)))
	targetTID, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&targetPID)))
	if prevTID != 0 && uintptr(curTID) != prevTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), prevTID, 1)
	}
	if targetTID != 0 && uintptr(curTID) != targetTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), targetTID, 1)
	}
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	if prevTID != 0 && uintptr(curTID) != prevTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), prevTID, 0)
	}
	if targetTID != 0 && uintptr(curTID) != targetTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), targetTID, 0)
	}
	time.Sleep(250 * time.Millisecond)

	var rc winRect
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return false
	}
	pt := winPoint{
		X: int32(float64(w) * rx),
		Y: int32(float64(h) * ry),
	}
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
	time.Sleep(60 * time.Millisecond)
	return sendOSMouseButton(MouseLeft, hold)
}

func IsProcessNameRunning(names ...string) bool {
	if len(names) == 0 {
		return false
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return false
	}
	for {
		exeName := windows.UTF16ToString(pe.ExeFile[:])
		for _, want := range names {
			if strings.EqualFold(exeName, want) {
				return true
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return false
}

func IsWindowVisibleByRegex(classRegex, titleRegex string) bool {
	m, ok := FindMatchingWindow(classRegex, titleRegex)
	return ok && m.Visible && !m.Iconic
}

func RestoreAndMoveToPrimary(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	ico, _, _ := procIsIconic.Call(hwnd)
	if ico != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 60, 60, 0, 0, swpNoSize|swpNoActivate)
}

func acquireOSForeground(classRe, titleRe string, settle time.Duration) func() {
	win, ok := FindMatchingWindow(classRe, titleRe)
	if !ok || win.HWND == 0 {
		return func() {}
	}
	prevHWND, _, _ := procGetForegroundWindow.Call()
	curTID := windows.GetCurrentThreadId()
	var prevPID, targetPID uint32
	prevTID, _, _ := procGetWindowThreadProcessId.Call(prevHWND, uintptr(unsafe.Pointer(&prevPID)))
	targetTID, _, _ := procGetWindowThreadProcessId.Call(win.HWND, uintptr(unsafe.Pointer(&targetPID)))

	if prevTID != 0 && uintptr(curTID) != prevTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), prevTID, 1)
	}
	if targetTID != 0 && uintptr(curTID) != targetTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), targetTID, 1)
	}
	_, _, _ = procSetWindowPos.Call(win.HWND, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	_, _, _ = procSetForegroundWindow.Call(win.HWND)
	if prevTID != 0 && uintptr(curTID) != prevTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), prevTID, 0)
	}
	if targetTID != 0 && uintptr(curTID) != targetTID {
		_, _, _ = procAttachThreadInput.Call(uintptr(curTID), targetTID, 0)
	}
	var rc winRect
	if r, _, _ := procGetClientRect.Call(win.HWND, uintptr(unsafe.Pointer(&rc))); r != 0 {
		w := rc.Right - rc.Left
		h := rc.Bottom - rc.Top
		if w > 0 && h > 0 {
			pt := winPoint{X: w / 2, Y: h / 2}
			_, _, _ = procClientToScreen.Call(win.HWND, uintptr(unsafe.Pointer(&pt)))
			_, _, _ = procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
		}
	}
	if settle > 0 {
		time.Sleep(settle)
	}

	return func() {
		_, _, _ = procSetWindowPos.Call(win.HWND, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		if prevHWND != 0 && prevHWND != win.HWND {
			stillValid, _, _ := procIsWindow.Call(prevHWND)
			if stillValid != 0 {
				_, _, _ = procSetForegroundWindow.Call(prevHWND)
			}
		}
	}
}

func sendOSScancodeDown(vk int) bool {
	if vk == VKShift {
		vk = VKLShift
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0)
	if scan == 0 {
		return false
	}
	var down keyboardInput
	down.Type = inputKeyboard
	down.Ki.WScan = uint16(scan)
	down.Ki.DwFlags = keyeventfScancode
	r1, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&down)), unsafe.Sizeof(down))
	return r1 != 0
}

func sendOSScancodeUp(vk int) bool {
	if vk == VKShift {
		vk = VKLShift
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0)
	if scan == 0 {
		return false
	}
	var up keyboardInput
	up.Type = inputKeyboard
	up.Ki.WScan = uint16(scan)
	up.Ki.DwFlags = keyeventfScancode | keyeventfKeyUp
	r1, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up))
	return r1 != 0
}

func sendOSScancodeTap(vk int, hold time.Duration) bool {
	return sendOSScancodeHold(vk, hold)
}

func sendOSScancodeHold(vk int, hold time.Duration) bool {
	if !sendOSScancodeDown(vk) {
		return false
	}
	if hold > 0 {
		time.Sleep(hold)
	}
	_ = sendOSScancodeUp(vk)
	return true
}

func sendOSMouseButton(btn MouseButton, hold time.Duration) bool {
	if !sendOSMouseDown(btn) {
		return false
	}
	if hold > 0 {
		time.Sleep(hold)
	}
	return sendOSMouseUp(btn)
}

func mouseButtonFlags(btn MouseButton) (dnFlag, upFlag uint32) {
	switch btn {
	case MouseRight:
		return mouseeventfRightDn, mouseeventfRightUp
	case MouseMiddle:
		return mouseeventfMiddleDn, mouseeventfMiddleUp
	default:
		return mouseeventfLeftDn, mouseeventfLeftUp
	}
}

func sendOSMouseDown(btn MouseButton) bool {
	dnFlag, _ := mouseButtonFlags(btn)
	var dn mouseInput
	dn.Type = inputMouse
	dn.Mi.DwFlags = dnFlag
	r1, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&dn)), unsafe.Sizeof(dn))
	return r1 != 0
}

func sendOSMouseUp(btn MouseButton) bool {
	_, upFlag := mouseButtonFlags(btn)
	var up mouseInput
	up.Type = inputMouse
	up.Mi.DwFlags = upFlag
	r1, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up))
	return r1 != 0
}

func sendOSMouseDownAt(classRe, titleRe string, rx, ry float64, btn MouseButton) bool {
	win, ok := FindMatchingWindow(classRe, titleRe)
	if !ok || win.HWND == 0 {
		return false
	}
	var rc winRect
	if r, _, _ := procGetClientRect.Call(win.HWND, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return false
	}
	w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if w <= 0 || h <= 0 {
		return false
	}
	pt := winPoint{X: int32(float64(w) * rx), Y: int32(float64(h) * ry)}
	_, _, _ = procClientToScreen.Call(win.HWND, uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
	return sendOSMouseDown(btn)
}

func sendOSScancodeHoldChord(primaryVK, modVK int, hold time.Duration) bool {
	if primaryVK == VKShift {
		primaryVK = VKLShift
	}
	if modVK == VKShift {
		modVK = VKLShift
	}
	pScan, _, _ := procMapVirtualKeyW.Call(uintptr(primaryVK), 0)
	mScan, _, _ := procMapVirtualKeyW.Call(uintptr(modVK), 0)
	if pScan == 0 || mScan == 0 {
		return false
	}
	sendKey := func(scan uintptr, flags uint32) bool {
		var ki keyboardInput
		ki.Type = inputKeyboard
		ki.Ki.WScan = uint16(scan)
		ki.Ki.DwFlags = flags
		r, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&ki)), unsafe.Sizeof(ki))
		return r != 0
	}
	if !sendKey(mScan, keyeventfScancode) {
		return false
	}
	if !sendKey(pScan, keyeventfScancode) {
		_ = sendKey(mScan, keyeventfScancode|keyeventfKeyUp)
		return false
	}
	if hold > 0 {
		time.Sleep(hold)
	}
	_ = sendKey(pScan, keyeventfScancode|keyeventfKeyUp)
	_ = sendKey(mScan, keyeventfScancode|keyeventfKeyUp)
	return true
}

func sendOSMouseWheel(delta int) bool {
	if delta == 0 {
		return true
	}
	var mv mouseInput
	mv.Type = inputMouse
	mv.Mi.MouseData = uint32(int32(delta))
	mv.Mi.DwFlags = mouseeventfWheel
	r, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&mv)), unsafe.Sizeof(mv))
	return r != 0
}

func parkOSCursorInWindow(classRe, titleRe string) {
	if classRe == "" && titleRe == "" {
		return
	}
	win, ok := FindMatchingWindow(classRe, titleRe)
	if !ok || win.HWND == 0 {
		return
	}
	var rc winRect
	if r, _, _ := procGetClientRect.Call(win.HWND, uintptr(unsafe.Pointer(&rc))); r != 0 {
		w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
		if w > 0 && h > 0 {
			pt := winPoint{X: w / 2, Y: h / 2}
			_, _, _ = procClientToScreen.Call(win.HWND, uintptr(unsafe.Pointer(&pt)))
			_, _, _ = procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y))
		}
	}
}

func sendOSRelativeMouseMove(dx, dy, quantum int) bool {
	if quantum <= 0 {
		quantum = mouseStepQuantumPx
	}
	absX, absY := dx, dy
	if absX < 0 {
		absX = -absX
	}
	if absY < 0 {
		absY = -absY
	}
	maxAxis := max(absX, absY)
	steps := max((maxAxis+quantum-1)/quantum, 1)
	var sentX, sentY int
	ok := true
	for idx := 1; idx <= steps; idx++ {
		tx := (dx*idx + steps/2) / steps
		if dx < 0 {
			tx = (dx*idx - steps/2) / steps
		}
		ty := (dy*idx + steps/2) / steps
		if dy < 0 {
			ty = (dy*idx - steps/2) / steps
		}
		sdx, sdy := tx-sentX, ty-sentY
		sentX, sentY = tx, ty
		if sdx == 0 && sdy == 0 {
			continue
		}
		var mv mouseInput
		mv.Type = inputMouse
		mv.Mi.Dx = int32(sdx)
		mv.Mi.Dy = int32(sdy)
		mv.Mi.DwFlags = mouseeventfMove
		r, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&mv)), unsafe.Sizeof(mv))
		if r == 0 {
			ok = false
		}
		if idx < steps {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return ok
}

// PreventSystemSleep inhibits Windows sleep/screen-off during active tasks and returns a release closure.
func PreventSystemSleep() func() {
	_, _, _ = procSetThreadExecutionState.Call(esContinuous | esSystemRequired | esDisplayRequired)
	return func() {
		_, _, _ = procSetThreadExecutionState.Call(esContinuous)
	}
}

// CheckAutoHDR inspects DirectXUserGlobalSettings AutoHDREnable bitflags (MaaEnd #7521:
// 0x1 == 0 means explicitly disabled; 0x1 != 0 && 0x1000 != 0 means explicitly enabled).
func CheckAutoHDR(exeName string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\DirectX\UserGpuPreferences`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return false
	}
	for _, n := range names {
		if exeName != "" && !strings.EqualFold(filepath.Base(n), exeName) {
			continue
		}
		val, _, vErr := k.GetStringValue(n)
		if vErr != nil {
			continue
		}
		for _, part := range strings.Split(val, ";") {
			if after, ok := strings.CutPrefix(strings.TrimSpace(part), "AutoHDREnable="); ok {
				var mask int
				for _, ch := range after {
					if ch >= '0' && ch <= '9' {
						mask = mask*10 + int(ch-'0')
					}
				}
				if (mask&0x1) != 0 && (mask&0x1000) != 0 {
					return true
				}
				if (mask & 0x1) == 0 {
					return false
				}
			}
		}
	}
	return false
}

// MeasureWindowOcclusion samples a cols x rows grid via WindowFromPoint (which skips
// WS_EX_TRANSPARENT click-through desktop pets, MaaEnd #7869) and returns occluded ratio [0, 1].
func MeasureWindowOcclusion(hwnd uintptr, cols, rows int) float64 {
	if hwnd == 0 || cols <= 0 || rows <= 0 {
		return 0
	}
	var rc winRect
	_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return 0
	}
	var origin winPoint
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	occluded := 0
	total := cols * rows
	for r := range rows {
		sy := int(origin.Y) + (r*h+h/2)/rows
		for c := range cols {
			sx := int(origin.X) + (c*w+w/2)/cols
			packed := uintptr(uint32(int32(sx))) | (uintptr(uint32(int32(sy))) << 32)
			hit, _, _ := procWindowFromPoint.Call(packed)
			if hit != 0 && hit != hwnd {
				occluded++
			}
		}
	}
	return float64(occluded) / float64(total)
}

func CloseWindowGracefully(hwnd uintptr, timeout time.Duration) bool {
	if hwnd == 0 {
		return true
	}
	_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		valid, _, _ := procIsWindow.Call(hwnd)
		if valid == 0 {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

func getWindowString(proc *windows.LazyProc, hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := proc.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func queryProcessImagePath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}
