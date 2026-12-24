package ariadne

import (
	"encoding/json"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type GotoParam struct {
	Target            string `json:"target"`
	FallbackOnFailure bool   `json:"fallback_on_failure"`
}

// GotoAction implements SP_AriadneGoto with a persistent Router preserving spatial spots across callbacks.
type GotoAction struct {
	cfg        config.Snapshot
	paths      platform.Paths
	diag       *platform.DiagStream
	bus        *platform.InputBus
	ocrFn      vision.OCRFunc
	approachFn ApproachFunc
	mu         sync.Mutex
	router     *Router
	lastErr    error
}

func NewGotoAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *GotoAction {
	return &GotoAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

func (a *GotoAction) WithOCR(fn vision.OCRFunc) *GotoAction        { a.ocrFn = fn; return a }
func (a *GotoAction) WithApproachFunc(fn ApproachFunc) *GotoAction { a.approachFn = fn; return a }
func (a *GotoAction) LastError() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastErr
}
func (a *GotoAction) setLastError(err error) { a.mu.Lock(); a.lastErr = err; a.mu.Unlock() }

var _ maa.CustomActionRunner = (*GotoAction)(nil)

func (a *GotoAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		a.setLastError(err)
		return false
	}
	var param GotoParam
	if arg != nil && arg.CustomActionParam != "" {
		if jErr := json.Unmarshal([]byte(arg.CustomActionParam), &param); jErr != nil {
			a.setLastError(jErr)
			a.diag.Emit("ariadne", "goto_invalid_param", map[string]any{"err": jErr.Error()})
			return false
		}
	}
	a.mu.Lock()
	if a.router == nil {
		a.router, err = NewRouter(a.cfg.Navigation)
	}
	router := a.router
	a.mu.Unlock()
	if err != nil {
		a.setLastError(err)
		a.diag.Emit("ariadne", "router_init_error", map[string]any{"err": err.Error()})
		return param.FallbackOnFailure
	}
	if a.approachFn != nil {
		router.WithApproachFunc(a.approachFn)
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	if a.ocrFn != nil {
		eng = vision.NewEngineWithOCR(sess, a.paths.ActiveLocale(), a.ocrFn)
	}
	navErr := router.Goto(eng, a.bus, StateURI(param.Target))
	a.setLastError(navErr)
	if navErr == nil {
		a.diag.Emit("ariadne", "goto_arrived", map[string]any{"target": param.Target})
		return true
	}
	if contract.IsRedline(navErr) {
		a.diag.Emit("ariadne", "goto_redline_abort", map[string]any{"target": param.Target, "err": navErr.Error()})
		sess.PostStop()
		return false
	}
	a.diag.Emit("ariadne", "goto_miss", map[string]any{"target": param.Target, "fallback": param.FallbackOnFailure, "err": navErr.Error()})
	return param.FallbackOnFailure
}
