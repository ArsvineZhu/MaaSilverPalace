package c3

import (
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// ControlEvent 记录一次实际发送的水平转向及发送时间。
type ControlEvent struct {
	Start       time.Time
	End         time.Time
	YawDeltaDeg float64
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

func (h *ControlHistory) Record(start, end time.Time, yawDeg float64) {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return
	}
	h.ring[h.head] = ControlEvent{Start: start, End: end, YawDeltaDeg: yawDeg}
	h.head = (h.head + 1) % len(h.ring)
	if h.count < len(h.ring) {
		h.count++
	}
}

// RemainingYawAt 估计截图时刻之后，已发送指令尚未体现的转角。
func (h *ControlHistory) RemainingYawAt(frameTime time.Time, quantum int) float64 {
	if frameTime.IsZero() || h.count == 0 {
		return 0
	}
	var sum float64
	for i := range h.count {
		idx := (h.head - 1 - i + len(h.ring)) % len(h.ring)
		ev := h.ring[idx]
		if frameTime.Sub(ev.End) > 2*time.Second {
			break
		}
		duration := ev.End.Sub(ev.Start).Seconds()
		elapsed := frameTime.Sub(ev.End).Seconds()
		sum += ev.YawDeltaDeg * (1 - yawResponseFraction(elapsed, duration, quantum))
	}
	return sum
}

// yawResponseFraction 是匀速输入经延迟和一阶响应后的已完成比例。
// 参数由灵敏度 10 的实机时序样本拟合，包含截图链路的观测延迟。
func yawResponseFraction(elapsed, duration float64, quantum int) float64 {
	q := float64(quantum)
	if q <= 0 {
		q = 20
	}
	q = clampFloat(q, 10, 40)
	var tau, delay float64
	if q <= 20 {
		k := (q - 10) / 10
		tau, delay = 0.0868+k*(0.0650-0.0868), 0.1505+k*(0.1226-0.1505)
	} else {
		k := (q - 20) / 20
		tau, delay = 0.0650+k*(0.0567-0.0650), 0.1226+k*(0.1591-0.1226)
	}
	response := func(t float64) float64 {
		if t <= 0 {
			return 0
		}
		return t + tau*math.Expm1(-t/tau)
	}
	if duration <= 1e-6 {
		t := max(elapsed-delay, 0)
		return 1 - math.Exp(-t/tau)
	}
	return clampFloat((response(elapsed+duration-delay)-response(elapsed-delay))/duration, 0, 1)
}

// ServoDamping 在连续转向误差反向时抑制过冲。
type ServoDamping struct {
	prevErrDeg float64
	hasPrevErr bool
	gainScale  float64
}

func NewServoDamping() *ServoDamping {
	return &ServoDamping{gainScale: 1.0}
}

func (ec *ServoDamping) Reset() {
	ec.prevErrDeg = 0
	ec.hasPrevErr = false
	ec.gainScale = 1.0
}

// ObserveServoError halves transient proportional gain on sign-flip overshoot and recovers smoothly.
func (ec *ServoDamping) ObserveServoError(errDeg float64) float64 {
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

// CameraServo converts yaw errors and 2D screen offsets into exact pinhole perspective turns
// with over-shoulder aim compensation u*(Z), in-flight pending-turn deduction, overshoot damping,
// and 150/120 deg behind-target hysteresis latching.
type CameraServo struct {
	act          *Actuators
	compass      *CompassSensor
	cfg          config.C3CameraConfig
	degPerPx     float64
	calibrated   bool
	pitchAccumPx int
	fracPx       float64
	behindLatch  int // -1 = committed left, +1 = committed right, 0 = unlocked
	history      ControlHistory
	damping      *ServoDamping
}

const screenTrackingDeadbandPx = 24

func (cs *CameraServo) ResetTracking() {
	cs.pitchAccumPx, cs.fracPx, cs.behindLatch = 0, 0, 0
	cs.history.Reset()
	if cs.damping != nil {
		cs.damping.Reset()
	}
}

func NewCameraServo(act *Actuators, compass *CompassSensor, cfg config.C3CameraConfig, userDataDir string) *CameraServo {
	defRate := defaultYawDegPerPx
	if act != nil && act.cfg.Calibration.DefaultYawDegPerPx > 0 {
		defRate = act.cfg.Calibration.DefaultYawDegPerPx
	}
	cs := &CameraServo{
		act:      act,
		compass:  compass,
		cfg:      cfg,
		degPerPx: defRate,
		damping:  NewServoDamping(),
	}
	if userDataDir != "" {
		cs.loadCached(userDataDir)
	}
	return cs
}

// FocalPx returns the exact pinhole horizontal focal length for the given frame height (602.27 @ 720p).
func (cs *CameraServo) FocalPx(frameH int) float64 {
	f720 := 602.27
	if cs.act != nil && cs.act.Layout().CameraRig.FocalPx720 > 0 {
		f720 = cs.act.Layout().CameraRig.FocalPx720
	}
	if frameH <= 0 {
		return f720
	}
	return f720 * (float64(frameH) / 720.0)
}

// OverShoulderAimX computes the distance-coupled horizontal aim pixel u*(Z) = cx - fx * B / Z
// so the left-offset avatar body walks straight through narrow doorways instead of clipping the left leaf.
func (cs *CameraServo) OverShoulderAimX(frameW, frameH int, distM float64) float64 {
	cx := float64(frameW) * 0.5
	if distM <= 0 {
		return cx
	}
	bOff := 0.58
	if cs.act != nil && cs.act.Layout().CameraRig.ShoulderOffsetM > 0 {
		bOff = cs.act.Layout().CameraRig.ShoulderOffsetM
	}
	z := max(distM, 1.8)
	shift := cs.FocalPx(frameH) * bOff / z
	maxShift := float64(frameW) * 0.16
	return cx - min(shift, maxShift)
}

func (cs *CameraServo) DegPerPx() float64 { return cs.degPerPx }
func (cs *CameraServo) Calibrated() bool  { return cs.calibrated }
func (cs *CameraServo) PitchAccumPx() int { return cs.pitchAccumPx }

func (cs *CameraServo) SetDegPerPx(rate float64) {
	if rate > 0.005 && rate < 2.0 {
		cs.degPerPx, cs.calibrated = rate, true
	}
}

// PxForDeg converts a desired yaw angle in degrees into calibrated OS mouse counts.
func (cs *CameraServo) PxForDeg(deg float64) int {
	rate := max(cs.degPerPx, 0.008)
	return clampStep(int(math.Round(deg/rate)), 3600)
}

// TurnByDeg performs a single calibrated horizontal turn by deg degrees and logs it for pending-turn compensation.
func (cs *CameraServo) TurnByDeg(sess *platform.Session, deg float64) error {
	if sess == nil || math.Abs(deg) < 0.5 {
		return nil
	}
	dx := cs.PxForDeg(deg)
	if dx == 0 {
		return nil
	}
	return cs.rotateTracked(sess, dx)
}

func (cs *CameraServo) rotateTracked(sess *platform.Session, dx int) error {
	start, end, err := cs.act.rotateCameraTimed(sess, dx, 0)
	if !end.IsZero() {
		cs.history.Record(start, end, float64(dx)*cs.degPerPx)
	}
	return err
}

// LevelPitch gently nudges camera pitch toward neutral when recovering from top/bottom edge-pinned markers.
func (cs *CameraServo) LevelPitch(sess *platform.Session, rawDy int, cal config.C3CalibrationConfig) error {
	dy := cs.clampPitchStep(rawDy, cal)
	if dy == 0 || sess == nil {
		return nil
	}
	cs.pitchAccumPx += dy
	return cs.act.RotateCamera(sess, 0, dy)
}

func (cs *CameraServo) RotateToYaw(sess *platform.Session, targetYawDeg float64) bool {
	maxStep := max(cs.cfg.ServoMaxStepDx, int(math.Abs(float64(cs.PxForDeg(90)))))
	for range max(cs.cfg.MaxTurnIters, 1) {
		img, err := sess.Capture()
		if err != nil {
			return false
		}
		captureAt := time.Now()
		cur, _, ok := cs.compass.ReadYaw(img, sess.Viewport())
		if !ok {
			return false
		}
		errDeg := ShortestAngleDiff(cur, targetYawDeg)
		pending := cs.history.RemainingYawAt(captureAt, sess.Config().C3.Calibration.MouseStepQuantumPx)
		remaining := errDeg - pending
		if math.Abs(errDeg) <= cs.cfg.YawToleranceDeg && math.Abs(remaining) <= cs.cfg.YawToleranceDeg {
			return true
		}
		if math.Abs(remaining) <= cs.cfg.YawToleranceDeg || (math.Abs(pending) > 2 && errDeg*remaining <= 0) {
			if sess.SleepInterruptible(40*time.Millisecond) != nil {
				return false
			}
			continue
		}
		dx := clampStep(int(math.Round((remaining/max(cs.degPerPx, 0.008))*cs.cfg.ServoGain)), maxStep)
		if cs.rotateTracked(sess, dx) != nil {
			return false
		}
	}
	return false
}

// StepScreenTrackingWithDist tracks targetPt with optional distance-coupled over-shoulder aim u*(Z),
// CLAMPED_ORBIT hard pitch zeroing (dy=0), and pending-turn deduction for frames captured at captureAt.
func (cs *CameraServo) StepScreenTrackingWithDist(
	sess *platform.Session,
	targetPt, aimPt contract.Point,
	distM float64,
	clamped bool,
	captureAt time.Time,
	_ config.C3CalibrationConfig,
) (bool, error) {
	w, h := 1280, 720
	if sess != nil {
		if fw, fh := sess.FrameSize(); fw > 0 && fh > 0 {
			w, h = fw, fh
		}
	}
	aimX := float64(aimPt.X)
	if distM > 0 {
		aimX = cs.OverShoulderAimX(w, h, distM)
	}
	errPx := float64(targetPt.X) - aimX
	// Forward movement requires the observed marker to be close to the aim line.
	deadband := float64(screenTrackingDeadbandPx) * float64(w) / 1280.0
	fx := cs.FocalPx(h)
	errDeg := math.Atan2(errPx, fx) * 180.0 / math.Pi

	// Apply 150/120 deg hysteresis latch when clamped or near rear pole to eliminate left-right oscillation.
	latchEnter := 150.0
	latchExit := 120.0
	if cs.act != nil {
		if cs.act.Layout().CameraRig.BehindLatchEnter > 0 {
			latchEnter = cs.act.Layout().CameraRig.BehindLatchEnter
		}
		if cs.act.Layout().CameraRig.BehindLatchExit > 0 {
			latchExit = cs.act.Layout().CameraRig.BehindLatchExit
		}
	}
	if math.Abs(errDeg) >= latchEnter || (clamped && math.Abs(errPx) < float64(w)*45.0/1280.0) {
		if cs.behindLatch == 0 {
			if errPx < 0 {
				cs.behindLatch = -1
			} else {
				cs.behindLatch = 1
			}
		}
		errDeg = float64(cs.behindLatch) * 90.0
	} else if cs.behindLatch != 0 && math.Abs(errDeg) < latchExit && !clamped {
		cs.behindLatch = 0
	}

	quantum := 20
	if sess != nil {
		quantum = sess.Config().C3.Calibration.MouseStepQuantumPx
	}
	pending := cs.history.RemainingYawAt(captureAt, quantum)
	effDeg := errDeg - pending
	deadbandDeg := math.Atan2(deadband, fx) * 180 / math.Pi
	if !clamped && math.Abs(errDeg) <= deadbandDeg && math.Abs(pending) <= deadbandDeg {
		cs.behindLatch = 0
		return true, nil
	}
	if math.Abs(pending) > deadbandDeg && (errDeg*effDeg <= 0 || math.Abs(effDeg) <= deadbandDeg || math.Abs(errDeg) <= deadbandDeg) {
		if sess != nil {
			return false, sess.SleepInterruptible(40 * time.Millisecond)
		}
		return false, nil
	}
	gainScale := 1.0
	if cs.damping != nil {
		gainScale = cs.damping.ObserveServoError(effDeg)
	}
	cmdDeg := clampFloat(effDeg*0.95*max(gainScale, 0.8), -115, 115)
	aligned := false
	if sess == nil {
		return aligned, nil
	}
	dx := cs.ComputeDeltaXFromDeg(cmdDeg)
	if dx == 0 {
		return aligned, nil
	}
	return aligned, cs.rotateTracked(sess, dx)
}

// ComputeDeltaXFromDeg 按当前标定增益与亚像素误差累积，将偏航角度换算为整数鼠标位移。
func (cs *CameraServo) ComputeDeltaXFromDeg(deg float64) int {
	maxStep := max(max(cs.cfg.ServoMaxStepDx, 1200), int(math.Abs(float64(cs.PxForDeg(115)))))
	raw := deg/max(cs.degPerPx, 0.008) + cs.fracPx
	step := int(math.Round(raw))
	cs.fracPx = raw - float64(step)
	return clampStep(step, maxStep)
}

func (cs *CameraServo) clampPitchStep(rawDy int, cal config.C3CalibrationConfig) int {
	return ClampPitchDelta(cs.pitchAccumPx, rawDy, cs.cfg.ServoMaxStepDx, cal)
}

// ClampPitchDelta 按非对称俯仰限幅区间裁剪单步垂直位移，防止抬头/低头越界漂移。
func ClampPitchDelta(accumPx, rawDy, maxStep int, cal config.C3CalibrationConfig) int {
	downMax, upMin := cal.PitchClampDownPx, cal.PitchClampUpPx
	if downMax <= 0 {
		downMax = 1500
	}
	if upMin >= 0 {
		upMin = -2000
	}
	dy := clampStep(rawDy, maxStep)
	return min(max(dy, min(upMin-accumPx, 0)), max(downMax-accumPx, 0))
}

func ShortestAngleDiff(fromDeg, toDeg float64) float64 {
	return math.Mod(toDeg-fromDeg+540.0, 360.0) - 180.0
}

func (cs *CameraServo) loadCached(userDataDir string) {
	var calCfg config.C3CalibrationConfig
	if cs.act != nil {
		calCfg = cs.act.cfg.Calibration
	}
	prof := NewMotionCalibrator(userDataDir, calCfg).Profile()
	if prof.Calibrated && prof.YawDegPerPx > 0.005 && prof.YawDegPerPx < 2.0 {
		cs.degPerPx, cs.calibrated = prof.YawDegPerPx, true
	}
}

func clampStep(v, maxAbs int) int {
	if maxAbs <= 0 {
		return v
	}
	return min(max(v, -maxAbs), maxAbs)
}
