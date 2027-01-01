package c3

import (
	"bytes"
	"encoding/json"
	"image"
	"maps"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type MoveMode string

const defaultYawDegPerPx = 0.0554

const (
	MoveWalk        MoveMode = "walk"
	MoveRun         MoveMode = "run"
	MoveSprint      MoveMode = "sprint"
	MoveMountTrot   MoveMode = "mount_trot"
	MoveMountGallop MoveMode = "mount_gallop"
)

// MotionProfile persists calibrated yaw sensitivity and global + per-character locomotion speeds in UserDataDir.
type MotionProfile struct {
	LayoutDigest  string                          `json:"layout_digest"`
	YawDegPerPx   float64                         `json:"yaw_deg_per_px"`
	Speeds        map[MoveMode]float64            `json:"speeds"`
	ByCharacter   map[string]map[MoveMode]float64 `json:"by_character,omitempty"`
	Samples       map[MoveMode]int                `json:"samples"`
	Calibrated    bool                            `json:"calibrated"`
	YawMeasuredAt time.Time                       `json:"yaw_measured_at"`
	YawSession    string                          `json:"yaw_session,omitempty"`
}

// MotionCalibrator tracks and persists character locomotion velocity and camera yaw calibration.
type MotionCalibrator struct {
	cfg          config.C3CalibrationConfig
	path         string
	activeCharID string
	profile      MotionProfile
}

func calibrationFilePath(userDataDir string) string {
	if userDataDir == "" {
		return ""
	}
	return filepath.Join(userDataDir, "config", "c3_calibration.json")
}

func NewMotionCalibrator(userDataDir string, cfg config.C3CalibrationConfig) *MotionCalibrator {
	mc := &MotionCalibrator{
		cfg: cfg,
		profile: MotionProfile{
			LayoutDigest: DefaultLayout().Digest,
			YawDegPerPx:  nonZeroOr(cfg.DefaultYawDegPerPx, defaultYawDegPerPx),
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
	if path := calibrationFilePath(userDataDir); path != "" {
		mc.path = path
		mc.load()
	}
	return mc
}

func (mc *MotionCalibrator) Profile() MotionProfile { return mc.profile }

func (mc *MotionCalibrator) SetYawDegPerPx(degPerPx float64) {
	if degPerPx >= 0.0008 && degPerPx < 2.0 {
		mc.profile.YawDegPerPx, mc.profile.Calibrated = degPerPx, true
		mc.profile.YawMeasuredAt = time.Now()
	}
}

func (mc *MotionCalibrator) SetActiveCharacter(charID string) { mc.activeCharID = charID }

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
	var fields map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	valid := json.Unmarshal(raw, &fields) == nil
	for _, key := range []string{"layout_digest", "yaw_deg_per_px", "speeds", "samples", "calibrated", "yaw_measured_at"} {
		valid = valid && fields[key] != nil && !bytes.Equal(fields[key], []byte("null"))
	}
	if !valid || decoder.Decode(&rec) != nil || rec.LayoutDigest != DefaultLayout().Digest ||
		(rec.Calibrated && rec.YawMeasuredAt.IsZero()) {
		// 标定文件由当前格式重新生成，旧数据不参与加载。
		_ = mc.Save()
		return
	}
	if rec.YawDegPerPx >= 0.0008 && rec.YawDegPerPx < 2.0 {
		mc.profile.YawDegPerPx, mc.profile.Calibrated = rec.YawDegPerPx, rec.Calibrated
		mc.profile.YawMeasuredAt, mc.profile.YawSession = rec.YawMeasuredAt, rec.YawSession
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
	maps.Copy(mc.profile.Samples, rec.Samples)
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
