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
	minimapExclude := []contract.Rect{contract.RectFromArray(h.act.Layout().Minimap.MaskRect)}
	maxMisses := opts.MaxConsecutiveMisses
	if maxMisses <= 0 {
		maxMisses = 3
	}
	consecutiveMisses := 0
	frameW, frameH := sess.FrameSize()
	if frameH <= 0 {
		frameH = 720
	}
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

			targetPt, found, behindTurn := h.locateHomingTarget(sess, img, markerTpl, opts, minimapExclude)
			if behindTurn {
				consecutiveMisses = 0
				turnDx := 260
				if targetPt.X < frameW/2 {
					turnDx = -260
				}
				if err := h.act.RotateCamera(sess, turnDx, 0); err != nil {
					return err
				}
				continue
			}
			if !found {
				consecutiveMisses++
				if opts.SearchYawOnMiss && h.servo != nil && consecutiveMisses < maxMisses {
					_ = h.act.RotateCamera(sess, 420, 0)
					_ = sess.SleepInterruptible(250 * time.Millisecond)
					continue
				}
				if consecutiveMisses >= maxMisses {
					return nil
				}
				_ = sess.SleepInterruptible(250 * time.Millisecond)
				continue
			}
			consecutiveMisses = 0

			if targetPt.Y > frameH*500/720 {
				if err := h.act.StepMove(sess, MoveBackward, 200); err != nil {
					return err
				}
				_ = sess.SleepInterruptible(180 * time.Millisecond)
				continue
			}

			aligned, err := h.servo.StepScreenTracking(sess, targetPt.X)
			if err != nil {
				return err
			}
			if aligned {
				if err := h.act.StepMove(sess, MoveForward, stepMs); err != nil {
					return err
				}
			}
			act, err := h.unstuck.ObserveAndRecover(sess, targetPt)
			if err != nil || act == UnstuckEscalateTeleport {
				return err
			}
		}
		return nil
	})
	return interacted, loopErr
}

func (h *WorldMarkerHomingSkill) locateHomingTarget(sess *platform.Session, img *image.RGBA, markerTpl *vision.GrayTemplate, opts HomingOptions, exclude []contract.Rect) (contract.Point, bool, bool) {
	searchROI := opts.FloatingROI
	if searchROI.Empty() {
		b := img.Bounds()
		searchROI = contract.Rect{X: 0, Y: 0, W: b.Dx(), H: b.Dy()}
	}
	if markerTpl != nil && markerTpl.Valid {
		res := vision.MatchTemplateNCC(img, searchROI, markerTpl, h.cfg.Camera.MarkerMinConfidence, exclude, 2)
		if res.Hit {
			if !opts.RequireGoldRing || countGoldPixels(img, res.Center, 28) >= 6 {
				return res.Center, true, false
			}
			return res.Center, false, true
		}
	}
	if distM, pt, ok := h.ocrDistanceMarker(img, searchROI); ok {
		if distM <= 4 && opts.EngageAttackClose {
			_ = h.act.TapAttack(sess, h.cfg.Combat.BurstClickHoldMs)
		}
		return pt, true, false
	}
	if len(opts.InteractTerms) > 0 {
		if ln, _, ok := h.eng.MatchKeywords(img, searchROI, contract.AnchorCenter, opts.InteractTerms); ok {
			return ln.Box.Center(), true, false
		}
	}
	return contract.Point{}, false, false
}

func (h *WorldMarkerHomingSkill) ocrDistanceMarker(img *image.RGBA, roi contract.Rect) (int, contract.Point, bool) {
	lines, err := h.eng.OCR(img, roi, contract.AnchorCenter, false)
	if err != nil {
		return 0, contract.Point{}, false
	}
	for _, ln := range lines {
		m := reDistanceMeters.FindStringSubmatch(ln.Text)
		if len(m) == 2 {
			if val, convErr := strconv.Atoi(m[1]); convErr == nil {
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
			switch rd.Cue {
			case RadarCueParry:
				_ = ck.act.TapParry(sess)
				continue
			case RadarCueDodge:
				_ = ck.act.TapDodge(sess)
				continue
			case RadarCueTarget, RadarCueNone:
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
