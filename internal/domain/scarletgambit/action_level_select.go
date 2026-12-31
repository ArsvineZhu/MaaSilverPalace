package scarletgambit

import (
	"image"
	"strings"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func (a *NavigationAction) handleLevelSelect(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	a.tracker.ResetRun(cat)
	if a.tracker.IsProgressionDone() {
		_ = sess.OverridePipeline(map[string]any{"ScarletGambit_StateLevelSelect": map[string]any{"next": []string{"ScarletGambit_Stop"}}})
		return
	}
	// 当前角色难度已全部推完且还有下一位角色：点击右上返回箭头 (1230,42) 回到大厅切人。
	if a.tracker.NeedsCharacterSwitch() {
		a.diag.Emit("scarletgambit", "level_select_back_for_next_char", map[string]any{"next_char": a.tracker.CurrentTargetCharacter()})
		clickBtn("level_select_back", true)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
		return
	}

	// 开局前空闲行程预检（优先于残局续打与自动选关）：不足满箱（<20）且不补体时直接退回大厅并停机，保留未完成残局。
	img, capErr := sess.Capture()
	if capErr == nil {
		barTxt, _ := eng.OCRText(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		hasSuspended := HasSuspendedRunContinue(barTxt)
		ft, hasFT := readTopRightFreeTime(eng, img, cat)
		if skip, reason := ShouldSkipScarletEntry(scfg, ft, hasFT, a.tracker.IsRefillBlocked()); skip {
			a.diag.Emit("scarletgambit", "precheck_skip_insufficient_freetime", map[string]any{
				"where":             "level_select",
				"reason":            reason,
				"free_time":         ft,
				"required":          FullRewardFreeTimeCost,
				"has_suspended_run": hasSuspended,
				"refill_policy":     scfg.FreeTimeRefill,
				"refill_blocked":    a.tracker.IsRefillBlocked(),
			})
			a.tracker.MarkRefillBlocked()
			a.tracker.StopProgression()
			clickBtn("level_select_back", true)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
			return
		}
		if hasSuspended {
			a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "active_selection", "bar_text": barTxt})
			clickBtn("level_select_continue", false)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
			return
		}
	}

	// Read highest unlocked difficulty live from UI; LocalState/tracker is only a hint, never a hard cap.
	maxDiff := max(cat.UI.DifficultyButtons.Count, 8)
	if maxDiff < 1 {
		maxDiff = 8
	}
	var vp *platform.Viewport
	if sess != nil {
		v := sess.Viewport()
		vp = &v
	}

	// 单关重复模式启用「自动最高已解锁（Auto MAX）」时：优先依据大厅已通关进度或左侧绿勾圆章定位最高已解锁难度，
	// 若底栏提示未解锁则逐级回落，直至找到当前最高可挑战难度。
	if scfg.ProgressionMode == ProgressionSingle && scfg.AutoMaxDifficulty {
		diff := a.resolveAutoMaxDifficulty(sess, eng, cat, img, capErr == nil, vp, maxDiff)
		if checkImg, cErr := sess.Capture(); cErr == nil {
			barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
			if HasSuspendedRunContinue(barTxt) {
				a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "auto_max", "difficulty": diff, "bar_text": barTxt})
				clickBtn("level_select_continue", false)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
				return
			}
		}
		a.tracker.SetCurrentDifficulty(diff)
		a.diag.Emit("scarletgambit", "level_select_begin", map[string]any{"difficulty": diff, "mode": scfg.ProgressionMode, "auto_max": true})
		clickBtn("level_select_begin", false)
		_ = sess.SleepInterruptible(650 * time.Millisecond)
		return
	}

	diff := clamp(a.tracker.CurrentTargetDifficulty(), 1, maxDiff)

	// 连续推图且启用「跳过已通关」时，基于实机标定的绿勾圆章（H∈[32..68], S>=110, V>=130, ratio>=0.025）跳过已通关难度。
	if scfg.ProgressionMode != ProgressionSingle && scfg.SkipCleared && capErr == nil {
		for diff <= maxDiff && IsDifficultyRowCleared(img, vp, cat, diff) {
			a.diag.Emit("scarletgambit", "difficulty_cleared_skip", map[string]any{"difficulty": diff})
			diff++
		}
		if diff > maxDiff {
			if a.tracker.FinishCurrentCharacter() {
				clickBtn("level_select_back", true)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
			} else {
				_ = sess.OverridePipeline(map[string]any{"ScarletGambit_StateLevelSelect": map[string]any{"next": []string{"ScarletGambit_Stop"}}})
			}
			return
		}
	}

	pt := DifficultyButtonPoint(cat, diff)
	if pt[0] > 0 {
		_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		if fresh, cErr := sess.Capture(); cErr == nil && !matchesDifficultyHeader(eng, fresh, cat, diff) {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(350 * time.Millisecond)
		}
	}
	if checkImg, cErr := sess.Capture(); cErr == nil {
		barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		if HasSuspendedRunContinue(barTxt) {
			a.diag.Emit("scarletgambit", "level_select_resume", map[string]any{"source": "target_difficulty", "difficulty": diff, "bar_text": barTxt})
			clickBtn("level_select_continue", false)
			_ = sess.SleepInterruptible(650 * time.Millisecond)
			return
		}
		if IsDifficultyLockedText(eng, barTxt) {
			a.diag.Emit("scarletgambit", "difficulty_locked", map[string]any{"difficulty": diff})
			if scfg.ProgressionMode != ProgressionSingle && a.tracker.FinishCurrentCharacter() {
				clickBtn("level_select_back", true)
				_ = sess.SleepInterruptible(650 * time.Millisecond)
				return
			}
			_ = sess.OverridePipeline(map[string]any{"ScarletGambit_StateLevelSelect": map[string]any{"next": []string{"ScarletGambit_Stop"}}})
			return
		}
	}
	a.tracker.SetCurrentDifficulty(diff)
	a.diag.Emit("scarletgambit", "level_select_begin", map[string]any{"difficulty": diff, "mode": scfg.ProgressionMode})
	clickBtn("level_select_begin", false)
	_ = sess.SleepInterruptible(650 * time.Millisecond)
}

