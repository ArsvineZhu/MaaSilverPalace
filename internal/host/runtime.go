package host

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/bounties"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/coffeehouse"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/combat"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/gifting"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/hilbert"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/prologue"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/scarletgambit"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/tradeport"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

var initMu sync.Mutex

// Runtime is the sole owner of MaaFramework library initialization, custom component wiring,
// AgentServer lifecycle, and PI v2.7+ pretask execution.
type Runtime struct {
	Cfg            config.Snapshot
	Paths          platform.Paths
	Diag           *platform.DiagStream
	Bus            *platform.InputBus
	sgTracker      *scarletgambit.RuntimeTracker
	bountyTracker  *bounties.RuntimeTracker
	staminaTracker *combat.StaminaTracker
	hilbertTracker *hilbert.RuntimeTracker

	recognitions map[string]maa.CustomRecognitionRunner
	actions      map[string]maa.CustomActionRunner
}

func NewRuntime(explicitInstallDir, explicitUserDir string) (*Runtime, error) {
	paths := platform.DiscoverPaths(explicitInstallDir, explicitUserDir)
	_ = platform.LoadLocaleTerms(paths.DataPath("locales", "terms.json"))
	cfg, err := config.Load(paths.InstallDir, paths.UserDataDir)
	if err != nil {
		return nil, contract.WrapFault(contract.ErrConfigInvalid, "load config", err)
	}
	diag, err := platform.NewDiagStream(paths.UserDataDir, cfg.Diag)
	if err != nil {
		diag = platform.NewNopDiagStream()
	}
	ch, _ := cfg.ChannelByID("")
	bus := platform.NewInputBus(cfg.Input, ch.WindowClassRegex, ch.WindowTitleRegex)
	tracker := scarletgambit.NewRuntimeTracker()
	bountyTracker := bounties.NewRuntimeTracker()
	staminaTracker := combat.NewStaminaTracker()
	hilbertTracker := hilbert.NewRuntimeTracker()

	rt := &Runtime{
		Cfg:            cfg,
		Paths:          paths,
		Diag:           diag,
		Bus:            bus,
		sgTracker:      tracker,
		bountyTracker:  bountyTracker,
		staminaTracker: staminaTracker,
		hilbertTracker: hilbertTracker,
	}
	rt.buildComponentRegistry()
	return rt, nil
}

func (rt *Runtime) buildComponentRegistry() {
	arenaSettings := combat.NewArenaSettings(rt.Cfg, rt.Paths, rt.Diag, rt.Bus)
	rt.recognitions = map[string]maa.CustomRecognitionRunner{
		"InSceneInterruptGate":             ariadne.NewInterruptGateRecognition(rt.Cfg, rt.Paths, rt.Diag),
		"GiftAccomplices_InspectSlot":      gifting.NewInspectSlotRecognition(rt.Cfg, rt.Paths, rt.Diag),
		"GiftAccomplices_MatchCharacter":   gifting.NewMatchCharRecognition(rt.Cfg, rt.Paths, rt.Diag),
		"GiftAccomplices_OfficeTarget":     gifting.NewOfficeRecognition(rt.Cfg, rt.Paths, rt.Diag),
		"CombatStamina_CheckBudget":        combat.NewCheckBudgetRecognition(rt.Cfg, rt.Paths, rt.Diag, rt.staminaTracker),
		"CombatStamina_CanRestoreSettings": combat.NewCanRestoreSettingsRecognition(rt.Cfg, rt.Paths, rt.Diag),
		"RunBounties_SelectNode":           bounties.NewSelectNodeRecognition(rt.Cfg, rt.Paths, rt.Diag, rt.bountyTracker),
		"RunHilbert_CheckQuota":            hilbert.NewCheckQuotaRecognition(rt.Cfg, rt.Paths, rt.Diag, rt.hilbertTracker),
	}
	prepareArenaSettings, restoreArenaSettings := arenaSettings.Actions()
	arenaKernel := combat.NewArenaCombatKernelAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus)
	arenaKernel.BindSettings(arenaSettings)
	rt.actions = map[string]maa.CustomActionRunner{
		// StopTask terminates successfully in MaaFramework 6.0; fatal nodes need a false action result.
		"Action_ReturnFalse":           maa.CustomActionFunc(func(*maa.Context, *maa.CustomActionArg) bool { return false }),
		"Camera_Calibrate":             &cameraCalibrationAction{rt: rt},
		"CloseGame_CloseDesktop":       &CloseGameAction{cfg: rt.Cfg, paths: rt.Paths, diag: rt.Diag},
		"Arena_PrepareSettings":        prepareArenaSettings,
		"Arena_RestoreSettings":        restoreArenaSettings,
		"Arena_Interact":               combat.NewArenaInteractAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"Arena_CombatKernel":           arenaKernel,
		"Arena_ClaimSettled":           &combat.ClaimSettledAction{Tracker: rt.staminaTracker},
		"Arena_RewardHoming":           combat.NewArenaRewardHomingAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"RunBounties_ExecuteNode":      bounties.NewBountyNodeAction(rt.Cfg, rt.Paths, rt.Diag, rt.bountyTracker),
		"RunBounties_Init":             bounties.NewInitAction(rt.Cfg, rt.Paths, rt.Diag, rt.bountyTracker),
		"RunBounties_WalkToBoard":      bounties.NewWalkToBoardAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"RunBounties_NavigateAndFight": bounties.NewWorldHomingAndEngageAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"RunBounties_ObserveClues":     bounties.NewClueObserveAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"RunHilbert_Init":              hilbert.NewInitAction(rt.Cfg, rt.Paths, rt.Diag, rt.hilbertTracker),
		"RunHilbert_NavigateRoom":      hilbert.NewRoomNavAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.hilbertTracker),
		"RunHilbert_SelectCard":        hilbert.NewSelectCardAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.hilbertTracker),
		"RunHilbert_CombatKernel":      hilbert.NewCombatKernelAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.hilbertTracker),
		"Coffeehouse_MatchLoop":        coffeehouse.NewMatchAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"SGCardAction":                 scarletgambit.NewCardAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.sgTracker),
		"SGShopAction":                 scarletgambit.NewShopAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.sgTracker),
		"SGNavigationAction":           scarletgambit.NewNavigationAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus, rt.sgTracker),
		"PrologueAssist_Run":           prologue.NewAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
		"TradePortBuy_Exchange":        tradeport.NewExchangeAction(rt.Cfg, rt.Paths, rt.Diag, rt.Bus),
	}
}

