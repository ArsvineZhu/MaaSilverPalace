package gifting

import (
	"image"
	"path/filepath"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type sessionDriver struct {
	sess *platform.Session
	bus  *platform.InputBus
	eng  *vision.Engine
}

func (d *sessionDriver) Capture() (*image.RGBA, error) { return d.sess.Capture() }
func (d *sessionDriver) Stopping() bool                { return d.sess.Stopping() }
func (d *sessionDriver) Sleep(dur time.Duration) error { return d.sess.SleepInterruptible(dur) }

func (d *sessionDriver) Goto(target ariadne.StateURI) error {
	router, err := ariadne.NewRouter(d.sess.Config().Navigation)
	if err != nil {
		return err
	}
	return router.Goto(d.eng, d.bus, target)
}

func (d *sessionDriver) ClickRef(x, y int, anchor contract.AnchorMode, allowRedline bool) error {
	return d.bus.ClickRef(d.sess, x, y, anchor, allowRedline)
}

func (d *sessionDriver) DragRef(x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error {
	return d.bus.DragRef(d.sess, x1, y1, x2, y2, anchor, dur, settleMs, allowRedline)
}

func (d *sessionDriver) MouseWheel(delta int) error {
	return d.bus.MouseWheel(d.sess, delta)
}

func (d *sessionDriver) TapKey(vk int) error {
	return d.bus.TapKey(d.sess, vk, 0)
}

func (d *sessionDriver) OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error) {
	return d.eng.OCR(img, roi, anchor, false)
}

// GiftingAction implements SP_GiftingRun CustomAction.
type GiftingAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewGiftingAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *GiftingAction {
	return &GiftingAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*GiftingAction)(nil)

func (a *GiftingAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := DefaultParams()
	_ = sess.DecodeActionParams(arg, &p)
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("gifting", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	roster, _ := LoadCharacterRoster(a.paths.DataPath())
	avatarsDir := filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars")
	matcher, _ := vision.LoadAvatarMatcher(avatarsDir)

	drv := &sessionDriver{
		sess: sess,
		bus:  a.bus,
		eng:  vision.NewEngine(sess, sess.Paths().ActiveLocale()),
	}
	res, runErr := Execute(drv, lay, roster, matcher, p)
	if runErr != nil {
		a.diag.Emit("gifting", "run_error", map[string]any{"err": runErr.Error()})
		return false
	}
	a.diag.Emit("gifting", "run_finished", map[string]any{
		"character": res.TargetCharacter,
		"sent":      res.GiftsSent,
		"skipped":   res.SkippedBad,
		"reason":    res.StopReason,
	})
	return res.Succeeded
}
