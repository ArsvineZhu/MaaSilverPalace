package platform_test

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
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

func TestInspectInstallSpecRecognizesGlobalNestedClient(t *testing.T) {
	cfg := config.Default()
	spec, ok := cfg.ChannelByID(string(contract.ChannelOfficialCN))
	if !ok {
		t.Fatal("缺少官服渠道配置")
	}
	dir := filepath.Join(t.TempDir(), "SilverPalaceLauncherGlobal", "Game", "Silver Palace", "SilverPalace", "Binaries", "Win64")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "SilverPalace.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	info := platform.InspectInstallSpec(spec, cfg, platform.ClientInspection{Channel: contract.ChannelOfficialCN}, exe)
	if info.Channel != contract.ChannelGlobal || info.HasBilibiliSDK || info.ClientPath != exe {
		t.Fatalf("国际服嵌套客户端识别错误：%+v", info)
	}
}

// TestDiscoverPathsReadWriteSplitAndLocaleEnv 校验只读安装目录与可写用户数据目录分离及 PI 环境变量解析。
func TestDiscoverPathsReadWriteSplitAndLocaleEnv(t *testing.T) {
	installDir := t.TempDir()
	userDir := t.TempDir()
	t.Setenv("PI_USER_DATA_DIR", userDir)
	t.Setenv("PI_RESOURCE", `{"name":"Global-EN","path":["./resource/base","./resource/en_us"]}`)
	t.Setenv("PI_CLIENT_LANGUAGE", "zh_cn")
	t.Setenv("PI_CONTROLLER", `{"name":"Linux-Gamescope","type":"Linux"}`)

	paths := platform.DiscoverPaths(installDir, "")
	if paths.InstallDir != installDir {
		t.Fatalf("InstallDir = %q, want %q", paths.InstallDir, installDir)
	}
	if paths.UserDataDir != userDir {
		t.Fatalf("UserDataDir = %q, want PI_USER_DATA_DIR %q", paths.UserDataDir, userDir)
	}
	if paths.ActiveLocale() != contract.LocaleENUS {
		t.Fatalf("ActiveLocale() = %q, want en_us", paths.ActiveLocale())
	}
	if paths.ClientLocale() != contract.LocaleZHCN {
		t.Fatalf("ClientLocale() = %q, want zh_cn", paths.ClientLocale())
	}
	t.Setenv("PI_RESOURCE", `{"name":"CN","path":["./resource/base"]}`)
	t.Setenv("PI_CLIENT_LANGUAGE", "en_us")
	paths = platform.DiscoverPaths(installDir, "")
	if paths.ActiveLocale() != contract.LocaleZHCN || paths.ClientLocale() != contract.LocaleENUS {
		t.Fatalf("resource and client locales should be independent: game=%q UI=%q", paths.ActiveLocale(), paths.ClientLocale())
	}
	if paths.ControllerKind() != contract.ControllerLinux {
		t.Fatalf("ControllerKind() = %q, want linux", paths.ControllerKind())
	}
}

