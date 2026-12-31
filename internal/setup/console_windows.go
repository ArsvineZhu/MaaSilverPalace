//go:build windows

package setup

import "golang.org/x/sys/windows"

var (
	kernel32DLL        = windows.NewLazySystemDLL("kernel32.dll")
	procSetConsoleOut  = kernel32DLL.NewProc("SetConsoleOutputCP")
	procSetConsoleInCP = kernel32DLL.NewProc("SetConsoleCP")
)

const utf8CodePage = 65001

// initConsole 切换 Windows 控制台为 UTF-8 并尝试开启 VT 虚拟终端序列。
func initConsole() bool {
	_, _, _ = procSetConsoleOut.Call(utf8CodePage)
	_, _, _ = procSetConsoleInCP.Call(utf8CodePage)

	stdout := windows.Handle(windows.Stdout)
	var mode uint32
	if err := windows.GetConsoleMode(stdout, &mode); err != nil {
		return false
	}
	if err := windows.SetConsoleMode(stdout, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return false
	}
	return true
}

func isInteractiveStdin() bool {
	stdin := windows.Handle(windows.Stdin)
	var mode uint32
	return windows.GetConsoleMode(stdin, &mode) == nil
}
