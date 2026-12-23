package host

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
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

type LiveTaskRequest struct {
	Entry        string
	Locale       string
	Channel      contract.ChannelID
	OverrideJSON string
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
	ctrl, err := platform.NewWin32GameController(win.HWND, int32(rt.Cfg.Viewport.ReferenceHeight))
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
	for _, sub := range []string{"base", req.Locale} {
		bundlePath := filepath.Join(resRoot, sub)
		job, bErr := res.PostBundle(bundlePath)
		if bErr != nil {
			return LiveTaskResult{}, contract.WrapFault(contract.ErrResourceInvalid, "post bundle "+bundlePath, bErr)
		}
		if !job.Wait().Success() {
			return LiveTaskResult{}, contract.NewFault(contract.ErrResourceInvalid, "load bundle failed: "+bundlePath)
		}
	}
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

	timer := time.AfterFunc(req.Timeout, func() {
		_, _ = tasker.PostStop()
	})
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
	status := job.Wait().Status()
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
