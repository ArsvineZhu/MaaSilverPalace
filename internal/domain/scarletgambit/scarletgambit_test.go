package scarletgambit

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func loadTestCatalog(t *testing.T) *Catalog {
	t.Helper()
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	cat, err := LoadCatalog(dataDir)
	if err != nil {
		t.Fatalf("LoadCatalog(%s) failed: %v", dataDir, err)
	}
	return cat
}

func TestCatalogShardsCompletenessAndStandardDecks(t *testing.T) {
	cat := loadTestCatalog(t)
	if len(cat.Informants) != 68 {
		t.Fatalf("expected 68 sharded informants, got %d", len(cat.Informants))
	}
	if len(cat.Characters) != 6 {
		t.Fatalf("expected 6 characters, got %d", len(cat.Characters))
	}
	if len(cat.HandTypes) != 9 {
		t.Fatalf("expected 9 poker hand types, got %d", len(cat.HandTypes))
	}
	deck := StandardDeck("01_detective")
	if len(deck) != 52 {
		t.Fatalf("StandardDeck(01_detective) len = %d, want 52", len(deck))
	}
}

func TestHandClassificationModifiersAndInsignias(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. Standard Full House.
	fhCards := []Card{
		{Rank: 14, Suit: SuitRose},
		{Rank: 14, Suit: SuitMoon},
		{Rank: 14, Suit: SuitFeather},
		{Rank: 11, Suit: SuitSnowflake},
		{Rank: 11, Suit: SuitRose},
	}
	gotFH := ClassifyHand(fhCards, cat, HandModifiers{})
	if gotFH.Primary != HandFullHouse || len(gotFH.ScoringIndices) != 5 {
		t.Fatalf("expected Full House with 5 scoring cards, got %+v", gotFH)
	}

	// 2. 4-card Flush & Straight modifier + SuitMerge (Rose == Feather, Moon == Snowflake).
	mergedFlush := []Card{
		{Rank: 10, Suit: SuitRose},
		{Rank: 11, Suit: SuitSnowflake},
		{Rank: 12, Suit: SuitRose},
		{Rank: 13, Suit: SuitSnowflake},
	}
	gotSF := ClassifyHand(mergedFlush, cat, HandModifiers{
		FourCardFlushStraight: true,
		SuitMerge:             true,
	})
	if gotSF.Primary != HandStraightFlush {
		t.Fatalf("expected 4-card SuitMerge StraightFlush, got %+v", gotSF)
	}
}

func TestFourStepScoringPipelineOrderAndTurnSearch(t *testing.T) {
	cat := loadTestCatalog(t)

	hand := []Card{
		{Rank: 14, Suit: SuitRose, Edition: EditionCunning},
		{Rank: 14, Suit: SuitMoon},
		{Rank: 13, Suit: SuitRose, Insignia: "lurk"}, // held-in-hand x1.5 integrity
		{Rank: 4, Suit: SuitSnowflake},
		{Rank: 2, Suit: SuitFeather},
	}
	rc := RunContext{
		CharacterID:  "01_detective",
		RoundNum:     2,
		TotalRounds:  8,
		TargetScore:  300,
		CurrentScore: 0,
		PlaysLeft:    3,
		DiscardsLeft: 2,
		InsiderInfo:  27,
		HandLevels:   map[HandTypeID]int{HandOnePair: 3},
		Informants: []ActiveInformant{
			{ID: "wax_seal_collector", AccXIntegrity: 1.5},
			{ID: "higher_education", AccChips: 20},
		},
		WaxSealsUsed: 5,
	}

	// Informant panel ordering must put additive (+Chips / +Int) before multiplicative (xInt).
	ordered := RecommendInformantOrder(rc.Informants, cat)
	if ordered[0].ID != "higher_education" || ordered[1].ID != "wax_seal_collector" {
		t.Fatalf("RecommendInformantOrder failed to place additive before xIntegrity: %+v", ordered)
	}
	rc.Informants = ordered

	sb := EvaluatePlay(hand, []int{0, 1}, rc, cat)
	if sb.HandType != HandOnePair || sb.TotalScore <= 100 {
		t.Fatalf("EvaluatePlay unexpected breakdown: %+v", sb)
	}

	turn := ChooseBestTurnAction(hand, rc, cat)
	if turn.Kind != ActionPlay || len(turn.Indices) == 0 || turn.Breakdown.TotalScore < sb.TotalScore {
		t.Fatalf("ChooseBestTurnAction failed to select winning play: %+v", turn)
	}
}

