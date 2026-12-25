package prologue

import (
	"image"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type assist struct {
	sess   *platform.Session
	eng    *vision.Engine
	opts   options
	layout c3.Layout
	tuning layout
	act    *c3.Actuators
	hud    *c3.CombatHUDSensor
	qte    *c3.QTESensor
	radar  *c3.RadarSensor
	alerts *c3.BattleAlertSensor

	storyCandidate contract.Rect
	storyWaiting   time.Time
	nextAttack     time.Time
	nextDodge      time.Time
	promptRepeated promptKind
	promptBox      contract.Rect
	nextPrompt     time.Time
}

func (r *assist) step(img *image.RGBA, now time.Time) (time.Duration, error) {
	if r.opts.Story {
		if handled, delay, err := r.story(img, now); handled || err != nil {
			return delay, err
		}
	}
	if r.opts.Tutorial {
		if handled, delay, err := r.tutorial(img); handled || err != nil {
			return delay, err
		}
	}
	if r.opts.Combat {
		if active, delay, err := r.combat(img, now); active || err != nil {
			return delay, err
		}
	}
	if r.opts.Grapple || r.opts.Interact {
		return r.interaction(img, now)
	}
	return milliseconds(r.tuning.IdlePollMS), nil
}

// Templates are captured at the same 1280×720 scale selected by the PI controller.
func (r *assist) match(img *image.RGBA, filename string, spec templateSpec, greenMask bool) (contract.Rect, error) {
	return r.matchAt(img, spec, contract.AnchorCenter, greenMask, filename)
}

func (r *assist) matchAt(img *image.RGBA, spec templateSpec, anchor contract.AnchorMode, greenMask bool, filenames ...string) (contract.Rect, error) {
	roi := r.sess.Viewport().MapRect(contract.RectFromArray(spec.ROI), img.Bounds().Dx(), img.Bounds().Dy(), anchor)
	paths := make([]string, 0, len(filenames))
	thresholds := make([]float64, 0, len(filenames))
	for _, name := range filenames {
		paths = append(paths, "prologue/"+name+".png")
		thresholds = append(thresholds, spec.Threshold)
	}
	d, err := r.sess.RunRecognitionDirect(maa.RecognitionTypeTemplateMatch, &maa.TemplateMatchParam{
		ROI:       maa.NewTargetRect(maa.Rect(roi.ToArray())),
		Template:  paths,
		Threshold: thresholds,
		GreenMask: greenMask,
		OrderBy:   maa.TemplateMatchOrderByScore,
	}, img)
	if err != nil || d == nil || !d.Hit {
		return contract.Rect{}, err
	}
	return contract.RectFromArray(d.Box), nil
}

func (r *assist) story(img *image.RGBA, now time.Time) (bool, time.Duration, error) {
	confirm, err := r.matchAt(img, r.tuning.StoryConfirm, contract.AnchorCenter, false, "skip_confirm", "skip_confirm_en")
	if err != nil {
		return true, 0, err
	}
	if !confirm.Empty() {
		heading, err := r.ocr(img, contract.RectFromArray(r.tuning.StoryHeading))
		if err != nil {
			return true, 0, err
		}
		if hasPaidTerms(heading) {
			return true, milliseconds(r.tuning.IdlePollMS), nil
		}
		_, confirmed := vision.ContainsAnyNormalized(heading, []string{"剧情梗概", "剧情概要", "Synopsis"})
		if !confirmed && now.Before(r.storyWaiting) {
			text, err := r.ocrActual(img, confirm)
			if err != nil {
				return true, 0, err
			}
			_, confirmed = vision.ContainsAnyNormalized(text, []string{"跳过剧情", "Skip Story"})
		}
		if confirmed {
			r.sess.Diag().Emit("prologue", "story_confirm", map[string]any{"box": confirm})
			r.storyWaiting = time.Time{}
			r.storyCandidate = contract.Rect{}
			return true, milliseconds(r.tuning.StoryConfirmDelayMS), r.click(confirm)
		}
		return true, milliseconds(r.tuning.IdlePollMS), nil
	}
	if now.Before(r.storyWaiting) {
		return true, milliseconds(r.tuning.IdlePollMS), nil
	}

	icon, err := r.matchAt(img, r.tuning.StoryIcon, contract.AnchorRight, true, "skip_button")
	if err != nil || icon.Empty() {
		r.storyCandidate = contract.Rect{}
		return false, milliseconds(r.tuning.IdlePollMS), err
	}
	stable := !r.storyCandidate.Empty() && nearby(r.storyCandidate.Center(), icon.Center(), r.tuning.StoryIconStability)
	r.storyCandidate = icon
	if !stable || !r.plotContext(img) {
		return true, milliseconds(r.tuning.IdlePollMS), nil
	}
	// This is the only redline exception in the feature: a stable match of the
	// cutscene skip glyph in its narrow ROI, with dialogue evidence and no refill HUD.
	// Never jitter beyond the recognized glyph even with a custom input setting.
	point := icon.Center()
	if !storyIconTarget(r.sess.Viewport().MapRect(contract.RectFromArray(r.tuning.StoryIcon.ROI), img.Bounds().Dx(), img.Bounds().Dy(), contract.AnchorRight), icon, r.sess.Config().Input.ClickJitterRadiusPx) {
		return true, milliseconds(r.tuning.IdlePollMS), nil
	}
	r.storyCandidate = contract.Rect{}
	r.storyWaiting = now.Add(milliseconds(r.tuning.StoryWaitMS))
	r.sess.Diag().Emit("prologue", "story_skip", map[string]any{"box": icon})
	return true, milliseconds(r.tuning.StoryPollMS), r.sess.ClickActual(point.X, point.Y, true)
}

func storyIconTarget(storyIconROI, box contract.Rect, jitter int) bool {
	return !box.Empty() && storyIconROI.Contains(box.X, box.Y) &&
		storyIconROI.Contains(box.Right()-1, box.Bottom()-1) &&
		2*max(jitter, 0) < min(box.W, box.H)
}

func (r *assist) plotContext(img *image.RGBA) bool {
	world := r.layout.HUDROIs["world_wheel"]
	worldText, err := r.eng.OCRText(img, world.Rect(), contract.AnchorRight, false)
	if err != nil {
		return false
	}
	if _, hit := vision.ContainsAnyNormalized(worldText, r.eng.Locales().Terms(world.Terms)); hit {
		return false
	}
	paid, err := r.ocr(img, contract.RectFromArray(r.tuning.RefillModal))
	if err != nil || hasPaidTerms(paid) {
		return false
	}
	controls, err := r.eng.OCRText(img, contract.RectFromArray(r.tuning.DialogueControls), contract.AnchorRight, false)
	if err != nil {
		return false
	}
	if _, hit := vision.ContainsAnyNormalized(controls, []string{"自动", "回顾", "历史", "跳过", "Auto", "Log", "History", "Skip"}); hit {
		return true
	}
	sub, err := r.ocr(img, contract.RectFromArray(r.tuning.DialogueText))
	return err == nil && len([]rune(vision.NormalizeText(sub))) >= r.tuning.DialogueMinRunes && !hasPaidTerms(sub)
}

func (r *assist) tutorial(img *image.RGBA) (bool, time.Duration, error) {
	last, err := r.match(img, "tutorial_confirm", r.tuning.TutorialConfirm, false)
	if err != nil {
		return true, 0, err
	}
	if last.Empty() {
		// English text differs, so match only the decorated gold button frame
		// and require the exact localized label before considering the page dots.
		last, err = r.match(img, "tutorial_confirm_frame", r.tuning.TutorialConfirm, true)
		if err != nil {
			return true, 0, err
		}
	}
	if !last.Empty() {
		label, err := r.ocrActual(img, last)
		norm := vision.NormalizeText(label)
		if err != nil || (norm != "confirm" && norm != "确定") {
			last = contract.Rect{}
		}
	}
	if !last.Empty() {
		dotsROI := r.sess.Viewport().MapRect(contract.RectFromArray(r.tuning.TutorialDots), img.Bounds().Dx(), img.Bounds().Dy(), contract.AnchorCenter)
		dots, err := r.sess.RunRecognitionDirect(maa.RecognitionTypeColorMatch, &maa.ColorMatchParam{
			ROI:   maa.NewTargetRect(maa.Rect(dotsROI.ToArray())),
			Lower: [][]int{{r.tuning.TutorialDotsMin, r.tuning.TutorialDotsMin, r.tuning.TutorialDotsMin}},
			Upper: [][]int{{r.tuning.TutorialDotsMax, r.tuning.TutorialDotsMax, r.tuning.TutorialDotsMax}},
			Count: r.tuning.TutorialDotsPixels,
		}, img)
		if err != nil {
			return true, 0, err
		}
		if dots != nil && dots.Hit {
			return true, milliseconds(r.tuning.TutorialEndDelayMS), r.click(last)
		}
	}
	next, err := r.match(img, "page_next", r.tuning.TutorialNext, false)
	if err != nil || next.Empty() {
		return false, milliseconds(r.tuning.IdlePollMS), err
	}
	return true, milliseconds(r.tuning.TutorialPageDelayMS), r.click(next)
}

func (r *assist) click(box contract.Rect) error {
	center := box.Center()
	return r.sess.ClickActual(center.X, center.Y, false)
}

func (r *assist) ocr(img *image.RGBA, roi contract.Rect) (string, error) {
	return r.eng.OCRText(img, roi, contract.AnchorCenter, false)
}

// OCR actual matches without mapping an already-mapped rectangle twice. Capture height is 720.
func (r *assist) ocrActual(img *image.RGBA, roi contract.Rect) (string, error) {
	roi.X -= (img.Bounds().Dx() - r.layout.ReferenceResolution[0]) / 2
	return r.ocr(img, roi)
}

func nearby(a, b contract.Point, tolerance int) bool {
	return max(a.X-b.X, b.X-a.X, a.Y-b.Y, b.Y-a.Y) <= tolerance
}
