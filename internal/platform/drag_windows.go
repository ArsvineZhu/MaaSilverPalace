//go:build windows

package platform

import (
	"math"
	"time"
	"unsafe"
)

// sendOSDrag performs a smooth OS-level left-button drag across normalized client coordinates
// (rx1, ry1) -> (rx2, ry2) using SetCursorPos + SendInput so UE5 Slate drag-and-drop and
// World Map panning respond reliably (SendMessageWithCursorPos is ignored by Slate drag).
func sendOSDrag(classRe, titleRe string, rx1, ry1, rx2, ry2 float64, dur time.Duration) bool {
	if classRe == "" && titleRe == "" {
		return false
	}
	win, ok := FindMatchingWindow(classRe, titleRe)
	if !ok || win.HWND == 0 {
		return false
	}
	var rc winRect
	if r, _, _ := procGetClientRect.Call(win.HWND, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return false
	}
	cw, ch := float64(rc.Right-rc.Left), float64(rc.Bottom-rc.Top)
	if cw <= 0 || ch <= 0 {
		return false
	}
	pt1 := winPoint{X: int32(math.Round(cw * rx1)), Y: int32(math.Round(ch * ry1))}
	pt2 := winPoint{X: int32(math.Round(cw * rx2)), Y: int32(math.Round(ch * ry2))}
	_, _, _ = procClientToScreen.Call(win.HWND, uintptr(unsafe.Pointer(&pt1)))
	_, _, _ = procClientToScreen.Call(win.HWND, uintptr(unsafe.Pointer(&pt2)))

	_, _, _ = procSetCursorPos.Call(uintptr(pt1.X), uintptr(pt1.Y))
	time.Sleep(40 * time.Millisecond)

	var dn, up mouseInput
	dn.Type, dn.Mi.DwFlags = inputMouse, mouseeventfLeftDn
	if r, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&dn)), unsafe.Sizeof(dn)); r == 0 {
		return false
	}
	time.Sleep(40 * time.Millisecond)

	const steps = 18
	stepWait := max(dur/steps, 8*time.Millisecond)
	if rx1 > 0.75 && rx2 < rx1 {
		// L-shaped horizontal-first detach keeps UE5 right-sidebar SScrollBox from hijacking diagonal drags.
		midX := max(pt1.X-int32(math.Round(0.17*cw)), pt2.X)
		moveDragSegment(pt1.X, pt1.Y, midX, pt1.Y, 6, stepWait)
		moveDragSegment(midX, pt1.Y, pt2.X, pt2.Y, 12, stepWait)
	} else {
		moveDragSegment(pt1.X, pt1.Y, pt2.X, pt2.Y, steps, stepWait)
	}
	time.Sleep(60 * time.Millisecond)

	up.Type, up.Mi.DwFlags = inputMouse, mouseeventfLeftUp
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up))
	return true
}

func moveDragSegment(x1, y1, x2, y2 int32, steps int, stepWait time.Duration) {
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		sx := int32(math.Round(float64(x1) + float64(x2-x1)*t))
		sy := int32(math.Round(float64(y1) + float64(y2-y1)*t))
		_, _, _ = procSetCursorPos.Call(uintptr(sx), uintptr(sy))
		time.Sleep(stepWait)
	}
}
