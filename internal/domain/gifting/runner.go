package gifting

import (
	"image"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type GiftPreference string

const (
	PrefLiked    GiftPreference = "liked"
	PrefNeutral  GiftPreference = "neutral"
	PrefDisliked GiftPreference = "disliked"
)

type GiftRarity string

const (
	RarityHigh    GiftRarity = "high"
	RarityLow     GiftRarity = "low"
	RarityUnknown GiftRarity = "unknown"
)

type GiftSlotInfo struct {
	Index      int
	Center     [2]int
	Empty      bool
	Preference GiftPreference
	Rarity     GiftRarity
	HeartPx    int
	GoldPx     int
	PurplePx   int
	BarMaxV    uint8
}

// Driver abstracts runtime I/O for deterministic gifting state-machine tests.
type Driver interface {
	Capture() (*image.RGBA, error)
	Stopping() bool
	Sleep(time.Duration) error
	Goto(target ariadne.StateURI) error
	ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	DragRef(x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error
	MouseWheel(delta int) error
	TapKey(vk int) error
	OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error)
}

// InspectGiftSlot classifies a dynamic owned-gift tray slot by luma, top-left Heart ♥ HSV,
// and bottom 6px rarity bar HSV (Gold high-rarity vs active low-rarity vs dimmed disliked ⊘).
func InspectGiftSlot(img *image.RGBA, index int, lay Layout) GiftSlotInfo {
	gb := lay.GiftBar
	cx := gb.X0 + index*gb.DX
	info := GiftSlotInfo{
		Index:      index,
		Center:     [2]int{cx, gb.CY},
		Preference: PrefNeutral,
		Rarity:     RarityUnknown,
	}
	if img == nil {
		info.Empty = true
		return info
	}
	emptyROI := contract.Rect{
		X: cx - gb.EmptyHalfW,
		Y: gb.EmptyY0,
		W: gb.EmptyHalfW + gb.EmptyHalfW,
		H: gb.EmptyH,
	}
	if vision.MeanLuma(img, emptyROI) <= gb.EmptyLumaMax {
		info.Empty = true
		return info
	}
	heartROI := contract.Rect{X: cx + gb.HeartDX, Y: gb.HeartY0, W: gb.HeartW, H: gb.HeartH}
	info.HeartPx = countHSVWrapPixels(img, heartROI, gb.HeartHSV)
	if info.HeartPx >= gb.HeartHSV.MinPixels {
		info.Preference = PrefLiked
	}
	rarityROI := contract.Rect{X: cx + gb.RarityDX, Y: gb.RarityY0, W: gb.RarityW, H: gb.RarityH}
	info.GoldPx, info.PurplePx, info.BarMaxV = inspectRarityBar(img, rarityROI, gb.GoldHSV, gb.PurpleHSV)
	switch {
	case info.GoldPx >= gb.GoldHSV.MinPixels:
		info.Rarity = RarityHigh
	case info.PurplePx >= gb.PurpleHSV.MinPixels || int(info.BarMaxV) >= gb.ActiveBarMaxVMin:
		info.Rarity = RarityLow
	case int(info.BarMaxV) <= gb.DimmedBarMaxVMax && info.HeartPx < gb.HeartHSV.MinPixels:
		info.Preference = PrefDisliked
	}
	return info
}

// ScanGiftBar scans left-aligned owned gifts up to max_visible_slots, stopping on consecutive empty slots.
func ScanGiftBar(img *image.RGBA, lay Layout) []GiftSlotInfo {
	gb := lay.GiftBar
	var out []GiftSlotInfo
	emptyStreak := 0
	for i := range max(gb.MaxVisibleSlots, 1) {
		slot := InspectGiftSlot(img, i, lay)
		if slot.Empty {
			emptyStreak++
			if emptyStreak >= max(gb.EmptyStopStreak, 1) {
				break
			}
			continue
		}
		emptyStreak = 0
		out = append(out, slot)
	}
	return out
}

// SelectGiftCandidates filters out disliked slots and orders candidates per tier preference.
func SelectGiftCandidates(slots []GiftSlotInfo, tier string) []GiftSlotInfo {
	norm := strings.ToLower(strings.TrimSpace(tier))
	var liked, neutral []GiftSlotInfo
	for _, s := range slots {
		if s.Empty || s.Preference == PrefDisliked {
			continue
		}
		if norm == "low_only" && s.Rarity != RarityLow {
			continue
		}
		if norm == "high_only" && s.Rarity != RarityHigh {
			continue
		}
		if s.Preference == PrefLiked {
			liked = append(liked, s)
		} else {
			neutral = append(neutral, s)
		}
	}
	return append(liked, neutral...)
}

// IdentifySelectedCharacter identifies the active character in 同谋 via Name OCR + AvatarMatcher.
func IdentifySelectedCharacter(drv Driver, img *image.RGBA, lay Layout, roster CharacterRoster, matcher *vision.AvatarMatcher) string {
	for _, key := range []string{"char_name_large", "char_name_header"} {
		txt := readOCRText(drv, img, lay.ROIs[key], contract.AnchorLeft)
		if id, ok := roster.ResolveName(txt); ok {
			return id
		}
	}
	if matcher != nil && img != nil {
		if cx, ok := detectSelectedStripCX(img, lay.TopStrip); ok {
			if m := matcher.MatchCircle(img, cx, lay.TopStrip.CY, lay.TopStrip.Radius); m.Hit {
				return m.CharID
			}
		}
	}
	return ""
}

func Execute(drv Driver, lay Layout, roster CharacterRoster, matcher *vision.AvatarMatcher, p RunParams) (RunResult, error) {
	if p.DryRun || drv == nil {
		return RunResult{Succeeded: true, StopReason: "dry_run"}, nil
	}
	targetCount := max(p.Count, 1)
	autoAny := isAnyLikedTarget(p.Target)
	wantedChar := ""
	if !autoAny {
		if id, ok := roster.ResolveName(p.Target); ok {
			wantedChar = id
		} else {
			wantedChar = strings.ToLower(strings.TrimSpace(p.Target))
		}
	}

	st := &runState{
		autoAny:    autoAny,
		wantedChar: wantedChar,
		triedChars: map[string]bool{},
		seenChars:  map[string]bool{},
	}
	var res RunResult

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
		done, sErr := stepGifting(drv, img, lay, roster, matcher, p.Tier, targetCount, st, &res)
		if sErr != nil {
			return res, sErr
		}
		if done {
			return res, nil
		}
	}

	res.Succeeded = res.GiftsSent > 0
	if res.StopReason == "" {
		res.StopReason = "max_steps_reached"
	}
	return res, nil
}

