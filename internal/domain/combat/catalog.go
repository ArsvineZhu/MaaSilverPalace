package combat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type Catalog struct {
	UILayout   UILayoutSpec   `json:"ui_layout"`
	Categories []CategorySpec `json:"categories"`
	Stages     []StageSpec    `json:"stages"`
}

type UILayoutSpec struct {
	ROIs        map[string][4]int `json:"rois"`
	ClickPoints map[string][2]int `json:"click_points"`
	ArenaUI     struct {
		ROIs        map[string][4]int   `json:"rois"`
		ClickPoints map[string][2]int   `json:"click_points"`
		OCRKeywords map[string][]string `json:"ocr_keywords"`
	} `json:"arena_ui"`
}

type CategorySpec struct {
	ID                 string            `json:"id"`
	Names              map[string]string `json:"names"`
	Aliases            []string          `json:"aliases"`
	TabROI             [4]int            `json:"tab_roi"`
	TabClickXY         [2]int            `json:"tab_click_xy"`
	EntryRoute         string            `json:"entry_route"`
	DefaultStaminaCost int               `json:"default_stamina_cost"`
	WeeklyRewardLimit  *int              `json:"weekly_reward_limit"`
	ScrollRequired     bool              `json:"scroll_required"`
}

type StageSpec struct {
	ID                string            `json:"id"`
	CategoryID        string            `json:"category_id"`
	Names             map[string]string `json:"names"`
	Aliases           []string          `json:"aliases"`
	Patterns          []string          `json:"patterns"`
	StaminaCost       int               `json:"stamina_cost"`
	DropTags          []string          `json:"drop_tags"`
	EntryRoute        string            `json:"entry_route"`
	WeeklyRewardLimit *int              `json:"weekly_reward_limit"`
	CardROI           [4]int            `json:"card_roi"`
	GotoClickXY       [2]int            `json:"goto_click_xy"`
	ScrollSteps       int               `json:"scroll_steps"`
}

type stageShard struct {
	Stages []StageSpec `json:"stages"`
}

// LoadCatalog reassembles data/combat/meta_and_categories.json + data/combat/stages/*.json (24 stages).
func LoadCatalog(dataDir string) (*Catalog, error) {
	metaPath := filepath.Join(dataDir, "combat", "meta_and_categories.json")
	rawMeta, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "read combat meta_and_categories.json", err)
	}
	var cat Catalog
	if err := json.Unmarshal(rawMeta, &cat); err != nil {
		return nil, contract.WrapFault(contract.ErrResourceInvalid, "parse combat meta_and_categories.json", err)
	}
	shards, err := filepath.Glob(filepath.Join(dataDir, "combat", "stages", "*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(shards)
	for _, shPath := range shards {
		rawShard, rErr := os.ReadFile(shPath)
		if rErr != nil {
			return nil, rErr
		}
		var sh stageShard
		if err := json.Unmarshal(rawShard, &sh); err != nil {
			return nil, contract.WrapFault(contract.ErrResourceInvalid, fmt.Sprintf("parse %s", shPath), err)
		}
		cat.Stages = append(cat.Stages, sh.Stages...)
	}
	return &cat, nil
}

func (c *Catalog) FindCategory(idOrAlias string) (CategorySpec, bool) {
	q := strings.ToLower(strings.TrimSpace(idOrAlias))
	for _, cat := range c.Categories {
		if strings.ToLower(cat.ID) == q {
			return cat, true
		}
		for _, al := range cat.Aliases {
			if strings.ToLower(al) == q {
				return cat, true
			}
		}
	}
	return CategorySpec{}, false
}

func (c *Catalog) FindStage(categoryID, stageID string) (StageSpec, bool) {
	catQ := strings.ToLower(strings.TrimSpace(categoryID))
	q := strings.ToLower(strings.TrimSpace(stageID))
	if catQ == "build_target" || q == "build_target" {
		gotoXY := c.UILayout.ClickPoints["build_target_row1"]
		names := make(map[string]string)
		for loc, list := range platform.LocaleTermsMap("combat.build_target") {
			if len(list) > 0 {
				names[loc] = list[0]
			}
		}
		return StageSpec{
			ID:          "build_target_row1",
			CategoryID:  "build_target",
			Names:       names,
			StaminaCost: 0,
			EntryRoute:  "world_map_fast_travel",
			GotoClickXY: gotoXY,
		}, true
	}
	for _, st := range c.Stages {
		if (q == "" || q == "auto") && (catQ == "" || st.CategoryID == catQ) {
			return st, true
		}
		if strings.ToLower(st.ID) == q {
			return st, true
		}
		for _, al := range st.Aliases {
			if strings.ToLower(al) == q {
				return st, true
			}
		}
	}
	return StageSpec{}, false
}
