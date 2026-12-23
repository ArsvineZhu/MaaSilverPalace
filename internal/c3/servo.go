package c3

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type CalibrationRecord struct {
	DegPerPx     float64 `json:"deg_per_px"`
	LayoutDigest string  `json:"layout_digest"`
}

// CameraServo converts yaw errors and 2D screen offsets into FOV-normalized horizontal and clamped pitch mouse deltas.
type CameraServo struct {
	act          *Actuators
	compass      *CompassSensor
	cfg          config.C3CameraConfig
	degPerPx     float64
	calibrated   bool
	turnStreak   int
	pitchAccumPx int
	pitchNudges  int
}

func (cs *CameraServo) ResetTracking() {
	cs.turnStreak, cs.pitchAccumPx, cs.pitchNudges = 0, 0, 0
}

func NewCameraServo(act *Actuators, compass *CompassSensor, cfg config.C3CameraConfig, userDataDir string) *CameraServo {
	cs := &CameraServo{act: act, compass: compass, cfg: cfg, degPerPx: 0.0445}
	if userDataDir != "" {
		cs.loadCached(filepath.Join(userDataDir, "config", "camera_calibration.json"))
	}
	return cs
}

func (cs *CameraServo) DegPerPx() float64 { return cs.degPerPx }

func (cs *CameraServo) SetDegPerPx(rate float64) {
	if rate > 0.005 && rate < 2.0 {
		cs.degPerPx, cs.calibrated = rate, true
	}
}

func (cs *CameraServo) Calibrate(sess *platform.Session, saveDir string) (float64, bool) {
	probe, pairs := max(cs.cfg.ProbeDxPx, 200), max(cs.cfg.CalibrationPairs, 1)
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
		y2, _, ok2 := cs.compass.ReadYaw(img2, sess.Viewport())
		if !ok2 {
			break
		}
		d1, d2 := math.Abs(ShortestAngleDiff(y0, y1)), math.Abs(ShortestAngleDiff(y1, y2))
		if hi := max(d1, d2); hi >= 3.0 && math.Abs(d1-d2)/hi <= cs.cfg.MaxAsymmetryRatio {
			samples = append(samples, ((d1+d2)*0.5)/float64(probe))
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

func (cs *CameraServo) RotateToYaw(sess *platform.Session, targetYawDeg float64) bool {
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
		dx := clampStep(int(math.Round((errDeg/max(cs.degPerPx, 0.01))*cs.cfg.ServoGain)), cs.cfg.ServoMaxStepDx)
		if cs.act.RotateCamera(sess, dx, 0) != nil {
			return false
		}
	}
	return false
}

func (cs *CameraServo) StepScreenTracking(sess *platform.Session, targetX int) (bool, error) {
	w, _ := sess.FrameSize()
	return cs.StepScreenTrackingTarget(sess, targetX, w/2)
}

func (cs *CameraServo) StepScreenTrackingTarget(sess *platform.Session, targetX, aimCenterX int) (bool, error) {
	w := 1280
	if sess != nil {
		if fw, _ := sess.FrameSize(); fw > 0 {
			w = fw
		}
	}
	errPx := targetX - aimCenterX
	absErr := int(math.Abs(float64(errPx)))
	dead := cs.cfg.ServoDeadbandPx
	if absErr <= dead || (cs.turnStreak >= cs.cfg.ServoMaxTurnStreak && float64(absErr) <= float64(dead)*1.75) {
		cs.turnStreak = 0
		return true, nil
	}
	cs.turnStreak++
	return false, cs.act.RotateCamera(sess, cs.computeScreenDeltaX(errPx, w), 0)
}

// StepScreenTracking2D aligns yaw toward aimPt with opportunistic, non-blocking pitch leveling.
// Pitch NEVER returns aligned=false by itself, preventing upward pitch-creep walk stalls on floating 3D markers.
func (cs *CameraServo) StepScreenTracking2D(sess *platform.Session, targetPt, aimPt contract.Point, cal config.C3CalibrationConfig) (bool, error) {
	w, h := 1280, 720
	if sess != nil {
		if fw, fh := sess.FrameSize(); fw > 0 && fh > 0 {
			w, h = fw, fh
		}
	}
	errX := targetPt.X - aimPt.X
	absX := int(math.Abs(float64(errX)))
	deadX := cs.cfg.ServoDeadbandPx
	alignedX := absX <= deadX || (cs.turnStreak >= cs.cfg.ServoMaxTurnStreak && float64(absX) <= float64(deadX)*1.75)

	minY, maxY := h*18/100, h*68/100
	dy := 0
	if cs.pitchNudges < 2 && (targetPt.Y < minY || targetPt.Y > maxY) {
		dy = cs.clampPitchStep(int(math.Round(float64(targetPt.Y-aimPt.Y)*0.35)), cal)
	}
	if alignedX {
		cs.turnStreak = 0
		if dy != 0 {
			cs.pitchAccumPx += dy
			cs.pitchNudges++
			return true, cs.act.RotateCamera(sess, 0, dy)
		}
		return true, nil
	}
	dx := cs.computeScreenDeltaX(errX, w)
	if dy != 0 {
		cs.pitchAccumPx += dy
		cs.pitchNudges++
	}
	cs.turnStreak++
	return false, cs.act.RotateCamera(sess, dx, dy)
}

func (cs *CameraServo) computeScreenDeltaX(errPx, frameW int) int {
	errDeg := float64(errPx) * (90.0 / float64(max(frameW, 1)))
	gain := min(cs.cfg.ServoGain*0.62, 0.55)
	return clampStep(int(math.Round((errDeg/max(cs.degPerPx, 0.01))*gain)), cs.cfg.ServoMaxStepDx)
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
	if cs.pitchAccumPx+dy > downMax {
		dy = max(downMax-cs.pitchAccumPx, 0)
	}
	if cs.pitchAccumPx+dy < upMin {
		dy = min(upMin-cs.pitchAccumPx, 0)
	}
	return dy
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
