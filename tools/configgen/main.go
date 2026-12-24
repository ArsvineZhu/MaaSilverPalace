package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strconv"

	toml "github.com/pelletier/go-toml/v2"
)

type rawRegistry struct {
	Viewport   rawViewport   `toml:"viewport"`
	Input      rawInput      `toml:"input"`
	C3         rawC3         `toml:"c3"`
	Navigation rawNavigation `toml:"navigation"`
	Safety     rawSafety     `toml:"safety"`
	Diag       rawDiag       `toml:"diag"`
	Preflight  rawPreflight  `toml:"preflight"`
	Channels   []rawChannel  `toml:"channels"`
}

type rawViewport struct {
	ReferenceWidth          int `toml:"reference_width"`
	ReferenceHeight         int `toml:"reference_height"`
	StaminaPlusGuardRightPx int `toml:"stamina_plus_guard_right_px"`
	StaminaPlusGuardTopPx   int `toml:"stamina_plus_guard_top_px"`
}

type rawInput struct {
	ForegroundSettleMs  int    `toml:"foreground_settle_ms"`
	KeyTapHoldMs        int    `toml:"key_tap_hold_ms"`
	MouseHoldMs         int    `toml:"mouse_hold_ms"`
	PollIntervalMs      int    `toml:"poll_interval_ms"`
	ClickJitterRadiusPx int    `toml:"click_jitter_radius_px"`
	Gamepad3DMode       string `toml:"gamepad_3d_mode"`
}

type rawC3 struct {
	Camera      rawC3Camera      `toml:"camera"`
	Locomotion  rawC3Locomotion  `toml:"locomotion"`
	Combat      rawC3Combat      `toml:"combat"`
	Calibration rawC3Calibration `toml:"calibration"`
}

type rawC3Camera struct {
	ProbeDxPx           int     `toml:"probe_dx_px"`
	CalibrationPairs    int     `toml:"calibration_pairs"`
	MaxAsymmetryRatio   float64 `toml:"max_asymmetry_ratio"`
	YawToleranceDeg     float64 `toml:"yaw_tolerance_deg"`
	MaxTurnIters        int     `toml:"max_turn_iters"`
	ServoGain           float64 `toml:"servo_gain"`
	ServoDeadbandPx     int     `toml:"servo_deadband_px"`
	ServoMaxStepDx      int     `toml:"servo_max_step_dx"`
	ServoMaxTurnStreak  int     `toml:"servo_max_turn_streak"`
	MarkerMinConfidence float64 `toml:"marker_min_confidence"`
}

type rawC3Locomotion struct {
	StepHoldMs            int     `toml:"step_hold_ms"`
	VaultHoldMs           int     `toml:"vault_hold_ms"`
	StrafeHoldMs          int     `toml:"strafe_hold_ms"`
	StuckPixelEps         int     `toml:"stuck_pixel_eps"`
	StuckStreakLimit      int     `toml:"stuck_streak_limit"`
	MaxApproachSteps      int     `toml:"max_approach_steps"`
	HysteresisDwellMs     int     `toml:"hysteresis_dwell_ms"`
	GazeChordMaxOffsetDeg float64 `toml:"gaze_chord_max_offset_deg"`
}

type rawC3Combat struct {
	BurstClicks         int     `toml:"burst_clicks"`
	BurstClickHoldMs    int     `toml:"burst_click_hold_ms"`
	BurstClickGapMs     int     `toml:"burst_click_gap_ms"`
	MaxArenaDurationS   float64 `toml:"max_arena_duration_s"`
	CombatEntryTimeoutS float64 `toml:"combat_entry_timeout_s"`
}

type rawC3Calibration struct {
	DefaultYawDegPerPx    float64 `toml:"default_yaw_deg_per_px"`
	WalkMPS               float64 `toml:"walk_mps"`
	RunMPS                float64 `toml:"run_mps"`
	SprintMPS             float64 `toml:"sprint_mps"`
	MountTrotMPS          float64 `toml:"mount_trot_mps"`
	MountGallopMPS        float64 `toml:"mount_gallop_mps"`
	MountThresholdM       float64 `toml:"mount_threshold_m"`
	DismountThresholdM    float64 `toml:"dismount_threshold_m"`
	EWMAAlpha             float64 `toml:"ewma_alpha"`
	PitchClampDownPx      int     `toml:"pitch_clamp_down_px"`
	PitchClampUpPx        int     `toml:"pitch_clamp_up_px"`
	MouseStepQuantumPx    int     `toml:"mouse_step_quantum_px"`
	GamepadYawRampMs      int     `toml:"gamepad_yaw_ramp_ms"`
	GamepadYawRampDeg     float64 `toml:"gamepad_yaw_ramp_deg"`
	GamepadYawRateDegPerS float64 `toml:"gamepad_yaw_rate_deg_per_s"`
}

