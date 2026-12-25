package tradeport

import (
	"encoding/json"
	"image"
	"regexp"
	"strconv"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var (
	reDigits    = regexp.MustCompile(`\d+`)
	reStockPair = regexp.MustCompile(`(\d+)\s*/\s*(\d+)`)
)

// ParsePositiveInt 解析带千分位分隔符的整数文本（如 "190,434" 或 "4000"）。
func ParsePositiveInt(raw string) (int, bool) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	m := reDigits.FindString(cleaned)
	if m == "" {
		return 0, false
	}
	v, err := strconv.Atoi(m)
	return v, err == nil && v >= 0
}

// ParseStockRemaining 解析限购分数（如 "限购:200/200"）并返回剩余可兑换数量。
func ParseStockRemaining(raw string) (int, bool) {
	m := reStockPair.FindStringSubmatch(raw)
	if len(m) < 2 {
		return 0, false
	}
	v, err := strconv.Atoi(m[1])
	return v, err == nil
}

// CanAffordWithinReserve 校检购买后剩余银币不低于 minReserve 安全底线。
func CanAffordWithinReserve(balance, cost, minReserve int) bool {
	return cost > 0 && balance >= cost && (balance-cost) >= max(minReserve, 0)
}

// CollectWhitelistKeywords 将用户选中的白名单商品分类展开为标准化 OCR 关键词列表。
func CollectWhitelistKeywords(lay Layout, items []string) []string {
	var out []string
	for _, key := range items {
		spec, ok := lay.WhitelistCategories[strings.TrimSpace(key)]
		if ok {
			out = append(out, spec.Keywords...)
		}
	}
	return out
}

func decodeRunAttach(sess *platform.Session, lay Layout, paramJSON string) RunParams {
	p := DefaultParams(lay)
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("SP_TradePort_Run"); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
				_ = json.Unmarshal(wrapper.Attach, &p)
			}
		}
	}
	if paramJSON != "" {
		_ = json.Unmarshal([]byte(paramJSON), &p)
	}
	return p
}

// CheckBudgetRecognition 实现 SP_TradePort_CheckBudget CustomRecognition 原语：
// 在购买弹窗放行前严格核验付费红线词、白名单归属、剩余库存 > 0 与银币保留底线（已对照 07b_tradeport_buy_modal.png 实机校准 ROI）。
type CheckBudgetRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

func NewCheckBudgetRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *CheckBudgetRecognition {
	return &CheckBudgetRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*CheckBudgetRecognition)(nil)

func (r *CheckBudgetRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	lay, err := LoadLayout(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomRecognitionParam
	}
	p := decodeRunAttach(sess, lay, paramJSON)
	if p.DryRun {
		return nil, false
	}
	kws := CollectWhitelistKeywords(lay, p.Items)
	if len(kws) == 0 {
		return nil, false
	}

	var img *image.RGBA
	if arg != nil && arg.Img != nil {
		img = vision.ToRGBA(arg.Img)
	} else {
		img, err = sess.Capture()
	}
	if err != nil || img == nil {
		return nil, false
	}
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())

	for _, roiKey := range []string{"paid_guard_full", "modal_item_name", "modal_price"} {
		txt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs[roiKey]), contract.AnchorCenter, false)
		if kw, hit := vision.ContainsAnyNormalized(txt, lay.OCRKeywords["paid_redline"]); hit {
			r.diag.Emit("tradeport", "paid_redline_blocked", map[string]any{"keyword": kw, "roi": roiKey})
			return nil, false
		}
	}

	titleTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_title"]), contract.AnchorCenter, false)
	if _, ok := vision.ContainsAnyNormalized(titleTxt, lay.OCRKeywords["modal_title"]); !ok {
		return nil, false
	}

	nameTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_item_name"]), contract.AnchorCenter, false)
	if _, ok := vision.ContainsAnyNormalized(nameTxt, kws); !ok {
		r.diag.Emit("tradeport", "item_not_whitelisted", map[string]any{"name": nameTxt})
		return nil, false
	}

	stockTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_stock"]), contract.AnchorCenter, false)
	if rem, hasStock := ParseStockRemaining(stockTxt); hasStock && rem <= 0 {
		r.diag.Emit("tradeport", "stock_exhausted", map[string]any{"name": nameTxt, "stock": stockTxt})
		return nil, false
	}

	// 道具详情弹窗打开时主页/关闭图标隐藏，右上角银币读数会右移至 silver_balance_modal ([1155,22,105,38])
	var balTxt string
	var balance int
	var okBal bool
	if modalBalROI, ok := lay.ROIs["silver_balance_modal"]; ok {
		balTxt, _ = eng.OCRText(img, contract.RectFromArray(modalBalROI), contract.AnchorRight, false)
		balance, okBal = ParsePositiveInt(balTxt)
	}
	if !okBal {
		balTxt, _ = eng.OCRText(img, contract.RectFromArray(lay.ROIs["silver_balance"]), contract.AnchorRight, false)
		balance, okBal = ParsePositiveInt(balTxt)
	}
	priceTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_price"]), contract.AnchorCenter, false)
	cost, okPrice := ParsePositiveInt(priceTxt)
	if !okBal || !okPrice || !CanAffordWithinReserve(balance, cost, p.MinSilverReserve) {
		r.diag.Emit("tradeport", "budget_blocked", map[string]any{
			"name":        nameTxt,
			"balance":     balance,
			"cost":        cost,
			"min_reserve": p.MinSilverReserve,
		})
		return nil, false
	}

	confirmXY := lay.ClickPoints["modal_confirm"]
	if confirmXY[0] <= 0 {
		confirmXY = [2]int{754, 503}
	}
	type budgetDetail struct {
		Item       string `json:"item"`
		Balance    int    `json:"balance"`
		Cost       int    `json:"cost"`
		MinReserve int    `json:"min_reserve"`
	}
	detail, err := json.Marshal(budgetDetail{
		Item:       nameTxt,
		Balance:    balance,
		Cost:       cost,
		MinReserve: p.MinSilverReserve,
	})
	if err != nil {
		return nil, false
	}
	r.diag.Emit("tradeport", "budget_approved", map[string]any{
		"item":    nameTxt,
		"balance": balance,
		"cost":    cost,
	})
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{confirmXY[0] - 10, confirmXY[1] - 10, 20, 20},
		Detail: string(detail),
	}, true
}
