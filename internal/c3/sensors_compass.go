package c3

import (
	"image"
	"math"
	"sync"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type compassTemplateKey struct {
	side         int
	halfAngleDeg float64
	innerRadPx   float64
	outerDepthPx float64
}

var (
	compassTemplatesMu    sync.RWMutex
	compassTemplatesCache = map[compassTemplateKey]*[360][]float32{}
)

// compassTemplateBank 按进程懒加载并缓存不可变 360 度视锥相关模板，避免重复分配内存。
func compassTemplateBank(side int, f FrustumSpec) *[360][]float32 {
	key := compassTemplateKey{
		side:         side,
		halfAngleDeg: f.HalfAngleDeg,
		innerRadPx:   f.InnerRadiusPx,
		outerDepthPx: f.OuterDepthPx,
	}
	compassTemplatesMu.RLock()
	if bank, ok := compassTemplatesCache[key]; ok {
		compassTemplatesMu.RUnlock()
		return bank
	}
	compassTemplatesMu.RUnlock()

	rad := side / 2
	halfRad := f.HalfAngleDeg * math.Pi / 180.0
	cosHalf := math.Cos(halfRad)
	invDenom := 1.0 / max(1.0-cosHalf, 1e-3)
	cx, cy := float64(rad), float64(rad)
	nPix := side * side
	flat := make([]float32, 360*nPix)
	bank := new([360][]float32)

	for deg := range 360 {
		vec := flat[deg*nPix : (deg+1)*nPix]
		ang := float64(deg) * math.Pi / 180.0
		dx0 := math.Sin(ang)
		dy0 := -math.Cos(ang)
		var sum float64
		for y := range side {
			for x := range side {
				rx, ry := float64(x)-cx, float64(y)-cy
				dist := math.Hypot(rx, ry)
				if dist < f.InnerRadiusPx || dist > f.OuterDepthPx {
					continue
				}
				dot := (rx*dx0 + ry*dy0) / dist
				if dot >= cosHalf {
					w := (dot - cosHalf) * invDenom
					vec[y*side+x] = float32(w)
					sum += w
				}
			}
		}
		if sum > 0 {
			mean := float32(sum / float64(nPix))
			var sq float64
			for i := range vec {
				vec[i] -= mean
				sq += float64(vec[i]) * float64(vec[i])
			}
			norm := float32(math.Sqrt(sq))
			if norm > 1e-6 {
				for i := range vec {
					vec[i] /= norm
				}
			}
		}
		bank[deg] = vec
	}

	compassTemplatesMu.Lock()
	if existing, ok := compassTemplatesCache[key]; ok {
		compassTemplatesMu.Unlock()
		return existing
	}
	compassTemplatesCache[key] = bank
	compassTemplatesMu.Unlock()
	return bank
}

// CompassSensor 融合四模式小地图解码与懒加载 360 度视锥相关兜底，估计镜头偏航角 [0, 360)。
type CompassSensor struct {
	layout  Layout
	side    int
	signal  []float32
	decoder *minimapDecoder
}

// NewCompassSensor 创建罗盘偏航传感器。
func NewCompassSensor(layout Layout) *CompassSensor {
	rad := max(layout.Minimap.CropRadius, 24)
	side := 2*rad + 1
	return &CompassSensor{
		layout:  layout,
		side:    side,
		signal:  make([]float32, side*side),
		decoder: newMinimapDecoder(layout),
	}
}

// DecodeSampleCount 返回底层小地图解码器已采样帧数（用于回归验证单次 Decode 调用）。
func (cs *CompassSensor) DecodeSampleCount() int {
	if cs == nil || cs.decoder == nil {
		return 0
	}
	return cs.decoder.bgSamples
}

// ReadYaw 以大世界模式读取当前镜头偏航角。
func (cs *CompassSensor) ReadYaw(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}) (float64, float64, bool) {
	return cs.ReadYawMode(img, vp, false)
}

// ReadYawMode 在统一标定小地图中心优先执行四模式外框/正交视锥解码，未命中时回退 360 度视锥模板相关。
func (cs *CompassSensor) ReadYawMode(img *image.RGBA, vp interface {
	MapPoint(contract.Point, int, int, contract.AnchorMode) contract.Point
}, arena bool) (float64, float64, bool) {
	if img == nil {
		return 0, 0, false
	}
	if cs.decoder != nil {
		mr := cs.decoder.Decode(img, vp, arena)
		if mr.HasCameraYaw && mr.Mode != MinimapAbsent {
			return mr.CameraYawDeg, mr.Confidence, true
		}
		if mr.Mode == MinimapCameraLocked {
			return 0, 0, false
		}
	}
	b := img.Bounds()
	cArr := cs.layout.Minimap.CenterFor(arena)
	centerRef := contract.Point{X: cArr[0], Y: cArr[1]}
	center := centerRef
	if vp != nil {
		center = vp.MapPoint(centerRef, b.Dx(), b.Dy(), cs.layout.Minimap.Anchor)
	}
	rad := cs.side / 2
	nPix := cs.side * cs.side
	if len(cs.signal) != nPix {
		cs.signal = make([]float32, nPix)
	} else {
		clear(cs.signal)
	}
	signal := cs.signal
	f := cs.layout.Minimap.Frustum
	var active int
	var sigSq float64

	for y := range cs.side {
		sy := center.Y - rad + y
		if sy < 0 || sy >= b.Dy() {
			continue
		}
		off := sy * img.Stride
		for x := range cs.side {
			sx := center.X - rad + x
			if sx < 0 || sx >= b.Dx() {
				continue
			}
			p := off + sx*4
			r, g, bl := int(img.Pix[p]), int(img.Pix[p+1]), int(img.Pix[p+2])
			luma := (299*r + 587*g + 114*bl) / 1000
			chroma := max(r, g, bl) - min(r, g, bl)
			if luma >= f.WhiteLumaMin && chroma <= f.WhiteChromaMax {
				val := float32(luma - f.WhiteLumaMin + 16)
				signal[y*cs.side+x] = val
				sigSq += float64(val) * float64(val)
				active++
			}
		}
	}
	if active < 8 || sigSq <= 1e-5 {
		return 0, 0, false
	}
	sigNorm := float32(math.Sqrt(sigSq))

	templates := compassTemplateBank(cs.side, f)
	var scores [360]float64
	bestDeg, bestScore := 0, -1.0
	for deg := range 360 {
		tpl := templates[deg]
		var dot float32
		for i, v := range signal {
			if v != 0 {
				dot += v * tpl[i]
			}
		}
		sc := float64(dot / sigNorm)
		scores[deg] = sc
		if sc > bestScore {
			bestScore, bestDeg = sc, deg
		}
	}
	if bestScore < 0.12 {
		return 0, bestScore, false
	}
	prev := scores[(bestDeg+359)%360]
	next := scores[(bestDeg+1)%360]
	denom := 2.0 * (2.0*bestScore - prev - next)
	offset := 0.0
	if math.Abs(denom) > 1e-6 {
		offset = clampFloat((prev-next)/denom, -0.5, 0.5)
	}
	yaw := math.Mod(float64(bestDeg)+offset+360.0, 360.0)
	return yaw, bestScore, true
}
