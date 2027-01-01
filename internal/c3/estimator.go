package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type MotionEstimate struct {
	DistMeters  float64
	HasDist     bool
	FlowMag     float64
	FlowConf    float64
	ProgressM   float64
	Stuck       bool
	StuckStreak int
}

// MovementEstimator fuses XXm OCR distance, calibrated speed dead-reckoning, compass yaw,
// and 2D optical flow (EstimateShift2D) so clean straight runs never trigger false stuck vaults.
type MovementEstimator struct {
	cal         *MotionCalibrator
	stuckLimit  int
	hasPrevDist bool
	prevDist    float64
	hasPrevYaw  bool
	prevYaw     float64
	stuckStreak int
}

func NewMovementEstimator(cal *MotionCalibrator, stuckStreakLimit int) *MovementEstimator {
	return &MovementEstimator{
		cal:        cal,
		stuckLimit: max(stuckStreakLimit, 2),
	}
}

func (me *MovementEstimator) Reset() {
	me.hasPrevDist = false
	me.hasPrevYaw = false
	me.stuckStreak = 0
}

func (me *MovementEstimator) Observe(
	prev, curr *image.RGBA,
	distMeters float64,
	hasDist bool,
	yawDeg float64,
	mode MoveMode,
	dt time.Duration,
) MotionEstimate {
	est := MotionEstimate{DistMeters: distMeters, HasDist: hasDist}

	if prev != nil && curr != nil {
		b := curr.Bounds()
		// Avatar-masked peripheral + lower-right floor flow & FOE radial divergence
		// (prevents static over-shoulder avatar body from locking ZNCC peak to (0,0)).
		pf := vision.EstimatePeripheralFlow(prev, curr, vision.DefaultAvatarMask(b.Dx(), b.Dy()), 28)
		est.FlowMag = max(pf.MeanShiftPx, max(pf.Divergence, 0))
		est.FlowConf = pf.Confidence
	}

	yawScale := 1.0
	if me.hasPrevYaw && !math.IsNaN(yawDeg) {
		dYaw := math.Abs(ShortestAngleDiff(me.prevYaw, yawDeg))
		yawScale = math.Max(0.2, math.Cos(dYaw*math.Pi/180.0))
	}
	if !math.IsNaN(yawDeg) {
		me.prevYaw = yawDeg
		me.hasPrevYaw = true
	} else {
		me.hasPrevYaw = false
	}

	var predProgress float64
	if me.cal != nil && dt > 0 {
		predProgress = me.cal.SpeedFor(mode) * dt.Seconds() * yawScale
	}

	distProgress := 0.0
	hadDistance := me.hasPrevDist
	if hasDist && hadDistance && math.Abs(me.prevDist-distMeters) > max(3, predProgress*1.5+2) {
		// Reject a jump until the next real reading confirms it.
		hasDist = false
		est.HasDist = false
	}
	if hasDist && hadDistance {
		distProgress = me.prevDist - distMeters
		if distProgress > 0.5 && me.cal != nil && dt > 0 {
			me.cal.RecordLeg(mode, distProgress, dt)
		}
	} else if !hasDist && hadDistance && est.FlowConf >= 0.25 && est.FlowMag >= 2.5 {
		est.DistMeters = max(me.prevDist-predProgress, 0)
		est.HasDist = true
		distProgress = predProgress
	}
	// Predicted distances never become the reference for speed calibration.
	if hasDist {
		me.prevDist = distMeters
		me.hasPrevDist = true
	} else {
		me.hasPrevDist = false
	}
	est.ProgressM = distProgress

	// Gated stuck detection: require BOTH low visual flow AND non-decreasing distance.
	movingVisually := est.FlowConf >= 0.20 && est.FlowMag >= 2.2
	closingDist := distProgress >= 0.35
	knownStill := est.FlowConf >= 0.20 && est.FlowMag < 2.2
	knownNoProgress := hasDist && hadDistance && distProgress < 0.35
	switch {
	case movingVisually || closingDist:
		me.stuckStreak = 0
	case knownStill && knownNoProgress:
		me.stuckStreak++
	case knownStill && !hasDist:
		me.stuckStreak++
	default:
		// Missing texture or a first distance sample cannot establish a stall.
		me.stuckStreak = 0
	}
	est.StuckStreak = me.stuckStreak
	est.Stuck = me.stuckStreak >= me.stuckLimit
	return est
}
