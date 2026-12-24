package vision

import (
	"image"
	"math"
	"slices"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// DefaultAvatarMask returns the over-shoulder avatar exclusion rect (720p: [180..540, 160..720]).
func DefaultAvatarMask(w, h int) contract.Rect {
	if w <= 0 || h <= 0 {
		return contract.Rect{}
	}
	return contract.Rect{
		X: w * 180 / 1280,
		Y: h * 160 / 720,
		W: w * 360 / 1280,
		H: h - h*160/720,
	}
}

// DualTileROIs splits a wide ROI into two horizontally overlapping tiles ((0..0.54), (0.46..1.0))
// so 16:9 OCR pipelines do not downscale distant door plaques into illegible pixels.
func DualTileROIs(roi contract.Rect) [2]contract.Rect {
	if roi.W < 320 {
		return [2]contract.Rect{roi, {}}
	}
	w1 := roi.W * 54 / 100
	x2 := roi.X + roi.W*46/100
	return [2]contract.Rect{
		{X: roi.X, Y: roi.Y, W: w1, H: roi.H},
		{X: x2, Y: roi.Y, W: roi.Right() - x2, H: roi.H},
	}
}

// PeripheralFlow summarizes avatar-masked background motion and radial FOE expansion.
type PeripheralFlow struct {
	MeanShiftPx float64
	Divergence  float64
	Confidence  float64
}

// EstimatePeripheralFlow measures background optical flow across non-avatar peripheral and floor strips
// (left wall, right wall, lower-right open ground), preventing static over-shoulder avatars from
// locking ZNCC peaks to (0, 0) during clean forward runs.
func EstimatePeripheralFlow(prev, curr *image.RGBA, avatarMask contract.Rect, maxShiftPx int) PeripheralFlow {
	if prev == nil || curr == nil {
		return PeripheralFlow{}
	}
	w := min(prev.Bounds().Dx(), curr.Bounds().Dx())
	h := min(prev.Bounds().Dy(), curr.Bounds().Dy())
	if w < 160 || h < 120 {
		return PeripheralFlow{}
	}
	if maxShiftPx <= 0 {
		maxShiftPx = 24
	}
	if avatarMask.Empty() {
		avatarMask = DefaultAvatarMask(w, h)
	}
	// Three non-overlapping zones outside HUD & avatar: right-mid wall, lower-right open floor, left-lower strip.
	rightX := max(avatarMask.Right()+w*2/100, w*52/100)
	rightW := max(w*92/100-rightX, 0)
	strips := []struct {
		roi      contract.Rect
		foeSignX float64
		foeSignY float64
	}{
		{roi: contract.Rect{X: rightX, Y: h * 22 / 100, W: rightW, H: h * 34 / 100}, foeSignX: 1, foeSignY: 0},
		{roi: contract.Rect{X: rightX, Y: h * 58 / 100, W: rightW, H: h * 24 / 100}, foeSignX: 0.5, foeSignY: 1},
		{roi: contract.Rect{X: w * 4 / 100, Y: h * 38 / 100, W: max(avatarMask.X-w*6/100, 0), H: h * 32 / 100}, foeSignX: -1, foeSignY: 0.3},
	}
	var sumMag, sumDiv, sumConf, wSum float64
	for _, st := range strips {
		if st.roi.W < 36 || st.roi.H < 36 {
			continue
		}
		dx, dy, conf := EstimateShift2D(prev, curr, st.roi, maxShiftPx)
		if conf < 0.15 {
			continue
		}
		mag := math.Hypot(dx, dy)
		// Forward motion makes background pixels expand away from screen center (FOE).
		div := dx*st.foeSignX + dy*st.foeSignY
		sumMag += mag * conf
		sumDiv += div * conf
		sumConf += conf
		wSum += conf
	}
	if wSum <= 0 {
		return PeripheralFlow{}
	}
	return PeripheralFlow{
		MeanShiftPx: sumMag / wSum,
		Divergence:  sumDiv / wSum,
		Confidence:  sumConf / float64(len(strips)),
	}
}

// OffscreenEllipseSpec defines the asymmetric reticle-orbit clamping ellipse in 720p reference coordinates.
type OffscreenEllipseSpec struct {
	CenterX int
	CenterY int
	Rx      float64
	RyUp    float64
	RyDown  float64
	BandMin float64
	BandMax float64
}

func DefaultOffscreenEllipseSpec() OffscreenEllipseSpec {
	return OffscreenEllipseSpec{
		CenterX: 640, CenterY: 360,
		Rx: 470, RyUp: 244, RyDown: 188,
		BandMin: 0.78, BandMax: 1.18,
	}
}

// OffscreenIndicator describes a clamped reticle-orbit waypoint verified by its outward white chevron.
type OffscreenIndicator struct {
	Hit        bool
	Center     contract.Point
	Chevron    contract.Point
	AzimuthDeg float64 // 0=top, +90=right, 180=bottom, -90=left
	Score      float64
	Clamped    bool
}

// DetectOffscreenIndicator locates color-agnostic off-screen waypoints on the asymmetric reticle ellipse
// using local luma DoG high-pass + outward neutral-white chevron geometry validation (zero HSV saturation bias).
func DetectOffscreenIndicator(img *image.RGBA, spec OffscreenEllipseSpec) OffscreenIndicator {
	if img == nil {
		return OffscreenIndicator{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 160 || h < 120 {
		return OffscreenIndicator{}
	}
	if spec.Rx <= 0 {
		spec = DefaultOffscreenEllipseSpec()
	}
	scale := float64(h) / 720.0
	cx := float64(w) * float64(spec.CenterX) / 1280.0
	cy := float64(h) * float64(spec.CenterY) / 720.0
	rx := spec.Rx * scale
	ryUp := spec.RyUp * scale
	ryDown := spec.RyDown * scale
	step := max(int(math.Round(2.0*scale)), 2)

	// Scan asymmetric ellipse band for high-contrast bright chevron pixels (min(R,G,B) > 215, DoG > 22).
	type cand struct {
		x, y int
		dog  float64
	}
	var chevCands []cand
	yMin := max(int(cy-ryUp*math.Sqrt(spec.BandMax))-4, h*6/100)
	yMax := min(int(cy+ryDown*math.Sqrt(spec.BandMax))+4, h*92/100)
	xMin := max(int(cx-rx*math.Sqrt(spec.BandMax))-4, w*4/100)
	xMax := min(int(cx+rx*math.Sqrt(spec.BandMax))+4, w*96/100)
	blurR := max(int(math.Round(6.0*scale)), 4)

	for y := yMin; y < yMax; y += step {
		// Exclude top-left minimap and top-right stamina/currency HUD corners.
		ry := ryDown
		if float64(y) <= cy {
			ry = ryUp
		}
		dyNorm := (float64(y) - cy) / ry
		dy2 := dyNorm * dyNorm
		if dy2 > spec.BandMax {
			continue
		}
		for x := xMin; x < xMax; x += step {
			if x < w*230/1280 && y < h*220/720 {
				continue
			}
			if x > w*1060/1280 && y < h*110/720 {
				continue
			}
			dxNorm := (float64(x) - cx) / rx
			e := dxNorm*dxNorm + dy2
			if e < spec.BandMin || e > spec.BandMax {
				continue
			}
			p := y*img.Stride + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			if min(r, min(g, bl)) < 225 {
				continue
			}
			luma := 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)
			bg := localRingMeanLuma(img, x, y, blurR)
			dog := luma - bg
			if dog >= 22.0 {
				chevCands = append(chevCands, cand{x: x, y: y, dog: dog})
			}
		}
	}
	if len(chevCands) == 0 {
		return OffscreenIndicator{}
	}

	// Cluster compact white chevron pixels (distance <= 8*scale) and verify an inward icon body along -u_rad.
	radMerge := 8.0 * scale
	used := make([]bool, len(chevCands))
	best := OffscreenIndicator{}
	for i := range chevCands {
		if used[i] {
			continue
		}
		used[i] = true
		var sx, sy, sDog float64
		cnt := 0
		queue := []int{i}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			c := chevCands[cur]
			sx += float64(c.x)
			sy += float64(c.y)
			sDog += c.dog
			cnt++
			for j := i + 1; j < len(chevCands); j++ {
				if !used[j] && math.Hypot(float64(chevCands[j].x-c.x), float64(chevCands[j].y-c.y)) <= radMerge {
					used[j] = true
					queue = append(queue, j)
				}
			}
		}
		// Chevron area filter (small crisp pointer, not huge white sky/HUD banner).
		if cnt < 2 || cnt > 64 {
			continue
		}
		chX, chY := sx/float64(cnt), sy/float64(cnt)
		ux, uy := chX-cx, chY-cy
		uLen := math.Hypot(ux, uy)
		if uLen < 40*scale {
			continue
		}
		ux /= uLen
		uy /= uLen
		// Icon body sits inward from the chevron along -u_rad by ~14..22*scale px.
		inX := int(math.Round(chX - ux*16.0*scale))
		inY := int(math.Round(chY - uy*16.0*scale))
		if inX < 4 || inX >= w-4 || inY < 4 || inY >= h-4 {
			continue
		}
		iconDog := samplePatchMaxDoG(img, inX, inY, max(int(math.Round(8.0*scale)), 4), blurR)
		if iconDog < 18.0 {
			continue
		}
		score := (sDog / float64(cnt)) + 0.5*iconDog
		if score > best.Score {
			az := math.Atan2(float64(inX)-cx, -(float64(inY)-cy)) * 180.0 / math.Pi
			best = OffscreenIndicator{
				Hit:        true,
				Center:     contract.Point{X: inX, Y: inY},
				Chevron:    contract.Point{X: int(math.Round(chX)), Y: int(math.Round(chY))},
				AzimuthDeg: az,
				Score:      score,
				Clamped:    true,
			}
		}
	}
	return best
}

func localRingMeanLuma(img *image.RGBA, cx, cy, r int) float64 {
	b := img.Bounds()
	var sum float64
	var cnt int
	for _, off := range [][2]int{{-r, 0}, {r, 0}, {0, -r}, {0, r}, {-r, -r}, {r, -r}, {-r, r}, {r, r}} {
		x, y := cx+off[0], cy+off[1]
		if x < 0 || x >= b.Dx() || y < 0 || y >= b.Dy() {
			continue
		}
		p := y*img.Stride + x*4
		sum += 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
		cnt++
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

func samplePatchMaxDoG(img *image.RGBA, cx, cy, half, blurR int) float64 {
	b := img.Bounds()
	best := 0.0
	for y := max(cy-half, 0); y <= min(cy+half, b.Dy()-1); y += 2 {
		off := y * img.Stride
		for x := max(cx-half, 0); x <= min(cx+half, b.Dx()-1); x += 2 {
			p := off + x*4
			luma := 0.299*float64(img.Pix[p]) + 0.587*float64(img.Pix[p+1]) + 0.114*float64(img.Pix[p+2])
			if d := math.Abs(luma - localRingMeanLuma(img, x, y, blurR)); d > best {
				best = d
			}
		}
	}
	return best
}

// DoorwayCandidate describes a multi-cue open doorway detected outside the avatar self-mask.
type DoorwayCandidate struct {
	CenterX    int
	CenterY    int
	Box        contract.Rect
	MistPixels int
	DarkRatio  float64
	Score      float64
}

// DetectDoorways finds open 3D doorways outside avatarMask by combining:
// (1) dark/low-saturation vertical doorway core (mean_G < 85),
// (2) warm/golden floor threshold mist along the bottom lip, and
// (3) flanking warm sconce / lintel glow.
// Completely immune to glowing orange/gold avatar hair in the left-center foreground.
func DetectDoorways(img *image.RGBA, avatarMask contract.Rect) []DoorwayCandidate {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 160 || h < 120 {
		return nil
	}
	if avatarMask.Empty() {
		avatarMask = DefaultAvatarMask(w, h)
	}
	step := max(w/320, 2)
	y0, y1 := h*22/100, h*68/100
	xMin, xMax := w*12/100, w*95/100
	nCols := w/step + 1
	mistCols := make([]int, nCols)
	mistYSum := make([]int, nCols)

	for y := y0; y < y1; y += step {
		off := y * img.Stride
		for x := xMin; x < xMax; x += step {
			if avatarMask.Contains(x, y) {
				continue
			}
			p := off + x*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			if r >= 175 && g >= 135 && bl <= 135 && (r-bl) >= 55 && (g-bl) >= 32 {
				xi := x / step
				mistCols[xi]++
				mistYSum[xi] += y
			}
		}
	}

	var out []DoorwayCandidate
	var curPx, curXSum, curYSum, startXi, endXi int
	flush := func() {
		if curPx >= 6 && endXi >= startXi {
			cx := curXSum / curPx
			cy := curYSum / curPx
			bw := max((endXi-startXi+1)*step, w*36/1280)
			// Evaluate vertical dark doorway interior directly above the floor threshold mist.
			coreH := min(max(bw*2, h*80/720), h*240/720)
			coreBox := contract.Rect{
				X: max(cx-bw/2, 0),
				Y: max(cy-coreH, h*14/100),
				W: min(bw, w-max(cx-bw/2, 0)),
				H: max(cy-max(cy-coreH, h*14/100), 1),
			}
			darkRatio := measureDarkCoreRatio(img, coreBox, avatarMask, step)
			mistScore := min(float64(curPx)/36.0, 1.0)
			score := 0.50*mistScore + 0.50*darkRatio
			if curPx >= 10 || (curPx >= 6 && darkRatio >= 0.45) {
				out = append(out, DoorwayCandidate{
					CenterX:    cx,
					CenterY:    coreBox.Y + coreBox.H/2,
					Box:        coreBox,
					MistPixels: curPx,
					DarkRatio:  darkRatio,
					Score:      score,
				})
			}
		}
		curPx, curXSum, curYSum, startXi, endXi = 0, 0, 0, 0, 0
	}
	for xi, c := range mistCols {
		if c >= 1 {
			if curPx == 0 {
				startXi = xi
			}
			endXi = xi
			curPx += c
			curXSum += c * (xi * step)
			curYSum += mistYSum[xi]
		} else {
			flush()
		}
	}
	flush()
	slices.SortFunc(out, func(a, b DoorwayCandidate) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return 0
	})
	return out
}

func measureDarkCoreRatio(img *image.RGBA, box, avatarMask contract.Rect, step int) float64 {
	var dark, total int
	for y := box.Y; y < box.Bottom(); y += step {
		off := y * img.Stride
		for x := box.X; x < box.Right(); x += step {
			if avatarMask.Contains(x, y) {
				continue
			}
			p := off + x*4
			r, g, bl := img.Pix[p], img.Pix[p+1], img.Pix[p+2]
			_, sat, _ := RGBToHSV(r, g, bl)
			if int(g) < 92 || int(sat) < 42 {
				dark++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(dark) / float64(total)
}
