//go:build !windows

package platform

import "os"

func RedirectCrashStderr(_ string) (*os.File, error) {
	return nil, nil
}
