package scarletgambit

import (
	"encoding/json"
	"image"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var reTrailingPrice = regexp.MustCompile(`(\d{1,2})\s*[\|｜]?\s*$`)

type ShopOffer struct {
	SlotIndex int       `json:"slot_index"`
	Kind      string    `json:"kind"` // "informant" | "drink" | "wax_seal"
	ItemID    string    `json:"item_id"`
	Edition   EditionID `json:"edition,omitempty"`
	Fated     bool      `json:"fated,omitempty"`
	Price     int       `json:"price"`
	SoldOut   bool      `json:"sold_out"`
}

type ShopDecision struct {
	BuySlotIndex       int     `json:"buy_slot_index"`       // -1 if none
	SellInformantIndex int     `json:"sell_informant_index"` // -1 if none; sell before buying into full board
	Reroll             bool    `json:"reroll"`
	Score              float64 `json:"score"`
}

type buildProfile struct {
	hasChips     bool
	hasIntegrity bool
	hasXMult     bool
	tags         map[string]int
	favoredHands map[HandTypeID]float64
}

func analyzeBuildProfile(rc RunContext, cat *Catalog) buildProfile {
	bp := buildProfile{
		tags:         map[string]int{},
		favoredHands: map[HandTypeID]float64{},
	}
	if rc.CharacterID == "06_gratia" {
		bp.favoredHands[HandFlush] += 22.0
		bp.tags["flush"] += 2
		bp.tags["suit_moon"]++
		bp.tags["suit_feather"]++
	}
	if rc.CharacterID == "03_lorin" {
		bp.tags["no_face"] = 1
	}
	for _, inf := range rc.Informants {
		if inf.Edition == EditionFear {
			bp.hasChips = true
		}
		if inf.Edition == EditionCunning {
			bp.hasIntegrity = true
		}
		if inf.Edition == EditionDelight {
			bp.hasXMult = true
		}
		spec, ok := cat.Informants[inf.ID]
		if !ok {
			continue
		}
		for _, tag := range spec.Tags {
			bp.tags[tag]++
			switch tag {
			case "chips":
				bp.hasChips = true
			case "integrity":
				bp.hasIntegrity = true
			case "x_integrity":
				bp.hasXMult = true
			case "flush":
				bp.favoredHands[HandFlush] += 18.0
			case "straight":
				bp.favoredHands[HandStraight] += 18.0
			case "one_pair":
				bp.favoredHands[HandOnePair] += 18.0
			case "two_pair":
				bp.favoredHands[HandTwoPair] += 18.0
			case "three_of_a_kind":
				bp.favoredHands[HandThreeOfAKind] += 16.0
			}
		}
	}
	for ht, lv := range rc.HandLevels {
		if lv >= 2 {
			bp.favoredHands[ht] += float64(lv-1) * 5.0
		}
	}
	return bp
}

// PlanShopStep evaluates shop offers via the 6-round forward ValueShop simulation
// (supporting swaps on full boards, scaling projections, and interest-cap discipline).
func PlanShopStep(offers []ShopOffer, rerollCost, rerollsDone int, rc RunContext, cat *Catalog) ShopDecision {
	return planShopStepES(offers, rerollCost, rerollsDone, rc, cat)
}

// ShopAction implements SGShopAction CustomAction using a settled-frame bounded loop
// that waits through drink animations and coin deduction popups and syncs live slot counts.
type ShopAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewShopAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *ShopAction {
	return &ShopAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*ShopAction)(nil)

func (a *ShopAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	defer a.tracker.InvalidateStateCache()
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	scfg, _, _ := a.tracker.Snapshot()
	if scfg.DryRun {
		return true
	}
	cat, err := LoadCatalog(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())

	for range 8 {
		if sess.Stopping() {
			return false
		}
		img, ready := waitForShopReady(sess, eng, cat, 3600*time.Millisecond)
		if !ready || img == nil {
			return true
		}
		if occ, maxS := readShopInformantCount(eng, img, cat); maxS >= 4 {
			a.tracker.SyncShopSlots(occ, maxS)
		}
		offers, rerollCost, insiderInfo := ReadShopOffers(eng, img, cat)
		if settled, ok := readSettledShopCoins(sess, eng, img, cat); ok {
			insiderInfo = settled
		}
		for i := range offers {
			if a.tracker.IsShopSlotBlocked(offers[i].SlotIndex) {
				offers[i].SoldOut = true
			}
		}
		_, _, rerolls := a.tracker.Snapshot()
		rc := a.tracker.BuildShopContext(insiderInfo, cat)
		dec := PlanShopStep(offers, rerollCost, rerolls, rc, cat)

		if dec.BuySlotIndex >= 0 && dec.BuySlotIndex < len(cat.UI.ShopSlots) {
			if dec.SellInformantIndex >= 0 {
				if !a.sellInformantSlot(sess, eng, cat, dec.SellInformantIndex, max(rc.MaxInformants, 5), insiderInfo) {
					a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo)
					a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo)
					continue
				}
				if sImg, ok := waitForShopReady(sess, eng, cat, 1500*time.Millisecond); ok && sImg != nil {
					if settled, okC := readSettledShopCoins(sess, eng, sImg, cat); okC {
						insiderInfo = settled
					}
				}
			}
			if a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo) {
				bought := offers[dec.BuySlotIndex]
				pt := cat.UI.ShopSlots[dec.BuySlotIndex].PurchasePoint
				_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
				// Drinks trigger a ~2.8s full-screen upgrade animation; wait until shop UI returns.
				waitDur := 650 * time.Millisecond
				if bought.Kind == "drink" {
					waitDur = 1400 * time.Millisecond
				}
				_ = sess.SleepInterruptible(waitDur)
				afterImg, okReady := waitForShopReady(sess, eng, cat, 3800*time.Millisecond)
				if okReady && afterImg != nil {
					afterInfo, okCoins := readSettledShopCoins(sess, eng, afterImg, cat)
					if (okCoins && afterInfo < insiderInfo) || bought.Price == 0 {
						a.tracker.RecordShopPurchase(bought, cat)
					} else if bought.Kind == "drink" {
						// Verify slot turned into sold-out after drink animation even if coin OCR missed.
						postOffers, _, _ := ReadShopOffers(eng, afterImg, cat)
						if dec.BuySlotIndex < len(postOffers) && postOffers[dec.BuySlotIndex].SoldOut {
							a.tracker.RecordShopPurchase(bought, cat)
						}
					}
				}
				continue
			}
		}
		if dec.Reroll {
			if xy, ok := cat.UI.Buttons["shop_reroll"]; ok {
				a.tracker.ResetShopRerolls()
				for range rerolls + 1 {
					a.tracker.IncrementReroll()
				}
				_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
				continue
			}
		}
		break
	}

	if _, ok := waitForShopReady(sess, eng, cat, 2200*time.Millisecond); ok {
		if xy, hasBtn := cat.UI.Buttons["shop_next_round"]; hasBtn {
			a.tracker.ResetShopRerolls()
			_ = sess.SleepInterruptible(180 * time.Millisecond)
			_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
		}
	}
	return true
}

