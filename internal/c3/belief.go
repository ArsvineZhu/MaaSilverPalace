package c3

import (
	"math"
	"time"
)

// ControlEvent records an issued camera rotation for OOSM / in-flight latency compensation.
type ControlEvent struct {
	At            time.Time
	YawDeltaDeg   float64
	PitchDeltaDeg float64
}

// ControlHistory is a fixed 64-slot ring buffer of issued camera deltas.
type ControlHistory struct {
	ring  [64]ControlEvent
	head  int
	count int
}

func (h *ControlHistory) Reset() {
	h.head, h.count = 0, 0
}

func (h *ControlHistory) Record(at time.Time, yawDeg, pitchDeg float64) {
	if at.IsZero() {
		at = time.Now()
	}
	h.ring[h.head] = ControlEvent{At: at, YawDeltaDeg: yawDeg, PitchDeltaDeg: pitchDeg}
	h.head = (h.head + 1) % len(h.ring)
	if h.count < len(h.ring) {
		h.count++
	}
}

// PendingYawSince returns the cumulative yaw rotation already dispatched after frameTime
// (bounded to the last 600ms so stale commands never over-compensate).
func (h *ControlHistory) PendingYawSince(frameTime time.Time) float64 {
	if frameTime.IsZero() || h.count == 0 {
		return 0
	}
	cutoff := time.Now().Add(-600 * time.Millisecond)
	if frameTime.After(cutoff) {
		cutoff = frameTime
	}
	var sum float64
	for i := range h.count {
		idx := (h.head - 1 - i + len(h.ring)) % len(h.ring)
		ev := h.ring[idx]
		if !ev.At.After(cutoff) {
			break
		}
		sum += ev.YawDeltaDeg
	}
	return sum
}

// BeliefState6D represents the SVD-proven full-rank 6D online state [px, py, vx, vy, yaw_c, pitch_c].
type BeliefState6D struct {
	Px, Py      float64
	Vx, Vy      float64
	YawCamDeg   float64
	PitchCamDeg float64
	PosVar      float64
	YawVar      float64
}

// BeliefFilter6D tracks the minimal 6-state online kinematics while keeping physical intrinsics
// frozen unless excitation-gated calibration criteria are met.
type BeliefFilter6D struct {
	State       BeliefState6D
	Initialized bool
	lastUpdate  time.Time
}

func NewBeliefFilter6D() *BeliefFilter6D {
	return &BeliefFilter6D{
		State: BeliefState6D{PosVar: 4.0, YawVar: 400.0},
	}
}

func (f *BeliefFilter6D) Reset() {
	f.State = BeliefState6D{PosVar: 4.0, YawVar: 400.0}
	f.Initialized = false
	f.lastUpdate = time.Time{}
}

// Predict advances the 6D belief using commanded body velocity and camera rotation deltas.
func (f *BeliefFilter6D) Predict(dt time.Duration, cmdVx, cmdVy, dYawDeg, dPitchDeg float64) {
	sec := dt.Seconds()
	if sec < 0 || sec > 2.0 {
		sec = 0
	}
	// Exponential ground-friction blending toward commanded velocity.
	alpha := 1.0 - math.Exp(-8.0*sec)
	f.State.Vx += alpha * (cmdVx - f.State.Vx)
	f.State.Vy += alpha * (cmdVy - f.State.Vy)
	f.State.Px += f.State.Vx * sec
	f.State.Py += f.State.Vy * sec
	f.State.YawCamDeg = math.Mod(f.State.YawCamDeg+dYawDeg+360.0, 360.0)
	f.State.PitchCamDeg = clampFloat(f.State.PitchCamDeg+dPitchDeg, -60.0, 35.0)
	f.State.PosVar = min(f.State.PosVar+0.4*sec+0.02*math.Hypot(cmdVx, cmdVy)*sec, 25.0)
	f.State.YawVar = min(f.State.YawVar+2.5*sec+0.08*math.Abs(dYawDeg), 900.0)
	f.lastUpdate = time.Now()
}

