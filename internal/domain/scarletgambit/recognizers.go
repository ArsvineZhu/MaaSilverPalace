package scarletgambit

import (
	"encoding/json"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var (
	reFirstInt  = regexp.MustCompile(`\d+`)
	reRoundPair = regexp.MustCompile(`(\d{1,2})\s*/\s*(\d{1,2})`)
)

func selectOCRAnchors(eng *vision.Engine, cat *Catalog) LocaleOCRAnchors {
	if eng != nil {
		for _, loc := range eng.Locales().Order {
			if a, ok := cat.UI.OCRAnchors[string(loc)]; ok {
				return a
			}
		}
	}
	if a, ok := cat.UI.OCRAnchors["zh_cn"]; ok {
		return a
	}
	for _, a := range cat.UI.OCRAnchors {
		return a
	}
	return LocaleOCRAnchors{}
}

// ClassifyFrameState determines the current 18-state Scarlet Gambit UI screen via tight button
// checks, animation fast-paths, and localized OCR anchor rules.
func ClassifyFrameState(eng *vision.Engine, img *image.RGBA, cat *Catalog) GameState {
	if img == nil || cat == nil {
		return StateUnknown
	}
	anchors := selectOCRAnchors(eng, cat)

	// Fast-path 0: Free-Time refill modal ("空闲行程补充") must be caught BEFORE any bottom-bar check
	// so the bot immediately cancels it and never hangs or confirms a refill.
	refillROI := contract.Rect{X: 310, Y: 170, W: 660, H: 380}
	if rArr, ok := cat.UI.ROIs["state_refill_modal"]; ok {
		refillROI = contract.RectFromArray(rArr)
	}
	if refillTxt, err := eng.OCRText(img, refillROI, contract.AnchorCenter, false); err == nil {
		if _, hitRefill := eng.HasTerm(refillTxt, "refill.freetime_modal"); hitRefill {
			return StateRefillModal
		}
	}

	// Fast-path 1: If board meta ("知情者"/"informant") is visible, we are on MatchBoard, Shop, WaxSealTarget, or scoring animation.
	// Using tight Play/Discard button plates eliminates the wide state_board_buttons "5RR" dress-fold misread.
	if metaROI, hasMeta := cat.UI.ROIs["state_board_meta"]; hasMeta {
		if metaTxt, err := eng.OCRText(img, contract.RectFromArray(metaROI), contract.AnchorCenter, false); err == nil {
			if _, inTable := eng.HasTerm(metaTxt, "scarletgambit.informant_meta"); inTable {
				if isMatchBoardButtonsReady(eng, img, cat) {
					return StateMatchBoard
				}
				if matchesStateAnchors(eng, img, cat, anchors.States[StateTableServiceShop]) {
					return StateTableServiceShop
				}
				if matchesStateAnchors(eng, img, cat, anchors.States[StateWaxSealTarget]) {
					return StateWaxSealTarget
				}
				// Scoring/dealing animation while still at table: return StateLoading immediately instead of 9 wasted OCRs.
				return StateLoading
			}
		}
	}

	// Fast-path 2: Check shop directly (shop_informants_count is lower than board_informants_count).
	if matchesStateAnchors(eng, img, cat, anchors.States[StateTableServiceShop]) {
		return StateTableServiceShop
	}

	// Fast-path 3: Bottom-bar driven states (shared single OCR call on state_bottom_bar via Engine memoization).
	// StateLevelSelect 必须排在 StateScarletFinalePrompt 之前，避免关卡选择残局页（「当前进度 X/12」+「结算」+「继续游戏」）被误判。
	bottomOrder := []GameState{
		StateLevelSelect,
		StateScarletFinalePrompt,
		StateRewardClaim,
		StateDefeatActions,
		StateWaxSealTarget,
		StateLobby,
	}
	for _, st := range bottomOrder {
		if matchesStateAnchors(eng, img, cat, anchors.States[st]) {
			return st
		}
	}

	// Fast-path 4: Round banners & settlement headers.
	bannerOrder := []GameState{
		StateRoundStart,
		StateRoundSuccess,
		StateVictorySummary,
		StateDefeatSummary,
	}
	for _, st := range bannerOrder {
		if matchesStateAnchors(eng, img, cat, anchors.States[st]) {
			return st
		}
	}

	// Fast-path 5: Center "回合1/6" splash banner during round transition.
	if splashTxt, err := eng.OCRText(img, contract.Rect{X: 540, Y: 350, W: 200, H: 60}, contract.AnchorCenter, false); err == nil {
		if _, hit := eng.HasTerm(splashTxt, "scarletgambit.round_splash"); hit {
			return StateLoading
		}
	}

	// Modal & loading checks (only when none of the primary screens matched).
	modalOrder := []GameState{
		StateTutorialModal,
		StatePausedModal,
		StateRulesModal,
		StateHandTypesOverlay,
		StateDeckViewPopup,
		StateLoading,
	}
	for _, st := range modalOrder {
		if matchesStateAnchors(eng, img, cat, anchors.States[st]) {
			return st
		}
	}
	return StateUnknown
}

func isMatchBoardButtonsReady(eng *vision.Engine, img *image.RGBA, cat *Catalog) bool {
	if roi, ok := cat.UI.ROIs["board_play_button_text"]; ok {
		if txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false); err == nil {
			if _, hit := eng.HasTerm(txt, "scarletgambit.play_btn"); hit {
				return true
			}
		}
	}
	if roi, ok := cat.UI.ROIs["board_discard_button_text"]; ok {
		if txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false); err == nil {
			if _, hit := eng.HasTerm(txt, "scarletgambit.discard_btn"); hit {
				return true
			}
		}
	}
	return false
}

