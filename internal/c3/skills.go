package c3

import (
	"image"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var reDistanceMeters = regexp.MustCompile(`(\d{1,3})\s*(?:米|[mM](?:[^a-zA-Z]|$))`)

type UnstuckAction int

const (
	UnstuckNone UnstuckAction = iota
	UnstuckRecovered
	UnstuckEscalateTeleport
)

// UnstuckSkill executes an 8-stage progressive escape state machine when marker/flow displacement stalls.
type UnstuckSkill struct {
	act     *Actuators
	cfg     config.C3LocomotionConfig
	lastPt  contract.Point
	hasLast bool
	streak  int
	phase   int
}

func NewUnstuckSkill(act *Actuators, cfg config.C3LocomotionConfig) *UnstuckSkill {
	return &UnstuckSkill{act: act, cfg: cfg}
}

func (u *UnstuckSkill) Reset() { u.hasLast, u.streak, u.phase = false, 0, 0 }

func (u *UnstuckSkill) ObserveAndRecover(sess *platform.Session, markerPt contract.Point) (UnstuckAction, error) {
	return u.ObserveAndRecoverMode(sess, markerPt, false)
}

func (u *UnstuckSkill) ObserveAndRecoverMode(sess *platform.Session, markerPt contract.Point, noVault bool) (UnstuckAction, error) {
	if u.hasLast {
		if math.Hypot(float64(markerPt.X-u.lastPt.X), float64(markerPt.Y-u.lastPt.Y)) < float64(u.cfg.StuckPixelEps) {
			u.streak++
		} else {
			u.streak, u.phase = 0, 0
		}
	}
	u.lastPt, u.hasLast = markerPt, true
	if u.streak < max(u.cfg.StuckStreakLimit, 1) {
		return UnstuckNone, nil
	}
	u.streak = 0
	return u.TriggerRecovery(sess, noVault)
}

func (u *UnstuckSkill) TriggerRecovery(sess *platform.Session, noVault bool) (UnstuckAction, error) {
	u.phase++
	backMs, strafeMs := u.act.Layout().Timing.UnstuckBackMs, u.cfg.StrafeHoldMs
	gentle := min(max(strafeMs/2, 240), 360)
	if noVault {
		switch u.phase {
		case 1:
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentle)
		case 2:
			return UnstuckRecovered, u.act.StepMove(sess, MoveLeft, gentle)
		case 3:
			_ = u.act.StepMove(sess, MoveBackward, min(backMs, 300))
			return UnstuckRecovered, u.act.StepChord(sess, []MoveDir{MoveForward, MoveRight}, gentle)
		case 4:
			_ = u.act.StepMove(sess, MoveBackward, min(backMs, 360))
			return UnstuckRecovered, u.act.StepChord(sess, []MoveDir{MoveForward, MoveLeft}, gentle)
		case 5:
			_ = u.act.StepMove(sess, MoveBackward, max(backMs, 520))
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, strafeMs)
		default:
			return UnstuckEscalateTeleport, nil
		}
	}
	// 8-stage progressive escape: gentle strafes -> diagonal back-outs -> vault-strafes -> wide reset -> escalate.
	switch u.phase {
	case 1:
		return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentle)
	case 2:
		return UnstuckRecovered, u.act.StepMove(sess, MoveLeft, gentle)
	case 3:
		_ = u.act.StepMove(sess, MoveBackward, backMs)
		return UnstuckRecovered, u.act.StepChord(sess, []MoveDir{MoveForward, MoveRight}, strafeMs)
	case 4:
		_ = u.act.StepMove(sess, MoveBackward, backMs)
		return UnstuckRecovered, u.act.StepChord(sess, []MoveDir{MoveForward, MoveLeft}, strafeMs)
	case 5:
		_ = u.act.StepMove(sess, MoveRight, gentle)
		return UnstuckRecovered, u.act.Vault(sess)
	case 6:
		_ = u.act.StepMove(sess, MoveLeft, gentle)
		return UnstuckRecovered, u.act.Vault(sess)
	case 7:
		_ = u.act.StepMove(sess, MoveBackward, max(backMs*2, 700))
		_ = u.act.StepMove(sess, MoveRight, strafeMs)
		return UnstuckRecovered, u.act.Vault(sess)
	default:
		return UnstuckEscalateTeleport, nil
	}
}

