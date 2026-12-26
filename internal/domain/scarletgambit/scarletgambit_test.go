package scarletgambit

import (
	"encoding/json"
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

	// 2. 4-card Flush & Straight modifier + SuitMerge (Alliance: Moon == Rose, Snowflake == Feather).
	mergedFlush := []Card{
		{Rank: 10, Suit: SuitRose},
		{Rank: 11, Suit: SuitMoon},
		{Rank: 12, Suit: SuitRose},
		{Rank: 13, Suit: SuitMoon},
	}
	gotSF := ClassifyHand(mergedFlush, cat, HandModifiers{
		FourCardFlushStraight: true,
		SuitMerge:             true,
	})
	if gotSF.Primary != HandStraightFlush {
		t.Fatalf("expected 4-card SuitMerge StraightFlush, got %+v", gotSF)
	}

	// 3. Argos 10-card hand must enumerate both Full House and Straight subsets.
	argosHand := []Card{
		{Rank: 10, Suit: SuitMoon}, {Rank: 9, Suit: SuitRose}, {Rank: 8, Suit: SuitSnowflake},
		{Rank: 7, Suit: SuitFeather}, {Rank: 6, Suit: SuitMoon},
		{Rank: 13, Suit: SuitMoon}, {Rank: 13, Suit: SuitRose}, {Rank: 13, Suit: SuitFeather},
		{Rank: 4, Suit: SuitSnowflake}, {Rank: 4, Suit: SuitMoon},
	}
	var sawFH, sawStr bool
	for _, sub := range enumeratePlaySubsets(argosHand) {
		var cards []Card
		for _, idx := range sub {
			cards = append(cards, argosHand[idx])
		}
		switch ClassifyHand(cards, cat, HandModifiers{}).Primary {
		case HandFullHouse:
			sawFH = true
		case HandStraight:
			sawStr = true
		default:
		}
	}
	if !sawFH || !sawStr {
		t.Fatalf("Argos subset generator missed hand types: fullHouse=%v straight=%v", sawFH, sawStr)
	}

	// 4. RuntimeTracker persists Diff VII TotalRounds=14, bought informants, drinks, and remaining deck.
	rt := NewRuntimeTracker()
	rt.Configure(SessionConfig{Difficulty: 7, Character: "01_red_rose", Runs: 1})
	rt.RecordShopPurchase(ShopOffer{Kind: "informant", ItemID: "twin_crown", Edition: EditionDelight}, cat)
	rt.RecordShopPurchase(ShopOffer{Kind: "drink", ItemID: "unity_lager"}, cat)
	shopRC := rt.BuildShopContext(18, cat)
	if shopRC.TotalRounds != 14 || len(shopRC.Informants) != 1 || shopRC.HandLevel(HandFlush) != 2 {
		t.Fatalf("tracker failed to persist shop context: %+v", shopRC)
	}
	boardRC := RunContext{RoundNum: 2, PlaysLeft: 1, DiscardsLeft: 1}
	rt.SyncBoardContext(&boardRC, fhCards, cat)
	if len(boardRC.Informants) != 1 || len(boardRC.RemainingDeck) != 47 || boardRC.TotalRounds != 14 {
		t.Fatalf("tracker failed to sync board context: inf=%d rem=%d total=%d", len(boardRC.Informants), len(boardRC.RemainingDeck), boardRC.TotalRounds)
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

	// 残局关卡选择页（「当前进度 5/12」+「结算」+「继续游戏」）必须归类为 StateLevelSelect，绝不能被「结算」误判成 StateScarletFinalePrompt。
	ocrLevelSelectSuspended := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch {
		case roi.Y < 100 && roi.X < 100:
			return []vision.OCRLine{{Text: "红藤秘弈 关卡选择"}}, nil
		case roi.Y >= 600:
			return []vision.OCRLine{{Text: "当前进度 5/12 结算 继续游戏"}}, nil
		default:
			return nil, nil
		}
	}
	engSuspended := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrLevelSelectSuspended)
	if got := ClassifyFrameState(engSuspended, frame, cat); got != StateLevelSelect {
		t.Fatalf("ClassifyFrameState(suspended level_select) = %q, want %q", got, StateLevelSelect)
	}
	if !hasSuspendedRunContinue("当前进度 5/12 结算 继续游戏") || hasSuspendedRunContinue("开始竞秘") {
		t.Fatalf("hasSuspendedRunContinue mismatch")
	}

	// 真正通关常规回合后的红藤尽头弹窗（底栏同时含「结算」与「红藤尽头」，左上角非关卡选择）仍需命中 StateScarletFinalePrompt。
	ocrFinalePrompt := func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.Y >= 600 {
			return []vision.OCRLine{{Text: "结算 红藤尽头"}}, nil
		}
		return nil, nil
	}
	engFinale := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, ocrFinalePrompt)
	if got := ClassifyFrameState(engFinale, frame, cat); got != StateScarletFinalePrompt {
		t.Fatalf("ClassifyFrameState(scarlet_finale_prompt) = %q, want %q", got, StateScarletFinalePrompt)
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
	spans := detectWhiteCardSpans(board, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 3, cat.UI.HandGeometry.UnselectedCardW)
	if len(spans) != 3 {
		t.Fatalf("detectWhiteCardSpans got %d spans (%v), want 3", len(spans), spans)
	}

	// 9/9 overlapping hand in a 599px contiguous tray ([351, 950]) must split into 9 cards using board_hand_count,
	// with step ~= (599-73.75)/8 ~= 65.65px instead of being rounded to 8 cards.
	board9 := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 550; y < 630; y++ {
		for x := 351; x < 950; x++ {
			board9.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	spans9 := detectWhiteCardSpans(board9, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 9, cat.UI.HandGeometry.UnselectedCardW)
	if len(spans9) != 9 {
		t.Fatalf("detectWhiteCardSpans(9/9 overlapping) got %d spans (%v), want 9", len(spans9), spans9)
	}
	if spans9[6][0] < 740 || spans9[6][0] > 748 {
		t.Fatalf("7th card left edge = %d, want in [740,748] (actual J card seam)", spans9[6][0])
	}
	// Mid-deal partial tray (300px wide while UI counter already says 9/9) must NOT force 9 cramped spans.
	boardPartial := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 550; y < 630; y++ {
		for x := 351; x < 651; x++ {
			boardPartial.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	spansPartial := detectWhiteCardSpans(boardPartial, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 9, cat.UI.HandGeometry.UnselectedCardW)
	if len(spansPartial) != 4 {
		t.Fatalf("mid-deal partial 300px tray got %d spans, want 4", len(spansPartial))
	}

	// Sorted-hand bracket inference recovers a uniquely bracketed missing rank (Q-?-10 -> J) without altering unsorted hands.
	sortedCards := []Card{{Rank: 14}, {Rank: 13}, {Rank: 13}, {Rank: 12}, {Rank: 0}, {Rank: 10}, {Rank: 10}}
	inferBracketedSortedRanks(sortedCards)
	if sortedCards[4].Rank != 11 {
		t.Fatalf("inferBracketedSortedRanks(Q-?-10) = %d, want 11 (J)", sortedCards[4].Rank)
	}

	// Neutral-white lift check rejects scattered gold sleeve highlights and accepts solid lifted card tops.
	if isCardLifted(board, 400, 72, cat.UI.HandGeometry.LiftYRange, 210) {
		t.Fatalf("unlifted dark card top must not trigger isCardLifted")
	}
	for y := 504; y < 530; y++ {
		for x := 410; x < 462; x++ {
			board.SetRGBA(x, y, color.RGBA{R: 238, G: 238, B: 240, A: 255})
		}
	}
	if !isCardLifted(board, 400, 72, cat.UI.HandGeometry.LiftYRange, 210) {
		t.Fatalf("solid neutral-white lifted card top must trigger isCardLifted")
	}
}

func TestConditionalInformantsAndFullBoardUpgradeReplacement(t *testing.T) {
	cat := loadTestCatalog(t)
	hand := []Card{
		{Rank: 13, Suit: SuitMoon},
		{Rank: 13, Suit: SuitRose},
		{Rank: 9, Suit: SuitSnowflake},
	}

	// last_stand triggers x3 Integrity ONLY when PlaysLeft == 1 (ordered after additive accomplice).
	rcMany := RunContext{
		RoundNum: 3, TotalRounds: 12, PlaysLeft: 3, DiscardsLeft: 1,
		Informants: []ActiveInformant{{ID: "accomplice"}, {ID: "last_stand"}},
	}
	rcFinal := rcMany
	rcFinal.PlaysLeft = 1
	bdMany := EvaluatePlay(hand, []int{0, 1}, rcMany, cat)
	bdFinal := EvaluatePlay(hand, []int{0, 1}, rcFinal, cat)
	if bdFinal.TotalScore <= bdMany.TotalScore*2 {
		t.Fatalf("last_stand must multiply on final play only: plays3=%d plays1=%d", bdMany.TotalScore, bdFinal.TotalScore)
	}

	// Full 5/5 board with a weak non-fated common should sell weakest slot to buy a Delight carry.
	fullRC := RunContext{
		CharacterID: "01_red_rose", RoundNum: 7, TotalRounds: 14, InsiderInfo: 20,
		Informants: []ActiveInformant{
			{ID: "twin_crown", Fated: true},
			{ID: "picky"}, // weak non-fated common (power 36)
			{ID: "coronation", Fated: true},
			{ID: "grand_debut", Fated: true},
			{ID: "accomplice", Fated: true},
		},
	}
	offers := []ShopOffer{
		{SlotIndex: 0, Kind: "informant", ItemID: "saturated_set", Edition: EditionDelight, Price: 10},
	}
	dec := PlanShopStep(offers, 4, 0, fullRC, cat)
	if dec.BuySlotIndex != 0 || dec.SellInformantIndex != 1 {
		t.Fatalf("expected upgrade replacement selling slot 1 (picky) for slot 0 (Delight saturated_set), got %+v", dec)
	}

	// Description disambiguation resolves homograph OCR collisions & aliases.
	if k, id := matchShopItemByDesc("双子之冠 打出的传闻包含成对类型这名知情者获得+8可信度当前可信度+0", "informant", cat); k != "informant" || id != "twin_crown" {
		t.Fatalf("expected description disambiguation to recover twin_crown, got %s/%s", k, id)
	}
	if k, id := matchShopItemByDesc("李生之冠 打出的传闻包含成对类型+50传闻", "informant", cat); k != "informant" || id != "twin_chips_crown" {
		t.Fatalf("expected alias normalization to recover twin_chips_crown, got %s/%s", k, id)
	}

	// Free-Time refill modal ("空闲行程补充") must classify as StateRefillModal.
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	engRefill := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.X >= 300 && roi.Y >= 160 && roi.W >= 600 {
			return []vision.OCRLine{{Text: "空闲行程补充 选择空闲行程补充方式 消耗1行程计划表补充60空闲行程 取消 确认"}}, nil
		}
		return nil, nil
	})
	if st := ClassifyFrameState(engRefill, frame, cat); st != StateRefillModal {
		t.Fatalf("expected StateRefillModal on 空闲行程补充 dialog, got %q", st)
	}
}

func TestSGFreeTimeRefillConfigAndSafetyGate(t *testing.T) {
	var cfgDefault SessionConfig
	if IsScheduleItemRefillAllowed(cfgDefault) {
		t.Fatal("empty FreeTimeRefill must default to disallowed")
	}

	var cfgItem SessionConfig
	if err := json.Unmarshal([]byte(`{"free_time_refill":"schedule_item","runs":2}`), &cfgItem); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntimeTracker()
	rt.Configure(cfgItem)
	gotCfg, _, _ := rt.Snapshot()
	if gotCfg.FreeTimeRefill != "schedule_item" || !IsScheduleItemRefillAllowed(gotCfg) {
		t.Fatalf("expected tracker to retain FreeTimeRefill=schedule_item, got %+v", gotCfg)
	}

	var cfgNone SessionConfig
	if err := json.Unmarshal([]byte(`{"free_time_refill":"none"}`), &cfgNone); err != nil {
		t.Fatal(err)
	}
	if IsScheduleItemRefillAllowed(cfgNone) {
		t.Fatal("none policy must block refill")
	}

	if allow, reason := evaluateRefillScheduleModal("消耗 1 行程计划表补充 60 空闲行程", "", "确认", "空闲行程补充"); !allow {
		t.Fatalf("expected valid 行程计划表 dialog to be allowed, got reason=%q", reason)
	}
	for _, tc := range []struct {
		name   string
		desc   string
		status string
		btn    string
		modal  string
	}{
		{"crystal", "消耗 1 反应釜晶体补充 60 空闲行程", "", "确认", "空闲行程补充"},
		{"paid_stone", "消耗 哲人石 补充", "", "确认", "空闲行程补充"},
		{"yen", "￥6", "", "确认", "空闲行程补充"},
		{"full", "消耗 1 行程计划表补充 60 空闲行程", "已满", "确认", "空闲行程补充"},
		{"missing_item", "消耗 未知道具 补充 60 空闲行程", "", "确认", "空闲行程补充"},
	} {
		if allow, reason := evaluateRefillScheduleModal(tc.desc, tc.status, tc.btn, tc.modal); allow {
			t.Fatalf("case %s should have been blocked, got allow=true reason=%q", tc.name, reason)
		}
	}
}

func TestProgressionCursorsSkipClearedAndDefeatRetries(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. 关卡选择页绿勾圆章识别（已通 row 1 含亮绿对勾，未通 row 2 暗灰底）。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	pt1 := difficultyButtonPoint(cat, 1)
	for y := pt1[1] - 8; y < pt1[1]+8; y++ {
		for x := 62; x < 78; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: 155, G: 215, B: 60, A: 255}) // H≈83/2=42° (lime green)
		}
	}
	if !isDifficultyRowCleared(frame, nil, cat, 1) {
		t.Fatal("expected difficulty 1 with green checkmark circle to be detected as cleared")
	}
	if isDifficultyRowCleared(frame, nil, cat, 2) {
		t.Fatal("expected dark difficulty 2 row to NOT be detected as cleared")
	}

	// 2. 单角色连续推图（climb_difficulties）+ 失败重试计数 + 单局幂等。
	rt := NewRuntimeTracker()
	rt.Configure(SessionConfig{
		Difficulty:         2,
		Character:          "02_alf",
		ProgressionMode:    ProgressionClimbDifficulties,
		SkipCleared:        true,
		MaxRetriesOnDefeat: 2,
	})
	if rt.CurrentCharacterMaxDifficulty() != 3 || rt.CurrentTargetDifficulty() != 2 {
		t.Fatalf("expected 02_alf max=3 start=2, got max=%d diff=%d", rt.CurrentCharacterMaxDifficulty(), rt.CurrentTargetDifficulty())
	}
	// 连续失败 2 次均原地重试，第 3 次耗尽上限。
	if ok, n := rt.TryConsumeDefeatRetry(); !ok || n != 1 {
		t.Fatalf("retry 1 failed: ok=%v n=%d", ok, n)
	}
	if ok, n := rt.TryConsumeDefeatRetry(); !ok || n != 2 {
		t.Fatalf("retry 2 failed: ok=%v n=%d", ok, n)
	}
	if ok, _ := rt.TryConsumeDefeatRetry(); ok {
		t.Fatal("retry 3 must fail after exhausting MaxRetriesOnDefeat=2")
	}
	// 胜利推进：diff 2 -> 3（连续调用两次必须幂等，不得跳关），ResetRun 后 diff 3 -> done。
	if !rt.OnProgressionVictory() || rt.CurrentTargetDifficulty() != 3 {
		t.Fatalf("expected advance to diff 3, got diff=%d done=%v", rt.CurrentTargetDifficulty(), rt.IsProgressionDone())
	}
	if !rt.OnProgressionVictory() || rt.CurrentTargetDifficulty() != 3 {
		t.Fatalf("second OnProgressionVictory in same run must be idempotent, got diff=%d", rt.CurrentTargetDifficulty())
	}
	rt.ResetRun(cat)
	if rt.OnProgressionVictory() || !rt.IsProgressionDone() {
		t.Fatalf("expected climb_difficulties to finish after 02_alf diff 3, done=%v", rt.IsProgressionDone())
	}

	// 3. 全角色连续推图（climb_all_characters）：01 红蔷薇(8关) -> 02 阿芙(3关) 切人并遵循 SkipCleared=false 起始难度。
	rtAll := NewRuntimeTracker()
	rtAll.Configure(SessionConfig{
		Difficulty:      2,
		Character:       "01_red_rose",
		ProgressionMode: ProgressionClimbAllCharacters,
		SkipCleared:     false,
	})
	rtAll.SetCurrentDifficulty(8)
	if !rtAll.OnProgressionVictory() || !rtAll.NeedsCharacterSwitch() || rtAll.CurrentTargetCharacter() != "02_alf" {
		t.Fatalf("expected switch to 02_alf after 01_red_rose diff 8, got char=%q switch=%v", rtAll.CurrentTargetCharacter(), rtAll.NeedsCharacterSwitch())
	}
	if rtAll.CurrentTargetDifficulty() != 2 || rtAll.CurrentCharacterMaxDifficulty() != 3 {
		t.Fatalf("expected replay mode to start 02_alf at diff 2 (max 3), got diff=%d max=%d", rtAll.CurrentTargetDifficulty(), rtAll.CurrentCharacterMaxDifficulty())
	}
	// 大厅完成切人并识别到目标角色后必须清除 NeedsCharacterSwitch，避免进入新角色关卡选择页后反复退回大厅。
	rtAll.SetDetectedCharacter("02_alf")
	if rtAll.NeedsCharacterSwitch() {
		t.Fatalf("expected NeedsCharacterSwitch cleared after selecting target 02_alf in lobby")
	}
	if !rtAll.FinishCurrentCharacter() || !rtAll.NeedsCharacterSwitch() || rtAll.CurrentTargetCharacter() != "03_lorin" {
		t.Fatalf("expected switch to 03_lorin after finishing 02_alf, got char=%q switch=%v", rtAll.CurrentTargetCharacter(), rtAll.NeedsCharacterSwitch())
	}
	rtAll.MarkCharacterSwitchCompleted()
	if rtAll.NeedsCharacterSwitch() {
		t.Fatalf("expected MarkCharacterSwitchCompleted to clear NeedsCharacterSwitch")
	}

	// 4. 动作点击切屏后必须递增 StateEpoch 使状态分类缓存失效，且关卡选择页左上角识别能拦住大厅选人误点击。
	ep0 := rtAll.StateEpoch()
	rtAll.InvalidateStateCache()
	if rtAll.StateEpoch() != ep0+1 {
		t.Fatalf("InvalidateStateCache did not increment epoch: before=%d after=%d", ep0, rtAll.StateEpoch())
	}
	engLS := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.Y < 100 && roi.X < 100 {
			return []vision.OCRLine{{Text: "红藤秘弈 关卡选择"}}, nil
		}
		return nil, nil
	})
	if !isLevelSelectTopLeft(engLS, frame, cat) {
		t.Fatal("expected isLevelSelectTopLeft to detect 关卡选择 header")
	}
}

