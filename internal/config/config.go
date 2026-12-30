package config

// Snapshot holds all deterministic runtime configuration defaults overlaid with optional local.toml overrides.
type Snapshot struct {
	Viewport   ViewportConfig   `toml:"viewport" json:"viewport"`
	Input      InputConfig      `toml:"input" json:"input"`
	C3         C3Config         `toml:"c3" json:"c3"`
	Navigation NavigationConfig `toml:"navigation" json:"navigation"`
	Safety     SafetyConfig     `toml:"safety" json:"safety"`
	Diag       DiagConfig       `toml:"diag" json:"diag"`
	Preflight  PreflightConfig  `toml:"preflight" json:"preflight"`
	Channels   []ChannelSpec    `toml:"channels" json:"channels"`
}

// Config is an alias for Snapshot kept for callers expecting config.Config.
type Config = Snapshot

type ViewportConfig struct {
	ReferenceWidth          int `toml:"reference_width" json:"reference_width"`
	ReferenceHeight         int `toml:"reference_height" json:"reference_height"`
	StaminaPlusGuardRightPx int `toml:"stamina_plus_guard_right_px" json:"stamina_plus_guard_right_px"`
	StaminaPlusGuardTopPx   int `toml:"stamina_plus_guard_top_px" json:"stamina_plus_guard_top_px"`
}

type InputConfig struct {
	ForegroundSettleMs  int               `toml:"foreground_settle_ms" json:"foreground_settle_ms"`
	KeyTapHoldMs        int               `toml:"key_tap_hold_ms" json:"key_tap_hold_ms"`
	MouseHoldMs         int               `toml:"mouse_hold_ms" json:"mouse_hold_ms"`
	PollIntervalMs      int               `toml:"poll_interval_ms" json:"poll_interval_ms"`
	ClickJitterRadiusPx int               `toml:"click_jitter_radius_px" json:"click_jitter_radius_px"`
	Keymap              map[string]string `toml:"keymap" json:"keymap"`
}

type C3Config struct {
	Camera      C3CameraConfig      `toml:"camera" json:"camera"`
	Locomotion  C3LocomotionConfig  `toml:"locomotion" json:"locomotion"`
	Combat      C3CombatConfig      `toml:"combat" json:"combat"`
	Calibration C3CalibrationConfig `toml:"calibration" json:"calibration"`
}

type C3CameraConfig struct {
	ProbeDxPx           int     `toml:"probe_dx_px" json:"probe_dx_px"`
	CalibrationPairs    int     `toml:"calibration_pairs" json:"calibration_pairs"`
	MaxAsymmetryRatio   float64 `toml:"max_asymmetry_ratio" json:"max_asymmetry_ratio"`
	YawToleranceDeg     float64 `toml:"yaw_tolerance_deg" json:"yaw_tolerance_deg"`
	MaxTurnIters        int     `toml:"max_turn_iters" json:"max_turn_iters"`
	ServoGain           float64 `toml:"servo_gain" json:"servo_gain"`
	ServoDeadbandPx     int     `toml:"servo_deadband_px" json:"servo_deadband_px"`
	ServoMaxStepDx      int     `toml:"servo_max_step_dx" json:"servo_max_step_dx"`
	MarkerMinConfidence float64 `toml:"marker_min_confidence" json:"marker_min_confidence"`
}

type C3LocomotionConfig struct {
	StepHoldMs            int     `toml:"step_hold_ms" json:"step_hold_ms"`
	VaultHoldMs           int     `toml:"vault_hold_ms" json:"vault_hold_ms"`
	StrafeHoldMs          int     `toml:"strafe_hold_ms" json:"strafe_hold_ms"`
	StuckPixelEps         int     `toml:"stuck_pixel_eps" json:"stuck_pixel_eps"`
	StuckStreakLimit      int     `toml:"stuck_streak_limit" json:"stuck_streak_limit"`
	MaxApproachSteps      int     `toml:"max_approach_steps" json:"max_approach_steps"`
	HysteresisDwellMs     int     `toml:"hysteresis_dwell_ms" json:"hysteresis_dwell_ms"`
	GazeChordMaxOffsetDeg float64 `toml:"gaze_chord_max_offset_deg" json:"gaze_chord_max_offset_deg"`
}

