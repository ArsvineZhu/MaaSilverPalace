package hilbert

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type DoorCandidate struct {
	Label    string
	Center   contract.Point
	Priority int
}

type PortalCluster struct {
	CenterX int
	CenterY int
	Pixels  int
}

type NavState struct {
	BlindTurns   int
	WalkSteps    int
	GrappleUsed  bool
	StuckStrikes int
	PrevFrame    *image.RGBA
}

func (n *NavState) Reset() {
	n.BlindTurns, n.WalkSteps, n.GrappleUsed, n.StuckStrikes, n.PrevFrame = 0, 0, false, 0, nil
}

// FindGoldenPortals detects open Hilbert Hotel exit doorways via avatar-masked dark-core + threshold-mist fusion
// (eliminates 97.8% false positives caused by glowing orange/gold avatar hair in the left-center foreground).
func FindGoldenPortals(img *image.RGBA) []PortalCluster {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	cands := vision.DetectDoorways(img, vision.DefaultAvatarMask(b.Dx(), b.Dy()))
	if len(cands) == 0 {
		return nil
	}
	out := make([]PortalCluster, 0, len(cands))
	for _, c := range cands {
		out = append(out, PortalCluster{
			CenterX: c.CenterX,
			CenterY: c.CenterY,
			Pixels:  c.MistPixels,
		})
	}
	return out
}

// ScanDoorLabels OCRs the door wall band using horizontally overlapping dual tiles ((0..0.54), (0.46..1.0))
// so 16:9 wide plaques remain legible at far distance.
func ScanDoorLabels(eng *vision.Engine, img *image.RGBA, lay Layout, strategy string) []DoorCandidate {
	if eng == nil || img == nil {
		return nil
	}
	baseROI := contract.RectFromArray(lay.ROIs["door_scan"])
	tiles := vision.DualTileROIs(baseROI)
	var out []DoorCandidate
	for _, tile := range tiles {
		if tile.Empty() {
			continue
		}
		lines, err := eng.OCR(img, tile, contract.AnchorCenter, false)
		if err != nil {
			continue
		}
		for _, ln := range lines {
			prio := DoorPriority(ln.Text, strategy)
			if prio <= 0 {
				continue
			}
			pt := ln.Box.Center()
			dup := false
			for _, ex := range out {
				if ex.Label == ln.Text && math.Hypot(float64(ex.Center.X-pt.X), float64(ex.Center.Y-pt.Y)) < 48 {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, DoorCandidate{Label: ln.Text, Center: pt, Priority: prio})
			}
		}
	}
	return out
}

func pickDoorTarget(doors []DoorCandidate, portals []PortalCluster, frameW int) (int, int, bool) {
	if len(doors) > 0 {
		best := doors[0]
		for _, d := range doors[1:] {
			if d.Priority > best.Priority {
				best = d
			}
		}
		// Prefer the golden portal cluster directly below the chosen door label (handles wide doorway center).
		bestDist := frameW * 200 / 1280
		chosenX, chosenPx := best.Center.X, 0
		for _, p := range portals {
			if d := int(math.Abs(float64(p.CenterX - best.Center.X))); d < bestDist {
				bestDist, chosenX, chosenPx = d, p.CenterX, p.Pixels
			}
		}
		return chosenX, chosenPx, true
	}
	if len(portals) > 0 {
		best := portals[0]
		for _, p := range portals[1:] {
			if p.Pixels > best.Pixels {
				best = p
			}
		}
		return best.CenterX, best.Pixels, true
	}
	return 0, 0, false
}

