package c3

import (
	"fmt"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
	"image"
)

// HomingOptions 配置 3D 悬浮路标趋近的模板、交互判定、步长与莫比乌斯环兜底参数。
type HomingOptions struct {
	MarkerTemplateRel    string
	InteractROI          contract.Rect
	InteractAnchor       contract.AnchorMode
	InteractTerms        map[string][]string
	FloatingROI          contract.Rect
	StepHoldMs, MaxSteps int
	MaxConsecutiveMisses int
	RequireGoldRing      bool
	SearchYawOnMiss      bool
	EngageAttackClose    bool
	DisableVault         bool
	AllowMount           bool
	CenterTarget         bool
	MarkerOnly           bool
}

// WorldMarkerHomingSkill 结合标定步速、镜头伺服与光流卡死检测，引导角色趋近并交互 3D 悬浮路标。
type WorldMarkerHomingSkill struct {
	eng        *vision.Engine
	act        *Actuators
	servo      *CameraServo
	unstuck    *UnstuckSkill
	calibrator *MotionCalibrator
	estimator  *MovementEstimator
	cfg        config.C3Config
}

// NewWorldMarkerHomingSkill 创建 3D 路标趋近技能实例。
func NewWorldMarkerHomingSkill(eng *vision.Engine, act *Actuators, servo *CameraServo, cfg config.C3Config) *WorldMarkerHomingSkill {
	userDir := ""
	if eng != nil && eng.Session() != nil {
		userDir = eng.Session().Paths().UserDataDir
	}
	cal := NewMotionCalibrator(userDir, cfg.Calibration)
	if servo != nil && cal.Profile().Calibrated {
		servo.SetDegPerPx(cal.Profile().YawDegPerPx)
	}
	return &WorldMarkerHomingSkill{
		eng: eng, act: act, servo: servo,
		unstuck: NewUnstuckSkill(act, cfg.Locomotion), calibrator: cal,
		estimator: NewMovementEstimator(cal, cfg.Locomotion.StuckStreakLimit),
		cfg:       cfg,
	}
}

// homingSteering uses a wider heading tolerance while moving. Small corrections
// can be applied with forward held; a large heading error requires a turn first.
func homingSteering(bearing float64, moving bool) (turn float64, advance bool) {
	limit := 10.0
	if moving {
		limit = 25
	}
	if math.Abs(bearing) > limit {
		if moving {
			return 0, false
		}
		return clampFloat(bearing, -75, 75), false
	}
	if math.Abs(bearing) < 2 {
		return 0, true
	}
	return clampFloat(bearing*0.65, -16, 16), true
}