func matchesStateAnchors(eng *vision.Engine, img *image.RGBA, cat *Catalog, rules []OCRAnchorRule) bool {
	if len(rules) == 0 {
		return false
	}
	for _, rule := range rules {
		roiArr, hasROI := cat.UI.ROIs[rule.ROIRef]
		if !hasROI {
			return false
		}
		txt, err := eng.OCRText(img, contract.RectFromArray(roiArr), contract.AnchorCenter, false)
		if err != nil {
			return false
		}
		if rule.MatchMode == "all" {
			normTxt := vision.NormalizeText(txt)
			for _, kw := range rule.Keywords {
				nkw := vision.NormalizeText(kw)
				if nkw == "" || !strings.Contains(normTxt, nkw) {
					return false
				}
			}
			continue
		}
		if _, hit := vision.ContainsAnyNormalized(txt, rule.Keywords); !hit {
			return false
		}
	}
	return true
}

// ReadBoardSnapshot extracts visible hand cards (batched rank strip OCR + fallback, suit RGB prototype,
// lifted selection), scores, plays/discards left, round/totalRounds, and insider info.
func ReadBoardSnapshot(eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]Card, RunContext) {
	roundNum, totalRounds := readRoundPair(eng, img, cat.UI.ROIs["board_round"])
	rc := RunContext{
		RoundNum:     roundNum,
		TotalRounds:  totalRounds,
		CurrentScore: readROIInt(eng, img, cat.UI.ROIs["board_you_score"], 0),
		TargetScore:  readROIInt(eng, img, cat.UI.ROIs["board_opponent_score"], 300),
		InsiderInfo:  readROIInt(eng, img, cat.UI.ROIs["board_insider_info"], 0),
		PlaysLeft:    readROIInt(eng, img, cat.UI.ROIs["board_play_button_text"], 3),
		DiscardsLeft: readROIInt(eng, img, cat.UI.ROIs["board_discard_button_text"], 3),
	}
	hg := cat.UI.HandGeometry
	whiteMin := uint8(max(hg.WhiteRGBThreshold, 195))
	curHand, _ := readRoundPair(eng, img, cat.UI.ROIs["board_hand_count"])
	spans := detectWhiteCardSpans(img, contract.RectFromArray(hg.ScanBandROI), whiteMin, max(hg.MaxHandCards, 12), curHand, hg.UnselectedCardW)
	if len(spans) == 0 {
		handCnt := clamp(curHand, 1, max(hg.MaxHandCards, 12))
		if curHand <= 0 {
			handCnt = 8
		}
		cardW := max(hg.UnselectedCardW, 60.0)
		totalW := float64(handCnt) * cardW
		startX := hg.HandCenterX - totalW*0.5
		cw := int(math.Round(cardW))
		for i := range handCnt {
			x0 := int(math.Round(startX + float64(i)*cardW))
			spans = append(spans, [2]int{x0, x0 + cw})
		}
	}

	// Batched single-strip rank OCR across all unlifted cards (1 OCR call instead of 8-10).
	stripRanks := readBatchHandRanks(eng, img, spans, hg)

	cards := make([]Card, 0, len(spans))
	for i, sp := range spans {
		x0, exposedW := sp[0], max(sp[1]-sp[0], 28)
		selected := isCardLifted(img, x0, exposedW, hg.LiftYRange, whiteMin)
		yTop := hg.UnselectedCardY1
		if selected {
			yTop = hg.SelectedCardY1
		}
		rank := 0
		if !selected {
			rank = stripRanks[i]
		}
		if rank == 0 {
			rankROI := contract.Rect{
				X: max(x0+hg.RankCropROI[0]-2, 0),
				Y: yTop + hg.RankCropROI[1],
				W: max(hg.RankCropROI[2]+3, 32),
				H: max(hg.RankCropROI[3], 24),
			}
			rank = parseRankText(eng, img, rankROI)
		}
		suitX := x0 + hg.CenterSuitROI[0]
		suitMaxW := max(sp[1]-1-suitX, 18)
		suitROI := contract.Rect{
			X: suitX,
			Y: yTop + hg.CenterSuitROI[1],
			W: min(max(hg.CenterSuitROI[2], 24), suitMaxW),
			H: max(hg.CenterSuitROI[3], 28),
		}
		suit := classifySuitRGB(img, suitROI, hg.SuitRGBPrototypes)
		cards = append(cards, Card{
			Rank:     rank,
			Suit:     suit,
			Selected: selected,
			ClickXY:  contract.Point{X: x0 + exposedW/2, Y: hg.ClickY},
		})
	}
	inferBracketedSortedRanks(cards)
	return cards, rc
}