// EstimateAutoMaxCandidate 依据大厅进度与关卡选择页绿勾圆章推算最高已解锁难度候选值。
func EstimateAutoMaxCandidate(img *image.RGBA, vp *platform.Viewport, cat *Catalog, maxDiff int, lobbyCleared int, hasLobby bool) int {
	if maxDiff < 1 {
		maxDiff = 1
	}
	highestCleared := 0
	if img != nil {
		for d := maxDiff; d >= 1; d-- {
			if IsDifficultyRowCleared(img, vp, cat, d) {
				highestCleared = d
				break
			}
		}
	}
	if hasLobby && lobbyCleared > highestCleared {
		highestCleared = lobbyCleared
	}
	if highestCleared > 0 {
		return clamp(highestCleared+1, 1, maxDiff)
	}
	if hasLobby {
		return 1
	}
	return maxDiff
}

func (a *NavigationAction) resolveAutoMaxDifficulty(sess *platform.Session, eng *vision.Engine, cat *Catalog, img *image.RGBA, hasImg bool, vp *platform.Viewport, maxDiff int) int {
	lobbyCleared, hasLobby := a.tracker.LobbyClearedProgress()
	var frame *image.RGBA
	if hasImg {
		frame = img
	}
	candidate := EstimateAutoMaxCandidate(frame, vp, cat, maxDiff, lobbyCleared, hasLobby)
	for diff := candidate; diff >= 1; diff-- {
		pt := DifficultyButtonPoint(cat, diff)
		if pt[0] > 0 {
			_ = a.bus.ClickRef(sess, pt[0], pt[1], contract.AnchorCenter, false)
			_ = sess.SleepInterruptible(320 * time.Millisecond)
		}
		checkImg, cErr := sess.Capture()
		if cErr != nil {
			return diff
		}
		barTxt, _ := eng.OCRText(checkImg, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]), contract.AnchorCenter, false)
		if !IsDifficultyLockedText(eng, barTxt) {
			a.diag.Emit("scarletgambit", "auto_max_resolved", map[string]any{
				"difficulty":    diff,
				"candidate":     candidate,
				"max_diff":      maxDiff,
				"lobby_cleared": lobbyCleared,
				"has_lobby":     hasLobby,
			})
			return diff
		}
	}
	return 1
}

// IsDifficultyLockedText 判断底栏文案是否提示当前难度尚未解锁。
func IsDifficultyLockedText(eng *vision.Engine, barTxt string) bool {
	_, locked := eng.HasTerm(barTxt, "scarletgambit.difficulty_locked")
	return locked
}

