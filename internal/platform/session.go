package platform

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// Session owns the single-shot borrowed Maa handles for exactly ONE callback invocation
// (or one standalone local CLI Tasker run).
type Session struct {
	ipcMu    sync.Mutex
	ctx      *maa.Context
	tasker   *maa.Tasker
	ctrl     *maa.Controller
	frame    *image.RGBA
	frameW   int
	frameH   int
	cfg      config.Snapshot
	viewport Viewport
	diag     *DiagStream
	paths    Paths
}

// NewSession constructs a callback-scoped Session from an AgentServer *maa.Context.
func NewSession(ctx *maa.Context, cfg config.Snapshot, paths Paths, diag *DiagStream) (*Session, error) {
	if ctx == nil {
		return nil, contract.NewFault(contract.ErrControllerFailed, "nil maa.Context in callback")
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		return nil, contract.NewFault(contract.ErrControllerFailed, "nil maa.Tasker in callback")
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		return nil, contract.NewFault(contract.ErrControllerFailed, "nil maa.Controller in callback")
	}
	vp := NewViewport(cfg.Viewport)
	return &Session{
		ctx:      ctx,
		tasker:   tasker,
		ctrl:     ctrl,
		frameW:   vp.RefW,
		frameH:   vp.RefH,
		cfg:      cfg,
		viewport: vp,
		diag:     diag,
		paths:    paths,
	}, nil
}

// NewDirectSession constructs a Session around an explicitly owned *maa.Tasker and *maa.Controller.
func NewDirectSession(tasker *maa.Tasker, ctrl *maa.Controller, cfg config.Snapshot, paths Paths, diag *DiagStream) (*Session, error) {
	if ctrl == nil {
		return nil, contract.NewFault(contract.ErrControllerFailed, "nil maa.Controller in direct session")
	}
	vp := NewViewport(cfg.Viewport)
	return &Session{
		tasker:   tasker,
		ctrl:     ctrl,
		frameW:   vp.RefW,
		frameH:   vp.RefH,
		cfg:      cfg,
		viewport: vp,
		diag:     diag,
		paths:    paths,
	}, nil
}

func (s *Session) Config() config.Snapshot { return s.cfg }
func (s *Session) Viewport() Viewport      { return s.viewport }
func (s *Session) Paths() Paths            { return s.paths }
func (s *Session) Diag() *DiagStream       { return s.diag }
func (s *Session) HasContext() bool        { return s.ctx != nil }

func (s *Session) FrameSize() (int, int) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	return s.frameW, s.frameH
}

func (s *Session) Stopping() bool {
	if s == nil || s.tasker == nil {
		return false
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker == nil {
		return false
	}
	return s.tasker.Stopping()
}

func (s *Session) PostStop() {
	if s == nil || s.tasker == nil {
		return
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker != nil {
		// Never call job.Wait() inside a CustomAction/CustomRecognition callback (s.ctx != nil):
		// MaaTaskerPostStop queues onto the same C++ Tasker worker thread and self-deadlocks if awaited synchronously.
		if job, err := s.tasker.PostStop(); err == nil && job != nil && s.ctx == nil {
			job.Wait()
		}
	}
}

func (s *Session) Capture() (*image.RGBA, error) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker != nil && s.tasker.Stopping() {
		return nil, contract.NewFault(contract.ErrCancelled, "tasker stopping before screencap")
	}
	job, err := s.ctrl.PostScreencap()
	if err != nil {
		return nil, contract.WrapFault(contract.ErrControllerFailed, "post screencap", err)
	}
	if !job.Wait().Success() {
		return nil, contract.NewFault(contract.ErrControllerFailed, "screencap job failed")
	}
	img, err := s.ctrl.CacheImageInto(s.frame)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrControllerFailed, "cache image", err)
	}
	s.frame = img
	b := img.Bounds()
	if b.Dx() > 0 && b.Dy() > 0 {
		s.frameW = b.Dx()
		s.frameH = b.Dy()
	}
	return img, nil
}