func readBatchHandRanks(eng *vision.Engine, img *image.RGBA, spans [][2]int, hg HandGeometrySpec) []int {
	out := make([]int, len(spans))
	if len(spans) == 0 || img == nil {
		return out
	}
	minX := spans[0][0]
	maxX := spans[len(spans)-1][1]
	stripROI := contract.Rect{
		X: max(minX-4, 0),
		Y: max(hg.UnselectedCardY1+hg.RankCropROI[1]-1, 0),
		W: max(maxX-minX+8, 40),
		H: max(hg.RankCropROI[3]+2, 28),
	}
	lines, err := eng.OCR(img, stripROI, contract.AnchorCenter, false)
	if err != nil {
		return out
	}
	bestSlotDist := make([]int, len(spans))
	for i := range bestSlotDist {
		bestSlotDist[i] = 1 << 20
	}
	for _, ln := range lines {
		// 过滤卡面人物/花纹误检出的小噪点（真实点数高度为 22~27px）。
		if ln.Box.H < 15 {
			continue
		}
		r := parseRankString(ln.Text)
		if r == 0 {
			continue
		}
		cx := ln.Box.X + ln.Box.W/2
		bestIdx := -1
		bestDist := 1 << 20
		for i, sp := range spans {
			exposedW := max(sp[1]-sp[0], 28)
			maxDist := min(max(exposedW/2+4, 24), 34)
			rankAnchorX := sp[0] + 13
			d := cx - rankAnchorX
			if d < 0 {
				d = -d
			}
			if d < maxDist && d < bestDist {
				bestDist = d
				bestIdx = i
			}
		}
		if bestIdx >= 0 && bestDist < bestSlotDist[bestIdx] {
			bestSlotDist[bestIdx] = bestDist
			out[bestIdx] = r
		}
	}
	return out
}

// inferBracketedSortedRanks 在手牌按点数降序排列时，依据左右紧邻合法牌面补全被夹逼唯一的漏识牌（如 Q-?-10 必为 J，K-?-K 必为 K）。
func inferBracketedSortedRanks(cards []Card) {
	if len(cards) < 3 {
		return
	}
	prevKnown := 0
	knownCount := 0
	for _, c := range cards {
		if c.Rank < 2 || c.Rank > 14 {
			continue
		}
		if prevKnown > 0 && c.Rank > prevKnown {
			return // 非点数降序（如按花色排序），不做邻居推断
		}
		prevKnown = c.Rank
		knownCount++
	}
	if knownCount < 4 {
		return
	}
	for i := 1; i < len(cards)-1; i++ {
		if cards[i].Rank != 0 {
			continue
		}
		left, right := cards[i-1].Rank, cards[i+1].Rank
		if left < 2 || right < 2 {
			continue
		}
		if left == right {
			cards[i].Rank = left
		} else if left-right == 2 {
			cards[i].Rank = left - 1
		}
	}
}

