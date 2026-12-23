package tradeport

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type WhitelistCategory struct {
	Tab      string   `json:"tab"`
	Keywords []string `json:"keywords"`
}

type TimingsMs struct {
	TabSettle     int `json:"tab_settle"`
	ModalSettle   int `json:"modal_settle"`
	BuySettle     int `json:"buy_settle"`
	OverlaySettle int `json:"overlay_settle"`
}

type Layout struct {
	SchemaVersion           int                          `json:"schema_version"`
	ROIs                    map[string][4]int            `json:"rois"`
	Tabs                    map[string][2]int            `json:"tabs"`
	GridColsX               []int                        `json:"grid_cols_x"`
	GridRowsY               []int                        `json:"grid_rows_y"`
	CardHalfWH              [2]int                       `json:"card_half_wh"`
	CardClickDY             int                          `json:"card_click_dy"`
	ClickPoints             map[string][2]int            `json:"click_points"`
	WhitelistCategories     map[string]WhitelistCategory `json:"whitelist_categories"`
	DefaultMinSilverReserve int                          `json:"default_min_silver_reserve"`
	MaxBuysPerRun           int                          `json:"max_buys_per_run"`
	TimingsMs               TimingsMs                    `json:"timings_ms"`
	OCRKeywords             map[string][]string          `json:"ocr_keywords"`
}

type RunParams struct {
	Items            []string `json:"items"`
	MinSilverReserve int      `json:"min_silver_reserve"`
	DryRun           bool     `json:"dry_run"`
}

type RunResult struct {
	Succeeded      bool   `json:"succeeded"`
	Purchased      int    `json:"purchased"`
	SilverSpent    int    `json:"silver_spent"`
	SkippedReserve int    `json:"skipped_reserve"`
	StopReason     string `json:"stop_reason,omitempty"`
}

func DefaultParams(lay Layout) RunParams {
	return RunParams{
		Items:            []string{"reactor_crystals", "keys"},
		MinSilverReserve: lay.DefaultMinSilverReserve,
		DryRun:           false,
	}
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "tradeport", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read tradeport layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse tradeport layout.json", err)
	}
	if len(lay.GridColsX) == 0 || len(lay.GridRowsY) == 0 {
		return Layout{}, contract.NewFault(contract.ErrResourceInvalid, "tradeport layout missing grid dimensions")
	}
	return lay, nil
}
