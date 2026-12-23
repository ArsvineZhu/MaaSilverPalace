//go:build !windows

package platform

import "time"

func sendOSDrag(_, _ string, _, _, _, _ float64, _ time.Duration) bool { return false }
