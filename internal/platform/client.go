package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type LaunchMode string

const (
	LaunchAttachExisting LaunchMode = "attach_existing"
	LaunchClientOrLaunch LaunchMode = "launch_if_needed"
	LaunchViaLauncher    LaunchMode = "via_launcher"
	LaunchCheckOnly      LaunchMode = "check_only"
)

type ClientInspection struct {
	Channel        contract.ChannelID `json:"channel"`
	Running        bool               `json:"running"`
	Elevated       bool               `json:"elevated"`
	WindowTitle    string             `json:"window_title,omitempty"`
	WindowClass    string             `json:"window_class,omitempty"`
	ClientWidth    int                `json:"client_width,omitempty"`
	ClientHeight   int                `json:"client_height,omitempty"`
	ExecutablePath string             `json:"executable_path,omitempty"`
	LauncherPath   string             `json:"launcher_path,omitempty"`
	ClientPath     string             `json:"client_path,omitempty"`
	InstallDir     string             `json:"install_dir,omitempty"`
	HasBilibiliSDK bool               `json:"has_bilibili_sdk"`
}

// InspectClient detects running SilverPalace windows, auto-distinguishes Bilibili SDK (`PCGameSDK.dll`)
// vs Official CN vs Global installs, and locates launcher and client executables.
func InspectClient(cfg config.Snapshot, requested contract.ChannelID, explicitPath string) ClientInspection {
	spec, ok := cfg.ChannelByID(string(requested))
	if !ok && len(cfg.Channels) > 0 {
		spec = cfg.Channels[0]
	}
	res := ClientInspection{
		Channel:        contract.ChannelID(spec.ID),
		Elevated:       IsElevated(),
		HasBilibiliSDK: spec.HasBilibiliSDK,
	}

	if win, matched := FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex); matched {
		res.Running = true
		res.WindowTitle = win.Title
		res.WindowClass = win.ClassName
		res.ClientWidth = win.Width
		res.ClientHeight = win.Height
		res.ExecutablePath = win.ExePath
		res.ClientPath = win.ExePath
		if win.ExePath != "" {
			res.InstallDir = filepath.Dir(win.ExePath)
			if detected, ok := detectChannelBySDKFiles(cfg, res.InstallDir); ok {
				res.Channel = detected
				res.HasBilibiliSDK = detected == contract.ChannelBilibiliCN
			}
		}
		return res
	}

	return inspectInstallSpec(spec, cfg, res, explicitPath)
}

func inspectInstallSpec(spec config.ChannelSpec, cfg config.Snapshot, res ClientInspection, explicitPath string) ClientInspection {
	installDir, launcherPath, clientPath := resolveChannelInstall(spec, explicitPath)
	res.InstallDir = installDir
	res.LauncherPath = launcherPath
	res.ClientPath = clientPath
	if res.HasBilibiliSDK {
		if launcherPath != "" {
			res.ExecutablePath = launcherPath
		} else {
			res.ExecutablePath = clientPath
		}
	} else {
		if clientPath != "" {
			res.ExecutablePath = clientPath
		} else {
			res.ExecutablePath = launcherPath
		}
	}

	if detected, ok := detectChannelBySDKFiles(cfg, installDir, filepath.Dir(clientPath)); ok {
		res.Channel = detected
		res.HasBilibiliSDK = detected == contract.ChannelBilibiliCN
	}
	return res
}

func inspectClientInstall(cfg config.Snapshot, requested contract.ChannelID, explicitPath string) ClientInspection {
	spec, ok := cfg.ChannelByID(string(requested))
	if !ok && len(cfg.Channels) > 0 {
		spec = cfg.Channels[0]
	}
	res := ClientInspection{
		Channel:        contract.ChannelID(spec.ID),
		Elevated:       IsElevated(),
		HasBilibiliSDK: spec.HasBilibiliSDK,
	}
	return inspectInstallSpec(spec, cfg, res, explicitPath)
}

