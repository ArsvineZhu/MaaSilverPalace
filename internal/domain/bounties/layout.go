package bounties

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

const clueEyeTemplateRel = "bounties/clue_eye_marker.png"

// IsSmallOnlyScope 判断悬赏策略是否配置为仅清小悬赏节点（不点中央大悬赏首领）。
func IsSmallOnlyScope(p RunParams) bool {
	return strings.EqualFold(strings.TrimSpace(p.Scope), "small_only")
}

// Layout 定义悬赏缉录域所需 ROI、标点模板与 OCR 关键词配置（对应 data/bounties/layout.json）。
type Layout struct {
	MarkerTemplate   string              `json:"marker_template"`
	ROIs             map[string][4]int   `json:"rois"`
	ClickPoints      map[string][2]int   `json:"click_points"`
	SubNodePositions [][2]int            `json:"sub_node_positions"`
	OCRKeywords      map[string][]string `json:"ocr_keywords"`
}

// LoadLayout 从数据目录加载悬赏缉录布局配置。
func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "bounties", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "读取 bounties/layout.json 失败", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "解析 bounties/layout.json 失败", err)
	}
	return lay, nil
}

// RunParams 定义悬赏原子动作的可配置参数（由 Pipeline attach 传入）。
type RunParams struct {
	Scope                 string  `json:"scope"` // "all" | "small_only"
	MaxBounties           int     `json:"max_bounties"`
	MaxSmall              int     `json:"max_small"`
	MainDPSSlot           int     `json:"main_dps_slot"`
	UseSettingsGuard      bool    `json:"use_settings_guard"`
	RestoreSettingsOnExit bool    `json:"restore_settings_on_exit"`
	CombatTimeoutS        float64 `json:"combat_timeout_s"`
	SessionTimeoutS       float64 `json:"session_timeout_s"`
	AttackHoldMs          int     `json:"attack_hold_ms"`
	DryRun                bool    `json:"dry_run"`
}

// DefaultParams 返回悬赏原子动作的默认安全参数。
func DefaultParams() RunParams {
	return RunParams{
		Scope:                 "all",
		MaxBounties:           3,
		MaxSmall:              5,
		MainDPSSlot:           1,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		CombatTimeoutS:        120.0,
		SessionTimeoutS:       480.0,
		AttackHoldMs:          70,
	}
}

// FindClueReticle 通过归一化互相关模板匹配定位线索观察准星，并屏蔽右上角 HUD 与右下控制区。
func FindClueReticle(img *image.RGBA, tpl *vision.GrayTemplate) (contract.Point, float64, bool) {
	if img == nil || tpl == nil || !tpl.Valid {
		return contract.Point{}, 0, false
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	hudMaskX := int(float64(w) * 0.73)
	hudMaskH := int(float64(h) * 0.39)
	ctrlMaskX := int(float64(w) * 0.84)
	ctrlMaskY := int(float64(h) * 0.87)
	excludes := []contract.Rect{
		{X: hudMaskX, Y: 0, W: w - hudMaskX, H: hudMaskH},
		{X: ctrlMaskX, Y: ctrlMaskY, W: w - ctrlMaskX, H: h - ctrlMaskY},
	}
	res := vision.MatchTemplateNCC(img, contract.Rect{X: 0, Y: 0, W: w, H: h}, tpl, 0.58, excludes, 2)
	return res.Center, res.Score, res.Hit
}