type runState struct {
	autoAny            bool
	wantedChar         string
	firstSeenChar      string
	activeChar         string
	triedChars         map[string]bool
	seenChars          map[string]bool
	rosterSteps        int
	idlePolls          int
	enteredAccomplices bool
	needAdvanceNext    bool
}

func stepGifting(
	drv Driver,
	img *image.RGBA,
	lay Layout,
	roster CharacterRoster,
	matcher *vision.AvatarMatcher,
	tier string,
	targetCount int,
	st *runState,
	res *RunResult,
) (bool, error) {
	switch {
	case hasKeywords(drv, img, lay.ROIs["gift_drawer_title"], contract.AnchorLeft, lay.OCRKeywords["gift_drawer"]):
		st.idlePolls = 0
		return handleGiftDrawerStep(drv, img, lay, tier, targetCount, st, res)

	case hasKeywords(drv, img, lay.ROIs["talk_menu"], contract.AnchorRight, lay.OCRKeywords["talk_gift"]):
		st.idlePolls = 0
		xy := lay.ClickPoints["talk_gift_option"]
		_ = drv.ClickRef(xy[0], xy[1], contract.AnchorRight, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

	case hasKeywords(drv, img, lay.ROIs["agency_interact"], contract.AnchorCenter, lay.OCRKeywords["interact_talk"]) ||
		hasKeywords(drv, img, lay.ROIs["agency_interact"], contract.AnchorCenter, lay.OCRKeywords["interact_action"]):
		st.idlePolls = 0
		_ = drv.MouseWheel(lay.WheelDownDelta)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.WheelSettle) * time.Millisecond)
		_ = drv.TapKey(platform.VKF)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

	case hasKeywords(drv, img, lay.ROIs["teleport_modal"], contract.AnchorCenter, lay.OCRKeywords["teleport_modal"]):
		st.idlePolls = 0
		xy := lay.ClickPoints["teleport_confirm"]
		_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.TeleportLoad) * time.Millisecond)

	case hasKeywords(drv, img, lay.ROIs["accomplices_header"], contract.AnchorLeft, lay.OCRKeywords["accomplices"]):
		st.idlePolls = 0
		return handleAccomplicesStep(drv, img, lay, roster, matcher, st, res)

	default:
		return handleIdleStep(drv, lay, st, res)
	}
	return false, nil
}

