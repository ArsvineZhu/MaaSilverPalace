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

var reFirstInt = regexp.MustCompile(`\d+`)

// ClassifyFrameState determines the current 18-state Scarlet Gambit UI screen via bottom-bar fast-path,
// bright hand-card band check, and localized OCR anchor rules.
func ClassifyFrameState(eng *vision.Engine, img *image.RGBA, cat *Catalog) GameState {
	if img == nil || cat == nil {
		return StateUnknown
	}
	localeKey := string(eng.Locales().Active)
	anchors, ok := cat.UI.OCRAnchors[localeKey]
	if !ok {
		anchors = cat.UI.OCRAnchors["zh_cn"]
	}

	// Fast pixel check on hand card presence band to catch MATCH_BOARD immediately before probing rare states.
	bandROI := contract.RectFromArray(cat.UI.ROIs["state_hand_presence_band"])
	if countBrightWhitePixels(img, bandROI, uint8(max(cat.UI.HandGeometry.WhiteRGBThreshold, 195))) >= 180 {
		if matchesStateAnchors(eng, img, cat, anchors.States[StateMatchBoard]) {
			return StateMatchBoard
		}
	}

	fastOrder := []GameState{
		StateTableServiceShop,
		StateScarletFinalePrompt,
		StateRewardClaim,
		StateDefeatActions,
		StateTutorialModal,
		StateWaxSealTarget,
		StateLevelSelect,
		StateLobby,
	}
	for _, st := range fastOrder {
		if matchesStateAnchors(eng, img, cat, anchors.States[st]) {
			return st
		}
	}

	restOrder := []GameState{
		StateRulesModal,
		StateHandTypesOverlay,
		StateDeckViewPopup,
		StatePausedModal,
		StateRoundStart,
		StateRoundSuccess,
		StateVictorySummary,
		StateDefeatSummary,
		StateLoading,
		StateMatchBoard,
	}
	for _, st := range restOrder {
		if matchesStateAnchors(eng, img, cat, anchors.States[st]) {
			return st
		}
	}
	return StateUnknown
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

// ReadBoardSnapshot extracts visible hand cards (rank via OCR, suit via RGB prototype L2 distance,
// lifted selection via top-edge Y), scores, plays/discards left, and insider info.
func ReadBoardSnapshot(eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]Card, RunContext) {
	rc := RunContext{
		RoundNum:     readROIInt(eng, img, cat.UI.ROIs["board_round"], 1),
		CurrentScore: readROIInt(eng, img, cat.UI.ROIs["board_you_score"], 0),
		TargetScore:  readROIInt(eng, img, cat.UI.ROIs["board_opponent_score"], 300),
		InsiderInfo:  readROIInt(eng, img, cat.UI.ROIs["board_insider_info"], 0),
		PlaysLeft:    readROIInt(eng, img, cat.UI.ROIs["board_play_button_text"], 3),
		DiscardsLeft: readROIInt(eng, img, cat.UI.ROIs["board_discard_button_text"], 3),
		TotalRounds:  8,
	}
	hg := cat.UI.HandGeometry
	whiteMin := uint8(max(hg.WhiteRGBThreshold, 195))
	spans := detectWhiteCardSpans(img, contract.RectFromArray(hg.ScanBandROI), whiteMin, max(hg.MaxHandCards, 12))
	if len(spans) == 0 {
		handCnt := clamp(readROIInt(eng, img, cat.UI.ROIs["board_hand_count"], 8), 1, max(hg.MaxHandCards, 12))
		cardW := max(hg.UnselectedCardW, 60.0)
		totalW := float64(handCnt) * cardW
		startX := hg.HandCenterX - totalW*0.5
		cw := int(math.Round(cardW))
		for i := range handCnt {
			x0 := int(math.Round(startX + float64(i)*cardW))
			spans = append(spans, [2]int{x0, x0 + cw})
		}
	}

	cards := make([]Card, 0, len(spans))
	for _, sp := range spans {
		x0, cw := sp[0], max(sp[1]-sp[0], 28)
		selected := isCardLifted(img, x0, cw, hg.LiftYRange, whiteMin)
		yTop := hg.UnselectedCardY1
		if selected {
			yTop = hg.SelectedCardY1
		}
		rankROI := contract.Rect{
			X: x0 + hg.RankCropROI[0],
			Y: yTop + hg.RankCropROI[1],
			W: max(hg.RankCropROI[2], 24),
			H: max(hg.RankCropROI[3], 24),
		}
		suitROI := contract.Rect{
			X: x0 + hg.CenterSuitROI[0],
			Y: yTop + hg.CenterSuitROI[1],
			W: max(hg.CenterSuitROI[2], 28),
			H: max(hg.CenterSuitROI[3], 28),
		}
		rank := parseRankText(eng, img, rankROI)
		suit := classifySuitRGB(img, suitROI, hg.SuitRGBPrototypes)
		cards = append(cards, Card{
			Rank:     rank,
			Suit:     suit,
			Selected: selected,
			ClickXY:  contract.Point{X: x0 + cw/2, Y: hg.ClickY},
		})
	}
	return cards, rc
}

