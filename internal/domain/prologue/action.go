package prologue

import (
	"path/filepath"
	"strings"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// Options 定义序章辅助动作的运行时开关与战斗模式参数。
type Options struct {
	Story            bool   `json:"story"`
	Tutorial         bool   `json:"tutorial"`
	Grapple          bool   `json:"grapple"`
	Interact         bool   `json:"interact"`
	Combat           bool   `json:"combat"`
	CombatMode       string `json:"combat_mode"`
	SimplifiedCombat *bool  `json:"simplified_combat"`
	CombatSchemeMode string `json:"combat_scheme_mode"`
	CombatSchemeFile string `json:"combat_scheme_file"`
	MainDPSSlot      int    `json:"main_dps_slot"`
}

// ResolvedCombatMode 解析序章辅助最终生效的战斗模式（显式模式优先，其次遵循 SimplifiedCombat）。
func (o Options) ResolvedCombatMode() c3.CombatMode {
	if o.CombatMode != "" {
		return c3.CombatMode(o.CombatMode)
	}
	if o.SimplifiedCombat != nil && !*o.SimplifiedCombat {
		return c3.CombatModeClassicRotation
	}
	return c3.CombatModeSimplifiedAssist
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
	var opts Options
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
	if !opts.Story && !opts.Tutorial && !opts.Grapple && !opts.Interact && !opts.Combat {
		return true
	}

	tuning, err := loadLayout(a.paths.DataPath("prologue", "layout.json"))
	if err != nil {
		a.diag.Emit("prologue", "layout_unavailable", map[string]any{"error": err.Error()})
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	lay := c3.ResolveLayout(sess)
	lay.QTEIcons.ExecuteTemplate = "prologue/qte_f.png"
	lay.QTEIcons.ExecuteThreshold = tuning.ExecuteThreshold
	act := c3.NewActuators(a.bus, a.cfg.C3, lay)
	templates := LoadTemplateBank(a.paths.ResourceRoot(), string(a.paths.ActiveLocale()))

	run := assist{
		sess:      sess,
		eng:       eng,
		opts:      opts,
		layout:    lay,
		tuning:    tuning,
		act:       act,
		hud:       c3.NewCombatHUDSensor(lay),
		templates: templates,
		liveWin32: kind == contract.ControllerWin32,
	}
	if opts.Combat {
		run.qte = c3.NewQTESensor(eng, lay)
		run.radar = c3.NewRadarSensor(lay)
		compass := c3.NewCompassSensor(lay)
		servo := c3.NewCameraServo(act, compass, a.cfg.C3.Camera, a.paths.UserDataDir)
		run.combatKernel = c3.NewCombatKernel(act, run.qte, run.radar, servo, a.cfg.C3.Combat)
		run.avatarMatcher, _ = vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
		run.combatScheme = loadPrologueCombatScheme(a.paths.DataPath(), opts)
	}
	a.diag.Emit("prologue", "start", map[string]any{
		"options":         opts,
		"combat_mode":     opts.ResolvedCombatMode(),
		"locale":          a.paths.ActiveLocale(),
		"local_templates": templates.Count(),
		"unified_combat":  run.combatKernel != nil,
		"idle_poll_ms":    tuning.IdlePollMS,
	})
	err = run.loop()
	if err != nil && !sess.Stopping() {
		a.diag.Emit("prologue", "run_failed", map[string]any{"error": err.Error()})
		return false
	}
	a.diag.Emit("prologue", "stopped", nil)
	return true
}

func loadPrologueCombatScheme(dataRoot string, opts Options) *c3.ComboScheme {
	if opts.CombatSchemeMode == "custom_file" && strings.TrimSpace(opts.CombatSchemeFile) != "" {
		if loaded, err := c3.LoadComboScheme(strings.TrimSpace(opts.CombatSchemeFile)); err == nil {
			return loaded
		}
	}
	loaded, err := c3.LoadComboScheme(filepath.Join(dataRoot, "combat", "schemes", "ashley_cordelia_cynthia_tinsley.json"))
	if err != nil {
		return nil
	}
	return loaded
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
			return contract.NewFault(contract.ErrConfigInvalid, platform.LocaleMessage(r.sess.Paths().ClientLocale(), "prologue.aspect_ratio_invalid"))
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