// LaunchOrAttach enforces UIPI elevation on Windows and attaches to or launches the target channel client.
func LaunchOrAttach(cfg config.Snapshot, ch contract.ChannelID, mode LaunchMode, explicitPath string, dryRun bool) (ClientInspection, error) {
	info := InspectClient(cfg, ch, explicitPath)
	if !info.Elevated {
		return info, contract.NewFault(
			contract.ErrUIPIPermissionDenied,
			"administrator privileges are required on Windows to interact with UnrealWindow (UIPI)",
		)
	}
	if info.Running || dryRun || mode == LaunchCheckOnly {
		return info, nil
	}
	if mode == LaunchAttachExisting {
		return info, contract.NewFault(
			contract.ErrWindowNotFound,
			fmt.Sprintf("SilverPalace (%s) is not running and launch mode is attach_existing", ch),
		)
	}
	spec, ok := cfg.ChannelByID(string(ch))
	if !ok {
		return info, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown channel %q", ch))
	}
	if spec.ProtocolURL != "" {
		if err := openProtocolURLMediumIntegrity(spec.ProtocolURL); err != nil {
			return info, contract.WrapFault(contract.ErrControllerFailed, "open channel protocol url", err)
		}
		return info, nil
	}
	// Bilibili client requires launcher IPC, and tray-minimized CN/Global launchers must be restored via launcher flow.
	if (ch == contract.ChannelBilibiliCN || info.HasBilibiliSDK || (info.LauncherPath != "" && isTrayLauncherRunning())) && mode == LaunchClientOrLaunch {
		mode = LaunchViaLauncher
	}
	if mode == LaunchViaLauncher {
		return launchViaLauncherAndWait(cfg, spec, info)
	}
	return launchClientAndWait(cfg, spec, info)
}

func launchViaLauncherAndWait(cfg config.Snapshot, spec config.ChannelSpec, info ClientInspection) (ClientInspection, error) {
	win, found := findChannelLauncherWindow(spec)
	if !found {
		launcherExe := info.LauncherPath
		if launcherExe == "" {
			launcherExe = info.ExecutablePath
		}
		if launcherExe == "" {
			return info, contract.NewFault(
				contract.ErrWindowNotFound,
				fmt.Sprintf("could not locate launcher executable for channel %s; specify path in local.toml or open launcher manually", spec.ID),
			)
		}
		if err := spawnDetachedExecutable(launcherExe, filepath.Dir(launcherExe)); err != nil {
			return info, contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("spawn launcher %s", launcherExe), err)
		}
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			if w, ok := findChannelLauncherWindow(spec); ok {
				win = w
				found = true
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if !found {
			return info, contract.NewFault(
				contract.ErrWindowNotFound,
				fmt.Sprintf("launcher window did not appear within 25s for channel %s (%s)", spec.ID, launcherExe),
			)
		}
		time.Sleep(2500 * time.Millisecond)
	} else {
		time.Sleep(300 * time.Millisecond)
	}

	startX := spec.LauncherStartX
	startY := spec.LauncherStartY
	if startX <= 0 || startX >= 1 {
		startX = 0.860
	}
	if startY <= 0 || startY >= 1 {
		startY = 0.801
	}
	hold := time.Duration(max(cfg.Input.MouseHoldMs, 40)) * time.Millisecond
	if !ClickWindowRelative(win.HWND, startX, startY, hold) {
		return info, contract.NewFault(
			contract.ErrControllerFailed,
			fmt.Sprintf("failed to click Start Game button on launcher window for channel %s", spec.ID),
		)
	}
	clicks := 1
	lastClick := time.Now()
	return waitForGameWindow(spec, info, func() {
		if clicks >= 3 || time.Since(lastClick) < 8*time.Second {
			return
		}
		if IsProcessNameRunning("SilverPalaceClient.exe", "SilverPalaceClient-Win64-Shipping.exe") {
			return
		}
		if lw, ok := findChannelLauncherWindow(spec); ok {
			if ClickWindowRelative(lw.HWND, startX, startY, hold) {
				clicks++
				lastClick = time.Now()
			}
		}
	})
}

