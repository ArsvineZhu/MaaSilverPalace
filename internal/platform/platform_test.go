package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func TestViewportMultiAspectProjectionAndRedlineGuard(t *testing.T) {
	vp := NewViewport(config.Default().Viewport)

	// 1080p 16:9 exact 1.5x scaling across all anchors.
	p1080 := vp.MapPoint(contract.Point{X: 640, Y: 360}, 1920, 1080, contract.AnchorCenter)
	if p1080.X != 960 || p1080.Y != 540 {
		t.Fatalf("1080p center = %+v, want (960, 540)", p1080)
	}

	// Ultrawide 2560x1080 (21:9): height scale = 1.5, HUD width = 1920, side pillar = 320 px.
	leftPt := vp.MapPoint(contract.Point{X: 100, Y: 100}, 2560, 1080, contract.AnchorLeft)
	centerPt := vp.MapPoint(contract.Point{X: 640, Y: 360}, 2560, 1080, contract.AnchorCenter)
	rightPt := vp.MapPoint(contract.Point{X: 1180, Y: 40}, 2560, 1080, contract.AnchorRight)
	if leftPt.X != 150 || centerPt.X != 1280 || rightPt.X != 2410 {
		t.Fatalf("21:9 anchor projections unexpected: left=%+v center=%+v right=%+v", leftPt, centerPt, rightPt)
	}

	// Top-right stamina '+' guard zone in 720p (x >= 1000, y < 65) and 21:9 ultrawide.
	if err := vp.AssertClickSafe(950, 40, 1280, 720, false); err != nil {
		t.Fatalf("safe click outside redline rejected: %v", err)
	}
	errBlocked := vp.AssertClickSafe(1120, 36, 1280, 720, false)
	if !contract.IsRedline(errBlocked) {
		t.Fatalf("expected top-right '+' click to trigger SAFETY_REDLINE_BLOCKED, got %v", errBlocked)
	}
	if err := vp.AssertClickSafe(1179, 42, 1280, 720, true); err != nil {
		t.Fatalf("explicitly whitelisted Home icon click should pass when allowRedline=true: %v", err)
	}
	errUltrawide := vp.AssertClickSafe(2450, 45, 2560, 1080, false)
	if !contract.IsRedline(errUltrawide) {
		t.Fatalf("expected ultrawide right-anchored '+' zone to block, got %v", errUltrawide)
	}
}

func TestDiscoverPathsReadWriteSplitAndLocaleEnv(t *testing.T) {
	installDir := t.TempDir()
	userDir := t.TempDir()
	t.Setenv("PI_USER_DATA_DIR", userDir)
	t.Setenv("PI_RESOURCE", `{"name":"Global-EN"}`)
	t.Setenv("PI_CONTROLLER", `{"name":"Linux-Gamescope","type":"Linux"}`)

	paths := DiscoverPaths(installDir, "")
	if paths.InstallDir != installDir {
		t.Fatalf("InstallDir = %q, want %q", paths.InstallDir, installDir)
	}
	if paths.UserDataDir != userDir {
		t.Fatalf("UserDataDir = %q, want PI_USER_DATA_DIR %q", paths.UserDataDir, userDir)
	}
	if paths.ActiveLocale() != contract.LocaleENUS {
		t.Fatalf("ActiveLocale() = %q, want en_us", paths.ActiveLocale())
	}
	if paths.ControllerKind() != contract.ControllerLinux {
		t.Fatalf("ControllerKind() = %q, want linux", paths.ControllerKind())
	}
}

