package scarletgambit_test

import (
	"encoding/json"
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/scarletgambit"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func loadTestCatalog(t *testing.T) *scarletgambit.Catalog {
	t.Helper()
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "data"))
	cat, err := scarletgambit.LoadCatalog(dataDir)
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
	deck := scarletgambit.StandardDeck("01_detective")
	if len(deck) != 52 {
		t.Fatalf("StandardDeck(01_detective) len = %d, want 52", len(deck))
	}
}

func TestResolveLobbyCharacterFromLiveOCR(t *testing.T) {
	cat := loadTestCatalog(t)
	for _, tc := range []struct {
		want string
		text []string
	}{
		{"04_bentham", []string{"牌次数，获得对应数量的秘密线", "回合结束时，根据剩余出牌与弃"}},
		{"05_argos", []string{"手牌上限+2，可收买知情者的数", "量上限-1", "备", "1"}},
		{"06_gratia", []string{"开局时，牌组中有26张月亮牌和", "26张羽毛牌"}},
		{"01_red_rose", []string{"开局时，额外获得10则秘密线索", "红蔷薇"}},
		{"02_alf", []string{"可收买知情者的数量上限+1，每", "回合出牌次数-1"}},
		{"03_lorin", []string{"03劳伦5", "开局时，牌组中没有人物传闻"}},
		{"04_bentham", []string{"Total remaining plays and discards"}},
		{"02_alf", []string{"Increases the max number of", "recruitable Informants by"}},
		{"", []string{"recruitable Informants by"}},
		{"", []string{"1", "开局时"}},
	} {
		var lines []vision.OCRLine
		for _, text := range tc.text {
			lines = append(lines, vision.OCRLine{Text: text})
		}
		if got := cat.ResolveLobbyCharacter(lines); got != tc.want {
			t.Errorf("OCR %q: got %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestHandClassificationModifiersAndInsignias(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. 标准葫芦牌型判定。
	fhCards := []scarletgambit.Card{
		{Rank: 14, Suit: scarletgambit.SuitRose},
		{Rank: 14, Suit: scarletgambit.SuitMoon},
		{Rank: 14, Suit: scarletgambit.SuitFeather},
		{Rank: 11, Suit: scarletgambit.SuitSnowflake},
		{Rank: 11, Suit: scarletgambit.SuitRose},
	}
	gotFH := scarletgambit.ClassifyHand(fhCards, cat, scarletgambit.HandModifiers{})
	if gotFH.Primary != scarletgambit.HandFullHouse || len(gotFH.ScoringIndices) != 5 {
		t.Fatalf("expected Full House with 5 scoring cards, got %+v", gotFH)
	}

	// 2. 四张同花/顺子修饰符 + 花色合并（联盟：月==蔷薇、雪花==羽毛）。
	mergedFlush := []scarletgambit.Card{
		{Rank: 10, Suit: scarletgambit.SuitRose},
		{Rank: 11, Suit: scarletgambit.SuitMoon},
		{Rank: 12, Suit: scarletgambit.SuitRose},
		{Rank: 13, Suit: scarletgambit.SuitMoon},
	}
	gotSF := scarletgambit.ClassifyHand(mergedFlush, cat, scarletgambit.HandModifiers{
		FourCardFlushStraight: true,
		SuitMerge:             true,
	})
	if gotSF.Primary != scarletgambit.HandStraightFlush {
		t.Fatalf("expected 4-card SuitMerge StraightFlush, got %+v", gotSF)
	}

	// 3. 阿格斯 10 张手牌子集枚举必须同时覆盖葫芦与顺子候选。
	argosHand := []scarletgambit.Card{
		{Rank: 10, Suit: scarletgambit.SuitMoon}, {Rank: 9, Suit: scarletgambit.SuitRose}, {Rank: 8, Suit: scarletgambit.SuitSnowflake},
		{Rank: 7, Suit: scarletgambit.SuitFeather}, {Rank: 6, Suit: scarletgambit.SuitMoon},
		{Rank: 13, Suit: scarletgambit.SuitMoon}, {Rank: 13, Suit: scarletgambit.SuitRose}, {Rank: 13, Suit: scarletgambit.SuitFeather},
		{Rank: 4, Suit: scarletgambit.SuitSnowflake}, {Rank: 4, Suit: scarletgambit.SuitMoon},
	}
	var sawFH, sawStr bool
	for _, sub := range scarletgambit.EnumeratePlaySubsets(argosHand) {
		var cards []scarletgambit.Card
		for _, idx := range sub {
			cards = append(cards, argosHand[idx])
		}
		switch scarletgambit.ClassifyHand(cards, cat, scarletgambit.HandModifiers{}).Primary {
		case scarletgambit.HandFullHouse:
			sawFH = true
		case scarletgambit.HandStraight:
			sawStr = true
		default:
		}
	}
	if !sawFH || !sawStr {
		t.Fatalf("Argos subset generator missed hand types: fullHouse=%v straight=%v", sawFH, sawStr)
	}

	// 4. RuntimeTracker 持久记录难度 VII 总回合数 14、已购情报员、饮品牌型等级与剩余牌库。
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(scarletgambit.SessionConfig{Difficulty: 7, Character: "01_red_rose", Runs: 1})
	rt.RecordShopPurchase(scarletgambit.ShopOffer{Kind: "informant", ItemID: "twin_crown", Edition: scarletgambit.EditionDelight}, cat)
	rt.RecordShopPurchase(scarletgambit.ShopOffer{Kind: "drink", ItemID: "unity_lager"}, cat)
	shopRC := rt.BuildShopContext(18, cat)
	if shopRC.TotalRounds != 14 || len(shopRC.Informants) != 1 || shopRC.HandLevel(scarletgambit.HandFlush) != 2 {
		t.Fatalf("tracker failed to persist shop context: %+v", shopRC)
	}
	boardRC := scarletgambit.RunContext{RoundNum: 2, PlaysLeft: 1, DiscardsLeft: 1}
	rt.SyncBoardContext(&boardRC, fhCards, cat)
	if len(boardRC.Informants) != 1 || len(boardRC.RemainingDeck) != 47 || boardRC.TotalRounds != 14 {
		t.Fatalf("tracker failed to sync board context: inf=%d rem=%d total=%d", len(boardRC.Informants), len(boardRC.RemainingDeck), boardRC.TotalRounds)
	}
}

func TestFourStepScoringPipelineOrderAndTurnSearch(t *testing.T) {
	cat := loadTestCatalog(t)

	hand := []scarletgambit.Card{
		{Rank: 14, Suit: scarletgambit.SuitRose, Edition: scarletgambit.EditionCunning},
		{Rank: 14, Suit: scarletgambit.SuitMoon},
		{Rank: 13, Suit: scarletgambit.SuitRose, Insignia: "lurk"}, // 手中留牌提供 x1.5 可信度倍率
		{Rank: 4, Suit: scarletgambit.SuitSnowflake},
		{Rank: 2, Suit: scarletgambit.SuitFeather},
	}
	rc := scarletgambit.RunContext{
		CharacterID:  "01_detective",
		RoundNum:     2,
		TotalRounds:  8,
		TargetScore:  300,
		CurrentScore: 0,
		PlaysLeft:    3,
		DiscardsLeft: 2,
		InsiderInfo:  27,
		HandLevels:   map[scarletgambit.HandTypeID]int{scarletgambit.HandOnePair: 3},
		Informants: []scarletgambit.ActiveInformant{
			{ID: "higher_education", AccChips: 20},
			{ID: "wax_seal_collector", AccXIntegrity: 1.5},
		},
		WaxSealsUsed: 5,
	}

	sb := scarletgambit.EvaluatePlay(hand, []int{0, 1}, rc, cat)
	if sb.HandType != scarletgambit.HandOnePair || sb.TotalScore <= 100 {
		t.Fatalf("EvaluatePlay unexpected breakdown: %+v", sb)
	}

	turn := scarletgambit.ChooseBestTurnAction(hand, rc, cat)
	if turn.Kind != scarletgambit.ActionPlay || len(turn.Indices) == 0 || turn.Breakdown.TotalScore < sb.TotalScore {
		t.Fatalf("ChooseBestTurnAction failed to select winning play: %+v", turn)
	}
}

func TestShopPlannerInterestCapProtectionVsBentham(t *testing.T) {
	cat := loadTestCatalog(t)
	offers := []scarletgambit.ShopOffer{
		{SlotIndex: 0, Kind: "drink", ItemID: "smokey_lager", Price: 6},
	}

	// 常规角色持有 26 线索时，购买 6 费低收益饮品会跌破 25 吃息线，应保息不买。
	holdRC := scarletgambit.RunContext{
		CharacterID: "01_detective",
		RoundNum:    2,
		TotalRounds: 8,
		InsiderInfo: 26,
		Informants:  []scarletgambit.ActiveInformant{{ID: "higher_education"}},
	}
	dHold := scarletgambit.PlanShopStep(offers, 5, 0, holdRC, cat)
	if dHold.BuySlotIndex != -1 {
		t.Fatalf("expected standard character to protect 25g interest cap on marginal drink, got %+v", dHold)
	}

	// 边沁无吃息机制，遇到强力情报员应直接购入。
	infOffers := []scarletgambit.ShopOffer{
		{SlotIndex: 1, Kind: "informant", ItemID: "credibility_crown", Price: 6},
	}
	benthamRC := scarletgambit.RunContext{
		CharacterID: "04_bentham",
		RoundNum:    2,
		TotalRounds: 8,
		InsiderInfo: 12,
	}
	dBuy := scarletgambit.PlanShopStep(infOffers, 5, 0, benthamRC, cat)
	if dBuy.BuySlotIndex != 1 {
		t.Fatalf("expected Bentham to buy high-value informant at slot 1, got %+v", dBuy)
	}
}

func TestHandDetectionSuspendedContinueAndLiftedSelection(t *testing.T) {
	cat := loadTestCatalog(t)

	// 校验残局关卡选择底栏「继续游戏」识别，避免与普通「开始竞秘」混淆。
	if !scarletgambit.HasSuspendedRunContinue("当前进度 5/12 结算 继续游戏") || scarletgambit.HasSuspendedRunContinue("开始竞秘") {
		t.Fatalf("HasSuspendedRunContinue 判定异常")
	}

	// 动态白色卡面列扫描应识别出 scan_band_roi 中的 3 张独立手牌。
	board := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for _, x0 := range []int{400, 520, 640} {
		for y := 550; y < 630; y++ {
			for x := x0; x < x0+70; x++ {
				board.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
			}
		}
	}
	spans := scarletgambit.DetectWhiteCardSpans(board, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 3, cat.UI.HandGeometry.UnselectedCardW)
	if len(spans) != 3 {
		t.Fatalf("DetectWhiteCardSpans got %d spans (%v), want 3", len(spans), spans)
	}

	// 9/9 重叠手牌在 599px 连续白带 ([351, 950]) 中按 board_hand_count 切分为 9 张牌。
	board9 := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 550; y < 630; y++ {
		for x := 351; x < 950; x++ {
			board9.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	spans9 := scarletgambit.DetectWhiteCardSpans(board9, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 9, cat.UI.HandGeometry.UnselectedCardW)
	if len(spans9) != 9 {
		t.Fatalf("DetectWhiteCardSpans(9/9 overlapping) got %d spans (%v), want 9", len(spans9), spans9)
	}
	if spans9[6][0] < 740 || spans9[6][0] > 748 {
		t.Fatalf("7th card left edge = %d, want in [740,748] (actual J card seam)", spans9[6][0])
	}
	// 发牌动画中途仅落位 300px 宽度时，不得强行挤出 9 张牌。
	boardPartial := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 550; y < 630; y++ {
		for x := 351; x < 651; x++ {
			boardPartial.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	spansPartial := scarletgambit.DetectWhiteCardSpans(boardPartial, contract.RectFromArray(cat.UI.HandGeometry.ScanBandROI), 210, 12, 9, cat.UI.HandGeometry.UnselectedCardW)
	if len(spansPartial) != 4 {
		t.Fatalf("mid-deal partial 300px tray got %d spans, want 4", len(spansPartial))
	}

	// 按点数降序手牌中的夹逼推断：Q-?-10 应唯一补全为 J(11)。
	sortedCards := []scarletgambit.Card{{Rank: 14}, {Rank: 13}, {Rank: 13}, {Rank: 12}, {Rank: 0}, {Rank: 10}, {Rank: 10}}
	scarletgambit.InferBracketedSortedRanks(sortedCards)
	if sortedCards[4].Rank != 11 {
		t.Fatalf("InferBracketedSortedRanks(Q-?-10) = %d, want 11 (J)", sortedCards[4].Rank)
	}

	// 中性纸白抬起判定：暗底未抬起应返回 false，实体白顶抬起应返回 true。
	if scarletgambit.IsCardLifted(board, 400, 72, cat.UI.HandGeometry.LiftYRange, 210) {
		t.Fatalf("unlifted dark card top must not trigger IsCardLifted")
	}
	for y := 504; y < 530; y++ {
		for x := 410; x < 462; x++ {
			board.SetRGBA(x, y, color.RGBA{R: 238, G: 238, B: 240, A: 255})
		}
	}
	if !scarletgambit.IsCardLifted(board, 400, 72, cat.UI.HandGeometry.LiftYRange, 210) {
		t.Fatalf("solid neutral-white lifted card top must trigger IsCardLifted")
	}
}

func TestConditionalInformantsAndFullBoardUpgradeReplacement(t *testing.T) {
	cat := loadTestCatalog(t)
	hand := []scarletgambit.Card{
		{Rank: 13, Suit: scarletgambit.SuitMoon},
		{Rank: 13, Suit: scarletgambit.SuitRose},
		{Rank: 9, Suit: scarletgambit.SuitSnowflake},
	}

	// last_stand 仅在最后一手（PlaysLeft == 1）触发 x3 可信度乘算。
	rcMany := scarletgambit.RunContext{
		RoundNum: 3, TotalRounds: 12, PlaysLeft: 3, DiscardsLeft: 1,
		Informants: []scarletgambit.ActiveInformant{{ID: "accomplice"}, {ID: "last_stand"}},
	}
	rcFinal := rcMany
	rcFinal.PlaysLeft = 1
	bdMany := scarletgambit.EvaluatePlay(hand, []int{0, 1}, rcMany, cat)
	bdFinal := scarletgambit.EvaluatePlay(hand, []int{0, 1}, rcFinal, cat)
	if bdFinal.TotalScore <= bdMany.TotalScore*2 {
		t.Fatalf("last_stand must multiply on final play only: plays3=%d plays1=%d", bdMany.TotalScore, bdFinal.TotalScore)
	}

	// 5/5 满编场上存在弱势非命定普通情报员时，应卖弱换强购入喜悦版核心。
	fullRC := scarletgambit.RunContext{
		CharacterID: "01_red_rose", RoundNum: 7, TotalRounds: 14, InsiderInfo: 20,
		Informants: []scarletgambit.ActiveInformant{
			{ID: "twin_crown", Fated: true},
			{ID: "picky"},
			{ID: "coronation", Fated: true},
			{ID: "grand_debut", Fated: true},
			{ID: "accomplice", Fated: true},
		},
	}
	offers := []scarletgambit.ShopOffer{
		{SlotIndex: 0, Kind: "informant", ItemID: "saturated_set", Edition: scarletgambit.EditionDelight, Price: 10},
	}
	dec := scarletgambit.PlanShopStep(offers, 4, 0, fullRC, cat)
	if dec.BuySlotIndex != 0 || dec.SellInformantIndex != 1 {
		t.Fatalf("expected upgrade replacement selling slot 1 (picky) for slot 0 (Delight saturated_set), got %+v", dec)
	}

	// 描述词消歧与 OCR 错别字别名归一化。
	if k, id := scarletgambit.MatchShopItemByDesc("双子之冠 打出的传闻包含成对类型这名知情者获得+8可信度当前可信度+0", "informant", cat); k != "informant" || id != "twin_crown" {
		t.Fatalf("expected description disambiguation to recover twin_crown, got %s/%s", k, id)
	}
	if k, id := scarletgambit.MatchShopItemByDesc("李生之冠 打出的传闻包含成对类型+50传闻", "informant", cat); k != "informant" || id != "twin_chips_crown" {
		t.Fatalf("expected alias normalization to recover twin_chips_crown, got %s/%s", k, id)
	}

	// 校验内联补体弹窗识别函数可准确命中「空闲行程补充」弹窗。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	engRefill := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.X >= 300 && roi.Y >= 160 && roi.W >= 600 {
			return []vision.OCRLine{{Text: "空闲行程补充 选择空闲行程补充方式 消耗1行程计划表补充60空闲行程 取消 确认"}}, nil
		}
		return nil, nil
	})
	if !scarletgambit.IsRefillModalVisible(engRefill, frame, cat) {
		t.Fatalf("IsRefillModalVisible 未能识别空闲行程补充弹窗")
	}
}

func TestSGFreeTimeRefillConfigAndSafetyGate(t *testing.T) {
	var cfgDefault scarletgambit.SessionConfig
	if scarletgambit.IsScheduleItemRefillAllowed(cfgDefault) {
		t.Fatal("empty FreeTimeRefill must default to disallowed")
	}

	var cfgItem scarletgambit.SessionConfig
	if err := json.Unmarshal([]byte(`{"free_time_refill":"schedule_item","runs":2}`), &cfgItem); err != nil {
		t.Fatal(err)
	}
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(cfgItem)
	gotCfg, _, _ := rt.Snapshot()
	if gotCfg.FreeTimeRefill != "schedule_item" || !scarletgambit.IsScheduleItemRefillAllowed(gotCfg) {
		t.Fatalf("expected tracker to retain FreeTimeRefill=schedule_item, got %+v", gotCfg)
	}

	var cfgNone scarletgambit.SessionConfig
	if err := json.Unmarshal([]byte(`{"free_time_refill":"none"}`), &cfgNone); err != nil {
		t.Fatal(err)
	}
	if scarletgambit.IsScheduleItemRefillAllowed(cfgNone) {
		t.Fatal("none policy must block refill")
	}

	if allow, reason := scarletgambit.EvaluateRefillScheduleModal("消耗 1 行程计划表补充 60 空闲行程", "", "确认", "空闲行程补充"); !allow {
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
		if allow, reason := scarletgambit.EvaluateRefillScheduleModal(tc.desc, tc.status, tc.btn, tc.modal); allow {
			t.Fatalf("case %s should have been blocked, got allow=true reason=%q", tc.name, reason)
		}
	}
}

func TestProgressionCursorsSkipClearedAndDefeatRetries(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. 关卡选择页绿勾圆章识别（已通 row 1 含亮绿对勾，未通 row 2 暗灰底）。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	pt1 := scarletgambit.DifficultyButtonPoint(cat, 1)
	for y := pt1[1] - 8; y < pt1[1]+8; y++ {
		for x := 62; x < 78; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: 155, G: 215, B: 60, A: 255})
		}
	}
	if !scarletgambit.IsDifficultyRowCleared(frame, nil, cat, 1) {
		t.Fatal("expected difficulty 1 with green checkmark circle to be detected as cleared")
	}
	if scarletgambit.IsDifficultyRowCleared(frame, nil, cat, 2) {
		t.Fatal("expected dark difficulty 2 row to NOT be detected as cleared")
	}

	// 2. 单角色连续推图（climb_difficulties）+ 失败重试计数 + 单局幂等。
	if gotMax := scarletgambit.DefaultMaxDifficultyForCharacter("02_alf"); gotMax != 3 {
		t.Fatalf("DefaultMaxDifficultyForCharacter(02_alf) = %d, want 3", gotMax)
	}
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(scarletgambit.SessionConfig{
		Difficulty:         2,
		Character:          "02_alf",
		ProgressionMode:    scarletgambit.ProgressionClimbDifficulties,
		SkipCleared:        true,
		MaxRetriesOnDefeat: 2,
	})
	if rt.CurrentTargetDifficulty() != 2 {
		t.Fatalf("expected 02_alf start=2, got diff=%d", rt.CurrentTargetDifficulty())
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
	rtAll := scarletgambit.NewRuntimeTracker()
	rtAll.Configure(scarletgambit.SessionConfig{
		Difficulty:      2,
		Character:       "01_red_rose",
		ProgressionMode: scarletgambit.ProgressionClimbAllCharacters,
		SkipCleared:     false,
	})
	rtAll.SetCurrentDifficulty(8)
	if !rtAll.OnProgressionVictory() || !rtAll.NeedsCharacterSwitch() || rtAll.CurrentTargetCharacter() != "02_alf" {
		t.Fatalf("expected switch to 02_alf after 01_red_rose diff 8, got char=%q switch=%v", rtAll.CurrentTargetCharacter(), rtAll.NeedsCharacterSwitch())
	}
	if rtAll.CurrentTargetDifficulty() != 2 {
		t.Fatalf("expected replay mode to start 02_alf at diff 2, got diff=%d", rtAll.CurrentTargetDifficulty())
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

	// 4. 校验关卡选择页左上角识别能拦住大厅选人误点击。
	engLS := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, roi contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if roi.Y < 100 && roi.X < 100 {
			return []vision.OCRLine{{Text: "红藤秘弈 关卡选择"}}, nil
		}
		return nil, nil
	})
	if !scarletgambit.IsLevelSelectTopLeft(engLS, frame, cat) {
		t.Fatal("expected IsLevelSelectTopLeft to detect 关卡选择 header")
	}

	// 5. 胜利结算操作页（退出 / 重新挑战）决策与连续推图双回调幂等性校验。
	for _, mode := range []string{scarletgambit.ProgressionClimbDifficulties, scarletgambit.ProgressionClimbAllCharacters} {
		cfg := scarletgambit.SessionConfig{
			ProgressionMode:    mode,
			Runs:               5,
			MaxRetriesOnDefeat: 3,
			ClaimRewards:       true,
		}
		if scarletgambit.ShouldReplayOnVictoryActions(cfg, 0, false) {
			t.Fatalf("mode %s must NEVER replay on victory actions even with retries configured", mode)
		}
	}
	singleCfg := scarletgambit.SessionConfig{
		ProgressionMode: scarletgambit.ProgressionSingle,
		Runs:            3,
		ClaimRewards:    true,
	}
	if !scarletgambit.ShouldReplayOnVictoryActions(singleCfg, 1, false) {
		t.Fatal("single mode should replay when completed < runs and refill is not blocked")
	}
	if scarletgambit.ShouldReplayOnVictoryActions(singleCfg, 3, false) {
		t.Fatal("single mode should exit when completed >= runs")
	}
	if scarletgambit.ShouldReplayOnVictoryActions(singleCfg, 1, true) {
		t.Fatal("single mode should exit when claim_rewards is enabled and refill is blocked")
	}
	rtDup := scarletgambit.NewRuntimeTracker()
	rtDup.Configure(scarletgambit.SessionConfig{
		Difficulty:         3,
		Character:          "02_alf",
		ProgressionMode:    scarletgambit.ProgressionClimbAllCharacters,
		SkipCleared:        true,
		MaxRetriesOnDefeat: 3,
	})
	if !rtDup.OnProgressionVictory() || rtDup.CurrentTargetCharacter() != "03_lorin" || rtDup.CurrentTargetDifficulty() != 1 {
		t.Fatalf("expected 02_alf diff 3 victory to advance to 03_lorin diff 1, got char=%q diff=%d", rtDup.CurrentTargetCharacter(), rtDup.CurrentTargetDifficulty())
	}
	// 模拟 StateRewardClaim -> StateVictoryActions 两次触发：必须幂等，不得跳过 03_lorin。
	if !rtDup.OnProgressionVictory() || rtDup.CurrentTargetCharacter() != "03_lorin" || rtDup.CurrentTargetDifficulty() != 1 {
		t.Fatalf("second OnProgressionVictory from victory_actions must be idempotent, got char=%q diff=%d", rtDup.CurrentTargetCharacter(), rtDup.CurrentTargetDifficulty())
	}
}

func TestAutoMaxDifficultySelectionAndMultiLocalePrice(t *testing.T) {
	cat := loadTestCatalog(t)

	// 1. Difficulty <= 0 或显式 AutoMaxDifficulty=true 均应激活 Auto MAX 配置。
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(scarletgambit.SessionConfig{Difficulty: 0, Runs: 2})
	scfg, _, _ := rt.Snapshot()
	if !scfg.AutoMaxDifficulty || scfg.Difficulty != 1 {
		t.Fatalf("expected Difficulty=0 to enable AutoMaxDifficulty with base difficulty 1, got %+v", scfg)
	}
	rt.SetLobbyClearedProgress(3, 8)
	if cleared, ok := rt.LobbyClearedProgress(); !ok || cleared != 3 {
		t.Fatalf("LobbyClearedProgress = (%d, %v), want (3, true)", cleared, ok)
	}

	// 2. EstimateAutoMaxCandidate：有大厅已通进度 3 -> 候选 4；0 通 -> 候选 1；满通 8 -> 候选 8。
	if got := scarletgambit.EstimateAutoMaxCandidate(nil, nil, cat, 8, 3, true); got != 4 {
		t.Fatalf("EstimateAutoMaxCandidate(lobby=3) = %d, want 4", got)
	}
	if got := scarletgambit.EstimateAutoMaxCandidate(nil, nil, cat, 8, 0, true); got != 1 {
		t.Fatalf("EstimateAutoMaxCandidate(lobby=0) = %d, want 1", got)
	}
	if got := scarletgambit.EstimateAutoMaxCandidate(nil, nil, cat, 8, 8, true); got != 8 {
		t.Fatalf("EstimateAutoMaxCandidate(lobby=8) = %d, want 8", got)
	}
	// 无大厅进度且有左侧绿勾圆章（难度 1、2 已通关）-> 候选 3。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for _, d := range []int{1, 2} {
		pt := scarletgambit.DifficultyButtonPoint(cat, d)
		for y := pt[1] - 10; y < pt[1]+10; y++ {
			for x := 55; x < 85; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 110, G: 215, B: 60, A: 255})
			}
		}
	}
	if got := scarletgambit.EstimateAutoMaxCandidate(frame, nil, cat, 8, 0, false); got != 3 {
		t.Fatalf("EstimateAutoMaxCandidate(green checkmarks 1..2) = %d, want 3", got)
	}
	// 既无大厅进度又无绿勾 -> 回退从 maxDiff 向下探测。
	if got := scarletgambit.EstimateAutoMaxCandidate(nil, nil, cat, 8, 0, false); got != 8 {
		t.Fatalf("EstimateAutoMaxCandidate(no signals) = %d, want 8", got)
	}

	// 3. 多语系购买价格提取与未解锁判定。
	if p := scarletgambit.ExtractPurchasePrice("6 购买", []string{"购买", "Purchase"}); p != 6 {
		t.Fatalf("ExtractPurchasePrice(zh) = %d, want 6", p)
	}
	if p := scarletgambit.ExtractPurchasePrice("10 | Purchase", []string{"购买", "Purchase"}); p != 10 {
		t.Fatalf("ExtractPurchasePrice(en) = %d, want 10", p)
	}
	engEN := vision.NewEngineWithOCR(nil, contract.LocaleENUS, nil)
	if !scarletgambit.IsDifficultyLockedText(engEN, "Complete previous difficulty to unlock") {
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
		scfg := scarletgambit.SessionConfig{ClaimRewards: tc.claim, FreeTimeRefill: tc.refill}
		gotSkip, reason := scarletgambit.ShouldSkipScarletEntry(scfg, tc.ft, tc.hasFT, tc.blocked)
		if gotSkip != tc.wantSkip {
			t.Errorf("%s: ShouldSkipScarletEntry = (%v,%q), want %v", tc.name, gotSkip, reason, tc.wantSkip)
		}
	}
	for _, mode := range []string{scarletgambit.ProgressionClimbDifficulties, scarletgambit.ProgressionClimbAllCharacters} {
		cfg := scarletgambit.SessionConfig{ProgressionMode: mode, ClaimRewards: true, FreeTimeRefill: "none"}
		if skip, reason := scarletgambit.ShouldSkipScarletEntry(cfg, 0, true, true); skip {
			t.Errorf("%s should continue without claiming rewards, got %q", mode, reason)
		}
	}

	// 验证 refillBlocked 在同一会话的 ResetRun 后保持生效，仅在新任务 Configure 时复位。
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(scarletgambit.SessionConfig{Difficulty: 1, Runs: 3, ClaimRewards: true, FreeTimeRefill: "schedule_item"})
	rt.MarkRefillBlocked()
	rt.ResetRun(nil)
	if !rt.IsRefillBlocked() {
		t.Fatal("refillBlocked must persist across ResetRun within the same session")
	}
	rt.StopProgression()
	if !rt.IsProgressionDone() {
		t.Fatal("StopProgression must mark progressionDone=true")
	}
	rt.Configure(scarletgambit.SessionConfig{Difficulty: 1, Runs: 3, ClaimRewards: true, FreeTimeRefill: "schedule_item"})
	if rt.IsRefillBlocked() || rt.IsProgressionDone() {
		t.Fatal("Configure must reset session-scoped refillBlocked and progressionDone")
	}
}