func TestShopPlannerInterestCapProtectionVsBentham(t *testing.T) {
	cat := loadTestCatalog(t)
	offers := []ShopOffer{
		{SlotIndex: 0, Kind: "drink", ItemID: "smokey_lager", Price: 6},
	}

	// Standard character at 26 InsiderInfo: buying a low-power 6g drink drops below 25g interest cap -> hold gold!
	holdRC := RunContext{
		CharacterID: "01_detective",
		RoundNum:    2,
		TotalRounds: 8,
		InsiderInfo: 26,
		Informants:  []ActiveInformant{{ID: "higher_education"}},
	}
	dHold := PlanShopStep(offers, 5, 0, holdRC, cat)
	if dHold.BuySlotIndex != -1 {
		t.Fatalf("expected standard character to protect 25g interest cap on marginal drink, got %+v", dHold)
	}

	// Bentham (no interest mechanic) on strong informant offer -> buys immediately!
	infOffers := []ShopOffer{
		{SlotIndex: 1, Kind: "informant", ItemID: "credibility_crown", Price: 6},
	}
	benthamRC := RunContext{
		CharacterID: "04_bentham",
		RoundNum:    2,
		TotalRounds: 8,
		InsiderInfo: 12,
	}
	dBuy := PlanShopStep(infOffers, 5, 0, benthamRC, cat)
	if dBuy.BuySlotIndex != 1 {
		t.Fatalf("expected Bentham to buy high-value informant at slot 1, got %+v", dBuy)
	}
}

func TestStateClassifierRequiresAllRulesAndPrioritizesLevelSelect(t *testing.T) {
	cat := loadTestCatalog(t)
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	// Level Select shares "红藤秘弈" in state_top_left with Lobby; AND-matching + priority must return level_select.
	ocrLevelSelect := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch {
		case roi.Y < 100 && roi.X < 100:
			return []vision.OCRLine{{Text: "红藤秘弈 关卡选择"}}, nil
		case roi.Y >= 600:
			return []vision.OCRLine{{Text: "开始竞秘"}}, nil
		default:
			return nil, nil
		}
	}
	engLS := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrLevelSelect)
	if got := ClassifyFrameState(engLS, frame, cat); got != StateLevelSelect {
		t.Fatalf("ClassifyFrameState(level_select) = %q, want %q", got, StateLevelSelect)
	}

	// Only top-left title without bottom-bar anchor must NOT match lobby (AND semantics across rules).
	ocrPartial := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.Y < 100 && roi.X < 100 {
			return []vision.OCRLine{{Text: "红藤秘弈"}}, nil
		}
		return nil, nil
	}
	engPartial := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrPartial)
	if got := ClassifyFrameState(engPartial, frame, cat); got == StateLobby {
		t.Fatalf("partial top-left match must NOT classify as lobby, got %q", got)
	}

	// Defeat actions requires match_mode="all" ("退出" AND "重新挑战").
	ocrOnlyExit := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch {
		case roi.Y >= 600:
			return []vision.OCRLine{{Text: "退出"}}, nil
		case roi.Y >= 240 && roi.Y < 300:
			return []vision.OCRLine{{Text: "获得道具"}}, nil
		default:
			return nil, nil
		}
	}
	engOnlyExit := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrOnlyExit)
	if got := ClassifyFrameState(engOnlyExit, frame, cat); got == StateDefeatActions {
		t.Fatalf("defeat_actions with only '退出' must NOT match match_mode=all")
	}

	ocrDefeatFull := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch {
		case roi.Y >= 600:
			return []vision.OCRLine{{Text: "退出 重新挑战"}}, nil
		case roi.Y >= 240 && roi.Y < 300:
			return []vision.OCRLine{{Text: "无可领取的竞秘奖励"}}, nil
		default:
			return nil, nil
		}
	}
	engDefeatFull := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrDefeatFull)
	if got := ClassifyFrameState(engDefeatFull, frame, cat); got != StateDefeatActions {
		t.Fatalf("ClassifyFrameState(defeat_actions) = %q, want %q", got, StateDefeatActions)
	}

	// Dynamic white card column scan detects 3 separate white cards inside scan_band_roi.
	board := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for _, x0 := range []int{400, 520, 640} {
		for y := 550; y < 630; y++ {
			for x := x0; x < x0+70; x++ {
				board.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
			}
		}
	}
	spans := detectWhiteCardSpans(board, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12)
	if len(spans) != 3 {
		t.Fatalf("detectWhiteCardSpans got %d spans (%v), want 3", len(spans), spans)
	}
}
