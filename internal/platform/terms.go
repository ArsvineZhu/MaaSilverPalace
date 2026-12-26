package platform

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"sync"
)

// LocaleTermsDoc 对应 data/locales/terms.json 的多语系游戏词条注册表。
// 新增语系（如 zh_tw / ja_jp / ko_kr）只需在 JSON 中增补对应语系键，无需修改 Go 代码。
type LocaleTermsDoc struct {
	SchemaVersion          int                            `json:"schema_version"`
	Terms                  map[string]map[string][]string `json:"terms"`
	HilbertCatalystWeights map[string]map[string]int      `json:"hilbert_catalyst_weights"`
	OCRCorrections         map[string]map[string]string   `json:"ocr_corrections"`
}

var (
	termsMu     sync.RWMutex
	termsDoc    *LocaleTermsDoc
	termsLoaded bool
)

// LoadLocaleTerms 从指定路径加载多语系词条表并刷新内存缓存。
func LoadLocaleTerms(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc LocaleTermsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	termsMu.Lock()
	termsDoc = &doc
	termsLoaded = true
	termsMu.Unlock()
	return nil
}

func getLocaleTermsDoc() *LocaleTermsDoc {
	termsMu.RLock()
	if termsLoaded {
		doc := termsDoc
		termsMu.RUnlock()
		return doc
	}
	termsMu.RUnlock()

	p := DiscoverPaths("", "")
	_ = LoadLocaleTerms(p.DataPath("locales", "terms.json"))

	termsMu.RLock()
	doc := termsDoc
	termsMu.RUnlock()
	return doc
}

// LocaleTermsMap 返回指定词条键的各语系词表副本（含 common 跨语系符号）。
func LocaleTermsMap(key string) map[string][]string {
	doc := getLocaleTermsDoc()
	if doc == nil || doc.Terms == nil {
		return nil
	}
	src := doc.Terms[key]
	if len(src) == 0 {
		return nil
	}
	out := make(map[string][]string, len(src))
	for loc, list := range src {
		out[loc] = slices.Clone(list)
	}
	return out
}

// AllLocaleTerms 按确定顺序合并指定词条键在 common 与全部语系下的词条。
func AllLocaleTerms(key string) []string {
	byLocale := LocaleTermsMap(key)
	if len(byLocale) == 0 {
		return nil
	}
	seen := make(map[string]bool, 16)
	var out []string
	appendList := func(items []string) {
		for _, item := range items {
			if item != "" && !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
	}
	appendList(byLocale["common"])
	for _, loc := range slices.Sorted(maps.Keys(byLocale)) {
		if loc == "common" {
			continue
		}
		appendList(byLocale[loc])
	}
	return out
}

// HilbertCatalystWeights 返回全部语系的希尔伯特催化剂词条加权表。
func HilbertCatalystWeights() map[string]map[string]int {
	doc := getLocaleTermsDoc()
	if doc == nil || len(doc.HilbertCatalystWeights) == 0 {
		return nil
	}
	out := make(map[string]map[string]int, len(doc.HilbertCatalystWeights))
	for loc, weights := range doc.HilbertCatalystWeights {
		cp := make(map[string]int, len(weights))
		maps.Copy(cp, weights)
		out[loc] = cp
	}
	return out
}

// OCRCorrections 返回全部语系的 OCR 常见误读纠偏映射表。
func OCRCorrections() map[string]map[string]string {
	doc := getLocaleTermsDoc()
	if doc == nil || len(doc.OCRCorrections) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(doc.OCRCorrections))
	for loc, pairs := range doc.OCRCorrections {
		cp := make(map[string]string, len(pairs))
		maps.Copy(cp, pairs)
		out[loc] = cp
	}
	return out
}