func (s *Session) ClickActual(x, y int, allowRedline bool) error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker != nil && s.tasker.Stopping() {
		return contract.NewFault(contract.ErrCancelled, "tasker stopping before click")
	}
	if err := s.viewport.AssertClickSafe(x, y, s.frameW, s.frameH, allowRedline); err != nil {
		if s.diag != nil {
			s.diag.Emit("platform", "safety_redline_blocked", map[string]any{"x": x, "y": y, "w": s.frameW, "h": s.frameH})
		}
		if s.tasker != nil {
			if job, stopErr := s.tasker.PostStop(); stopErr == nil && job != nil && s.ctx == nil {
				job.Wait()
			}
		}
		return err
	}
	cx, cy := jitterClickPoint(x, y, s.frameW, s.frameH, s.viewport.RefH, s.cfg.Input.ClickJitterRadiusPx)
	if cx != x || cy != y {
		if jErr := s.viewport.AssertClickSafe(cx, cy, s.frameW, s.frameH, allowRedline); jErr != nil {
			cx, cy = x, y
		}
	}
	job, err := s.ctrl.PostClick(int32(cx), int32(cy))
	if err != nil {
		return contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("post click (%d,%d)", cx, cy), err)
	}
	if !job.Wait().Success() {
		return contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("click (%d,%d) failed", cx, cy))
	}
	return nil
}

func jitterClickPoint(x, y, frameW, frameH, refH, radiusPx int) (int, int) {
	if radiusPx <= 0 || frameW <= 0 || frameH <= 0 {
		return x, y
	}
	scale := float64(frameH) / float64(max(refH, 1))
	rMax := float64(radiusPx) * scale
	r := rMax * math.Sqrt(rand.Float64())
	theta := 2 * math.Pi * rand.Float64()
	dx := int(math.Round(r * math.Cos(theta)))
	dy := int(math.Round(r * math.Sin(theta)))
	if float64(dx*dx+dy*dy) > rMax*rMax {
		dx = int(math.Trunc(r * math.Cos(theta)))
		dy = int(math.Trunc(r * math.Sin(theta)))
	}
	jx := min(max(x+dx, 0), max(frameW-1, 0))
	jy := min(max(y+dy, 0), max(frameH-1, 0))
	return jx, jy
}

func (s *Session) ClickRef(refX, refY int, anchor contract.AnchorMode, allowRedline bool) error {
	w, h := s.FrameSize()
	mapped := s.viewport.MapPoint(contract.Point{X: refX, Y: refY}, w, h, anchor)
	return s.ClickActual(mapped.X, mapped.Y, allowRedline)
}

// AssertTextSafe 对界面文本执行统一付费/抽卡红线校验，命中时记录遥测并中止任务。
func (s *Session) AssertTextSafe(text string, allowMonthlyCardClaim bool) error {
	match, hit := DetectSafetyRedlineText(text, allowMonthlyCardClaim)
	if !hit {
		return nil
	}
	if s != nil {
		if s.diag != nil {
			s.diag.Emit("platform", "safety_redline_blocked", map[string]any{
				"category": string(match.Category),
				"keyword":  match.Keyword,
			})
		}
		if s.tasker != nil {
			if job, stopErr := s.tasker.PostStop(); stopErr == nil && job != nil && s.ctx == nil {
				job.Wait()
			}
		}
	}
	return contract.NewFault(
		contract.ErrSafetyRedlineBlocked,
		fmt.Sprintf("文本命中%s安全红线关键词 %q", match.Category, match.Keyword),
	)
}

func (s *Session) SwipeActual(x1, y1, x2, y2 int, dur time.Duration, allowRedline bool) error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker != nil && s.tasker.Stopping() {
		return contract.NewFault(contract.ErrCancelled, "tasker stopping before swipe")
	}
	if err := s.viewport.AssertClickSafe(x1, y1, s.frameW, s.frameH, allowRedline); err != nil {
		return err
	}
	if err := s.viewport.AssertClickSafe(x2, y2, s.frameW, s.frameH, allowRedline); err != nil {
		return err
	}
	job, err := s.ctrl.PostSwipe(int32(x1), int32(y1), int32(x2), int32(y2), dur)
	if err != nil {
		return contract.WrapFault(contract.ErrControllerFailed, "post swipe", err)
	}
	if !job.Wait().Success() {
		return contract.NewFault(contract.ErrControllerFailed, "swipe job failed")
	}
	return nil
}

func (s *Session) ClickKey(vk int) error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.tasker != nil && s.tasker.Stopping() {
		return contract.NewFault(contract.ErrCancelled, "tasker stopping before key click")
	}
	job, err := s.ctrl.PostClickKey(int32(vk))
	if err != nil {
		return contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("post click key %d", vk), err)
	}
	if !job.Wait().Success() {
		return contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("click key %d failed", vk))
	}
	return nil
}