func TestDiscoverPathsFromAssetsSubdirForMSE(t *testing.T) {
	repo := t.TempDir()
	assetsDir := filepath.Join(repo, "assets")
	if err := os.MkdirAll(filepath.Join(assetsDir, "resource", "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "dist", "gui", "maafw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "interface.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, ok := walkUpForMarker(assetsDir)
	if !ok || root != repo {
		t.Fatalf("walkUpForMarker(assets) = (%q, %v), want (%q, true)", root, ok, repo)
	}
	if _, isBundle := walkUpForReleaseBundle(assetsDir); isBundle {
		t.Fatalf("assets subdir without data/ must not be treated as release bundle")
	}
	t.Setenv("MAAFW_BINARY_PATH", "")
	paths := DiscoverPaths(root, "")
	wantLib := filepath.Join(repo, "dist", "gui", "maafw")
	if paths.MaaFWLibDir != wantLib {
		t.Fatalf("MaaFWLibDir = %q, want %q", paths.MaaFWLibDir, wantLib)
	}
}

func TestDiagStreamRotationAndPanicCapture(t *testing.T) {
	userDir := t.TempDir()
	ds, err := NewDiagStream(userDir, config.DiagConfig{
		MaxStreamBytes: 512,
		BackupCount:    2,
		ParentPollMs:   500,
	})
	if err != nil {
		t.Fatalf("NewDiagStream failed: %v", err)
	}
	defer func() { _ = ds.Close() }()

	payload := strings.Repeat("x", 600)
	for i := range 120 {
		ds.Emit("ariadne", "step", map[string]any{"iter": i, "pad": payload})
	}
	ds.RecordPanic("host", "simulated fault")
	ds.Sync()

	raw, err := os.ReadFile(ds.Path())
	if err != nil {
		t.Fatalf("read diag.jsonl: %v", err)
	}
	if !strings.Contains(string(raw), `"panic"`) {
		t.Fatalf("expected panic record in current diag.jsonl, got %s", string(raw))
	}
	if _, err := os.Stat(ds.Path() + ".1"); err != nil {
		t.Fatalf("expected rotated backup diag.jsonl.1 to exist: %v", err)
	}
}

func TestClientInspectionDistinguishesOfficialAndBilibiliSDK(t *testing.T) {
	cfg := config.Default()

	// Case 1: Official CN directory (no PCGameSDK.dll).
	offDir := t.TempDir()
	offExe := filepath.Join(offDir, "SilverPalace.exe")
	if err := os.WriteFile(offExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	offInfo := inspectClientInstall(cfg, contract.ChannelOfficialCN, offExe)
	if offInfo.Channel != contract.ChannelOfficialCN || offInfo.HasBilibiliSDK {
		t.Fatalf("Official client misclassified: %+v", offInfo)
	}

	// Case 2: Bilibili CN directory (PCGameSDK.dll alongside SilverPalace.exe auto-upgrades channel).
	biliDir := t.TempDir()
	biliExe := filepath.Join(biliDir, "SilverPalace.exe")
	if err := os.WriteFile(biliExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(biliDir, "PCGameSDK.dll"), []byte("SDK"), 0o644); err != nil {
		t.Fatal(err)
	}
	biliInfo := inspectClientInstall(cfg, contract.ChannelOfficialCN, biliExe)
	if biliInfo.Channel != contract.ChannelBilibiliCN || !biliInfo.HasBilibiliSDK {
		t.Fatalf("Bilibili client not auto-detected from PCGameSDK.dll: %+v", biliInfo)
	}

	// Case 3: Official CN layout (Launcher.exe + app.conf.dat + Silver Palace\SilverPalaceClient.exe).
	cnRoot := filepath.Join(t.TempDir(), "SilverPalaceLauncherCN")
	cnVer := filepath.Join(cnRoot, "1.2.8.2416")
	cnGame := filepath.Join(cnRoot, "Silver Palace")
	if err := os.MkdirAll(cnVer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cnGame, 0o755); err != nil {
		t.Fatal(err)
	}
	cnLauncher := filepath.Join(cnRoot, "Launcher.exe")
	cnClient := filepath.Join(cnGame, "SilverPalaceClient.exe")
	for _, p := range []string{cnLauncher, cnClient} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	confJSON := `[{"SilverPalacerPath":"` + filepath.ToSlash(cnGame) + `"}]` + "\ndeadbeef\n"
	if err := os.WriteFile(filepath.Join(cnVer, "app.conf.dat"), []byte(confJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	cnInfo := inspectClientInstall(cfg, contract.ChannelOfficialCN, cnRoot)
	if cnInfo.LauncherPath != cnLauncher || cnInfo.ClientPath != cnClient || cnInfo.HasBilibiliSDK {
		t.Fatalf("Official CN layout mismatch: %+v", cnInfo)
	}

	// Case 4: Bilibili CN layout (SilverPalaceLauncherBilibili\Launcher.exe + Game\Silver Palace BiliBili\SilverPalaceClient.exe).
	biliRoot := filepath.Join(t.TempDir(), "SilverPalaceLauncherBilibili")
	biliGame := filepath.Join(biliRoot, "Game", "Silver Palace BiliBili")
	if err := os.MkdirAll(biliGame, 0o755); err != nil {
		t.Fatal(err)
	}
	biliLauncher := filepath.Join(biliRoot, "Launcher.exe")
	biliClient := filepath.Join(biliGame, "SilverPalaceClient.exe")
	for _, p := range []string{biliLauncher, biliClient} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	biliLayout := inspectClientInstall(cfg, contract.ChannelBilibiliCN, biliRoot)
	if biliLayout.LauncherPath != biliLauncher || biliLayout.ClientPath != biliClient || !biliLayout.HasBilibiliSDK {
		t.Fatalf("Bilibili CN layout mismatch: %+v", biliLayout)
	}

	// Case 5: Channel disambiguation rejects cross-channel matches.
	offSpec, _ := cfg.ChannelByID(string(contract.ChannelOfficialCN))
	biliSpec, _ := cfg.ChannelByID(string(contract.ChannelBilibiliCN))
	if matchesChannelIdentity(offSpec, "", biliRoot) {
		t.Fatal("official_cn must reject Bilibili install directory")
	}
	if matchesChannelIdentity(biliSpec, "", cnRoot) {
		t.Fatal("bilibili_cn must reject Official CN install directory")
	}
	if !matchesChannelIdentity(biliSpec, "SilverPalace Bilibili", offDir) {
		t.Fatal("bilibili_cn must accept matching display/key name")
	}
	if matchesChannelIdentity(offSpec, "SilverPalace Bilibili", offDir) {
		t.Fatal("official_cn must reject Bilibili display/key name")
	}

	// Case 6: LaunchCheckOnly and dry-run LaunchViaLauncher return cleanly without spawning.
	if _, err := LaunchOrAttach(cfg, contract.ChannelOfficialCN, LaunchCheckOnly, cnRoot, false); err != nil && IsElevated() {
		t.Fatalf("LaunchCheckOnly unexpectedly failed: %v", err)
	}
	if _, err := LaunchOrAttach(cfg, contract.ChannelBilibiliCN, LaunchViaLauncher, biliRoot, true); err != nil && IsElevated() {
		t.Fatalf("LaunchViaLauncher dry-run unexpectedly failed: %v", err)
	}

	if vk, ok := ResolveVK("F2"); !ok || vk != VKF2 {
		t.Fatalf("ResolveVK(F2) = (%d, %v), want (%d, true)", vk, ok, VKF2)
	}
}

func TestClickJitterDiskBoundsAndRedlinePreservation(t *testing.T) {
	vp := NewViewport(config.Default().Viewport)
	const radius = 4
	seenOffset := false
	for range 200 {
		jx, jy := jitterClickPoint(640, 360, 1280, 720, 720, radius)
		dx := jx - 640
		dy := jy - 360
		if dx*dx+dy*dy > radius*radius {
			t.Fatalf("jittered point (%d,%d) escaped radius %d from (640,360)", jx, jy, radius)
		}
		if dx != 0 || dy != 0 {
			seenOffset = true
		}
	}
	if !seenOffset {
		t.Fatal("expected jitterClickPoint to produce non-zero offsets across 200 samples")
	}
	// Disabled jitter returns exact coordinate.
	if jx, jy := jitterClickPoint(640, 360, 1280, 720, 720, 0); jx != 640 || jy != 360 {
		t.Fatalf("radius=0 returned (%d,%d), want exact (640,360)", jx, jy)
	}
	// Scaling check for 1080p (1.5x radius = 6).
	for range 200 {
		jx, jy := jitterClickPoint(960, 540, 1920, 1080, 720, radius)
		dx := jx - 960
		dy := jy - 540
		if dx*dx+dy*dy > 6*6+2 {
			t.Fatalf("1080p jittered point (%d,%d) escaped scaled radius 6", jx, jy)
		}
	}
	// Redline point stays blocked regardless of jitter.
	if err := vp.AssertClickSafe(1120, 36, 1280, 720, false); !contract.IsRedline(err) {
		t.Fatalf("expected redline click blocked, got %v", err)
	}
	// Edge near redline clamps safely inside bounds.
	jx, jy := jitterClickPoint(999, 64, 1280, 720, 720, radius)
	if jx < 0 || jy < 0 || jx >= 1280 || jy >= 720 {
		t.Fatalf("clamped jitter out of frame: (%d,%d)", jx, jy)
	}
}

func TestDragRef_BlocksTopRightRedline(t *testing.T) {
	cfg := config.Default()
	bus := NewInputBus(cfg.Input, "", "")
	sess := &Session{
		frameW:   1280,
		frameH:   720,
		cfg:      cfg,
		viewport: NewViewport(cfg.Viewport),
	}

	errStart := bus.DragRef(sess, 1120, 40, 640, 360, contract.AnchorRight, 0, 0, false)
	if !contract.IsRedline(errStart) {
		t.Fatalf("expected DragRef starting in top-right redline to fail with redline error, got %v", errStart)
	}
	errEnd := bus.DragRef(sess, 640, 360, 1120, 40, contract.AnchorRight, 0, 0, false)
	if !contract.IsRedline(errEnd) {
		t.Fatalf("expected DragRef ending in top-right redline to fail with redline error, got %v", errEnd)
	}
	if err := bus.DragRef(sess, 640, 360, 440, 360, contract.AnchorCenter, 0, 0, false); err != nil {
		t.Fatalf("expected safe center DragRef to pass, got %v", err)
	}
	if err := bus.DragRef(sess, 1179, 42, 640, 360, contract.AnchorRight, 0, 0, true); err != nil {
		t.Fatalf("expected allowRedline=true DragRef to pass, got %v", err)
	}
	if err := bus.MouseWheel(nil, -120); err != nil {
		t.Fatalf("expected MouseWheel(nil) safe no-op, got %v", err)
	}
	if err := bus.HoldChord(sess, VKW, VKShift, 0); err != nil {
		t.Fatalf("expected HoldChord with nil ctrl safe no-op, got %v", err)
	}
	if err := bus.BeginHoldKey(sess, VKW); err != nil {
		t.Fatalf("BeginHoldKey with nil ctrl failed: %v", err)
	}
	if err := bus.EndHoldKey(sess, VKW); err != nil {
		t.Fatalf("EndHoldKey with nil ctrl failed: %v", err)
	}
}

func TestPerfSpanEmitsLayerPerfAndWakeKBMSettles100ms(t *testing.T) {
	userDir := t.TempDir()
	ds, err := NewDiagStream(userDir, config.DiagConfig{MaxStreamBytes: 65536, BackupCount: 1})
	if err != nil {
		t.Fatalf("NewDiagStream failed: %v", err)
	}
	defer func() { _ = ds.Close() }()

	sp := ds.StartPerfSpan("combat.tick")
	sp.AddCapture(3500 * time.Microsecond)
	sp.AddOCR(2)
	sp.End("ok", map[string]any{"tick": 7})
	ds.Sync()

	raw, err := os.ReadFile(ds.Path())
	if err != nil {
		t.Fatal(err)
	}
	var rec DiagRecord
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &rec); err != nil {
		t.Fatalf("invalid jsonl: %v (%s)", err, string(raw))
	}
	if rec.Layer != "perf" || rec.Event != "combat.tick" {
		t.Fatalf("unexpected record layer/event: %+v", rec)
	}
	if rec.Fields["phase"] != "combat.tick" || rec.Fields["result"] != "ok" || rec.Fields["ocr_calls"] != float64(2) {
		t.Fatalf("unexpected perf fields: %+v", rec.Fields)
	}

	cfg := config.Default()
	bus := NewInputBus(cfg.Input, "", "")
	sess := &Session{frameW: 1280, frameH: 720, cfg: cfg, viewport: NewViewport(cfg.Viewport)}
	bus.markGamepadTouched()
	start := time.Now()
	_ = bus.MouseWheel(sess, -120)
	if elapsed := time.Since(start); elapsed < 90*time.Millisecond {
		t.Fatalf("MouseWheel wakeKBMFor2D settled in %v, want >= 90ms (100ms target)", elapsed)
	}
	bus.mu.Lock()
	stillTouched := bus.gamepadTouched
	bus.mu.Unlock()
	if stillTouched {
		t.Fatal("expected wakeKBMFor2D to clear gamepadTouched flag")
	}
	t.Setenv("MAASP_ENABLE_GAMEPAD", "1")
	if bus.GamepadAvailable() {
		t.Fatal("GamepadAvailable must remain false when gamepad_3d_mode is off")
	}
}

func TestConsolidatedPaymentAndGachaRedlineTextGuard(t *testing.T) {
	// 依据实机截图（04_shop_main / 04c / 04d / 05_gacha_pomo）验证付费与抽卡红线拦截。
	for _, blocked := range []string{
		"哲人石 x 60", "哲石炼取", "礼包中心", "当期特选", "引路的月辉", "真理的信标", "思绪兑换",
		"思维碎片", "思维砂砾", "晶体兑取", "请适度娱乐，理性消费", "¥648", "￥6.00", "$9.99",
		"破幕", "破幕1次", "破幕10次", "审视弹", "解谜弹", "演绎弹",
	} {
		if err := AssertTextSafe(blocked, false); !contract.IsRedline(err) {
			t.Fatalf("实机红线文本 %q 未被拦截: %v", blocked, err)
		}
	}

	// 月卡/新月的特许：非每日领奖上下文必须拦截；显式允许每日月卡领奖时放行，但叠加付费币/￥仍拦截。
	for _, mc := range []string{"月卡", "新月的特许"} {
		if err := AssertTextSafe(mc, false); !contract.IsRedline(err) {
			t.Fatalf("非领奖上下文下的 %q 未被拦截: %v", mc, err)
		}
	}
	if err := AssertTextSafe("新月的特许 月卡 剩余天数:25 点击领取", true); err != nil {
		t.Fatalf("每日月卡领奖文本在放行模式下不应被拦截: %v", err)
	}
	if err := AssertTextSafe("新月的特许 ￥30.00", true); !contract.IsRedline(err) {
		t.Fatalf("含 ￥ 符号的文本即使允许月卡领奖也必须拦截: %v", err)
	}

	// 常规银币兑换、常规道具与背包稳定剂/行程计划表补体文案绝不能误判为付费红线。
	for _, safeText := range []string{
		"银河商港 内幕交换",
		"反应釜晶体",
		"消耗 1 稳定剂补充 60 精力",
		"消耗 1 行程计划表补充 60 空闲行程",
		"消耗精力领取奖励",
		"空闲行程",
	} {
		if err := AssertTextSafe(safeText, false); err != nil {
			t.Fatalf("常规文本 %q 被误判为红线: %v", safeText, err)
		}
	}
}

func TestGlobalLauncherTitleAndVersionSubdirMatching(t *testing.T) {
	// 验证国际服中文系统启动器标题「白银之城Global」能被兜底正则命中。
	titleRe := regexp.MustCompile(`^(白银之城.*|Silver\s*Palace.*)$`)
	for _, title := range []string{"白银之城", "白银之城Global", "Silver Palace", "SilverPalace Launcher"} {
		if !titleRe.MatchString(title) {
			t.Fatalf("启动器标题正则未匹配 %q", title)
		}
	}

	// 验证位于版本子目录 E:\SilverPalaceLauncherGlobal\1.2.8.2345\ 下的国际服启动器能正确匹配父目录渠道。
	cfg := config.Default()
	globalSpec, _ := cfg.ChannelByID(string(contract.ChannelGlobal))
	offSpec, _ := cfg.ChannelByID(string(contract.ChannelOfficialCN))
	biliSpec, _ := cfg.ChannelByID(string(contract.ChannelBilibiliCN))

	versionSubdir := filepath.Join(`E:\SilverPalaceLauncherGlobal`, `1.2.8.2345`)
	if !matchesChannelIdentity(globalSpec, "", versionSubdir) {
		t.Fatalf("国际服版本子目录 %q 未被 global 渠道识别", versionSubdir)
	}
	if matchesChannelIdentity(offSpec, "", versionSubdir) {
		t.Fatalf("官服错误识别了国际服版本子目录 %q", versionSubdir)
	}
	if matchesChannelIdentity(biliSpec, "", versionSubdir) {
		t.Fatalf("B服错误识别了国际服版本子目录 %q", versionSubdir)
	}
	if !matchesChannelIdentity(globalSpec, "SilverPalaceLauncherGlobal.exe", filepath.Join(`E:\Other`, `1.2.8.2345`)) {
		t.Fatal("国际服启动器可执行文件名未被 global 渠道识别")
	}
	// 验证 "Silver Palace Global" 文件夹名与标题正则匹配（含多级版本子目录）。
	globalSpaceDir := filepath.Join(`E:\Games\Silver Palace Global`, `1.2.8.2345`)
	if !matchesChannelIdentity(globalSpec, "", globalSpaceDir) ||
		matchesChannelIdentity(offSpec, "", globalSpaceDir) ||
		matchesChannelIdentity(biliSpec, "", globalSpaceDir) {
		t.Fatalf("Silver Palace Global 目录渠道判别异常: %q", globalSpaceDir)
	}

	// 验证 6 层深 UE5 Shipping 路径能被 hasGlobalMarkers 与 detectChannelBySDKFiles 识别为国际服。
	deepUE5Dir := filepath.Join(`E:\SilverPalaceLauncherGlobal`, `Game`, `Silver Palace`, `SilverPalace`, `Binaries`, `Win64`)
	if !hasGlobalMarkers(deepUE5Dir) {
		t.Fatalf("多层 UE5 路径 %q 未命中 hasGlobalMarkers", deepUE5Dir)
	}
	if ch, ok := detectChannelBySDKFiles(cfg, deepUE5Dir); !ok || ch != contract.ChannelGlobal {
		t.Fatalf("detectChannelBySDKFiles(%q) = (%q, %v), 期望 (%q, true)", deepUE5Dir, ch, ok, contract.ChannelGlobal)
	}

	// 验证 selectChannelLauncherMatch 在 ExePath 已知且已被渠道规则否决时，绝不走单窗口兜底绑定。
	globalWin := WindowMatch{
		Title:   "白银之城Global",
		ExePath: `E:\SilverPalaceLauncherGlobal\1.2.8.2345\SilverPalaceLauncherGlobal.exe`,
	}
	if _, ok := selectChannelLauncherMatch(offSpec, []WindowMatch{globalWin}); ok {
		t.Fatal("官服绝不能绑定已知 ExePath 为国际服的启动器窗口")
	}
	if _, ok := selectChannelLauncherMatch(biliSpec, []WindowMatch{globalWin}); ok {
		t.Fatal("B服绝不能绑定已知 ExePath 为国际服的启动器窗口")
	}
	if matched, ok := selectChannelLauncherMatch(globalSpec, []WindowMatch{globalWin}); !ok || matched.Title != globalWin.Title {
		t.Fatalf("国际服未能绑定 %+v, ok=%v", matched, ok)
	}
	unknownExeWin := WindowMatch{Title: "白银之城Global", ExePath: ""}
	if matched, ok := selectChannelLauncherMatch(offSpec, []WindowMatch{unknownExeWin}); !ok || matched.Title != unknownExeWin.Title {
		t.Fatalf("未知 ExePath 的单窗口兜底应保留，got matched=%+v ok=%v", matched, ok)
	}
}

func TestSafetyRedlineBoundariesAndObfuscation(t *testing.T) {
	vp := NewViewport(config.Default().Viewport)

	// 1280x720 右上角红线精确边界：x>=1000 && y<=65 拦截，相邻像素放行。
	if err := vp.AssertClickSafe(1000, 65, 1280, 720, false); !contract.IsRedline(err) {
		t.Fatalf("boundary (1000,65) must be blocked by top-right redline, got %v", err)
	}
	if err := vp.AssertClickSafe(999, 65, 1280, 720, false); err != nil {
		t.Fatalf("adjacent (999,65) outside redline should pass, got %v", err)
	}
	if err := vp.AssertClickSafe(1000, 66, 1280, 720, false); err != nil {
		t.Fatalf("adjacent (1000,66) below redline should pass, got %v", err)
	}
	if err := vp.AssertClickSafe(1100, 30, 0, 0, false); !contract.IsRedline(err) {
		t.Fatalf("zero-dimension fallback should still block top-right redline, got %v", err)
	}

	// OCR 空格/标点插入混淆仍须命中付费与抽卡红线。
	for _, obfuscated := range []string{"哲 人 石", "哲·石·炼·取", "破 幕 1 次", "￥ 6.00", "¥ 648"} {
		if err := AssertTextSafe(obfuscated, false); !contract.IsRedline(err) {
			t.Fatalf("obfuscated redline text %q bypassed AssertTextSafe: %v", obfuscated, err)
		}
	}
}

func TestInputBus_HeldKeyCleanupOnPanic(t *testing.T) {
	cfg := config.Default()
	bus := NewInputBus(cfg.Input, "", "")
	sess := &Session{frameW: 1280, frameH: 720, cfg: cfg, viewport: NewViewport(cfg.Viewport)}

	func() {
		defer func() { _ = recover() }()
		_ = bus.WithKBMLease(sess, func() error {
			bus.mu.Lock()
			bus.heldOSKeys[VKW] = true
			bus.mu.Unlock()
			panic("simulated combat abort")
		})
	}()

	bus.mu.Lock()
	leaked := bus.heldOSKeys[VKW]
	depth := bus.leaseDepth
	bus.mu.Unlock()
	if leaked || depth != 0 {
		t.Fatalf("expected WithKBMLease panic cleanup to clear heldOSKeys and leaseDepth, got leaked=%v depth=%d", leaked, depth)
	}
}

func TestMultiLocaleTermsAndNormalizeLocale(t *testing.T) {
	// 1. 验证超中英多语系标准化（zh_tw / ja_jp / ko_kr / zh_cn / en_us）。
	cases := map[string]contract.LocaleCode{
		"zh_tw":   contract.LocaleZHTW,
		"zh-Hant": contract.LocaleZHTW,
		"tw":      contract.LocaleZHTW,
		"ja":      contract.LocaleJAJP,
		"ja_jp":   contract.LocaleJAJP,
		"jp":      contract.LocaleJAJP,
		"ko":      contract.LocaleKOKR,
		"ko_kr":   contract.LocaleKOKR,
		"kr":      contract.LocaleKOKR,
		"Global":  contract.LocaleENUS,
	}
	for raw, want := range cases {
		if got := contract.NormalizeLocale(raw); got != want {
			t.Fatalf("NormalizeLocale(%q) = %q, want %q", raw, got, want)
		}
	}

	// 2. 验证 data/locales/terms.json 加载及跨语系词条查询。
	termsPath := filepath.Clean(filepath.Join("..", "..", "data", "locales", "terms.json"))
	if err := LoadLocaleTerms(termsPath); err != nil {
		t.Fatalf("LoadLocaleTerms(%s) failed: %v", termsPath, err)
	}
	if len(AllLocaleTerms("safety.payment")) == 0 || len(AllLocaleTerms("prologue.grapple_prompts")) == 0 {
		t.Fatal("expected non-empty multi-locale terms from data/locales/terms.json")
	}
	if _, redline := DetectSafetyRedlineText("Top Up Philosopher's Stone", false); !redline {
		t.Fatal("expected English payment redline text to be blocked via data/locales/terms.json")
	}
	if _, redline := DetectSafetyRedlineText("Curtain Call x10", false); !redline {
		t.Fatal("expected English gacha redline text to be blocked via data/locales/terms.json")
	}
	if len(HilbertCatalystWeights()["en_us"]) == 0 || len(OCRCorrections()["zh_cn"]) == 0 {
		t.Fatal("expected hilbert_catalyst_weights and ocr_corrections to be populated")
	}
}
