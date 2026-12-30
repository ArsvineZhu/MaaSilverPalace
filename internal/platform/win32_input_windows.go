//go:build windows

package platform

import (
	"regexp"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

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

// ClickWindowRelative 激活目标窗口并点击其客户区相对比例位置 (rx, ry)。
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

func isOSWindowForeground(classRe, titleRe *regexp.Regexp) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return false
	}
	if classRe != nil && !classRe.MatchString(getWindowString(procGetClassNameW, fg)) {
		return false
	}
	if titleRe != nil && !titleRe.MatchString(getWindowString(procGetWindowTextW, fg)) {
		return false
	}
	return true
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
			time.Sleep(5 * time.Millisecond)
		}
	}
	return ok
}