// UpdateCameraYaw fuses a minimap camera yaw measurement weighted by its PSR-derived variance.
func (f *BeliefFilter6D) UpdateCameraYaw(yawDeg, psr float64) {
	if psr < 2.0 {
		return
	}
	sigma := max(1.8, 15.0/psr)
	rVar := sigma * sigma
	if !f.Initialized {
		f.State.YawCamDeg = math.Mod(yawDeg+360.0, 360.0)
		f.State.YawVar = rVar
		f.Initialized = true
		return
	}
	innov := ShortestAngleDiff(f.State.YawCamDeg, yawDeg)
	k := f.State.YawVar / (f.State.YawVar + rVar)
	f.State.YawCamDeg = math.Mod(f.State.YawCamDeg+k*innov+360.0, 360.0)
	f.State.YawVar = max((1.0-k)*f.State.YawVar, 1.0)
}

// UpdatePosition fuses a minimap terrain odometry or metric position measurement.
func (f *BeliefFilter6D) UpdatePosition(px, py, measVar float64) {
	if measVar <= 0 || math.IsInf(measVar, 0) {
		return
	}
	k := f.State.PosVar / (f.State.PosVar + measVar)
	f.State.Px += k * (px - f.State.Px)
	f.State.Py += k * (py - f.State.Py)
	f.State.PosVar = max((1.0-k)*f.State.PosVar, 0.05)
}

// ExcitationCalibrator updates k_yaw only when cumulative stationary mouse excitation > 100 counts
// and applies overshoot damping whenever consecutive servo errors flip sign.
type ExcitationCalibrator struct {
	cumDxAbs   int
	prevErrDeg float64
	hasPrevErr bool
	gainScale  float64
}

func NewExcitationCalibrator() *ExcitationCalibrator {
	return &ExcitationCalibrator{gainScale: 1.0}
}

func (ec *ExcitationCalibrator) Reset() {
	ec.cumDxAbs = 0
	ec.prevErrDeg = 0
	ec.hasPrevErr = false
	ec.gainScale = 1.0
}

func (ec *ExcitationCalibrator) GainScale() float64 {
	if ec.gainScale <= 0 {
		return 1.0
	}
	return ec.gainScale
}

// ObserveServoError halves transient proportional gain on sign-flip overshoot and recovers smoothly.
func (ec *ExcitationCalibrator) ObserveServoError(errDeg float64) float64 {
	if ec.gainScale <= 0 {
		ec.gainScale = 1.0
	}
	if ec.hasPrevErr {
		if ec.prevErrDeg*errDeg < 0 && math.Abs(ec.prevErrDeg) > 4.0 && math.Abs(errDeg) > 4.0 {
			ec.gainScale = max(ec.gainScale*0.5, 0.35)
		} else {
			ec.gainScale = min(ec.gainScale+0.10, 1.0)
		}
	}
	ec.prevErrDeg = errDeg
	ec.hasPrevErr = true
	return ec.gainScale
}

// TryUpdateYawGain gates online k_yaw updates on stationary excitation (|dx| >= 100 counts).
func (ec *ExcitationCalibrator) TryUpdateYawGain(dx int, stationary bool, observedDYawDeg, curRate float64) (float64, bool) {
	if !stationary || dx == 0 {
		return curRate, false
	}
	absDx := absInt(dx)
	ec.cumDxAbs += absDx
	if ec.cumDxAbs < 100 || math.Abs(observedDYawDeg) < 6.0 || math.Abs(observedDYawDeg) > 165.0 {
		return curRate, false
	}
	sample := math.Abs(observedDYawDeg) / float64(absDx)
	if sample <= 0.008 || sample >= 1.0 {
		return curRate, false
	}
	ec.cumDxAbs = 0
	return 0.75*curRate + 0.25*sample, true
}
