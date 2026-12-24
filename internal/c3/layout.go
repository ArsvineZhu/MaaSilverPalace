package c3

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"sync"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

//go:embed c3_layout.json
var embeddedLayoutJSON []byte

type Layout struct {
	ReferenceResolution [2]int               `json:"reference_resolution"`
	Keymap              KeymapSpec           `json:"keymap"`
	GamepadKeymap       GamepadKeymapSpec    `json:"gamepad_keymap"`
	CameraRig           CameraRigSpec        `json:"camera_rig"`
	OffscreenEllipse    OffscreenEllipseSpec `json:"offscreen_ellipse"`
	Minimap             MinimapSpec          `json:"minimap"`
	QTEIcons            QTESpec              `json:"qte_icons"`
	CombatHUD           CombatHUDSpec        `json:"combat_hud"`
	HUDROIs             map[string]ROISpec   `json:"hud_rois"`
	Timing              TimingSpec           `json:"timing"`
	Digest              string               `json:"-"`
}

type CameraRigSpec struct {
	HFOVDeg          float64    `json:"hfov_deg"`
	FocalPx720       float64    `json:"focal_px_720"`
	ShoulderOffsetM  float64    `json:"shoulder_offset_m"`
	PitchLimitsDeg   [2]float64 `json:"pitch_limits_deg"`
	BehindLatchEnter float64    `json:"behind_latch_enter_deg"`
	BehindLatchExit  float64    `json:"behind_latch_exit_deg"`
}

type OffscreenEllipseSpec struct {
	Center  [2]int  `json:"center"`
	Rx      float64 `json:"rx"`
	RyUp    float64 `json:"ry_up"`
	RyDown  float64 `json:"ry_down"`
	BandMin float64 `json:"band_min"`
	BandMax float64 `json:"band_max"`
}

type GamepadKeymapSpec struct {
	Party            [4]string            `json:"party"`
	Overworld        GamepadOverworldSpec `json:"overworld"`
	SimplifiedCombat GamepadCombatSpec    `json:"simplified_combat"`
	ClassicCombat    GamepadCombatSpec    `json:"classic_combat"`
}

type GamepadOverworldSpec struct {
	Interact string `json:"interact"`
	Jump     string `json:"jump"`
	Sprint   string `json:"sprint"`
	Mount    string `json:"mount"`
	Observe  string `json:"observe"`
	Grapple  string `json:"grapple"`
}

type GamepadCombatSpec struct {
	Attack  string `json:"attack"`
	Parry   string `json:"parry"`
	Dodge   string `json:"dodge"`
	Skill   string `json:"skill"`
	Ult     string `json:"ult"`
	Execute string `json:"execute"`
	LockOn  string `json:"lock_on"`
}

type KeymapSpec struct {
	Forward      int    `json:"forward"`
	Backward     int    `json:"backward"`
	Left         int    `json:"left"`
	Right        int    `json:"right"`
	WalkToggle   int    `json:"walk_toggle"`
	Sprint       int    `json:"sprint"`
	Jump         int    `json:"jump"`
	Skill        int    `json:"skill"`
	Ult          int    `json:"ult"`
	Interact     int    `json:"interact"`
	QuestTrack   int    `json:"quest_track"`
	Mount        int    `json:"mount"`
	UnlockCursor int    `json:"unlock_cursor"`
	Party        [4]int `json:"party"`
	AttackButton string `json:"attack_button"`
	ParryButton  string `json:"parry_button"`
	LockOnButton string `json:"lock_on_button"`
}

type MinimapSpec struct {
	Center          [2]int              `json:"center"`
	OverworldCenter [2]int              `json:"overworld_center"`
	ArenaCenter     [2]int              `json:"arena_center"`
	BezelRadiusPx   float64             `json:"bezel_radius_px"`
	ArenaVMax       float64             `json:"arena_v_max"`
	CropRadius      int                 `json:"crop_radius"`
	MaskRect        [4]int              `json:"mask_rect"`
	Anchor          contract.AnchorMode `json:"anchor"`
	Frustum         FrustumSpec         `json:"frustum"`
	Radar           RadarSpec           `json:"radar"`
}

func (m MinimapSpec) CenterFor(arena bool) [2]int {
	if arena && (m.ArenaCenter[0] > 0 || m.ArenaCenter[1] > 0) {
		return m.ArenaCenter
	}
	if !arena && (m.OverworldCenter[0] > 0 || m.OverworldCenter[1] > 0) {
		return m.OverworldCenter
	}
	return m.Center
}

type FrustumSpec struct {
	HalfAngleDeg      float64 `json:"half_angle_deg"`
	InnerRadiusPx     float64 `json:"inner_radius_px"`
	OuterDepthPx      float64 `json:"outer_depth_px"`
	ArrowMaskRadiusPx float64 `json:"arrow_mask_radius_px"`
	WhiteLumaMin      int     `json:"white_luma_min"`
	WhiteChromaMax    int     `json:"white_chroma_max"`
}