func (s *Session) KeyDown(vk int) error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	job, err := s.ctrl.PostKeyDown(int32(vk))
	if err != nil {
		return contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("post key down %d", vk), err)
	}
	if !job.Wait().Success() {
		return contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("key down %d failed", vk))
	}
	return nil
}

func (s *Session) KeyUp(vk int) error {
	if s == nil || s.ctrl == nil {
		return nil
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	job, err := s.ctrl.PostKeyUp(int32(vk))
	if err != nil {
		return contract.WrapFault(contract.ErrControllerFailed, fmt.Sprintf("post key up %d", vk), err)
	}
	if !job.Wait().Success() {
		return contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("key up %d failed", vk))
	}
	return nil
}

func (s *Session) Inactive() {
	if s == nil || s.ctrl == nil {
		return
	}
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if job, err := s.ctrl.PostInactive(); err == nil && job != nil {
		job.Wait()
	}
}

func (s *Session) RunRecognitionDirect(recoType maa.RecognitionType, param maa.RecognitionParam, img image.Image) (*maa.RecognitionDetail, error) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.ctx == nil {
		return nil, contract.NewFault(contract.ErrRecognitionFailed, "RunRecognitionDirect requires callback maa.Context")
	}
	if s.tasker != nil && s.tasker.Stopping() {
		return nil, contract.NewFault(contract.ErrCancelled, "tasker stopping before direct recognition")
	}
	detail, err := s.ctx.RunRecognitionDirect(recoType, param, img)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrRecognitionFailed, "direct recognition", err)
	}
	return detail, nil
}

func (s *Session) RunTask(entry string, override ...any) (*maa.TaskDetail, error) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.ctx != nil {
		detail, err := s.ctx.RunTask(entry, override...)
		if err != nil {
			return nil, contract.WrapFault(contract.ErrInternal, fmt.Sprintf("context run task %s", entry), err)
		}
		return detail, nil
	}
	if s.tasker == nil {
		return nil, contract.NewFault(contract.ErrInternal, "no context or tasker available for RunTask")
	}
	job, err := s.tasker.PostTask(entry, override...)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrInternal, fmt.Sprintf("tasker post task %s", entry), err)
	}
	job.Wait()
	detail, err := job.GetDetail()
	if err != nil {
		return nil, contract.WrapFault(contract.ErrInternal, fmt.Sprintf("get task detail %s", entry), err)
	}
	return detail, nil
}

func (s *Session) OverridePipeline(override any) error {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.ctx == nil {
		return contract.NewFault(contract.ErrInternal, "OverridePipeline requires callback maa.Context")
	}
	if err := s.ctx.OverridePipeline(override); err != nil {
		return contract.WrapFault(contract.ErrInternal, "override pipeline", err)
	}
	return nil
}

func (s *Session) GetNodeJSON(name string) (string, error) {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()
	if s.ctx == nil {
		return "", contract.NewFault(contract.ErrInternal, "GetNodeJSON requires callback maa.Context")
	}
	raw, err := s.ctx.GetNodeJSON(name)
	if err != nil {
		return "", contract.WrapFault(contract.ErrInternal, fmt.Sprintf("get node json %s", name), err)
	}
	return raw, nil
}

func (s *Session) SleepInterruptible(d time.Duration) error {
	if d <= 0 {
		return nil
	}
	step := min(d, 50*time.Millisecond)
	deadline := time.Now().Add(d)
	for {
		if s.Stopping() {
			return contract.NewFault(contract.ErrCancelled, "interrupted by tasker stop")
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil
		}
		time.Sleep(min(step, rem))
	}
}

// DecodeActionParams overlays the executing node's merged "attach" object (including MXU PI v2
// pipeline_override values) followed by CustomActionParam onto dst, preserving pre-populated defaults.
func (s *Session) DecodeActionParams(arg *maa.CustomActionArg, dst any) error {
	if arg == nil || dst == nil {
		return nil
	}
	if arg.CurrentTaskName != "" {
		if rawNode, err := s.GetNodeJSON(arg.CurrentTaskName); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 && string(wrapper.Attach) != "null" {
				if err := json.Unmarshal(wrapper.Attach, dst); err != nil {
					return err
				}
			}
		}
	}
	if arg.CustomActionParam != "" {
		return json.Unmarshal([]byte(arg.CustomActionParam), dst)
	}
	return nil
}