type C3CombatConfig struct {
	BurstClicks         int     `toml:"burst_clicks" json:"burst_clicks"`
	BurstClickHoldMs    int     `toml:"burst_click_hold_ms" json:"burst_click_hold_ms"`
	BurstClickGapMs     int     `toml:"burst_click_gap_ms" json:"burst_click_gap_ms"`
	MaxArenaDurationS   float64 `toml:"max_arena_duration_s" json:"max_arena_duration_s"`
	CombatEntryTimeoutS float64 `toml:"combat_entry_timeout_s" json:"combat_entry_timeout_s"`
}

type C3CalibrationConfig struct {
	DefaultYawDegPerPx float64 `toml:"default_yaw_deg_per_px" json:"default_yaw_deg_per_px"`
	WalkMPS            float64 `toml:"walk_mps" json:"walk_mps"`
	RunMPS             float64 `toml:"run_mps" json:"run_mps"`
	SprintMPS          float64 `toml:"sprint_mps" json:"sprint_mps"`
	MountTrotMPS       float64 `toml:"mount_trot_mps" json:"mount_trot_mps"`
	MountGallopMPS     float64 `toml:"mount_gallop_mps" json:"mount_gallop_mps"`
	MountThresholdM    float64 `toml:"mount_threshold_m" json:"mount_threshold_m"`
	DismountThresholdM float64 `toml:"dismount_threshold_m" json:"dismount_threshold_m"`
	EWMAAlpha          float64 `toml:"ewma_alpha" json:"ewma_alpha"`
	PitchClampDownPx   int     `toml:"pitch_clamp_down_px" json:"pitch_clamp_down_px"`
	PitchClampUpPx     int     `toml:"pitch_clamp_up_px" json:"pitch_clamp_up_px"`
	MouseStepQuantumPx int     `toml:"mouse_step_quantum_px" json:"mouse_step_quantum_px"`
}

type NavigationConfig struct {
	BootLoadingTTLS      float64 `toml:"boot_loading_ttl_s" json:"boot_loading_ttl_s"`
	WorldLoadingTTLS     float64 `toml:"world_loading_ttl_s" json:"world_loading_ttl_s"`
	CutsceneTTLS         float64 `toml:"cutscene_ttl_s" json:"cutscene_ttl_s"`
	EdgeRetryLimit       int     `toml:"edge_retry_limit" json:"edge_retry_limit"`
	StuckFrameLimit      int     `toml:"stuck_frame_limit" json:"stuck_frame_limit"`
	EscUnwindMaxSteps    int     `toml:"esc_unwind_max_steps" json:"esc_unwind_max_steps"`
	PollIntervalMs       int     `toml:"poll_interval_ms" json:"poll_interval_ms"`
	MaxRouteSteps        int     `toml:"max_route_steps" json:"max_route_steps"`
	BlankLoadingTTLS     float64 `toml:"blank_loading_ttl_s" json:"blank_loading_ttl_s"`
	BlankLumaMax         float64 `toml:"blank_luma_max" json:"blank_luma_max"`
	MaxOverlayDismissals int     `toml:"max_overlay_dismissals" json:"max_overlay_dismissals"`
	SettingsTabRingSize  int     `toml:"settings_tab_ring_size" json:"settings_tab_ring_size"`
	Cost2DClick          float64 `toml:"cost_2d_click" json:"cost_2d_click"`
	CostHomeShortcut     float64 `toml:"cost_home_shortcut" json:"cost_home_shortcut"`
	CostFastTravel       float64 `toml:"cost_fast_travel" json:"cost_fast_travel"`
	Cost3CApproach       float64 `toml:"cost_3c_approach" json:"cost_3c_approach"`
	SplashDefaultTTLMs   int     `toml:"splash_default_ttl_ms" json:"splash_default_ttl_ms"`
	MapZoomResetTicks    int     `toml:"map_zoom_reset_ticks" json:"map_zoom_reset_ticks"`
	MapPanStepPx         int     `toml:"map_pan_step_px" json:"map_pan_step_px"`
	MapPanMinFlowConf    float64 `toml:"map_pan_min_flow_conf" json:"map_pan_min_flow_conf"`
}

type SafetyConfig struct {
	DefaultMinStaminaReserve int `toml:"default_min_stamina_reserve" json:"default_min_stamina_reserve"`
	SingleTrialMinStamina    int `toml:"single_trial_min_stamina" json:"single_trial_min_stamina"`
	DoubleTrialMinStamina    int `toml:"double_trial_min_stamina" json:"double_trial_min_stamina"`
}