func (rt *Runtime) RegisteredComponentNames() ([]string, []string) {
	recNames := make([]string, 0, len(rt.recognitions))
	for k := range rt.recognitions {
		recNames = append(recNames, k)
	}
	actNames := make([]string, 0, len(rt.actions))
	for k := range rt.actions {
		actNames = append(actNames, k)
	}
	return recNames, actNames
}

// InitMaa initializes the MaaFramework native shared libraries once per process.
func (rt *Runtime) InitMaa() error {
	initMu.Lock()
	defer initMu.Unlock()
	if maa.IsInited() {
		return nil
	}
	logDir := rt.Paths.UserDataPath("debug")
	if err := maa.Init(maa.WithLibDir(rt.Paths.MaaFWLibDir), maa.WithLogDir(logDir)); err != nil {
		return contract.WrapFault(contract.ErrInternal, fmt.Sprintf("init MaaFramework from %s", rt.Paths.MaaFWLibDir), err)
	}
	_ = maa.ConfigInitOption(rt.Paths.UserDataDir, "{}")
	return nil
}

func ReleaseMaa() {
	initMu.Lock()
	defer initMu.Unlock()
	if maa.IsInited() {
		_ = maa.Release()
	}
}

// BindResource registers all registered CustomRecognitions and CustomActions directly onto an in-process
// *maa.Resource (used for CLI task execution and live MaaFramework C++ headless pipeline tests).
func (rt *Runtime) BindResource(res *maa.Resource) error {
	for name, runner := range rt.recognitions {
		if err := res.RegisterCustomRecognition(name, runner); err != nil {
			return contract.WrapFault(contract.ErrResourceInvalid, fmt.Sprintf("register recognition %s", name), err)
		}
	}
	for name, runner := range rt.actions {
		if err := res.RegisterCustomAction(name, runner); err != nil {
			return contract.WrapFault(contract.ErrResourceInvalid, fmt.Sprintf("register action %s", name), err)
		}
	}
	return nil
}

