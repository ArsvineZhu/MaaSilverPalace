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

// FindGoldenPortals detects the bright golden swirling mist of open Hilbert Hotel exit doorways.
func FindGoldenPortals(img *image.RGBA) []PortalCluster {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	step := max(w/320, 2)
	y0, y1 := h*22/100, h*64/100 // exclude floor spill glow leaking beneath back of outward-swinging door leaves
	xMin := w * 14 / 100         // exclude top-left HUD rail
	cols := make([]int, w/step+1)
	colYSum := make([]int, w/step+1)

	for y := y0; y < y1; y += step {
		off := y * img.Stride
		for x := xMin; x < w; x += step {
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			if r >= 180 && g >= 145 && bl <= 128 && (r-bl) >= 65 && (g-bl) >= 38 {
				xi := x / step
				cols[xi]++
				colYSum[xi] += y
			}
		}
	}

	var out []PortalCluster
	var curPx, curXSum, curYSum, curCols int
	flush := func() {
		if curPx >= 10 && curCols > 0 {
			out = append(out, PortalCluster{
				CenterX: curXSum / curPx,
				CenterY: curYSum / curPx,
				Pixels:  curPx,
			})
		}
		curPx, curXSum, curYSum, curCols = 0, 0, 0, 0
	}
	for xi, c := range cols {
		if c >= 2 {
			curPx += c
			curXSum += c * (xi * step)
			curYSum += colYSum[xi]
			curCols++
		} else {
			flush()
		}
	}
	flush()
	return out
}

// ScanDoorLabels OCRs the door wall band for floating room-type labels (战斗 / 战斗·困难 / 补给商店 / 随机事件 / 首领).
func ScanDoorLabels(eng *vision.Engine, img *image.RGBA, lay Layout, strategy string) []DoorCandidate {
	if eng == nil || img == nil {
		return nil
	}
	roi := contract.RectFromArray(lay.ROIs["door_scan"])
	lines, err := eng.OCR(img, roi, contract.AnchorCenter, false)
	if err != nil {
		return nil
	}
	var out []DoorCandidate
	for _, ln := range lines {
		prio := DoorPriority(ln.Text, strategy)
		if prio > 0 {
			out = append(out, DoorCandidate{Label: ln.Text, Center: ln.Box.Center(), Priority: prio})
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

// StepRoomDoorTransition navigates smoothly to the chosen exit door using 3C calibrated in-place turns,
// grapple shortcuts, golden portal centroid tracking, and optical-flow door-leaf escape.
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
	frameW, _ := sess.FrameSize()
	if frameW <= 0 {
		frameW = 1280
	}
	aimX := frameW * 590 / 1280 // compensates over-shoulder left character offset so she clears left door leaf

	return act.WithLease(sess, func() error {
		// Fast grapple across large hall when [F] 钩索 appears toward the door wall.
		if !nav.GrappleUsed && matchKW(eng, img, lay.ROIs["grapple_prompt"], lay.OCRKeywords["grapple"]) {
			nav.GrappleUsed = true
			nav.PrevFrame = nil
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1100 * time.Millisecond)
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
				_ = sess.SleepInterruptible(160 * time.Millisecond)
			}
			_ = servo.TurnByDeg(sess, 100.0)
			_ = sess.SleepInterruptible(140 * time.Millisecond)
			return nil
		}
		nav.BlindTurns = 0

		// Detect wedging against an outward-swinging wooden door leaf or prolonged wall-rubbing.
		stuck := nav.WalkSteps >= 8
		if !stuck && nav.PrevFrame != nil {
			dx, dy, conf := vision.EstimateShift2D(nav.PrevFrame, img, contract.Rect{X: frameW * 2 / 10, Y: 160, W: frameW * 6 / 10, H: 340}, 10)
			if conf >= 0.25 && math.Hypot(dx, dy) < 2.4 {
				stuck = true
			}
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
			_ = sess.SleepInterruptible(140 * time.Millisecond)
			return nil
		}
		nav.StuckStrikes = 0

		errRefX := float64(targetX-aimX) * (1280.0 / float64(frameW))
		if math.Abs(errRefX) > 55.0 {
			nav.PrevFrame = nil
			errDeg := errRefX * (90.0 / 1280.0) * 0.95
			_ = servo.TurnByDeg(sess, errDeg)
			_ = sess.SleepInterruptible(110 * time.Millisecond)
			return nil
		}

		nav.PrevFrame = vision.CloneRGBA(img)
		nav.WalkSteps++
		walkMs := 720
		if portalPx >= 160 {
			walkMs = 500
		}
		_ = act.StepMove(sess, c3.MoveForward, walkMs)
		_ = sess.SleepInterruptible(160 * time.Millisecond)
		return nil
	}) == nil
}

// StepRoomObjectApproach turns in place toward an in-room interactive label (战斗 hourglass / 随机事件 / 补给商店)
// and walks up until the [F] interact prompt appears.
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
	if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_any"]) {
		nav.Reset()
		_ = act.TapInteract(sess)
		_ = sess.SleepInterruptible(1000 * time.Millisecond)
		return true
	}
	frameW, _ := sess.FrameSize()
	if frameW <= 0 {
		frameW = 1280
	}
	aimX := frameW * 590 / 1280
	return act.WithLease(sess, func() error {
		roi := contract.RectFromArray(lay.ROIs["door_scan"])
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
			_ = servo.TurnByDeg(sess, 100.0)
			_ = sess.SleepInterruptible(140 * time.Millisecond)
			return nil
		}
		nav.BlindTurns = 0
		errRefX := float64(pt.X-aimX) * (1280.0 / float64(frameW))
		if math.Abs(errRefX) > 75.0 {
			_ = servo.TurnByDeg(sess, errRefX*(90.0/1280.0)*0.95)
			_ = sess.SleepInterruptible(110 * time.Millisecond)
			return nil
		}
		_ = act.StepMove(sess, c3.MoveForward, 460)
		_ = sess.SleepInterruptible(160 * time.Millisecond)
		return nil
	}) == nil
}