func detectWhiteCardSpans(img *image.RGBA, band contract.Rect, whiteMin uint8, maxCards, expectedCount int, cardW float64) [][2]int {
	if img == nil || band.W <= 0 || band.H <= 0 {
		return nil
	}
	if cardW <= 0 {
		cardW = 74.0
	}
	b := img.Bounds()
	x0, y0 := max(band.X, 0), max(band.Y, 0)
	x1, y1 := min(band.X+band.W, b.Dx()), min(band.Y+band.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	colHits := make([]int, x1-x0)
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= whiteMin && img.Pix[p+1] >= whiteMin && img.Pix[p+2] >= whiteMin {
				colHits[x-x0]++
			}
		}
	}
	minColPx := max((y1-y0)/5, 12)
	var raw [][2]int
	inRun := false
	start := 0
	gap := 0
	for i, hits := range colHits {
		if hits >= minColPx {
			if !inRun {
				inRun = true
				start = x0 + i
			}
			gap = 0
		} else if inRun {
			gap++
			if gap >= 5 {
				end := x0 + i - gap + 1
				if end-start >= 26 {
					raw = append(raw, [2]int{start, end})
				}
				inRun = false
			}
		}
	}
	if inRun {
		end := x1 - gap
		if end-start >= 26 {
			raw = append(raw, [2]int{start, end})
		}
	}
	mergedThreshold := int(math.Round(cardW * 1.45))
	singles := 0
	mergedCount := 0
	for _, seg := range raw {
		if seg[1]-seg[0] > mergedThreshold {
			mergedCount++
		} else {
			singles++
		}
	}
	var spans [][2]int
	for _, seg := range raw {
		segW := seg[1] - seg[0]
		if segW > mergedThreshold {
			n := max(int(math.Round(float64(segW)/cardW)), 2)
			// 优先采用手牌底部数量（如 9/9、10/10）结合叠牌几何步长 (segW-cardW)/(n-1)，
			// 同时通过步长合理范围 [36, cardW*1.25] 过滤发牌中途尚未落齐的半幅残影。
			if mergedCount == 1 && expectedCount > singles && expectedCount <= maxCards {
				candN := expectedCount - singles
				if candN >= 2 {
					candStep := (float64(segW) - cardW) / float64(candN-1)
					if candStep >= 36.0 && candStep <= cardW*1.25 {
						n = candN
					}
				}
			}
			if float64(segW) <= float64(n)*cardW {
				step := max(float64(segW)-cardW, 0) / float64(n-1)
				for i := range n {
					sx := seg[0] + int(math.Round(float64(i)*step))
					ex := seg[1]
					if i < n-1 {
						ex = seg[0] + int(math.Round(float64(i+1)*step))
					}
					spans = append(spans, [2]int{sx, ex})
				}
			} else {
				for i := range n {
					sx := seg[0] + i*segW/n
					ex := seg[0] + (i+1)*segW/n
					spans = append(spans, [2]int{sx, ex})
				}
			}
		} else {
			spans = append(spans, seg)
		}
		if len(spans) >= maxCards {
			spans = spans[:maxCards]
			break
		}
	}
	return spans
}

func parseRankString(raw string) int {
	up := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case strings.Contains(up, "10"):
		return 10
	case strings.Contains(up, "A"):
		return 14
	case strings.Contains(up, "K"):
		return 13
	case strings.Contains(up, "Q"):
		return 12
	case strings.Contains(up, "J"):
		return 11
	}
	for r := 9; r >= 2; r-- {
		if strings.Contains(up, strconv.Itoa(r)) {
			return r
		}
	}
	return 0
}

func parseRankText(eng *vision.Engine, img *image.RGBA, roi contract.Rect) int {
	txt, _ := eng.OCRText(img, roi, contract.AnchorCenter, true)
	if r := parseRankString(txt); r > 0 {
		return r
	}
	// Single-card glyph OCR fallback for common font confusions (0/O -> Q, I/L -> J, T -> 10).
	// Never fabricate a default rank like 8: return 0 so waitForSettledHand retries cleanly.
	up := strings.ToUpper(strings.TrimSpace(txt))
	switch up {
	case "0", "O", "D":
		return 12
	case "I", "L", "|":
		return 11
	case "T":
		return 10
	default:
		return 0
	}
}

