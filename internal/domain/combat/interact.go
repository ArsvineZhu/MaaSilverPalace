package combat

import (
	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// ArenaInteractAction 使用玩家当前的交互键操作历练信标。
type ArenaInteractAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

var _ maa.CustomActionRunner = (*ArenaInteractAction)(nil)

func NewArenaInteractAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ArenaInteractAction {
	return &ArenaInteractAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

func (a *ArenaInteractAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	lay := c3.ResolveLayout(sess)
	act := c3.NewActuators(a.bus, sess.Config().C3, lay)
	err = act.TapInteract(sess)
	if err != nil {
		a.diag.Emit("combat", "arena_interact_failed", map[string]any{"err": err.Error(), "key": lay.Keymap.Interact})
		return false
	}
	a.diag.Emit("combat", "arena_interact", map[string]any{"key": lay.Keymap.Interact})
	return true
}
