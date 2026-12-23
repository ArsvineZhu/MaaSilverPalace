//go:build !windows

package platform

import (
	"os/exec"
	"runtime"
	"syscall"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
)

func findInstallDirsInOSRegistry(_ config.ChannelSpec) []string {
	return nil
}

func spawnDetachedExecutable(exePath, workDir string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func openProtocolURLMediumIntegrity(rawURL string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "/usr/bin/open"
	}
	cmd := exec.Command(opener, rawURL)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func cleanupLauncherWindows(_ config.ChannelSpec) {}

func isTrayLauncherRunning() bool { return false }