func launchClientAndWait(cfg config.Snapshot, spec config.ChannelSpec, info ClientInspection) (ClientInspection, error) {
	if info.ClientPath == "" {
		return launchViaLauncherAndWait(cfg, spec, info)
	}
	if err := spawnDetachedExecutable(info.ClientPath, filepath.Dir(info.ClientPath)); err != nil {
		return info, contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("spawn client %s", info.ClientPath), err)
	}
	return waitForGameWindow(spec, info, nil)
}

func waitForGameWindow(spec config.ChannelSpec, info ClientInspection, onTick func()) (ClientInspection, error) {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if gw, ok := FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex); ok && gw.Width > 0 && gw.Height > 0 {
			time.Sleep(3 * time.Second)
			if stable, stillOK := FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex); stillOK && stable.Width > 0 && stable.Height > 0 {
				info.Running = true
				info.WindowTitle = stable.Title
				info.WindowClass = stable.ClassName
				info.ClientWidth = stable.Width
				info.ClientHeight = stable.Height
				if stable.ExePath != "" {
					info.ExecutablePath = stable.ExePath
					info.ClientPath = stable.ExePath
				}
				return info, nil
			}
		}
		if onTick != nil {
			onTick()
		}
		time.Sleep(500 * time.Millisecond)
	}
	return info, contract.NewFault(
		contract.ErrWindowNotFound,
		fmt.Sprintf("game window did not stay ready within 60s for channel %s", spec.ID),
	)
}

func findChannelLauncherWindow(spec config.ChannelSpec) (WindowMatch, bool) {
	clsRe := spec.LauncherClassRegex
	if clsRe == "" {
		clsRe = `^Qt.*QWindow.*$`
	}
	titleRe := spec.LauncherTitleRegex
	if titleRe == "" {
		titleRe = `^(白银之城.*|Silver\s*Palace.*)$`
	}
	matches := FindAllMatchingWindows(clsRe, titleRe)
	return selectChannelLauncherMatch(spec, matches)
}

// selectChannelLauncherMatch 按渠道身份筛选启动器窗口；当唯一候选的 ExePath 已知且已被明确否决为其他渠道时，禁止兜底绑定。
func selectChannelLauncherMatch(spec config.ChannelSpec, matches []WindowMatch) (WindowMatch, bool) {
	if len(matches) == 0 {
		return WindowMatch{}, false
	}
	for _, m := range matches {
		if m.ExePath != "" && matchesChannelIdentity(spec, filepath.Base(m.ExePath), filepath.Dir(m.ExePath)) {
			return m, true
		}
	}
	if len(matches) == 1 && matches[0].ExePath == "" {
		return matches[0], true
	}
	return WindowMatch{}, false
}

// CloseClient sends graceful WM_CLOSE to the game window and optionally closes the launcher
// (cleaning up orphaned Qt WebEngine child processes).
func CloseClient(cfg config.Snapshot, ch contract.ChannelID, closeLauncher bool, timeout time.Duration, dryRun bool) (bool, error) {
	spec, ok := cfg.ChannelByID(string(ch))
	if !ok && len(cfg.Channels) > 0 {
		spec = cfg.Channels[0]
	}
	win, matched := FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex)
	if !matched {
		return true, nil
	}
	if dryRun {
		return true, nil
	}
	closed := CloseWindowGracefully(win.HWND, timeout)
	if closeLauncher {
		cleanupLauncherWindows(spec)
	}
	return closed, nil
}

func isBilibiliFolderName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if !strings.Contains(low, "bili") {
		return false
	}
	return strings.Contains(low, "silver") || strings.Contains(low, "白银")
}

