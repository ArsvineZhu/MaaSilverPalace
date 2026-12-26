package ariadne

import (
	"image"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type ObserveResult struct {
	URI           StateURI
	Confidence    float64
	MatchedAnchor *vision.OCRLine
}

// ObserveScored performs 3-stage state classification: dark-frame -> URIBlank, traps/overlays/loading,
// expected fast-path + batched shared-ROI buckets -> fallback nodes -> URIUnknown on bright unmatched frames.
func (r *Router) ObserveScored(eng *vision.Engine, img *image.RGBA, expected []StateURI) (ObserveResult, error) {
	if img == nil {
		var err error
		img, err = r.doCapture(eng.Session())
		if err != nil {
			return ObserveResult{URI: URIBlank}, err
		}
	}
	full := contract.Rect{X: 0, Y: 0, W: img.Bounds().Dx(), H: img.Bounds().Dy()}
	if vision.MeanLuma(img, full) < r.cfg.BlankLumaMax {
		return ObserveResult{URI: URIBlank, Confidence: 1.0}, nil
	}
	for _, kind := range []NodeKind{NodeKindTrap, NodeKindOverlay} {
		for _, n := range r.topo.Nodes {
			if n.Kind != kind {
				continue
			}
			if ln, hit := r.matchNode(eng, img, n); hit {
				if kind == NodeKindTrap {
					return ObserveResult{URI: n.URI, Confidence: 1.0}, contract.NewFault(contract.ErrSafetyRedlineBlocked, "detected payment/gacha safety redline modal")
				}
				return ObserveResult{URI: n.URI, Confidence: 1.0, MatchedAnchor: &ln}, nil
			}
		}
	}
	if n, ok := r.nodeByURI[URIBootLoading]; ok {
		if ln, hit := r.matchNode(eng, img, n); hit {
			return ObserveResult{URI: URIBootLoading, Confidence: 1.0, MatchedAnchor: &ln}, nil
		}
	}
	checked := make(map[StateURI]bool, len(expected))
	for _, exp := range expected {
		base := exp.Base()
		checked[base] = true
		if n, ok := r.nodeByURI[base]; ok && n.Kind.IsNavigable() {
			if ln, hit := r.matchNode(eng, img, n); hit {
				return ObserveResult{URI: base, Confidence: 1.0, MatchedAnchor: &ln}, nil
			}
		}
	}
	bucketLines := make(map[string][]vision.OCRLine, len(r.topo.Buckets))
	for _, n := range r.topo.Nodes {
		if !n.Kind.IsNavigable() || checked[n.URI] || n.Bucket == "" {
			continue
		}
		bSpec, hasBucket := r.topo.Buckets[n.Bucket]
		if !hasBucket {
			continue
		}
		lines, cached := bucketLines[n.Bucket]
		if !cached {
			lines, _ = eng.OCR(img, contract.RectFromArray(bSpec.ROI), bSpec.Anchor, false)
			bucketLines[n.Bucket] = lines
		}
		if ln, hit := matchLinesAgainstTerms(eng, lines, n.Keywords); hit {
			return ObserveResult{URI: n.URI, Confidence: 1.0, MatchedAnchor: &ln}, nil
		}
		checked[n.URI] = true
	}
	for _, n := range r.topo.Nodes {
		if !n.Kind.IsNavigable() || checked[n.URI] {
			continue
		}
		if ln, hit := r.matchNode(eng, img, n); hit {
			return ObserveResult{URI: n.URI, Confidence: 1.0, MatchedAnchor: &ln}, nil
		}
	}
	return ObserveResult{URI: URIUnknown, Confidence: 0.0}, nil
}

func (r *Router) matchNode(eng *vision.Engine, img *image.RGBA, n NodeSpec) (vision.OCRLine, bool) {
	if rc, hasROI := n.Rect(); hasROI && len(n.Keywords) > 0 {
		if ln, _, hit := eng.MatchKeywords(img, rc, n.Anchor, n.Keywords); hit {
			return ln, true
		}
	}
	if n.AltROI != nil && len(n.AltKeywords) > 0 {
		anchor := n.AltAnchor
		if anchor == "" {
			anchor = n.Anchor
		}
		if ln, _, hit := eng.MatchKeywords(img, contract.RectFromArray(*n.AltROI), anchor, n.AltKeywords); hit {
			return ln, true
		}
	}
	return vision.OCRLine{}, false
}

func matchLinesAgainstTerms(eng *vision.Engine, lines []vision.OCRLine, byLocale map[string][]string) (vision.OCRLine, bool) {
	terms := eng.Locales().Terms(byLocale)
	if len(terms) == 0 || len(lines) == 0 {
		return vision.OCRLine{}, false
	}
	var combined strings.Builder
	for _, ln := range lines {
		if _, ok := vision.ContainsAnyNormalized(ln.Text, terms); ok {
			return ln, true
		}
		combined.WriteString(ln.Text)
	}
	if _, ok := vision.ContainsAnyNormalized(combined.String(), terms); ok {
		return lines[0], true
	}
	return vision.OCRLine{}, false
}