func classifySuitRGB(img *image.RGBA, roi contract.Rect, protos map[Suit][3]float64) Suit {
	if img == nil || len(protos) == 0 {
		return SuitMoon
	}
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var sumR, sumG, sumB float64
	var cnt int
	var vMoon, vRose, vSnow, vFeather int
	// OpenCV-style HSV hue voting (H in 0..179, S/V in 0..255), with RGB prototype fallback.
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			mx, mn := max(r, max(g, bl)), min(r, min(g, bl))
			chroma := mx - mn
			if chroma > 22 && (r+g+bl)/3 < 230 {
				sumR, sumG, sumB, cnt = sumR+float64(r), sumG+float64(g), sumB+float64(bl), cnt+1
			}
			if mx >= 60 && chroma > 0 && (chroma*255)/mx >= 65 {
				var h float64
				switch mx {
				case r:
					h = 30.0 * float64(g-bl) / float64(chroma)
					if h < 0 {
						h += 180.0
					}
				case g:
					h = 60.0 + 30.0*float64(bl-r)/float64(chroma)
				default:
					h = 120.0 + 30.0*float64(r-g)/float64(chroma)
				}
				switch {
				case h < 9 || h >= 162:
					vRose++
				case h >= 12 && h <= 34:
					vMoon++
				case h >= 40 && h <= 92:
					vFeather++
				case h >= 94 && h <= 136:
					vSnow++
				}
			}
		}
	}
	hsvTotal := vMoon + vRose + vSnow + vFeather
	if hsvTotal >= 20 {
		votes := [4]struct {
			s Suit
			v int
		}{{SuitMoon, vMoon}, {SuitRose, vRose}, {SuitFeather, vFeather}, {SuitSnowflake, vSnow}}
		best := votes[0]
		for _, cand := range votes[1:] {
			if cand.v > best.v {
				best = cand
			}
		}
		if float64(best.v)/float64(hsvTotal) >= 0.55 {
			return best.s
		}
	}
	if cnt == 0 {
		return SuitMoon
	}
	mr, mg, mb := sumR/float64(cnt), sumG/float64(cnt), sumB/float64(cnt)
	bestSuit := SuitMoon
	bestDist := 1e18
	for s, proto := range protos {
		dr, dg, db := mr-proto[0], mg-proto[1], mb-proto[2]
		d := dr*dr + dg*dg + db*db
		if d < bestDist {
			bestDist = d
			bestSuit = s
		}
	}
	return bestSuit
}

func isCardLifted(img *image.RGBA, x0, w int, liftY [2]int, whiteMin uint8) bool {
	// Lifted card tops are >85% neutral paper-white across [y0+8..y1], whereas opponent sleeves/highlights stay <5%.
	if img == nil {
		return false
	}
	b := img.Bounds()
	rx0 := max(x0+10, 0)
	ry0 := max(liftY[0]+8, 0)
	rx1 := min(x0+max(w-10, 20), b.Dx())
	ry1 := min(max(liftY[1], ry0+8), b.Dy())
	if rx1 <= rx0 || ry1 <= ry0 {
		return false
	}
	var hit, total int
	for y := ry0; y < ry1; y++ {
		off := y * img.Stride
		for x := rx0; x < rx1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			mx := max(r, max(g, bl))
			mn := min(r, min(g, bl))
			if mn >= int(whiteMin) && (mx-mn) <= 22 {
				hit++
			}
			total++
		}
	}
	return total > 0 && float64(hit)/float64(total) >= 0.45
}

func readRoundPair(eng *vision.Engine, img *image.RGBA, roi [4]int) (int, int) {
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false)
	if err != nil {
		return 1, 0
	}
	if m := reRoundPair.FindStringSubmatch(txt); len(m) == 3 {
		cur, e1 := strconv.Atoi(m[1])
		tot, e2 := strconv.Atoi(m[2])
		if e1 == nil && e2 == nil && cur >= 1 {
			return cur, tot
		}
	}
	if m := reFirstInt.FindString(txt); m != "" {
		if cur, err := strconv.Atoi(m); err == nil && cur >= 1 {
			return cur, 0
		}
	}
	return 1, 0
}

