package c3

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// YawCalibrationDue 按本地日历和游戏进程判断是否需要重新标定。
func YawCalibrationDue(policy string, measured time.Time, previousSession, session string, now time.Time) bool {
	if measured.IsZero() {
		return true
	}
	switch policy {
	case "startup":
		return previousSession != session
	case "weekly":
		y1, w1 := measured.In(now.Location()).ISOWeek()
		y2, w2 := now.ISOWeek()
		return y1 != y2 || w1 != w2
	case "", "once":
		return false
	case "daily":
		return measured.In(now.Location()).Format("2006-01-02") != now.Format("2006-01-02")
	default:
		return true
	}
}

func yawGameSession(sess *platform.Session) string {
	for _, ch := range sess.Config().Channels {
		if pid, ok := platform.FindWindowPID(ch.WindowClassRegex, ch.WindowTitleRegex); ok {
			return fmt.Sprintf("game:%d", pid)
		}
	}
	return fmt.Sprintf("agent:%d", os.Getpid())
}

type yawProbe struct {
	sess    *platform.Session
	eng     *vision.Engine
	act     *Actuators
	compass *CompassSensor
	wheel   ROISpec
}

// read 从框架取得独立帧，供前后小地图差分使用。
func (p *yawProbe) read() (*image.RGBA, error) {
	img, err := p.sess.Capture()
	if err != nil {
		return nil, err
	}
	if _, _, hit := p.eng.MatchKeywords(img, p.wheel.Rect(), p.wheel.Anchor, p.wheel.Terms); !hit {
		return nil, fmt.Errorf("当前画面未确认处于普通大世界")
	}
	return vision.CloneRGBA(img), nil
}

func (p *yawProbe) saveFailure(before, after image.Image) {
	dir := p.sess.Paths().UserDataPath("debug", "camera_calibration")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	stamp := time.Now().UnixNano()
	for name, img := range map[string]image.Image{"before": before, "after": after} {
		if img == nil {
			continue
		}
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%d_%s.png", stamp, name)))
		if err != nil {
			continue
		}
		_ = png.Encode(f, img)
		_ = f.Close()
	}
}

func (p *yawProbe) leg(dx int, sent *int) (float64, error) {
	before, err := p.read()
	if err != nil {
		return 0, err
	}
	if err := p.act.RotateCamera(p.sess, dx, 0); err != nil {
		return 0, err
	}
	*sent += dx
	if err := p.sess.SleepInterruptible(250 * time.Millisecond); err != nil {
		return 0, err
	}
	after, err := p.read()
	if err != nil {
		return 0, err
	}
	delta, confidence, valid := p.compass.MinimapYawDelta(before, after, p.sess.Viewport())
	p.sess.Diag().Emit("camera", "calibration_leg", map[string]any{
		"dx": dx, "delta": delta, "confidence": confidence,
	})
	if !valid || delta*float64(dx) <= 0 || math.Abs(delta) < 3 || math.Abs(delta) > 165 {
		p.saveFailure(before, after)
		return 0, fmt.Errorf("小地图未测得有效转角 %.2f°", delta)
	}
	return delta, nil
}

func (p *yawProbe) pair(probe int, direction int, sent *int, maxAsym float64) ([2]float64, error) {
	var rates [2]float64
	for i, dx := range [2]int{probe * direction, -probe * direction} {
		delta, err := p.leg(dx, sent)
		if err != nil {
			return rates, err
		}
		rates[i] = delta / float64(dx)
	}
	if math.Abs(rates[0]-rates[1])/max(rates[0], rates[1]) > maxAsym {
		return rates, fmt.Errorf("双向标定偏差过大 %.5f / %.5f", rates[0], rates[1])
	}
	return rates, nil
}

