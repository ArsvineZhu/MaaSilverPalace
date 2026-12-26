package vision

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// LocaleChain 按确定性优先级解析多语系界面关键词（当前语系 -> 回退语系）。
type LocaleChain struct {
	Active contract.LocaleCode
	Order  []contract.LocaleCode
}

func NewLocaleChain(active contract.LocaleCode) LocaleChain {
	norm := contract.NormalizeLocale(string(active))
	order := []contract.LocaleCode{norm}
	for _, fallback := range []contract.LocaleCode{contract.LocaleZHCN, contract.LocaleENUS} {
		if fallback != norm {
			order = append(order, fallback)
		}
	}
	return LocaleChain{
		Active: norm,
		Order:  order,
	}
}

func (lc LocaleChain) Terms(byLocale map[string][]string) []string {
	if len(byLocale) == 0 {
		return nil
	}
	var merged []string
	seen := map[string]bool{}
	appendTerms := func(items []string) {
		for _, term := range items {
			if term != "" && !seen[term] {
				seen[term] = true
				merged = append(merged, term)
			}
		}
	}
	appendTerms(byLocale["common"])
	for _, code := range lc.Order {
		appendTerms(byLocale[string(code)])
	}
	for _, localeKey := range slices.Sorted(maps.Keys(byLocale)) {
		if localeKey == "common" {
			continue
		}
		appendTerms(byLocale[localeKey])
	}
	return merged
}

// NormalizeText 去除空白与标点并将 ASCII 字符转为小写，以增强 OCR 匹配容错率。
func NormalizeText(s string) string {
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

func ContainsAnyNormalized(text string, terms []string) (string, bool) {
	normText := NormalizeText(text)
	if normText == "" {
		return "", false
	}
	for _, term := range terms {
		nt := NormalizeText(term)
		if nt != "" && strings.Contains(normText, nt) {
			return term, true
		}
	}
	return "", false
}
