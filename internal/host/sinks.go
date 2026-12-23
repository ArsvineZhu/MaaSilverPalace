package host

import (
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

// PreflightTaskerSink runs non-intrusive pre-flight diagnostics (Auto-HDR bitflag warning,
// 64x36 WindowFromPoint occlusion check, aspect ratio & sleep inhibition) on task start,
// and filters manual Stopping() notifications on task end.
type PreflightTaskerSink struct {
	cfg          config.Snapshot
	paths        platform.Paths
	diag         *platform.DiagStream
	mu           sync.Mutex
	hdrWarned    bool
	releaseSleep func()
}

func NewPreflightTaskerSink(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *PreflightTaskerSink {
	return &PreflightTaskerSink{cfg: cfg, paths: paths, diag: diag}
}

func (s *PreflightTaskerSink) OnTaskerTask(_ *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	if detail.Entry == "MaaTaskerPostStop" {
		s.clearSleepGuard()
		return
	}

	switch event {
	case maa.EventStatusStarting:
		s.mu.Lock()
		if s.releaseSleep == nil {
			s.releaseSleep = platform.PreventSystemSleep()
		}
		needHDRCheck := s.cfg.Preflight.WarnAutoHDR && !s.hdrWarned
		s.mu.Unlock()

		if s.paths.ControllerKind() != contract.ControllerWin32 {
			return
		}
		ch, _ := s.cfg.ChannelByID("")
		if needHDRCheck && platform.CheckAutoHDR(ch.ClientExe) {
			s.mu.Lock()
			s.hdrWarned = true
			s.mu.Unlock()
			s.diag.Emit("preflight", "auto_hdr_enabled_warning", map[string]any{
				"client_exe": ch.ClientExe,
				"hint":       "Windows Auto-HDR washes out HSV/color matching; disable Auto-HDR for SilverPalace if recognition drifts.",
			})
		}
		if s.cfg.Preflight.WarnOcclusion {
			if win, ok := platform.FindMatchingWindow(ch.WindowClassRegex, ch.WindowTitleRegex); ok {
				if win.Hung {
					s.diag.Emit("preflight", "window_hung_warning", map[string]any{"title": win.Title})
				}
				ratio := platform.MeasureWindowOcclusion(win.HWND, s.cfg.Preflight.OcclusionGridCols, s.cfg.Preflight.OcclusionGridRows)
				if ratio >= s.cfg.Preflight.OcclusionRatioWarn {
					s.diag.Emit("preflight", "window_occluded_warning", map[string]any{"occluded_ratio": ratio})
				}
			}
		}

	case maa.EventStatusSucceeded, maa.EventStatusFailed:
		s.clearSleepGuard()
		if event == maa.EventStatusFailed {
			s.diag.Emit("host", "task_failed", map[string]any{"entry": detail.Entry, "task_id": detail.TaskID})
		}

	case maa.EventStatusUnknown:
	}
}

func (s *PreflightTaskerSink) clearSleepGuard() {
	s.mu.Lock()
	rel := s.releaseSleep
	s.releaseSleep = nil
	s.mu.Unlock()
	if rel != nil {
		rel()
	}
}
