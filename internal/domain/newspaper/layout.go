package newspaper

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type TimingsMs struct {
	DragDuration  int `json:"drag_duration"`
	DragSettle    int `json:"drag_settle"`
	PublishSettle int `json:"publish_settle"`
	CloseSettle   int `json:"close_settle"`
	OverlaySettle int `json:"overlay_settle"`
	StepPoll      int `json:"step_poll"`
}

type Layout struct {
	SchemaVersion  int                 `json:"schema_version"`
	ROIs           map[string][4]int   `json:"rois"`
	DropSlots      [][2]int            `json:"drop_slots"`
	CandidateCards [][2]int            `json:"candidate_cards"`
	ClickPoints    map[string][2]int   `json:"click_points"`
	TimingsMs      TimingsMs           `json:"timings_ms"`
	MaxSlotRetries int                 `json:"max_slot_retries"`
	OCRKeywords    map[string][]string `json:"ocr_keywords"`
}

type RunParams struct {
	Strategy string `json:"strategy"` // "auto_synergy" | "quick_fill"
	DryRun   bool   `json:"dry_run"`
}

type RunResult struct {
	Succeeded   bool   `json:"succeeded"`
	Published   bool   `json:"published"`
	SlotsFilled int    `json:"slots_filled"`
	StopReason  string `json:"stop_reason,omitempty"`
}

func DefaultParams() RunParams {
	return RunParams{
		Strategy: "auto_synergy",
		DryRun:   false,
	}
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "newspaper", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read newspaper layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse newspaper layout.json", err)
	}
	if len(lay.DropSlots) == 0 || len(lay.CandidateCards) == 0 {
		return Layout{}, contract.NewFault(contract.ErrResourceInvalid, "newspaper layout missing drop_slots or candidate_cards")
	}
	return lay, nil
}