type DiagConfig struct {
	MaxStreamBytes int64 `toml:"max_stream_bytes" json:"max_stream_bytes"`
	BackupCount    int   `toml:"backup_count" json:"backup_count"`
	ParentPollMs   int   `toml:"parent_poll_ms" json:"parent_poll_ms"`
}

type PreflightConfig struct {
	WarnAutoHDR        bool    `toml:"warn_auto_hdr" json:"warn_auto_hdr"`
	WarnOcclusion      bool    `toml:"warn_occlusion" json:"warn_occlusion"`
	OcclusionGridCols  int     `toml:"occlusion_grid_cols" json:"occlusion_grid_cols"`
	OcclusionGridRows  int     `toml:"occlusion_grid_rows" json:"occlusion_grid_rows"`
	OcclusionRatioWarn float64 `toml:"occlusion_ratio_warn" json:"occlusion_ratio_warn"`
}

type ChannelSpec struct {
	ID                 string   `toml:"id" json:"id"`
	Label              string   `toml:"label" json:"label"`
	ResourcePack       string   `toml:"resource_pack" json:"resource_pack"`
	WindowClassRegex   string   `toml:"window_class_regex" json:"window_class_regex"`
	WindowTitleRegex   string   `toml:"window_title_regex" json:"window_title_regex"`
	ClientExe          string   `toml:"client_exe" json:"client_exe"`
	LauncherExe        string   `toml:"launcher_exe" json:"launcher_exe"`
	LauncherClassRegex string   `toml:"launcher_class_regex" json:"launcher_class_regex"`
	LauncherTitleRegex string   `toml:"launcher_title_regex" json:"launcher_title_regex"`
	LauncherStartX     float64  `toml:"launcher_start_x" json:"launcher_start_x"`
	LauncherStartY     float64  `toml:"launcher_start_y" json:"launcher_start_y"`
	SDKMarkerDLL       string   `toml:"sdk_marker_dll" json:"sdk_marker_dll"`
	UninstallTokens    []string `toml:"uninstall_tokens" json:"uninstall_tokens"`
	ProtocolURL        string   `toml:"protocol_url" json:"protocol_url"`
	HasBilibiliSDK     bool     `toml:"has_bilibili_sdk" json:"has_bilibili_sdk"`
}

