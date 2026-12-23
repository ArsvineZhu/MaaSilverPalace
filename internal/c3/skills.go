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

var reDistanceMeters = regexp.MustCompile(`(\d{1,3})\s*[mM米]`)

type UnstuckAction int

const (
	UnstuckNone UnstuckAction = iota
	UnstuckRecovered
	UnstuckEscalateTeleport
)

// UnstuckSkill executes a 3-phase vault & strafe escape when marker/flow displacement stalls.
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
	if noVault {
		gentle := min(max(strafeMs/2, 240), 340)
		switch u.phase {
		case 1:
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentle)
		case 2:
			return UnstuckRecovered, u.act.StepMove(sess, MoveLeft, gentle)
		case 3:
			_ = u.act.StepMove(sess, MoveBackward, min(backMs, 240))
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentle)
		default:
			return UnstuckEscalateTeleport, nil
		}
	}
	switch u.phase {
	case 1:
		return UnstuckRecovered, u.act.Vault(sess)
	case 2:
		_ = u.act.StepMove(sess, MoveBackward, backMs)
		_ = u.act.StepMove(sess, MoveRight, strafeMs)
		return UnstuckRecovered, u.act.Vault(sess)
	case 3:
		_ = u.act.StepMove(sess, MoveBackward, backMs)
		_ = u.act.StepMove(sess, MoveLeft, strafeMs)
		return UnstuckRecovered, u.act.Vault(sess)
	default:
		return UnstuckEscalateTeleport, nil
	}
}

type HomingOptions struct {
	MarkerTemplateRel    string
	InteractROI          contract.Rect
	InteractAnchor       contract.AnchorMode
	InteractTerms        map[string][]string
	FloatingROI          contract.Rect
	StepHoldMs           int
	MaxSteps             int
	MaxConsecutiveMisses int
	RequireGoldRing      bool
	SearchYawOnMiss      bool
	EngageAttackClose    bool
	DisableVault         bool
	AllowMount           bool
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
		unstuck:    NewUnstuckSkill(act, cfg.Locomotion),
		calibrator: cal,
		estimator:  NewMovementEstimator(cal, cfg.Locomotion.StuckStreakLimit),
		cfg:        cfg,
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

			targetPt, distM, found, behindTurn := h.locateHomingTarget(sess, img, markerTpl, opts, hudExcludes)
			if behindTurn {
				consecutiveMisses, justSteppedForward, prevFrame = 0, false, nil
				if err := h.act.RotateCamera(sess, signedTurn(targetPt.X, frameW/2, 360), 0); err != nil {
					return err
				}
				continue
			}
			if !found {
				consecutiveMisses++
				justSteppedForward, prevFrame = false, nil
				if h.handleMissSearch(sess, opts, consecutiveMisses, maxMisses, &blindPitchReset) {
					return nil
				}
				continue
			}
			consecutiveMisses = 0

			if justSteppedForward && prevFrame != nil {
				yaw, _, _ := h.servo.compass.ReadYawMode(img, sess.Viewport(), false)
				if h.estimator.Observe(prevFrame, img, float64(distM), distM >= 0, yaw, lastStepMode, lastStepDur).Stuck {
					act, recErr := h.unstuck.TriggerRecovery(sess, opts.DisableVault)
					if recErr != nil || act == UnstuckEscalateTeleport {
						return recErr
					}
					h.estimator.Reset()
				}
			}

			if targetPt.X < frameW*180/1280 || targetPt.X > frameW*1100/1280 || targetPt.Y > frameH*540/720 {
				handled, err := h.handleEdgeOrOvershoot(sess, targetPt, frameW, frameH, &justSteppedForward)
				prevFrame = nil
				if err != nil {
					return err
				}
				if handled {
					continue
				}
			}
			aligned, err := h.servo.StepScreenTracking2D(sess, targetPt, contract.Point{X: frameW * 610 / 1280, Y: frameH * 310 / 720}, h.cfg.Calibration)
			if err != nil {
				return err
			}
			if !aligned {
				justSteppedForward, prevFrame = false, nil
				continue
			}
			if opts.AllowMount && h.handleAutoMount(sess, distM, &mounted) {
				continue
			}

			prevFrame = vision.CloneRGBA(img)
			mode, moveMs := h.pickStep(stepMs, distM, targetPt.Y, frameH, mounted)
			if mode == MoveSprint || mode == MoveMountGallop {
				err = h.act.SprintForward(sess, moveMs)
			} else {
				err = h.act.StepMove(sess, MoveForward, moveMs)
			}
			if err != nil {
				return err
			}
			lastStepMode, lastStepDur, justSteppedForward = mode, time.Duration(moveMs)*time.Millisecond, true
		}
		return nil
	})
	return interacted, loopErr
}

