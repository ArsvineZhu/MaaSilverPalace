package vision

import (
	"image"
	"strings"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type OCRLine struct {
	Text  string        `json:"text"`
	Score float64       `json:"score"`
	Box   contract.Rect `json:"box"`
}

// OCRFunc allows pure-Go tests or custom recognizers to inject deterministic OCR results
// without requiring live GPU/ONNX inference on every table-driven unit test.
type OCRFunc func(img *image.RGBA, roi contract.Rect, onlyRec bool) ([]OCRLine, error)

type ocrCacheKey struct {
	fp      [128]uint8
	roi     contract.Rect
	onlyRec bool
}

// Engine unifies reentrant MaaFramework C++ OCR / TemplateMatch with pure-Go NCC/HSV kernels
// and per-frame ROI memoization.
type Engine struct {
	sess      *platform.Session
	locales   LocaleChain
	customOCR OCRFunc

	mu         sync.Mutex
	ocrCache   map[ocrCacheKey][]OCRLine
	tplCache   map[string]*GrayTemplate
	maxCacheSz int
}

func NewEngine(sess *platform.Session, activeLocale contract.LocaleCode) *Engine {
	if activeLocale == "" && sess != nil {
		activeLocale = sess.Paths().ActiveLocale()
	}
	return &Engine{
		sess:       sess,
		locales:    NewLocaleChain(activeLocale),
		ocrCache:   make(map[ocrCacheKey][]OCRLine, 32),
		tplCache:   make(map[string]*GrayTemplate, 16),
		maxCacheSz: 128,
	}
}

func NewEngineWithOCR(sess *platform.Session, activeLocale contract.LocaleCode, fn OCRFunc) *Engine {
	e := NewEngine(sess, activeLocale)
	e.customOCR = fn
	return e
}

func (e *Engine) Session() *platform.Session { return e.sess }
func (e *Engine) Locales() LocaleChain       { return e.locales }

// TermList 从 data/locales/terms.json 按当前语系优先级读取多语系词表。
func (e *Engine) TermList(key string) []string {
	if e == nil {
		return platform.AllLocaleTerms(key)
	}
	return e.locales.Terms(platform.LocaleTermsMap(key))
}

// HasTerm 判断 OCR 文本是否命中 data/locales/terms.json 中指定词条键的任一语系词条。
func (e *Engine) HasTerm(text, key string) (string, bool) {
	return ContainsAnyNormalized(text, e.TermList(key))
}

// HasExactTerm 判断 OCR 文本归一化后是否精确等于指定词条键中的任一语系词条。
func (e *Engine) HasExactTerm(text, key string) bool {
	norm := NormalizeText(text)
	if norm == "" {
		return false
	}
	for _, term := range e.TermList(key) {
		if NormalizeText(term) == norm {
			return true
		}
	}
	return false
}

// OCR runs reentrant OCR over a reference ROI (mapped via anchor), memoized by 32x18 frame fingerprint.
func (e *Engine) OCR(img *image.RGBA, refROI contract.Rect, anchor contract.AnchorMode, onlyRec bool) ([]OCRLine, error) {
	if img == nil && e.sess != nil {
		var err error
		img, err = e.sess.Capture()
		if err != nil {
			return nil, err
		}
	}
	if img == nil {
		return nil, contract.NewFault(contract.ErrRecognitionFailed, "nil image for OCR")
	}
	actualROI := refROI
	if e.sess != nil && !refROI.Empty() {
		b := img.Bounds()
		actualROI = e.sess.Viewport().MapRect(refROI, b.Dx(), b.Dy(), anchor)
	}

	key := ocrCacheKey{fp: FingerprintROI(img, actualROI), roi: actualROI, onlyRec: onlyRec}
	e.mu.Lock()
	if cached, ok := e.ocrCache[key]; ok {
		e.mu.Unlock()
		return cached, nil
	}
	e.mu.Unlock()

	var lines []OCRLine
	var err error
	if e.customOCR != nil {
		lines, err = e.customOCR(img, actualROI, onlyRec)
	} else {
		lines, err = e.runMaaOCR(img, actualROI, onlyRec)
	}
	if err != nil {
		return nil, err
	}

	e.mu.Lock()
	if len(e.ocrCache) >= e.maxCacheSz {
		clear(e.ocrCache)
	}
	e.ocrCache[key] = lines
	e.mu.Unlock()
	return lines, nil
}

func (e *Engine) OCRText(img *image.RGBA, refROI contract.Rect, anchor contract.AnchorMode, onlyRec bool) (string, error) {
	lines, err := e.OCR(img, refROI, anchor, onlyRec)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(lines))
	for _, ln := range lines {
		if t := strings.TrimSpace(ln.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " "), nil
}

func (e *Engine) MatchKeywords(img *image.RGBA, refROI contract.Rect, anchor contract.AnchorMode, byLocale map[string][]string) (OCRLine, string, bool) {
	terms := e.locales.Terms(byLocale)
	if len(terms) == 0 {
		return OCRLine{}, "", false
	}
	lines, err := e.OCR(img, refROI, anchor, false)
	if err != nil {
		return OCRLine{}, "", false
	}
	for _, ln := range lines {
		if kw, ok := ContainsAnyNormalized(ln.Text, terms); ok {
			return ln, kw, true
		}
	}
	var combined strings.Builder
	for _, ln := range lines {
		combined.WriteString(ln.Text)
	}
	if kw, ok := ContainsAnyNormalized(combined.String(), terms); ok && len(lines) > 0 {
		return lines[0], kw, true
	}
	return OCRLine{}, "", false
}

// LoadTemplate loads and caches a grayscale NCC template relative to <ResourceRoot>/base/image/<relPath>.
func (e *Engine) LoadTemplate(relPath string, trimPx int) (*GrayTemplate, error) {
	cacheKey := relPath
	e.mu.Lock()
	if tpl, ok := e.tplCache[cacheKey]; ok {
		e.mu.Unlock()
		return tpl, nil
	}
	e.mu.Unlock()

	fullPath := relPath
	if e.sess != nil {
		resRoot := e.sess.Paths().ResourceRoot()
		cand := resRoot + "/base/image/" + strings.TrimPrefix(relPath, "/")
		fullPath = cand
	}
	rgba, err := LoadImageRGBA(fullPath)
	if err != nil {
		return nil, err
	}
	tpl := NewGrayTemplate(rgba, trimPx)
	e.mu.Lock()
	e.tplCache[cacheKey] = tpl
	e.mu.Unlock()
	return tpl, nil
}

func (e *Engine) runMaaOCR(img *image.RGBA, actualROI contract.Rect, onlyRec bool) ([]OCRLine, error) {
	if e.sess == nil || !e.sess.HasContext() {
		return nil, nil
	}
	param := &maa.OCRParam{
		OnlyRec: onlyRec,
	}
	if !actualROI.Empty() {
		param.ROI = maa.NewTargetRect(maa.Rect{actualROI.X, actualROI.Y, actualROI.W, actualROI.H})
	}
	detail, err := e.sess.RunRecognitionDirect(maa.RecognitionTypeOCR, param, img)
	if err != nil || detail == nil || detail.Results == nil {
		return nil, err
	}
	var out []OCRLine
	srcList := detail.Results.Filtered
	if len(srcList) == 0 {
		srcList = detail.Results.All
	}
	for _, item := range srcList {
		if item == nil {
			continue
		}
		if ocrRes, ok := item.AsOCR(); ok && ocrRes != nil {
			out = append(out, OCRLine{
				Text:  ocrRes.Text,
				Score: ocrRes.Score,
				Box:   contract.Rect{X: ocrRes.Box[0], Y: ocrRes.Box[1], W: ocrRes.Box[2], H: ocrRes.Box[3]},
			})
		}
	}
	return out, nil
}