// Default returns the canonical pure-Go configuration defaults with zero codegen.
func Default() Snapshot {
	return Snapshot{
		Viewport: ViewportConfig{
			ReferenceWidth:          1280,
			ReferenceHeight:         720,
			StaminaPlusGuardRightPx: 280,
			StaminaPlusGuardTopPx:   65,
		},
		Input: InputConfig{
			ForegroundSettleMs:  80,
			KeyTapHoldMs:        50,
			MouseHoldMs:         75,
			PollIntervalMs:      350,
			ClickJitterRadiusPx: 4,
			Keymap:              map[string]string{},
		},
		C3: C3Config{
			Camera: C3CameraConfig{
				ProbeDxPx:           1800,
				CalibrationPairs:    2,
				MaxAsymmetryRatio:   0.25,
				YawToleranceDeg:     6,
				MaxTurnIters:        5,
				ServoGain:           0.72,
				ServoDeadbandPx:     125,
				ServoMaxStepDx:      420,
				MarkerMinConfidence: 0.6,
			},
			Locomotion: C3LocomotionConfig{
				StepHoldMs:            360,
				VaultHoldMs:           580,
				StrafeHoldMs:          650,
				StuckPixelEps:         22,
				StuckStreakLimit:      3,
				MaxApproachSteps:      45,
				HysteresisDwellMs:     140,
				GazeChordMaxOffsetDeg: 22.5,
			},
			Combat: C3CombatConfig{
				BurstClicks:         10,
				BurstClickHoldMs:    70,
				BurstClickGapMs:     55,
				MaxArenaDurationS:   150,
				CombatEntryTimeoutS: 18,
			},
			Calibration: C3CalibrationConfig{
				DefaultYawDegPerPx: 0.0554,
				WalkMPS:            1.67,
				RunMPS:             4.67,
				SprintMPS:          7,
				MountTrotMPS:       10,
				MountGallopMPS:     11.6,
				MountThresholdM:    40,
				DismountThresholdM: 12,
				EWMAAlpha:          0.25,
				PitchClampDownPx:   1500,
				PitchClampUpPx:     -2000,
				MouseStepQuantumPx: 20,
			},
		},
		Navigation: NavigationConfig{
			BootLoadingTTLS:      50,
			WorldLoadingTTLS:     30,
			CutsceneTTLS:         25,
			EdgeRetryLimit:       3,
			StuckFrameLimit:      6,
			EscUnwindMaxSteps:    4,
			PollIntervalMs:       250,
			MaxRouteSteps:        16,
			BlankLoadingTTLS:     30,
			BlankLumaMax:         8,
			MaxOverlayDismissals: 8,
			SettingsTabRingSize:  9,
			Cost2DClick:          1,
			CostHomeShortcut:     2.5,
			CostFastTravel:       4,
			Cost3CApproach:       25,
			SplashDefaultTTLMs:   2000,
			MapZoomResetTicks:    6,
			MapPanStepPx:         260,
			MapPanMinFlowConf:    0.35,
		},
		Safety: SafetyConfig{
			DefaultMinStaminaReserve: 0,
			SingleTrialMinStamina:    30,
			DoubleTrialMinStamina:    60,
		},
		Diag: DiagConfig{
			MaxStreamBytes: 5242880,
			BackupCount:    3,
			ParentPollMs:   1000,
		},
		Preflight: PreflightConfig{
			WarnAutoHDR:        true,
			WarnOcclusion:      true,
			OcclusionGridCols:  64,
			OcclusionGridRows:  36,
			OcclusionRatioWarn: 0.08,
		},
		Channels: []ChannelSpec{
			{
				ID:                 "official_cn",
				Label:              "CN Official (官服)",
				ResourcePack:       "CN",
				WindowClassRegex:   "^UnrealWindow$",
				WindowTitleRegex:   "^SilverPalace\\s*$",
				ClientExe:          "SilverPalaceClient.exe",
				LauncherExe:        "Launcher.exe",
				LauncherClassRegex: "^Qt.*QWindow.*$",
				LauncherTitleRegex: "^(白银之城.*|Silver\\s*Palace.*)$",
				LauncherStartX:     0.86,
				LauncherStartY:     0.801,
				SDKMarkerDLL:       "SilverPalaceSDK.dll",
				UninstallTokens:    []string{"SilverPalaceLauncherCN", "SilverPalaceCN", "SilverPalace", "白银之城"},
				ProtocolURL:        "",
				HasBilibiliSDK:     false,
			},
			{
				ID:                 "bilibili_cn",
				Label:              "CN Bilibili (B服)",
				ResourcePack:       "CN",
				WindowClassRegex:   "^UnrealWindow$",
				WindowTitleRegex:   "^SilverPalace\\s*$",
				ClientExe:          "SilverPalaceClient.exe",
				LauncherExe:        "Launcher.exe",
				LauncherClassRegex: "^Qt.*QWindow.*$",
				LauncherTitleRegex: "^(白银之城.*|Silver\\s*Palace.*)$",
				LauncherStartX:     0.86,
				LauncherStartY:     0.801,
				SDKMarkerDLL:       "PCGameSDK.dll",
				UninstallTokens:    []string{"SilverPalaceLauncherBilibili", "SilverPalaceBilibili", "SilverPalace_Bili", "SilverPalaceBili", "BiliBili"},
				ProtocolURL:        "",
				HasBilibiliSDK:     true,
			},
			{
				ID:                 "global",
				Label:              "Global (国际服)",
				ResourcePack:       "Global-EN",
				WindowClassRegex:   "^UnrealWindow$",
				WindowTitleRegex:   "^SilverPalace\\s*$",
				ClientExe:          "SilverPalaceClient.exe",
				LauncherExe:        "Launcher.exe",
				LauncherClassRegex: "^Qt.*QWindow.*$",
				LauncherTitleRegex: "^(Silver\\s*Palace.*|白银之城.*)$",
				LauncherStartX:     0.86,
				LauncherStartY:     0.801,
				SDKMarkerDLL:       "GlobalSDK.dll",
				UninstallTokens:    []string{"SilverPalaceLauncherGlobal", "SilverPalaceGlobal", "Silver Palace Global"},
				ProtocolURL:        "",
				HasBilibiliSDK:     false,
			},
		},
	}
}