func (h *WorldMarkerHomingSkill) handleMissSearch(sess *platform.Session, opts HomingOptions, misses, maxMisses int, blindPitchReset *bool) bool {
	if opts.SearchYawOnMiss && h.servo != nil && misses < maxMisses {
		dy := 0
		if !*blindPitchReset && misses == 2 {
			*blindPitchReset, dy = true, -240
		}
		_ = h.act.RotateCamera(sess, 840, dy)
		_ = sess.SleepInterruptible(120 * time.Millisecond)
		return false
	}
	if misses >= maxMisses {
		return true
	}
	_ = sess.SleepInterruptible(160 * time.Millisecond)
	return false
}

func (h *WorldMarkerHomingSkill) handleEdgeOrOvershoot(sess *platform.Session, targetPt contract.Point, frameW, frameH int, justStepped *bool) (bool, error) {
	if targetPt.X < frameW*180/1280 || targetPt.X > frameW*1100/1280 {
		*justStepped = false
		return true, h.act.RotateCamera(sess, signedTurn(targetPt.X, frameW/2, 840), 0)
	}
	if targetPt.Y > frameH*540/720 {
		if *justStepped {
			*justStepped = false
			if err := h.act.StepMove(sess, MoveBackward, 240); err != nil {
				return true, err
			}
			return true, sess.SleepInterruptible(120 * time.Millisecond)
		}
		return true, h.act.RotateCamera(sess, signedTurn(targetPt.X, frameW/2, 920), 0)
	}
	return false, nil
}

func (h *WorldMarkerHomingSkill) handleAutoMount(sess *platform.Session, distM int, mounted *bool) bool {
	if distM < 0 {
		return false
	}
	if !*mounted && float64(distM) >= nonZeroOr(h.cfg.Calibration.MountThresholdM, 40.0) {
		if h.act.ToggleMount(sess) == nil {
			*mounted = true
			_ = sess.SleepInterruptible(1500 * time.Millisecond)
			return true
		}
	} else if *mounted && float64(distM) <= nonZeroOr(h.cfg.Calibration.DismountThresholdM, 12.0) {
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
	sx := func(v int) int { return v * w / 1280 }
	sy := func(v int) int { return v * h / 720 }
	mm := contract.RectFromArray(lay.Minimap.MaskRect)
	return []contract.Rect{
		{X: sx(mm.X), Y: sy(mm.Y), W: sx(max(mm.W, 230)), H: sy(max(mm.H, 250))},
		{X: sx(1140), Y: 0, W: sx(140), H: sy(120)},
		{X: 0, Y: sy(480), W: sx(250), H: sy(240)},
		{X: sx(1090), Y: sy(470), W: sx(190), H: sy(250)},
		{X: 0, Y: 0, W: w, H: sy(45)},
		{X: 0, Y: sy(680), W: w, H: h - sy(680)},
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
				if d, _, ok := h.ocrDistanceMarker(img, contract.Rect{X: res.Center.X - 45, Y: res.Center.Y + 6, W: 90, H: 34}, 60); ok {
					distM = d
					if distM <= 4 && opts.EngageAttackClose {
						_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
					}
				}
				return res.Center, distM, true, false
			}
			return res.Center, -1, false, true
		}
		return contract.Point{}, -1, false, false
	}
	if distM, pt, ok := h.ocrDistanceMarker(img, searchROI, 60); ok {
		if distM <= 4 && opts.EngageAttackClose {
			_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
		}
		return pt, distM, true, false
	}
	if len(opts.InteractTerms) > 0 {
		if ln, _, ok := h.eng.MatchKeywords(img, searchROI, contract.AnchorCenter, opts.InteractTerms); ok {
			return ln.Box.Center(), 0, true, false
		}
	}
	return contract.Point{}, -1, false, false
}

func (h *WorldMarkerHomingSkill) ocrDistanceMarker(img *image.RGBA, roi contract.Rect, maxMeters int) (int, contract.Point, bool) {
	lines, err := h.eng.OCR(img, roi, contract.AnchorCenter, false)
	if err != nil {
		return 0, contract.Point{}, false
	}
	for _, ln := range lines {
		if m := reDistanceMeters.FindStringSubmatch(ln.Text); len(m) == 2 {
			if val, convErr := strconv.Atoi(m[1]); convErr == nil && (maxMeters <= 0 || val <= maxMeters) {
				return val, ln.Box.Center(), true
			}
		}
	}
	return 0, contract.Point{}, false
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
