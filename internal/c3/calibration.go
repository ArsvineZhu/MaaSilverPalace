package c3

import (
	"encoding/json"
	"image"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type MoveMode string

const (
	MoveWalk        MoveMode = "walk"
	MoveRun         MoveMode = "run"
	MoveSprint      MoveMode = "sprint"
	MoveMountTrot   MoveMode = "mount_trot"
	MoveMountGallop MoveMode = "mount_gallop"
)

// MotionProfile persists calibrated yaw sensitivity and global + per-character locomotion speeds in UserDataDir.
type MotionProfile struct {
	LayoutDigest string                          `json:"layout_digest"`
	YawDegPerPx  float64                         `json:"yaw_deg_per_px"`
	Speeds       map[MoveMode]float64            `json:"speeds"`
	ByCharacter  map[string]map[MoveMode]float64 `json:"by_character,omitempty"`
	Samples      map[MoveMode]int                `json:"samples"`
	Calibrated   bool                            `json:"calibrated"`
}

// MotionCalibrator tracks and persists character locomotion velocity and camera yaw calibration.
type MotionCalibrator struct {
	cfg          config.C3CalibrationConfig
	path         string
	activeCharID string
	profile      MotionProfile
}

func NewMotionCalibrator(userDataDir string, cfg config.C3CalibrationConfig) *MotionCalibrator {
	mc := &MotionCalibrator{
		cfg: cfg,
		profile: MotionProfile{
			LayoutDigest: DefaultLayout().Digest,
			YawDegPerPx:  nonZeroOr(cfg.DefaultYawDegPerPx, 0.0445),
			Speeds: map[MoveMode]float64{
				MoveWalk:        nonZeroOr(cfg.WalkMPS, 1.67),
				MoveRun:         nonZeroOr(cfg.RunMPS, 4.67),
				MoveSprint:      nonZeroOr(cfg.SprintMPS, 7.0),
				MoveMountTrot:   nonZeroOr(cfg.MountTrotMPS, 10.0),
				MoveMountGallop: nonZeroOr(cfg.MountGallopMPS, 11.6),
			},
			ByCharacter: map[string]map[MoveMode]float64{},
			Samples:     map[MoveMode]int{},
		},
	}
	if userDataDir != "" {
		mc.path = filepath.Join(userDataDir, "config", "c3_calibration.json")
		mc.load()
	}
	return mc
}

func (mc *MotionCalibrator) Profile() MotionProfile { return mc.profile }

func (mc *MotionCalibrator) SetYawDegPerPx(degPerPx float64) {
	if degPerPx > 0.005 && degPerPx < 2.0 {
		mc.profile.YawDegPerPx, mc.profile.Calibrated = degPerPx, true
	}
}

func (mc *MotionCalibrator) EnsureYawCalibrated(sess *platform.Session, servo *CameraServo) (float64, error) {
	if !mc.profile.Calibrated && servo != nil && sess != nil {
		if rate, ok := servo.Calibrate(sess, ""); ok {
			mc.SetYawDegPerPx(rate)
			_ = mc.Save()
		}
	}
	return mc.profile.YawDegPerPx, nil
}

func (mc *MotionCalibrator) SetActiveCharacter(charID string) { mc.activeCharID = charID }
func (mc *MotionCalibrator) ActiveCharacter() string          { return mc.activeCharID }

func (mc *MotionCalibrator) SpeedFor(mode MoveMode) float64 {
	if mc.activeCharID != "" {
		if m, ok := mc.profile.ByCharacter[mc.activeCharID]; ok {
			if v := m[mode]; v > 0.2 {
				return v
			}
		}
	}
	if v := mc.profile.Speeds[mode]; v > 0.2 {
		return v
	}
	return nonZeroOr(mc.cfg.RunMPS, 4.67)
}

func (mc *MotionCalibrator) RecordLeg(mode MoveMode, meters float64, dur time.Duration) {
	if meters <= 0.5 || dur < 200*time.Millisecond {
		return
	}
	obs := meters / dur.Seconds()
	if obs < 0.4 || obs > 25.0 {
		return
	}
	alpha := mc.cfg.EWMAAlpha
	if alpha <= 0 || alpha > 1 {
		alpha = 0.25
	}
	updated := (1.0-alpha)*mc.SpeedFor(mode) + alpha*obs
	if mc.activeCharID != "" {
		if mc.profile.ByCharacter == nil {
			mc.profile.ByCharacter = map[string]map[MoveMode]float64{}
		}
		if mc.profile.ByCharacter[mc.activeCharID] == nil {
			mc.profile.ByCharacter[mc.activeCharID] = map[MoveMode]float64{}
		}
		mc.profile.ByCharacter[mc.activeCharID][mode] = updated
	} else {
		mc.profile.Speeds[mode] = updated
	}
	mc.profile.Samples[mode]++
}

func (mc *MotionCalibrator) HoldMsForDistance(mode MoveMode, meters float64, minMs, maxMs int) int {
	if meters <= 0 {
		return minMs
	}
	return min(max(int(math.Round((meters/max(mc.SpeedFor(mode), 0.5))*920.0)), minMs), maxMs)
}

func (mc *MotionCalibrator) Save() error {
	if mc.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(mc.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(mc.profile, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(mc.path, raw, 0o644)
}

func (mc *MotionCalibrator) load() {
	raw, err := os.ReadFile(mc.path)
	if err != nil {
		return
	}
	var rec MotionProfile
	if json.Unmarshal(raw, &rec) != nil || rec.LayoutDigest != DefaultLayout().Digest {
		return
	}
	if rec.YawDegPerPx > 0.005 && rec.YawDegPerPx < 2.0 {
		mc.profile.YawDegPerPx, mc.profile.Calibrated = rec.YawDegPerPx, rec.Calibrated
	}
	copyValidSpeeds := func(src, dst map[MoveMode]float64) {
		for k, v := range src {
			if v > 0.4 && v < 25.0 {
				dst[k] = v
			}
		}
	}
	copyValidSpeeds(rec.Speeds, mc.profile.Speeds)
	for cid, modes := range rec.ByCharacter {
		if cid != "" {
			dst := map[MoveMode]float64{}
			copyValidSpeeds(modes, dst)
			mc.profile.ByCharacter[cid] = dst
		}
	}
	for k, n := range rec.Samples {
		mc.profile.Samples[k] = n
	}
}

// DetectWalkAndMount inspects bottom-right HUD prompts ("奔跑 Ctrl" vs "缓行 Ctrl", "下马 V" vs "召唤马匹 V").
func DetectWalkAndMount(eng *vision.Engine, img *image.RGBA, lay Layout) (bool, bool) {
	if eng == nil || img == nil {
		return false, false
	}
	var walking, mounted bool
	if spec, ok := lay.HUDROIs["loco_walk_state"]; ok {
		_, _, walking = eng.MatchKeywords(img, spec.Rect(), spec.Anchor, spec.Terms)
	}
	if spec, ok := lay.HUDROIs["loco_mount_state"]; ok {
		_, _, mounted = eng.MatchKeywords(img, spec.Rect(), spec.Anchor, spec.Terms)
	}
	return walking, mounted
}

func nonZeroOr(v, fallback float64) float64 {
	if v > 0 {
		return v
	}
	return fallback
}