// RunAgentServer connects to MXU / MFAAvalonia / MaaPiCli over identifier, attaches parentwatch
// and crash stderr redirection, and blocks until the host disconnects.
func (rt *Runtime) RunAgentServer(identifier string) error {
	if identifier == "" {
		return contract.NewFault(contract.ErrConfigInvalid, "missing AgentServer socket/pipe identifier")
	}
	stderrFile, _ := platform.RedirectCrashStderr(rt.Paths.UserDataDir)
	if stderrFile != nil {
		defer func() { _ = stderrFile.Close() }()
	}
	defer func() {
		if rec := recover(); rec != nil {
			rt.Diag.RecordPanic("host", rec)
			panic(rec)
		}
	}()

	if err := rt.InitMaa(); err != nil {
		return err
	}
	defer ReleaseMaa()

	stopWatch := platform.StartParentWatch(time.Duration(rt.Cfg.Diag.ParentPollMs)*time.Millisecond, func() {
		rt.Diag.Emit("host", "parent_process_exited", nil)
		rt.Diag.Sync()
	})
	defer stopWatch()

	for name, runner := range rt.recognitions {
		if err := maa.AgentServerRegisterCustomRecognition(name, runner); err != nil {
			return contract.WrapFault(contract.ErrInternal, fmt.Sprintf("agent register recognition %s", name), err)
		}
	}
	for name, runner := range rt.actions {
		if err := maa.AgentServerRegisterCustomAction(name, runner); err != nil {
			return contract.WrapFault(contract.ErrInternal, fmt.Sprintf("agent register action %s", name), err)
		}
	}
	sink := NewPreflightTaskerSink(rt.Cfg, rt.Paths, rt.Diag)
	maa.AgentServerAddTaskerSink(sink)

	rt.Diag.Emit("host", "agent_server_starting", map[string]any{
		"identifier": identifier,
		"maafw_ver":  maa.Version(),
		"locale":     rt.Paths.ActiveLocale(),
		"controller": rt.Paths.ControllerKind(),
	})
	if err := maa.AgentServerStartUp(identifier); err != nil {
		return contract.WrapFault(contract.ErrInternal, "AgentServerStartUp failed", err)
	}
	maa.AgentServerJoin()
	maa.AgentServerShutDown()
	rt.Diag.Emit("host", "agent_server_stopped", nil)
	return nil
}

// RunPretask executes PI v2.7+ pretasks (such as LaunchGamePC across Official/Bilibili/Global channels).
func (rt *Runtime) RunPretask(name, optionJSON string) (platform.ClientInspection, error) {
	switch name {
	case "LaunchGamePC", "launch":
		ch := contract.ChannelOfficialCN
		mode := platform.LaunchViaLauncher
		explicitPath := ""
		dryRun := false

		if optionJSON != "" {
			var opts map[string]any
			if json.Unmarshal([]byte(optionJSON), &opts) == nil {
				if rawCh, ok := opts["StartGame_Channel"].(string); ok {
					ch = contract.ParseChannelID(rawCh)
				} else if rawCh, ok := opts["channel"].(string); ok {
					ch = contract.ParseChannelID(rawCh)
				}
				rawMode := ""
				for _, key := range []string{"Pretask_Mode", "mode"} {
					if v, ok := opts[key].(string); ok && v != "" {
						rawMode = v
						break
					}
				}
				if rawMode != "" {
					switch rawMode {
					case "launch_launcher", "via_launcher":
						mode = platform.LaunchViaLauncher
					case "launch_client", "launch_if_needed":
						mode = platform.LaunchClientOrLaunch
					case "check_only":
						mode = platform.LaunchCheckOnly
					case "attach_existing":
						mode = platform.LaunchAttachExisting
					default:
						mode = platform.LaunchMode(rawMode)
					}
				}
				if rawPath, ok := opts["path"].(string); ok && strings.TrimSpace(rawPath) != "" {
					explicitPath = strings.TrimSpace(rawPath)
				} else if pathOpt, ok := opts["Game_ExecutablePath"].(map[string]any); ok {
					if nested, ok := pathOpt["path"].(string); ok && strings.TrimSpace(nested) != "" {
						explicitPath = strings.TrimSpace(nested)
					}
				}
				if dr, ok := opts["dry_run"].(bool); ok {
					dryRun = dr
				}
			}
		}
		info, err := platform.LaunchOrAttach(rt.Cfg, ch, mode, explicitPath, dryRun)
		rt.Diag.Emit("host", "pretask_launch", map[string]any{
			"channel":  info.Channel,
			"mode":     string(mode),
			"running":  info.Running,
			"launcher": info.LauncherPath,
			"client":   info.ClientPath,
			"err":      errString(err),
		})
		return info, err

	default:
		return platform.ClientInspection{}, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown pretask %q", name))
	}
}

func (rt *Runtime) Close() {
	if rt.Bus != nil {
		rt.Bus.Close()
	}
	if rt.Diag != nil {
		_ = rt.Diag.Close()
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
