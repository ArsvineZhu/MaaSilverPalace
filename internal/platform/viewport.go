package platform

import (
	"fmt"
	"math"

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
