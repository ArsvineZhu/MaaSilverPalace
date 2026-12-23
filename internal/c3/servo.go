package c3

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type CalibrationRecord struct {
	DegPerPx     float64 `json:"deg_per_px"`
	LayoutDigest string  `json:"layout_digest"`
}

// CameraServo converts angular yaw errors and 2D screen target offsets into damped horizontal mouse deltas.
type CameraServo struct {
	act        *Actuators
	compass    *CompassSensor
	cfg        config.C3CameraConfig
	degPerPx   float64
	calibrated bool
	turnStreak int
}

func NewCameraServo(act *Actuators, compass *CompassSensor, cfg config.C3CameraConfig, userDataDir string) *CameraServo {
	cs := &CameraServo{
		act:      act,
		compass:  compass,
		cfg:      cfg,
		degPerPx: 0.085,
	}
	if userDataDir != "" {
		cs.loadCached(filepath.Join(userDataDir, "config", "camera_calibration.json"))
	}
	return cs
}

func (cs *CameraServo) DegPerPx() float64 { return cs.degPerPx }

func (cs *CameraServo) Calibrate(sess *platform.Session, saveDir string) (float64, bool) {
	probe := max(cs.cfg.ProbeDxPx, 200)
	pairs := max(cs.cfg.CalibrationPairs, 1)
	var samples []float64

	for range pairs {
		img0, err := sess.Capture()
		if err != nil {
			break
		}
		y0, _, ok0 := cs.compass.ReadYaw(img0, sess.Viewport())
		if !ok0 {
			break
		}
		if err := cs.act.RotateCamera(sess, probe, 0); err != nil {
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
		d1 := math.Abs(ShortestAngleDiff(y0, y1))
		d2 := math.Abs(ShortestAngleDiff(y1, y2))
		hi := max(d1, d2)
		if hi < 3.0 {
			continue
		}
		asym := math.Abs(d1-d2) / hi
		if asym <= cs.cfg.MaxAsymmetryRatio {
			samples = append(samples, ((d1+d2)*0.5)/float64(probe))
		}
	}
	if len(samples) == 0 {
		return cs.degPerPx, false
	}
	slices.Sort(samples)
	cs.degPerPx = samples[len(samples)/2]
	cs.calibrated = true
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
		rawDx := int(math.Round((errDeg / max(cs.degPerPx, 0.01)) * cs.cfg.ServoGain))
		dx := clampStep(rawDx, cs.cfg.ServoMaxStepDx)
		if err := cs.act.RotateCamera(sess, dx, 0); err != nil {
			return false
		}
	}
	return false
}

// StepScreenTracking computes and applies one damped horizontal turn toward targetX (or returns aligned=true).
func (cs *CameraServo) StepScreenTracking(sess *platform.Session, targetX int) (bool, error) {
	w, _ := sess.FrameSize()
	return cs.StepScreenTrackingTarget(sess, targetX, w/2)
}

// StepScreenTrackingTarget aligns targetX toward an explicit horizontal aim reference (e.g. third-person character X).
func (cs *CameraServo) StepScreenTrackingTarget(sess *platform.Session, targetX, aimCenterX int) (bool, error) {
	errPx := targetX - aimCenterX
	absErr := errPx
	if absErr < 0 {
		absErr = -absErr
	}
	deadband := cs.cfg.ServoDeadbandPx
	if cs.turnStreak >= cs.cfg.ServoMaxTurnStreak && float64(absErr) <= float64(deadband)*1.75 {
		cs.turnStreak = 0
		return true, nil
	}
	if absErr <= deadband {
		cs.turnStreak = 0
		return true, nil
	}
	dx := clampStep(int(math.Round(float64(errPx)*cs.cfg.ServoGain)), cs.cfg.ServoMaxStepDx)
	cs.turnStreak++
	return false, cs.act.RotateCamera(sess, dx, 0)
}

func ShortestAngleDiff(fromDeg, toDeg float64) float64 {
	d := math.Mod(toDeg-fromDeg+540.0, 360.0) - 180.0
	return d
}

func (cs *CameraServo) loadCached(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var rec CalibrationRecord
	if json.Unmarshal(raw, &rec) == nil && rec.DegPerPx > 0.005 && rec.DegPerPx < 2.0 && rec.LayoutDigest == cs.act.Layout().Digest {
		cs.degPerPx = rec.DegPerPx
		cs.calibrated = true
	}
}

func (cs *CameraServo) saveCached(path string) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	raw, err := json.MarshalIndent(CalibrationRecord{
		DegPerPx:     cs.degPerPx,
		LayoutDigest: cs.act.Layout().Digest,
	}, "", "  ")
	if err == nil {
		_ = os.WriteFile(path, raw, 0o644)
	}
}

func clampStep(v, maxAbs int) int {
	if maxAbs <= 0 {
		return v
	}
	if v > maxAbs {
		return maxAbs
	}
	if v < -maxAbs {
		return -maxAbs
	}
	return v
}
