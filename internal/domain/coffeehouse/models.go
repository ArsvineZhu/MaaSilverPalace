package coffeehouse

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type Mode string

const (
	ModeDaily    Mode = "daily"
	ModePeak     Mode = "peak"
	ModeFastFarm Mode = "fast_farm"
)

type State string

const (
	StateUnknown            State = "unknown"
	StateLobbyDaily         State = "lobby_daily"
	StateLobbyPeak          State = "lobby_peak"
	StateRulesModal         State = "rules_modal"
	StateMatchStepBeans     State = "match_step_beans"
	StateMatchStepMix       State = "match_step_mix"
	StateMatchQTEHeat       State = "match_qte_heat"
	StateMatchQTEFoam       State = "match_qte_foam"
	StateMatchPaused        State = "match_paused"
	StateMatchEndConfirm    State = "match_end_confirm"
	StateRatingSummary      State = "rating_summary"
	StateSettlementReward   State = "settlement_reward"
	StateSettlementReceived State = "settlement_received"
	StateSettlementFailed   State = "settlement_failed"
	StateRefillGuard        State = "refill_guard"
)

type DecisionKind string

const (
	DecisionWait       DecisionKind = "wait"
	DecisionClickTile  DecisionKind = "click_tile"
	DecisionServeNext  DecisionKind = "serve_next"
	DecisionResetOrder DecisionKind = "reset_order"
)

type TileDecision struct {
	Kind      DecisionKind   `json:"kind"`
	TileIndex int            `json:"tile_index"`
	ClickXY   contract.Point `json:"click_xy"`
	Score     float64        `json:"score"`
}

type CachedTileTemplate struct {
	Index    int
	Center   contract.Point
	RGB      []float32
	Valid    bool
	HSV      []float64
	MeanSat  float64
	IsLocked bool
}

type OrderContext struct {
	BeanSlot       int
	CupSlot        int
	SkipSlots      []int
	Step1Templates []CachedTileTemplate
}

type TileAnalysisResult struct {
	Tiles          []TileObservation
	OccupiedMask   []bool
	OccupiedCount  int
	CupSlot        int
	Step1Templates []CachedTileTemplate
}

type SessionParams struct {
	Mode                  Mode   `json:"mode"`
	StageIndex            int    `json:"stage_index"`
	AutoMaxStage          bool   `json:"auto_max_stage"`
	Runs                  int    `json:"runs"`
	FastQuitCups          int    `json:"fast_quit_cups"`
	ClaimRewards          bool   `json:"claim_rewards"`
	FreeTimeRefill        string `json:"free_time_refill"`
	AllowExtraIngredients bool   `json:"allow_extra_ingredients"`
	DryRun                bool   `json:"dry_run"`
}

func DefaultSessionParams() SessionParams {
	return SessionParams{
		Mode:                  ModeDaily,
		StageIndex:            0,
		Runs:                  1,
		FastQuitCups:          1,
		ClaimRewards:          true,
		FreeTimeRefill:        "none",
		AllowExtraIngredients: true,
	}
}