type rawNavigation struct {
	BootLoadingTTLS      float64 `toml:"boot_loading_ttl_s"`
	WorldLoadingTTLS     float64 `toml:"world_loading_ttl_s"`
	CutsceneTTLS         float64 `toml:"cutscene_ttl_s"`
	EdgeRetryLimit       int     `toml:"edge_retry_limit"`
	StuckFrameLimit      int     `toml:"stuck_frame_limit"`
	EscUnwindMaxSteps    int     `toml:"esc_unwind_max_steps"`
	PollIntervalMs       int     `toml:"poll_interval_ms"`
	MaxRouteSteps        int     `toml:"max_route_steps"`
	BlankLoadingTTLS     float64 `toml:"blank_loading_ttl_s"`
	BlankLumaMax         float64 `toml:"blank_luma_max"`
	MaxOverlayDismissals int     `toml:"max_overlay_dismissals"`
	SettingsTabRingSize  int     `toml:"settings_tab_ring_size"`
	Cost2DClick          float64 `toml:"cost_2d_click"`
	CostHomeShortcut     float64 `toml:"cost_home_shortcut"`
	CostFastTravel       float64 `toml:"cost_fast_travel"`
	Cost3CApproach       float64 `toml:"cost_3c_approach"`
	SplashDefaultTTLMs   int     `toml:"splash_default_ttl_ms"`
	MapZoomResetTicks    int     `toml:"map_zoom_reset_ticks"`
	MapPanStepPx         int     `toml:"map_pan_step_px"`
	MapPanMinFlowConf    float64 `toml:"map_pan_min_flow_conf"`
}

type rawSafety struct {
	DefaultMinStaminaReserve int `toml:"default_min_stamina_reserve"`
	SingleTrialMinStamina    int `toml:"single_trial_min_stamina"`
	DoubleTrialMinStamina    int `toml:"double_trial_min_stamina"`
}

type rawDiag struct {
	MaxStreamBytes int64 `toml:"max_stream_bytes"`
	BackupCount    int   `toml:"backup_count"`
	ParentPollMs   int   `toml:"parent_poll_ms"`
}

type rawPreflight struct {
	WarnAutoHDR        bool    `toml:"warn_auto_hdr"`
	WarnOcclusion      bool    `toml:"warn_occlusion"`
	OcclusionGridCols  int     `toml:"occlusion_grid_cols"`
	OcclusionGridRows  int     `toml:"occlusion_grid_rows"`
	OcclusionRatioWarn float64 `toml:"occlusion_ratio_warn"`
}

type rawChannel struct {
	ID                 string   `toml:"id"`
	Label              string   `toml:"label"`
	ResourcePack       string   `toml:"resource_pack"`
	WindowClassRegex   string   `toml:"window_class_regex"`
	WindowTitleRegex   string   `toml:"window_title_regex"`
	ClientExe          string   `toml:"client_exe"`
	LauncherExe        string   `toml:"launcher_exe"`
	LauncherClassRegex string   `toml:"launcher_class_regex"`
	LauncherTitleRegex string   `toml:"launcher_title_regex"`
	LauncherStartX     float64  `toml:"launcher_start_x"`
	LauncherStartY     float64  `toml:"launcher_start_y"`
	SDKMarkerDLL       string   `toml:"sdk_marker_dll"`
	UninstallTokens    []string `toml:"uninstall_tokens"`
	ProtocolURL        string   `toml:"protocol_url"`
	HasBilibiliSDK     bool     `toml:"has_bilibili_sdk"`
}

