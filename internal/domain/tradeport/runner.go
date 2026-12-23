package tradeport

import (
	"image"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var (
	reDigits    = regexp.MustCompile(`\d+`)
	reStockPair = regexp.MustCompile(`(\d+)\s*/\s*(\d+)`)
)

// Driver abstracts runtime I/O for deterministic tradeport buyer tests.
type Driver interface {
	Capture() (*image.RGBA, error)
	Stopping() bool
	Sleep(time.Duration) error
	Goto(target ariadne.StateURI) error
	ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	TapKey(vk int) error
	OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error)
}

// ParsePositiveInt parses formatted integers like "512,376" or "4000".
func ParsePositiveInt(raw string) (int, bool) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	m := reDigits.FindString(cleaned)
	if m == "" {
		return 0, false
	}
	v, err := strconv.Atoi(m)
	return v, err == nil && v >= 0
}

// ParseStockRemaining parses "限购:200/200" and returns remaining count.
func ParseStockRemaining(raw string) (int, bool) {
	m := reStockPair.FindStringSubmatch(raw)
	if len(m) < 2 {
		return 0, false
	}
	v, err := strconv.Atoi(m[1])
	return v, err == nil
}

// CanAffordWithinReserve enforces that buying an item never drops Silver balance below minReserve.
func CanAffordWithinReserve(balance, cost, minReserve int) bool {
	return cost > 0 && balance >= cost && (balance-cost) >= max(minReserve, 0)
}

func Execute(drv Driver, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || drv == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	tabKeywords := collectTabKeywords(lay, p.Items)
	if len(tabKeywords) == 0 {
		return RunResult{Succeeded: true, StopReason: "no_whitelisted_items"}, nil
	}
	if err := drv.Goto(ariadne.URIMenuTradePort); err != nil {
		return RunResult{}, err
	}

	img, err := drv.Capture()
	if err != nil {
		return RunResult{}, err
	}
	if err := assertNoPaidRedline(drv, img, lay, lay.ROIs["page_title"], contract.AnchorLeft); err != nil {
		return RunResult{}, err
	}
	balanceTxt := readOCR(drv, img, lay.ROIs["silver_balance"], contract.AnchorRight)
	balance, ok := ParsePositiveInt(balanceTxt)
	if !ok {
		return RunResult{}, contract.NewFault(contract.ErrRecognitionFailed, "unable to read Silver Coin balance in trade port")
	}

	var res RunResult
	maxBuys := max(lay.MaxBuysPerRun, 1)
	tabOrder := []string{"materials", "gifts", "scarlet_gambit", "furniture"}

	for _, tabName := range tabOrder {
		kws := tabKeywords[tabName]
		if len(kws) == 0 || drv.Stopping() || res.Purchased >= maxBuys {
			continue
		}
		if tabXY, okTab := lay.Tabs[tabName]; okTab {
			_ = drv.ClickRef(tabXY[0], tabXY[1], contract.AnchorLeft, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.TabSettle) * time.Millisecond)
		}
		if err := scanAndBuyTab(drv, lay, kws, p.MinSilverReserve, maxBuys, &balance, &res); err != nil {
			return res, err
		}
	}

	homeXY := lay.ClickPoints["home_exit"]
	_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.TabSettle) * time.Millisecond)

	res.Succeeded = true
	if res.StopReason == "" {
		res.StopReason = "completed"
	}
	return res, nil
}

func scanAndBuyTab(drv Driver, lay Layout, kws []string, minReserve, maxBuys int, balance *int, res *RunResult) error {
	img, err := drv.Capture()
	if err != nil {
		return err
	}
	hw, hh := lay.CardHalfWH[0], lay.CardHalfWH[1]
	for _, cy := range lay.GridRowsY {
		for _, cx := range lay.GridColsX {
			if drv.Stopping() || res.Purchased >= maxBuys {
				return nil
			}
			cardROI := [4]int{cx - hw, cy - hh, hw + hw, hh + hh}
			txt := readOCR(drv, img, cardROI, contract.AnchorCenter)
			if txt == "" {
				continue
			}
			if _, sold := vision.ContainsAnyNormalized(txt, lay.OCRKeywords["sold_out"]); sold {
				continue
			}
			if _, matched := vision.ContainsAnyNormalized(txt, kws); !matched {
				continue
			}
			if bErr := attemptCardPurchase(drv, lay, cx, cy+lay.CardClickDY, kws, minReserve, balance, res); bErr != nil {
				return bErr
			}
			if refreshed, cErr := drv.Capture(); cErr == nil {
				img = refreshed
			}
		}
	}
	return nil
}