func TestRecordShopRerollClearsBlacklistAndIncrementsCount(t *testing.T) {
	rt := scarletgambit.NewRuntimeTracker()
	rt.Configure(scarletgambit.SessionConfig{Difficulty: 1, Runs: 1})

	// 同一槽位与余额下连续两次购买失败应将该槽位拉黑。
	if !rt.RecordShopBuyAttempt(1, 15) {
		t.Fatal("first buy attempt must be allowed")
	}
	if rt.RecordShopBuyAttempt(1, 15) {
		t.Fatal("second identical buy attempt must blacklist slot 1")
	}
	if !rt.IsShopSlotBlocked(1) {
		t.Fatal("expected slot 1 to be blacklisted before reroll")
	}

	rt.RecordShopReroll()
	if rt.IsShopSlotBlocked(1) {
		t.Fatal("RecordShopReroll must clear old shop slot blacklist")
	}
	if _, _, rerolls := rt.Snapshot(); rerolls != 1 {
		t.Fatalf("rerolls after first RecordShopReroll = %d, want 1", rerolls)
	}
	if !rt.RecordShopBuyAttempt(1, 15) {
		t.Fatal("fresh buy attempt on slot 1 after reroll must be allowed")
	}

	rt.RecordShopReroll()
	if _, _, rerolls := rt.Snapshot(); rerolls != 2 {
		t.Fatalf("rerolls after second RecordShopReroll = %d, want 2", rerolls)
	}
}
