package c3

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type CalibrationRecord struct {
	DegPerPx     float64 `json:"deg_per_px"`
	LayoutDigest string  `json:"layout_digest"`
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
	excCal       *ExcitationCalibrator
	belief       *BeliefFilter6D
}

func (cs *CameraServo) ResetTracking() {
	cs.pitchAccumPx, cs.fracPx, cs.behindLatch = 0, 0, 0
	cs.history.Reset()
	if cs.excCal != nil {
		cs.excCal.Reset()
	}
}

func NewCameraServo(act *Actuators, compass *CompassSensor, cfg config.C3CameraConfig, userDataDir string) *CameraServo {
	defRate := 0.0554
	if act != nil && act.cfg.Calibration.DefaultYawDegPerPx > 0 {
		defRate = act.cfg.Calibration.DefaultYawDegPerPx
	}
	cs := &CameraServo{
		act:      act,
		compass:  compass,
		cfg:      cfg,
		degPerPx: defRate,
		excCal:   NewExcitationCalibrator(),
		belief:   NewBeliefFilter6D(),
	}
	if userDataDir != "" {
		cs.loadCached(filepath.Join(userDataDir, "config", "camera_calibration.json"))
	}
	return cs
}

func (cs *CameraServo) Belief() *BeliefFilter6D { return cs.belief }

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

func (cs *CameraServo) SetDegPerPx(rate float64) {
	if rate > 0.005 && rate < 2.0 {
		cs.degPerPx, cs.calibrated = rate, true
	}
}

func (cs *CameraServo) Calibrate(sess *platform.Session, saveDir string) (float64, bool) {
	probe, pairs := max(cs.cfg.ProbeDxPx, 900), max(cs.cfg.CalibrationPairs, 1)
	var samples []float64
	for range pairs {
		img0, err := sess.Capture()
		if err != nil {
			break
		}
		y0, _, ok0 := cs.compass.ReadYaw(img0, sess.Viewport())
		if !ok0 || cs.act.RotateCamera(sess, probe, 0) != nil {
			break
		}
		img1, err := sess.Capture()
		if err != nil {
			break
		}
		y1, _, ok1 := cs.compass.ReadYaw(img1, sess.Viewport())
		_ = cs.act.RotateCamera(sess, -probe, 0)
		img2, err := sess.Capture()
		if err != nil || !ok1 {
			break
		}
		if y2, _, ok2 := cs.compass.ReadYaw(img2, sess.Viewport()); ok2 {
			d1, d2 := math.Abs(ShortestAngleDiff(y0, y1)), math.Abs(ShortestAngleDiff(y1, y2))
			if hi := max(d1, d2); hi >= 5.0 && math.Abs(d1-d2)/hi <= cs.cfg.MaxAsymmetryRatio {
				samples = append(samples, ((d1+d2)*0.5)/float64(probe))
			}
		}
	}
	if len(samples) == 0 {
		return cs.degPerPx, false
	}
	slices.Sort(samples)
	cs.degPerPx, cs.calibrated = samples[len(samples)/2], true
	if saveDir != "" {
		cs.saveCached(filepath.Join(saveDir, "config", "camera_calibration.json"))
	}
	return cs.degPerPx, true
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
	cs.history.Record(time.Now(), deg, 0)
	if cs.belief != nil {
		cs.belief.Predict(0, 0, 0, deg, 0)
	}
	if cs.act.UsingGamepad() {
		return cs.act.RotateCameraDeg(sess, deg, 0)
	}
	dx := cs.PxForDeg(deg)
	if dx == 0 {
		return nil
	}
	return cs.act.RotateCamera(sess, dx, 0)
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
		cur, _, ok := cs.compass.ReadYaw(img, sess.Viewport())
		if !ok {
			return false
		}
		errDeg := ShortestAngleDiff(cur, targetYawDeg)
		if math.Abs(errDeg) <= cs.cfg.YawToleranceDeg {
			return true
		}
		if cs.act.UsingGamepad() {
			if cs.act.RotateCameraDeg(sess, errDeg*cs.cfg.ServoGain, 0) != nil {
				return false
			}
			continue
		}
		dx := clampStep(int(math.Round((errDeg/max(cs.degPerPx, 0.008))*cs.cfg.ServoGain)), maxStep)
		if cs.act.RotateCamera(sess, dx, 0) != nil {
			return false
		}
	}
	return false
}

