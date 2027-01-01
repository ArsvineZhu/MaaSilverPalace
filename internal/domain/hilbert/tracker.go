package hilbert

import (
	"encoding/json"
	"image"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// RuntimeTracker 在单次希尔伯特旅馆任务周期内统一维护目标房间配额、已通关房间计数与室内寻路状态，
// 避免通过 CombatNode.max_hit 截断战斗、漏计非战斗房（商店/事件/支援），或同一房间战后选卡重复计数。
type RuntimeTracker struct {
	mu               sync.Mutex
	maxRooms         int
	roomsCleared     int
	lastRoomNum      int
	curRoomCleared   bool
	sawActiveRoomObj bool
	activeRoomType   string
	started          time.Time
	completedRuns    int
	targetRuns       int
	maxMinutes       int
	canContinue      bool
	nav              NavState
}

// NewRuntimeTracker 创建希尔伯特旅馆运行时配额追踪器。
func NewRuntimeTracker() *RuntimeTracker {
	return &RuntimeTracker{maxRooms: DefaultParams().MaxRooms}
}

// Reset 重置房间配额、当前房间计数与室内寻路状态。
func (rt *RuntimeTracker) Reset(maxRooms int) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.resetRooms(maxRooms)
	rt.started = time.Now()
	rt.completedRuns = 0
	rt.targetRuns = 1
	rt.maxMinutes = 0
	rt.canContinue = false
}

func (rt *RuntimeTracker) resetRooms(maxRooms int) {
	rt.maxRooms = maxRooms
	rt.roomsCleared = 0
	rt.lastRoomNum = 0
	rt.curRoomCleared = false
	rt.sawActiveRoomObj = false
	rt.activeRoomType = ""
	rt.nav.Reset()
}

func (rt *RuntimeTracker) Start(p RunParams) {
	rt.Reset(p.MaxRooms)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if p.Continuous {
		rt.targetRuns = min(max(p.Runs, 1), 20)
		rt.maxMinutes = max(p.MaxMinutes, 0)
	}
}

// FinishRun 记录完成的一轮，决定是否继续运行。
func (rt *RuntimeTracker) FinishRun() (int, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.maxRooms <= 0 || rt.roomsCleared < rt.maxRooms {
		rt.canContinue = false
		return rt.completedRuns, false
	}
	rt.completedRuns++
	rt.canContinue = rt.withinRunBudget(rt.completedRuns)
	return rt.completedRuns, rt.canContinue
}

func (rt *RuntimeTracker) withinRunBudget(completed int) bool {
	return completed < rt.targetRuns &&
		(rt.maxMinutes == 0 || time.Since(rt.started) < time.Duration(rt.maxMinutes)*time.Minute)
}

// CanRepeatAfterCurrentRun 判断结算页是否可以直接开始下一轮。
func (rt *RuntimeTracker) CanRepeatAfterCurrentRun() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.maxRooms > 0 && rt.roomsCleared >= rt.maxRooms && rt.withinRunBudget(rt.completedRuns+1)
}

func (rt *RuntimeTracker) BeginNextRun() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.canContinue {
		return false
	}
	rt.canContinue = false
	rt.resetRooms(rt.maxRooms)
	return true
}

func (rt *RuntimeTracker) CanContinue() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.canContinue
}