func (a *NavigationAction) handleDefeatActions(sess *platform.Session, eng *vision.Engine, cat *Catalog, scfg SessionConfig, clickBtn func(string, bool)) {
	// 失败自动重试：未超过单关重试上限时直接点「再来一局」，不计入完成局数也不切走当前难度。
	img, err := sess.Capture()
	retryVisible := false
	if err == nil {
		_, _, retryVisible = eng.MatchKeywords(img, contract.RectFromArray(cat.UI.ROIs["state_bottom_bar"]),
			contract.AnchorCenter, platform.LocaleTermsMap("scarletgambit.try_again"))
	}
	if retryVisible {
		if ok, attempt := a.tracker.TryConsumeDefeatRetry(); ok {
			a.diag.Emit("scarletgambit", "defeat_auto_retry", map[string]any{
				"attempt":     attempt,
				"max_retries": scfg.MaxRetriesOnDefeat,
				"difficulty":  a.tracker.CurrentTargetDifficulty(),
			})
			a.tracker.ResetRun(cat)
			a.clickBottomBarBtn(sess, eng, cat, "scarletgambit.try_again", "defeat_try_again")
			_ = sess.SleepInterruptible(600 * time.Millisecond)
			return
		}
	}
	if scfg.ClaimRewards && !a.tracker.IsRefillBlocked() &&
		a.tryClaimRewardWithRefill(sess, eng, cat, scfg, clickBtn) {
		return
	}
	if scfg.ProgressionMode != ProgressionSingle {
		hasMore := a.tracker.FinishCurrentCharacter()
		a.diag.Emit("scarletgambit", "progression_defeat_exhausted", map[string]any{
			"difficulty":     a.tracker.CurrentTargetDifficulty(),
			"next_character": a.tracker.CurrentTargetCharacter(),
			"has_more":       hasMore,
		})
		a.clickBottomBarBtn(sess, eng, cat, "scarletgambit.exit_run", "defeat_exit")
		_ = sess.SleepInterruptible(600 * time.Millisecond)
		return
	}
	nowDone := a.tracker.IncrementRunOnce()
	if nowDone < scfg.Runs {
		a.tracker.ResetRun(cat)
		a.clickBottomBarBtn(sess, eng, cat, "scarletgambit.try_again", "defeat_try_again")
	} else {
		a.clickBottomBarBtn(sess, eng, cat, "scarletgambit.exit_run", "defeat_exit")
	}
	_ = sess.SleepInterruptible(600 * time.Millisecond)
}

// IsDifficultyRowCleared 识别关卡选择页左侧难度行中的亮绿色通关对勾圆章（实机 3 帧标定：已通 0.0667 vs 未通 0.0000）。
func IsDifficultyRowCleared(img *image.RGBA, vp *platform.Viewport, cat *Catalog, diff int) bool {
	if img == nil || diff < 1 {
		return false
	}
	pt := DifficultyButtonPoint(cat, diff)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	refROI := contract.Rect{X: 50, Y: pt[1] - 22, W: 40, H: 44}
	roi := refROI
	if vp != nil {
		roi = vp.MapRect(refROI, w, h, contract.AnchorLeft)
	} else if w != 1280 || h != 720 {
		roi = contract.Rect{
			X: refROI.X * w / 1280,
			Y: refROI.Y * h / 720,
			W: max(refROI.W*w/1280, 1),
			H: max(refROI.H*h/720, 1),
		}
	}
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.Right(), w), min(roi.Bottom(), h)
	var greenPx, totalPx int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			hue, sat, val := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			totalPx++
			if hue >= 32 && hue <= 68 && sat >= 110 && val >= 130 {
				greenPx++
			}
		}
	}
	return totalPx > 0 && float64(greenPx)/float64(totalPx) >= 0.025
}

func isLobbyChallengeLocked(eng *vision.Engine, img *image.RGBA) bool {
	if eng == nil || img == nil {
		return false
	}
	txt, err := eng.OCRText(img, contract.Rect{X: 1005, Y: 605, W: 230, H: 46}, contract.AnchorRight, false)
	if err != nil || strings.TrimSpace(txt) == "" {
		return false
	}
	if _, locked := eng.HasTerm(txt, "scarletgambit.character_locked"); locked {
		return true
	}
	return false
}

func readLobbyClearedProgress(eng *vision.Engine, img *image.RGBA, cat *Catalog) (int, int, bool) {
	if eng == nil || img == nil {
		return 0, 0, false
	}
	roi, ok := cat.UI.ROIs["lobby_cleared"]
	if !ok {
		roi = [4]int{1050, 650, 140, 25}
	}
	cur, total := readRoundPair(eng, img, roi)
	if total < 1 || total > 8 {
		return 0, 0, false
	}
	return cur, total, true
}