func hasBilibiliMarkers(dir string) bool {
	if dir == "" || dir == "." {
		return false
	}
	cur := filepath.Clean(dir)
	for range 16 {
		if cur == "" || cur == "." {
			break
		}
		if isBilibiliFolderName(filepath.Base(cur)) {
			return true
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	probes := []string{
		dir,
		filepath.Dir(dir),
		filepath.Join(dir, "SilverPalace", "Binaries", "Win64"),
		filepath.Join(dir, "SilverPalace", "Plugins"),
		filepath.Join(dir, "Game", "Silver Palace BiliBili"),
		filepath.Join(dir, "Game", "Silver Palace BiliBili", "SilverPalace", "Binaries", "Win64"),
	}
	for _, d := range probes {
		if isFile(filepath.Join(d, "PCGameSDK.dll")) || isFile(filepath.Join(d, "BLPlatform64.dll")) {
			return true
		}
		if strings.HasSuffix(strings.ToLower(d), "silver palace bilibili") && isDir(d) {
			return true
		}
	}
	return false
}

func isGlobalFolderName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if !strings.Contains(low, "global") {
		return false
	}
	return strings.Contains(low, "silver") || strings.Contains(low, "白银")
}

// hasGlobalMarkers 向上遍历父目录至根目录，兼容版本子目录及多层 UE5 Shipping 路径。
func hasGlobalMarkers(dir string) bool {
	if dir == "" || dir == "." {
		return false
	}
	cur := filepath.Clean(dir)
	for range 16 {
		if cur == "" || cur == "." {
			break
		}
		if isGlobalFolderName(filepath.Base(cur)) {
			return true
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return false
}

func matchesChannelIdentity(spec config.ChannelSpec, keyAndName, baseDir string) bool { //nolint:unparam // keyAndName is populated on Windows by client_windows.go registry discovery.
	lowKey := strings.ToLower(keyAndName)
	isBili := strings.Contains(lowKey, "bili") || hasBilibiliMarkers(baseDir)
	isGlobal := strings.Contains(lowKey, "global") || hasGlobalMarkers(baseDir)
	switch contract.ChannelID(spec.ID) {
	case contract.ChannelBilibiliCN:
		return isBili
	case contract.ChannelGlobal:
		return isGlobal
	case contract.ChannelOfficialCN:
		return !isBili && !isGlobal
	default:
		return true
	}
}

func detectChannelBySDKFiles(cfg config.Snapshot, dirs ...string) (contract.ChannelID, bool) {
	for _, dir := range dirs {
		if dir == "" || dir == "." {
			continue
		}
		if hasBilibiliMarkers(dir) {
			return contract.ChannelBilibiliCN, true
		}
		if hasGlobalMarkers(dir) {
			return contract.ChannelGlobal, true
		}
		for _, d := range []string{dir, filepath.Dir(dir)} {
			for _, ch := range cfg.Channels {
				if ch.SDKMarkerDLL != "" && isFile(filepath.Join(d, ch.SDKMarkerDLL)) {
					return contract.ChannelID(ch.ID), true
				}
			}
		}
	}
	return "", false
}

func resolveChannelInstall(spec config.ChannelSpec, explicitPath string) (installDir, launcherPath, clientPath string) {
	var candidates []string
	if explicitPath != "" {
		if isFile(explicitPath) {
			base := filepath.Dir(explicitPath)
			lower := strings.ToLower(filepath.Base(explicitPath))
			if strings.Contains(lower, "launcher") {
				return base, explicitPath, findClientUnderDir(base, spec)
			}
			parent := filepath.Dir(base)
			if lp := findLauncherUnderDir(parent, spec); lp != "" {
				return parent, lp, explicitPath
			}
			return base, findLauncherUnderDir(base, spec), explicitPath
		}
		if isDir(explicitPath) {
			candidates = append(candidates, explicitPath)
		}
	}

	candidates = append(candidates, findInstallDirsInOSRegistry(spec)...)
	for _, drive := range []string{"C:", "D:", "E:", "F:"} {
		for _, rel := range commonChannelDirs(contract.ChannelID(spec.ID)) {
			cand := filepath.Join(drive+`\`, rel)
			if isDir(cand) && matchesChannelIdentity(spec, "", cand) {
				candidates = append(candidates, cand)
			}
		}
	}

	for _, root := range candidates {
		lp := findLauncherUnderDir(root, spec)
		cp := findClientUnderDir(root, spec)
		if lp != "" || cp != "" {
			return root, lp, cp
		}
	}
	return "", "", ""
}

func commonChannelDirs(ch contract.ChannelID) []string {
	switch ch {
	case contract.ChannelBilibiliCN:
		return []string{
			"SilverPalaceLauncherBilibili",
			`Program Files\SilverPalaceLauncherBilibili`,
			`Games\SilverPalaceLauncherBilibili`,
			"SilverPalaceBili",
			"SilverPalace_Bili",
		}
	case contract.ChannelGlobal:
		return []string{
			"SilverPalaceLauncherGlobal",
			`Program Files\SilverPalaceLauncherGlobal`,
			`Games\SilverPalaceLauncherGlobal`,
		}
	default:
		return []string{
			"SilverPalaceLauncherCN",
			`Program Files\SilverPalaceLauncherCN`,
			`Games\SilverPalaceLauncherCN`,
		}
	}
}

func findLauncherUnderDir(root string, spec config.ChannelSpec) string {
	for _, name := range []string{spec.LauncherExe, "Launcher.exe"} {
		if name == "" {
			continue
		}
		cand := filepath.Join(root, name)
		if isFile(cand) {
			return cand
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		sub := filepath.Join(root, ent.Name())
		subFiles, sErr := os.ReadDir(sub)
		if sErr != nil {
			continue
		}
		for _, sf := range subFiles {
			if sf.IsDir() {
				continue
			}
			low := strings.ToLower(sf.Name())
			if strings.HasPrefix(low, "silverpalacelauncher") && strings.HasSuffix(low, ".exe") {
				return filepath.Join(sub, sf.Name())
			}
		}
	}
	return ""
}

func findClientUnderDir(root string, spec config.ChannelSpec) string {
	if fromConf := readClientFromAppConf(root, spec); fromConf != "" {
		return fromConf
	}
	relPaths := []string{
		filepath.Join("Silver Palace", "SilverPalaceClient.exe"),
		filepath.Join("Game", "Silver Palace BiliBili", "SilverPalaceClient.exe"),
		filepath.Join("Silver Palace BiliBili", "SilverPalaceClient.exe"),
		filepath.Join("Game", "Silver Palace", "SilverPalaceClient.exe"),
		"SilverPalaceClient.exe",
		"SilverPalace.exe",
	}
	if spec.ClientExe != "" {
		relPaths = append([]string{spec.ClientExe}, relPaths...)
	}
	for _, rel := range relPaths {
		cand := filepath.Join(root, rel)
		if isFile(cand) {
			return cand
		}
	}
	return ""
}

func readClientFromAppConf(root string, spec config.ChannelSpec) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		confPath := filepath.Join(root, ent.Name(), "app.conf.dat")
		raw, rErr := os.ReadFile(confPath)
		if rErr != nil {
			continue
		}
		firstLine := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
		var items []map[string]any
		if json.Unmarshal([]byte(firstLine), &items) != nil {
			continue
		}
		for _, item := range items {
			gameDir, ok := item["SilverPalacerPath"].(string)
			if !ok || strings.TrimSpace(gameDir) == "" {
				continue
			}
			for _, exe := range []string{spec.ClientExe, "SilverPalaceClient.exe", "SilverPalace.exe"} {
				if exe == "" {
					continue
				}
				cand := filepath.Join(filepath.FromSlash(gameDir), exe)
				if isFile(cand) {
					return cand
				}
			}
		}
	}
	return ""
}