// TestDiscoverPathsFromAssetsSubdirForMSE 校验从 assets/ 子目录启动时可正确向上发现仓库根目录与 install/maafw。
func TestDiscoverPathsFromAssetsSubdirForMSE(t *testing.T) {
	repo := t.TempDir()
	assetsDir := filepath.Join(repo, "assets")
	if err := os.MkdirAll(filepath.Join(assetsDir, "resource", "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "install", "maafw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "interface.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(assetsDir)
	t.Setenv("MAAFW_BINARY_PATH", "")

	paths := platform.DiscoverPaths("", "")
	if paths.InstallDir != repo {
		t.Fatalf("DiscoverPaths(cwd=assets).InstallDir = %q, want %q", paths.InstallDir, repo)
	}
	wantLib := filepath.Join(repo, "install", "maafw")
	if paths.MaaFWLibDir != wantLib {
		t.Fatalf("MaaFWLibDir = %q, want %q", paths.MaaFWLibDir, wantLib)
	}
}

// TestDiagStreamRotationAndPanicCapture 校验 JSONL 诊断日志轮转与 panic 记录落盘。
func TestDiagStreamRotationAndPanicCapture(t *testing.T) {
	userDir := t.TempDir()
	ds, err := platform.NewDiagStream(userDir, config.DiagConfig{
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

// TestPerfSpanEmitsLayerPerf 校验性能跨度事件准确写入 perf 层字段。
func TestPerfSpanEmitsLayerPerf(t *testing.T) {
	userDir := t.TempDir()
	ds, err := platform.NewDiagStream(userDir, config.DiagConfig{MaxStreamBytes: 65536, BackupCount: 1})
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
	var rec platform.DiagRecord
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &rec); err != nil {
		t.Fatalf("invalid jsonl: %v (%s)", err, string(raw))
	}
	if rec.Layer != "perf" || rec.Event != "combat.tick" {
		t.Fatalf("unexpected record layer/event: %+v", rec)
	}
	if rec.Fields["phase"] != "combat.tick" || rec.Fields["result"] != "ok" || rec.Fields["ocr_calls"] != float64(2) {
		t.Fatalf("unexpected perf fields: %+v", rec.Fields)
	}
}

// TestLocalStateAtomicUpdateAndPartialTeamGuard 校验本地状态原子写入、4 人阵容完整性门禁与过期锁回收。
func TestLocalStateAtomicUpdateAndPartialTeamGuard(t *testing.T) {
	userDir := t.TempDir()
	store := platform.NewLocalStateStore(userDir)
	wantPath := filepath.Join(userDir, "state", "local_state.json")

	bTrue := true
	_, err := store.Update(func(st *platform.LocalState) error {
		st.VerifiedSettings.NorthLocked = &bTrue
		st.VerifiedSettings.SimplifiedCombat = &bTrue
		return nil
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("expected state file %q to exist: %v", wantPath, err)
	}

	// 完整 4 人阵容允许写入，残缺阵容必须拒绝且不覆盖旧值。
	if err := store.SetConfirmedTeam([4]string{"Alice", "Bob", "Carol", "Dave"}, 1); err != nil {
		t.Fatalf("SetConfirmedTeam full team failed: %v", err)
	}
	if err := store.SetConfirmedTeam([4]string{"Eve", "Frank", "", "Grace"}, 0); err == nil {
		t.Fatal("expected partial team update to be rejected")
	}
	if err := store.ClearVerifiedSettings(); err != nil {
		t.Fatalf("ClearVerifiedSettings failed: %v", err)
	}

	st, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if st.ConfirmedTeam.Slots != [4]string{"Alice", "Bob", "Carol", "Dave"} || st.ConfirmedTeam.MainDpsSlot != 1 {
		t.Fatalf("ConfirmedTeam corrupted: %+v", st.ConfirmedTeam)
	}
	if st.VerifiedSettings.NorthLocked != nil || st.VerifiedSettings.SimplifiedCombat != nil {
		t.Fatalf("VerifiedSettings not cleared: %+v", st.VerifiedSettings)
	}
	lockPath := filepath.Join(userDir, "state", "local_state.lock")
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lockfile leaked after Update: %v", err)
	}

	// 回收已退出进程残留锁与超过 30 秒的过期锁。
	type lockPayload struct {
		PID  int   `json:"pid"`
		TsMs int64 `json:"ts_ms"`
	}
	deadPayload, _ := json.Marshal(lockPayload{PID: 99999999, TsMs: time.Now().UnixMilli()})
	if err := os.WriteFile(lockPath, deadPayload, 0o600); err != nil {
		t.Fatalf("write dead lock: %v", err)
	}
	if _, err := store.Update(func(st *platform.LocalState) error {
		st.UnlockedHints.CoffeeHall = 2
		return nil
	}); err != nil {
		t.Fatalf("Update failed to reclaim dead-PID lock: %v", err)
	}

	oldPayload, _ := json.Marshal(lockPayload{PID: os.Getpid(), TsMs: time.Now().Add(-60 * time.Second).UnixMilli()})
	if err := os.WriteFile(lockPath, oldPayload, 0o600); err != nil {
		t.Fatalf("write expired lock: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed to reclaim expired lock: %v", err)
	}
	if loaded.UnlockedHints.CoffeeHall != 2 {
		t.Fatalf("CoffeeHall = %d, want 2", loaded.UnlockedHints.CoffeeHall)
	}
}

// TestParseActionVKFromNodeJSON 校验 Pipeline v2/v1 节点 JSON 的虚拟键码解析。
func TestParseActionVKFromNodeJSON(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		wantVK int
		wantOK bool
	}{
		{"v2_array", `{"action":{"type":"ClickKey","param":{"key":[69]}}}`, 69, true},
		{"v2_multi_array", `{"action":{"type":"ClickKey","param":{"key":[82,16]}}}`, 82, true},
		{"v2_int", `{"action":{"type":"ClickKey","param":{"key":81}}}`, 81, true},
		{"v2_whitespace", "{\n  \"action\": {\n    \"type\": \"ClickKey\",\n    \"param\": {\n      \"key\": 71\n    }\n  }\n}", 71, true},
		{"v1_int", `{"action":"ClickKey","key":70}`, 70, true},
		{"v1_array", `{"action":"ClickKey","key":[16]}`, 16, true},
		{"zero_key", `{"action":{"type":"ClickKey","param":{"key":0}}}`, 0, false},
		{"missing", `{"action":"DoNothing"}`, 0, false},
		{"invalid_json", `{`, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vk, ok := platform.ParseActionVKFromNodeJSON([]byte(tc.raw))
			if vk != tc.wantVK || ok != tc.wantOK {
				t.Fatalf("got (%d, %v), want (%d, %v)", vk, ok, tc.wantVK, tc.wantOK)
			}
		})
	}
}

// TestClickJitterDiskBounds 校验点击防固定点抖动严格落在缩放圆盘与帧边界内。
func TestClickJitterDiskBounds(t *testing.T) {
	const radius = 4
	seenOffset := false
	for range 200 {
		jx, jy := platform.JitterClickPoint(640, 360, 1280, 720, 720, radius)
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
		t.Fatal("expected JitterClickPoint to produce non-zero offsets across 200 samples")
	}
	if jx, jy := platform.JitterClickPoint(640, 360, 1280, 720, 720, 0); jx != 640 || jy != 360 {
		t.Fatalf("radius=0 returned (%d,%d), want exact (640,360)", jx, jy)
	}
	for range 200 {
		jx, jy := platform.JitterClickPoint(960, 540, 1920, 1080, 720, radius)
		dx := jx - 960
		dy := jy - 540
		if dx*dx+dy*dy > 6*6+2 {
			t.Fatalf("1080p jittered point (%d,%d) escaped scaled radius 6", jx, jy)
		}
	}
	jx, jy := platform.JitterClickPoint(999, 64, 1280, 720, 720, radius)
	if jx < 0 || jy < 0 || jx >= 1280 || jy >= 720 {
		t.Fatalf("clamped jitter out of frame: (%d,%d)", jx, jy)
	}
}

// TestClientInspectionDistinguishesOfficialAndBilibiliSDK 校验官服/B服/国际服安装目录与渠道判别。
func TestClientInspectionDistinguishesOfficialAndBilibiliSDK(t *testing.T) {
	cfg := config.Default()
	inspectDir := func(ch contract.ChannelID, p string) platform.ClientInspection {
		spec, _ := cfg.ChannelByID(string(ch))
		return platform.InspectInstallSpec(spec, cfg, platform.ClientInspection{
			Channel:        contract.ChannelID(spec.ID),
			Elevated:       platform.IsElevated(),
			HasBilibiliSDK: spec.HasBilibiliSDK,
		}, p)
	}

	// 1. 官服目录（不含 PCGameSDK.dll）。
	offDir := t.TempDir()
	offExe := filepath.Join(offDir, "SilverPalace.exe")
	if err := os.WriteFile(offExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	offInfo := inspectDir(contract.ChannelOfficialCN, offExe)
	if offInfo.Channel != contract.ChannelOfficialCN || offInfo.HasBilibiliSDK {
		t.Fatalf("Official client misclassified: %+v", offInfo)
	}

	// 2. B 服目录（含 PCGameSDK.dll 自动识别升级渠道）。
	biliDir := t.TempDir()
	biliExe := filepath.Join(biliDir, "SilverPalace.exe")
	if err := os.WriteFile(biliExe, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(biliDir, "PCGameSDK.dll"), []byte("SDK"), 0o644); err != nil {
		t.Fatal(err)
	}
	biliInfo := inspectDir(contract.ChannelOfficialCN, biliExe)
	if biliInfo.Channel != contract.ChannelBilibiliCN || !biliInfo.HasBilibiliSDK {
		t.Fatalf("Bilibili client not auto-detected from PCGameSDK.dll: %+v", biliInfo)
	}

	// 3. 官服启动器布局（Launcher.exe + app.conf.dat）。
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
	cnInfo := inspectDir(contract.ChannelOfficialCN, cnRoot)
	if cnInfo.LauncherPath != cnLauncher || cnInfo.ClientPath != cnClient || cnInfo.HasBilibiliSDK {
		t.Fatalf("Official CN layout mismatch: %+v", cnInfo)
	}

	// 4. B 服启动器布局。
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
	biliLayout := inspectDir(contract.ChannelBilibiliCN, biliRoot)
	if biliLayout.LauncherPath != biliLauncher || biliLayout.ClientPath != biliClient || !biliLayout.HasBilibiliSDK {
		t.Fatalf("Bilibili CN layout mismatch: %+v", biliLayout)
	}

	// 5. 跨渠道互斥校验。
	offSpec, _ := cfg.ChannelByID(string(contract.ChannelOfficialCN))
	biliSpec, _ := cfg.ChannelByID(string(contract.ChannelBilibiliCN))
	if platform.MatchesChannelIdentity(offSpec, "", biliRoot) {
		t.Fatal("official_cn must reject Bilibili install directory")
	}
	if platform.MatchesChannelIdentity(biliSpec, "", cnRoot) {
		t.Fatal("bilibili_cn must reject Official CN install directory")
	}
	if !platform.MatchesChannelIdentity(biliSpec, "SilverPalace Bilibili", offDir) {
		t.Fatal("bilibili_cn must accept matching display/key name")
	}
	if platform.MatchesChannelIdentity(offSpec, "SilverPalace Bilibili", offDir) {
		t.Fatal("official_cn must reject Bilibili display/key name")
	}

	// 6. LaunchCheckOnly 与 dry-run LaunchViaLauncher 均不拉起进程。
	if _, err := platform.LaunchOrAttach(cfg, contract.ChannelOfficialCN, platform.LaunchCheckOnly, cnRoot, false); err != nil && platform.IsElevated() {
		t.Fatalf("LaunchCheckOnly unexpectedly failed: %v", err)
	}
	if _, err := platform.LaunchOrAttach(cfg, contract.ChannelBilibiliCN, platform.LaunchViaLauncher, biliRoot, true); err != nil && platform.IsElevated() {
		t.Fatalf("LaunchViaLauncher dry-run unexpectedly failed: %v", err)
	}

	if vk, ok := platform.ResolveVK("F2"); !ok || vk != platform.VKF2 {
		t.Fatalf("ResolveVK(F2) = (%d, %v), want (%d, true)", vk, ok, platform.VKF2)
	}
}

// TestGlobalLauncherTitleAndVersionSubdirMatching 校验国际服标题与版本子目录渠道归属识别。
func TestGlobalLauncherTitleAndVersionSubdirMatching(t *testing.T) {
	titleRe := regexp.MustCompile(`^(白银之城.*|Silver\s*Palace.*)$`)
	for _, title := range []string{"白银之城", "白银之城Global", "Silver Palace", "SilverPalace Launcher"} {
		if !titleRe.MatchString(title) {
			t.Fatalf("启动器标题正则未匹配 %q", title)
		}
	}

	cfg := config.Default()
	globalSpec, _ := cfg.ChannelByID(string(contract.ChannelGlobal))
	offSpec, _ := cfg.ChannelByID(string(contract.ChannelOfficialCN))
	biliSpec, _ := cfg.ChannelByID(string(contract.ChannelBilibiliCN))

	versionSubdir := filepath.Join(`E:\SilverPalaceLauncherGlobal`, `1.2.8.2345`)
	if !platform.MatchesChannelIdentity(globalSpec, "", versionSubdir) {
		t.Fatalf("国际服版本子目录 %q 未被 global 渠道识别", versionSubdir)
	}
	if platform.MatchesChannelIdentity(offSpec, "", versionSubdir) {
		t.Fatalf("官服错误识别了国际服版本子目录 %q", versionSubdir)
	}
	if platform.MatchesChannelIdentity(biliSpec, "", versionSubdir) {
		t.Fatalf("B服错误识别了国际服版本子目录 %q", versionSubdir)
	}
	if !platform.MatchesChannelIdentity(globalSpec, "SilverPalaceLauncherGlobal.exe", filepath.Join(`E:\Other`, `1.2.8.2345`)) {
		t.Fatal("国际服启动器可执行文件名未被 global 渠道识别")
	}

	globalSpaceDir := filepath.Join(`E:\Games\Silver Palace Global`, `1.2.8.2345`)
	if !platform.MatchesChannelIdentity(globalSpec, "", globalSpaceDir) ||
		platform.MatchesChannelIdentity(offSpec, "", globalSpaceDir) ||
		platform.MatchesChannelIdentity(biliSpec, "", globalSpaceDir) {
		t.Fatalf("Silver Palace Global 目录渠道判别异常: %q", globalSpaceDir)
	}

	deepUE5Dir := filepath.Join(`E:\SilverPalaceLauncherGlobal`, `Game`, `Silver Palace`, `SilverPalace`, `Binaries`, `Win64`)
	if !platform.HasGlobalMarkers(deepUE5Dir) {
		t.Fatalf("多层 UE5 路径 %q 未命中 HasGlobalMarkers", deepUE5Dir)
	}
	if ch, ok := platform.DetectChannelBySDKFiles(cfg, deepUE5Dir); !ok || ch != contract.ChannelGlobal {
		t.Fatalf("DetectChannelBySDKFiles(%q) = (%q, %v), 期望 (%q, true)", deepUE5Dir, ch, ok, contract.ChannelGlobal)
	}

	globalWin := platform.WindowMatch{
		Title:   "白银之城Global",
		ExePath: `E:\SilverPalaceLauncherGlobal\1.2.8.2345\SilverPalaceLauncherGlobal.exe`,
	}
	if _, ok := platform.SelectChannelLauncherMatch(offSpec, []platform.WindowMatch{globalWin}); ok {
		t.Fatal("官服绝不能绑定已知 ExePath 为国际服的启动器窗口")
	}
	if _, ok := platform.SelectChannelLauncherMatch(biliSpec, []platform.WindowMatch{globalWin}); ok {
		t.Fatal("B服绝不能绑定已知 ExePath 为国际服的启动器窗口")
	}
	if matched, ok := platform.SelectChannelLauncherMatch(globalSpec, []platform.WindowMatch{globalWin}); !ok || matched.Title != globalWin.Title {
		t.Fatalf("国际服未能绑定 %+v, ok=%v", matched, ok)
	}
	unknownExeWin := platform.WindowMatch{Title: "白银之城Global", ExePath: ""}
	if matched, ok := platform.SelectChannelLauncherMatch(offSpec, []platform.WindowMatch{unknownExeWin}); !ok || matched.Title != unknownExeWin.Title {
		t.Fatalf("未知 ExePath 的单窗口兜底应保留，got matched=%+v ok=%v", matched, ok)
	}
}

// TestConsolidatedPaymentAndGachaRedlineTextGuard 校验不付费不抽卡语义红线拦截与误杀防护。
func TestConsolidatedPaymentAndGachaRedlineTextGuard(t *testing.T) {
	for _, blocked := range []string{
		"哲人石 x 60", "哲石炼取", "礼包中心", "当期特选", "引路的月辉", "真理的信标", "思绪兑换",
		"思维碎片", "思维砂砾", "晶体兑取", "请适度娱乐，理性消费", "¥648", "￥6.00", "$9.99",
		"破幕", "破幕1次", "破幕10次", "审视弹", "解谜弹", "演绎弹",
		"哲 人 石", "哲·石·炼·取", "破 幕 1 次", "￥ 6.00", "¥ 648",
	} {
		if err := platform.AssertTextSafe(blocked, false); contract.ExitCodeOf(err) != contract.ExitRedline {
			t.Fatalf("实机红线文本 %q 未被拦截: %v", blocked, err)
		}
	}

	for _, mc := range []string{"月卡", "新月的特许"} {
		if err := platform.AssertTextSafe(mc, false); contract.ExitCodeOf(err) != contract.ExitRedline {
			t.Fatalf("非领奖上下文下的 %q 未被拦截: %v", mc, err)
		}
	}
	if err := platform.AssertTextSafe("新月的特许 月卡 剩余天数:25 点击领取", true); err != nil {
		t.Fatalf("每日月卡领奖文本在放行模式下不应被拦截: %v", err)
	}
	if err := platform.AssertTextSafe("新月的特许 ￥30.00", true); contract.ExitCodeOf(err) != contract.ExitRedline {
		t.Fatalf("含 ￥ 符号的文本即使允许月卡领奖也必须拦截: %v", err)
	}

	for _, safeText := range []string{
		"银河商港 内幕交换",
		"反应釜晶体",
		"消耗 1 稳定剂补充 60 精力",
		"消耗 1 行程计划表补充 60 空闲行程",
		"消耗精力领取奖励",
		"空闲行程",
		"Store",
		"Store Catalyst Privilege Card Memento Purchase",
		"Spend 1 Time Itinerary to replenish 60 Free Time.",
		"跳过",
	} {
		if err := platform.AssertTextSafe(safeText, false); err != nil {
			t.Fatalf("常规文本 %q 被误判为红线: %v", safeText, err)
		}
	}
}

// TestMultiLocaleTermsAndNormalizeLocale 校验多语系规范化与 data/locales/terms.json 词表加载。
func TestMultiLocaleTermsAndNormalizeLocale(t *testing.T) {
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

	termsPath := filepath.Clean(filepath.Join("..", "..", "..", "data", "locales", "terms.json"))
	if err := platform.LoadLocaleTerms(termsPath); err != nil {
		t.Fatalf("LoadLocaleTerms(%s) failed: %v", termsPath, err)
	}
	if len(platform.AllLocaleTerms("safety.payment")) == 0 || len(platform.AllLocaleTerms("prologue.grapple_prompts")) == 0 {
		t.Fatal("expected non-empty multi-locale terms from data/locales/terms.json")
	}
	if _, redline := platform.DetectSafetyRedlineText("Top Up Philosopher's Stone", false); !redline {
		t.Fatal("expected English payment redline text to be blocked via data/locales/terms.json")
	}
	if _, redline := platform.DetectSafetyRedlineText("Curtain Call x10", false); !redline {
		t.Fatal("expected English gacha redline text to be blocked via data/locales/terms.json")
	}
	if len(platform.HilbertCatalystWeights()["en_us"]) == 0 || len(platform.OCRCorrections()["zh_cn"]) == 0 {
		t.Fatal("expected hilbert_catalyst_weights and ocr_corrections to be populated")
	}
}
