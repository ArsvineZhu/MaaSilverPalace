package milestones

import (
	"image"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// Driver abstracts runtime I/O for deterministic milestones sweep tests.
type Driver interface {
	Capture() (*image.RGBA, error)
	Stopping() bool
	Sleep(time.Duration) error
	Goto(target ariadne.StateURI) error
	ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	ClickActual(x, y int, allowRedline bool) error
	TapKey(vk int) error
	OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error)
}

// BoxMeanV computes mean HSV Value (max RGB channel) in a square around center.
func BoxMeanV(img *image.RGBA, center [2]int, halfPx int) float64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0, y0 := max(center[0]-halfPx, 0), max(center[1]-halfPx, 0)
	x1, y1 := min(center[0]+halfPx, b.Dx()-1), min(center[1]+halfPx, b.Dy()-1)
	if x1 < x0 || y1 < y0 {
		return 0
	}
	var sum float64
	var cnt int
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			c := img.RGBAAt(x, y)
			v := max(c.R, max(c.G, c.B))
			sum += float64(v)
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

// IsExplorationBoxClaimable returns true when a milestone gift box exhibits the bright claimable halo.
func IsExplorationBoxClaimable(img *image.RGBA, center [2]int, lay Layout) bool {
	return BoxMeanV(img, center, lay.BoxGlowHalfPx) >= lay.BoxGlowMeanVMin
}

func Execute(drv Driver, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || drv == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	var res RunResult

	if p.Exploration && !drv.Stopping() {
		n, err := sweepExploration(drv, lay)
		if err != nil {
			return res, err
		}
		res.ExplorationClaimed = n
	}
	if p.StagePlan && !drv.Stopping() {
		n, err := sweepStagePlan(drv, lay)
		if err != nil {
			return res, err
		}
		res.StagePlanClaimed = n
	}
	if p.Achievements && !drv.Stopping() {
		n, err := sweepAchievements(drv, lay)
		if err != nil {
			return res, err
		}
		res.AchievementsClaimed = n
	}

	res.Succeeded = true
	if drv.Stopping() {
		res.StopReason = "stopped"
	} else {
		res.StopReason = "completed"
	}
	return res, nil
}

func sweepExploration(drv Driver, lay Layout) (int, error) {
	if err := drv.Goto(ariadne.URIMenuExploration); err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	claimed := 0
	nextXY := lay.ClickPoints["district_next"]

	for range max(lay.MaxDistricts, 1) {
		if drv.Stopping() {
			break
		}
		img, err := drv.Capture()
		if err != nil {
			return claimed, err
		}
		name := readJoinedOCR(drv, img, lay.ROIs["district_name"], contract.AnchorLeft)
		if name != "" {
			if seen[name] {
				break
			}
			seen[name] = true
		}
		for _, boxXY := range lay.ExplorationBoxes {
			if drv.Stopping() {
				break
			}
			if IsExplorationBoxClaimable(img, boxXY, lay) {
				_ = drv.ClickRef(boxXY[0], boxXY[1], contract.AnchorLeft, false)
				_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				dismissOverlay(drv, lay)
				claimed++
			}
		}
		_ = drv.ClickRef(nextXY[0], nextXY[1], contract.AnchorLeft, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)
	}
	// Class C chrome: exit District Exploration via Close ✦ (1230,42), never Home.
	closeXY := lay.ClickPoints["close_x"]
	_ = drv.ClickRef(closeXY[0], closeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)
	return claimed, nil
}

func sweepStagePlan(drv Driver, lay Layout) (int, error) {
	if err := drv.Goto(ariadne.URIMenuStagePlan); err != nil {
		return 0, err
	}
	claimed := claimMatchingLines(drv, lay, lay.ROIs["stage_plan_cta_strip"], contract.AnchorCenter)
	claimed += claimMatchingLines(drv, lay, lay.ROIs["stage_plan_banner"], contract.AnchorCenter)

	homeXY := lay.ClickPoints["home_exit"]
	_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)
	return claimed, nil
}

func sweepAchievements(drv Driver, lay Layout) (int, error) {
	if err := drv.Goto(ariadne.URIMenuAchievements); err != nil {
		return 0, err
	}
	firstXY := lay.ClickPoints["achievement_first_pillar"]
	_ = drv.ClickRef(firstXY[0], firstXY[1], contract.AnchorCenter, false)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)

	claimed := 0
	pillars := max(lay.AchievementPillarCount, 1)
	for i := range pillars {
		if drv.Stopping() {
			break
		}
		claimed += claimMatchingLines(drv, lay, lay.ROIs["achievements_claim_col"], contract.AnchorRight)
		if i+1 < pillars {
			_ = drv.TapKey(platform.VKE)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)
		}
	}

	homeXY := lay.ClickPoints["home_exit"]
	_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.SwitchSettle) * time.Millisecond)
	return claimed, nil
}

func claimMatchingLines(drv Driver, lay Layout, roi [4]int, anchor contract.AnchorMode) int {
	claimed := 0
	claimKWs := lay.OCRKeywords["claim_exact"]
	forbidKWs := lay.OCRKeywords["forbid_goto"]

	for range max(lay.MaxClaimsPerPage, 1) {
		if drv.Stopping() {
			break
		}
		img, err := drv.Capture()
		if err != nil {
			break
		}
		lines, err := drv.OCR(img, contract.RectFromArray(roi), anchor)
		if err != nil || len(lines) == 0 {
			break
		}
		hitOne := false
		for _, ln := range lines {
			if _, banned := vision.ContainsAnyNormalized(ln.Text, forbidKWs); banned {
				continue
			}
			if _, ok := vision.ContainsAnyNormalized(ln.Text, claimKWs); ok {
				c := ln.Box.Center()
				_ = drv.ClickActual(c.X, c.Y, false)
				_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				dismissOverlay(drv, lay)
				claimed++
				hitOne = true
				break
			}
		}
		if !hitOne {
			break
		}
	}
	return claimed
}

func dismissOverlay(drv Driver, lay Layout) {
	img, err := drv.Capture()
	if err != nil {
		return
	}
	txt := readJoinedOCR(drv, img, lay.ROIs["overlay_dismiss"], contract.AnchorCenter)
	if _, ok := vision.ContainsAnyNormalized(txt, lay.OCRKeywords["reward_overlay"]); ok {
		xy := lay.ClickPoints["overlay_dismiss"]
		_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.OverlaySettle) * time.Millisecond)
	}
}

func readJoinedOCR(drv Driver, img *image.RGBA, roi [4]int, anchor contract.AnchorMode) string {
	lines, err := drv.OCR(img, contract.RectFromArray(roi), anchor)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, ln := range lines {
		if t := strings.TrimSpace(ln.Text); t != "" {
			sb.WriteString(t)
			sb.WriteByte(' ')
		}
	}
	return strings.TrimSpace(sb.String())
}
