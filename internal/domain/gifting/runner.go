package gifting

import (
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// Driver abstracts runtime I/O for deterministic gifting state-machine tests.
type Driver interface {
	Capture() (*image.RGBA, error)
	Stopping() bool
	Sleep(time.Duration) error
	Goto(target ariadne.StateURI) error
	ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	MouseWheel(delta int) error
	TapKey(vk int) error
	OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error)
}

// IsDislikedGiftCard detects the red prohibited badge (R>r_min, G<g_max, B<b_max) centered on a gift card.
func IsDislikedGiftCard(img *image.RGBA, center [2]int, lay Layout) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	half := lay.CardSampleHalfPx
	x0, y0 := max(center[0]-half, 0), max(center[1]-half, 0)
	x1, y1 := min(center[0]+half, b.Dx()-1), min(center[1]+half, b.Dy()-1)
	spec := lay.DislikedBadge
	redCnt := 0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			c := img.RGBAAt(x, y)
			if int(c.R) > spec.RMin && int(c.G) < spec.GMax && int(c.B) < spec.BMax {
				redCnt++
				if redCnt >= spec.MinPixels {
					return true
				}
			}
		}
	}
	return false
}

// IsEmptyGiftSlot detects an unpopulated gift bag slot via low mean luma.
func IsEmptyGiftSlot(img *image.RGBA, center [2]int, lay Layout) bool {
	if img == nil {
		return true
	}
	half := lay.CardSampleHalfPx
	roi := contract.Rect{
		X: center[0] - half,
		Y: center[1] - half,
		W: half + half,
		H: half + half,
	}
	return vision.MeanLuma(img, roi) <= lay.EmptySlotLumaMax
}

func Execute(drv Driver, lay Layout, p RunParams) (RunResult, error) {
	if p.DryRun || drv == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	targetCount := max(p.Count, 1)
	autoCycle := isAutoTarget(p.Target)
	var res RunResult
	charTryIdx := 0
	idlePolls := 0
	charSelected := false
	enteredAccomplices := false

	for range max(lay.MaxSteps, 1) {
		if drv.Stopping() {
			res.Succeeded = true
			res.StopReason = "stopped"
			return res, nil
		}
		img, err := drv.Capture()
		if err != nil {
			return res, err
		}
		if hasKeywords(drv, img, lay.ROIs["paid_guard"], contract.AnchorCenter, lay.OCRKeywords["paid_or_buy_guard"]) {
			_ = drv.TapKey(platform.VKEscape)
			return res, contract.NewFault(contract.ErrSafetyRedlineBlocked, "paid or buy-more gift prompt blocked")
		}

		switch {
		case hasKeywords(drv, img, lay.ROIs["gift_drawer_title"], contract.AnchorLeft, lay.OCRKeywords["gift_drawer"]):
			idlePolls = 0
			done, tryNextChar, dErr := handleGiftDrawer(drv, img, lay, targetCount, autoCycle, charTryIdx, &res)
			if dErr != nil {
				return res, dErr
			}
			if tryNextChar {
				charTryIdx++
				charSelected = false
				homeXY := lay.ClickPoints["home_exit"]
				_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
				_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				if gErr := drv.Goto(ariadne.URIMenuAccomplices); gErr != nil {
					return res, gErr
				}
				_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
				continue
			}
			if done {
				homeXY := lay.ClickPoints["home_exit"]
				_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
				_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				return res, nil
			}

		case hasKeywords(drv, img, lay.ROIs["talk_menu"], contract.AnchorRight, lay.OCRKeywords["talk_gift"]):
			idlePolls = 0
			xy := lay.ClickPoints["talk_gift_option"]
			_ = drv.ClickRef(xy[0], xy[1], contract.AnchorRight, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

		case hasKeywords(drv, img, lay.ROIs["agency_interact"], contract.AnchorCenter, lay.OCRKeywords["interact_talk"]) ||
			hasKeywords(drv, img, lay.ROIs["agency_interact"], contract.AnchorCenter, lay.OCRKeywords["interact_action"]):
			idlePolls = 0
			// Live agency spawns with Row 1 [F] 互动 highlighted; scroll down 1 tick to select 对话, then press F.
			_ = drv.MouseWheel(lay.WheelDownDelta)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.WheelSettle) * time.Millisecond)
			_ = drv.TapKey(platform.VKF)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

		case hasKeywords(drv, img, lay.ROIs["teleport_modal"], contract.AnchorCenter, lay.OCRKeywords["teleport_modal"]):
			idlePolls = 0
			xy := lay.ClickPoints["teleport_confirm"]
			_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.TeleportLoad) * time.Millisecond)

		case hasKeywords(drv, img, lay.ROIs["accomplices_header"], contract.AnchorLeft, lay.OCRKeywords["accomplices"]):
			idlePolls = 0
			if !charSelected {
				if autoCycle && charTryIdx > 0 && charTryIdx < len(lay.CharacterSlots) {
					slotXY := lay.CharacterSlots[charTryIdx]
					_ = drv.ClickRef(slotXY[0], slotXY[1], contract.AnchorCenter, false)
					_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				} else if idx, ok := parseTargetSlot(p.Target, len(lay.CharacterSlots)); ok {
					slotXY := lay.CharacterSlots[idx]
					_ = drv.ClickRef(slotXY[0], slotXY[1], contract.AnchorCenter, false)
					_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
				}
				charSelected = true
			}
			xy := lay.ClickPoints["gift_entry_btn"]
			_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

		default:
			if !enteredAccomplices {
				enteredAccomplices = true
				idlePolls = 0
				if gErr := drv.Goto(ariadne.URIMenuAccomplices); gErr != nil {
					return res, gErr
				}
				_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
			} else {
				idlePolls++
				if autoCycle && lay.IdleSwitchPolls > 0 && idlePolls >= lay.IdleSwitchPolls && charTryIdx+1 < len(lay.CharacterSlots) {
					idlePolls = 0
					charTryIdx++
					charSelected = false
					if gErr := drv.Goto(ariadne.URIMenuAccomplices); gErr != nil {
						return res, gErr
					}
					_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
					continue
				}
				_ = drv.Sleep(time.Duration(lay.TimingsMs.Poll) * time.Millisecond)
			}
		}
	}

	res.Succeeded = res.GiftsSent > 0
	if res.StopReason == "" {
		res.StopReason = "max_steps_reached"
	}
	return res, nil
}

