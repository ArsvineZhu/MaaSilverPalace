package scarletgambit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type HandTypeSpec struct {
	ID                 HandTypeID        `json:"id"`
	Names              map[string]string `json:"names"`
	Aliases            []string          `json:"aliases"`
	StrengthRank       int               `json:"strength_rank"`
	BaseChips          float64           `json:"base_chips"`
	BaseIntegrity      float64           `json:"base_integrity"`
	ChipsPerLevel      float64           `json:"chips_per_level"`
	IntegrityPerLevel  float64           `json:"integrity_per_level"`
	DrinkID            string            `json:"drink_id"`
	ShopDrinkBasePower float64           `json:"shop_drink_base_power"`
}

type CharacterSpec struct {
	ID                       string            `json:"id"`
	DeckNumber               int               `json:"deck_number"`
	Names                    map[string]string `json:"names"`
	Descriptions             map[string]string `json:"descriptions"`
	Aliases                  []string          `json:"aliases"`
	StartingInsiderInfoBonus int               `json:"starting_insider_info_bonus"`
	StartingPlaysDelta       int               `json:"starting_plays_delta"`
	StartingDiscardsDelta    int               `json:"starting_discards_delta"`
	StartingHandSizeDelta    int               `json:"starting_hand_size_delta"`
	MaxInformantsDelta       int               `json:"max_informants_delta"`
	MaxWaxSealsDelta         int               `json:"max_wax_seals_delta"`
	StartingInformantIDs     []string          `json:"starting_informant_ids"`
	StartingWaxSealIDs       []string          `json:"starting_wax_seal_ids"`
}

type DrinkSpec struct {
	ID             string            `json:"id"`
	Names          map[string]string `json:"names"`
	Aliases        []string          `json:"aliases"`
	TargetHandType HandTypeID        `json:"target_hand_type"`
	ChipsDelta     float64           `json:"chips_delta"`
	IntegrityDelta float64           `json:"integrity_delta"`
	BaseCost       int               `json:"base_cost"`
	ShopBasePower  float64           `json:"shop_base_power"`
}

type WaxSealSpec struct {
	ID              string            `json:"id"`
	Names           map[string]string `json:"names"`
	Aliases         []string          `json:"aliases"`
	BaseCost        int               `json:"base_cost"`
	EffectKind      string            `json:"effect_kind"`
	TargetCardsMin  int               `json:"target_cards_min"`
	TargetCardsMax  int               `json:"target_cards_max"`
	AppliesInsignia string            `json:"applies_insignia"`
	AppliesEdition  EditionID         `json:"applies_edition"`
	TargetSuit      Suit              `json:"target_suit"`
	InsiderInfoGain int               `json:"insider_info_gain"`
	ShopBasePower   float64           `json:"shop_base_power"`
	SynergyTags     []string          `json:"synergy_tags"`
}

type DifficultySpec struct {
	ID               string   `json:"id"`
	Level            int      `json:"level"`
	Roman            string   `json:"roman"`
	RegularRounds    int      `json:"regular_rounds"`
	HasScarletFinale bool     `json:"has_scarlet_finale"`
	ChamberEffectIDs []string `json:"chamber_effect_ids"`
}

type InsigniaSpec struct {
	ID           string            `json:"id"`
	Names        map[string]string `json:"names"`
	Aliases      []string          `json:"aliases"`
	Trigger      string            `json:"trigger"`
	Chips        float64           `json:"chips"`
	Integrity    float64           `json:"integrity"`
	XIntegrity   float64           `json:"x_integrity"`
	AlwaysScores bool              `json:"always_scores"`
	WildSuit     bool              `json:"wild_suit"`
	NoRankNoSuit bool              `json:"no_rank_no_suit"`
}

type ChamberEffectSpec struct {
	ID                    string            `json:"id"`
	Names                 map[string]string `json:"names"`
	VictoryRewardDelta    int               `json:"victory_reward_delta"`
	TargetScoreMultiplier float64           `json:"target_score_multiplier"`
	PlaysDelta            int               `json:"plays_delta"`
	DiscardsDelta         int               `json:"discards_delta"`
	HandSizeDelta         int               `json:"hand_size_delta"`
	RerollCostDelta       int               `json:"reroll_cost_delta"`
	InterestCapDelta      int               `json:"interest_cap_delta"`
}