func handleAccomplicesStep(
	drv Driver,
	img *image.RGBA,
	lay Layout,
	roster CharacterRoster,
	matcher *vision.AvatarMatcher,
	st *runState,
	res *RunResult,
) (bool, error) {
	if st.needAdvanceNext {
		st.needAdvanceNext = false
		return advanceRoster(drv, lay, st, res)
	}
	cur := IdentifySelectedCharacter(drv, img, lay, roster, matcher)
	if cur != "" {
		if st.firstSeenChar == "" {
			st.firstSeenChar = cur
		} else if cur == st.firstSeenChar && st.rosterSteps > 0 && len(st.seenChars) > 1 {
			res.Succeeded = res.GiftsSent > 0 || st.autoAny
			if st.autoAny {
				res.StopReason = "all_characters_exhausted"
			} else {
				res.StopReason = "target_not_owned"
			}
			return true, nil
		}
		st.seenChars[cur] = true
	}

	shouldEnter := false
	if st.autoAny {
		shouldEnter = cur == "" || !st.triedChars[cur]
	} else {
		shouldEnter = cur != "" && cur == st.wantedChar
	}

	if shouldEnter {
		if cur != "" {
			st.triedChars[cur] = true
			st.activeChar = cur
			res.TargetCharacter = cur
		}
		xy := lay.ClickPoints["gift_entry_btn"]
		_ = drv.ClickRef(xy[0], xy[1], contract.AnchorCenter, false)
		_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
		return false, nil
	}
	return advanceRoster(drv, lay, st, res)
}

func advanceRoster(drv Driver, lay Layout, st *runState, res *RunResult) (bool, error) {
	if st.rosterSteps >= max(lay.MaxRosterSteps, 1) {
		res.Succeeded = res.GiftsSent > 0 || st.autoAny
		if st.autoAny {
			res.StopReason = "all_characters_exhausted"
		} else {
			res.StopReason = "target_not_owned"
		}
		return true, nil
	}
	st.rosterSteps++
	_ = drv.TapKey(platform.VKE)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.RosterStepSettle) * time.Millisecond)
	return false, nil
}

