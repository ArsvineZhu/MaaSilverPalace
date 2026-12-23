package vision

import (
	"strings"
	"unicode"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// LocaleChain resolves localized UI keywords in deterministic priority order (active locale -> fallback locales).
type LocaleChain struct {
	Active contract.LocaleCode
	Order  []contract.LocaleCode
}

func NewLocaleChain(active contract.LocaleCode) LocaleChain {
	if active == contract.LocaleENUS {
		return LocaleChain{
			Active: contract.LocaleENUS,
			Order:  []contract.LocaleCode{contract.LocaleENUS, contract.LocaleZHCN},
		}
	}
	return LocaleChain{
		Active: contract.LocaleZHCN,
		Order:  []contract.LocaleCode{contract.LocaleZHCN, contract.LocaleENUS},
	}
}

func (lc LocaleChain) Terms(byLocale map[string][]string) []string {
	if len(byLocale) == 0 {
		return nil
	}
	var merged []string
	seen := map[string]bool{}
	for _, code := range lc.Order {
		for _, term := range byLocale[string(code)] {
			if term != "" && !seen[term] {
				seen[term] = true
				merged = append(merged, term)
			}
		}
	}
	for _, list := range byLocale {
		for _, term := range list {
			if term != "" && !seen[term] {
				seen[term] = true
				merged = append(merged, term)
			}
		}
	}
	return merged
}

// NormalizeText strips whitespace and punctuation and lowercases ASCII characters for resilient OCR matching.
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
