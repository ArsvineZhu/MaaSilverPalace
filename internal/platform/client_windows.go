//go:build windows

package platform

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
)

func findInstallDirsInOSRegistry(spec config.ChannelSpec) []string {
	roots := []struct {
		key    registry.Key
		access uint32
	}{
		{registry.LOCAL_MACHINE, registry.QUERY_VALUE | registry.ENUMERATE_SUB_KEYS | registry.WOW64_32KEY},
		{registry.LOCAL_MACHINE, registry.QUERY_VALUE | registry.ENUMERATE_SUB_KEYS | registry.WOW64_64KEY},
		{registry.CURRENT_USER, registry.QUERY_VALUE | registry.ENUMERATE_SUB_KEYS},
	}
	const uninstallPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	seen := map[string]bool{}
	var dirs []string
	for _, rt := range roots {
		parent, err := registry.OpenKey(rt.key, uninstallPath, rt.access)
		if err != nil {
			continue
		}
		subNames, err := parent.ReadSubKeyNames(-1)
		_ = parent.Close()
		if err != nil {
			continue
		}
		for _, sub := range subNames {
			subKey, sErr := registry.OpenKey(rt.key, uninstallPath+`\`+sub, rt.access)
			if sErr != nil {
				continue
			}
			disp, _, _ := subKey.GetStringValue("DisplayName")
			instLoc, _, _ := subKey.GetStringValue("InstallLocation")
			dispIcon, _, _ := subKey.GetStringValue("DisplayIcon")
			_ = subKey.Close()

			hay := sub + " " + disp + " " + instLoc + " " + dispIcon
			if !matchesAnyToken(hay, spec.UninstallTokens) {
				continue
			}
			for _, baseDir := range []string{strings.Trim(instLoc, `"`), filepath.Dir(strings.Trim(strings.Split(dispIcon, ",")[0], `"`))} {
				clean := filepath.Clean(strings.TrimSpace(baseDir))
				if clean == "" || clean == "." || !isDir(clean) {
					continue
				}
				if !matchesChannelIdentity(spec, sub+" "+disp, clean) {
					continue
				}
				key := strings.ToLower(clean)
				if !seen[key] {
					seen[key] = true
					dirs = append(dirs, clean)
				}
			}
		}
	}
	return dirs
}

func matchesAnyToken(haystack string, tokens []string) bool {
	lower := strings.ToLower(haystack)
	for _, tok := range tokens {
		t := strings.ToLower(strings.TrimSpace(tok))
		if t != "" && strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

func spawnDetachedExecutable(exePath, workDir string) error {
	if isTrayMinimizedLauncher(exePath) {
		if shellOpenExecutable(exePath, workDir) == nil {
			return nil
		}
	}
	cmd := exec.Command(exePath)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
		return nil
	}
	return shellOpenExecutable(exePath, workDir)
}

func shellOpenExecutable(exePath, workDir string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(exePath)
	dir, _ := syscall.UTF16PtrFromString(workDir)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(dir)), 1)
	if r <= 32 {
		return syscall.Errno(r)
	}
	return nil
}

// isTrayMinimizedLauncher reports whether the channel Qt launcher process is already running
// minimized to the system tray with zero visible top-level windows (requiring ShellExecuteW re-exec).
func isTrayMinimizedLauncher(exePath string) bool {
	base := strings.ToLower(filepath.Base(exePath))
	return strings.Contains(base, "launcher") && isTrayLauncherRunning()
}

func isTrayLauncherRunning() bool {
	if !IsProcessNameRunning("SilverPalaceLauncherCN.exe", "SilverPalaceLauncherBilibili.exe", "SilverPalaceLauncherGlobal.exe", "Launcher.exe") {
		return false
	}
	return len(FindAllMatchingWindows(`^Qt.*QWindow.*$`, `^(白银之城.*|Silver\s*Palace.*)$`)) == 0
}

// openProtocolURLMediumIntegrity opens external launcher URLs (e.g. Steam/Epic) via ShellExecuteW
// or explorer.exe medium-integrity delegation so elevated runs do not break WebView2 (MaaEnd #7891).
func openProtocolURLMediumIntegrity(rawURL string) error {
	explorerPath := `C:\Windows\explorer.exe`
	if isFile(explorerPath) {
		cmd := exec.Command(explorerPath, rawURL)
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return nil
		}
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(rawURL)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if r <= 32 {
		return syscall.Errno(r)
	}
	return nil
}

func cleanupLauncherWindows(spec config.ChannelSpec) {
	clsRe := spec.LauncherClassRegex
	if clsRe == "" {
		clsRe = `^Qt.*`
	}
	titleRe := spec.LauncherTitleRegex
	if titleRe == "" {
		titleRe = `^(白银之城.*|Silver\s*Palace.*)$`
	}
	for _, win := range FindAllMatchingWindows(clsRe, titleRe) {
		if win.ExePath == "" || matchesChannelIdentity(spec, filepath.Base(win.ExePath), filepath.Dir(win.ExePath)) {
			RestoreAndMoveToPrimary(win.HWND)
			_ = CloseWindowGracefully(win.HWND, 3*time.Second)
		}
	}
}
