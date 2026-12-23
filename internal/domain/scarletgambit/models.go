package scarletgambit

import "github.com/ArsvineZhu/MaaSilverPalace/internal/contract"

type Suit string

const (
	SuitMoon      Suit = "moon"
	SuitRose      Suit = "rose"
	SuitSnowflake Suit = "snowflake"
	SuitFeather   Suit = "feather"
	SuitNone      Suit = "none"
)

var AllSuits = []Suit{SuitMoon, SuitRose, SuitSnowflake, SuitFeather}

type HandTypeID string

const (
	HandStraightFlush HandTypeID = "straight_flush"
	HandFourOfAKind   HandTypeID = "four_of_a_kind"
	HandFullHouse     HandTypeID = "full_house"
	HandFlush         HandTypeID = "flush"
	HandStraight      HandTypeID = "straight"
	HandThreeOfAKind  HandTypeID = "three_of_a_kind"
	HandTwoPair       HandTypeID = "two_pair"
	HandOnePair       HandTypeID = "one_pair"
	HandHighCard      HandTypeID = "high_card"
)

type EditionID string

const (
	EditionNone    EditionID = "none"
	EditionFear    EditionID = "fear"
	EditionCunning EditionID = "cunning"
	EditionDelight EditionID = "delight"
)

type GameState string

const (
	StateUnknown             GameState = "unknown"
	StateLobby               GameState = "lobby"
	StateRulesModal          GameState = "rules_modal"
	StateLevelSelect         GameState = "level_select"
	StateLoading             GameState = "loading"
	StateRoundStart          GameState = "round_start"
	StateMatchBoard          GameState = "match_board"
	StateHandTypesOverlay    GameState = "hand_types_overlay"
	StateDeckViewPopup       GameState = "deck_view_popup"
	StateWaxSealTarget       GameState = "wax_seal_target"
	StateRoundSuccess        GameState = "round_success"
	StateScarletFinalePrompt GameState = "scarlet_finale_prompt"
	StateTableServiceShop    GameState = "table_service_shop"
	StatePausedModal         GameState = "paused_modal"
	StateTutorialModal       GameState = "tutorial_modal"
	StateRefillModal         GameState = "refill_modal"
	StateVictorySummary      GameState = "victory_summary"
	StateRewardClaim         GameState = "reward_claim"
	StateDefeatSummary       GameState = "defeat_summary"
	StateDefeatActions       GameState = "defeat_actions"
)

type Card struct {
	Rank     int            `json:"rank"`
	Suit     Suit           `json:"suit"`
	Insignia string         `json:"insignia,omitempty"`
	Edition  EditionID      `json:"edition,omitempty"`
	Selected bool           `json:"selected,omitempty"`
	ClickXY  contract.Point `json:"click_xy,omitempty"`
}

type ActiveInformant struct {
	ID            string    `json:"id"`
	Edition       EditionID `json:"edition,omitempty"`
	Fated         bool      `json:"fated,omitempty"`
	PaidCost      int       `json:"paid_cost,omitempty"`
	AccChips      float64   `json:"acc_chips,omitempty"`
	AccIntegrity  float64   `json:"acc_integrity,omitempty"`
	AccXIntegrity float64   `json:"acc_x_integrity,omitempty"`
}

type RunContext struct {
	CharacterID     string             `json:"character_id"`
	RoundNum        int                `json:"round_num"`
	TotalRounds     int                `json:"total_rounds"`
	TargetScore     int                `json:"target_score"`
	CurrentScore    int                `json:"current_score"`
	PlaysLeft       int                `json:"plays_left"`
	DiscardsLeft    int                `json:"discards_left"`
	InsiderInfo     int                `json:"insider_info"`
	MaxInformants   int                `json:"max_informants,omitempty"`
	MaxPlays        int                `json:"max_plays,omitempty"`
	MaxDiscards     int                `json:"max_discards,omitempty"`
	BaseHandSize    int                `json:"base_hand_size,omitempty"`
	ObservedTargets map[int]int        `json:"observed_targets,omitempty"`
	HandLevels      map[HandTypeID]int `json:"hand_levels,omitempty"`
	HandPlayCounts  map[HandTypeID]int `json:"hand_play_counts,omitempty"`
	Informants      []ActiveInformant  `json:"informants,omitempty"`
	WaxSeals        []string           `json:"wax_seals,omitempty"`
	RemainingDeck   []Card             `json:"remaining_deck,omitempty"`
	DestroyedCards  int                `json:"destroyed_cards"`
	AddedCards      int                `json:"added_cards"`
	WaxSealsUsed    int                `json:"wax_seals_used"`
}

func (rc RunContext) RemainingNeeded() int {
	return max(rc.TargetScore-rc.CurrentScore, 0)
}

func (rc RunContext) HandLevel(ht HandTypeID) int {
	if rc.HandLevels == nil {
		return 1
	}
	if lv, ok := rc.HandLevels[ht]; ok && lv >= 1 {
		return lv
	}
	return 1
}

func (rc RunContext) HasInformant(id string) bool {
	for _, inf := range rc.Informants {
		if inf.ID == id {
			return true
		}
	}
	return false
}
