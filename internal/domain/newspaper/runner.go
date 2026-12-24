package newspaper

import (
	"image"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// Driver abstracts runtime I/O so Execute is 100% deterministic under unit tests.
type Driver interface {
	Capture() (*image.RGBA, error)
	Stopping() bool
	Sleep(time.Duration) error
	Goto(target ariadne.StateURI) error
	ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	DragRef(x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error
	OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error)
}

func Execute(drv Driver, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || drv == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	if drv.Stopping() {
		return RunResult{Succeeded: true, StopReason: "stopped"}, nil
	}

	img, err := drv.Capture()
	if err != nil {
		return RunResult{}, err
	}
	if !hasKeywords(drv, img, lay.ROIs["title"], contract.AnchorLeft, lay.OCRKeywords["page_title"]) {
		if gErr := drv.Goto(ariadne.URIMenuNewspaper); gErr != nil {
			return RunResult{}, gErr
		}
		img, err = drv.Capture()
		if err != nil {
			return RunResult{}, err
		}
	}

	// Wait up to MaxSlotRetries+1 polls for the right-hand candidate sidebar or publish CTA to finish animating in,
	// avoiding false "already_published" skips right after opening the Newspaper screen.
	boardEditable := false
	readyPolls := max(lay.MaxSlotRetries, 1) + 1
	for pollIdx := range readyPolls {
		if hasKeywords(drv, img, lay.ROIs["candidate_header"], contract.AnchorRight, lay.OCRKeywords["candidate_header"]) ||
			hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["incomplete_cta"]) ||
			hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["publish_ready"]) {
			boardEditable = true
			break
		}
		if pollIdx < readyPolls-1 {
			_ = drv.Sleep(time.Duration(max(lay.TimingsMs.StepPoll, 1)) * time.Millisecond)
			if nextImg, cErr := drv.Capture(); cErr == nil {
				img = nextImg
			}
		}
	}
	if !boardEditable {
		closeBoard(drv, lay)
		return RunResult{Succeeded: true, StopReason: "already_published"}, nil
	}

	dragDur := time.Duration(lay.TimingsMs.DragDuration) * time.Millisecond
	var res RunResult
	retries := max(lay.MaxSlotRetries, 1)

	for attempt := range retries {
		if drv.Stopping() {
			res.StopReason = "stopped"
			res.Succeeded = true
			return res, nil
		}
		// Top candidate card shifts upward after every drag placement, so dragging
		// candidate_cards[0] fills each empty slot cleanly; on retry, try next card index.
		cardIdx := min(attempt, len(lay.CandidateCards)-1)
		src := lay.CandidateCards[cardIdx]
		for _, dst := range lay.DropSlots {
			if drv.Stopping() {
				res.StopReason = "stopped"
				res.Succeeded = true
				return res, nil
			}
			if dErr := drv.DragRef(src[0], src[1], dst[0], dst[1], contract.AnchorCenter, dragDur, lay.TimingsMs.DragSettle, false); dErr != nil {
				return res, dErr
			}
			res.SlotsFilled++
		}
		img, err = drv.Capture()
		if err != nil {
			return res, err
		}
		if !hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["incomplete_cta"]) &&
			hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["publish_ready"]) {
			break
		}
	}

	if !hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["incomplete_cta"]) &&
		hasKeywords(drv, img, lay.ROIs["publish_cta"], contract.AnchorRight, lay.OCRKeywords["publish_ready"]) {
		pubXY := lay.ClickPoints["publish_btn"]
		if cErr := drv.ClickRef(pubXY[0], pubXY[1], contract.AnchorRight, false); cErr != nil {
			return res, cErr
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.PublishSettle) * time.Millisecond)
		res.Published = true
		res.Succeeded = true
		res.StopReason = "published"
		if postImg, pErr := drv.Capture(); pErr == nil &&
			hasKeywords(drv, postImg, lay.ROIs["complete_work_cta"], contract.AnchorRight, lay.OCRKeywords["complete_work"]) {
			cwXY := lay.ClickPoints["complete_work_btn"]
			_ = drv.ClickRef(cwXY[0], cwXY[1], contract.AnchorRight, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.PublishSettle) * time.Millisecond)
			dismissRewardOverlay(drv, lay)
			return res, nil
		}
		dismissRewardOverlay(drv, lay)
	} else {
		res.Succeeded = true
		res.StopReason = "board_incomplete"
	}

	closeBoard(drv, lay)
	return res, nil
}

func closeBoard(drv Driver, lay Layout) {
	// Class C chrome: exit via Close ✦ (1230,42) with allowRedline=true, never Home.
	closeXY := lay.ClickPoints["close_x"]
	_ = drv.ClickRef(closeXY[0], closeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.CloseSettle) * time.Millisecond)

	if checkImg, cErr := drv.Capture(); cErr == nil &&
		hasKeywords(drv, checkImg, lay.ROIs["leave_modal"], contract.AnchorCenter, lay.OCRKeywords["leave_modal"]) {
		confXY := lay.ClickPoints["leave_confirm"]
		_ = drv.ClickRef(confXY[0], confXY[1], contract.AnchorCenter, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.CloseSettle) * time.Millisecond)
	}
}

func dismissRewardOverlay(drv Driver, lay Layout) {
	img, err := drv.Capture()
	if err != nil {
		return
	}
	if hasKeywords(drv, img, lay.ROIs["overlay_dismiss"], contract.AnchorCenter, lay.OCRKeywords["reward_overlay"]) {
		xy := lay.ClickPoints["overlay_dismiss"]
		_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.OverlaySettle) * time.Millisecond)
	}
}

func hasKeywords(drv Driver, img *image.RGBA, roi [4]int, anchor contract.AnchorMode, kws []string) bool {
	if len(kws) == 0 || img == nil {
		return false
	}
	lines, err := drv.OCR(img, contract.RectFromArray(roi), anchor)
	if err != nil {
		return false
	}
	var sb strings.Builder
	for _, ln := range lines {
		sb.WriteString(ln.Text)
		sb.WriteByte(' ')
	}
	_, hit := vision.ContainsAnyNormalized(sb.String(), kws)
	return hit
}
