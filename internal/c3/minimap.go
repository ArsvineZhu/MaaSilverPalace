package c3

import (
	"image"
	"math"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// MinimapMode 表示实机小地图的四种状态。
type MinimapMode string

const (
	MinimapNorthLocked      MinimapMode = "north_locked"
	MinimapCameraLocked     MinimapMode = "camera_locked"
	MinimapTransparentArena MinimapMode = "transparent_arena"
	MinimapAbsent           MinimapMode = "map_absent"
)

// MinimapReading 封装小地图多通道解码输出的镜头航向、角色朝向与置信度。
type MinimapReading struct {
	Mode             MinimapMode
	CameraYawDeg     float64
	BodyYawDeg       float64
	Confidence       float64
	PSR              float64
	HasCameraYaw     bool
	HasBodyYaw       bool
	MeanV            float64
	CardinalAngleDeg float64
}

// minimapDecoder 维护时序最小背景缓冲与 72 方向玩家箭头模板核。
type minimapDecoder struct {
	layout      Layout
	bgSide      int
	minBg       []float32
	bgSamples   int
	dartRad     int
	dartKernels [72][]float32
}

func newMinimapDecoder(layout Layout) *minimapDecoder {
	rad := max(layout.Minimap.CropRadius, 28)
	d := &minimapDecoder{
		layout:  layout,
		bgSide:  2*rad + 1,
		dartRad: 14,
	}
	d.initDartKernels()
	return d
}

func (d *minimapDecoder) centerAndScale(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) (contract.Point, float64) {
	b := img.Bounds()
	cArr := d.layout.Minimap.CenterFor(arena)
	pt := contract.Point{X: cArr[0], Y: cArr[1]}
	if vp != nil {
		pt = vp.MapPoint(pt, b.Dx(), b.Dy(), d.layout.Minimap.Anchor)
	}
	scale := float64(b.Dy()) / 720.0
	if scale <= 0 {
		scale = 1.0
	}
	return pt, scale
}

// Decode 判别小地图模式并提取镜头偏航角与角色箭头朝向。
func (d *minimapDecoder) Decode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) MinimapReading {
	if img == nil {
		return MinimapReading{Mode: MinimapAbsent}
	}
	center, scale := d.centerAndScale(img, vp, arena)
	meanV := sampleInnerRingMeanV(img, center, 18.0*scale, 50.0*scale)
	bodyYaw, dartScore := d.readBodyYaw(img, center, scale)
	bezelR := d.layout.Minimap.BezelRadiusPx
	if bezelR <= 0 {
		bezelR = 55.7
	}
	cardDeg, cardPSR := detectCardinalBezel(img, center, bezelR*scale)
	arenaVMax := d.layout.Minimap.ArenaVMax
	if arenaVMax <= 0 {
		arenaVMax = 45.0
	}

	out := MinimapReading{
		BodyYawDeg:       bodyYaw,
		HasBodyYaw:       dartScore >= 0.34,
		MeanV:            meanV,
		CardinalAngleDeg: cardDeg,
	}

	switch {
	case cardPSR >= 2.8 && meanV >= arenaVMax:
		north, identified := northFromBezel(img, center, bezelR*scale, cardDeg)
		if !identified {
			out.Mode = MinimapCameraLocked
			return out
		}
		if math.Abs(ShortestAngleDiff(0, north)) > 4 {
			out.Mode = MinimapCameraLocked
			out.CameraYawDeg = math.Mod(-north+360.0, 360.0)
			out.HasCameraYaw = true
			out.Confidence = min(cardPSR/8.0, 1.0)
			out.PSR = cardPSR
			if out.HasBodyYaw {
				out.BodyYawDeg = math.Mod(out.CameraYawDeg+bodyYaw, 360.0)
			}
			return out
		}
		out.Mode = MinimapNorthLocked
	case meanV < arenaVMax && dartScore >= 0.45:
		out.Mode = MinimapTransparentArena
	case meanV >= arenaVMax && dartScore >= 0.36:
		out.Mode = MinimapNorthLocked
	default:
		out.Mode = MinimapAbsent
		return out
	}

	yaw, psr, ok := d.readPolarFrustum90(img, center, scale)
	if ok {
		out.CameraYawDeg = yaw
		out.HasCameraYaw = true
		out.PSR = psr
		out.Confidence = min(psr/6.0, 1.0)
	}
	return out
}