type HomingOptions struct {
	MarkerTemplateRel       string
	InteractROI             contract.Rect
	InteractAnchor          contract.AnchorMode
	InteractTerms           map[string][]string
	FloatingROI             contract.Rect
	StepHoldMs, MaxSteps    int
	MaxConsecutiveMisses    int
	RequireGoldRing         bool
	SearchYawOnMiss         bool
	EngageAttackClose       bool
	DisableVault            bool
	AllowMount              bool
	FallbackMobiusBillboard bool
}

// WorldMarkerHomingSkill steers toward an on-screen floating marker using calibrated speeds & optical-flow stuck detection.
type WorldMarkerHomingSkill struct {
	eng        *vision.Engine
	act        *Actuators
	servo      *CameraServo
	unstuck    *UnstuckSkill
	calibrator *MotionCalibrator
	estimator  *MovementEstimator
	cfg        config.C3Config
}

func NewWorldMarkerHomingSkill(eng *vision.Engine, act *Actuators, servo *CameraServo, cfg config.C3Config) *WorldMarkerHomingSkill {
	userDir := ""
	if eng != nil && eng.Session() != nil {
		userDir = eng.Session().Paths().UserDataDir
	}
	cal := NewMotionCalibrator(userDir, cfg.Calibration)
	if servo != nil {
		servo.SetDegPerPx(cal.Profile().YawDegPerPx)
	}
	return &WorldMarkerHomingSkill{
		eng: eng, act: act, servo: servo,
		unstuck: NewUnstuckSkill(act, cfg.Locomotion), calibrator: cal,
		estimator: NewMovementEstimator(cal, cfg.Locomotion.StuckStreakLimit), cfg: cfg,
	}
}

func (h *WorldMarkerHomingSkill) SetActiveCharacter(charID string) {
	if h != nil && h.calibrator != nil {
		h.calibrator.SetActiveCharacter(charID)
	}
}

func (h *WorldMarkerHomingSkill) Run(sess *platform.Session, opts HomingOptions) (bool, error) {
	h.unstuck.Reset()
	h.estimator.Reset()
	if h.servo != nil {
		h.servo.ResetTracking()
	}
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = h.cfg.Locomotion.MaxApproachSteps
	}
	stepMs := opts.StepHoldMs
	if stepMs <= 0 {
		stepMs = h.cfg.Locomotion.StepHoldMs
	}
	var markerTpl *vision.GrayTemplate
	if opts.MarkerTemplateRel != "" {
		markerTpl, _ = h.eng.LoadTemplate(opts.MarkerTemplateRel, 0)
	}
	frameW, frameH := sess.FrameSize()
	if frameW <= 0 || frameH <= 0 {
		frameW, frameH = 1280, 720
	}
	hudExcludes := homingHUDExcludes(h.act.Layout(), frameW, frameH)
	maxMisses := max(opts.MaxConsecutiveMisses, 6)
	var consecutiveMisses int
	var justSteppedForward, interacted, mounted, blindPitchReset bool
	var prevFrame *image.RGBA
	var lastStepMode MoveMode
	var lastStepDur time.Duration
	prevDistM := -1

	loopErr := h.act.WithLease(sess, func() error {
		defer func() {
			if mounted {
				_ = h.act.ToggleMount(sess)
			}
			_ = h.calibrator.Save()
		}()
		for step := range maxSteps {
			if sess.Stopping() {
				return contract.NewFault(contract.ErrCancelled, "homing cancelled")
			}
			img, err := sess.Capture()
			if err != nil {
				return err
			}
			captureAt := time.Now()
			if _, _, hit := h.eng.MatchKeywords(img, opts.InteractROI, opts.InteractAnchor, opts.InteractTerms); hit {
				interacted = true
				return h.act.TapInteract(sess)
			}
			if step == 0 {
				walking, isMounted := DetectWalkAndMount(h.eng, img, h.act.Layout())
				mounted = isMounted
				if walking {
					_ = h.act.ToggleWalk(sess)
				}
			}

			targetPt, distM, found, clampedOrbit := h.locateHomingTarget(sess, img, markerTpl, opts, hudExcludes)
			if !found {
				consecutiveMisses++
				justSteppedForward, prevFrame, prevDistM = false, nil, -1
				if h.handleMissSearch(sess, opts, consecutiveMisses, maxMisses, &blindPitchReset) {
					return nil
				}
				continue
			}
			consecutiveMisses = 0

			if clampedOrbit {
				// CLAMPED_ORBIT hard pitch zeroing (dy=0) + 150/120 deg behind-target hysteresis turn.
				justSteppedForward, prevFrame, prevDistM = false, nil, -1
				if _, err := h.servo.StepScreenTrackingWithDist(sess, targetPt, contract.Point{X: frameW / 2, Y: frameH / 2}, -1, true, captureAt, h.cfg.Calibration); err != nil {
					return err
				}
				continue
			}

			if h.maybeReverseOnDistIncrease(sess, targetPt, frameW, frameH, distM, prevDistM, justSteppedForward) {
				justSteppedForward, prevFrame, prevDistM = false, nil, -1
				continue
			}
			if justSteppedForward && prevFrame != nil {
				yaw, _, _ := h.servo.compass.ReadYawMode(img, sess.Viewport(), false)
				flowStuck := h.estimator.Observe(prevFrame, img, float64(distM), distM >= 0, yaw, lastStepMode, lastStepDur).Stuck
				if flowStuck {
					act, recErr := h.unstuck.TriggerRecovery(sess, opts.DisableVault)
					if recErr != nil || act == UnstuckEscalateTeleport {
						return recErr
					}
					h.estimator.Reset()
				} else if act, recErr := h.unstuck.ObserveAndRecoverMode(sess, targetPt, opts.DisableVault); recErr != nil || act == UnstuckEscalateTeleport {
					return recErr
				}
			}
			if handled, err := h.handleEdgeOrOvershoot(sess, targetPt, frameW, frameH, opts.SearchYawOnMiss, &justSteppedForward); err != nil {
				return err
			} else if handled {
				prevFrame, prevDistM = nil, -1
				continue
			}
			if aligned, err := h.servo.StepScreenTrackingWithDist(sess, targetPt, contract.Point{X: frameW * 610 / 1280, Y: frameH * 310 / 720}, float64(distM), false, captureAt, h.cfg.Calibration); err != nil {
				return err
			} else if !aligned {
				justSteppedForward, prevFrame, prevDistM = false, nil, -1
				continue
			}
			if opts.AllowMount && h.handleAutoMount(sess, distM, &mounted) {
				continue
			}
			prevFrame, prevDistM = vision.CloneRGBA(img), distM
			mode, moveMs := h.pickStep(stepMs, distM, targetPt.Y, frameH, mounted)
			if err := h.execMoveStep(sess, mode, moveMs); err != nil {
				return err
			}
			lastStepMode, lastStepDur, justSteppedForward = mode, time.Duration(moveMs)*time.Millisecond, true
		}
		return nil
	})
	return interacted, loopErr
}