func (p *yawProbe) measure(probe, pairs int, maxAsym float64) (float64, error) {
	sent := 0
	defer func() {
		if sent != 0 {
			if _, err := p.read(); err == nil {
				_ = p.act.RotateCamera(p.sess, -sent, 0)
			}
		}
	}()
	samples := make([]float64, 0, pairs*2)
	for i := range pairs {
		direction := 1
		if i%2 != 0 {
			direction = -1
		}
		rates, err := p.pair(probe, direction, &sent, maxAsym)
		if err != nil {
			return 0, err
		}
		samples = append(samples, rates[:]...)
	}
	lo, hi := samples[0], samples[0]
	for _, v := range samples {
		lo, hi = min(lo, v), max(hi, v)
	}
	asym := (hi - lo) / ((hi + lo) / 2)
	if asym > maxAsym {
		return 0, fmt.Errorf("双向标定偏差过大 %.3f", asym)
	}
	sort.Float64s(samples)
	rate := (samples[(len(samples)-1)/2] + samples[len(samples)/2]) / 2
	if rate <= 0.005 || rate >= 2 {
		return 0, fmt.Errorf("标定结果超出有效范围 %.5f", rate)
	}
	// 半程复测用于排除小角度视锥误匹配，复用同一双向探针。
	check, err := p.pair(probe/2, 1, &sent, maxAsym)
	if err != nil {
		return 0, err
	}
	checkRate := (check[0] + check[1]) / 2
	if math.Abs(checkRate-rate)/max(checkRate, rate) > maxAsym {
		return 0, fmt.Errorf("不同位移的标定系数不一致 %.5f / %.5f", rate, checkRate)
	}
	return rate, nil
}

// EnsureYawCalibration 在普通大世界 HUD 和稳定小地图下测量鼠标位移对应的偏航角。
func EnsureYawCalibration(sess *platform.Session, eng *vision.Engine, act *Actuators, servo *CameraServo, cal *MotionCalibrator, force bool) (bool, error) {
	if sess == nil || eng == nil || act == nil || servo == nil || servo.compass == nil || servo.compass.decoder == nil || cal == nil {
		return false, fmt.Errorf("镜头标定缺少会话")
	}
	cfg := sess.Config().C3.Camera
	raw, err := sess.GetNodeJSON("Camera_Calibrate")
	if err != nil {
		return false, fmt.Errorf("读取镜头标定设置失败: %w", err)
	}
	var node struct {
		Attach struct {
			Schedule string `json:"yaw_schedule"`
		} `json:"attach"`
	}
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return false, fmt.Errorf("解析镜头标定设置失败: %w", err)
	}
	policy := node.Attach.Schedule
	if policy != "" && policy != "startup" && policy != "daily" && policy != "weekly" && policy != "once" {
		return false, fmt.Errorf("未知镜头标定周期 %q", policy)
	}
	now, session := time.Now(), yawGameSession(sess)
	profile := cal.Profile()
	due := force || !profile.Calibrated || YawCalibrationDue(policy, profile.YawMeasuredAt, profile.YawSession, session, now)
	if !due {
		servo.SetDegPerPx(profile.YawDegPerPx)
		return false, nil
	}
	wheel, ok := act.Layout().HUDROIs["world_wheel"]
	if !ok {
		return false, fmt.Errorf("缺少大世界 HUD 定义")
	}
	p := &yawProbe{sess: sess, eng: eng, act: act, compass: servo.compass, wheel: wheel}
	if _, err := p.read(); err != nil {
		return false, err
	}
	probe := cfg.ProbeDxPx
	if probe < 260 {
		probe = 1800
	}
	pairs := max(cfg.CalibrationPairs, 1)
	maxAsym := cfg.MaxAsymmetryRatio
	if maxAsym <= 0 {
		maxAsym = 0.25
	}
	err = act.WithLease(sess, func() error {
		rate, err := p.measure(probe, pairs, maxAsym)
		if err != nil {
			return err
		}
		cal.SetYawDegPerPx(rate)
		cal.profile.YawMeasuredAt, cal.profile.YawSession = now, session
		if err := cal.Save(); err != nil {
			return err
		}
		servo.SetDegPerPx(cal.Profile().YawDegPerPx)
		return nil
	})
	return err == nil, err
}
