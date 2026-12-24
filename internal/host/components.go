package host

import (
	"encoding/json"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// CloseGameAction implements SP_CloseGamePC CustomAction.
type CloseGameAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

var _ maa.CustomActionRunner = (*CloseGameAction)(nil)

func (a *CloseGameAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	var param struct {
		DryRun        bool               `json:"dry_run"`
		CloseLauncher bool               `json:"close_launcher"`
		ExitTimeoutS  float64            `json:"exit_timeout_s"`
		Channel       contract.ChannelID `json:"channel"`
	}
	param.ExitTimeoutS = 10.0
	if rawCfg, nErr := sess.GetNodeJSON("SP_CloseGame_Cfg"); nErr == nil && rawCfg != "" {
		var wrapper struct {
			Attach struct {
				CloseLauncher bool `json:"close_launcher"`
			} `json:"attach"`
		}
		if json.Unmarshal([]byte(rawCfg), &wrapper) == nil {
			param.CloseLauncher = wrapper.Attach.CloseLauncher
		}
	}
	if arg != nil && arg.CustomActionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomActionParam), &param)
	}
	timeout := time.Duration(max(param.ExitTimeoutS, 1.0) * float64(time.Second))
	closed, closeErr := platform.CloseClient(a.cfg, param.Channel, param.CloseLauncher, timeout, param.DryRun)
	if closeErr != nil {
		a.diag.Emit("host", "close_game_error", map[string]any{"err": closeErr.Error()})
		return false
	}
	return closed
}

// WindowVisibleRecognition implements MaaEnd-inspired SP_WindowVisible CustomRecognition,
// preventing PrintWindow frozen-frame hangs when launchers minimize to tray after clicking Start.
type WindowVisibleRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

var _ maa.CustomRecognitionRunner = (*WindowVisibleRecognition)(nil)

func (r *WindowVisibleRecognition) Run(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	var param struct {
		ClassRegex string `json:"class_regex"`
		TitleRegex string `json:"title_regex"`
	}
	param.ClassRegex = "^UnrealWindow$"
	param.TitleRegex = "^SilverPalace\\s*$"
	if arg != nil && arg.CustomRecognitionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomRecognitionParam), &param)
	}
	if !platform.IsWindowVisibleByRegex(param.ClassRegex, param.TitleRegex) {
		return nil, false
	}
	type winDetail struct {
		Visible    bool   `json:"visible"`
		ClassRegex string `json:"class_regex"`
	}
	detail, err := json.Marshal(winDetail{Visible: true, ClassRegex: param.ClassRegex})
	if err != nil {
		return nil, false
	}
	return &maa.CustomRecognitionResult{Detail: string(detail)}, true
}

// SubTaskAction implements MaaEnd-inspired SP_SubTask dynamic subtask orchestration with Stopping() short-circuit.
type SubTaskAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

var _ maa.CustomActionRunner = (*SubTaskAction)(nil)

func (a *SubTaskAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	var param struct {
		Sub      []string `json:"sub"`
		Continue bool     `json:"continue"`
	}
	if arg != nil && arg.CustomActionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomActionParam), &param)
	}
	allOK := true
	for _, entry := range param.Sub {
		if sess.Stopping() {
			return true
		}
		if _, tErr := sess.RunTask(entry); tErr != nil {
			if sess.Stopping() {
				return true
			}
			allOK = false
			if !param.Continue {
				return false
			}
		}
	}
	return allOK
}

// FailureCollectorAction implements MaaEnd-inspired SP_FailureCollector (reset / run_task / finish).
type FailureCollectorAction struct {
	cfg      config.Snapshot
	paths    platform.Paths
	diag     *platform.DiagStream
	mu       sync.Mutex
	failures []string
}

var _ maa.CustomActionRunner = (*FailureCollectorAction)(nil)

func (a *FailureCollectorAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	var param struct {
		Mode         string `json:"mode"` // "reset" | "run_task" | "finish"
		Entry        string `json:"entry"`
		RecoveryTask string `json:"recovery_task"`
	}
	if arg != nil && arg.CustomActionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomActionParam), &param)
	}

	switch param.Mode {
	case "reset":
		a.mu.Lock()
		a.failures = nil
		a.mu.Unlock()
		return true
	case "finish":
		a.mu.Lock()
		n := len(a.failures)
		a.failures = nil
		a.mu.Unlock()
		return n == 0
	default:
		if param.Entry == "" || sess.Stopping() {
			return true
		}
		_, runErr := sess.RunTask(param.Entry)
		if sess.Stopping() {
			return true
		}
		if runErr != nil {
			a.mu.Lock()
			a.failures = append(a.failures, param.Entry)
			a.mu.Unlock()
			a.diag.Emit("host", "subtask_failed", map[string]any{"entry": param.Entry, "err": runErr.Error()})
			if param.RecoveryTask != "" && !sess.Stopping() {
				_, _ = sess.RunTask(param.RecoveryTask)
			}
		}
		return true
	}
}

// PipelineOverrideAction implements MaaEnd-inspired SP_PipelineOverride, rejecting topology next-list tampering by default.
type PipelineOverrideAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

var _ maa.CustomActionRunner = (*PipelineOverrideAction)(nil)

func (a *PipelineOverrideAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil || arg == nil || arg.CustomActionParam == "" {
		return false
	}
	var param struct {
		AllowNext bool                      `json:"allow_next"`
		Override  map[string]map[string]any `json:"override"`
	}
	if json.Unmarshal([]byte(arg.CustomActionParam), &param) != nil {
		return false
	}
	if !param.AllowNext {
		for _, nodePatch := range param.Override {
			delete(nodePatch, "next")
			delete(nodePatch, "on_error")
		}
	}
	return sess.OverridePipeline(param.Override) == nil
}
