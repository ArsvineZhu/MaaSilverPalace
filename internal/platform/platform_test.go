package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}
