//go:build !windows

package platform

import (
	"runtime"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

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

func defaultOSControllerKind() contract.ControllerKind {
	if runtime.GOOS == "darwin" {
		return contract.ControllerMacOS
	}
	return contract.ControllerLinux
}

func NewWin32GameController(_ uintptr, _ int32) (*maa.Controller, error) {
	return nil, contract.NewFault(contract.ErrControllerFailed, "Win32 controller is only available on Windows")
}

func IsElevated() bool { return true }

func FindAllMatchingWindows(_, _ string) []WindowMatch { return nil }

func FindMatchingWindow(_, _ string) (WindowMatch, bool) { return WindowMatch{}, false }

func ClickWindowRelative(_ uintptr, _, _ float64, _ time.Duration) bool { return false }

func IsProcessNameRunning(_ ...string) bool { return false }

func IsWindowVisibleByRegex(_, _ string) bool { return false }

func RestoreAndMoveToPrimary(_ uintptr) {}

func acquireOSForeground(_, _ string, _ time.Duration) func() { return func() {} }

func sendOSScancodeDown(_ int) bool { return false }

func sendOSScancodeUp(_ int) bool { return false }

func sendOSScancodeTap(_ int, _ time.Duration) bool { return false }

func sendOSScancodeHold(_ int, _ time.Duration) bool { return false }

func sendOSScancodeHoldChord(_, _ int, _ time.Duration) bool { return false }

func sendOSMouseButton(_ MouseButton, _ time.Duration) bool { return false }

func sendOSMouseDown(_ MouseButton) bool { return false }

func sendOSMouseDownAt(_, _ string, _, _ float64, _ MouseButton) bool { return false }

func sendOSMouseUp(_ MouseButton) bool { return false }

func sendOSMouseWheel(_ int) bool { return false }

func parkOSCursorInWindow(_, _ string) {}

func sendOSRelativeMouseMove(_, _, _ int) bool { return false }

func PreventSystemSleep() func() { return func() {} }

func CheckAutoHDR(_ string) bool { return false }

func MeasureWindowOcclusion(_ uintptr, _, _ int) float64 { return 0 }

func CloseWindowGracefully(_ uintptr, _ time.Duration) bool { return true }