func (h *WorldMarkerHomingSkill) maybeReverseOnDistIncrease(sess *platform.Session, pt contract.Point, w, fh, distM, prevDistM int, stepped bool) bool {
	if !stepped || distM <= 0 || prevDistM <= 0 || distM < prevDistM+1 {
		return false
	}
	if h.servo != nil && (pt.Y < fh*220/720 || pt.Y > fh*490/720) {
		_ = h.servo.LevelPitch(sess, signedTurn(fh/2, pt.Y, 260), h.cfg.Calibration)
	}
	_ = h.act.RotateCamera(sess, signedTurn(pt.X, w/2, h.turnPx(165)), 0)
	return true
}

func (h *WorldMarkerHomingSkill) execMoveStep(sess *platform.Session, mode MoveMode, moveMs int) error {
	if mode == MoveSprint || mode == MoveMountGallop {
		return h.act.SprintForward(sess, moveMs)
	}
	return h.act.StepMove(sess, MoveForward, moveMs)
}

func (h *WorldMarkerHomingSkill) turnPx(deg float64) int {
	if h.servo != nil {
		return max(int(math.Abs(float64(h.servo.PxForDeg(deg)))), 300)
	}
	return int(math.Round(deg / 0.0445))
}

func (h *WorldMarkerHomingSkill) rotateAndObserveYaw(sess *platform.Session, dx, dy int) error {
	absDx := int(math.Abs(float64(dx)))
	if h.calibrator == nil || h.servo == nil || h.servo.compass == nil || absDx < 260 {
		return h.act.RotateCamera(sess, dx, dy)
	}
	img0, _ := sess.Capture()
	if err := h.act.RotateCamera(sess, dx, dy); err != nil {
		return err
	}
	y0, _, ok0 := h.servo.compass.ReadYaw(img0, sess.Viewport())
	img1, _ := sess.Capture()
	if y1, _, ok1 := h.servo.compass.ReadYaw(img1, sess.Viewport()); ok0 && ok1 {
		dYaw := math.Abs(ShortestAngleDiff(y0, y1))
		if h.servo.excCal != nil {
			if rate, updated := h.servo.excCal.TryUpdateYawGain(dx, true, dYaw, h.servo.DegPerPx()); updated {
				h.calibrator.SetYawDegPerPx(rate)
				h.servo.SetDegPerPx(rate)
			}
		}
	}
	return nil
}

