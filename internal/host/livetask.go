package host

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"image/png"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
)

type LiveSnapResult struct {
	HWND   uint64 `json:"hwnd"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Path   string `json:"path"`
}

type LiveAVCaptureResult struct {
	HWND         uint64  `json:"hwnd"`
	PID          uint32  `json:"pid"`
	OutDir       string  `json:"out_dir"`
	AudioWAV     string  `json:"audio_wav"`
	IndexJSONL   string  `json:"index_jsonl"`
	Frames       int     `json:"frames"`
	AudioSamples int     `json:"audio_samples"`
	SampleRate   int     `json:"sample_rate"`
	DurationS    float64 `json:"duration_s"`
}

type LiveTaskRequest struct {
	Entry        string
	Locale       string
	Channel      contract.ChannelID
	OverrideJSON string
	Foreground   bool
	Timeout      time.Duration
	SnapPath     string
}

type LiveTaskResult struct {
	Entry     string   `json:"entry"`
	Status    string   `json:"status"`
	Succeeded bool     `json:"succeeded"`
	DurationS float64  `json:"duration_s"`
	Nodes     []string `json:"nodes"`
	SnapPath  string   `json:"snap_path,omitempty"`
}

func (rt *Runtime) SnapLiveWindow(ch contract.ChannelID, outPath string) (LiveSnapResult, error) {
	if err := rt.InitMaa(); err != nil {
		return LiveSnapResult{}, err
	}
	spec, _ := rt.Cfg.ChannelByID(string(ch))
	win, ok := platform.FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex)
	if !ok || win.HWND == 0 {
		return LiveSnapResult{}, contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("game window not found for channel %s", ch))
	}
	ctrl, err := platform.NewWin32GameController(win.HWND, int32(rt.Cfg.Viewport.ReferenceHeight))
	if err != nil {
		return LiveSnapResult{}, err
	}
	defer func() { _ = ctrl.Destroy() }()

	w, h, err := saveControllerSnap(ctrl, outPath)
	if err != nil {
		return LiveSnapResult{}, err
	}
	return LiveSnapResult{
		HWND:   uint64(win.HWND),
		Width:  w,
		Height: h,
		Path:   outPath,
	}, nil
}

// CaptureLiveAV 同步录制《白银之城》游戏窗口 720p 连续帧与 WASAPI 进程回环 48kHz 单声道 WAV，
// 用于实机标定战斗红/黄光视觉特征与化解/闪避提示音频谱。
func (rt *Runtime) CaptureLiveAV(ch contract.ChannelID, outDir string, duration time.Duration, fps int) (LiveAVCaptureResult, error) {
	if duration <= 0 {
		duration = 20 * time.Second
	}
	if fps <= 0 {
		fps = 20
	}
	if err := rt.InitMaa(); err != nil {
		return LiveAVCaptureResult{}, err
	}
	spec, _ := rt.Cfg.ChannelByID(string(ch))
	win, ok := platform.FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex)
	if !ok || win.HWND == 0 {
		return LiveAVCaptureResult{}, contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("game window not found for channel %s", ch))
	}
	pid, hasPID := platform.FindWindowPID(spec.WindowClassRegex, spec.WindowTitleRegex)
	if !hasPID {
		return LiveAVCaptureResult{}, contract.NewFault(contract.ErrControllerFailed, "failed to resolve game process PID for WASAPI loopback")
	}
	ctrl, err := platform.NewWin32GameController(win.HWND, int32(rt.Cfg.Viewport.ReferenceHeight))
	if err != nil {
		return LiveAVCaptureResult{}, err
	}
	defer func() { _ = ctrl.Destroy() }()

	framesDir := filepath.Join(outDir, "frames")
	if err := os.MkdirAll(framesDir, 0o755); err != nil {
		return LiveAVCaptureResult{}, err
	}
	idxPath := filepath.Join(outDir, "index.jsonl")
	idxFile, err := os.Create(idxPath)
	if err != nil {
		return LiveAVCaptureResult{}, err
	}
	defer func() { _ = idxFile.Close() }()
	idxW := bufio.NewWriter(idxFile)
	defer func() { _ = idxW.Flush() }()

	tap, err := platform.StartProcessAudioTap(pid)
	if err != nil {
		return LiveAVCaptureResult{}, contract.WrapFault(contract.ErrControllerFailed, "start WASAPI process loopback", err)
	}
	defer tap.Close()
	tap.BeginRecording()

	interval := time.Second / time.Duration(fps)
	start := time.Now()
	deadline := start.Add(duration)
	frameCount := 0
	for time.Now().Before(deadline) {
		tickStart := time.Now()
		job, capErr := ctrl.PostScreencap()
		if capErr != nil || !job.Wait().Success() {
			time.Sleep(15 * time.Millisecond)
			continue
		}
		img, imgErr := ctrl.CacheImage()
		if imgErr != nil || img == nil {
			continue
		}
		frameCount++
		tMs := time.Since(start).Milliseconds()
		sampleOff := tap.TotalSamples()
		relName := fmt.Sprintf("frames/f_%04d.jpg", frameCount)
		fullName := filepath.Join(outDir, relName)
		if f, fErr := os.Create(fullName); fErr == nil {
			_ = jpeg.Encode(f, img, &jpeg.Options{Quality: 88})
			_ = f.Close()
		}
		type avIndexEntry struct {
			Frame        int    `json:"frame"`
			TMs          int64  `json:"t_ms"`
			SampleOffset int64  `json:"sample_offset"`
			File         string `json:"file"`
		}
		if rec, mErr := json.Marshal(avIndexEntry{
			Frame:        frameCount,
			TMs:          tMs,
			SampleOffset: sampleOff,
			File:         relName,
		}); mErr == nil {
			_, _ = idxW.Write(rec)
			_, _ = idxW.WriteString("\n")
		}
		if rem := interval - time.Since(tickStart); rem > 0 {
			time.Sleep(rem)
		}
	}
	_ = idxW.Flush()
	wavPath := filepath.Join(outDir, "audio.wav")
	wavSamples, wErr := tap.SaveWAV(wavPath)
	if wErr != nil {
		return LiveAVCaptureResult{}, wErr
	}
	return LiveAVCaptureResult{
		HWND:         uint64(win.HWND),
		PID:          pid,
		OutDir:       outDir,
		AudioWAV:     wavPath,
		IndexJSONL:   idxPath,
		Frames:       frameCount,
		AudioSamples: wavSamples,
		SampleRate:   tap.SampleRate(),
		DurationS:    time.Since(start).Seconds(),
	}, nil
}

func (rt *Runtime) RunLiveTask(req LiveTaskRequest) (LiveTaskResult, error) {
	if req.Entry == "" {
		return LiveTaskResult{}, contract.NewFault(contract.ErrConfigInvalid, "empty task entry")
	}
	if req.Locale == "" {
		req.Locale = string(rt.Paths.ActiveLocale())
	}
	if req.Timeout <= 0 {
		req.Timeout = 180 * time.Second
	}
	if err := rt.InitMaa(); err != nil {
		return LiveTaskResult{}, err
	}
	spec, _ := rt.Cfg.ChannelByID(string(req.Channel))
	win, ok := platform.FindMatchingWindow(spec.WindowClassRegex, spec.WindowTitleRegex)
	if !ok || win.HWND == 0 {
		return LiveTaskResult{}, contract.NewFault(contract.ErrControllerFailed, fmt.Sprintf("game window not found for channel %s", req.Channel))
	}
	ctrl, err := platform.NewWin32GameController(win.HWND, int32(rt.Cfg.Viewport.ReferenceHeight), req.Foreground)
	if err != nil {
		return LiveTaskResult{}, err
	}
	defer func() { _ = ctrl.Destroy() }()

	res, err := maa.NewResource()
	if err != nil {
		return LiveTaskResult{}, contract.WrapFault(contract.ErrResourceInvalid, "create resource", err)
	}
	defer func() { _ = res.Destroy() }()

	resRoot := rt.Paths.ResourceRoot()
	bundles := []string{filepath.Join(resRoot, "base")}
	if req.Locale != "" && req.Locale != "base" {
		overlay := filepath.Join(resRoot, req.Locale)
		if info, statErr := os.Stat(overlay); statErr == nil && info.IsDir() {
			bundles = append(bundles, overlay)
		}
	}
	for _, bundlePath := range bundles {
		job, bErr := res.PostBundle(bundlePath)
		if bErr != nil {
			return LiveTaskResult{}, contract.WrapFault(contract.ErrResourceInvalid, "post bundle "+bundlePath, bErr)
		}
		if !job.Wait().Success() {
			return LiveTaskResult{}, contract.NewFault(contract.ErrResourceInvalid, "load bundle failed: "+bundlePath)
		}
	}
	rt.Paths.Controller.Name = "Win32-Background"
	if req.Foreground {
		rt.Paths.Controller.Name = "Win32-Front"
	}
	rt.Paths.Controller.Type = "Win32"
	rt.Paths.ClientLanguage = req.Locale
	resourceName := "CN"
	if contract.NormalizeLocale(req.Locale) == contract.LocaleENUS {
		resourceName = "Global-EN"
	}
	rt.Paths.Resource = platform.PIResourceInfo{Name: resourceName, Path: bundles}
	rt.buildComponentRegistry()
	if err := rt.BindResource(res); err != nil {
		return LiveTaskResult{}, err
	}

	tasker, err := maa.NewTasker()
	if err != nil {
		return LiveTaskResult{}, contract.WrapFault(contract.ErrInternal, "create tasker", err)
	}
	defer func() { _ = tasker.Destroy() }()

	if err := tasker.BindController(ctrl); err != nil {
		return LiveTaskResult{}, contract.WrapFault(contract.ErrControllerFailed, "bind controller", err)
	}
	if err := tasker.BindResource(res); err != nil {
		return LiveTaskResult{}, contract.WrapFault(contract.ErrResourceInvalid, "bind resource", err)
	}
	sink := NewPreflightTaskerSink(rt.Cfg, rt.Paths, rt.Diag)
	sinkID := tasker.AddSink(sink)
	defer tasker.RemoveSink(sinkID)

	var override map[string]any
	if req.OverrideJSON != "" {
		if err := json.Unmarshal([]byte(req.OverrideJSON), &override); err != nil {
			return LiveTaskResult{}, contract.WrapFault(contract.ErrConfigInvalid, "parse override JSON", err)
		}
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	timer := time.NewTimer(req.Timeout)
	defer timer.Stop()

	start := time.Now()
	var job *maa.TaskJob
	if len(override) > 0 {
		job, err = tasker.PostTask(req.Entry, override)
	} else {
		job, err = tasker.PostTask(req.Entry)
	}
	if err != nil {
		return LiveTaskResult{}, contract.WrapFault(contract.ErrInternal, "post task "+req.Entry, err)
	}
	done := make(chan maa.Status, 1)
	go func() { done <- job.Wait().Status() }()
	var status maa.Status
	var cancelled bool
	select {
	case status = <-done:
	case <-stop:
		cancelled = true
	case <-timer.C:
		cancelled = true
	}
	if cancelled {
		_, _ = tasker.PostStop()
		<-done
		return LiveTaskResult{Entry: req.Entry, Status: "cancelled"}, contract.NewFault(contract.ErrCancelled, "任务已停止或超过时限")
	}
	elapsed := time.Since(start)

	out := LiveTaskResult{
		Entry:     req.Entry,
		Status:    status.String(),
		Succeeded: status.Success(),
		DurationS: elapsed.Seconds(),
		Nodes:     []string{},
	}
	if detail, dErr := job.GetDetail(); dErr == nil && detail != nil {
		for _, nr := range detail.Nodes {
			if nd, nErr := nr.GetDetail(); nErr == nil && nd != nil {
				out.Nodes = append(out.Nodes, nd.Name)
			}
		}
	}
	if req.SnapPath != "" {
		if _, _, sErr := saveControllerSnap(ctrl, req.SnapPath); sErr == nil {
			out.SnapPath = req.SnapPath
		}
	}
	if !out.Succeeded {
		return out, contract.NewFault(contract.ErrInternal, fmt.Sprintf("task %s finished with status %s", req.Entry, out.Status))
	}
	return out, nil
}

func saveControllerSnap(ctrl *maa.Controller, outPath string) (int, int, error) {
	job, err := ctrl.PostScreencap()
	if err != nil {
		return 0, 0, contract.WrapFault(contract.ErrControllerFailed, "post screencap", err)
	}
	if !job.Wait().Success() {
		return 0, 0, contract.NewFault(contract.ErrControllerFailed, "screencap failed")
	}
	img, err := ctrl.CacheImage()
	if err != nil {
		return 0, 0, contract.WrapFault(contract.ErrControllerFailed, "cache image", err)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, 0, err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		return 0, 0, err
	}
	b := img.Bounds()
	return b.Dx(), b.Dy(), nil
}