func handleIdleStep(drv Driver, lay Layout, st *runState, res *RunResult) (bool, error) {
	if !st.enteredAccomplices {
		st.enteredAccomplices = true
		st.idlePolls = 0
		if err := drv.Goto(ariadne.URIMenuAccomplices); err != nil {
			return false, err
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
		return false, nil
	}
	st.idlePolls++
	if st.autoAny && lay.IdleSwitchPolls > 0 && st.idlePolls >= lay.IdleSwitchPolls {
		st.idlePolls = 0
		st.needAdvanceNext = true
		if err := drv.Goto(ariadne.URIMenuAccomplices); err != nil {
			return false, err
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
		return false, nil
	}
	_ = drv.Sleep(time.Duration(lay.TimingsMs.Poll) * time.Millisecond)
	_ = res
	return false, nil
}

func handleGiftDrawerStep(
	drv Driver,
	img *image.RGBA,
	lay Layout,
	tier string,
	targetCount int,
	st *runState,
	res *RunResult,
) (bool, error) {
	if res.GiftsSent >= targetCount {
		res.Succeeded = true
		res.StopReason = "completed"
		exitToWorld(drv, lay)
		return true, nil
	}
	if hasKeywords(drv, img, lay.ROIs["daily_quota"], contract.AnchorRight, lay.OCRKeywords["quota_exhausted"]) {
		res.Succeeded = true
		res.StopReason = "quota_exhausted"
		exitToWorld(drv, lay)
		return true, nil
	}

	sent, err := trySendFromBar(drv, img, lay, tier, res)
	if err != nil {
		return false, err
	}
	if !sent {
		scanned := ScanGiftBar(img, lay)
		if len(scanned) >= lay.GiftBar.MaxVisibleSlots {
			gb := lay.GiftBar
			_ = drv.DragRef(gb.DragStartX, gb.DragY, gb.DragEndX, gb.DragY, contract.AnchorLeft,
				time.Duration(gb.DragDurationMs)*time.Millisecond, gb.DragSettleMs, false)
			if nextImg, cErr := drv.Capture(); cErr == nil {
				sent, err = trySendFromBar(drv, nextImg, lay, tier, res)
				if err != nil {
					return false, err
				}
			}
		}
	}
	if sent {
		if res.GiftsSent >= targetCount {
			res.Succeeded = true
			res.StopReason = "completed"
			exitToWorld(drv, lay)
			return true, nil
		}
		return false, nil
	}
	if st.autoAny && st.rosterSteps < min(max(lay.MaxRosterSteps, 1), 1) {
		st.needAdvanceNext = true
		exitToWorld(drv, lay)
		if gErr := drv.Goto(ariadne.URIMenuAccomplices); gErr != nil {
			return false, gErr
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.SplashWait) * time.Millisecond)
		return false, nil
	}
	res.Succeeded = true
	res.StopReason = "no_selectable_gift"
	exitToWorld(drv, lay)
	return true, nil
}

func trySendFromBar(drv Driver, img *image.RGBA, lay Layout, tier string, res *RunResult) (bool, error) {
	slots := ScanGiftBar(img, lay)
	for _, s := range slots {
		if s.Preference == PrefDisliked {
			res.SkippedBad++
		}
	}
	candidates := SelectGiftCandidates(slots, tier)
	for _, cand := range candidates {
		if drv.Stopping() {
			return false, nil
		}
		if err := drv.ClickRef(cand.Center[0], cand.Center[1], contract.AnchorLeft, false); err != nil {
			return false, err
		}
		_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)

		postImg, err := drv.Capture()
		if err != nil {
			return false, err
		}
		if hasKeywords(drv, postImg, lay.ROIs["paid_guard"], contract.AnchorCenter, lay.OCRKeywords["paid_or_buy_guard"]) {
			_ = drv.TapKey(platform.VKEscape)
			return false, contract.NewFault(contract.ErrSafetyRedlineBlocked, "buy-more gift prompt triggered")
		}
		if hasKeywords(drv, postImg, lay.ROIs["gift_cta"], contract.AnchorRight, lay.OCRKeywords["select_prompt"]) {
			res.SkippedBad++
			continue
		}
		sendXY := lay.ClickPoints["send_gift_btn"]
		if err := drv.ClickRef(sendXY[0], sendXY[1], contract.AnchorRight, false); err != nil {
			return false, err
		}
		res.GiftsSent++
		_ = drv.Sleep(time.Duration(lay.TimingsMs.GiftSendSettle) * time.Millisecond)
		if ovImg, oErr := drv.Capture(); oErr == nil &&
			hasKeywords(drv, ovImg, lay.ROIs["overlay_dismiss"], contract.AnchorCenter, lay.OCRKeywords["reward_overlay"]) {
			ovXY := lay.ClickPoints["overlay_dismiss"]
			_ = drv.ClickRef(ovXY[0], ovXY[1], contract.AnchorCenter, false)
			_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
		}
		return true, nil
	}
	return false, nil
}