type HandConditionSpec struct {
	Mode      string       `json:"mode"`
	HandTypes []HandTypeID `json:"hand_types"`
}

type ScalingSpec struct {
	Stat    string  `json:"stat"`
	Delta   float64 `json:"delta"`
	Initial float64 `json:"initial"`
	Scope   string  `json:"scope"`
	ResetOn string  `json:"reset_on"`
}

type InformantEffectSpec struct {
	Trigger          string             `json:"trigger"`
	HandCondition    *HandConditionSpec `json:"hand_condition,omitempty"`
	SuitFilter       []Suit             `json:"suit_filter,omitempty"`
	RankFilter       []string           `json:"rank_filter,omitempty"`
	InsigniaFilter   []string           `json:"insignia_filter,omitempty"`
	EditionFilter    []EditionID        `json:"edition_filter,omitempty"`
	MinDistinctRanks int                `json:"min_distinct_ranks,omitempty"`
	MinPlayedCards   int                `json:"min_played_cards,omitempty"`
	MaxPlayedCards   int                `json:"max_played_cards,omitempty"`
	MinScoringCards  int                `json:"min_scoring_cards,omitempty"`
	MaxScoringCards  int                `json:"max_scoring_cards,omitempty"`
	Probability      float64            `json:"probability,omitempty"`
	Chips            float64            `json:"chips,omitempty"`
	Integrity        float64            `json:"integrity,omitempty"`
	XIntegrity       float64            `json:"x_integrity,omitempty"`
	InsiderInfo      float64            `json:"insider_info,omitempty"`
	Scaling          *ScalingSpec       `json:"scaling,omitempty"`
	MaxHandSizeDelta int                `json:"max_hand_size_delta,omitempty"`
	ExtraDiscards    int                `json:"extra_discards,omitempty"`
	ExtraPlays       int                `json:"extra_plays,omitempty"`
	Retriggers       int                `json:"retriggers,omitempty"`
}

type InformantSpec struct {
	ID            string                `json:"id"`
	Names         map[string]string     `json:"names"`
	Descriptions  map[string]string     `json:"descriptions"`
	Aliases       []string              `json:"aliases"`
	Rarity        string                `json:"rarity"`
	BaseCost      *int                  `json:"base_cost"`
	ShopBasePower float64               `json:"shop_base_power"`
	Tags          []string              `json:"tags"`
	Effects       []InformantEffectSpec `json:"effects"`
}

type ShopSlotLayout struct {
	SlotIndex     int    `json:"slot_index"`
	DefaultKind   string `json:"default_kind"`
	FullBox       [4]int `json:"full_box"`
	TextROI       [4]int `json:"text_roi"`
	PriceROI      [4]int `json:"price_roi"`
	PurchasePoint [2]int `json:"purchase_point"`
}

type OCRAnchorRule struct {
	ROIRef    string   `json:"roi_ref"`
	Keywords  []string `json:"keywords"`
	MatchMode string   `json:"match_mode"`
	MinScore  float64  `json:"min_score"`
}

type HandGeometrySpec struct {
	UnselectedCardW   float64             `json:"unselected_card_w"`
	UnselectedCardH   int                 `json:"unselected_card_h"`
	UnselectedCardY1  int                 `json:"unselected_card_y1"`
	SelectedCardW     float64             `json:"selected_card_w"`
	SelectedCardH     int                 `json:"selected_card_h"`
	SelectedCardY1    int                 `json:"selected_card_y1"`
	HandCenterX       float64             `json:"hand_center_x"`
	ClickY            int                 `json:"click_y"`
	MaxHandCards      int                 `json:"max_hand_cards"`
	ScanBandROI       [4]int              `json:"scan_band_roi"`
	LiftYRange        [2]int              `json:"lift_y_range"`
	WhiteRGBThreshold int                 `json:"white_rgb_threshold"`
	RankCropROI       [4]int              `json:"rank_crop_roi"`
	MiniSuitROI       [4]int              `json:"mini_suit_roi"`
	CenterSuitROI     [4]int              `json:"center_suit_roi"`
	SuitRGBPrototypes map[Suit][3]float64 `json:"suit_rgb_prototypes"`
}