func handleGiftDrawer(drv Driver, img *image.RGBA, lay Layout, targetCount int, autoCycle bool, charTryIdx int, res *RunResult) (bool, bool, error) {
	if res.GiftsSent >= targetCount {
		res.Succeeded = true
		res.StopReason = "completed"
		return true, false, nil
	}
	if hasKeywords(drv, img, lay.ROIs["daily_quota"], contract.AnchorRight, lay.OCRKeywords["quota_exhausted"]) {
		res.Succeeded = true
		res.StopReason = "quota_exhausted"
		return true, false, nil
	}

	// Scan ALL owned gift slots; skip red-badged/empty cards AND continue past darkened
	// disliked cards that leave "请选择" visible when clicked.
	for _, slotXY := range lay.GiftSlots {
		if drv.Stopping() {
			res.Succeeded = true
			res.StopReason = "stopped"
			return true, false, nil
		}
		if IsDislikedGiftCard(img, slotXY, lay) {
			res.SkippedBad++
			continue
		}
		if IsEmptyGiftSlot(img, slotXY, lay) {
			continue
		}
		if err := drv.ClickRef(slotXY[0], slotXY[1], contract.AnchorLeft, false); err != nil {
			return false, false, err
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

		postImg, err := drv.Capture()
		if err != nil {
			return false, false, err
		}
		if hasKeywords(drv, postImg, lay.ROIs["paid_guard"], contract.AnchorCenter, lay.OCRKeywords["paid_or_buy_guard"]) {
			_ = drv.TapKey(platform.VKEscape)
			return false, false, contract.NewFault(contract.ErrSafetyRedlineBlocked, "buy-more gift prompt triggered")
		}
		if hasKeywords(drv, postImg, lay.ROIs["gift_cta"], contract.AnchorRight, lay.OCRKeywords["select_prompt"]) {
			res.SkippedBad++
			continue
		}

		sendXY := lay.ClickPoints["send_gift_btn"]
		if err := drv.ClickRef(sendXY[0], sendXY[1], contract.AnchorRight, false); err != nil {
			return false, false, err
		}
		res.GiftsSent++
		_ = drv.Sleep(time.Duration(lay.TimingsMs.GiftSendSettle) * time.Millisecond)

		if ovImg, oErr := drv.Capture(); oErr == nil &&
			hasKeywords(drv, ovImg, lay.ROIs["overlay_dismiss"], contract.AnchorCenter, lay.OCRKeywords["reward_overlay"]) {
			ovXY := lay.ClickPoints["overlay_dismiss"]
			_ = drv.ClickRef(ovXY[0], ovXY[1], contract.AnchorCenter, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
		}
		if res.GiftsSent >= targetCount {
			res.Succeeded = true
			res.StopReason = "completed"
			return true, false, nil
		}
		return false, false, nil
	}

	if autoCycle && charTryIdx+1 < len(lay.CharacterSlots) {
		return false, true, nil
	}
	res.Succeeded = true
	res.StopReason = "no_selectable_gift"
	return true, false, nil
}

func isAutoTarget(raw string) bool {
	norm := strings.ToLower(strings.TrimSpace(raw))
	return norm == "" || norm == "auto" || norm == "auto_first"
}

func parseTargetSlot(raw string, slotCount int) (int, bool) {
	after, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(raw)), "slot_")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(after)
	if err != nil || n < 1 || n > slotCount {
		return 0, false
	}
	return n - 1, true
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
