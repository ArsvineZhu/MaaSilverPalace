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

// UnstuckSkill executes a 3-phase vault & strafe escape when marker/frame displacement stalls.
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

func (u *UnstuckSkill) Reset() {
	u.hasLast = false
	u.streak = 0
	u.phase = 0
}

func (u *UnstuckSkill) ObserveAndRecover(sess *platform.Session, markerPt contract.Point) (UnstuckAction, error) {
	return u.ObserveAndRecoverMode(sess, markerPt, false)
}

func (u *UnstuckSkill) ObserveAndRecoverMode(sess *platform.Session, markerPt contract.Point, noVault bool) (UnstuckAction, error) {
	if u.hasLast {
		dist := math.Hypot(float64(markerPt.X-u.lastPt.X), float64(markerPt.Y-u.lastPt.Y))
		if dist < float64(u.cfg.StuckPixelEps) {
			u.streak++
		} else {
			u.streak = 0
			u.phase = 0
		}
	}
	u.lastPt = markerPt
	u.hasLast = true

	if u.streak < max(u.cfg.StuckStreakLimit, 1) {
		return UnstuckNone, nil
	}
	u.streak = 0
	u.phase++
	backMs := u.act.Layout().Timing.UnstuckBackMs
	strafeMs := u.cfg.StrafeHoldMs

	if noVault {
		// Flat-arena recovery (e.g. post-combat reward beacon): sidestep gently without jumping or wide retreat.
		gentleStrafe := min(max(strafeMs/2, 240), 340)
		switch u.phase {
		case 1:
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentleStrafe)
		case 2:
			return UnstuckRecovered, u.act.StepMove(sess, MoveLeft, gentleStrafe)
		case 3:
			_ = u.act.StepMove(sess, MoveBackward, min(backMs, 240))
			return UnstuckRecovered, u.act.StepMove(sess, MoveRight, gentleStrafe)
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
}

// WorldMarkerHomingSkill steers toward an on-screen floating marker until the interact prompt appears.
type WorldMarkerHomingSkill struct {
	eng     *vision.Engine
	act     *Actuators
	servo   *CameraServo
	unstuck *UnstuckSkill
	cfg     config.C3Config
}

func NewWorldMarkerHomingSkill(eng *vision.Engine, act *Actuators, servo *CameraServo, cfg config.C3Config) *WorldMarkerHomingSkill {
	return &WorldMarkerHomingSkill{
		eng:     eng,
		act:     act,
		servo:   servo,
		unstuck: NewUnstuckSkill(act, cfg.Locomotion),
		cfg:     cfg,
	}
}

func (h *WorldMarkerHomingSkill) Run(sess *platform.Session, opts HomingOptions) (bool, error) {
	h.unstuck.Reset()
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
	if frameW <= 0 {
		frameW = 1280
	}
	if frameH <= 0 {
		frameH = 720
	}
	hudExcludes := homingHUDExcludes(h.act.Layout(), frameW, frameH)
	maxMisses := opts.MaxConsecutiveMisses
	if maxMisses <= 0 {
		maxMisses = 6
	}
	consecutiveMisses := 0
	pitchLevelCount := 0
	justSteppedForward := false
	interacted := false

	loopErr := h.act.WithLease(sess, func() error {
		for range maxSteps {
			if sess.Stopping() {
				return contract.NewFault(contract.ErrCancelled, "homing cancelled")
			}
			img, err := sess.Capture()
			if err != nil {
				return err
			}
			if _, _, hit := h.eng.MatchKeywords(img, opts.InteractROI, opts.InteractAnchor, opts.InteractTerms); hit {
				if err := h.act.TapInteract(sess); err != nil {
					return err
				}
				interacted = true
				return nil
			}

			targetPt, distM, found, behindTurn := h.locateHomingTarget(sess, img, markerTpl, opts, hudExcludes)
			if behindTurn {
				consecutiveMisses = 0
				justSteppedForward = false
				turnDx := 360
				if targetPt.X < frameW/2 {
					turnDx = -360
				}
				if err := h.act.RotateCamera(sess, turnDx, 0); err != nil {
					return err
				}
				continue
			}
			if !found {
				consecutiveMisses++
				justSteppedForward = false
				if opts.SearchYawOnMiss && h.servo != nil && consecutiveMisses < maxMisses {
					_ = h.act.RotateCamera(sess, 640, 0)
					_ = sess.SleepInterruptible(200 * time.Millisecond)
					continue
				}
				if consecutiveMisses >= maxMisses {
					return nil
				}
				_ = sess.SleepInterruptible(220 * time.Millisecond)
				continue
			}
			consecutiveMisses = 0

			// Off-screen horizontally clamped HUD indicator (< book / book >): turn decisively without walking or triggering unstuck.
			leftEdge := frameW * 250 / 1280
			rightEdge := frameW * 1030 / 1280
			if targetPt.X < leftEdge || targetPt.X > rightEdge {
				justSteppedForward = false
				turnDx := 680
				if targetPt.X < leftEdge {
					turnDx = -680
				}
				if err := h.act.RotateCamera(sess, turnDx, 0); err != nil {
					return err
				}
				continue
			}

			// Marker flipped below/behind the player: step back gently once after an overshoot, else spin around.
			if targetPt.Y > frameH*500/720 {
				if justSteppedForward {
					justSteppedForward = false
					if err := h.act.StepMove(sess, MoveBackward, 240); err != nil {
						return err
					}
					_ = sess.SleepInterruptible(160 * time.Millisecond)
					continue
				}
				turnDx := 920
				if targetPt.X < frameW/2 {
					turnDx = -920
				}
				if err := h.act.RotateCamera(sess, turnDx, 0); err != nil {
					return err
				}
				continue
			}

			// Steep pitch-down hides XXm and clamps marker to top HUD ellipse (y < 150): gently level pitch up once/twice.
			if distM < 0 && targetPt.Y < frameH*150/720 && pitchLevelCount < 2 {
				pitchLevelCount++
				_ = h.act.RotateCamera(sess, 0, -180)
			}

			// Third-person character stands slightly left of screen center (~610px at 1280w); align horizontally first.
			aimCenterX := frameW * 610 / 1280
			aligned, err := h.servo.StepScreenTrackingTarget(sess, targetPt.X, aimCenterX)
			if err != nil {
				return err
			}
			if !aligned {
				justSteppedForward = false
				continue
			}

			moveMs := adaptiveApproachHoldMs(stepMs, distM, targetPt.Y, frameH)
			if err := h.act.StepMove(sess, MoveForward, moveMs); err != nil {
				return err
			}
			justSteppedForward = true

			act, err := h.unstuck.ObserveAndRecoverMode(sess, targetPt, opts.DisableVault)
			if err != nil || act == UnstuckEscalateTeleport {
				return err
			}
		}
		return nil
	})
	return interacted, loopErr
}

func adaptiveApproachHoldMs(baseMs, distM, targetY, frameH int) int {
	switch {
	case distM >= 10:
		return max(baseMs, 500)
	case distM >= 6:
		return max(min(baseMs, 380), 300)
	case distM >= 0:
		return 210
	case targetY < frameH*155/720:
		// No distance text + marker clamped to top ring => close range (~2-5m) or steep angle: use short precise nudges.
		return 220
	default:
		return min(baseMs, 320)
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
		// stride=1 eliminates 1px odd/even parity misses on crisp 26x18 HUD icons (verified 22/22 live frames >= 0.709).
		res := vision.MatchTemplateNCC(img, searchROI, markerTpl, h.cfg.Camera.MarkerMinConfidence, exclude, 1)
		if res.Hit {
			if !opts.RequireGoldRing || countGoldPixels(img, res.Center, 28) >= 6 {
				distM := -1
				distROI := contract.Rect{X: res.Center.X - 45, Y: res.Center.Y + 6, W: 90, H: 34}
				if d, _, ok := h.ocrDistanceMarker(img, distROI, 60); ok {
					distM = d
					if distM <= 4 && opts.EngageAttackClose {
						_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
					}
				}
				return res.Center, distM, true, false
			}
			return res.Center, -1, false, true
		}
		// When a dedicated marker template is configured, never fall back to whole-screen XXm OCR
		// (which would falsely lock onto tracked side-quest markers like 819m).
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
		m := reDistanceMeters.FindStringSubmatch(ln.Text)
		if len(m) == 2 {
			if val, convErr := strconv.Atoi(m[1]); convErr == nil {
				if maxMeters > 0 && val > maxMeters {
					continue
				}
				return val, ln.Box.Center(), true
			}
		}
	}
	return 0, contract.Point{}, false
}

func countGoldPixels(img *image.RGBA, center contract.Point, half int) int {
	b := img.Bounds()
	x0 := max(center.X-half, 0)
	y0 := max(center.Y-half, 0)
	x1 := min(center.X+half, b.Dx())
	y1 := min(center.Y+half, b.Dy())
	var count int
	for y := y0; y < y1; y++ {
		off := y * img.Stride
		for x := x0; x < x1; x++ {
			p := off + x*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			if h >= 14 && h <= 38 && s >= 110 && v >= 165 {
				count++
			}
		}
	}
	return count
}

type CombatOutcome string

const (
	CombatVictory CombatOutcome = "victory"
	CombatDefeat  CombatOutcome = "defeat"
	CombatTimeout CombatOutcome = "timeout"
	CombatStopped CombatOutcome = "stopped"
)

type CombatKernelConfig struct {
	Timeout         time.Duration
	MainDPSSlot     int
	AttackHoldMs    int
	AttackBursts    int
	IncludeSkill    bool
	IncludeUltimate bool
	CheckTerminal   func(img *image.RGBA, tick int) (CombatOutcome, bool)
}

// CombatKernel runs the zero-OCR 20-30Hz hot combat loop using QTESensor + RadarSensor + Actuators.
type CombatKernel struct {
	act   *Actuators
	qte   *QTESensor
	radar *RadarSensor
	servo *CameraServo
	cfg   config.C3CombatConfig
}

func NewCombatKernel(act *Actuators, qte *QTESensor, radar *RadarSensor, servo *CameraServo, cfg config.C3CombatConfig) *CombatKernel {
	return &CombatKernel{act: act, qte: qte, radar: radar, servo: servo, cfg: cfg}
}

func (ck *CombatKernel) Run(sess *platform.Session, kcfg CombatKernelConfig) (CombatOutcome, error) {
	timeout := kcfg.Timeout
	if timeout <= 0 {
		timeout = time.Duration(ck.cfg.MaxArenaDurationS * float64(time.Second))
	}
	deadline := time.Now().Add(timeout)
	poll := time.Duration(ck.act.Layout().Timing.CombatPollS * float64(time.Second))
	if poll <= 0 {
		poll = 45 * time.Millisecond
	}

	outcome := CombatTimeout
	loopErr := ck.act.WithLease(sess, func() error {
		if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 {
			_ = ck.act.SwitchPartySlot(sess, kcfg.MainDPSSlot)
		}

		lastGapClose := time.Time{}
		lastRadarDefense := time.Time{}
		for tick := 0; time.Now().Before(deadline); tick++ {
			if sess.Stopping() {
				outcome = CombatStopped
				return nil
			}
			img, err := sess.Capture()
			if err != nil {
				outcome = CombatStopped
				return err
			}
			if kcfg.CheckTerminal != nil && tick%8 == 0 {
				if out, done := kcfg.CheckTerminal(img, tick); done {
					outcome = out
					return nil
				}
			}

			cue := ck.qte.Detect(img)
			switch cue {
			case QTEParry:
				_ = ck.act.TapParry(sess)
				continue
			case QTEDodge:
				_ = ck.act.TapDodge(sess)
				continue
			case QTEParryPreAlert, QTEDodgePreAlert:
				// Aggressive short LMB poke while keeping reaction window open for the imminent QTE flash.
				_ = ck.act.TapAttack(sess, min(max(kcfg.AttackHoldMs, 35), 45))
				_ = sess.SleepInterruptible(poll)
				continue
			case QTENone:
			}

			rd := ck.radar.Read(img, sess.Viewport())
			if time.Since(lastRadarDefense) > 650*time.Millisecond {
				switch rd.Cue {
				case RadarCueParry:
					lastRadarDefense = time.Now()
					_ = ck.act.TapParry(sess)
					continue
				case RadarCueDodge:
					lastRadarDefense = time.Now()
					_ = ck.act.TapDodge(sess)
					continue
				case RadarCueTarget, RadarCueNone:
				}
			}

			if rd.HasEnemy && !rd.InMelee && time.Since(lastGapClose) > 900*time.Millisecond {
				if ck.servo != nil {
					_ = ck.servo.RotateToYaw(sess, rd.BearingDeg)
				}
				_ = ck.act.TapDodge(sess)
				_ = ck.act.StepMove(sess, MoveForward, 240)
				lastGapClose = time.Now()
			}

			bursts := kcfg.AttackBursts
			if bursts <= 0 {
				bursts = 3
			}
			_ = ck.act.CombatBurst(sess, BurstPlan{
				LockOn:       tick%6 == 0,
				AttackClicks: bursts,
				AttackHoldMs: kcfg.AttackHoldMs,
				CastSkill:    kcfg.IncludeSkill && tick%3 == 0,
				CastUlt:      kcfg.IncludeUltimate && tick%7 == 0,
			})
			if kcfg.MainDPSSlot >= 1 && kcfg.MainDPSSlot <= 4 && tick%10 == 9 {
				_ = ck.act.SwitchPartySlot(sess, kcfg.MainDPSSlot)
			}
		}
		return nil
	})
	return outcome, loopErr
}
