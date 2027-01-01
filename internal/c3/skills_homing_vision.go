package c3

import (
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
	"image"
	"regexp"
	"strconv"
	"time"
)

var reDistanceMeters = regexp.MustCompile(`(\d{1,3})\s*(?:米|[mM](?:[^a-zA-Z]|$))`)

// HomingHUDExcludes 返回路标搜索阶段需要排除的固定 HUD 掩码区域列表。
func HomingHUDExcludes(lay Layout, w, h int) []contract.Rect {
	sx, sy := func(v int) int { return v * w / 1280 }, func(v int) int { return v * h / 720 }
	mm := contract.RectFromArray(lay.Minimap.MaskRect)
	return []contract.Rect{
		{X: sx(mm.X), Y: sy(mm.Y), W: sx(max(mm.W, 230)), H: sy(max(mm.H, 250))},
		{X: sx(1140), Y: 0, W: sx(140), H: sy(120)}, {X: 0, Y: sy(480), W: sx(250), H: sy(240)},
		{X: sx(1090), Y: sy(470), W: sx(190), H: sy(250)}, {X: 0, Y: 0, W: w, H: sy(45)}, {X: 0, Y: sy(680), W: w, H: h - sy(680)},
	}
}

type homingObservation struct {
	at                 time.Time
	target             contract.Point
	distance           int
	found, orbit       bool
	azimuth            float64
	mapMode            MinimapMode
	yaw, bodyYaw       float64
	hasYaw, hasBodyYaw bool
}

func interactionKeyVisible(img *image.RGBA, sess *platform.Session, keys []*vision.GrayTemplate) bool {
	b := img.Bounds()
	roi := sess.Viewport().MapRect(contract.Rect{X: 560, Y: 290, W: 140, H: 160}, b.Dx(), b.Dy(), contract.AnchorCenter)
	for _, key := range keys {
		if vision.MatchTemplateNCC(img, roi, key, 0.8, nil, 1).Hit {
			return true
		}
	}
	return false
}

func (h *WorldMarkerHomingSkill) observeHoming(sess *platform.Session, img *image.RGBA, tpl *vision.GrayTemplate, opts HomingOptions, exclude []contract.Rect, at time.Time, allowOCR bool) homingObservation {
	pt, distance, found, orbit, azimuth := h.locateHomingTarget(sess, img, tpl, opts, exclude, allowOCR)
	reading := h.servo.compass.decoder.Decode(img, sess.Viewport(), opts.MarkerOnly)
	return homingObservation{at: at, target: pt, distance: distance, found: found, orbit: orbit, azimuth: azimuth,
		mapMode: reading.Mode, yaw: reading.CameraYawDeg, bodyYaw: reading.BodyYawDeg, hasYaw: reading.HasCameraYaw, hasBodyYaw: reading.HasBodyYaw}
}

func (h *WorldMarkerHomingSkill) locateHomingTarget(sess *platform.Session, img *image.RGBA, markerTpl *vision.GrayTemplate, opts HomingOptions, exclude []contract.Rect, allowOCR bool) (contract.Point, int, bool, bool, float64) {
	searchROI := opts.FloatingROI
	if searchROI.Empty() {
		b := img.Bounds()
		searchROI = contract.Rect{X: 0, Y: 0, W: b.Dx(), H: b.Dy()}
	}
	if markerTpl != nil && markerTpl.Valid {
		// A two-pixel search grid can miss the narrow marker at odd pixel
		// positions. The resulting false miss would trigger a blind turn.
		res := vision.MatchTemplateNCC(img, searchROI, markerTpl, h.cfg.Camera.MarkerMinConfidence, exclude, 1)
		if opts.MarkerOnly {
			sess.Diag().Emit("homing", "marker_match", map[string]any{
				"hit": res.Hit, "score": res.Score, "x": res.Center.X, "y": res.Center.Y,
			})
		}
		if res.Hit {
			if !opts.RequireGoldRing || countGoldPixels(img, res.Center, 28) >= 6 {
				distM := -1
				if allowOCR {
					if d, _, ok := h.ocrDistanceMarkerExcluding(img, contract.Rect{X: res.Center.X - 45, Y: res.Center.Y + 6, W: 90, H: 34}, 60, nil); ok {
						distM = d
					}
				}
				return res.Center, distM, true, false, 0
			}
			return contract.Point{}, -1, false, false, 0
		}
	}
	el := h.act.Layout().OffscreenEllipse
	if off := vision.DetectOffscreenIndicator(img, vision.OffscreenEllipseSpec{
		CenterX: el.Center[0], CenterY: el.Center[1],
		Rx: el.Rx, RyUp: el.RyUp, RyDown: el.RyDown,
		BandMin: el.BandMin, BandMax: el.BandMax, Exclude: exclude,
	}); off.Hit {
		if opts.MarkerOnly {
			sess.Diag().Emit("homing", "offscreen_indicator", map[string]any{
				"x": off.Center.X, "y": off.Center.Y, "azimuth": off.AzimuthDeg, "score": off.Score,
			})
		}
		return off.Center, -1, true, true, off.AzimuthDeg
	}
	if opts.MarkerOnly || !allowOCR {
		return contract.Point{}, -1, false, false, 0
	}
	if distM, pt, ok := h.ocrDistanceMarkerExcluding(img, searchROI, 60, exclude); ok {
		if distM <= 4 && opts.EngageAttackClose {
			_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
		}
		return pt, distM, true, false, 0
	}
	if len(opts.InteractTerms) > 0 {
		if ln, _, ok := h.eng.MatchKeywords(img, searchROI, contract.AnchorCenter, opts.InteractTerms); ok {
			return ln.Box.Center(), 0, true, false, 0
		}
	}
	return contract.Point{}, -1, false, false, 0
}

func (h *WorldMarkerHomingSkill) ocrDistanceMarkerExcluding(img *image.RGBA, roi contract.Rect, maxMeters int, exclude []contract.Rect) (int, contract.Point, bool) {
	lines, err := h.eng.OCR(img, roi, contract.AnchorCenter, false)
	if err != nil {
		return 0, contract.Point{}, false
	}
	for _, ln := range lines {
		m := reDistanceMeters.FindStringSubmatch(ln.Text)
		if len(m) != 2 {
			continue
		}
		val, convErr := strconv.Atoi(m[1])
		if convErr != nil || (maxMeters > 0 && val > maxMeters) {
			continue
		}
		pt := ln.Box.Center()
		if !pointInRects(pt, exclude) {
			return val, pt, true
		}
	}
	return 0, contract.Point{}, false
}

func pointInRects(pt contract.Point, rects []contract.Rect) bool {
	for _, ex := range rects {
		if pt.X >= ex.X && pt.X <= ex.X+ex.W && pt.Y >= ex.Y && pt.Y <= ex.Y+ex.H {
			return true
		}
	}
	return false
}

func countGoldPixels(img *image.RGBA, center contract.Point, half int) int {
	b := img.Bounds()
	x0, y0 := max(center.X-half, 0), max(center.Y-half, 0)
	x1, y1 := min(center.X+half, b.Dx()), min(center.Y+half, b.Dy())
	var count int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			if h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2]); h >= 14 && h <= 38 && s >= 110 && v >= 165 {
				count++
			}
		}
	}
	return count
}