func attemptCardPurchase(drv Driver, lay Layout, cx, cy int, kws []string, minReserve int, balance *int, res *RunResult) error {
	_ = drv.ClickRef(cx, cy, contract.AnchorCenter, false)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.ModalSettle) * time.Millisecond)

	modalImg, err := drv.Capture()
	if err != nil {
		return err
	}
	if err := assertNoPaidRedline(drv, modalImg, lay, lay.ROIs["paid_guard_full"], contract.AnchorCenter); err != nil {
		_ = drv.TapKey(platform.VKEscape)
		return err
	}
	if err := assertNoPaidRedline(drv, modalImg, lay, lay.ROIs["modal_item_name"], contract.AnchorCenter); err != nil {
		_ = drv.TapKey(platform.VKEscape)
		return err
	}
	if err := assertNoPaidRedline(drv, modalImg, lay, lay.ROIs["modal_price"], contract.AnchorCenter); err != nil {
		_ = drv.TapKey(platform.VKEscape)
		return err
	}
	titleTxt := readOCR(drv, modalImg, lay.ROIs["modal_title"], contract.AnchorCenter)
	if _, ok := vision.ContainsAnyNormalized(titleTxt, lay.OCRKeywords["modal_title"]); !ok {
		return nil
	}
	nameTxt := readOCR(drv, modalImg, lay.ROIs["modal_item_name"], contract.AnchorCenter)
	if _, ok := vision.ContainsAnyNormalized(nameTxt, kws); !ok {
		cancelModal(drv, lay)
		return nil
	}
	stockTxt := readOCR(drv, modalImg, lay.ROIs["modal_stock"], contract.AnchorCenter)
	if rem, hasStock := ParseStockRemaining(stockTxt); hasStock && rem <= 0 {
		cancelModal(drv, lay)
		return nil
	}
	priceTxt := readOCR(drv, modalImg, lay.ROIs["modal_price"], contract.AnchorCenter)
	cost, okPrice := ParsePositiveInt(priceTxt)
	if !okPrice || !CanAffordWithinReserve(*balance, cost, minReserve) {
		res.SkippedReserve++
		cancelModal(drv, lay)
		return nil
	}

	confirmXY := lay.ClickPoints["modal_confirm"]
	if err := drv.ClickRef(confirmXY[0], confirmXY[1], contract.AnchorCenter, false); err != nil {
		return err
	}
	*balance -= cost
	res.SilverSpent += cost
	res.Purchased++
	_ = drv.Sleep(time.Duration(lay.TimingsMs.BuySettle) * time.Millisecond)

	if ovImg, oErr := drv.Capture(); oErr == nil {
		ovTxt := readOCR(drv, ovImg, lay.ROIs["overlay_dismiss"], contract.AnchorCenter)
		if _, ok := vision.ContainsAnyNormalized(ovTxt, lay.OCRKeywords["reward_overlay"]); ok {
			ovXY := lay.ClickPoints["overlay_dismiss"]
			_ = drv.ClickRef(ovXY[0], ovXY[1], contract.AnchorCenter, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.OverlaySettle) * time.Millisecond)
		}
	}
	return nil
}

func cancelModal(drv Driver, lay Layout) {
	cancelXY := lay.ClickPoints["modal_cancel"]
	_ = drv.ClickRef(cancelXY[0], cancelXY[1], contract.AnchorCenter, false)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.ModalSettle) * time.Millisecond)
}

func assertNoPaidRedline(drv Driver, img *image.RGBA, lay Layout, roi [4]int, anchor contract.AnchorMode) error {
	txt := readOCR(drv, img, roi, anchor)
	if kw, hit := vision.ContainsAnyNormalized(txt, lay.OCRKeywords["paid_redline"]); hit {
		return contract.NewFault(contract.ErrSafetyRedlineBlocked, "paid currency/shop redline detected: "+kw)
	}
	return nil
}

func collectTabKeywords(lay Layout, items []string) map[string][]string {
	out := map[string][]string{}
	for _, key := range items {
		spec, ok := lay.WhitelistCategories[strings.TrimSpace(key)]
		if !ok {
			continue
		}
		out[spec.Tab] = append(out[spec.Tab], spec.Keywords...)
	}
	return out
}

func readOCR(drv Driver, img *image.RGBA, roi [4]int, anchor contract.AnchorMode) string {
	if img == nil {
		return ""
	}
	lines, err := drv.OCR(img, contract.RectFromArray(roi), anchor)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, ln := range lines {
		if t := strings.TrimSpace(ln.Text); t != "" {
			sb.WriteString(t)
			sb.WriteByte(' ')
		}
	}
	return strings.TrimSpace(sb.String())
}
