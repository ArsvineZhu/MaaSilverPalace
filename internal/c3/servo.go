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
}

func (cs *CameraServo) ResetTracking() {
	cs.turnStreak, cs.pitchAccumPx = 0, 0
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
	probe, pairs := max(cs.cfg.ProbeDxPx, 1800), max(cs.cfg.CalibrationPairs, 1)
	var samples []float64
	for attempt := range 2 {
		curProbe := probe * (attempt + 1)
		for range pairs {
			img0, err := sess.Capture()
			if err != nil {
				break
			}
			y0, _, ok0 := cs.compass.ReadYaw(img0, sess.Viewport())
			if !ok0 || cs.act.RotateCamera(sess, curProbe, 0) != nil {
				break
			}
			img1, err := sess.Capture()
			if err != nil {
				break
			}
			y1, _, ok1 := cs.compass.ReadYaw(img1, sess.Viewport())
			_ = cs.act.RotateCamera(sess, -curProbe, 0)
			img2, err := sess.Capture()
			if err != nil || !ok1 {
				break
			}
			y2, _, ok2 := cs.compass.ReadYaw(img2, sess.Viewport())
			if !ok2 {
				break
			}
			d1, d2 := math.Abs(ShortestAngleDiff(y0, y1)), math.Abs(ShortestAngleDiff(y1, y2))
			if hi := max(d1, d2); hi >= 5.0 && math.Abs(d1-d2)/hi <= cs.cfg.MaxAsymmetryRatio {
				samples = append(samples, ((d1+d2)*0.5)/float64(curProbe))
			}
		}
		if len(samples) > 0 {
			break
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

// TurnByDeg performs a single calibrated horizontal turn by deg degrees.
func (cs *CameraServo) TurnByDeg(sess *platform.Session, deg float64) error {
	dx := cs.PxForDeg(deg)
	if dx == 0 || sess == nil {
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
		dx := clampStep(int(math.Round((errDeg/max(cs.degPerPx, 0.008))*cs.cfg.ServoGain)), maxStep)
		if cs.act.RotateCamera(sess, dx, 0) != nil {
			return false
		}
	}
	return false
}

// StepScreenTracking2D applies a single decisive calibrated horizontal turn toward aimPt with ZERO
// vertical pitch chasing (dy=0) while the marker is visible. When the marker lies in the front
// hemisphere (|errX| <= 360px at 1280w), it turns and returns aligned=true so homing walks in the
// same iteration instead of pausing for repeated "turn-and-peek" captures.
func (cs *CameraServo) StepScreenTracking2D(sess *platform.Session, targetPt, aimPt contract.Point, _ config.C3CalibrationConfig) (bool, error) {
	w := 1280
	if sess != nil {
		if fw, _ := sess.FrameSize(); fw > 0 {
			w = fw
		}
	}
	errX := targetPt.X - aimPt.X
	absX := int(math.Abs(float64(errX)))
	deadX := max(min(cs.cfg.ServoDeadbandPx, 60), 55)
	if absX <= deadX {
		cs.turnStreak = 0
		return true, nil
	}
	dx := cs.computeScreenDeltaX(errX, w)
	if absX <= w*360/1280 || cs.turnStreak >= cs.cfg.ServoMaxTurnStreak {
		cs.turnStreak = 0
		if sess == nil {
			return true, nil
		}
		return true, cs.act.RotateCamera(sess, dx, 0)
	}
	cs.turnStreak++
	if sess == nil {
		return false, nil
	}
	return false, cs.act.RotateCamera(sess, dx, 0)
}

func (cs *CameraServo) computeScreenDeltaX(errPx, frameW int) int {
	errDeg := float64(errPx) * (90.0 / float64(max(frameW, 1)))
	maxStep := max(max(cs.cfg.ServoMaxStepDx, 900), int(math.Abs(float64(cs.PxForDeg(90)))))
	return clampStep(int(math.Round((errDeg/max(cs.degPerPx, 0.008))*0.88)), maxStep)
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