func readROIInt(eng *vision.Engine, img *image.RGBA, roi [4]int, fallback int) int {
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false)
	if err != nil {
		return fallback
	}
	m := reFirstInt.FindString(txt)
	if m == "" {
		return fallback
	}
	v, err := strconv.Atoi(m)
	if err != nil {
		return fallback
	}
	return v
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// StateClassifierRecognition implements SGStateClassifier CustomRecognition.
type StateClassifierRecognition struct {
	cfg       config.Snapshot
	paths     platform.Paths
	diag      *platform.DiagStream
	tracker   *RuntimeTracker
	mu        sync.Mutex
	hasCache  bool
	lastEpoch uint64
	lastFP    [576]uint8
	lastState GameState
	lastAt    time.Time
}

func NewStateClassifierRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *RuntimeTracker) *StateClassifierRecognition {
	return &StateClassifierRecognition{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomRecognitionRunner = (*StateClassifierRecognition)(nil)

func (r *StateClassifierRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil || arg == nil {
		return nil, false
	}
	cat, err := LoadCatalog(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	frame := vision.ToRGBA(arg.Img)
	fp := vision.Fingerprint32x18(frame)
	now := time.Now()
	var curEpoch uint64
	if r.tracker != nil {
		curEpoch = r.tracker.StateEpoch()
	}
	var st GameState
	r.mu.Lock()
	// 同一动作纪元 + 1200ms TTL + L1<=1.5：保证 SG_Entry 同轮兄弟节点共享单次 OCR，
	// 且一旦任何动作点击切屏（StateEpoch 递增），下轮识别立即强制重新分类，杜绝跨屏误命中旧状态。
	if r.hasCache && r.lastEpoch == curEpoch && now.Sub(r.lastAt) < 1200*time.Millisecond && vision.FingerprintL1(fp, r.lastFP) <= 1.5 {
		st = r.lastState
		r.mu.Unlock()
	} else {
		r.mu.Unlock()
		eng := vision.NewEngine(sess, r.paths.ActiveLocale())
		st = ClassifyFrameState(eng, frame, cat)
		r.mu.Lock()
		r.hasCache = true
		r.lastEpoch = curEpoch
		r.lastFP = fp
		r.lastState = st
		// Timestamp AFTER classification completes so slow frames never expire the cache before sibling nodes run.
		r.lastAt = time.Now()
		r.mu.Unlock()
	}

	var expected []GameState
	if arg.CustomRecognitionParam != "" {
		var raw map[string]any
		if json.Unmarshal([]byte(arg.CustomRecognitionParam), &raw) == nil {
			switch ts := raw["target_state"].(type) {
			case string:
				if ts != "" {
					expected = append(expected, GameState(ts))
				}
			case []any:
				for _, item := range ts {
					if s, ok := item.(string); ok && s != "" {
						expected = append(expected, GameState(s))
					}
				}
			}
			if arr, ok := raw["expected_states"].([]any); ok {
				for _, item := range arr {
					if s, ok := item.(string); ok && s != "" {
						expected = append(expected, GameState(s))
					}
				}
			}
		}
	}

	hit := st != StateUnknown
	if len(expected) > 0 {
		hit = false
		for _, exp := range expected {
			if st == exp || (exp == "curio_exchange_tutorial" && st == StateTutorialModal) {
				hit = true
				break
			}
		}
	}
	type stateDetail struct {
		State GameState `json:"state"`
	}
	detailBytes, err := json.Marshal(stateDetail{State: st})
	if err != nil {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{0, 0, frame.Bounds().Dx(), frame.Bounds().Dy()},
		Detail: string(detailBytes),
	}, hit
}

// BoardReaderRecognition implements SGBoardReader CustomRecognition.
type BoardReaderRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

func NewBoardReaderRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *BoardReaderRecognition {
	return &BoardReaderRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*BoardReaderRecognition)(nil)

func (r *BoardReaderRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil || arg == nil {
		return nil, false
	}
	cat, err := LoadCatalog(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	eng := vision.NewEngine(sess, r.paths.ActiveLocale())
	frame := vision.ToRGBA(arg.Img)
	cards, rc := ReadBoardSnapshot(eng, frame, cat)
	type boardDetail struct {
		Cards   []Card     `json:"cards"`
		Context RunContext `json:"context"`
	}
	detailBytes, err := json.Marshal(boardDetail{Cards: cards, Context: rc})
	if err != nil {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{0, 0, frame.Bounds().Dx(), frame.Bounds().Dy()},
		Detail: string(detailBytes),
	}, len(cards) > 0
}