// detectCardinalBezel 在小地图外框定位每 90 度重复的圆形方位标记。
func detectCardinalBezel(img *image.RGBA, center contract.Point, r float64) (float64, float64) {
	b := img.Bounds()
	if r <= 0 {
		return 0, 0
	}
	scale := r / 55.7
	luma := func(x, y float64) float64 {
		p := image.Pt(int(math.Round(x)), int(math.Round(y)))
		if !p.In(b) {
			return 0
		}
		i := img.PixOffset(p.X, p.Y)
		return 0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])
	}
	var scores [90]float64
	bestIdx, bestVal := 0, -math.MaxFloat64
	for deg := range 90 {
		var marks [4]float64
		for k := range 4 {
			a := float64(deg+90*k) * math.Pi / 180
			x, y := float64(center.X)+r*math.Sin(a), float64(center.Y)-r*math.Cos(a)
			var rim, inner float64
			for j := range 24 {
				t := float64(j) * math.Pi / 12
				s, c := math.Sin(t)*scale, math.Cos(t)*scale
				rim += luma(x+5*s, y+5*c)
				inner += luma(x+2*s, y+2*c)
			}
			marks[k] = (rim - inner) / 24
		}
		// 取中间两个标记，降低任务图标遮挡单个方位的影响。
		for i := 1; i < len(marks); i++ {
			for j := i; j > 0 && marks[j] < marks[j-1]; j-- {
				marks[j], marks[j-1] = marks[j-1], marks[j]
			}
		}
		scores[deg] = (marks[1] + marks[2]) / 2
		if scores[deg] > bestVal {
			bestIdx, bestVal = deg, scores[deg]
		}
	}
	if bestVal <= 0 {
		return 0, 0
	}
	var sideSum, sideSq, sideCnt float64
	for i, v := range scores {
		if min(absInt(i-bestIdx), 90-absInt(i-bestIdx)) > 12 {
			sideSum += v
			sideSq += v * v
			sideCnt++
		}
	}
	mean := sideSum / sideCnt
	std := math.Sqrt(max(sideSq/sideCnt-mean*mean, 1e-6))
	psr := (bestVal - mean) / std
	// 对峰顶邻域求质心，减小采样偏差。
	var offset, weight float64
	for d := -5; d <= 5; d++ {
		w := max(0, scores[(bestIdx+d+90)%90]-mean)
		offset += float64(d) * w
		weight += w
	}
	if weight > 0 {
		offset /= weight
	}
	return math.Mod(float64(bestIdx)+offset+90, 90), psr
}

func sampleInnerRingMeanV(img *image.RGBA, center contract.Point, rIn, rOut float64) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	rad := int(math.Ceil(rOut))
	rIn2, rOut2 := rIn*rIn, rOut*rOut
	var sum float64
	var cnt int
	for dy := -rad; dy <= rad; dy += 2 {
		sy := center.Y + dy
		if sy < 0 || sy >= h {
			continue
		}
		off := sy * img.Stride
		for dx := -rad; dx <= rad; dx += 2 {
			d2 := float64(dx*dx + dy*dy)
			if d2 < rIn2 || d2 > rOut2 {
				continue
			}
			sx := center.X + dx
			if sx < 0 || sx >= w {
				continue
			}
			p := off + sx*4
			sum += float64(max(img.Pix[p], max(img.Pix[p+1], img.Pix[p+2])))
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