// Run observes the target and minimap while steering and moving.
//
//nolint:gocyclo // The single loop coordinates frame age, key ownership and movement recovery.
func (h *WorldMarkerHomingSkill) Run(sess *platform.Session, opts HomingOptions) (bool, error) {
	if _, err := EnsureYawCalibration(sess, h.eng, h.act, h.servo, h.calibrator, false); err != nil {
		return false, err
	}
	var tpl *vision.GrayTemplate
	if opts.MarkerTemplateRel != "" {
		tpl, _ = h.eng.LoadTemplate(opts.MarkerTemplateRel, 0)
	}
	if opts.MarkerOnly && (tpl == nil || !tpl.Valid) {
		return false, fmt.Errorf("缺少有效的路标模板")
	}
	var interactionKeys []*vision.GrayTemplate
	for _, name := range []string{"prologue/f_keycap.png", "prologue/f_interact.png", "prologue/f_interact_en.png"} {
		if key, err := h.eng.LoadTemplate(name, 0); err == nil && key.Valid {
			interactionKeys = append(interactionKeys, key)
		}
	}
	if len(interactionKeys) == 0 {
		return false, fmt.Errorf("缺少交互按键模板")
	}
	w, height := sess.FrameSize()
	if w <= 0 || height <= 0 {
		w, height = 1280, 720
	}
	exclude := HomingHUDExcludes(h.act.Layout(), w, height)
	steps := opts.MaxSteps
	if steps <= 0 {
		steps = h.cfg.Locomotion.MaxApproachSteps
	}
	if steps <= 0 {
		return false, fmt.Errorf("路标趋近步数无效")
	}
	budget := time.Duration(steps) * time.Duration(max(opts.StepHoldMs, 750)) * time.Millisecond
	deadline := time.Now().Add(time.Duration(steps) * 4 * time.Second)
	h.unstuck.Reset()
	h.estimator.Reset()
	h.servo.ResetTracking()

	var moving, reached bool
	var started, lastSeen, movementLimit time.Time
	var mounted, changedMount, initialized bool
	var travel time.Duration
	var distanceTravel time.Duration
	lastDistance := -1
	var moveHold *platform.TimedKeyHold
	var flowFrame, turnFrame *image.RGBA
	var flowAt time.Time
	var turnDX, measuredTurns, misses, turns, rearSide int
	stop := func() error {
		if !moving {
			return nil
		}
		moving = false
		elapsed := min(time.Since(started), movementLimit.Sub(started))
		travel += elapsed
		distanceTravel += elapsed
		return moveHold.End()
	}
	err := h.act.WithLease(sess, func() error {
		defer func() {
			_ = stop()
			if changedMount {
				_ = h.act.ToggleMount(sess)
			}
			_ = h.calibrator.Save()
		}()
		for time.Now().Before(deadline) && travel < budget {
			if moving && travel+time.Since(started) >= budget {
				break
			}
			if sess.Stopping() {
				return contract.NewFault(contract.ErrCancelled, "homing cancelled")
			}
			img, err := sess.Capture()
			if err != nil {
				return err
			}
			now := time.Now()
			if moving && moveHold.Expired() {
				if err := stop(); err != nil {
					return err
				}
				flowFrame = nil
				h.estimator.Reset()
			}
			if moving && !h.act.bus.VerifyForeground() {
				return contract.NewFault(contract.ErrControllerFailed, "游戏窗口失去焦点")
			}
			if !initialized {
				walk, mount := DetectWalkAndMount(h.eng, img, h.act.Layout())
				mounted, initialized = mount, true
				if walk {
					if err := h.act.ToggleWalk(sess); err != nil {
						return err
					}
				}
			}
			// Interaction takes priority even if the marker is no longer centered.
			if interactionKeyVisible(img, sess, interactionKeys) {
				if err := stop(); err != nil {
					return err
				}
				if _, _, hit := h.eng.MatchKeywords(img, opts.InteractROI, opts.InteractAnchor, opts.InteractTerms); hit {
					reached = true
					return h.act.TapInteract(sess)
				}
			}
			if turnFrame != nil {
				h.updateHomingTurn(sess, turnFrame, img, turnDX)
				turnFrame = nil
			}
			obs := h.observeHoming(sess, img, tpl, opts, exclude, now, !moving)
			pt, found, orbit, azimuth := obs.target, obs.found, obs.orbit, obs.azimuth
			if !found {
				misses++
				if moving && !lastSeen.IsZero() && now.Sub(lastSeen) < 350*time.Millisecond {
					if err := sess.SleepInterruptible(70 * time.Millisecond); err != nil {
						return err
					}
					continue
				}
				if err := stop(); err != nil {
					return err
				}
				flowFrame = nil
				lastDistance, distanceTravel = -1, 0
				done, err := h.handleMissSearch(sess, opts, misses, max(opts.MaxConsecutiveMisses, 6))
				if err != nil {
					return err
				}
				if done {
					return fmt.Errorf("未找到可确认的路标")
				}
				continue
			}
			misses, lastSeen = 0, now
			if !moving && obs.distance >= 0 {
				if lastDistance >= 0 && distanceTravel >= 200*time.Millisecond {
					mode := MoveRun
					if mounted {
						mode = MoveMountTrot
					}
					progress := float64(lastDistance - obs.distance)
					if progress > 0.5 && progress <= h.calibrator.SpeedFor(mode)*distanceTravel.Seconds()*1.5+2 {
						h.calibrator.RecordLeg(mode, progress, distanceTravel)
					}
				}
				lastDistance, distanceTravel = obs.distance, 0
			}
			bearing := azimuth
			if !orbit {
				bearing = math.Atan2(float64(pt.X)-float64(w)/2, h.servo.FocalPx(height)) * 180 / math.Pi
			}
			// At the rear pole, keep the chosen turn direction across frames.
			if math.Abs(bearing) >= 150 {
				if rearSide == 0 {
					rearSide = 1
					if bearing < 0 {
						rearSide = -1
					}
				}
				bearing = math.Abs(bearing) * float64(rearSide)
			} else if math.Abs(bearing) < 120 {
				rearSide = 0
			}
			wasMoving := moving
			turn, advance := homingSteering(bearing, moving)
			if orbit {
				advance = false
				turn = math.Copysign(30, bearing)
			}
			if !advance && moving {
				if err := stop(); err != nil {
					return err
				}
				turn, _ = homingSteering(bearing, false)
				if orbit {
					turn = math.Copysign(30, bearing)
				}
			}
			if !advance {
				turns++
				if turns > 16 {
					return fmt.Errorf("路标转向后仍未对准")
				}
				dx := h.servo.PxForDeg(turn)
				if !wasMoving && measuredTurns < 2 && math.Abs(turn) >= 12 && dx != 0 {
					turnFrame, turnDX = vision.CloneRGBA(img), dx
					measuredTurns++
				}
				if err := h.servo.rotateTracked(sess, dx); err != nil {
					return err
				}
				flowFrame = nil
				h.estimator.Reset()
				continue
			}
			turns = 0
			if moving && !movementLimit.IsZero() && now.After(movementLimit) {
				if err := stop(); err != nil {
					return err
				}
				continue
			}
			if opts.AllowMount && obs.distance >= 0 {
				wantMount := float64(obs.distance) >= nonZeroOr(h.cfg.Calibration.MountThresholdM, 40)
				wantDismount := float64(obs.distance) <= nonZeroOr(h.cfg.Calibration.DismountThresholdM, 12)
				if (!mounted && wantMount) || (mounted && wantDismount) {
					if err := stop(); err != nil {
						return err
					}
					if err := h.act.ToggleMount(sess); err != nil {
						return err
					}
					mounted = !mounted
					changedMount = !changedMount
					if err := sess.SleepInterruptible(700 * time.Millisecond); err != nil {
						return err
					}
					continue
				}
			}
			if !moving {
				started = time.Now()
				// Bound a run so expensive OCR cannot carry the character indefinitely.
				duration := 1200 * time.Millisecond
				if obs.distance < 0 {
					duration = 500 * time.Millisecond
				} else {
					mode := MoveRun
					if mounted {
						mode = MoveMountTrot
					}
					duration = time.Duration(h.calibrator.HoldMsForDistance(mode, float64(obs.distance)-2, 150, 1200)) * time.Millisecond
				}
				movementLimit = started.Add(duration)
				var err error
				moveHold, err = h.act.bus.BeginTimedHold(sess, h.act.Layout().Keymap.Forward, duration)
				if err != nil {
					return err
				}
				moving = true
				sess.Diag().Emit("homing", "forward_started", map[string]any{"bearing": bearing})
			}
			if turn != 0 {
				if err := h.servo.TurnByDeg(sess, clampFloat(turn, -3, 3)); err != nil {
					return err
				}
			}
			// Sample progress over a useful interval, leaving forward held during capture.
			if flowFrame == nil || now.Sub(flowAt) >= 900*time.Millisecond {
				distance := obs.distance
				yaw := math.NaN()
				if obs.hasYaw {
					yaw = obs.yaw
				}
				mode := MoveRun
				if mounted {
					mode = MoveMountTrot
				}
				if flowFrame != nil {
					est := h.estimator.Observe(flowFrame, img, float64(distance), distance >= 0, yaw, mode, now.Sub(flowAt))
					if est.Stuck {
						if err := stop(); err != nil {
							return err
						}
						action, err := h.unstuck.TriggerRecovery(sess, opts.DisableVault)
						if err != nil {
							return err
						}
						if action == UnstuckEscalateTeleport {
							return fmt.Errorf("路标趋近受阻，脱困次数已用尽")
						}
						flowFrame = nil
						h.estimator.Reset()
						continue
					}
				} else {
					h.estimator.Observe(nil, img, float64(distance), distance >= 0, yaw, mode, 0)
				}
				flowFrame, flowAt = vision.CloneRGBA(img), now
			}
			if err := sess.SleepInterruptible(70 * time.Millisecond); err != nil {
				return err
			}
		}
		return fmt.Errorf("未在移动预算内找到交互提示")
	})
	return reached, err
}

