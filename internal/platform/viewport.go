package platform

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// Viewport maps 1280x720 reference coordinates onto arbitrary aspect-ratio game frames
// and enforces the top-right stamina '+' recharge redline guard.
type Viewport struct {
	RefW          int
	RefH          int
	GuardRightRef int
	GuardTopRef   int
}

func NewViewport(cfg config.ViewportConfig) Viewport {
	return Viewport{
		RefW:          max(cfg.ReferenceWidth, 1),
		RefH:          max(cfg.ReferenceHeight, 1),
		GuardRightRef: cfg.StaminaPlusGuardRightPx,
		GuardTopRef:   cfg.StaminaPlusGuardTopPx,
	}
}

func (v Viewport) ScaleY(actualH int) float64 {
	return float64(max(actualH, 1)) / float64(v.RefH)
}

// MapPoint converts a reference (1280x720) coordinate to actual frame pixels under an AnchorMode.
func (v Viewport) MapPoint(pt contract.Point, actualW, actualH int, anchor contract.AnchorMode) contract.Point {
	if actualW <= 0 || actualH <= 0 || (actualW == v.RefW && actualH == v.RefH) {
		return pt
	}
	scaleY := v.ScaleY(actualH)
	scaleX := float64(actualW) / float64(v.RefW)
	y := int(math.Round(float64(pt.Y) * scaleY))

	var x int
	switch anchor {
	case contract.AnchorLeft:
		x = int(math.Round(float64(pt.X) * scaleY))
	case contract.AnchorRight:
		x = actualW - int(math.Round(float64(v.RefW-pt.X)*scaleY))
	case contract.AnchorCenter:
		x = int(math.Round(float64(actualW)*0.5 + (float64(pt.X)-float64(v.RefW)*0.5)*scaleY))
	case contract.AnchorProportional:
		x = int(math.Round(float64(pt.X) * scaleX))
	default:
		x = int(math.Round(float64(pt.X) * scaleX))
	}
	return contract.Point{X: clampInt(x, 0, actualW-1), Y: clampInt(y, 0, actualH-1)}
}

// MapRect converts a reference ROI rectangle into actual frame bounds.
func (v Viewport) MapRect(rc contract.Rect, actualW, actualH int, anchor contract.AnchorMode) contract.Rect {
	if actualW <= 0 || actualH <= 0 || (actualW == v.RefW && actualH == v.RefH) {
		return rc
	}
	tl := v.MapPoint(contract.Point{X: rc.X, Y: rc.Y}, actualW, actualH, anchor)
	scaleY := v.ScaleY(actualH)
	wScale := scaleY
	if anchor == contract.AnchorProportional {
		wScale = float64(actualW) / float64(v.RefW)
	}
	w := max(int(math.Round(float64(rc.W)*wScale)), 1)
	h := max(int(math.Round(float64(rc.H)*scaleY)), 1)
	if tl.X+w > actualW {
		w = max(actualW-tl.X, 1)
	}
	if tl.Y+h > actualH {
		h = max(actualH-tl.Y, 1)
	}
	return contract.Rect{X: tl.X, Y: tl.Y, W: w, H: h}
}

// RedlineZone returns the forbidden top-right stamina '+' bounding rectangle in actual frame pixels.
func (v Viewport) RedlineZone(actualW, actualH int) contract.Rect {
	if actualW <= 0 {
		actualW = v.RefW
	}
	if actualH <= 0 {
		actualH = v.RefH
	}
	scaleY := v.ScaleY(actualH)
	guardW := int(math.Round(float64(v.GuardRightRef) * scaleY))
	guardH := int(math.Round(float64(v.GuardTopRef) * scaleY))
	return contract.Rect{
		X: max(actualW-guardW, 0),
		Y: 0,
		W: guardW,
		H: guardH,
	}
}

