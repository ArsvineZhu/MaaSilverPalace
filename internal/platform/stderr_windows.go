//go:build windows

package platform

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// RedirectCrashStderr redirects both Windows STD_ERROR_HANDLE and Go os.Stderr
// to <userDataDir>/debug/maasp.stderr.log so runtime panics and native crashes persist on disk.
func RedirectCrashStderr(userDataDir string) (*os.File, error) {
	logPath := filepath.Join(userDataDir, "debug", "maasp.stderr.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
	os.Stderr = f
	return f, nil
}
