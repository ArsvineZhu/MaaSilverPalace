package c3

import (
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// AudioTapReader 抽象 L0 进程音频回环缓冲读取接口，避免 L1 直接起协程或依赖 Windows 系统调用。
type AudioTapReader interface {
	SampleRate() int
	SnapshotRecent(dst []float32) (int, int64)
}

// FlashKind 表示《白银之城》全屏正交十字预警光效类型。
type FlashKind string

const (
	FlashNone      FlashKind = "none"
	FlashGoldParry FlashKind = "gold_parry"
	FlashRedDodge  FlashKind = "red_dodge"
)

// FlashDetection 保存单帧十字闪光视觉检测结果（实机 938 帧标定）。
type FlashDetection struct {
	Kind      FlashKind
	HCov      float64
	VCov      float64
	GoldRatio float64
	RedRatio  float64
	CenterX   int
	CenterY   int
}

// FlashClassifier 为可选扩展接口，便于后续接入 ONNX 视觉闪光模型而不改动战斗内核。
type FlashClassifier interface {
	ClassifyFlash(img *image.RGBA) FlashDetection
}

// AudioChimeDetection 保存 7.8–10.2kHz 敌方预警金属清脆声检测结果（实机 80 秒 48kHz 进程音频标定）。
type AudioChimeDetection struct {
	Triggered bool
	Energy    float64
	JumpRatio float64
	Purity    float64
}

// AlertActionKind 表示音画融合后的实时预警决策意图。
type AlertActionKind string

const (
	AlertNone      AlertActionKind = "none"
	AlertArmedWait AlertActionKind = "armed_wait"
	AlertParryNow  AlertActionKind = "parry_now"
	AlertDodgeNow  AlertActionKind = "dodge_now"
)

// BattleAlert 汇总当前帧的音画融合预警状态，供事件驱动战斗状态树 P0 决策使用。
type BattleAlert struct {
	Action  AlertActionKind
	Source  string
	Flash   FlashDetection
	Audio   AudioChimeDetection
	Armed   bool
	ArmedAt time.Time
}

// BattleAlertSensor 实现《白银之城》专用音画融合预警感知器：
// 1. 视觉通道：检测全屏正交十字闪光（水平全幅亮束 >=72% + 垂直全高亮束 >=65% + 光晕金/红色度分类）；
// 2. 音频通道：从 L0 ProcessAudioTap 同步拉取最近 420ms PCM，在 7.8–10.2kHz 窄带检测清脆金属预警声；
// 3. 武装窗口：命中十字金光或预警声后立即解除普攻锁定并进入高频采样态，等待首帧 [RMB] 化解或 280ms 主动化解。
type BattleAlertSensor struct {
	audio      AudioTapReader
	classifier FlashClassifier
	pcmBuf     []float32

	lastFlashAt      time.Time
	lastAudioChimeAt time.Time
	lastParryFireAt  time.Time
	lastDodgeFireAt  time.Time

	armedKind          FlashKind
	armedSource        string
	armedAt            time.Time
	armedUntil         time.Time
	proactiveParrySent bool
}

func NewBattleAlertSensor(audio AudioTapReader) *BattleAlertSensor {
	return &BattleAlertSensor{
		audio:  audio,
		pcmBuf: make([]float32, 20480), // ~426ms @ 48kHz
	}
}

func (s *BattleAlertSensor) SetFlashClassifier(c FlashClassifier) {
	s.classifier = c
}

// NotifyDefensiveActionHandled 在 QTE 或主动防反触发后立即清空当前武装窗口，防止重复补按。
func (s *BattleAlertSensor) NotifyDefensiveActionHandled(now time.Time) {
	s.armedKind = FlashNone
	s.armedSource = ""
	s.armedUntil = time.Time{}
	s.proactiveParrySent = true
	s.lastParryFireAt = now
	s.lastDodgeFireAt = now
}

// Observe 在每帧主循环中无阻塞地融合视觉十字光与进程音频预警，返回当前 P0 预警决策。
// inCombatHUD 为 false（例如大招全屏动画过场）时直接静音复位，彻底杜绝过场误触发。
func (s *BattleAlertSensor) Observe(img *image.RGBA, inCombatHUD bool, now time.Time) BattleAlert {
	if !inCombatHUD || img == nil {
		s.armedKind = FlashNone
		s.armedUntil = time.Time{}
		return BattleAlert{Action: AlertNone}
	}

	var flash FlashDetection
	if s.classifier != nil {
		flash = s.classifier.ClassifyFlash(img)
	} else {
		flash = DetectOrthogonalCrossFlash(img)
	}
	chime := s.detectAudioChime(now)

	out := BattleAlert{
		Action: AlertNone,
		Flash:  flash,
		Audio:  chime,
	}

	// 红光十字预警属于不可化解重击：立即触发闪避获取无敌帧。
	if flash.Kind == FlashRedDodge && (s.lastDodgeFireAt.IsZero() || now.Sub(s.lastDodgeFireAt) >= 650*time.Millisecond) {
		s.lastFlashAt = now
		s.lastDodgeFireAt = now
		s.armedKind = FlashNone
		s.armedUntil = time.Time{}
		out.Action = AlertDodgeNow
		out.Source = "visual_red_cross"
		return out
	}

	// 金光十字预警：立即武装化解监听窗（1.8s），解除普攻/移动前摇并准备首帧抓 [RMB] 或 280ms 主动化解。
	if flash.Kind == FlashGoldParry && (s.lastFlashAt.IsZero() || now.Sub(s.lastFlashAt) >= 500*time.Millisecond) {
		s.lastFlashAt = now
		s.armedKind = FlashGoldParry
		s.armedSource = "visual_gold_cross"
		s.armedAt = now
		s.armedUntil = now.Add(1800 * time.Millisecond)
		s.proactiveParrySent = false
	} else if chime.Triggered && s.armedKind == FlashNone &&
		(s.lastParryFireAt.IsZero() || now.Sub(s.lastParryFireAt) >= 650*time.Millisecond) {
		// 纯声学提前预警：进入短暂 550ms 武装监听窗（快于帧采 1-2 帧解除长按攻击，等待视觉/QTE 落地）。
		s.armedKind = FlashGoldParry
		s.armedSource = "audio_chime"
		s.armedAt = now
		s.armedUntil = now.Add(550 * time.Millisecond)
		s.proactiveParrySent = true // 仅声学单源时不盲发主动化解，等待视觉/QTE 二次确认
	}

	if s.armedKind == FlashGoldParry && now.Before(s.armedUntil) {
		out.Armed = true
		out.ArmedAt = s.armedAt
		out.Source = s.armedSource
		elapsed := now.Sub(s.armedAt)
		// 视觉确认十字金光后 260ms 若未先被 [RMB] QTE 截获，则主动发一次化解（兼顾近战快怪与慢动作 Boss）。
		if !s.proactiveParrySent && elapsed >= 260*time.Millisecond &&
			(s.lastParryFireAt.IsZero() || now.Sub(s.lastParryFireAt) >= 900*time.Millisecond) {
			s.proactiveParrySent = true
			s.lastParryFireAt = now
			out.Action = AlertParryNow
			return out
		}
		// 闪光前 260ms 或纯声学预警前 160ms 内暂停长按普攻并高频重采样（<=10ms）抢抓首帧 QTE。
		holdWindow := 260 * time.Millisecond
		if s.armedSource == "audio_chime" {
			holdWindow = 160 * time.Millisecond
		}
		if elapsed < holdWindow {
			out.Action = AlertArmedWait
		}
		return out
	}

	s.armedKind = FlashNone
	s.armedSource = ""
	return out
}

// DetectOrthogonalCrossFlash 检测《白银之城》敌方预警特有的全屏正交十字闪光：
// 一条横贯全屏的亮白/金/红水平光束（宽度覆盖率 >=72%）与一条纵贯全高的亮束（高度覆盖率 >=65%）正交相交。
// 实测在 938 帧（周本生与死 + 希尔伯特 13 怪火光混战）中实现 5/5 命中且 0 误报（厄什栗单向红斩与绝技过场均被排除）。
func DetectOrthogonalCrossFlash(img *image.RGBA) FlashDetection {
	if img == nil {
		return FlashDetection{Kind: FlashNone}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 320 || h < 180 {
		return FlashDetection{Kind: FlashNone}
	}
	bestRow, hCov := scanHorizontalFlashBeam(img, w, h)
	if hCov < 0.72 {
		return FlashDetection{Kind: FlashNone, HCov: hCov}
	}
	bestCol, vCov := scanVerticalFlashBeam(img, w, h)
	if vCov < 0.65 {
		return FlashDetection{Kind: FlashNone, HCov: hCov, VCov: vCov, CenterX: bestCol, CenterY: bestRow}
	}
	goldRatio, redRatio := measureCrossHaloChroma(img, w, h, bestCol, bestRow)
	det := FlashDetection{
		Kind:      FlashNone,
		HCov:      hCov,
		VCov:      vCov,
		GoldRatio: goldRatio,
		RedRatio:  redRatio,
		CenterX:   bestCol,
		CenterY:   bestRow,
	}
	switch {
	case redRatio >= 0.08 && redRatio > goldRatio*1.3:
		det.Kind = FlashRedDodge
	case goldRatio >= 0.05 && goldRatio >= redRatio*1.5:
		det.Kind = FlashGoldParry
	case hCov >= 0.80 && vCov >= 0.72 && redRatio < 0.04:
		// 极强白金核心过曝导致两侧光晕饱和度略低时，依然按高置信度化解十字光处理。
		det.Kind = FlashGoldParry
	}
	return det
}

func isFlashCorePixel(r, g, bl uint8) bool {
	return r >= 225 && (g >= 205 || (r >= 230 && g <= 120 && bl <= 120))
}

func scanHorizontalFlashBeam(img *image.RGBA, w, h int) (int, float64) {
	xMin, xMax := w/20, w*19/20
	xStep := max(w/160, 4)
	rowSamples := max((xMax-xMin+xStep-1)/xStep, 1)
	yScanMax := min(h-h/11, h*90/100) // 排除底部居中血条所在行
	bestRow, bestRowHits := -1, 0
	for y := max(h/30, 12); y < yScanMax; y += max(h/240, 2) {
		off := y * img.Stride
		hits := 0
		for x := xMin; x < xMax; x += xStep {
			p := off + x*4
			if isFlashCorePixel(img.Pix[p], img.Pix[p+1], img.Pix[p+2]) {
				hits++
			}
		}
		if hits > bestRowHits {
			bestRowHits, bestRow = hits, y
		}
	}
	return bestRow, float64(bestRowHits) / float64(rowSamples)
}

func scanVerticalFlashBeam(img *image.RGBA, w, h int) (int, float64) {
	yMin, yMax := h/20, h*19/20
	yStep := max(h/90, 4)
	colSamples := max((yMax-yMin+yStep-1)/yStep, 1)
	bestCol, bestColHits := -1, 0
	for x := w / 6; x < w*5/6; x += max(w/320, 3) {
		hits := 0
		for y := yMin; y < yMax; y += yStep {
			p := y*img.Stride + x*4
			if isFlashCorePixel(img.Pix[p], img.Pix[p+1], img.Pix[p+2]) {
				hits++
			}
		}
		if hits > bestColHits {
			bestColHits, bestCol = hits, x
		}
	}
	return bestCol, float64(bestColHits) / float64(colSamples)
}

func measureCrossHaloChroma(img *image.RGBA, w, h, cx, cy int) (float64, float64) {
	scale := float64(h) / 720.0
	d1 := max(int(math.Round(6*scale)), 3)
	d2 := max(int(math.Round(11*scale)), 6)
	var goldPx, redPx, totalHalo int
	sampleHalo := func(x, y int) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		p := y*img.Stride + x*4
		hue, sat, val := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
		totalHalo++
		if val >= 160 && sat >= 85 {
			if hue >= 12 && hue <= 36 {
				goldPx++
			} else if hue <= 9 || hue >= 166 {
				redPx++
			}
		}
	}
	for x := w / 20; x < w*19/20; x += max(w/100, 6) {
		for _, dy := range []int{-d2, -d1, d1, d2} {
			sampleHalo(x, cy+dy)
		}
	}
	for y := h / 20; y < h*19/20; y += max(h/60, 6) {
		for _, dx := range []int{-d2, -d1, d1, d2} {
			sampleHalo(cx+dx, y)
		}
	}
	denom := float64(max(totalHalo, 1))
	return float64(goldPx) / denom, float64(redPx) / denom
}

var (
	silverPalaceChimeFreqs = []float64{7800, 8600, 9400, 10200}
	silverPalaceMidFreqs   = []float64{1200, 2000, 3000}
)

func (s *BattleAlertSensor) detectAudioChime(now time.Time) AudioChimeDetection {
	if s.audio == nil {
		return AudioChimeDetection{}
	}
	if !s.lastAudioChimeAt.IsZero() && now.Sub(s.lastAudioChimeAt) < 550*time.Millisecond {
		return AudioChimeDetection{}
	}
	n, _ := s.audio.SnapshotRecent(s.pcmBuf)
	sr := s.audio.SampleRate()
	if sr <= 0 {
		sr = 48000
	}
	det := AnalyzeAudioChimePCM(s.pcmBuf[:n], sr)
	if det.Triggered {
		s.lastAudioChimeAt = now
	}
	return det
}

// AnalyzeAudioChimePCM 在单声道游戏进程音频窗口中检测《白银之城》7.8–10.2kHz 金属清脆预警瞬态。
// 要求最近 40ms 内的窄带能量相较前 300ms 均值跃升 >=45x、绝对能量 >=2.0e-6 且高/中频纯度 >=0.45。
func AnalyzeAudioChimePCM(pcm []float32, sampleRate int) AudioChimeDetection {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	win := sampleRate / 50 // 20ms (960 samples @ 48kHz)
	hop := sampleRate / 100
	minSamples := win + hop*36 // >= 380ms
	if len(pcm) < minSamples || win < 64 {
		return AudioChimeDetection{}
	}
	nWin := (len(pcm) - win) / hop
	if nWin < 36 {
		return AudioChimeDetection{}
	}

	// 计算基线均值（倒数第 36..第 6 窗口，对应前 360ms..60ms）
	bgStart := nWin - 36
	bgEnd := nWin - 6
	var bgSum float64
	for i := bgStart; i < bgEnd; i++ {
		seg := pcm[i*hop : i*hop+win]
		bgSum += bandEnergyGoertzel(seg, float64(sampleRate), silverPalaceChimeFreqs)
	}
	bgMean := bgSum / float64(bgEnd-bgStart)

	// 在最近 5 个窗口（最新 50ms）中寻找最高预警瞬态峰。
	var best AudioChimeDetection
	for i := nWin - 5; i < nWin; i++ {
		seg := pcm[i*hop : i*hop+win]
		hiE := bandEnergyGoertzel(seg, float64(sampleRate), silverPalaceChimeFreqs)
		midE := bandEnergyGoertzel(seg, float64(sampleRate), silverPalaceMidFreqs)
		ratio := hiE / (bgMean + 1e-9)
		purity := hiE / (midE + 1e-9)
		if ratio > best.JumpRatio {
			best = AudioChimeDetection{
				Energy:    hiE,
				JumpRatio: ratio,
				Purity:    purity,
				Triggered: ratio >= 45.0 && hiE >= 2.0e-6 && purity >= 0.45,
			}
		}
	}
	return best
}

func bandEnergyGoertzel(seg []float32, sr float64, freqs []float64) float64 {
	if len(seg) == 0 || len(freqs) == 0 {
		return 0
	}
	var sum float64
	for _, f := range freqs {
		sum += goertzelPower32(seg, sr, f)
	}
	return sum / float64(len(freqs))
}

func goertzelPower32(seg []float32, sr, freq float64) float64 {
	w := 2.0 * math.Pi * freq / sr
	coeff := 2.0 * math.Cos(w)
	var s1, s2 float64
	for _, x := range seg {
		s0 := float64(x) + coeff*s1 - s2
		s2 = s1
		s1 = s0
	}
	n := float64(len(seg))
	return (s1*s1 + s2*s2 - coeff*s1*s2) / (n * n)
}
