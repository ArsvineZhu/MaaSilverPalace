package scarletgambit

import (
	"encoding/json"
	"image"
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

var rePurchasePrice = regexp.MustCompile(`(\d{1,2})\s*[\|｜]?\s*(?:购买|purchase)`)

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

// PlanShopStep evaluates shop offers with build-synergy scoring, edition bonuses,
// early-board establishment, and interest-cap protection.
func PlanShopStep(offers []ShopOffer, rerollCost, rerollsDone int, rc RunContext, cat *Catalog) ShopDecision {
	finalShop := rc.TotalRounds > 0 && rc.RoundNum >= rc.TotalRounds-1
	noInterest := rc.CharacterID == "04_bentham" || finalShop
	buyThreshold := 19.0
	if noInterest {
		buyThreshold = 14.0
	} else if len(rc.Informants) < 2 && rc.RoundNum <= 3 {
		buyThreshold = 16.0
	}

	maxInfs, maxSeals := 5, 2
	if ch, ok := cat.Characters[rc.CharacterID]; ok {
		maxInfs += ch.MaxInformantsDelta
		maxSeals += ch.MaxWaxSealsDelta
	}
	bp := analyzeBuildProfile(rc, cat)

	bestSlot, bestSell, bestNet := -1, -1, -1e9
	for _, off := range offers {
		net, sellIdx, ok := scoreShopOfferWithUpgrade(off, maxInfs, maxSeals, noInterest, bp, rc, cat)
		effThresh := buyThreshold
		if off.Kind == "informant" && !noInterest && rc.RoundNum < max(rc.TotalRounds-2, 4) {
			if len(rc.Informants) >= maxInfs-1 {
				// Reserve the last open informant slot for high-impact carries (xIntegrity, scaling, editions).
				effThresh = 36.0
			} else if len(rc.Informants) >= maxInfs-2 {
				effThresh = 26.0
			}
		}
		if ok && net >= effThresh && net > bestNet {
			bestNet = net
			bestSlot = off.SlotIndex
			bestSell = sellIdx
		}
	}
	if bestSlot >= 0 {
		return ShopDecision{BuySlotIndex: bestSlot, SellInformantIndex: bestSell, Score: bestNet}
	}
	return ShopDecision{
		BuySlotIndex:       -1,
		SellInformantIndex: -1,
		Reroll:             shouldRerollShop(rerollCost, rerollsDone, noInterest, finalShop, rc, maxInfs),
	}
}

func ownedInformantValue(inf ActiveInformant, bp buildProfile, rc RunContext, cat *Catalog) float64 {
	val := 48.0
	if spec, ok := cat.Informants[inf.ID]; ok {
		if spec.ShopBasePower > 0 {
			val = spec.ShopBasePower
		}
		for _, tag := range spec.Tags {
			if tag == "x_integrity" {
				val += 18.0
			} else if bp.tags[tag] > 1 && tag != "chips" && tag != "integrity" && tag != "on_card" && tag != "utility" {
				val += 8.0
			}
		}
	}
	val += editionBonusPower(inf.Edition)
	val += inf.AccChips*0.25 + inf.AccIntegrity*1.5
	if inf.AccXIntegrity > 1.0 {
		val += (inf.AccXIntegrity - 1.0) * 80.0
	}
	_ = rc
	return val
}

func weakestReplaceableInformant(bp buildProfile, rc RunContext, cat *Catalog) (int, float64) {
	weakIdx := -1
	weakVal := 1e9
	for i, inf := range rc.Informants {
		if inf.Fated {
			continue
		}
		v := ownedInformantValue(inf, bp, rc, cat)
		if v < weakVal {
			weakVal = v
			weakIdx = i
		}
	}
	return weakIdx, weakVal
}

func scoreShopOfferWithUpgrade(off ShopOffer, maxInfs, maxSeals int, noInterest bool, bp buildProfile, rc RunContext, cat *Catalog) (float64, int, bool) {
	if off.Kind == "informant" && len(rc.Informants) >= maxInfs && !off.SoldOut && !rc.HasInformant(off.ItemID) && off.Price >= 0 && off.Price <= rc.InsiderInfo+2 {
		weakIdx, weakVal := weakestReplaceableInformant(bp, rc, cat)
		if weakIdx >= 0 {
			// Evaluate offer as if the weak slot were open; require a clear >= +24 power upgrade.
			simRC := rc
			simRC.Informants = append(slices.Clone(rc.Informants[:weakIdx]), rc.Informants[weakIdx+1:]...)
			simRC.InsiderInfo += 2 // typical sell refund
			if off.Price <= simRC.InsiderInfo {
				net, ok := scoreShopOffer(off, maxInfs, maxSeals, noInterest, bp, simRC, cat)
				candPower := 48.0 + editionBonusPower(off.Edition)
				if spec, has := cat.Informants[off.ItemID]; has && spec.ShopBasePower > 0 {
					candPower = spec.ShopBasePower + editionBonusPower(off.Edition)
					if slices.Contains(spec.Tags, "x_integrity") {
						candPower += 18.0
					}
				}
				if ok && candPower >= weakVal+24.0 {
					return net, weakIdx, true
				}
			}
		}
		return 0, -1, false
	}
	net, ok := scoreShopOffer(off, maxInfs, maxSeals, noInterest, bp, rc, cat)
	return net, -1, ok
}

func editionBonusPower(ed EditionID) float64 {
	switch ed {
	case EditionFear:
		return 16.0
	case EditionCunning:
		return 24.0
	case EditionDelight:
		return 42.0
	default:
		return 0.0
	}
}

func scoreShopOffer(off ShopOffer, maxInfs, maxSeals int, noInterest bool, bp buildProfile, rc RunContext, cat *Catalog) (float64, bool) {
	if off.SoldOut || off.Price > rc.InsiderInfo || off.Price < 0 {
		return 0, false
	}
	var power, priceWeight float64
	var ok bool
	switch off.Kind {
	case "informant":
		power, priceWeight, ok = scoreInformantOffer(off, maxInfs, bp, rc, cat)
	case "drink":
		power, priceWeight, ok = scoreDrinkOffer(off, bp, rc, cat)
	case "wax_seal":
		power, priceWeight, ok = scoreWaxSealOffer(off, maxSeals, bp, rc, cat)
	default:
		return 0, false
	}
	if !ok {
		return 0, false
	}
	return power - float64(off.Price)*priceWeight - shopInterestPenalty(off, noInterest, rc), true
}

func scoreInformantOffer(off ShopOffer, maxInfs int, bp buildProfile, rc RunContext, cat *Catalog) (float64, float64, bool) {
	if len(rc.Informants) >= maxInfs || rc.HasInformant(off.ItemID) {
		return 0, 0, false
	}
	power := 48.0
	if spec, ok := cat.Informants[off.ItemID]; ok {
		if spec.ShopBasePower > 0 {
			power = spec.ShopBasePower
		}
		power += informantSynergyBonus(spec, bp, rc)
	}
	power += editionBonusPower(off.Edition)
	if off.Fated && power < 52.0 {
		power -= 10.0
	}
	return power, 2.0, true
}

func informantSynergyBonus(spec InformantSpec, bp buildProfile, rc RunContext) float64 {
	bonus := 0.0
	if bp.tags["no_face"] > 0 && slices.Contains(spec.Tags, "face_cards") && !rc.HasInformant("ensemble_cast") {
		bonus -= 35.0
	}
	for _, tag := range spec.Tags {
		if bp.tags[tag] > 0 && tag != "chips" && tag != "integrity" && tag != "on_card" && tag != "utility" {
			bonus += 12.0
		}
	}
	if slices.Contains(spec.Tags, "x_integrity") && (bp.hasIntegrity || bp.hasChips) {
		bonus += 18.0
	}
	if slices.Contains(spec.Tags, "chips") && !bp.hasChips && bp.hasIntegrity {
		bonus += 12.0
	}
	if slices.Contains(spec.Tags, "integrity") && !bp.hasIntegrity {
		bonus += 10.0
	}
	if slices.Contains(spec.Tags, "retrigger") && (bp.tags["on_card"] > 0 || bp.tags["odd_ranks"] > 0 || bp.tags["even_ranks"] > 0 || bp.tags["face_cards"] > 0) {
		bonus += 14.0
	}
	if slices.Contains(spec.Tags, "scaling") {
		if rc.RoundNum <= 4 {
			bonus += 10.0
		} else if rc.TotalRounds > 0 && rc.RoundNum >= rc.TotalRounds-2 {
			bonus -= 12.0
		}
	}
	return bonus
}

func scoreDrinkOffer(off ShopOffer, bp buildProfile, rc RunContext, cat *Catalog) (float64, float64, bool) {
	power := 22.0
	if spec, ok := cat.Drinks[off.ItemID]; ok {
		if spec.ShopBasePower > 0 {
			power = spec.ShopBasePower
		}
		power += bp.favoredHands[spec.TargetHandType]
		if rc.HasInformant("credibility_crown") {
			power += 14.0
		}
		if len(rc.Informants) == 0 && rc.InsiderInfo < 12 {
			power -= 10.0
		}
	}
	return power, 2.5, true
}

func scoreWaxSealOffer(off ShopOffer, maxSeals int, bp buildProfile, rc RunContext, cat *Catalog) (float64, float64, bool) {
	if len(rc.WaxSeals) >= maxSeals {
		return 0, 0, false
	}
	power := 22.0
	if spec, ok := cat.WaxSeals[off.ItemID]; ok {
		if spec.ShopBasePower > 0 {
			power = spec.ShopBasePower
		}
		if spec.EffectKind == "gain_insider_info" {
			if rc.InsiderInfo-off.Price >= 12 {
				power = max(power, 54.0)
			} else {
				power = 18.0
			}
		}
		if spec.EffectKind == "destroy_cards" && (rc.HasInformant("mole") || rc.HasInformant("assassin") || rc.HasInformant("bandit")) {
			power += 18.0
		}
		if spec.EffectKind == "change_suit" && bp.tags["flush"] > 0 {
			power += 14.0
		}
		if rc.HasInformant("wax_seal_collector") {
			power += 14.0
		}
	}
	return power, 2.6, true
}

func shopInterestPenalty(off ShopOffer, noInterest bool, rc RunContext) float64 {
	if noInterest {
		return 0.0
	}
	beforeCap := min(rc.InsiderInfo/5, 5)
	after := rc.InsiderInfo - off.Price
	afterCap := min(after/5, 5)
	penPerTier := 6.5
	if off.Kind == "informant" && len(rc.Informants) < 3 && rc.RoundNum <= 4 {
		penPerTier = 2.8
	}
	pen := float64(max(beforeCap-afterCap, 0)) * penPerTier
	if rc.InsiderInfo >= 25 && after < 25 && penPerTier > 4.0 {
		pen += 3.0
	}
	return pen
}

func shouldRerollShop(rerollCost, rerollsDone int, noInterest, finalShop bool, rc RunContext, maxInfs int) bool {
	afterReroll := rc.InsiderInfo - max(rerollCost, 0)
	switch {
	case noInterest && afterReroll >= 5 && rerollCost <= 6 && rerollsDone < 3:
		return true
	case afterReroll >= 25 && rerollCost <= 6 && rerollsDone < 2:
		return true
	case finalShop && afterReroll >= 4 && rerollsDone < 2:
		return true
	case len(rc.Informants) < min(2, maxInfs) && rc.RoundNum >= 2 && afterReroll >= 6 && rerollCost <= 5 && rerollsDone < 1:
		return true
	case len(rc.Informants) < maxInfs && rc.RoundNum >= 5 && afterReroll >= 18 && rerollCost <= 5 && rerollsDone < 1:
		return true
	default:
		return false
	}
}

// ShopAction implements SGShopAction CustomAction using an in-place bounded loop
// to complete all buys and rerolls in a single shop visit without bouncing through SGStateClassifier.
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

func (a *ShopAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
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
		img, capErr := sess.Capture()
		if capErr != nil {
			return false
		}
		offers, rerollCost, insiderInfo := ReadShopOffers(eng, img, cat)
		for i := range offers {
			if a.tracker.IsShopSlotBlocked(offers[i].SlotIndex) {
				offers[i].SoldOut = true
			}
		}
		_, _, rerolls := a.tracker.Snapshot()
		rc := a.tracker.BuildShopContext(insiderInfo, cat)
		dec := PlanShopStep(offers, rerollCost, rerolls, rc, cat)

		if dec.BuySlotIndex >= 0 && dec.BuySlotIndex < len(cat.UI.ShopSlots) {
			if dec.SellInformantIndex >= 0 && dec.SellInformantIndex < len(cat.UI.InformantSlots.Shop) {
				slotXY := cat.UI.InformantSlots.Shop[dec.SellInformantIndex]
				_ = a.bus.ClickRef(sess, slotXY[0], slotXY[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(280 * time.Millisecond)
				// "出售" label sits ~116px right of the informant card center (verified in sg_15_informant_popup.png).
				_ = a.bus.ClickRef(sess, slotXY[0]+116, slotXY[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(360 * time.Millisecond)
				sold := false
				if sellImg, sErr := sess.Capture(); sErr == nil {
					afterSellInfo := readROIInt(eng, sellImg, cat.UI.ROIs["shop_insider_info"], insiderInfo)
					if afterSellInfo > insiderInfo {
						sold = true
						insiderInfo = afterSellInfo
					}
				}
				if !sold {
					// Do not desync tracker if sell did not register; blacklist this buy slot for this shop visit.
					a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo)
					a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo)
					continue
				}
				a.tracker.RemoveInformantAt(dec.SellInformantIndex)
			}
			if a.tracker.RecordShopBuyAttempt(dec.BuySlotIndex, insiderInfo) {
				bought := offers[dec.BuySlotIndex]
				pt := cat.UI.ShopSlots[dec.BuySlotIndex].PurchasePoint
				_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(360 * time.Millisecond)
				// Confirm purchase succeeded (coin balance decreased or slot cleared) before recording.
				if afterImg, aErr := sess.Capture(); aErr == nil {
					afterInfo := readROIInt(eng, afterImg, cat.UI.ROIs["shop_insider_info"], insiderInfo)
					if afterInfo < insiderInfo || bought.Price == 0 {
						a.tracker.RecordShopPurchase(bought, cat)
					}
				}
				continue
			}
		}
		if dec.Reroll {
			if xy, ok := cat.UI.Buttons["shop_reroll"]; ok {
				a.tracker.IncrementReroll()
				a.tracker.ResetShopRerolls() // clear per-slot blacklist for fresh rolled items
				// Keep reroll counter accurate after clearing slot blacklist.
				for range rerolls + 1 {
					a.tracker.IncrementReroll()
				}
				_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(420 * time.Millisecond)
				continue
			}
		}
		break
	}

	if xy, ok := cat.UI.Buttons["shop_next_round"]; ok {
		a.tracker.ResetShopRerolls()
		_ = sess.SleepInterruptible(200 * time.Millisecond)
		_ = a.bus.ClickRef(sess, xy[0], xy[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
	}
	return true
}

// ReadShopOffers parses all 4 shop slots using a single OCR call per slot (extracting name,
// edition, fated tag, sold-out status, and purchase price together), cutting shop OCRs in half.
func ReadShopOffers(eng *vision.Engine, img *image.RGBA, cat *Catalog) ([]ShopOffer, int, int) {
	insiderInfo := readROIInt(eng, img, cat.UI.ROIs["shop_insider_info"], 0)
	rerollCost := readROIInt(eng, img, cat.UI.ROIs["shop_reroll_cost"], 5)
	localeKey := string(eng.Locales().Active)
	anchors, ok := cat.UI.OCRAnchors[localeKey]
	if !ok {
		anchors = cat.UI.OCRAnchors["zh_cn"]
	}
	soldOutKWs := append([]string{"暂无道具", "noitemsyet", "soldout", "已售罄"}, anchors.Keywords["sold_out"]...)
	purchaseKWs := append([]string{"购买", "purchase"}, anchors.Keywords["purchase"]...)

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
		price := -1
		if m := rePurchasePrice.FindStringSubmatch(strings.ToLower(txt)); len(m) == 2 {
			if p, err := strconv.Atoi(m[1]); err == nil {
				price = p
			}
		}
		if !soldOut && price < 0 {
			price = readROIInt(eng, img, sl.PriceROI, 4)
		}
		kind, itemID := matchCatalogShopItem(norm, sl.DefaultKind, cat)
		edition := parseEditionFromText(txt)
		_, fated := vision.ContainsAnyNormalized(txt, []string{"宿命", "fated"})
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

func parseEditionFromText(txt string) EditionID {
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"愉悦", "怵悦", "delight"}); ok {
		return EditionDelight
	}
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"狡猾", "cunning"}); ok {
		return EditionCunning
	}
	if _, ok := vision.ContainsAnyNormalized(txt, []string{"恐惧", "fear"}); ok {
		return EditionFear
	}
	return EditionNone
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