func (h *WorldMarkerHomingSkill) handleMissSearch(sess *platform.Session, opts HomingOptions, misses, maxMisses int, blindPitchReset *bool) bool {
	if opts.SearchYawOnMiss && h.servo != nil && misses < maxMisses {
		// 针对无 HUD 指示器且超距剔除「∞」信标的封闭竞技场：每完整扫完一圈（3×120°）仍未见目标时，
		// 先向视野内侧直走 1100ms 靠近场地中心以触发信标渲染，再继续环扫。
		if opts.FallbackMobiusBillboard && misses > 0 && misses%3 == 0 {
			_ = h.act.StepMove(sess, MoveForward, 1100)
			_ = sess.SleepInterruptible(120 * time.Millisecond)
			return false
		}
		dy := 0
		if !*blindPitchReset && misses == 2 {
			*blindPitchReset, dy = true, -240
		} else if misses == 5 {
			dy = 260
		}
		_ = h.rotateAndObserveYaw(sess, h.turnPx(120), dy)
		_ = sess.SleepInterruptible(90 * time.Millisecond)
		return false
	}
	if misses < maxMisses {
		_ = sess.SleepInterruptible(160 * time.Millisecond)
	}
	return misses >= maxMisses
}

func (h *WorldMarkerHomingSkill) handleEdgeOrOvershoot(sess *platform.Session, targetPt contract.Point, frameW, frameH int, allowTopBehind bool, justStepped *bool) (bool, error) {
	if targetPt.X < frameW*180/1280 || targetPt.X > frameW*1100/1280 {
		*justStepped = false
		return true, h.rotateAndObserveYaw(sess, signedTurn(targetPt.X, frameW/2, h.turnPx(82)), 0)
	}
	if allowTopBehind && targetPt.Y < frameH*92/720 {
		*justStepped = false
		if h.servo != nil {
			_ = h.servo.LevelPitch(sess, 260, h.cfg.Calibration)
		}
		return true, h.rotateAndObserveYaw(sess, signedTurn(targetPt.X, frameW/2, h.turnPx(125)), 0)
	}
	if targetPt.Y > frameH*545/720 {
		if *justStepped {
			*justStepped = false
			if err := h.act.StepMove(sess, MoveBackward, 240); err != nil {
				return true, err
			}
			return true, sess.SleepInterruptible(120 * time.Millisecond)
		}
		if h.servo != nil {
			_ = h.servo.LevelPitch(sess, -260, h.cfg.Calibration)
		}
		return true, h.rotateAndObserveYaw(sess, signedTurn(targetPt.X, frameW/2, h.turnPx(125)), 0)
	}
	return false, nil
}

func (h *WorldMarkerHomingSkill) handleAutoMount(sess *platform.Session, distM int, mounted *bool) bool {
	if distM < 0 {
		return false
	}
	if !*mounted && float64(distM) >= nonZeroOr(h.cfg.Calibration.MountThresholdM, 40.0) && h.act.ToggleMount(sess) == nil {
		*mounted = true
		_ = sess.SleepInterruptible(1500 * time.Millisecond)
		return true
	}
	if *mounted && float64(distM) <= nonZeroOr(h.cfg.Calibration.DismountThresholdM, 12.0) {
		_ = h.act.ToggleMount(sess)
		*mounted = false
		_ = sess.SleepInterruptible(400 * time.Millisecond)
	}
	return false
}

func (h *WorldMarkerHomingSkill) pickStep(baseMs, distM, targetY, frameH int, mounted bool) (MoveMode, int) {
	if distM < 0 {
		return MoveRun, adaptiveApproachHoldMs(baseMs, distM, targetY, frameH)
	}
	if mounted {
		return MoveMountGallop, h.calibrator.HoldMsForDistance(MoveMountGallop, float64(distM)-8.0, 600, 1400)
	}
	if distM >= 14 {
		return MoveSprint, h.calibrator.HoldMsForDistance(MoveSprint, float64(distM)-3.0, 650, 1100)
	}
	if distM >= 6 {
		return MoveRun, h.calibrator.HoldMsForDistance(MoveRun, float64(distM)-2.0, 500, 950)
	}
	return MoveRun, h.calibrator.HoldMsForDistance(MoveRun, float64(distM)-1.0, 320, 500)
}

