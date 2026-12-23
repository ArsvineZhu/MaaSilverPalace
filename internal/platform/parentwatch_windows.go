//go:build windows

package platform

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// StartParentWatch monitors the MXU/host parent process handle via SYNCHRONIZE
// (avoiding Windows PID-reuse false negatives) and terminates immediately on parent death.
func StartParentWatch(pollInterval time.Duration, onOrphan func()) func() {
	ppid := os.Getppid()
	if ppid <= 0 {
		return func() {}
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(ppid))
	if err != nil {
		return func() {}
	}
	stopCh := make(chan struct{})
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	go func() {
		defer func() { _ = windows.CloseHandle(handle) }()
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				event, waitErr := windows.WaitForSingleObject(handle, 0)
				if waitErr != nil || event == windows.WAIT_OBJECT_0 {
					if onOrphan != nil {
						onOrphan()
					}
					os.Exit(0)
				}
			}
		}
	}()
	return func() { close(stopCh) }
}