func detectWhiteCardSpans(img *image.RGBA, band contract.Rect, whiteMin uint8, maxCards int) [][2]int {
	if img == nil || band.W <= 0 || band.H <= 0 {
		return nil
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
	// Split wide contiguous spans (overlapping white cards) into card-sized segments.
	var spans [][2]int
	for _, seg := range raw {
		segW := seg[1] - seg[0]
		if segW > 115 {
			n := max(int(math.Round(float64(segW)/74.0)), 2)
			for i := range n {
				sx := seg[0] + i*segW/n
				ex := seg[0] + (i+1)*segW/n
				spans = append(spans, [2]int{sx, ex})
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

func ReadShopOffers(eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]ShopOffer, int, RunContext) {
	rc := RunContext{
		InsiderInfo: readROIInt(eng, img, cat.UI.ROIs["shop_insider_info"], 0),
		TotalRounds: 8,
	}
	rerollCost := readROIInt(eng, img, cat.UI.ROIs["shop_reroll_cost"], 5)
	localeKey := string(eng.Locales().Active)
	anchors, ok := cat.UI.OCRAnchors[localeKey]
	if !ok {
		anchors = cat.UI.OCRAnchors["zh_cn"]
	}
	soldOutKWs := append([]string{"暂无道具", "noitemsyet", "soldout", "已售罄"}, anchors.Keywords["sold_out"]...)
	purchaseKWs := append([]string{"购买", "purchase"}, anchors.Keywords["purchase"]...)

	var offers []ShopOffer
	for _, sl := range cat.UI.ShopSlots {
		txt, _ := eng.OCRText(img, contract.RectFromArray(sl.TextROI), contract.AnchorCenter, false)
		norm := vision.NormalizeText(txt)
		_, hitSoldOut := vision.ContainsAnyNormalized(txt, soldOutKWs)
		btnROI := contract.Rect{
			X: sl.PurchasePoint[0] - 50,
			Y: sl.PurchasePoint[1] - 16,
			W: 100,
			H: 32,
		}
		btnTxt, _ := eng.OCRText(img, btnROI, contract.AnchorCenter, false)
		_, hitBuy := vision.ContainsAnyNormalized(btnTxt, purchaseKWs)
		soldOut := hitSoldOut || norm == "" || !hitBuy
		price := readROIInt(eng, img, sl.PriceROI, 4)
		kind, itemID := matchCatalogShopItem(norm, sl.DefaultKind, cat)
		offers = append(offers, ShopOffer{
			SlotIndex: sl.SlotIndex,
			Kind:      kind,
			ItemID:    itemID,
			Price:     price,
			SoldOut:   soldOut,
		})
	}
	return offers, rerollCost, rc
}

func matchCatalogShopItem(normText, defaultKind string, cat *Catalog) (string, string) {
	for k, id := range cat.NameToInformant {
		if len(k) >= 2 && strings.Contains(normText, k) {
			return "informant", id
		}
	}
	for k, id := range cat.NameToDrink {
		if len(k) >= 2 && strings.Contains(normText, k) {
			return "drink", id
		}
	}
	for k, id := range cat.NameToWaxSeal {
		if len(k) >= 2 && strings.Contains(normText, k) {
			return "wax_seal", id
		}
	}
	return defaultKind, ""
}

func parseRankText(eng *vision.Engine, img *image.RGBA, roi contract.Rect) int {
	txt, _ := eng.OCRText(img, roi, contract.AnchorCenter, true)
	up := strings.ToUpper(strings.TrimSpace(txt))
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
	return 8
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
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			chroma := max(r, g, bl) - min(r, g, bl)
			luma := (r + g + bl) / 3
			if chroma > 22 && luma < 230 {
				sumR += float64(r)
				sumG += float64(g)
				sumB += float64(bl)
				cnt++
			}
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
	roi := contract.Rect{X: x0 + 6, Y: liftY[0], W: max(w-12, 8), H: max(liftY[1]-liftY[0], 6)}
	return countBrightWhitePixels(img, roi, whiteMin) >= 18
}

func countBrightWhitePixels(img *image.RGBA, roi contract.Rect, whiteMin uint8) int {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	var cnt int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if img.Pix[p] >= whiteMin && img.Pix[p+1] >= whiteMin && img.Pix[p+2] >= whiteMin {
				cnt++
			}
		}
	}
	return cnt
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
	mu        sync.Mutex
	hasCache  bool
	lastFP    [576]uint8
	lastState GameState
	lastAt    time.Time
}

func NewStateClassifierRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *StateClassifierRecognition {
	return &StateClassifierRecognition{cfg: cfg, paths: paths, diag: diag}
}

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
	var st GameState
	r.mu.Lock()
	if r.hasCache && now.Sub(r.lastAt) < 800*time.Millisecond && vision.FingerprintL1(fp, r.lastFP) <= 2.0 {
		st = r.lastState
		r.mu.Unlock()
	} else {
		r.mu.Unlock()
		eng := vision.NewEngine(sess, r.paths.ActiveLocale())
		st = ClassifyFrameState(eng, frame, cat)
		r.mu.Lock()
		r.hasCache = true
		r.lastFP = fp
		r.lastState = st
		r.lastAt = now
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

// ShopReaderRecognition implements SGShopReader CustomRecognition.
type ShopReaderRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

func NewShopReaderRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *ShopReaderRecognition {
	return &ShopReaderRecognition{cfg: cfg, paths: paths, diag: diag}
}

func (r *ShopReaderRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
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
	offers, rerollCost, rc := ReadShopOffers(eng, frame, cat)
	type shopDetail struct {
		Offers     []ShopOffer `json:"offers"`
		RerollCost int         `json:"reroll_cost"`
		Context    RunContext  `json:"context"`
	}
	detailBytes, err := json.Marshal(shopDetail{Offers: offers, RerollCost: rerollCost, Context: rc})
	if err != nil {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{0, 0, frame.Bounds().Dx(), frame.Bounds().Dy()},
		Detail: string(detailBytes),
	}, len(offers) > 0
}
