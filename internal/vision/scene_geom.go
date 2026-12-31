package vision

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// DefaultAvatarMask 返回越肩角色自遮挡排除区域（720p 基准：[180..540, 160..720]）。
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

// DualTileROIs 将宽 ROI 拆分为左右重叠的两块（0..0.54 与 0.46..1.0），避免远景门牌在 16:9 缩放下失真。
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

// PeripheralFlow 汇总剔除主角遮挡后的背景光流位移与径向发散度。
type PeripheralFlow struct {
	MeanShiftPx float64
	Divergence  float64
	Confidence  float64
}

// EstimatePeripheralFlow 在非角色外围条带（右中墙面、右下地面、左下边缘）估计背景光流，
// 防止静止的越肩角色在正常前进时把 ZNCC 峰值锁死在 (0, 0)。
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

// OffscreenEllipseSpec 定义 720p 基准下的非对称屏外路标轨道椭圆参数。
type OffscreenEllipseSpec struct {
	CenterX int
	CenterY int
	Rx      float64
	RyUp    float64
	RyDown  float64
	BandMin float64
	BandMax float64
	Exclude []contract.Rect
}

// DefaultOffscreenEllipseSpec 返回默认非对称屏外路标椭圆规格。
func DefaultOffscreenEllipseSpec() OffscreenEllipseSpec {
	return OffscreenEllipseSpec{
		CenterX: 640, CenterY: 360,
		Rx: 470, RyUp: 244, RyDown: 188,
		BandMin: 0.78, BandMax: 1.18,
	}
}

// OffscreenIndicator 描述经外向白色箭头验证的屏外轨道指示标。
type OffscreenIndicator struct {
	Hit        bool
	Center     contract.Point
	Chevron    contract.Point
	AzimuthDeg float64 // 0=正上，+90=正右，180=正下，-90=正左
	Score      float64
	Clamped    bool
}

// DetectOffscreenIndicator 使用局部亮度 DoG 高通与外向白色三角箭头几何约束，
// 在非对称椭圆带上以颜色无关方式定位屏外路标指示器。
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
		defaults := DefaultOffscreenEllipseSpec()
		defaults.Exclude = spec.Exclude
		spec = defaults
	}
	scale := float64(h) / 720.0
	cx := float64(w) * float64(spec.CenterX) / 1280.0
	cy := float64(h) * float64(spec.CenterY) / 720.0
	rx := spec.Rx * scale
	ryUp := spec.RyUp * scale
	ryDown := spec.RyDown * scale
	step := max(int(math.Round(2.0*scale)), 2)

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
			if isExcluded(x, y, spec.Exclude) {
				continue
			}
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
		inX := int(math.Round(chX - ux*16.0*scale))
		inY := int(math.Round(chY - uy*16.0*scale))
		if inX < 4 || inX >= w-4 || inY < 4 || inY >= h-4 || isExcluded(inX, inY, spec.Exclude) {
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