type LocaleOCRAnchors struct {
	States   map[string][]OCRAnchorRule `json:"states"`
	Keywords map[string][]string        `json:"keywords"`
	Patterns map[string]string          `json:"patterns"`
}

type UILayout struct {
	Buttons        map[string][2]int `json:"buttons"`
	ROIs           map[string][4]int `json:"rois"`
	HandGeometry   HandGeometrySpec  `json:"hand_geometry"`
	ShopSlots      []ShopSlotLayout  `json:"shop_slots"`
	InformantSlots struct {
		Board [][2]int `json:"board"`
		Shop  [][2]int `json:"shop"`
	} `json:"informant_slots"`
	WaxSealSlots struct {
		Board     [][2]int `json:"board"`
		PopupSell [2]int   `json:"popup_sell"`
		PopupUse  [2]int   `json:"popup_use"`
	} `json:"wax_seal_slots"`
	DifficultyButtons struct {
		BaseX          int      `json:"base_x"`
		BaseY          int      `json:"base_y"`
		StrideY        int      `json:"stride_y"`
		Count          int      `json:"count"`
		ExplicitPoints [][2]int `json:"explicit_points"`
	} `json:"difficulty_buttons"`
	OCRAnchors map[string]LocaleOCRAnchors `json:"ocr_anchors"`
}

type Catalog struct {
	HandTypes       map[HandTypeID]HandTypeSpec
	Characters      map[string]CharacterSpec
	Drinks          map[string]DrinkSpec
	WaxSeals        map[string]WaxSealSpec
	Insignias       map[string]InsigniaSpec
	ChamberEffects  map[string]ChamberEffectSpec
	Difficulties    map[int]DifficultySpec
	Informants      map[string]InformantSpec
	NameToInformant map[string]string
	NameToDrink     map[string]string
	NameToWaxSeal   map[string]string
	UI              UILayout
}

var (
	catalogCacheMu sync.RWMutex
	catalogCache   = map[string]*Catalog{}
)