// StepScreenTracking2D turns strictly in place using exact pinhole perspective atan2((u - u*)/fx),
// in-flight pending-turn deduction, and zero vertical pitch chasing (dy=0). Never fakes alignment on turn streak.
func (cs *CameraServo) StepScreenTracking2D(sess *platform.Session, targetPt, aimPt contract.Point, cal config.C3CalibrationConfig) (bool, error) {
	return cs.StepScreenTrackingWithDist(sess, targetPt, aimPt, -1, false, time.Time{}, cal)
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
	deadband := float64(max(min(cs.cfg.ServoDeadbandPx, 65), 55)) * (float64(w) / 1280.0)
	fx := cs.FocalPx(h)
	errDeg := math.Atan2(errPx, fx) * 180.0 / math.Pi

	if !clamped && math.Abs(errPx) <= deadband {
		cs.behindLatch = 0
		return true, nil
	}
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

	// Deduct in-flight yaw already dispatched after captureAt so frame latency does not cause overshoot.
	pending := cs.history.PendingYawSince(captureAt)
	effDeg := errDeg - clampFloat(pending, min(0, errDeg), max(0, errDeg))
	gainScale := 1.0
	if cs.excCal != nil {
		gainScale = cs.excCal.ObserveServoError(effDeg)
	}
	cmdDeg := clampFloat(effDeg*0.92*gainScale, -115, 115)
	aligned := !clamped && math.Abs(errPx) <= float64(w)*95.0/1280.0
	if sess == nil {
		return aligned, nil
	}
	cs.history.Record(time.Now(), cmdDeg, 0)
	if cs.belief != nil {
		cs.belief.Predict(0, 0, 0, cmdDeg, 0)
	}
	if cs.act.UsingGamepad() {
		return aligned, cs.act.RotateCameraDeg(sess, cmdDeg, 0)
	}
	dx := cs.computeDeltaXFromDeg(cmdDeg)
	if dx == 0 {
		return aligned, nil
	}
	return aligned, cs.act.RotateCamera(sess, dx, 0)
}

func (cs *CameraServo) computeDeltaXFromDeg(deg float64) int {
	maxStep := max(max(cs.cfg.ServoMaxStepDx, 1200), int(math.Abs(float64(cs.PxForDeg(115)))))
	raw := deg/max(cs.degPerPx, 0.008) + cs.fracPx
	step := int(math.Round(raw))
	cs.fracPx = raw - float64(step)
	return clampStep(step, maxStep)
}

func (cs *CameraServo) clampPitchStep(rawDy int, cal config.C3CalibrationConfig) int {
	downMax, upMin := cal.PitchClampDownPx, cal.PitchClampUpPx
	if downMax <= 0 {
		downMax = 1500
	}
	if upMin >= 0 {
		upMin = -2000
	}
	dy := clampStep(rawDy, cs.cfg.ServoMaxStepDx)
	return min(max(dy, min(upMin-cs.pitchAccumPx, 0)), max(downMax-cs.pitchAccumPx, 0))
}

func ShortestAngleDiff(fromDeg, toDeg float64) float64 {
	return math.Mod(toDeg-fromDeg+540.0, 360.0) - 180.0
}

func (cs *CameraServo) loadCached(path string) {
	var rec CalibrationRecord
	if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &rec) == nil &&
		rec.DegPerPx > 0.005 && rec.DegPerPx < 2.0 && rec.LayoutDigest == cs.act.Layout().Digest {
		cs.degPerPx, cs.calibrated = rec.DegPerPx, true
	}
}

func (cs *CameraServo) saveCached(path string) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if raw, err := json.MarshalIndent(CalibrationRecord{DegPerPx: cs.degPerPx, LayoutDigest: cs.act.Layout().Digest}, "", "  "); err == nil {
		_ = os.WriteFile(path, raw, 0o644)
	}
}

func clampStep(v, maxAbs int) int {
	if maxAbs <= 0 {
		return v
	}
	return min(max(v, -maxAbs), maxAbs)
}