type HSVRange struct {
	HMin      int `json:"h_min"`
	HMax      int `json:"h_max"`
	HLowMax   int `json:"h_low_max"`
	HHighMin  int `json:"h_high_min"`
	SMin      int `json:"s_min"`
	VMin      int `json:"v_min"`
	MinPixels int `json:"min_pixels"`
}

type RadarSpec struct {
	InnerExcludeRadiusPx float64  `json:"inner_exclude_radius_px"`
	RimInnerRadiusPx     float64  `json:"rim_inner_radius_px"`
	RimOuterRadiusPx     float64  `json:"rim_outer_radius_px"`
	MeleeRadiusPx        float64  `json:"melee_radius_px"`
	ParryOrange          HSVRange `json:"parry_orange"`
	DodgeRed             HSVRange `json:"dodge_red"`
	CalmYellow           HSVRange `json:"calm_yellow"`
	RimArcGold           HSVRange `json:"rim_arc_gold"`
}

type QTESpec struct {
	ROIBox                 [4]int              `json:"roi_box"`
	Anchor                 contract.AnchorMode `json:"anchor"`
	ParryTemplate          string              `json:"parry_template"`
	ParryGamepadTemplate   string              `json:"parry_gamepad_template"`
	DodgeTemplate          string              `json:"dodge_template"`
	ExecuteTemplate        string              `json:"execute_template"`
	ParryThreshold         float64             `json:"parry_threshold"`
	DodgeThreshold         float64             `json:"dodge_threshold"`
	ExecuteThreshold       float64             `json:"execute_threshold"`
	ParryPreAlertThreshold float64             `json:"parry_pre_alert_threshold"`
	DodgePreAlertThreshold float64             `json:"dodge_pre_alert_threshold"`
	MinContrastRatio       float64             `json:"min_contrast_ratio"`
	ConfirmFrames          int                 `json:"confirm_frames"`
	ConfirmWindowMs        int                 `json:"confirm_window_ms"`
	CooldownMs             int                 `json:"cooldown_ms"`
}

type CombatHUDSpec struct {
	HPBarROI        [4]int    `json:"hp_bar_roi"`
	HPCenterIgnoreX [2]int    `json:"hp_center_ignore_x"`
	HPFilledSMax    int       `json:"hp_filled_s_max"`
	HPFilledVMin    int       `json:"hp_filled_v_min"`
	HPEmptyVMax     int       `json:"hp_empty_v_max"`
	LowHPThreshold  float64   `json:"low_hp_threshold"`
	UltROI          [4]int    `json:"ult_roi"`
	UltGlow         HSVRange  `json:"ult_glow"`
	SkillROI        [4]int    `json:"skill_roi"`
	SkillReadyVMin  int       `json:"skill_ready_v_min"`
	RadialSlots     [4][2]int `json:"radial_slots"`
	RadialCircles   [4][3]int `json:"radial_circles"`
	AssistStripROI  [4]int    `json:"assist_strip_roi"`
}

type ROISpec struct {
	Box           [4]int              `json:"box"`
	Anchor        contract.AnchorMode `json:"anchor"`
	Terms         map[string][]string `json:"terms"`
	IgnoreXGteRef int                 `json:"ignore_x_gte_ref,omitempty"`
	ParryTerms    map[string][]string `json:"parry_terms,omitempty"`
	DodgeTerms    map[string][]string `json:"dodge_terms,omitempty"`
}

func (r ROISpec) Rect() contract.Rect {
	return contract.RectFromArray(r.Box)
}

type TimingSpec struct {
	InteractHoldMs     int     `json:"interact_hold_ms"`
	PartySwitchHoldMs  int     `json:"party_switch_hold_ms"`
	SkillHoldMs        int     `json:"skill_hold_ms"`
	UltHoldMs          int     `json:"ult_hold_ms"`
	ParryHoldMs        int     `json:"parry_hold_ms"`
	DodgeHoldMs        int     `json:"dodge_hold_ms"`
	LockOnHoldMs       int     `json:"lock_on_hold_ms"`
	VaultJumpDelayMs   int     `json:"vault_jump_delay_ms"`
	VaultJumpHoldMs    int     `json:"vault_jump_hold_ms"`
	UnstuckBackMs      int     `json:"unstuck_back_ms"`
	CalibrationSettleS float64 `json:"calibration_settle_s"`
	TurnSettleS        float64 `json:"turn_settle_s"`
	ApproachPollS      float64 `json:"approach_poll_s"`
	CombatPollS        float64 `json:"combat_poll_s"`
}

var (
	layoutOnce sync.Once
	cachedLay  Layout
)

func DefaultLayout() Layout {
	layoutOnce.Do(func() {
		_ = json.Unmarshal(embeddedLayoutJSON, &cachedLay)
		sum := sha256.Sum256(embeddedLayoutJSON)
		cachedLay.Digest = hex.EncodeToString(sum[:8])
	})
	return cachedLay
}
