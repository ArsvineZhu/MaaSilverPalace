//go:build !windows

package platform

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// StartParentWatch polls parent process liveness on POSIX and exits immediately if MXU terminates.
func StartParentWatch(pollInterval time.Duration, onOrphan func()) func() {
	initialPPID := os.Getppid()
	if initialPPID <= 1 {
		return func() {}
	}
	stopCh := make(chan struct{})
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				cur := os.Getppid()
				err := syscall.Kill(initialPPID, 0)
				if cur <= 1 || cur != initialPPID || errors.Is(err, syscall.ESRCH) {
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