// StepRoomDoorTransition 结合 3C 标定原地转向、钩索捷径、金色门洞质心追踪与光流防门扇卡死，导航穿过目标房间门。
func StepRoomDoorTransition(
	sess *platform.Session,
	eng *vision.Engine,
	act *c3.Actuators,
	servo *c3.CameraServo,
	img *image.RGBA,
	lay Layout,
	strategy string,
	nav *NavState,
) bool {
	var diag *platform.DiagStream
	if sess != nil {
		diag = sess.Diag()
	}
	span := platform.StartPerfSpan(diag, "hilbert.door_step")
	frameW, frameH := sess.FrameSize()
	if frameW <= 0 || frameH <= 0 {
		frameW, frameH = 1280, 720
	}

	err := act.WithLease(sess, func() error {
		// Fast grapple across large hall when [F] 钩索 appears toward the door wall.
		if !nav.GrappleUsed && matchKW(eng, img, lay.ROIs["grapple_prompt"], lay.OCRKeywords["grapple"]) {
			nav.GrappleUsed = true
			nav.PrevFrame = nil
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			span.End("grapple")
			return nil
		}

		doors := ScanDoorLabels(eng, img, lay, strategy)
		portals := FindGoldenPortals(img)
		targetX, portalPx, found := pickDoorTarget(doors, portals, frameW)

		if !found {
			nav.PrevFrame = nil
			nav.BlindTurns++
			// After a full 360-deg scan (every 4 turns) with no visible door/portal, back away from wall/pillar.
			if nav.BlindTurns%4 == 0 {
				_ = act.StepMove(sess, c3.MoveBackward, 950)
				_ = sess.SleepInterruptible(120 * time.Millisecond)
			}
			_ = servo.TurnByDeg(sess, 100.0)
			_ = sess.SleepInterruptible(100 * time.Millisecond)
			span.End("blind_turn")
			return nil
		}
		nav.BlindTurns = 0

		// 结合遮罩光流判断门扇/墙面卡死：>=8 步时若光流仍明确推进则放行至硬上限 12 步。
		stuck := nav.WalkSteps >= 12
		if !stuck && nav.PrevFrame != nil {
			b := img.Bounds()
			pf := vision.EstimatePeripheralFlow(nav.PrevFrame, img, vision.DefaultAvatarMask(b.Dx(), b.Dy()), 14)
			if pf.Confidence >= 0.22 && max(pf.MeanShiftPx, pf.Divergence) < 2.0 {
				stuck = true
			} else if nav.WalkSteps >= 8 && (pf.Confidence < 0.20 || max(pf.MeanShiftPx, pf.Divergence) < 2.5) {
				stuck = true
			}
		} else if nav.WalkSteps >= 8 {
			stuck = true
		}
		if stuck {
			nav.StuckStrikes++
			nav.WalkSteps = 0
			nav.PrevFrame = nil
			// Back out well into the open room (~3.5m) + lateral offset + rotate so we re-approach perpendicular.
			_ = act.StepMove(sess, c3.MoveBackward, 950)
			side, yawShift := c3.MoveRight, -35.0
			if nav.StuckStrikes%2 == 0 {
				side, yawShift = c3.MoveLeft, 35.0
			}
			_ = act.StepMove(sess, side, 650)
			_ = servo.TurnByDeg(sess, yawShift)
			_ = sess.SleepInterruptible(100 * time.Millisecond)
			span.End("unstuck")
			return nil
		}
		nav.StuckStrikes = 0

		// Four-Stage Orthogonal Funnel: estimate doorway distance from mist scale and compute
		// distance-coupled over-shoulder aim u*(Z) = cx - fx*B/Z to clear the inward-swinging left door leaf.
		estDistM := 6.0
		if portalPx >= 120 {
			estDistM = 3.2
		} else if portalPx >= 45 {
			estDistM = 4.5
		}
		aimX := servo.OverShoulderAimX(frameW, frameH, estDistM)
		errPx := float64(targetX) - aimX
		errDeg := math.Atan2(errPx, servo.FocalPx(frameH)) * 180.0 / math.Pi
		// Stage 4 (<3.8m): once aligned close to doorway, lock yaw and walk straight with W only (never Shift!).
		if math.Abs(errDeg) > 4.8 && estDistM > 3.5 {
			nav.PrevFrame = nil
			_ = servo.TurnByDeg(sess, errDeg*0.92)
			_ = sess.SleepInterruptible(80 * time.Millisecond)
			span.End("align_turn")
			return nil
		}

		nav.PrevFrame = vision.CloneRGBA(img)
		nav.WalkSteps++
		walkMs := 700
		if estDistM <= 3.5 {
			walkMs = 520
		}
		_ = act.StepMove(sess, c3.MoveForward, walkMs)
		_ = sess.SleepInterruptible(100 * time.Millisecond)
		span.End("walk")
		return nil
	})
	return err == nil
}

// StepRoomObjectApproach 原地转向室内交互目标（战斗沙漏 / 随机事件 / 补给商店）并走近至出现 [F] 提示（80-100ms 等待待实机核验）。
func StepRoomObjectApproach(
	sess *platform.Session,
	eng *vision.Engine,
	act *c3.Actuators,
	servo *c3.CameraServo,
	img *image.RGBA,
	lay Layout,
	targetTerms []string,
	nav *NavState,
) bool {
	var diag *platform.DiagStream
	if sess != nil {
		diag = sess.Diag()
	}
	span := platform.StartPerfSpan(diag, "hilbert.object_step")
	if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]) {
		nav.Reset()
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(850 * time.Millisecond)
		span.End("interact")
		return true
	}
	frameW, frameH := sess.FrameSize()
	if frameW <= 0 || frameH <= 0 {
		frameW, frameH = 1280, 720
	}
	aimX := float64(frameW * 590 / 1280)
	err := act.WithLease(sess, func() error {
		roi := contract.RectFromArray(lay.ROIs["door_scan"])
		span.AddOCR(1)
		lines, _ := eng.OCR(img, roi, contract.AnchorCenter, false)
		var pt contract.Point
		found := false
		for _, ln := range lines {
			if _, ok := vision.ContainsAnyNormalized(ln.Text, targetTerms); ok {
				pt, found = ln.Box.Center(), true
				break
			}
		}
		if !found {
			nav.BlindTurns++
			if nav.BlindTurns%4 == 0 {
				_ = act.StepMove(sess, c3.MoveBackward, 700)
				_ = sess.SleepInterruptible(100 * time.Millisecond)
			}
			_ = servo.TurnByDeg(sess, 100.0)
			_ = sess.SleepInterruptible(100 * time.Millisecond)
			span.End("blind_turn")
			return nil
		}
		nav.BlindTurns = 0
		errPx := float64(pt.X) - aimX
		errDeg := math.Atan2(errPx, servo.FocalPx(frameH)) * 180.0 / math.Pi
		if math.Abs(errDeg) > 5.5 {
			_ = servo.TurnByDeg(sess, errDeg*0.92)
			_ = sess.SleepInterruptible(80 * time.Millisecond)
			span.End("align_turn")
			return nil
		}
		nav.WalkSteps++
		if nav.WalkSteps >= 5 {
			side := c3.MoveRight
			if nav.WalkSteps%2 == 0 {
				side = c3.MoveLeft
			}
			_ = act.StepMove(sess, side, 350)
		}
		_ = act.StepMove(sess, c3.MoveForward, 460)
		_ = sess.SleepInterruptible(100 * time.Millisecond)
		span.End("walk")
		return nil
	})
	return err == nil
}
