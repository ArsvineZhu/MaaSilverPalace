package newspaper

import (
	"image"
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

func (d *sessionDriver) OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error) {
	return d.eng.OCR(img, roi, anchor, false)
}

// PublishAction implements SP_NewspaperPublish CustomAction.
type PublishAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewPublishAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *PublishAction {
	return &PublishAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*PublishAction)(nil)

func (a *PublishAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := DefaultParams()
	_ = sess.DecodeActionParams(arg, &p)
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("newspaper", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	drv := &sessionDriver{
		sess: sess,
		bus:  a.bus,
		eng:  vision.NewEngine(sess, sess.Paths().ActiveLocale()),
	}
	res, runErr := Execute(drv, lay, p)
	if runErr != nil {
		a.diag.Emit("newspaper", "run_error", map[string]any{"err": runErr.Error()})
		return false
	}
	a.diag.Emit("newspaper", "run_finished", map[string]any{
		"published": res.Published,
		"slots":     res.SlotsFilled,
		"reason":    res.StopReason,
	})
	return res.Succeeded
}