func TestAutoMaxDifficultySelectionAndMultiLocalePrice(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. Difficulty <= 0 或显式 AutoMaxDifficulty=true 均应激活 Auto MAX 配置。
	rt := NewRuntimeTracker()
	rt.Configure(SessionConfig{Difficulty: 0, Runs: 2})
	scfg, _, _ := rt.Snapshot()
	if !scfg.AutoMaxDifficulty || scfg.Difficulty != 1 {
		t.Fatalf("expected Difficulty=0 to enable AutoMaxDifficulty with base difficulty 1, got %+v", scfg)
	}
	rt.SetLobbyClearedProgress(3, 8)
	if cleared, ok := rt.LobbyClearedProgress(); !ok || cleared != 3 {
		t.Fatalf("LobbyClearedProgress = (%d, %v), want (3, true)", cleared, ok)
	}

	// 2. estimateAutoMaxCandidate：有大厅已通进度 3 -> 候选 4；0 通 -> 候选 1；满通 8 -> 候选 8。
	if got := estimateAutoMaxCandidate(nil, nil, cat, 8, 3, true); got != 4 {
		t.Fatalf("estimateAutoMaxCandidate(lobby=3) = %d, want 4", got)
	}
	if got := estimateAutoMaxCandidate(nil, nil, cat, 8, 0, true); got != 1 {
		t.Fatalf("estimateAutoMaxCandidate(lobby=0) = %d, want 1", got)
	}
	if got := estimateAutoMaxCandidate(nil, nil, cat, 8, 8, true); got != 8 {
		t.Fatalf("estimateAutoMaxCandidate(lobby=8) = %d, want 8", got)
	}
	// 无大厅进度且有左侧绿勾圆章（难度 1、2 已通关）-> 候选 3。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for _, d := range []int{1, 2} {
		pt := difficultyButtonPoint(cat, d)
		for y := pt[1] - 10; y < pt[1]+10; y++ {
			for x := 55; x < 85; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 110, G: 215, B: 60, A: 255})
			}
		}
	}
	if got := estimateAutoMaxCandidate(frame, nil, cat, 8, 0, false); got != 3 {
		t.Fatalf("estimateAutoMaxCandidate(green checkmarks 1..2) = %d, want 3", got)
	}
	// 既无大厅进度又无绿勾 -> 回退从 maxDiff 向下探测。
	if got := estimateAutoMaxCandidate(nil, nil, cat, 8, 0, false); got != 8 {
		t.Fatalf("estimateAutoMaxCandidate(no signals) = %d, want 8", got)
	}

	// 3. 多语系购买价格提取与未解锁判定。
	if p := extractPurchasePrice("6 购买", []string{"购买", "Purchase"}); p != 6 {
		t.Fatalf("extractPurchasePrice(zh) = %d, want 6", p)
	}
	if p := extractPurchasePrice("10 | Purchase", []string{"购买", "Purchase"}); p != 10 {
		t.Fatalf("extractPurchasePrice(en) = %d, want 10", p)
	}
	engEN := vision.NewEngineWithOCR(nil, contract.LocaleENUS, nil)
	if !isDifficultyLockedText(engEN, "Complete previous difficulty to unlock") {
		t.Fatal("expected English unlock notice to be recognized as locked")
	}
}

