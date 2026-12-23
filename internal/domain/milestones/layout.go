package milestones

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type TimingsMs struct {
	ClickSettle   int `json:"click_settle"`
	SwitchSettle  int `json:"switch_settle"`
	OverlaySettle int `json:"overlay_settle"`
}

type Layout struct {
	SchemaVersion          int                 `json:"schema_version"`
	ROIs                   map[string][4]int   `json:"rois"`
	ExplorationBoxes       [][2]int            `json:"exploration_boxes"`
	BoxGlowHalfPx          int                 `json:"box_glow_half_px"`
	BoxGlowMeanVMin        float64             `json:"box_glow_mean_v_min"`
	MaxDistricts           int                 `json:"max_districts"`
	AchievementPillarCount int                 `json:"achievement_pillar_count"`
	MaxClaimsPerPage       int                 `json:"max_claims_per_page"`
	ClickPoints            map[string][2]int   `json:"click_points"`
	TimingsMs              TimingsMs           `json:"timings_ms"`
	OCRKeywords            map[string][]string `json:"ocr_keywords"`
}

type RunParams struct {
	Exploration  bool `json:"exploration"`
	StagePlan    bool `json:"stage_plan"`
	Achievements bool `json:"achievements"`
	DryRun       bool `json:"dry_run"`
}

type RunResult struct {
	Succeeded           bool   `json:"succeeded"`
	ExplorationClaimed  int    `json:"exploration_claimed"`
	StagePlanClaimed    int    `json:"stage_plan_claimed"`
	AchievementsClaimed int    `json:"achievements_claimed"`
	StopReason          string `json:"stop_reason,omitempty"`
}

func DefaultParams() RunParams {
	return RunParams{
		Exploration:  true,
		StagePlan:    true,
		Achievements: true,
		DryRun:       false,
	}
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "milestones", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read milestones layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse milestones layout.json", err)
	}
	if len(lay.ExplorationBoxes) == 0 {
		return Layout{}, contract.NewFault(contract.ErrResourceInvalid, "milestones layout missing exploration_boxes")
	}
	return lay, nil
}
