package tradeport

import (
	"cmp"
	"encoding/json"
	"image"
	"slices"
	"strings"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// ExchangeAction 实现 TradePortBuy_Exchange CustomAction：
// 参考 MAA 信用商店设计，按「黑名单 > 优先购买 > 允许类别」与中英别名排序，
// 每购入一项后重新扫格以应对售罄移位，并在双重预算内自动调节购买数量与检查锁定态。
type ExchangeAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewExchangeAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ExchangeAction {
	return &ExchangeAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*ExchangeAction)(nil)

func decodeRunParams(sess *platform.Session, lay Layout, arg *maa.CustomActionArg) RunParams {
	p := DefaultParams(lay)
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("TradePortBuy_Run"); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
				_ = json.Unmarshal(wrapper.Attach, &p)
			}
		}
		_ = sess.DecodeActionParams(arg, &p)
	}
	return p
}

func (a *ExchangeAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("tradeport", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	p := decodeRunParams(sess, lay, arg)
	if p.DryRun {
		return true
	}

	rawBuyFirst := ParseKeywordList(p.BuyFirst)
	buyFirstGroups := make([][]string, 0, len(rawBuyFirst))
	for _, kw := range rawBuyFirst {
		if grp := ExpandKeywordWithAliases(kw, lay.ItemAliases); len(grp) > 0 {
			buyFirstGroups = append(buyFirstGroups, grp)
		}
	}
	blacklist := ExpandKeywordListWithAliases(ParseKeywordList(p.Blacklist), lay.ItemAliases)
	cats := ResolveEnabledCategories(p)
	allowedKeywords := CollectWhitelistKeywords(lay, cats)
	if len(buyFirstGroups) == 0 && len(allowedKeywords) == 0 {
		a.diag.Emit("tradeport", "no_rules_enabled", nil)
		return true
	}

	tabs := ResolveTabs(lay, cats, buyFirstGroups)
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	if a.abortIfPaidRedline(sess, eng, nil, lay, "paid_guard_header", "paid_guard_currency") {
		return true
	}

	maxBuys := max(lay.MaxBuysPerRun, 12)
	spentSoFar, boughtCount := 0, 0
	for i, tab := range tabs {
		if sess.Stopping() || boughtCount >= maxBuys {
			break
		}
		if p.MaxSpend > 0 && spentSoFar >= p.MaxSpend {
			a.diag.Emit("tradeport", "max_spend_reached", map[string]any{"spent": spentSoFar, "max_spend": p.MaxSpend})
			break
		}
		if i > 0 || tab != "materials" {
			if pt, ok := lay.Tabs[tab]; ok {
				_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
				_ = sess.SleepInterruptible(time.Duration(lay.TimingMS("tab_settle", 800)) * time.Millisecond)
			}
		}
		spent, bought, aborted := a.processTab(sess, eng, lay, tab, p, buyFirstGroups, allowedKeywords, blacklist, spentSoFar, boughtCount, maxBuys)
		spentSoFar, boughtCount = spent, bought
		if aborted {
			break
		}
	}
	a.diag.Emit("tradeport", "exchange_finished", map[string]any{
		"bought_count": boughtCount,
		"spent_total":  spentSoFar,
		"min_reserve":  p.MinSilverReserve,
		"max_spend":    p.MaxSpend,
	})
	return true
}

func (a *ExchangeAction) abortIfPaidRedline(sess *platform.Session, eng *vision.Engine, img *image.RGBA, lay Layout, roiKeys ...string) bool {
	if img == nil {
		var err error
		img, err = sess.Capture()
		if err != nil || img == nil {
			return false
		}
	}
	redline := lay.Keywords("paid_redline")
	for _, key := range roiKeys {
		arr, ok := lay.ROIs[key]
		if !ok {
			continue
		}
		txt, _ := eng.OCRText(img, contract.RectFromArray(arr), contract.AnchorCenter, false)
		if kw, hit := vision.ContainsAnyNormalized(txt, redline); hit {
			a.diag.Emit("tradeport", "paid_redline_blocked", map[string]any{"keyword": kw, "roi": key})
			_ = a.bus.TapKey(sess, 27, 60)
			return true
		}
	}
	return false
}

type rankedCard struct {
	card ShopCard
	rank int
}

func cardSignature(cards []ShopCard) string {
	names := make([]string, 0, len(cards))
	for _, c := range cards {
		names = append(names, vision.NormalizeText(c.Name))
	}
	slices.Sort(names)
	return strings.Join(names, "|")
}

func (a *ExchangeAction) processTab(
	sess *platform.Session,
	eng *vision.Engine,
	lay Layout,
	tab string,
	p RunParams,
	buyFirstGroups [][]string,
	allowedKeywords, blacklist []string,
	spentSoFar, boughtCount, maxBuys int,
) (int, int, bool) {
	maxScrolls := 0
	if tab == "materials" {
		maxScrolls = 3
	}
	gridROI := lay.ROIs["grid_roi"]
	if gridROI[2] <= 0 {
		gridROI = [4]int{35, 130, 1210, 560}
	}
	skippedNames := map[string]bool{}
	prevSig := ""

	for scroll := 0; scroll <= maxScrolls; scroll++ {
		if boughtCount >= maxBuys || (p.MaxSpend > 0 && spentSoFar >= p.MaxSpend) {
			return spentSoFar, boughtCount, true
		}
		if scroll > 0 {
			_ = a.bus.DragRef(sess, 640, 560, 640, 190, contract.AnchorCenter, 500*time.Millisecond, 0, false)
			_ = sess.SleepInterruptible(550 * time.Millisecond)
		}
		scrollSig := ""
		for !sess.Stopping() && boughtCount < maxBuys && (p.MaxSpend <= 0 || spentSoFar < p.MaxSpend) {
			img, err := sess.Capture()
			if err != nil || img == nil {
				return spentSoFar, boughtCount, true
			}
			balanceText, balanceErr := eng.OCRText(img, contract.RectFromArray(lay.ROIs["silver_balance"]), contract.AnchorRight, false)
			balance, balanceOK := ParsePositiveInt(balanceText)
			if balanceErr != nil || !balanceOK {
				a.diag.Emit("tradeport", "balance_unreadable", map[string]any{"tab": tab})
				return spentSoFar, boughtCount, true
			}
			if balance <= max(p.MinSilverReserve, 0) {
				a.diag.Emit("tradeport", "reserve_reached", map[string]any{
					"balance": balance, "reserve": p.MinSilverReserve, "spent": spentSoFar,
				})
				return spentSoFar, boughtCount, true
			}
			lines, err := eng.OCR(img, contract.RectFromArray(gridROI), contract.AnchorCenter, false)
			if err != nil {
				a.diag.Emit("tradeport", "grid_ocr_failed", map[string]any{"tab": tab, "scroll": scroll, "err": err.Error()})
				break
			}
			cards := GroupShopCards(tab, lines, lay)
			scrollSig = cardSignature(cards)
			var ranked []rankedCard
			activeCount := 0
			for _, c := range cards {
				if c.SoldOut || c.Locked {
					continue
				}
				activeCount++
				if skippedNames[vision.NormalizeText(c.Name)] {
					continue
				}
				if rank, ok := ItemPriorityWithAliases(c.Name, buyFirstGroups, allowedKeywords, blacklist); ok {
					ranked = append(ranked, rankedCard{card: c, rank: rank})
				}
			}
			a.diag.Emit("tradeport", "tab_candidates", map[string]any{
				"tab":        tab,
				"scroll":     scroll,
				"total":      len(cards),
				"active":     activeCount,
				"candidates": len(ranked),
			})
			if len(ranked) == 0 {
				if activeCount == 0 && scroll < maxScrolls {
					break
				}
				break
			}
			slices.SortFunc(ranked, func(x, y rankedCard) int {
				if x.rank != y.rank {
					return cmp.Compare(x.rank, y.rank)
				}
				if x.card.Price > 0 && y.card.Price > 0 && x.card.Price != y.card.Price {
					return cmp.Compare(x.card.Price, y.card.Price)
				}
				if x.card.Row != y.card.Row {
					return cmp.Compare(x.card.Row, y.card.Row)
				}
				return cmp.Compare(x.card.Col, y.card.Col)
			})
			target := ranked[0].card
			cost, bought, aborted := a.tryBuyCard(sess, eng, lay, target, p, buyFirstGroups, allowedKeywords, blacklist, spentSoFar)
			if aborted {
				return spentSoFar, boughtCount, true
			}
			if bought {
				spentSoFar += cost
				boughtCount++
				continue
			}
			skippedNames[vision.NormalizeText(target.Name)] = true
		}
		if scroll > 0 && (scrollSig == "" || scrollSig == prevSig) {
			break
		}
		prevSig = scrollSig
	}
	return spentSoFar, boughtCount, false
}

func (a *ExchangeAction) tryBuyCard(
	sess *platform.Session,
	eng *vision.Engine,
	lay Layout,
	card ShopCard,
	p RunParams,
	buyFirstGroups [][]string,
	allowedKeywords, blacklist []string,
	spentSoFar int,
) (cost int, bought bool, aborted bool) {
	var modalImg *image.RGBA
	modalOpen := false
	for attempt := range 2 {
		_ = a.bus.ClickRef(sess, card.Click.X, card.Click.Y, contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(time.Duration(lay.TimingMS("modal_settle", 700)) * time.Millisecond)
		img, err := sess.Capture()
		if err != nil || img == nil {
			continue
		}
		titleTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_title"]), contract.AnchorCenter, false)
		if _, ok := vision.ContainsAnyNormalized(titleTxt, lay.Keywords("modal_title")); ok {
			modalImg, modalOpen = img, true
			break
		}
		a.diag.Emit("tradeport", "modal_open_retry", map[string]any{"item": card.Name, "attempt": attempt + 1})
	}
	if !modalOpen {
		return 0, false, false
	}

	if a.abortIfPaidRedline(sess, eng, modalImg, lay, "modal_title", "modal_item_name", "modal_price") {
		return 0, false, true
	}

	cancelPT := pointOrDefault(lay.ClickPoints, "modal_cancel", [2]int{524, 503})
	confirmPT := pointOrDefault(lay.ClickPoints, "modal_confirm", [2]int{754, 503})
	closeModal := func() {
		_ = a.bus.ClickRef(sess, cancelPT[0], cancelPT[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(420 * time.Millisecond)
	}

	if hintROI, ok := lay.ROIs["modal_lock_hint"]; ok {
		hintTxt, _ := eng.OCRText(modalImg, contract.RectFromArray(hintROI), contract.AnchorCenter, false)
		if matchesAny(hintTxt, lay.Keywords("sold_out")) || matchesAny(hintTxt, lay.Keywords("locked_item")) {
			a.diag.Emit("tradeport", "item_locked_or_sold_out", map[string]any{"card": card.Name, "hint": hintTxt})
			closeModal()
			return 0, false, false
		}
	}

	nameTxt, _ := eng.OCRText(modalImg, contract.RectFromArray(lay.ROIs["modal_item_name"]), contract.AnchorCenter, false)
	if _, ok := ItemPriorityWithAliases(nameTxt, buyFirstGroups, allowedKeywords, blacklist); !ok {
		a.diag.Emit("tradeport", "modal_rejected_rule", map[string]any{"card": card.Name, "modal_name": nameTxt})
		closeModal()
		return 0, false, false
	}

	stockTxt, _ := eng.OCRText(modalImg, contract.RectFromArray(lay.ROIs["modal_stock"]), contract.AnchorCenter, false)
	stockRem, hasStock := ParseStockRemaining(stockTxt)
	if !hasStock {
		stockRem = 1
	}
	balance, okBal := a.readBalance(eng, modalImg, lay)
	priceTxt, _ := eng.OCRText(modalImg, contract.RectFromArray(lay.ROIs["modal_price"]), contract.AnchorCenter, false)
	unitPrice, okPrice := ParsePositiveInt(priceTxt)
	if !okBal || !okPrice {
		a.diag.Emit("tradeport", "modal_ocr_incomplete", map[string]any{"name": nameTxt, "bal_ok": okBal, "price_ok": okPrice})
		closeModal()
		return 0, false, false
	}

	targetQty, effectiveBudget, reason := PlanPurchaseQty(balance, unitPrice, stockRem, p.MinSilverReserve, p.MaxSpend, spentSoFar)
	if targetQty <= 0 {
		a.diag.Emit("tradeport", "item_skipped", map[string]any{
			"name": nameTxt, "reason": reason, "balance": balance, "unit_price": unitPrice,
			"stock": stockRem, "min_reserve": p.MinSilverReserve, "max_spend": p.MaxSpend, "spent": spentSoFar,
		})
		closeModal()
		return 0, false, false
	}

	maxClickable := min(stockRem, balance/unitPrice)
	if targetQty > 1 {
		a.adjustQuantity(sess, lay, targetQty, maxClickable)
	}

	totalCost, okFinal := a.verifyAndTuneTotal(sess, eng, lay, unitPrice, targetQty, maxClickable)
	if !okFinal || totalCost <= 0 || totalCost > effectiveBudget || (balance-totalCost) < max(p.MinSilverReserve, 0) || (p.MaxSpend > 0 && spentSoFar+totalCost > p.MaxSpend) {
		a.diag.Emit("tradeport", "budget_guard_aborted", map[string]any{
			"name": nameTxt, "total_cost": totalCost, "effective_budget": effectiveBudget,
			"balance": balance, "min_reserve": p.MinSilverReserve, "max_spend": p.MaxSpend, "spent": spentSoFar,
		})
		closeModal()
		return 0, false, false
	}

	_ = a.bus.ClickRef(sess, confirmPT[0], confirmPT[1], contract.AnchorCenter, false)
	_ = sess.SleepInterruptible(time.Duration(lay.TimingMS("buy_settle", 1100)) * time.Millisecond)
	if afterImg, err := sess.Capture(); err == nil && afterImg != nil {
		titleTxt, _ := eng.OCRText(afterImg, contract.RectFromArray(lay.ROIs["modal_title"]), contract.AnchorCenter, false)
		if _, stillOpen := vision.ContainsAnyNormalized(titleTxt, lay.Keywords("modal_title")); stillOpen {
			a.diag.Emit("tradeport", "confirm_blocked", map[string]any{"name": nameTxt, "title": titleTxt})
			closeModal()
			return 0, false, false
		}
	}
	a.dismissRewardOverlay(sess, eng, lay)
	a.diag.Emit("tradeport", "item_purchased", map[string]any{
		"name": nameTxt, "qty": totalCost / unitPrice, "unit_price": unitPrice, "total_cost": totalCost, "balance_before": balance,
	})
	return totalCost, true, false
}

func (a *ExchangeAction) readBalance(eng *vision.Engine, img *image.RGBA, lay Layout) (int, bool) {
	if arr, ok := lay.ROIs["silver_balance_modal"]; ok {
		if txt, err := eng.OCRText(img, contract.RectFromArray(arr), contract.AnchorRight, false); err == nil {
			if bal, okBal := ParsePositiveInt(txt); okBal {
				return bal, true
			}
		}
	}
	txt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["silver_balance"]), contract.AnchorRight, false)
	return ParsePositiveInt(txt)
}

func (a *ExchangeAction) adjustQuantity(sess *platform.Session, lay Layout, targetQty, maxClickable int) {
	useMax, plusClicks, minusClicks := PlanQuantityClicks(1, targetQty, maxClickable)
	if useMax {
		pt := pointOrDefault(lay.ClickPoints, "qty_max", [2]int{915, 428})
		_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(120 * time.Millisecond)
	}
	if plusClicks > 0 {
		pt := pointOrDefault(lay.ClickPoints, "qty_plus", [2]int{860, 428})
		for range min(plusClicks, 30) {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(65 * time.Millisecond)
		}
	}
	if minusClicks > 0 {
		pt := pointOrDefault(lay.ClickPoints, "qty_minus", [2]int{580, 428})
		for range min(minusClicks, 30) {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(65 * time.Millisecond)
		}
	}
	_ = sess.SleepInterruptible(180 * time.Millisecond)
}

func (a *ExchangeAction) verifyAndTuneTotal(sess *platform.Session, eng *vision.Engine, lay Layout, unitPrice, targetQty, maxClickable int) (int, bool) {
	readTotal := func() (int, bool) {
		img, err := sess.Capture()
		if err != nil || img == nil {
			return 0, false
		}
		txt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_price"]), contract.AnchorCenter, false)
		return ParsePositiveInt(txt)
	}
	total, ok := readTotal()
	if !ok || unitPrice <= 0 {
		return total, ok
	}
	actualQty := total / unitPrice
	diff := targetQty - actualQty
	if diff == 0 || diff > 8 || diff < -8 {
		return total, true
	}
	if actualQty <= maxClickable {
		key, steps, def := "qty_plus", diff, [2]int{860, 428}
		if diff < 0 {
			key, steps, def = "qty_minus", -diff, [2]int{580, 428}
		}
		pt := pointOrDefault(lay.ClickPoints, key, def)
		for range steps {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(65 * time.Millisecond)
		}
		_ = sess.SleepInterruptible(180 * time.Millisecond)
		total, ok = readTotal()
	}
	return total, ok
}

func (a *ExchangeAction) dismissRewardOverlay(sess *platform.Session, eng *vision.Engine, lay Layout) {
	img, err := sess.Capture()
	if err != nil || img == nil {
		return
	}
	txt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["overlay_dismiss"]), contract.AnchorCenter, false)
	if _, hit := vision.ContainsAnyNormalized(txt, lay.Keywords("reward_overlay")); hit {
		pt := pointOrDefault(lay.ClickPoints, "overlay_dismiss", [2]int{640, 620})
		_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(time.Duration(lay.TimingMS("overlay_settle", 900)) * time.Millisecond)
	}
}

func pointOrDefault(m map[string][2]int, key string, def [2]int) [2]int {
	if pt, ok := m[key]; ok && pt[0] > 0 && pt[1] > 0 {
		return pt
	}
	return def
}