func TestScarletGambitPrecheckSkipAndSessionRefillBlocked(t *testing.T) {
	cases := []struct {
		name     string
		claim    bool
		refill   string
		ft       int
		hasFT    bool
		blocked  bool
		wantSkip bool
	}{
		{"claim_none_full_ok", true, "none", 20, true, false, false},
		{"claim_none_short_19_skip", true, "none", 19, true, false, true},
		{"claim_none_zero_skip", true, "none", 0, true, false, true},
		{"claim_none_unreadable_allow", true, "none", 0, false, false, false},
		{"claim_schedule_short_allow", true, "schedule_item", 5, true, false, false},
		{"claim_schedule_exhausted_skip", true, "schedule_item", 5, true, true, true},
		{"skip_rewards_zero_still_runs", false, "none", 0, true, true, false},
	}
	for _, tc := range cases {
		scfg := SessionConfig{ClaimRewards: tc.claim, FreeTimeRefill: tc.refill}
		gotSkip, reason := ShouldSkipScarletEntry(scfg, tc.ft, tc.hasFT, tc.blocked)
		if gotSkip != tc.wantSkip {
			t.Errorf("%s: ShouldSkipScarletEntry = (%v,%q), want %v", tc.name, gotSkip, reason, tc.wantSkip)
		}
	}

	// 验证 refillBlocked 在同一会话的 ResetRun 后保持生效，仅在新任务 Configure 时复位。
	rt := NewRuntimeTracker()
	rt.Configure(SessionConfig{Difficulty: 1, Runs: 3, ClaimRewards: true, FreeTimeRefill: "schedule_item"})
	rt.MarkRefillBlocked()
	rt.ResetRun(nil)
	if !rt.IsRefillBlocked() {
		t.Fatal("refillBlocked must persist across ResetRun within the same session")
	}
	rt.StopProgression()
	if !rt.IsProgressionDone() {
		t.Fatal("StopProgression must mark progressionDone=true")
	}
	rt.Configure(SessionConfig{Difficulty: 1, Runs: 3, ClaimRewards: true, FreeTimeRefill: "schedule_item"})
	if rt.IsRefillBlocked() || rt.IsProgressionDone() {
		t.Fatal("Configure must reset session-scoped refillBlocked and progressionDone")
	}
}