// updateHomingTurn compares two stationary frames and adjusts the shared turn rate.
func (h *WorldMarkerHomingSkill) updateHomingTurn(sess *platform.Session, before, after *image.RGBA, dx int) {
	delta, confidence, valid := h.servo.compass.MinimapYawDelta(before, after, sess.Viewport())
	if !valid || confidence < 0.35 || math.Abs(delta) < 3 || delta*float64(dx) <= 0 {
		return
	}
	rate, old := delta/float64(dx), h.servo.DegPerPx()
	if rate < 0.0008 || rate > 0.2 || rate < old*0.5 || rate > old*2 {
		return
	}
	rate = old*0.8 + rate*0.2
	h.servo.SetDegPerPx(rate)
	h.calibrator.SetYawDegPerPx(rate)
}

func (h *WorldMarkerHomingSkill) handleMissSearch(sess *platform.Session, opts HomingOptions, misses, maxMisses int) (bool, error) {
	if opts.SearchYawOnMiss {
		// Two observations per view cover a full turn in six overlapping views.
		maxMisses = min(maxMisses*2, 12)
	}
	if misses >= maxMisses {
		return true, nil
	}
	// A moving or briefly occluded marker gets another observation at the same yaw.
	// The horizontal field of view overlaps at 60 degrees, so successive views
	// cover the circle without repeatedly skipping the same sector.
	if opts.SearchYawOnMiss && h.servo != nil && misses%2 == 0 {
		if err := h.servo.TurnByDeg(sess, 60); err != nil {
			return false, err
		}
	}
	return false, sess.SleepInterruptible(160 * time.Millisecond)
}

// AdaptiveApproachHoldMs 根据目标距离与屏幕高度自适应选择单步前行按键时长。
func AdaptiveApproachHoldMs(baseMs, distM, targetY, frameH int) int {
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
