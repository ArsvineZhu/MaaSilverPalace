package vision

import "image"

// FindCircle locates a known character's portrait in a map area.
func (m *AvatarMatcher) FindCircle(img *image.RGBA, area image.Rectangle, radius int, charID string) (image.Point, float64, bool) {
	if m == nil || img == nil || radius <= 0 || charID == "" {
		return image.Point{}, 0, false
	}
	var templates []avatarTemplate
	for _, tpl := range m.templates {
		if tpl.charID == charID {
			templates = append(templates, tpl)
		}
	}
	if len(templates) == 0 {
		return image.Point{}, 0, false
	}
	area = area.Intersect(img.Bounds())
	best, score := image.Point{}, -1.0
	observe := func(x, y int) {
		gray, hsv := extractMaskedCircleFeatures(img, float64(x), float64(y), float64(radius), m.maskIdx, true)
		for _, tpl := range templates {
			s := 0.55*dotFloat32(gray, tpl.gray) + 0.45*CorrelateHist(hsv, tpl.hsv)
			if s > score {
				best, score = image.Pt(x, y), s
			}
		}
	}
	for y := area.Min.Y + radius; y < area.Max.Y-radius; y += 8 {
		for x := area.Min.X + radius; x < area.Max.X-radius; x += 8 {
			observe(x, y)
		}
	}
	if score < 0 {
		return best, score, false
	}
	coarse := best
	for y := max(coarse.Y-4, area.Min.Y+radius); y <= min(coarse.Y+4, area.Max.Y-radius-1); y++ {
		for x := max(coarse.X-4, area.Min.X+radius); x <= min(coarse.X+4, area.Max.X-radius-1); x++ {
			observe(x, y)
		}
	}
	return best, score, score >= 0.82
}