func LoadCatalog(dataDir string) (*Catalog, error) {
	cleanDir := filepath.Clean(dataDir)
	catalogCacheMu.RLock()
	if cached, ok := catalogCache[cleanDir]; ok {
		catalogCacheMu.RUnlock()
		return cached, nil
	}
	catalogCacheMu.RUnlock()

	base := filepath.Join(cleanDir, "scarlet_gambit")
	cat := &Catalog{
		HandTypes:       map[HandTypeID]HandTypeSpec{},
		Characters:      map[string]CharacterSpec{},
		Drinks:          map[string]DrinkSpec{},
		WaxSeals:        map[string]WaxSealSpec{},
		Insignias:       map[string]InsigniaSpec{},
		ChamberEffects:  map[string]ChamberEffectSpec{},
		Difficulties:    map[int]DifficultySpec{},
		Informants:      map[string]InformantSpec{},
		NameToInformant: map[string]string{},
		NameToDrink:     map[string]string{},
		NameToWaxSeal:   map[string]string{},
	}

	var htDoc struct {
		HandTypes []HandTypeSpec `json:"hand_types"`
	}
	if err := readJSON(filepath.Join(base, "hand_types.json"), &htDoc); err != nil {
		return nil, err
	}
	for _, h := range htDoc.HandTypes {
		cat.HandTypes[h.ID] = h
	}

	var chDoc struct {
		Characters []CharacterSpec `json:"characters"`
	}
	if err := readJSON(filepath.Join(base, "characters.json"), &chDoc); err != nil {
		return nil, err
	}
	for _, c := range chDoc.Characters {
		cat.Characters[c.ID] = c
	}

	var drDoc struct {
		Drinks []DrinkSpec `json:"drinks"`
	}
	if err := readJSON(filepath.Join(base, "drinks.json"), &drDoc); err != nil {
		return nil, err
	}
	for _, d := range drDoc.Drinks {
		cat.Drinks[d.ID] = d
		indexNames(cat.NameToDrink, d.ID, d.Names, d.Aliases)
	}

	var wsDoc struct {
		WaxSeals []WaxSealSpec `json:"wax_seals"`
	}
	if err := readJSON(filepath.Join(base, "wax_seals.json"), &wsDoc); err != nil {
		return nil, err
	}
	for _, w := range wsDoc.WaxSeals {
		cat.WaxSeals[w.ID] = w
		indexNames(cat.NameToWaxSeal, w.ID, w.Names, w.Aliases)
	}

	var inDoc struct {
		Insignias []InsigniaSpec `json:"insignias"`
	}
	if err := readJSON(filepath.Join(base, "insignias.json"), &inDoc); err != nil {
		return nil, err
	}
	for _, ins := range inDoc.Insignias {
		cat.Insignias[ins.ID] = ins
	}

	var ceDoc struct {
		ChamberEffects []ChamberEffectSpec `json:"chamber_effects"`
		Difficulties   []DifficultySpec    `json:"difficulties"`
	}
	if err := readJSON(filepath.Join(base, "chamber_effects.json"), &ceDoc); err != nil {
		return nil, err
	}
	for _, ce := range ceDoc.ChamberEffects {
		cat.ChamberEffects[ce.ID] = ce
	}
	for _, diff := range ceDoc.Difficulties {
		cat.Difficulties[diff.Level] = diff
	}

	shards, err := filepath.Glob(filepath.Join(base, "informants", "tier_*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(shards)
	for _, sh := range shards {
		var infDoc struct {
			Informants []InformantSpec `json:"informants"`
		}
		if err := readJSON(sh, &infDoc); err != nil {
			return nil, err
		}
		for _, inf := range infDoc.Informants {
			cat.Informants[inf.ID] = inf
			indexNames(cat.NameToInformant, inf.ID, inf.Names, inf.Aliases)
		}
	}

	if err := readJSON(filepath.Join(base, "ui_layout", "geometry_and_slots.json"), &cat.UI); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(base, "ui_layout", "ocr_anchors.json"), &cat.UI); err != nil {
		return nil, err
	}
	catalogCacheMu.Lock()
	catalogCache[cleanDir] = cat
	catalogCacheMu.Unlock()
	return cat, nil
}

func indexNames(dst map[string]string, id string, names map[string]string, aliases []string) {
	dst[vision.NormalizeText(id)] = id
	for _, v := range names {
		if n := vision.NormalizeText(v); n != "" {
			dst[n] = id
		}
	}
	for _, al := range aliases {
		if n := vision.NormalizeText(al); n != "" {
			dst[n] = id
		}
	}
}

// ResolveLobbyCharacter identifies a deck from its title or distinctive lines of its
// localized trait description. OCR can omit the stylized title and split or reorder
// the trait text, so compare individual lines against the catalog descriptions.
// Prefer the unique best-supported description; shared fragments alone are ambiguous.
func (cat *Catalog) ResolveLobbyCharacter(lines []vision.OCRLine) string {
	var names []string
	bestTrait, bestScore := "", 0
	for id, spec := range cat.Characters {
		terms := slices.Clone(spec.Aliases)
		for _, name := range spec.Names {
			terms = append(terms, name)
		}
		nameHit, score := false, 0
		for _, line := range lines {
			if _, hit := vision.ContainsAnyNormalized(line.Text, terms); hit {
				nameHit = true
			}
			text := vision.NormalizeText(line.Text)
			// Short fragments (such as numbers or common opening phrases) cannot identify a deck.
			length := utf8.RuneCountInString(text)
			if length < 8 {
				continue
			}
			for _, desc := range spec.Descriptions {
				if normalized := vision.NormalizeText(desc); normalized != "" && strings.Contains(normalized, text) {
					score += length
					break
				}
			}
		}
		if nameHit {
			names = append(names, id)
		}
		if score > bestScore {
			bestTrait, bestScore = id, score
		} else if score == bestScore && score != 0 {
			bestTrait = ""
		}
	}
	if bestTrait != "" {
		return bestTrait
	}
	if len(names) == 1 {
		return names[0]
	}
	return ""
}

func readJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return contract.WrapFault(contract.ErrResourceInvalid, fmt.Sprintf("read %s", path), err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return contract.WrapFault(contract.ErrResourceInvalid, fmt.Sprintf("parse %s", path), err)
	}
	return nil
}
