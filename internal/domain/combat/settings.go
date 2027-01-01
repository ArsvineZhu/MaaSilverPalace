package combat

import (
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// ArenaSettings 保存历练流程进战前的游戏设置，跨多个流水线节点保持到返回大世界。
// 仅保存设置数据，不保存回调中的借用句柄。
type ArenaSettings struct {
	mu             sync.Mutex
	cfg            config.Snapshot
	paths          platform.Paths
	diag           *platform.DiagStream
	bus            *platform.InputBus
	guard          *ariadne.SettingsGuard
	snap           ariadne.SettingsSnapshot
	params         RunParams
	active         bool
	preparedTaskID int64
}

// ArenaSettingsAction 为 Arena_PrepareSettings / Arena_RestoreSettings 提供 CustomAction 入口。
type ArenaSettingsAction struct {
	state   *ArenaSettings
	restore bool
}

var _ maa.CustomActionRunner = (*ArenaSettingsAction)(nil)

func NewArenaSettings(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ArenaSettings {
	return &ArenaSettings{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

func (s *ArenaSettings) Actions() (*ArenaSettingsAction, *ArenaSettingsAction) {
	return &ArenaSettingsAction{state: s}, &ArenaSettingsAction{state: s, restore: true}
}

func (s *ArenaSettings) Prepared(taskID int64) bool {
	if s == nil || taskID == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preparedTaskID == taskID
}

func (a *ArenaSettingsAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.state.cfg, a.state.paths, a.state.diag)
	if err != nil {
		return false
	}
	s := a.state
	s.mu.Lock()
	defer s.mu.Unlock()

	eng := vision.NewEngine(sess, s.paths.ActiveLocale())
	if a.restore {
		if !s.restoreLocked(sess, eng) {
			return false
		}
		s.preparedTaskID = 0
		return true
	}
	if arg == nil || arg.TaskID == 0 {
		return false
	}
	if s.preparedTaskID == arg.TaskID {
		return true
	}

	p := decodeCombatNodeParams(sess, s.cfg)
	// 上一次任务被中止时，先还原仍保留的原始设置。
	if s.active {
		if !s.restoreLocked(sess, eng) {
			return false
		}
	}
	s.preparedTaskID = 0

	if p.DryRun || !p.Enabled || !p.UseSettingsGuard {
		s.preparedTaskID = arg.TaskID
		return true
	}

	guard, err := ariadne.NewSettingsGuard()
	if err != nil {
		s.diag.Emit("combat", "settings_prepare_failed", map[string]any{"err": err.Error()})
		return false
	}

	simplified := p.WantsSimplifiedGameMode()
	var snap ariadne.SettingsSnapshot
	applyErr := s.bus.WithForegroundLease(sess, func() error {
		var err error
		snap, err = guard.Apply(eng, s.bus, p.MinimapLockNorth, simplified, p.CombatMode)
		return err
	})
	if snap.Captured {
		s.guard = guard
		s.snap = snap
		s.params = p
		s.params.SimplifiedCombat = simplified
		s.active = true
	}
	s.diag.Emit("combat", "settings_prepared", map[string]any{
		"captured":              snap.Captured,
		"simplified_requested":  simplified,
		"combat_mode_confirmed": snap.CombatModeConfirmed,
		"was_simplified":        snap.WasSimplified,
		"assists_enabled":       snap.AssistsWereOff,
		"err":                   errMsg(applyErr),
	})
	if sess.Stopping() {
		return false
	}
	if applyErr != nil {
		return false
	}
	s.preparedTaskID = arg.TaskID
	return true
}

func (s *ArenaSettings) restoreLocked(sess *platform.Session, eng *vision.Engine) bool {
	if !s.active {
		return true
	}
	if sess.Stopping() {
		return false
	}
	if s.params.RestoreSettingsOnExit && s.guard != nil {
		err := s.bus.WithForegroundLease(sess, func() error {
			return s.guard.Restore(eng, s.bus, s.snap, s.params.MinimapLockNorth, s.params.WantsSimplifiedGameMode())
		})
		if err != nil {
			s.diag.Emit("combat", "settings_restore_failed", map[string]any{"err": err.Error()})
			return false
		}
		s.diag.Emit("combat", "settings_restored", map[string]any{
			"was_simplified": s.snap.WasSimplified,
			"assists":        s.snap.AssistsWereOff,
		})
	}
	s.active = false
	s.guard = nil
	s.snap = ariadne.SettingsSnapshot{}
	return true
}