// RecordRoomCleared 记录一间已完成房间并复位室内寻路状态。
func (rt *RuntimeTracker) RecordRoomCleared(roomType string) (cleared, maxRooms int) {
	if rt == nil {
		return 0, 0
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	_ = roomType
	rt.roomsCleared++
	rt.curRoomCleared = true
	rt.sawActiveRoomObj = false
	rt.activeRoomType = ""
	rt.nav.Reset()
	return rt.roomsCleared, rt.maxRooms
}

// RecordCurrentRoomClearedOnce 在当前房间内幂等地计入 1 间已通关配额，
// 避免战斗胜利后再触发战后选卡/二次进店时重复累加，同时保证非战斗房（商店/选卡/事件）准确计入。
func (rt *RuntimeTracker) RecordCurrentRoomClearedOnce(roomType string) (cleared, maxRooms int, counted bool) {
	if rt == nil {
		return 0, 0, false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	_ = roomType
	rt.nav.Reset()
	if rt.curRoomCleared {
		return rt.roomsCleared, rt.maxRooms, false
	}
	rt.roomsCleared++
	rt.curRoomCleared = true
	rt.sawActiveRoomObj = false
	rt.activeRoomType = ""
	return rt.roomsCleared, rt.maxRooms, true
}

// MarkRoomActivity 记录当前房间观察到未完成的房间内目标（战斗/事件/商店/退房），
// 供无战斗且无弹窗的事件房在转为「选择一扇门」时精确结算当前房间配额。
func (rt *RuntimeTracker) MarkRoomActivity(roomType string) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.curRoomCleared {
		rt.sawActiveRoomObj = true
		rt.activeRoomType = roomType
	}
}

// CommitPendingRoomOnTransition 在当前房间已出现过活动目标且转入「选择一扇门」过渡态时提交 1 间计数。
func (rt *RuntimeTracker) CommitPendingRoomOnTransition() (committed bool, cleared, maxRooms int) {
	if rt == nil {
		return false, 0, 0
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.sawActiveRoomObj && !rt.curRoomCleared {
		rt.roomsCleared++
		rt.curRoomCleared = true
		rt.sawActiveRoomObj = false
		rt.activeRoomType = ""
		return true, rt.roomsCleared, rt.maxRooms
	}
	return false, rt.roomsCleared, rt.maxRooms
}

// HasPendingQuotaCompletion 判断若提交当前尚未计数的活跃房间是否即可达到 max_rooms 上限。
func (rt *RuntimeTracker) HasPendingQuotaCompletion() bool {
	if rt == nil {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.maxRooms > 0 && rt.sawActiveRoomObj && !rt.curRoomCleared && rt.roomsCleared+1 >= rt.maxRooms
}

// RecordCombatVictory 幂等记入当前战斗房的通关配额。
func (rt *RuntimeTracker) RecordCombatVictory() (cleared, maxRooms int) {
	cleared, maxRooms, _ = rt.RecordCurrentRoomClearedOnce("combat")
	return cleared, maxRooms
}

// QuotaReached 返回当前是否已达到单次运行的房间数量上限。
func (rt *RuntimeTracker) QuotaReached() (reached bool, cleared, maxRooms int) {
	if rt == nil {
		return false, 0, 0
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.maxRooms > 0 && rt.roomsCleared >= rt.maxRooms, rt.roomsCleared, rt.maxRooms
}

// SyncRoomNumber 同步当前房间号；房间号前进时提交遗漏活跃房并复位室内寻路状态。
func (rt *RuntimeTracker) SyncRoomNumber(cur int) bool {
	if rt == nil || cur <= 0 {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if cur != rt.lastRoomNum {
		if rt.lastRoomNum > 0 && cur > rt.lastRoomNum && rt.sawActiveRoomObj && !rt.curRoomCleared {
			rt.roomsCleared++
		}
		rt.lastRoomNum = cur
		rt.curRoomCleared = false
		rt.sawActiveRoomObj = false
		rt.activeRoomType = ""
		rt.nav.Reset()
		return true
	}
	return false
}

// ResetNav 复位室内寻路状态。
func (rt *RuntimeTracker) ResetNav() {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.nav.Reset()
}

// WithNav 复制室内寻路状态执行回调后写回，避免在回调期间长期持锁。
func (rt *RuntimeTracker) WithNav(fn func(*NavState) bool) bool {
	if rt == nil {
		var tmp NavState
		return fn(&tmp)
	}
	rt.mu.Lock()
	nav := rt.nav
	rt.mu.Unlock()
	ok := fn(&nav)
	rt.mu.Lock()
	rt.nav = nav
	rt.mu.Unlock()
	return ok
}

// InitAction 实现 RunHilbert_Init CustomAction：重置旅馆房间计数与室内寻路游标，记录目标房间数。
type InitAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *RuntimeTracker
}

// NewInitAction 创建希尔伯特旅馆初始化动作。
func NewInitAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *RuntimeTracker) *InitAction {
	return &InitAction{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomActionRunner = (*InitAction)(nil)

func (a *InitAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := decodeRunAttach(sess, arg)
	var mode struct {
		Mode string `json:"mode"`
	}
	if arg != nil {
		_ = json.Unmarshal([]byte(arg.CustomActionParam), &mode)
	}
	if mode.Mode == "retry" {
		completed, again := a.tracker.FinishRun()
		if !again || !a.tracker.BeginNextRun() {
			return false
		}
		a.diag.Emit("hilbert", "run_finished", map[string]any{"completed_runs": completed, "continue": true, "via": "retry"})
		return true
	}
	if mode.Mode == "cycle" {
		if a.tracker.CanContinue() && !a.tracker.BeginNextRun() {
			return false
		}
		if _, err := sess.RunTask("RunHilbert_SelectStage"); err != nil {
			return false
		}
		completed, again := a.tracker.FinishRun()
		a.diag.Emit("hilbert", "run_finished", map[string]any{"completed_runs": completed, "continue": again})
		return true
	}
	a.tracker.Start(p)
	a.diag.Emit("hilbert", "session_init", map[string]any{
		"tier":       p.Tier,
		"difficulty": p.Difficulty,
		"max_rooms":  p.MaxRooms,
		"dry_run":    p.DryRun,
	})
	return true
}

// CheckQuotaRecognition 实现 RunHilbert_CheckQuota CustomRecognition：
// 当已通关房间数达到 max_rooms 且当前处于安全脱战室内态（选卡已领完、非战斗中）时命中，触发按 ESC 保留进度离店。
type CheckQuotaRecognition struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *RuntimeTracker
}

// NewCheckQuotaRecognition 创建旅馆满额脱战安全离店识别器。
func NewCheckQuotaRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *RuntimeTracker) *CheckQuotaRecognition {
	return &CheckQuotaRecognition{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomRecognitionRunner = (*CheckQuotaRecognition)(nil)

func (r *CheckQuotaRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	var mode struct {
		Mode string `json:"mode"`
	}
	if arg != nil {
		_ = json.Unmarshal([]byte(arg.CustomRecognitionParam), &mode)
	}
	if mode.Mode == "repeat" {
		return &maa.CustomRecognitionResult{Box: maa.Rect{0, 0, 1, 1}}, r.tracker.CanContinue()
	}
	if mode.Mode == "retry" {
		return &maa.CustomRecognitionResult{Box: maa.Rect{0, 0, 1, 1}}, r.tracker.CanRepeatAfterCurrentRun()
	}
	reached, cleared, maxRooms := r.tracker.QuotaReached()
	pendingComplete := !reached && r.tracker.HasPendingQuotaCompletion()
	if !reached && !pendingComplete {
		return nil, false
	}
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	lay, err := LoadLayout(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	var img *image.RGBA
	if arg != nil && arg.Img != nil {
		img = vision.ToRGBA(arg.Img)
	} else {
		img, err = sess.Capture()
	}
	if err != nil || img == nil {
		return nil, false
	}
	eng := vision.NewEngine(sess, r.paths.ActiveLocale())
	if matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) {
		return nil, false
	}
	inTransition := matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_transition"))
	if pendingComplete {
		if !inTransition {
			return nil, false
		}
		r.tracker.CommitPendingRoomOnTransition()
		reached, cleared, maxRooms = r.tracker.QuotaReached()
		if !reached {
			return nil, false
		}
	}
	inSafeRoom := inTransition ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_idle")) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_event")) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_shop"))
	if !inSafeRoom {
		return nil, false
	}
	r.diag.Emit("hilbert", "quota_reached_save_exit", map[string]any{
		"rooms_cleared": cleared,
		"max_rooms":     maxRooms,
	})
	return &maa.CustomRecognitionResult{
		Box: maa.Rect{20, 180, 260, 50},
	}, true
}
