package prologue

import (
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type options struct {
	Story    bool `json:"story"`
	Tutorial bool `json:"tutorial"`
	Grapple  bool `json:"grapple"`
	Interact bool `json:"interact"`
	Combat   bool `json:"combat"`
}

var _ maa.CustomActionRunner = (*Action)(nil)

type Action struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *Action {
	return &Action{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

func (a *Action) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	var opts options
	if err = sess.DecodeActionParams(arg, &opts); err != nil {
		return false
	}
	// One task shares each screenshot across all enabled assists. PI hides
	// or disables the gameplay options on other controllers; enforce this
	// again at runtime for stale saved values or direct pipeline overrides.
	kind := a.paths.ControllerKind()
	if kind != contract.ControllerWin32 && kind != contract.ControllerCustom {
		opts.Grapple, opts.Interact, opts.Combat = false, false, false
	}
	if opts == (options{}) {
		return true
	}

	tuning, err := loadLayout(a.paths.DataPath("prologue", "layout.json"))
	if err != nil {
		a.diag.Emit("prologue", "layout_unavailable", map[string]any{"error": err.Error()})
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	lay := c3.DefaultLayout()
	lay.QTEIcons.ExecuteTemplate = "prologue/qte_f.png"
	lay.QTEIcons.ExecuteThreshold = tuning.ExecuteThreshold
	act := c3.NewActuators(a.bus, a.cfg.C3, lay)
	act.SetForceKBM(true)
	run := assist{
		sess: sess, eng: eng, opts: opts, layout: lay, tuning: tuning, act: act,
		hud: c3.NewCombatHUDSensor(lay),
	}
	if opts.Combat {
		run.qte = c3.NewQTESensor(eng, lay)
		run.radar = c3.NewRadarSensor(lay)
		run.alerts = c3.NewBattleAlertSensor(nil)
	}
	a.diag.Emit("prologue", "start", map[string]any{"options": opts, "locale": a.paths.ActiveLocale()})
	err = run.loop()
	if err != nil && !sess.Stopping() {
		a.diag.Emit("prologue", "run_failed", map[string]any{"error": err.Error()})
		return false
	}
	a.diag.Emit("prologue", "stopped", nil)
	return true
}

func (r *assist) loop() error {
	for !r.sess.Stopping() {
		img, err := r.sess.Capture()
		if err != nil {
			return err
		}
		if b := img.Bounds(); b.Dy() != r.layout.ReferenceResolution[1] ||
			b.Dx() < r.layout.ReferenceResolution[0] ||
			((r.opts.Grapple || r.opts.Interact || r.opts.Combat) && b.Dx() != r.layout.ReferenceResolution[0]) {
			return contract.NewFault(contract.ErrConfigInvalid, "剧情/教程辅助需要横屏 16:9 或更宽、短边 720；键盘及战斗辅助需要 16:9")
		}
		delay, err := r.step(img, time.Now())
		if err != nil {
			return err
		}
		if err := r.sess.SleepInterruptible(delay); err != nil {
			return err
		}
	}
	return nil
}
