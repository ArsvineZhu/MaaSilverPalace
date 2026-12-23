package gifting

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type DislikedBadgeSpec struct {
	RMin      int `json:"r_min"`
	GMax      int `json:"g_max"`
	BMax      int `json:"b_max"`
	MinPixels int `json:"min_pixels"`
}

type TimingsMs struct {
	SplashWait     int `json:"splash_wait"`
	TeleportLoad   int `json:"teleport_load"`
	ClickSettle    int `json:"click_settle"`
	WheelSettle    int `json:"wheel_settle"`
	GiftSendSettle int `json:"gift_send_settle"`
	Poll           int `json:"poll"`
}

type Layout struct {
	SchemaVersion    int                 `json:"schema_version"`
	ROIs             map[string][4]int   `json:"rois"`
	ClickPoints      map[string][2]int   `json:"click_points"`
	CharacterSlots   [][2]int            `json:"character_slots"`
	GiftSlots        [][2]int            `json:"gift_slots"`
	CardSampleHalfPx int                 `json:"card_sample_half_px"`
	DislikedBadge    DislikedBadgeSpec   `json:"disliked_badge"`
	EmptySlotLumaMax float64             `json:"empty_slot_luma_max"`
	WheelDownDelta   int                 `json:"wheel_down_delta"`
	MaxSteps         int                 `json:"max_steps"`
	IdleSwitchPolls  int                 `json:"idle_switch_polls"`
	TimingsMs        TimingsMs           `json:"timings_ms"`
	OCRKeywords      map[string][]string `json:"ocr_keywords"`
}

type RunParams struct {
	Count  int    `json:"count"`
	Tier   string `json:"tier"`   // "common_only" | "liked_any"
	Target string `json:"target"` // "auto" | "slot_1".."slot_4"
	DryRun bool   `json:"dry_run"`
}

type RunResult struct {
	Succeeded  bool   `json:"succeeded"`
	GiftsSent  int    `json:"gifts_sent"`
	SkippedBad int    `json:"skipped_disliked"`
	StopReason string `json:"stop_reason,omitempty"`
}

func DefaultParams() RunParams {
	return RunParams{
		Count:  1,
		Tier:   "common_only",
		Target: "auto",
		DryRun: false,
	}
}

func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "gifting", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "read gifting layout.json", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "parse gifting layout.json", err)
	}
	if len(lay.GiftSlots) == 0 {
		return Layout{}, contract.NewFault(contract.ErrResourceInvalid, "gifting layout missing gift_slots")
	}
	return lay, nil
}