func exitToWorld(drv Driver, lay Layout) {
	homeXY := lay.ClickPoints["home_exit"]
	_ = drv.ClickRef(homeXY[0], homeXY[1], contract.AnchorRight, true)
	_ = drv.Sleep(time.Duration(lay.TimingsMs.ClickSettle) * time.Millisecond)
}

func isAnyLikedTarget(raw string) bool {
	norm := strings.ToLower(strings.TrimSpace(raw))
	return norm == "" || norm == "any_liked" || norm == "auto" || norm == "auto_first"
}

func countHSVWrapPixels(img *image.RGBA, roi contract.Rect, spec HSVWrapRange) int {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	cnt := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
			if (int(h) <= spec.HLowMax || int(h) >= spec.HHighMin) && int(s) >= spec.SMin && int(v) >= spec.VMin {
				cnt++
			}
		}
	}
	return cnt
}

func inspectRarityBar(img *image.RGBA, roi contract.Rect, gold, purple HSVRange) (int, int, uint8) {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	goldPx, purplePx := 0, 0
	var maxV uint8
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
			if v > maxV {
				maxV = v
			}
			if int(h) >= gold.HMin && int(h) <= gold.HMax && int(s) >= gold.SMin && int(v) >= gold.VMin {
				goldPx++
			}
			if int(h) >= purple.HMin && int(h) <= purple.HMax && int(s) >= purple.SMin && int(v) >= purple.VMin {
				purplePx++
			}
		}
	}
	return goldPx, purplePx, maxV
}

func detectSelectedStripCX(img *image.RGBA, strip TopStripSpec) (int, bool) {
	b := img.Bounds()
	bestCX, bestPx := 0, 0
	rInSq := strip.Radius * strip.Radius
	rOutSq := strip.HaloRadius * strip.HaloRadius
	g := strip.GoldHaloHSV
	for _, cx := range strip.CXList {
		px := 0
		for y := max(strip.CY-strip.HaloRadius, 0); y <= min(strip.CY+strip.HaloRadius, b.Dy()-1); y++ {
			dy := y - strip.CY
			for x := max(cx-strip.HaloRadius, 0); x <= min(cx+strip.HaloRadius, b.Dx()-1); x++ {
				dx := x - cx
				d2 := dx*dx + dy*dy
				if d2 < rInSq || d2 > rOutSq {
					continue
				}
				c := img.RGBAAt(x, y)
				h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
				if int(h) >= g.HMin && int(h) <= g.HMax && int(s) >= g.SMin && int(v) >= g.VMin {
					px++
				}
			}
		}
		if px > bestPx {
			bestPx = px
			bestCX = cx
		}
	}
	return bestCX, bestPx >= g.MinPixels
}

func readOCRText(drv Driver, img *image.RGBA, roi [4]int, anchor contract.AnchorMode) string {
	if img == nil {
		return ""
	}
	lines, err := drv.OCR(img, contract.RectFromArray(roi), anchor)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, ln := range lines {
		sb.WriteString(ln.Text)
		sb.WriteByte(' ')
	}
	return strings.TrimSpace(sb.String())
}

func hasKeywords(drv Driver, img *image.RGBA, roi [4]int, anchor contract.AnchorMode, kws []string) bool {
	if len(kws) == 0 || img == nil {
		return false
	}
	_, hit := vision.ContainsAnyNormalized(readOCRText(drv, img, roi, anchor), kws)
	return hit
}
