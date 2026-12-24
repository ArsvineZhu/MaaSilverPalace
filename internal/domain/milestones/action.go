package milestones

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

func (d *sessionDriver) ClickActual(x, y int, allowRedline bool) error {
	return d.sess.ClickActual(x, y, allowRedline)
}

func (d *sessionDriver) TapKey(vk int) error {
	return d.bus.TapKey(d.sess, vk, 0)
}

func (d *sessionDriver) OCR(img *image.RGBA, roi contract.Rect, anchor contract.AnchorMode) ([]vision.OCRLine, error) {
	return d.eng.OCR(img, roi, anchor, false)
}

// SweepAction implements SP_MilestonesSweep CustomAction.
type SweepAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewSweepAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *SweepAction {
	return &SweepAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*SweepAction)(nil)

func (a *SweepAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := DefaultParams()
	_ = sess.DecodeActionParams(arg, &p)
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		a.diag.Emit("milestones", "layout_error", map[string]any{"err": err.Error()})
		return false
	}
	drv := &sessionDriver{
		sess: sess,
		bus:  a.bus,
		eng:  vision.NewEngine(sess, sess.Paths().ActiveLocale()),
	}
	res, runErr := Execute(drv, lay, p)
	if runErr != nil {
		a.diag.Emit("milestones", "run_error", map[string]any{"err": runErr.Error()})
		return false
	}
	a.diag.Emit("milestones", "run_finished", map[string]any{
		"exploration":  res.ExplorationClaimed,
		"stage_plan":   res.StagePlanClaimed,
		"achievements": res.AchievementsClaimed,
		"reason":       res.StopReason,
	})
	return res.Succeeded
}