type UILayout struct {
	Lobby struct {
		StageCount             int               `json:"stage_count"`
		StageCardX             float64           `json:"stage_card_x"`
		StageCardY0            float64           `json:"stage_card_y0"`
		StageCardDY            float64           `json:"stage_card_dy"`
		UnlockedXSlice         [2]int            `json:"unlocked_x_slice"`
		UnlockedYOffsets       [2]int            `json:"unlocked_y_offsets"`
		UnlockedMeanMin        float64           `json:"unlocked_mean_min"`
		SelectedBorderXSlice   [2]int            `json:"selected_border_x_slice"`
		SelectedBorderYHalf    int               `json:"selected_border_y_half"`
		SelectedBorderGreenMin int               `json:"selected_border_green_min"`
		TabDailyROI            [4]int            `json:"tab_daily_roi"`
		TabPeakROI             [4]int            `json:"tab_peak_roi"`
		FreeTimeROI            [4]int            `json:"free_time_roi"`
		DailyCostPillROI       [4]int            `json:"daily_cost_pill_roi"`
		PeakCostPillROI        [4]int            `json:"peak_cost_pill_roi"`
		Points                 map[string][2]int `json:"points"`
	} `json:"lobby"`
	Match struct {
		OrderStripROI       [4]int  `json:"order_strip_roi"`
		OrderSlotCount      int     `json:"order_slot_count"`
		OrderSlotStrideX    float64 `json:"order_slot_stride_x"`
		OrderSlotHSVBoxXYWH [4]int  `json:"order_slot_hsv_box_xywh"`
		TemplateResizeWH    [2]int  `json:"template_resize_wh"`
		TemplateTrimPx      int     `json:"template_trim_px"`
		SelfTemplateScale   float64 `json:"self_template_scale"`
		StepDetector        struct {
			Row0LabelROI     [4]int  `json:"row0_label_roi"`
			Row0MeanMin      float64 `json:"row0_mean_min"`
			Row2LabelROI     [4]int  `json:"row2_label_roi"`
			Row2MixMeanMin   float64 `json:"row2_mix_mean_min"`
			PanelDarkROI     [4]int  `json:"panel_dark_roi"`
			PanelDarkMeanMax float64 `json:"panel_dark_mean_max"`
		} `json:"step_detector"`
		SettlementDetector struct {
			GoldClaimROI [4]int  `json:"gold_claim_roi"`
			GoldRMin     float64 `json:"gold_r_min"`
			GoldGMin     float64 `json:"gold_g_min"`
			GoldBMin     float64 `json:"gold_b_min"`
			SkipBtnROI   [4]int  `json:"skip_btn_roi"`
			SkipMeanMax  float64 `json:"skip_mean_max"`
		} `json:"settlement_detector"`
		TileGrid struct {
			OriginXY       [2]float64 `json:"origin_xy"`
			StepXY         [2]float64 `json:"step_xy"`
			Cols           int        `json:"cols"`
			HalfSizeXY     [2]int     `json:"half_size_xy"`
			StepTileCounts struct {
				Beans int `json:"beans"`
				Mix   int `json:"mix"`
			} `json:"step_tile_counts"`
			BeansPrimaryCount int `json:"beans_primary_count"`
		} `json:"tile_grid"`
		SelectedBadge struct {
			OffsetXY  [2]int `json:"offset_xy"`
			HalfSize  int    `json:"half_size"`
			GreenMin  int    `json:"green_min"`
			MinPixels int    `json:"min_pixels"`
		} `json:"selected_badge"`
		Thresholds struct {
			BeansPrimary         float64 `json:"beans_primary"`
			BeansSecondary       float64 `json:"beans_secondary"`
			MixItem              float64 `json:"mix_item"`
			HSVMatch             float64 `json:"hsv_match"`
			HSVMinSaturationMean float64 `json:"hsv_min_saturation_mean"`
		} `json:"thresholds"`
		NextButton struct {
			ClickXY           [2]int `json:"click_xy"`
			ActiveROI         [4]int `json:"active_roi"`
			ActiveGreenMaxMin int    `json:"active_green_max_min"`
		} `json:"next_button"`
		Buttons map[string]any `json:"buttons"`
		Guards  struct {
			SettlementCostRedROI [4]int `json:"settlement_cost_red_roi"`
			RedChannelMin        int    `json:"red_channel_min"`
			GreenChannelMax      int    `json:"green_channel_max"`
			RedMinPixels         int    `json:"red_min_pixels"`
		} `json:"guards"`
		QTE struct {
			Heat struct {
				MarkSearchROI   [4]int  `json:"mark_search_roi"`
				MarkGoalYOffset int     `json:"mark_goal_y_offset"`
				BarXSlice       [2]int  `json:"bar_x_slice"`
				ReleaseYOffsets []int   `json:"release_y_offsets"`
				ReleaseRedMin   int     `json:"release_red_min"`
				ReleaseRatioMin float64 `json:"release_ratio_min"`
				HoldTimeoutS    float64 `json:"hold_timeout_s"`
				KeyVK           int     `json:"key_vk"`
			} `json:"heat"`
			Foam struct {
				BarROI             [4]int  `json:"bar_roi"`
				GoldRMin           int     `json:"gold_r_min"`
				GoldGMin           int     `json:"gold_g_min"`
				GoldBMax           int     `json:"gold_b_max"`
				GoldBandMinPx      int     `json:"gold_band_min_px"`
				GoldBandMaxPx      int     `json:"gold_band_max_px"`
				ArrowSearchROI     [4]int  `json:"arrow_search_roi"`
				SpeedClipPx        float64 `json:"speed_clip_px"`
				LeadFactor         float64 `json:"lead_factor"`
				TriggerTolerancePx float64 `json:"trigger_tolerance_px"`
				KeyVK              int     `json:"key_vk"`
			} `json:"foam"`
		} `json:"qte"`
	} `json:"match"`
}

func LoadLayout(dataDir string) (UILayout, error) {
	p := filepath.Join(dataDir, "coffeehouse", "ui_layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return UILayout{}, contract.WrapFault(contract.ErrResourceInvalid, "read coffeehouse ui_layout.json", err)
	}
	var lay UILayout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return UILayout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse coffeehouse ui_layout.json", err)
	}
	return lay, nil
}