func signedTurn(x, mid, mag int) int {
	if x < mid {
		return -mag
	}
	return mag
}

func adaptiveApproachHoldMs(baseMs, distM, targetY, frameH int) int {
	switch {
	case distM >= 10:
		return max(baseMs, 650)
	case distM >= 6:
		return max(baseMs, 450)
	case distM >= 0:
		return 280
	case targetY < frameH*155/720:
		return 240
	default:
		return max(baseMs, 450)
	}
}

func homingHUDExcludes(lay Layout, w, h int) []contract.Rect {
	sx, sy := func(v int) int { return v * w / 1280 }, func(v int) int { return v * h / 720 }
	mm := contract.RectFromArray(lay.Minimap.MaskRect)
	return []contract.Rect{
		{X: sx(mm.X), Y: sy(mm.Y), W: sx(max(mm.W, 230)), H: sy(max(mm.H, 250))},
		{X: sx(1140), Y: 0, W: sx(140), H: sy(120)}, {X: 0, Y: sy(480), W: sx(250), H: sy(240)},
		{X: sx(1090), Y: sy(470), W: sx(190), H: sy(250)}, {X: 0, Y: 0, W: w, H: sy(45)}, {X: 0, Y: sy(680), W: w, H: h - sy(680)},
	}
}

func (h *WorldMarkerHomingSkill) locateHomingTarget(sess *platform.Session, img *image.RGBA, markerTpl *vision.GrayTemplate, opts HomingOptions, exclude []contract.Rect) (contract.Point, int, bool, bool) {
	searchROI := opts.FloatingROI
	if searchROI.Empty() {
		b := img.Bounds()
		searchROI = contract.Rect{X: 0, Y: 0, W: b.Dx(), H: b.Dy()}
	}
	if markerTpl != nil && markerTpl.Valid {
		res := vision.MatchTemplateNCC(img, searchROI, markerTpl, h.cfg.Camera.MarkerMinConfidence, exclude, 1)
		if res.Hit {
			if !opts.RequireGoldRing || countGoldPixels(img, res.Center, 28) >= 6 {
				distM := -1
				if d, _, ok := h.ocrDistanceMarkerExcluding(img, contract.Rect{X: res.Center.X - 45, Y: res.Center.Y + 6, W: 90, H: 34}, 60, nil); ok {
					distM = d
					if distM <= 4 && opts.EngageAttackClose {
						_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
					}
				}
				return res.Center, distM, true, false
			}
			return res.Center, -1, true, true
		}
	}
	// Color-agnostic DoG + asymmetric reticle-orbit ellipse (rx=470, ry_up=244, ry_down=188) off-screen waypoint fallback.
	el := h.act.Layout().OffscreenEllipse
	if off := vision.DetectOffscreenIndicator(img, vision.OffscreenEllipseSpec{
		CenterX: el.Center[0], CenterY: el.Center[1],
		Rx: el.Rx, RyUp: el.RyUp, RyDown: el.RyDown,
		BandMin: el.BandMin, BandMax: el.BandMax,
	}); off.Hit {
		return off.Center, -1, true, true
	}
	// Fallback to on-screen distance indicator ("18m") when edge-clamped/scaled marker misses template NCC.
	if distM, pt, ok := h.ocrDistanceMarkerExcluding(img, searchROI, 60, exclude); ok {
		if distM <= 4 && opts.EngageAttackClose {
			_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
		}
		return pt, distM, true, false
	}
	// 部分副本战后无 HUD 指示器，仅在 3D 场景悬浮发光「∞」莫比乌斯环领奖信标，启用几何兜底寻路。
	if opts.FallbackMobiusBillboard {
		if mb := vision.DetectMobiusRewardBillboard(img, exclude); mb.Hit {
			return mb.Center, -1, true, false
		}
	}
	if len(opts.InteractTerms) > 0 {
		if ln, _, ok := h.eng.MatchKeywords(img, searchROI, contract.AnchorCenter, opts.InteractTerms); ok {
			return ln.Box.Center(), 0, true, false
		}
	}
	return contract.Point{}, -1, false, false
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
