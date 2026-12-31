//go:build !windows

package setup

import "os"

// initConsole 判断非 Windows 终端标准输出是否为 TTY。
func initConsole() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func isInteractiveStdin() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
