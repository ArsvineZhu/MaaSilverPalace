package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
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
		// Sample central lower-mid band (avoids minimap top-left and HUD bottom-right/top-right).
		flowROI := contract.Rect{
			X: b.Dx() * 24 / 100,
			Y: b.Dy() * 26 / 100,
			W: b.Dx() * 52 / 100,
			H: b.Dy() * 44 / 100,
		}
		dx, dy, conf := vision.EstimateShift2D(prev, curr, flowROI, 28)
		est.FlowMag = math.Hypot(dx, dy)
		est.FlowConf = conf
	}

	yawScale := 1.0
	if me.hasPrevYaw {
		dYaw := math.Abs(ShortestAngleDiff(me.prevYaw, yawDeg))
		yawScale = math.Max(0.2, math.Cos(dYaw*math.Pi/180.0))
	}
	me.prevYaw = yawDeg
	me.hasPrevYaw = true

	var predProgress float64
	if me.cal != nil && dt > 0 {
		predProgress = me.cal.SpeedFor(mode) * dt.Seconds() * yawScale
	}

	distProgress := 0.0
	if hasDist && me.hasPrevDist {
		distProgress = me.prevDist - distMeters
		if distProgress > 0.5 && me.cal != nil {
			me.cal.RecordLeg(mode, distProgress, dt)
		}
	} else if !hasDist && me.hasPrevDist && est.FlowConf >= 0.25 && est.FlowMag >= 2.5 {
		// Dead-reckon distance drop while OCR is momentarily occluded.
		est.DistMeters = max(me.prevDist-predProgress, 0)
		est.HasDist = true
		distProgress = predProgress
	}

	if est.HasDist {
		me.prevDist = est.DistMeters
		me.hasPrevDist = true
	}
	est.ProgressM = distProgress

	// Gated stuck detection: require BOTH low visual flow AND non-decreasing distance.
	movingVisually := est.FlowConf >= 0.20 && est.FlowMag >= 2.2
	closingDist := distProgress >= 0.35
	if movingVisually || closingDist {
		me.stuckStreak = 0
	} else {
		me.stuckStreak++
	}
	est.StuckStreak = me.stuckStreak
	est.Stuck = me.stuckStreak >= me.stuckLimit
	return est
}