func (a *ShopAction) sellInformantSlot(sess *platform.Session, eng *vision.Engine, cat *Catalog, slotIdx, maxSlots, beforeCoins int) bool {
	slotXY := informantShopSlotXY(slotIdx, maxSlots)
	_ = a.bus.ClickRef(sess, slotXY[0], slotXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(320 * time.Millisecond)
	popImg, err := sess.Capture()
	if err != nil {
		return false
	}
	popROI := contract.Rect{X: slotXY[0] + 40, Y: max(slotXY[1]-45, 0), W: 165, H: 110}
	popTxt, _ := eng.OCRText(popImg, popROI, contract.AnchorCenter, false)
	if _, canSell := eng.HasTerm(popTxt, "scarletgambit.sell_btn"); !canSell {
		// Dismiss non-sellable (e.g. Fated) popup safely on empty top-right space.
		_ = a.bus.ClickRef(sess, 1130, 110, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(260 * time.Millisecond)
		return false
	}
	_ = a.bus.ClickRef(sess, slotXY[0]+116, slotXY[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(500 * time.Millisecond)
	afterImg, ok := waitForShopReady(sess, eng, cat, 1500*time.Millisecond)
	if !ok || afterImg == nil {
		return false
	}
	afterCoins, okCoins := readSettledShopCoins(sess, eng, afterImg, cat)
	if okCoins && afterCoins > beforeCoins {
		a.tracker.RemoveInformantAt(slotIdx)
		return true
	}
	return false
}

// informantShopSlotXY returns the exact 1280x720 shop center for informant slot i,
// switching between standard 5-slot stride (43.25px) and compressed 6-slot Alf stride (36.1px).
func informantShopSlotXY(idx, maxSlots int) [2]int {
	if maxSlots >= 6 {
		ys := [6]int{185, 221, 257, 294, 330, 366}
		return [2]int{226, ys[clamp(idx, 0, 5)]}
	}
	ys := [5]int{185, 228, 272, 315, 358}
	return [2]int{226, ys[clamp(idx, 0, 4)]}
}

func waitForShopReady(sess *platform.Session, eng *vision.Engine, cat *Catalog, timeout time.Duration) (*image.RGBA, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if sess.Stopping() {
			return nil, false
		}
		img, err := sess.Capture()
		if err != nil {
			return nil, false
		}
		if isShopScreenVisible(eng, img, cat) {
			return img, true
		}
		if time.Now().After(deadline) {
			return img, false
		}
		if err := sess.SleepInterruptible(240 * time.Millisecond); err != nil {
			return nil, false
		}
	}
}

func isShopScreenVisible(eng *vision.Engine, img *image.RGBA, cat *Catalog) bool {
	if hdr, ok := cat.UI.ROIs["shop_header"]; ok {
		if txt, err := eng.OCRText(img, contract.RectFromArray(hdr), contract.AnchorCenter, false); err == nil {
			if _, hit := eng.HasTerm(txt, "scarletgambit.shop_title"); hit {
				return true
			}
		}
	}
	if bar, ok := cat.UI.ROIs["state_bottom_bar"]; ok {
		if txt, err := eng.OCRText(img, contract.RectFromArray(bar), contract.AnchorCenter, false); err == nil {
			if _, hit := eng.HasTerm(txt, "scarletgambit.next_round"); hit {
				return true
			}
		}
	}
	return false
}

// readSettledShopCoins ignores negative floating deduction animations ("-4", "-9")
// and waits briefly until a clean non-negative coin balance is visible.
func readSettledShopCoins(sess *platform.Session, eng *vision.Engine, firstImg *image.RGBA, cat *Catalog) (int, bool) {
	roi, ok := cat.UI.ROIs["shop_insider_info"]
	if !ok {
		return 0, false
	}
	tryRead := func(im *image.RGBA) (int, bool) {
		txt, err := eng.OCRText(im, contract.RectFromArray(roi), contract.AnchorCenter, false)
		if err != nil {
			return 0, false
		}
		clean := strings.TrimSpace(txt)
		if clean == "" || strings.ContainsAny(clean, "-−–+") {
			return 0, false
		}
		m := reFirstInt.FindString(clean)
		if m == "" {
			return 0, false
		}
		v, pErr := strconv.Atoi(m)
		if pErr != nil || v < 0 || v > 500 {
			return 0, false
		}
		return v, true
	}

	if v, good := tryRead(firstImg); good {
		return v, true
	}
	for range 5 {
		if sess.Stopping() {
			return 0, false
		}
		if err := sess.SleepInterruptible(220 * time.Millisecond); err != nil {
			return 0, false
		}
		im, err := sess.Capture()
		if err != nil {
			return 0, false
		}
		if v, good := tryRead(im); good {
			return v, true
		}
	}
	return 0, false
}

func readShopInformantCount(eng *vision.Engine, img *image.RGBA, cat *Catalog) (int, int) {
	roi, ok := cat.UI.ROIs["shop_informants_count"]
	if !ok {
		return 0, 0
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false)
	if err != nil {
		return 0, 0
	}
	if m := reRoundPair.FindStringSubmatch(txt); len(m) == 3 {
		cur, e1 := strconv.Atoi(m[1])
		tot, e2 := strconv.Atoi(m[2])
		if e1 == nil && e2 == nil && cur >= 0 && tot >= 4 && tot <= 9 {
			return cur, tot
		}
	}
	return 0, 0
}

// ReadShopOffers parses all 4 shop slots using a single OCR call per slot plus
// description-disambiguated catalog matching (preventing homograph misreads).
func ReadShopOffers(eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]ShopOffer, int, int) {
	insiderInfo := readNonNegROIInt(eng, img, cat.UI.ROIs["shop_insider_info"], 0)
	rerollCost := readNonNegROIInt(eng, img, cat.UI.ROIs["shop_reroll_cost"], 5)
	anchors := selectOCRAnchors(eng, cat)
	soldOutKWs := append(slices.Clone(eng.TermList("scarletgambit.sold_out")), anchors.Keywords["sold_out"]...)
	purchaseKWs := append(slices.Clone(eng.TermList("scarletgambit.purchase")), anchors.Keywords["purchase"]...)

	offers := make([]ShopOffer, 0, len(cat.UI.ShopSlots))
	for _, sl := range cat.UI.ShopSlots {
		txt, _ := eng.OCRText(img, contract.RectFromArray(sl.TextROI), contract.AnchorCenter, false)
		norm := vision.NormalizeText(txt)
		_, hitSoldOut := vision.ContainsAnyNormalized(txt, soldOutKWs)
		_, hitBuy := vision.ContainsAnyNormalized(txt, purchaseKWs)
		soldOut := hitSoldOut || norm == ""
		if !soldOut && !hitBuy {
			btnROI := contract.Rect{
				X: sl.PurchasePoint[0] - 50,
				Y: sl.PurchasePoint[1] - 16,
				W: 100,
				H: 32,
			}
			btnTxt, _ := eng.OCRText(img, btnROI, contract.AnchorCenter, false)
			_, hitBuy = vision.ContainsAnyNormalized(btnTxt, purchaseKWs)
			if !hitBuy {
				soldOut = true
			}
		}
		price := extractPurchasePrice(txt, purchaseKWs)
		if !soldOut && price < 0 {
			price = readNonNegROIInt(eng, img, sl.PriceROI, 4)
		}
		kind, itemID := matchShopItemByDesc(txt, sl.DefaultKind, cat)
		edition := parseEditionFromText(txt)
		_, fated := eng.HasTerm(txt, "scarletgambit.fated")
		offers = append(offers, ShopOffer{
			SlotIndex: sl.SlotIndex,
			Kind:      kind,
			ItemID:    itemID,
			Edition:   edition,
			Fated:     fated,
			Price:     max(price, 0),
			SoldOut:   soldOut,
		})
	}
	return offers, rerollCost, insiderInfo
}

func readNonNegROIInt(eng *vision.Engine, img *image.RGBA, roi [4]int, fallback int) int {
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), contract.AnchorCenter, false)
	if err != nil {
		return fallback
	}
	if strings.ContainsAny(txt, "-−–") {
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

func extractPurchasePrice(txt string, purchaseKWs []string) int {
	lower := strings.ToLower(txt)
	for _, kw := range purchaseKWs {
		nkw := strings.ToLower(strings.TrimSpace(kw))
		if nkw == "" {
			continue
		}
		idx := strings.Index(lower, nkw)
		if idx <= 0 {
			continue
		}
		if m := reTrailingPrice.FindStringSubmatch(lower[:idx]); len(m) == 2 {
			if p, err := strconv.Atoi(m[1]); err == nil {
				return p
			}
		}
	}
	return -1
}

func parseEditionFromText(txt string) EditionID {
	if _, ok := vision.ContainsAnyNormalized(txt, platform.AllLocaleTerms("scarletgambit.edition.delight")); ok {
		return EditionDelight
	}
	if _, ok := vision.ContainsAnyNormalized(txt, platform.AllLocaleTerms("scarletgambit.edition.cunning")); ok {
		return EditionCunning
	}
	if _, ok := vision.ContainsAnyNormalized(txt, platform.AllLocaleTerms("scarletgambit.edition.fear")); ok {
		return EditionFear
	}
	return EditionNone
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

var _ maa.CustomRecognitionRunner = (*ShopReaderRecognition)(nil)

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
	offers, rerollCost, insiderInfo := ReadShopOffers(eng, frame, cat)
	type shopDetail struct {
		Offers     []ShopOffer `json:"offers"`
		RerollCost int         `json:"reroll_cost"`
		Context    RunContext  `json:"context"`
	}
	detailBytes, err := json.Marshal(shopDetail{
		Offers:     offers,
		RerollCost: rerollCost,
		Context:    RunContext{InsiderInfo: insiderInfo},
	})
	if err != nil {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{0, 0, frame.Bounds().Dx(), frame.Bounds().Dy()},
		Detail: string(detailBytes),
	}, len(offers) > 0
}

// matchShopItemByDesc identifies shop items via title hits disambiguated by description overlap (MIT name_check.py pattern).
func matchShopItemByDesc(rawText, defaultKind string, cat *Catalog) (string, string) {
	cleaned := rawText
	correctionsByLocale := platform.OCRCorrections()
	for _, loc := range slices.Sorted(maps.Keys(correctionsByLocale)) {
		pairs := correctionsByLocale[loc]
		for _, from := range slices.Sorted(maps.Keys(pairs)) {
			cleaned = strings.ReplaceAll(cleaned, from, pairs[from])
		}
	}
	norm := vision.NormalizeText(cleaned)
	if norm == "" {
		return defaultKind, ""
	}
	var infHits []string
	seenInf := map[string]bool{}
	for k, id := range cat.NameToInformant {
		if len(k) >= 2 && strings.Contains(norm, k) && !seenInf[id] {
			seenInf[id] = true
			infHits = append(infHits, id)
		}
	}
	if len(infHits) > 0 {
		cands := slices.Clone(infHits)
		for _, id := range infHits {
			for loc, name := range cat.Informants[id].Names {
				if name == "" {
					continue
				}
				for otherID, otherSpec := range cat.Informants {
					if !seenInf[otherID] && otherSpec.Names[loc] != "" && runeEditDist(name, otherSpec.Names[loc]) <= 1 {
						seenInf[otherID] = true
						cands = append(cands, otherID)
					}
				}
			}
		}
		bestID, bestSim := infHits[0], -1.0
		for _, id := range cands {
			if sim := bestDescOverlap(norm, cat.Informants[id].Descriptions); sim > bestSim {
				bestSim, bestID = sim, id
			}
		}
		return "informant", bestID
	}
	for k, id := range cat.NameToDrink {
		if len(k) >= 2 && strings.Contains(norm, k) {
			return "drink", id
		}
	}
	for k, id := range cat.NameToWaxSeal {
		if len(k) >= 2 && strings.Contains(norm, k) {
			return "wax_seal", id
		}
	}
	bestID, bestSim := "", 0.0
	for id, spec := range cat.Informants {
		if sim := bestDescOverlap(norm, spec.Descriptions); sim > bestSim {
			bestSim, bestID = sim, id
		}
	}
	if bestID != "" && bestSim >= 0.72 {
		return "informant", bestID
	}
	return defaultKind, ""
}

func bestDescOverlap(normOCR string, descs map[string]string) float64 {
	best := 0.0
	for _, d := range descs {
		if nd := vision.NormalizeText(d); nd != "" {
			if sim := bigramContainment(nd, normOCR); sim > best {
				best = sim
			}
		}
	}
	return best
}

func bigramContainment(ref, hay string) float64 {
	rr := []rune(ref)
	if len(rr) < 2 {
		return 0
	}
	hits := 0
	for i := 0; i+1 < len(rr); i++ {
		if strings.Contains(hay, string(rr[i:i+2])) {
			hits++
		}
	}
	return float64(hits) / float64(len(rr)-1)
}

func runeEditDist(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev, cur := make([]int, len(rb)+1), make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, ca := range ra {
		cur[0] = i + 1
		for j, cb := range rb {
			cost := 1
			if ca == cb {
				cost = 0
			}
			cur[j+1] = min(cur[j]+1, min(prev[j+1]+1, prev[j]+cost))
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}