func main() {
	var registryPath, outPath string
	var checkOnly bool
	flag.StringVar(&registryPath, "registry", "config/registry.toml", "path to config/registry.toml")
	flag.StringVar(&outPath, "out", "internal/config/generated.go", "output Go file path")
	flag.BoolVar(&checkOnly, "check", false, "verify zero drift against existing generated.go")
	flag.Parse()

	if err := run(registryPath, outPath, checkOnly); err != nil {
		fmt.Fprintf(os.Stderr, "configgen: %v\n", err)
		os.Exit(1)
	}
}

func run(registryPath, outPath string, checkOnly bool) error {
	rawBytes, err := os.ReadFile(registryPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", registryPath, err)
	}
	var reg rawRegistry
	dec := toml.NewDecoder(bytes.NewReader(rawBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&reg); err != nil {
		return fmt.Errorf("decode %s: %w", registryPath, err)
	}
	if err := validate(&reg); err != nil {
		return err
	}
	src, err := render(&reg)
	if err != nil {
		return err
	}
	if checkOnly {
		existing, readErr := os.ReadFile(outPath)
		if readErr != nil || !bytes.Equal(existing, src) {
			return fmt.Errorf("%s is out of sync with %s (run `go run ./tools/configgen`)", outPath, registryPath)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outPath, src, 0o644)
}

func validate(r *rawRegistry) error {
	if r.Viewport.ReferenceWidth <= 0 || r.Viewport.ReferenceHeight <= 0 {
		return fmt.Errorf("viewport dimensions must be positive")
	}
	if r.Viewport.StaminaPlusGuardRightPx <= 0 || r.Viewport.StaminaPlusGuardTopPx <= 0 {
		return fmt.Errorf("viewport stamina plus guard pixels must be positive")
	}
	if len(r.Channels) == 0 {
		return fmt.Errorf("at least one [[channels]] entry is required")
	}
	seen := map[string]bool{}
	for _, ch := range r.Channels {
		if ch.ID == "" || seen[ch.ID] {
			return fmt.Errorf("invalid or duplicate channel id %q", ch.ID)
		}
		seen[ch.ID] = true
	}
	return nil
}

func render(r *rawRegistry) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by tools/configgen from config/registry.toml. DO NOT EDIT.\n\n")
	b.WriteString("package config\n\n")
	b.WriteString(`type Snapshot struct {
	Viewport   ViewportConfig   ` + "`toml:\"viewport\" json:\"viewport\"`" + `
	Input      InputConfig      ` + "`toml:\"input\" json:\"input\"`" + `
	C3         C3Config         ` + "`toml:\"c3\" json:\"c3\"`" + `
	Navigation NavigationConfig ` + "`toml:\"navigation\" json:\"navigation\"`" + `
	Safety     SafetyConfig     ` + "`toml:\"safety\" json:\"safety\"`" + `
	Diag       DiagConfig       ` + "`toml:\"diag\" json:\"diag\"`" + `
	Preflight  PreflightConfig  ` + "`toml:\"preflight\" json:\"preflight\"`" + `
	Channels   []ChannelSpec    ` + "`toml:\"channels\" json:\"channels\"`" + `
}

type ViewportConfig struct {
	ReferenceWidth          int ` + "`toml:\"reference_width\" json:\"reference_width\"`" + `
	ReferenceHeight         int ` + "`toml:\"reference_height\" json:\"reference_height\"`" + `
	StaminaPlusGuardRightPx int ` + "`toml:\"stamina_plus_guard_right_px\" json:\"stamina_plus_guard_right_px\"`" + `
	StaminaPlusGuardTopPx   int ` + "`toml:\"stamina_plus_guard_top_px\" json:\"stamina_plus_guard_top_px\"`" + `
}

type InputConfig struct {
	ForegroundSettleMs  int    ` + "`toml:\"foreground_settle_ms\" json:\"foreground_settle_ms\"`" + `
	KeyTapHoldMs        int    ` + "`toml:\"key_tap_hold_ms\" json:\"key_tap_hold_ms\"`" + `
	MouseHoldMs         int    ` + "`toml:\"mouse_hold_ms\" json:\"mouse_hold_ms\"`" + `
	PollIntervalMs      int    ` + "`toml:\"poll_interval_ms\" json:\"poll_interval_ms\"`" + `
	ClickJitterRadiusPx int    ` + "`toml:\"click_jitter_radius_px\" json:\"click_jitter_radius_px\"`" + `
	Gamepad3DMode       string ` + "`toml:\"gamepad_3d_mode\" json:\"gamepad_3d_mode\"`" + `
}

type C3Config struct {
	Camera      C3CameraConfig      ` + "`toml:\"camera\" json:\"camera\"`" + `
	Locomotion  C3LocomotionConfig  ` + "`toml:\"locomotion\" json:\"locomotion\"`" + `
	Combat      C3CombatConfig      ` + "`toml:\"combat\" json:\"combat\"`" + `
	Calibration C3CalibrationConfig ` + "`toml:\"calibration\" json:\"calibration\"`" + `
}

type C3CameraConfig struct {
	ProbeDxPx           int     ` + "`toml:\"probe_dx_px\" json:\"probe_dx_px\"`" + `
	CalibrationPairs    int     ` + "`toml:\"calibration_pairs\" json:\"calibration_pairs\"`" + `
	MaxAsymmetryRatio   float64 ` + "`toml:\"max_asymmetry_ratio\" json:\"max_asymmetry_ratio\"`" + `
	YawToleranceDeg     float64 ` + "`toml:\"yaw_tolerance_deg\" json:\"yaw_tolerance_deg\"`" + `
	MaxTurnIters        int     ` + "`toml:\"max_turn_iters\" json:\"max_turn_iters\"`" + `
	ServoGain           float64 ` + "`toml:\"servo_gain\" json:\"servo_gain\"`" + `
	ServoDeadbandPx     int     ` + "`toml:\"servo_deadband_px\" json:\"servo_deadband_px\"`" + `
	ServoMaxStepDx      int     ` + "`toml:\"servo_max_step_dx\" json:\"servo_max_step_dx\"`" + `
	ServoMaxTurnStreak  int     ` + "`toml:\"servo_max_turn_streak\" json:\"servo_max_turn_streak\"`" + `
	MarkerMinConfidence float64 ` + "`toml:\"marker_min_confidence\" json:\"marker_min_confidence\"`" + `
}

type C3LocomotionConfig struct {
	StepHoldMs            int     ` + "`toml:\"step_hold_ms\" json:\"step_hold_ms\"`" + `
	VaultHoldMs           int     ` + "`toml:\"vault_hold_ms\" json:\"vault_hold_ms\"`" + `
	StrafeHoldMs          int     ` + "`toml:\"strafe_hold_ms\" json:\"strafe_hold_ms\"`" + `
	StuckPixelEps         int     ` + "`toml:\"stuck_pixel_eps\" json:\"stuck_pixel_eps\"`" + `
	StuckStreakLimit      int     ` + "`toml:\"stuck_streak_limit\" json:\"stuck_streak_limit\"`" + `
	MaxApproachSteps      int     ` + "`toml:\"max_approach_steps\" json:\"max_approach_steps\"`" + `
	HysteresisDwellMs     int     ` + "`toml:\"hysteresis_dwell_ms\" json:\"hysteresis_dwell_ms\"`" + `
	GazeChordMaxOffsetDeg float64 ` + "`toml:\"gaze_chord_max_offset_deg\" json:\"gaze_chord_max_offset_deg\"`" + `
}

type C3CombatConfig struct {
	BurstClicks         int     ` + "`toml:\"burst_clicks\" json:\"burst_clicks\"`" + `
	BurstClickHoldMs    int     ` + "`toml:\"burst_click_hold_ms\" json:\"burst_click_hold_ms\"`" + `
	BurstClickGapMs     int     ` + "`toml:\"burst_click_gap_ms\" json:\"burst_click_gap_ms\"`" + `
	MaxArenaDurationS   float64 ` + "`toml:\"max_arena_duration_s\" json:\"max_arena_duration_s\"`" + `
	CombatEntryTimeoutS float64 ` + "`toml:\"combat_entry_timeout_s\" json:\"combat_entry_timeout_s\"`" + `
}

type C3CalibrationConfig struct {
	DefaultYawDegPerPx float64 ` + "`toml:\"default_yaw_deg_per_px\" json:\"default_yaw_deg_per_px\"`" + `
	WalkMPS            float64 ` + "`toml:\"walk_mps\" json:\"walk_mps\"`" + `
	RunMPS             float64 ` + "`toml:\"run_mps\" json:\"run_mps\"`" + `
	SprintMPS          float64 ` + "`toml:\"sprint_mps\" json:\"sprint_mps\"`" + `
	MountTrotMPS       float64 ` + "`toml:\"mount_trot_mps\" json:\"mount_trot_mps\"`" + `
	MountGallopMPS     float64 ` + "`toml:\"mount_gallop_mps\" json:\"mount_gallop_mps\"`" + `
	MountThresholdM    float64 ` + "`toml:\"mount_threshold_m\" json:\"mount_threshold_m\"`" + `
	DismountThresholdM float64 ` + "`toml:\"dismount_threshold_m\" json:\"dismount_threshold_m\"`" + `
	EWMAAlpha          float64 ` + "`toml:\"ewma_alpha\" json:\"ewma_alpha\"`" + `
	PitchClampDownPx      int     ` + "`toml:\"pitch_clamp_down_px\" json:\"pitch_clamp_down_px\"`" + `
	PitchClampUpPx        int     ` + "`toml:\"pitch_clamp_up_px\" json:\"pitch_clamp_up_px\"`" + `
	MouseStepQuantumPx    int     ` + "`toml:\"mouse_step_quantum_px\" json:\"mouse_step_quantum_px\"`" + `
	GamepadYawRampMs      int     ` + "`toml:\"gamepad_yaw_ramp_ms\" json:\"gamepad_yaw_ramp_ms\"`" + `
	GamepadYawRampDeg     float64 ` + "`toml:\"gamepad_yaw_ramp_deg\" json:\"gamepad_yaw_ramp_deg\"`" + `
	GamepadYawRateDegPerS float64 ` + "`toml:\"gamepad_yaw_rate_deg_per_s\" json:\"gamepad_yaw_rate_deg_per_s\"`" + `
}

type NavigationConfig struct {
	BootLoadingTTLS      float64 ` + "`toml:\"boot_loading_ttl_s\" json:\"boot_loading_ttl_s\"`" + `
	WorldLoadingTTLS     float64 ` + "`toml:\"world_loading_ttl_s\" json:\"world_loading_ttl_s\"`" + `
	CutsceneTTLS         float64 ` + "`toml:\"cutscene_ttl_s\" json:\"cutscene_ttl_s\"`" + `
	EdgeRetryLimit       int     ` + "`toml:\"edge_retry_limit\" json:\"edge_retry_limit\"`" + `
	StuckFrameLimit      int     ` + "`toml:\"stuck_frame_limit\" json:\"stuck_frame_limit\"`" + `
	EscUnwindMaxSteps    int     ` + "`toml:\"esc_unwind_max_steps\" json:\"esc_unwind_max_steps\"`" + `
	PollIntervalMs       int     ` + "`toml:\"poll_interval_ms\" json:\"poll_interval_ms\"`" + `
	MaxRouteSteps        int     ` + "`toml:\"max_route_steps\" json:\"max_route_steps\"`" + `
	BlankLoadingTTLS     float64 ` + "`toml:\"blank_loading_ttl_s\" json:\"blank_loading_ttl_s\"`" + `
	BlankLumaMax         float64 ` + "`toml:\"blank_luma_max\" json:\"blank_luma_max\"`" + `
	MaxOverlayDismissals int     ` + "`toml:\"max_overlay_dismissals\" json:\"max_overlay_dismissals\"`" + `
	SettingsTabRingSize  int     ` + "`toml:\"settings_tab_ring_size\" json:\"settings_tab_ring_size\"`" + `
	Cost2DClick          float64 ` + "`toml:\"cost_2d_click\" json:\"cost_2d_click\"`" + `
	CostHomeShortcut     float64 ` + "`toml:\"cost_home_shortcut\" json:\"cost_home_shortcut\"`" + `
	CostFastTravel       float64 ` + "`toml:\"cost_fast_travel\" json:\"cost_fast_travel\"`" + `
	Cost3CApproach       float64 ` + "`toml:\"cost_3c_approach\" json:\"cost_3c_approach\"`" + `
	SplashDefaultTTLMs   int     ` + "`toml:\"splash_default_ttl_ms\" json:\"splash_default_ttl_ms\"`" + `
	MapZoomResetTicks    int     ` + "`toml:\"map_zoom_reset_ticks\" json:\"map_zoom_reset_ticks\"`" + `
	MapPanStepPx         int     ` + "`toml:\"map_pan_step_px\" json:\"map_pan_step_px\"`" + `
	MapPanMinFlowConf    float64 ` + "`toml:\"map_pan_min_flow_conf\" json:\"map_pan_min_flow_conf\"`" + `
}

type SafetyConfig struct {
	DefaultMinStaminaReserve int ` + "`toml:\"default_min_stamina_reserve\" json:\"default_min_stamina_reserve\"`" + `
	SingleTrialMinStamina    int ` + "`toml:\"single_trial_min_stamina\" json:\"single_trial_min_stamina\"`" + `
	DoubleTrialMinStamina    int ` + "`toml:\"double_trial_min_stamina\" json:\"double_trial_min_stamina\"`" + `
}

type DiagConfig struct {
	MaxStreamBytes int64 ` + "`toml:\"max_stream_bytes\" json:\"max_stream_bytes\"`" + `
	BackupCount    int   ` + "`toml:\"backup_count\" json:\"backup_count\"`" + `
	ParentPollMs   int   ` + "`toml:\"parent_poll_ms\" json:\"parent_poll_ms\"`" + `
}

type PreflightConfig struct {
	WarnAutoHDR        bool    ` + "`toml:\"warn_auto_hdr\" json:\"warn_auto_hdr\"`" + `
	WarnOcclusion      bool    ` + "`toml:\"warn_occlusion\" json:\"warn_occlusion\"`" + `
	OcclusionGridCols  int     ` + "`toml:\"occlusion_grid_cols\" json:\"occlusion_grid_cols\"`" + `
	OcclusionGridRows  int     ` + "`toml:\"occlusion_grid_rows\" json:\"occlusion_grid_rows\"`" + `
	OcclusionRatioWarn float64 ` + "`toml:\"occlusion_ratio_warn\" json:\"occlusion_ratio_warn\"`" + `
}

type ChannelSpec struct {
	ID                 string   ` + "`toml:\"id\" json:\"id\"`" + `
	Label              string   ` + "`toml:\"label\" json:\"label\"`" + `
	ResourcePack       string   ` + "`toml:\"resource_pack\" json:\"resource_pack\"`" + `
	WindowClassRegex   string   ` + "`toml:\"window_class_regex\" json:\"window_class_regex\"`" + `
	WindowTitleRegex   string   ` + "`toml:\"window_title_regex\" json:\"window_title_regex\"`" + `
	ClientExe          string   ` + "`toml:\"client_exe\" json:\"client_exe\"`" + `
	LauncherExe        string   ` + "`toml:\"launcher_exe\" json:\"launcher_exe\"`" + `
	LauncherClassRegex string   ` + "`toml:\"launcher_class_regex\" json:\"launcher_class_regex\"`" + `
	LauncherTitleRegex string   ` + "`toml:\"launcher_title_regex\" json:\"launcher_title_regex\"`" + `
	LauncherStartX     float64  ` + "`toml:\"launcher_start_x\" json:\"launcher_start_x\"`" + `
	LauncherStartY     float64  ` + "`toml:\"launcher_start_y\" json:\"launcher_start_y\"`" + `
	SDKMarkerDLL       string   ` + "`toml:\"sdk_marker_dll\" json:\"sdk_marker_dll\"`" + `
	UninstallTokens    []string ` + "`toml:\"uninstall_tokens\" json:\"uninstall_tokens\"`" + `
	ProtocolURL        string   ` + "`toml:\"protocol_url\" json:\"protocol_url\"`" + `
	HasBilibiliSDK     bool     ` + "`toml:\"has_bilibili_sdk\" json:\"has_bilibili_sdk\"`" + `
}
`)

	fmt.Fprintf(&b, "\nfunc Default() Snapshot {\n\treturn Snapshot{\n")
	fmt.Fprintf(&b, "\t\tViewport: ViewportConfig{ReferenceWidth: %d, ReferenceHeight: %d, StaminaPlusGuardRightPx: %d, StaminaPlusGuardTopPx: %d},\n",
		r.Viewport.ReferenceWidth, r.Viewport.ReferenceHeight, r.Viewport.StaminaPlusGuardRightPx, r.Viewport.StaminaPlusGuardTopPx)
	fmt.Fprintf(&b, "\t\tInput: InputConfig{ForegroundSettleMs: %d, KeyTapHoldMs: %d, MouseHoldMs: %d, PollIntervalMs: %d, ClickJitterRadiusPx: %d, Gamepad3DMode: %s},\n",
		r.Input.ForegroundSettleMs, r.Input.KeyTapHoldMs, r.Input.MouseHoldMs, r.Input.PollIntervalMs, r.Input.ClickJitterRadiusPx, strconv.Quote(r.Input.Gamepad3DMode))
	fmt.Fprintf(&b, "\t\tC3: C3Config{\n")
	fmt.Fprintf(&b, "\t\t\tCamera: C3CameraConfig{ProbeDxPx: %d, CalibrationPairs: %d, MaxAsymmetryRatio: %v, YawToleranceDeg: %v, MaxTurnIters: %d, ServoGain: %v, ServoDeadbandPx: %d, ServoMaxStepDx: %d, ServoMaxTurnStreak: %d, MarkerMinConfidence: %v},\n",
		r.C3.Camera.ProbeDxPx, r.C3.Camera.CalibrationPairs, r.C3.Camera.MaxAsymmetryRatio, r.C3.Camera.YawToleranceDeg, r.C3.Camera.MaxTurnIters,
		r.C3.Camera.ServoGain, r.C3.Camera.ServoDeadbandPx, r.C3.Camera.ServoMaxStepDx, r.C3.Camera.ServoMaxTurnStreak, r.C3.Camera.MarkerMinConfidence)
	fmt.Fprintf(&b, "\t\t\tLocomotion: C3LocomotionConfig{StepHoldMs: %d, VaultHoldMs: %d, StrafeHoldMs: %d, StuckPixelEps: %d, StuckStreakLimit: %d, MaxApproachSteps: %d, HysteresisDwellMs: %d, GazeChordMaxOffsetDeg: %v},\n",
		r.C3.Locomotion.StepHoldMs, r.C3.Locomotion.VaultHoldMs, r.C3.Locomotion.StrafeHoldMs, r.C3.Locomotion.StuckPixelEps, r.C3.Locomotion.StuckStreakLimit, r.C3.Locomotion.MaxApproachSteps, r.C3.Locomotion.HysteresisDwellMs, r.C3.Locomotion.GazeChordMaxOffsetDeg)
	fmt.Fprintf(&b, "\t\t\tCombat: C3CombatConfig{BurstClicks: %d, BurstClickHoldMs: %d, BurstClickGapMs: %d, MaxArenaDurationS: %v, CombatEntryTimeoutS: %v},\n",
		r.C3.Combat.BurstClicks, r.C3.Combat.BurstClickHoldMs, r.C3.Combat.BurstClickGapMs, r.C3.Combat.MaxArenaDurationS, r.C3.Combat.CombatEntryTimeoutS)
	fmt.Fprintf(&b, "\t\t\tCalibration: C3CalibrationConfig{DefaultYawDegPerPx: %v, WalkMPS: %v, RunMPS: %v, SprintMPS: %v, MountTrotMPS: %v, MountGallopMPS: %v, MountThresholdM: %v, DismountThresholdM: %v, EWMAAlpha: %v, PitchClampDownPx: %d, PitchClampUpPx: %d, MouseStepQuantumPx: %d, GamepadYawRampMs: %d, GamepadYawRampDeg: %v, GamepadYawRateDegPerS: %v},\n",
		r.C3.Calibration.DefaultYawDegPerPx, r.C3.Calibration.WalkMPS, r.C3.Calibration.RunMPS, r.C3.Calibration.SprintMPS, r.C3.Calibration.MountTrotMPS,
		r.C3.Calibration.MountGallopMPS, r.C3.Calibration.MountThresholdM, r.C3.Calibration.DismountThresholdM, r.C3.Calibration.EWMAAlpha,
		r.C3.Calibration.PitchClampDownPx, r.C3.Calibration.PitchClampUpPx, r.C3.Calibration.MouseStepQuantumPx,
		r.C3.Calibration.GamepadYawRampMs, r.C3.Calibration.GamepadYawRampDeg, r.C3.Calibration.GamepadYawRateDegPerS)
	fmt.Fprintf(&b, "\t\t},\n")
	fmt.Fprintf(&b, "\t\tNavigation: NavigationConfig{BootLoadingTTLS: %v, WorldLoadingTTLS: %v, CutsceneTTLS: %v, EdgeRetryLimit: %d, StuckFrameLimit: %d, EscUnwindMaxSteps: %d, PollIntervalMs: %d, MaxRouteSteps: %d, BlankLoadingTTLS: %v, BlankLumaMax: %v, MaxOverlayDismissals: %d, SettingsTabRingSize: %d, Cost2DClick: %v, CostHomeShortcut: %v, CostFastTravel: %v, Cost3CApproach: %v, SplashDefaultTTLMs: %d, MapZoomResetTicks: %d, MapPanStepPx: %d, MapPanMinFlowConf: %v},\n",
		r.Navigation.BootLoadingTTLS, r.Navigation.WorldLoadingTTLS, r.Navigation.CutsceneTTLS, r.Navigation.EdgeRetryLimit, r.Navigation.StuckFrameLimit,
		r.Navigation.EscUnwindMaxSteps, r.Navigation.PollIntervalMs, r.Navigation.MaxRouteSteps, r.Navigation.BlankLoadingTTLS, r.Navigation.BlankLumaMax, r.Navigation.MaxOverlayDismissals,
		r.Navigation.SettingsTabRingSize, r.Navigation.Cost2DClick, r.Navigation.CostHomeShortcut, r.Navigation.CostFastTravel, r.Navigation.Cost3CApproach,
		r.Navigation.SplashDefaultTTLMs, r.Navigation.MapZoomResetTicks, r.Navigation.MapPanStepPx, r.Navigation.MapPanMinFlowConf)
	fmt.Fprintf(&b, "\t\tSafety: SafetyConfig{DefaultMinStaminaReserve: %d, SingleTrialMinStamina: %d, DoubleTrialMinStamina: %d},\n",
		r.Safety.DefaultMinStaminaReserve, r.Safety.SingleTrialMinStamina, r.Safety.DoubleTrialMinStamina)
	fmt.Fprintf(&b, "\t\tDiag: DiagConfig{MaxStreamBytes: %d, BackupCount: %d, ParentPollMs: %d},\n",
		r.Diag.MaxStreamBytes, r.Diag.BackupCount, r.Diag.ParentPollMs)
	fmt.Fprintf(&b, "\t\tPreflight: PreflightConfig{WarnAutoHDR: %t, WarnOcclusion: %t, OcclusionGridCols: %d, OcclusionGridRows: %d, OcclusionRatioWarn: %v},\n",
		r.Preflight.WarnAutoHDR, r.Preflight.WarnOcclusion, r.Preflight.OcclusionGridCols, r.Preflight.OcclusionGridRows, r.Preflight.OcclusionRatioWarn)
	fmt.Fprintf(&b, "\t\tChannels: []ChannelSpec{\n")
	for _, ch := range r.Channels {
		fmt.Fprintf(&b, "\t\t\t{ID: %s, Label: %s, ResourcePack: %s, WindowClassRegex: %s, WindowTitleRegex: %s, ClientExe: %s, LauncherExe: %s, LauncherClassRegex: %s, LauncherTitleRegex: %s, LauncherStartX: %v, LauncherStartY: %v, SDKMarkerDLL: %s, UninstallTokens: []string{",
			strconv.Quote(ch.ID), strconv.Quote(ch.Label), strconv.Quote(ch.ResourcePack),
			strconv.Quote(ch.WindowClassRegex), strconv.Quote(ch.WindowTitleRegex),
			strconv.Quote(ch.ClientExe), strconv.Quote(ch.LauncherExe),
			strconv.Quote(ch.LauncherClassRegex), strconv.Quote(ch.LauncherTitleRegex),
			ch.LauncherStartX, ch.LauncherStartY, strconv.Quote(ch.SDKMarkerDLL))
		for i, tok := range ch.UninstallTokens {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(strconv.Quote(tok))
		}
		fmt.Fprintf(&b, "}, ProtocolURL: %s, HasBilibiliSDK: %t},\n", strconv.Quote(ch.ProtocolURL), ch.HasBilibiliSDK)
	}
	b.WriteString("\t\t},\n\t}\n}\n")
	return format.Source(b.Bytes())
}