// AssertClickSafe fails closed with ErrSafetyRedlineBlocked (exit code 4) if (x, y) enters
// the top-right stamina '+' recharge zone without explicit allowRedline authorization.
func (v Viewport) AssertClickSafe(x, y, actualW, actualH int, allowRedline bool) error {
	if allowRedline {
		return nil
	}
	if actualW <= 0 {
		actualW = v.RefW
	}
	if actualH <= 0 {
		actualH = v.RefH
	}
	scaleY := v.ScaleY(actualH)
	minForbiddenX := actualW - int(math.Round(float64(v.GuardRightRef)*scaleY))
	maxForbiddenY := int(math.Round(float64(v.GuardTopRef) * scaleY))
	if x >= minForbiddenX && y <= maxForbiddenY {
		return contract.NewFault(
			contract.ErrSafetyRedlineBlocked,
			fmt.Sprintf("click (%d, %d) blocked by top-right stamina '+' redline [x>=%d, y<=%d]", x, y, minForbiddenX, maxForbiddenY),
		)
	}
	return nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// SafetyRedlineCategory 表示「不付费，不抽卡」唯一安全红线的拦截类别。
type SafetyRedlineCategory string

const (
	RedlineTopRightPlus SafetyRedlineCategory = "top_right_plus"
	RedlinePayment      SafetyRedlineCategory = "payment"
	RedlineGacha        SafetyRedlineCategory = "gacha"
)

type SafetyRedlineMatch struct {
	Category SafetyRedlineCategory
	Keyword  string
}

// ForbiddenPaymentKeywords 依据实机截图（04_shop_main / 04c / 04d）汇总真实付费商城页签、充值货币与消费提示词。
// 严禁把常规银币兑换（「银河商港」「内幕交换」）或常规材料（「反应釜晶体」）列入付费禁词。
var ForbiddenPaymentKeywords = []string{
	"哲人石",
	"哲石炼取",
	"礼包中心",
	"当期特选",
	"引路的月辉",
	"真理的信标",
	"思绪兑换",
	"思维碎片",
	"思维砂砾",
	"晶体兑取",
	"请适度娱乐，理性消费",
	"¥",
	"￥",
	"$",
}

// MonthlyCardKeywords 月卡相关实机词条在非每日已购领奖上下文下禁止触发。
var MonthlyCardKeywords = []string{
	"月卡",
	"新月的特许",
}

// ForbiddenGachaKeywords 依据实机截图（01_esc_p1 / 04c / 05_gacha_pomo）汇总真实抽卡系统词条。
var ForbiddenGachaKeywords = []string{
	"破幕",
	"破幕1次",
	"破幕10次",
	"审视弹",
	"解谜弹",
	"演绎弹",
}

func normalizeRedlineText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// DetectSafetyRedlineText 检查界面 OCR 文本是否命中已核实的付费或抽卡红线词。
// 常规银币兑换与背包道具补充不会误判为付费红线。
func DetectSafetyRedlineText(text string, allowMonthlyCardClaim bool) (SafetyRedlineMatch, bool) {
	norm := normalizeRedlineText(text)
	if norm == "" {
		return SafetyRedlineMatch{}, false
	}
	for _, kw := range ForbiddenGachaKeywords {
		if nk := normalizeRedlineText(kw); nk != "" && strings.Contains(norm, nk) {
			return SafetyRedlineMatch{Category: RedlineGacha, Keyword: kw}, true
		}
	}
	for _, kw := range ForbiddenPaymentKeywords {
		if nk := normalizeRedlineText(kw); nk != "" && strings.Contains(norm, nk) {
			return SafetyRedlineMatch{Category: RedlinePayment, Keyword: kw}, true
		}
	}
	if !allowMonthlyCardClaim {
		for _, kw := range MonthlyCardKeywords {
			if nk := normalizeRedlineText(kw); nk != "" && strings.Contains(norm, nk) {
				return SafetyRedlineMatch{Category: RedlinePayment, Keyword: kw}, true
			}
		}
	}
	return SafetyRedlineMatch{}, false
}

// AssertTextSafe 若文本命中付费或抽卡红线，立即返回 ErrSafetyRedlineBlocked（退出码 4）。
func AssertTextSafe(text string, allowMonthlyCardClaim bool) error {
	if match, hit := DetectSafetyRedlineText(text, allowMonthlyCardClaim); hit {
		return contract.NewFault(
			contract.ErrSafetyRedlineBlocked,
			fmt.Sprintf("文本命中%s安全红线关键词 %q", match.Category, match.Keyword),
		)
	}
	return nil
}
