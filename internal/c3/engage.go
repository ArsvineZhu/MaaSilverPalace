package c3

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type EngageOptions struct {
	ArenaMinimap      bool
	OpeningStrikes    int
	LungeMs           int
	CombatCheckROI    contract.Rect
	CombatCheckAnchor contract.AnchorMode
	CombatTerms       map[string][]string
}

type EngageResult struct {
	Engaged       bool
	AggroVerified bool
	Attempts      int
	Err           error
}

// EngageCombatSkill handles passive/back-facing enemies requiring lock-on + opening LMB ("宣战") + aggro verification.
type EngageCombatSkill struct {
	eng       *vision.Engine
	act       *Actuators
	servo     *CameraServo
	radar     *RadarSensor
	hud       *CombatHUDSensor
	cfg       config.C3Config
	captureFn func() (*image.RGBA, error)
	lockOnFn  func() error
	stepFwdFn func(int) error
	attackFn  func(int) error
	sleepFn   func(time.Duration) error
}

func NewEngageCombatSkill(eng *vision.Engine, act *Actuators, servo *CameraServo, radar *RadarSensor, cfg config.C3Config) *EngageCombatSkill {
	lay := DefaultLayout()
	if act != nil {
		lay = act.Layout()
	}
	return &EngageCombatSkill{eng: eng, act: act, servo: servo, radar: radar, hud: NewCombatHUDSensor(lay), cfg: cfg}
}

func (ec *EngageCombatSkill) Engage(sess *platform.Session, opts EngageOptions) EngageResult {
	strikes := max(opts.OpeningStrikes, 2)
	lungeMs := max(opts.LungeMs, 180)
	holdMs := max(ec.cfg.Combat.BurstClickHoldMs, 65)
	capture := func() (*image.RGBA, error) {
		if ec.captureFn != nil {
			return ec.captureFn()
		}
		return sess.Capture()
	}
	sleep := func(d time.Duration) error {
		if ec.sleepFn != nil {
			return ec.sleepFn(d)
		}
		return sess.SleepInterruptible(d)
	}

	var res EngageResult
	body := func() error {
		for attempt := 1; attempt <= 2; attempt++ {
			res.Attempts = attempt
			img, err := capture()
			if err != nil {
				return err
			}
			if ec.isCombatActive(sess, img, opts) {
				res.Engaged, res.AggroVerified = true, true
				return nil
			}
			if ec.radar != nil && ec.servo != nil && sess != nil {
				if rd := ec.radar.ReadMode(img, sess.Viewport(), opts.ArenaMinimap); rd.HasEnemy {
					_ = ec.servo.RotateToYaw(sess, rd.BearingDeg)
				}
			}
			if ec.lockOnFn != nil {
				_ = ec.lockOnFn()
			} else {
				_ = ec.act.TapLockOn(sess)
			}
			if ec.stepFwdFn != nil {
				_ = ec.stepFwdFn(lungeMs)
			} else {
				_ = ec.act.StepMove(sess, MoveForward, lungeMs)
			}
			for range strikes {
				if ec.attackFn != nil {
					_ = ec.attackFn(holdMs)
				} else {
					_ = ec.act.TapAttack(sess, holdMs)
				}
				_ = sleep(90 * time.Millisecond)
			}
			_ = sleep(220 * time.Millisecond)
			if after, aErr := capture(); aErr != nil {
				return aErr
			} else if ec.isCombatActive(sess, after, opts) {
				res.Engaged, res.AggroVerified = true, true
				return nil
			}
		}
		res.Engaged = true
		return nil
	}
	if ec.act != nil && sess != nil {
		res.Err = ec.act.WithLease(sess, body)
	} else {
		res.Err = body()
	}
	return res
}

func (ec *EngageCombatSkill) isCombatActive(sess *platform.Session, img *image.RGBA, opts EngageOptions) bool {
	if img == nil {
		return false
	}
	var vp viewportMapper
	if sess != nil {
		vp = sess.Viewport()
	}
	if ec.hud != nil && ec.hud.InCombatHUD(img, vp) {
		return true
	}
	if ec.radar != nil {
		if rd := ec.radar.ReadMode(img, vp, opts.ArenaMinimap); rd.Cue == RadarCueParry || rd.Cue == RadarCueDodge {
			return true
		}
	}
	if ec.eng != nil && len(opts.CombatTerms) > 0 && !opts.CombatCheckROI.Empty() {
		_, _, hit := ec.eng.MatchKeywords(img, opts.CombatCheckROI, opts.CombatCheckAnchor, opts.CombatTerms)
		return hit
	}
	return false
}
