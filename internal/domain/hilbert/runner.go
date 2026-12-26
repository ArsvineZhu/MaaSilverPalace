package hilbert

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// RuntimeTracker 在单次希尔伯特旅馆任务周期内统一维护目标房间配额、已通关房间计数与室内寻路状态，
// 避免通过 CombatNode.max_hit 截断战斗或跨房间泄漏钩索/步数状态。
type RuntimeTracker struct {
	mu           sync.Mutex
	maxRooms     int
	roomsCleared int
	lastRoomNum  int
	nav          NavState
}

func NewRuntimeTracker() *RuntimeTracker {
	return &RuntimeTracker{maxRooms: DefaultParams().MaxRooms}
}

func (rt *RuntimeTracker) Reset(maxRooms int) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.maxRooms = maxRooms
	rt.roomsCleared = 0
	rt.lastRoomNum = 0
	rt.nav.Reset()
}

func (rt *RuntimeTracker) RecordCombatVictory() (cleared, maxRooms int) {
	if rt == nil {
		return 0, 0
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.roomsCleared++
	rt.nav.Reset()
	return rt.roomsCleared, rt.maxRooms
}

func (rt *RuntimeTracker) QuotaReached() (reached bool, cleared, maxRooms int) {
	if rt == nil {
		return false, 0, 0
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.maxRooms > 0 && rt.roomsCleared >= rt.maxRooms, rt.roomsCleared, rt.maxRooms
}

func (rt *RuntimeTracker) SyncRoomNumber(cur int) bool {
	if rt == nil || cur <= 0 {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if cur != rt.lastRoomNum {
		rt.lastRoomNum = cur
		rt.nav.Reset()
		return true
	}
	return false
}

func (rt *RuntimeTracker) ResetNav() {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.nav.Reset()
}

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

// InitAction 实现 SP_Hilbert_Init CustomAction：重置旅馆房间计数与室内寻路游标，记录目标房间数。
type InitAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *RuntimeTracker
}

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
	a.tracker.Reset(p.MaxRooms)
	a.diag.Emit("hilbert", "session_init", map[string]any{
		"tier":       p.Tier,
		"difficulty": p.Difficulty,
		"max_rooms":  p.MaxRooms,
		"dry_run":    p.DryRun,
	})
	return true
}

// CheckQuotaRecognition 实现 SP_Hilbert_CheckQuota CustomRecognition：
// 当已通关房间数达到 max_rooms 且当前处于安全脱战室内态（选卡已领完、非战斗中）时命中，触发按 ESC 保留进度离店。
type CheckQuotaRecognition struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *RuntimeTracker
}

func NewCheckQuotaRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *RuntimeTracker) *CheckQuotaRecognition {
	return &CheckQuotaRecognition{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomRecognitionRunner = (*CheckQuotaRecognition)(nil)

func (r *CheckQuotaRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	reached, cleared, maxRooms := r.tracker.QuotaReached()
	if !reached {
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
	if matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
		return nil, false
	}
	inSafeRoom := matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_transition"]) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_idle"]) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_event"]) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_shop"])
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

// Layout 定义希尔伯特旅馆所需 ROI、选卡坐标与 OCR 关键词配置（对应 data/hilbert/layout.json）。
type Layout struct {
	ROIs                map[string][4]int   `json:"rois"`
	ClickPoints         map[string][2]int   `json:"click_points"`
	TierPositions       [][2]int            `json:"tier_positions"`
	DifficultyPositions [][2]int            `json:"difficulty_positions"`
	CardPositions       [][2]int            `json:"card_positions"`
	CardBoxes           [][4]int            `json:"card_boxes"`
	ShopCourtesySlots   [][2]int            `json:"shop_courtesy_slots"`
	ShopCatalystSlots   [][2]int            `json:"shop_catalyst_slots"`
	OCRKeywords         map[string][]string `json:"ocr_keywords"`
}

// LoadLayout 从数据目录加载希尔伯特旅馆布局配置。
func LoadLayout(dataDir string) (Layout, error) {
	p := filepath.Join(dataDir, "hilbert", "layout.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "读取 hilbert/layout.json 失败", err)
	}
	var lay Layout
	if err := json.Unmarshal(raw, &lay); err != nil {
		return Layout{}, contract.WrapFault(contract.ErrResourceInvalid, "解析 hilbert/layout.json 失败", err)
	}
	return lay, nil
}

// RunParams 定义希尔伯特旅馆原子动作的可配置参数（由 Pipeline attach 传入）。
type RunParams struct {
	Tier                  int     `json:"tier"`
	Difficulty            int     `json:"difficulty"`
	MaxRooms              int     `json:"max_rooms"`
	MainDPSSlot           int     `json:"main_dps_slot"`
	PreferredCardIndex    int     `json:"preferred_card_index"`
	RouteStrategy         string  `json:"route_strategy"` // "balanced" | "fast_safe" | "combat_max"
	UseCatalystRefresh    bool    `json:"use_catalyst_refresh"`
	UseShop               bool    `json:"use_shop"`
	UseSettingsGuard      bool    `json:"use_settings_guard"`
	RestoreSettingsOnExit bool    `json:"restore_settings_on_exit"`
	CombatTimeoutS        float64 `json:"combat_timeout_s"`
	SessionTimeoutS       float64 `json:"session_timeout_s"`
	DryRun                bool    `json:"dry_run"`
}

// DefaultParams 返回希尔伯特旅馆默认安全参数。
func DefaultParams() RunParams {
	return RunParams{
		Tier:                  1,
		Difficulty:            1,
		MaxRooms:              8,
		MainDPSSlot:           0,
		PreferredCardIndex:    0,
		RouteStrategy:         "balanced",
		UseCatalystRefresh:    true,
		UseShop:               true,
		UseSettingsGuard:      true,
		RestoreSettingsOnExit: true,
		CombatTimeoutS:        180.0,
		SessionTimeoutS:       900.0,
	}
}

func decodeRunAttach(sess *platform.Session, arg *maa.CustomActionArg) RunParams {
	p := DefaultParams()
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("SP_Hilbert_Run"); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
				_ = json.Unmarshal(wrapper.Attach, &p)
			}
		}
		_ = sess.DecodeActionParams(arg, &p)
	}
	return p
}

func matchKW(eng *vision.Engine, img *image.RGBA, roi [4]int, kws []string) bool {
	return matchKWAt(eng, img, roi, contract.AnchorCenter, kws)
}

func matchKWAt(eng *vision.Engine, img *image.RGBA, roi [4]int, anchor contract.AnchorMode, kws []string) bool {
	if len(kws) == 0 {
		return false
	}
	txt, err := eng.OCRText(img, contract.RectFromArray(roi), anchor, false)
	if err != nil {
		return false
	}
	_, hit := vision.ContainsAnyNormalized(txt, kws)
	return hit
}

func handleSmartCardPick(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, p RunParams, carry CharacterSynergy, isCatalyst bool) {
	evals := EvaluateCards(eng, img, lay, carry, isCatalyst)
	best := BestCard(evals, p.PreferredCardIndex)
	if isCatalyst && p.UseCatalystRefresh {
		metaTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_meta"]), contract.AnchorRight, false)
		btnTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_btn"]), contract.AnchorRight, false)
		tkTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_tickets"]), contract.AnchorRight, false)
		if cost, rem, ok := ParseRefreshInfo(metaTxt, btnTxt, lay.OCRKeywords["refresh_btn"]); ok && ShouldRefreshCatalyst(best, ParseTickets(tkTxt), cost, rem) {
			refXY := lay.ClickPoints["card_refresh"]
			_ = bus.ClickRef(sess, refXY[0], refXY[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(900 * time.Millisecond)
			return
		}
	}
	if len(lay.CardPositions) > 0 {
		idx := min(max(best.Index, 0), len(lay.CardPositions)-1)
		cardXY := lay.CardPositions[idx]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
	}
	confirmXY := lay.ClickPoints["card_confirm"]
	_ = bus.ClickRef(sess, confirmXY[0], confirmXY[1], contract.AnchorRight, false)
	_ = sess.SleepInterruptible(1600 * time.Millisecond)
}

func handleShopModal(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, lay Layout, carry CharacterSynergy) {
	buyXY := lay.ClickPoints["shop_buy"]
	// 购买全部经济实惠的礼宾卡（无槽位上限，直接提供被动增益）。
	for _, slot := range lay.ShopCourtesySlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(500 * time.Millisecond)
	}
	// 遍历催化剂货架，选购与主 C 属性或核心标签协同的高分催化剂。
	for _, slot := range lay.ShopCatalystSlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		curImg, err := sess.Capture()
		if err != nil {
			break
		}
		desc, _ := eng.OCRText(curImg, contract.RectFromArray(lay.ROIs["shop_desc"]), contract.AnchorRight, false)
		if scoreCardText(0, desc, "blue", carry, true).Score >= 32 {
			_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(500 * time.Millisecond)
		}
	}
	_ = bus.TapKey(sess, platform.VKEscape, 0)
	_ = sess.SleepInterruptible(700 * time.Millisecond)
}

// RoomNavAction 实现 SP_Hilbert_RoomNav CustomAction 原子动作：
// 复用已冻结的 navigation.go 契约完成室内无小地图 3D 寻门、钩索、补给点与事件/退房桌趋近。
type RoomNavAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewRoomNavAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *RoomNavAction {
	return &RoomNavAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*RoomNavAction)(nil)

func (a *RoomNavAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := decodeRunAttach(sess, arg)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	if progTxt, pErr := eng.OCRText(img, contract.RectFromArray(lay.ROIs["room_progress"]), contract.AnchorLeft, false); pErr == nil {
		if cur, _, ok := ParseProgress(progTxt); ok {
			a.tracker.SyncRoomNumber(cur)
		}
	}
	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)

	return a.tracker.WithNav(func(nav *NavState) bool {
		switch {
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_checkout"]):
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_checkout"), nav)
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_event"]):
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_event"), nav)
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.OCRKeywords["room_transition"]):
			if nav.BlindTurns >= 14 {
				_ = a.bus.TapKey(sess, platform.VKEscape, 0)
				nav.Reset()
				return true
			}
			if p.UseShop && (matchKW(eng, img, lay.ROIs["door_scan"], lay.OCRKeywords["room_shop"]) ||
				matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["room_shop"])) {
				if matchKW(eng, img, lay.ROIs["interact_prompt"], eng.TermList("hilbert.shop_interact")) {
					_ = act.TapInteract(sess)
					_ = sess.SleepInterruptible(900 * time.Millisecond)
					return true
				}
				return StepRoomObjectApproach(sess, eng, act, servo, img, lay, lay.OCRKeywords["room_shop"], nav)
			}
			return StepRoomDoorTransition(sess, eng, act, servo, img, lay, p.RouteStrategy, nav)
		default:
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_combat"), nav)
		}
	})
}

// SelectCardAction 实现 SP_Hilbert_SelectCard CustomAction 原子动作：
// 负责催化剂 / 礼宾卡 / 纪念品协同评分选卡、[R] 刷新与补给商店选购。
type SelectCardAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewSelectCardAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *SelectCardAction {
	return &SelectCardAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*SelectCardAction)(nil)

func (a *SelectCardAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := decodeRunAttach(sess, arg)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	syns := LoadCharacterSynergies(a.paths.DataPath())
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	_, carry := DetectCarrySynergy(img, avatarMatcher, syns, c3.DefaultLayout())

	switch {
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["shop_screen"]):
		a.tracker.ResetNav()
		handleShopModal(sess, a.bus, eng, lay, carry)
		return true
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["catalyst_pick"]):
		a.tracker.ResetNav()
		handleSmartCardPick(sess, a.bus, eng, img, lay, p, carry, true)
		return true
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["courtesy_pick"]) ||
		matchKW(eng, img, lay.ROIs["modal_title"], lay.OCRKeywords["souvenir_pick"]):
		a.tracker.ResetNav()
		handleSmartCardPick(sess, a.bus, eng, img, lay, p, carry, false)
		return true
	}
	return false
}

// CombatKernelAction 实现 SP_Hilbert_CombatKernel CustomAction 原子动作：
// 驱动旅馆房间内的有界实时战斗内核（CombatKernel）。
type CombatKernelAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

func NewCombatKernelAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *CombatKernelAction {
	return &CombatKernelAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*CombatKernelAction)(nil)

func (a *CombatKernelAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := decodeRunAttach(sess, arg)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), c3.NewRadarSensor(c3Lay), servo, sess.Config().C3.Combat)
	syns := LoadCharacterSynergies(a.paths.DataPath())
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
	squadRoles := BuildSquadRolesFromSynergies(syns, matches)
	slot, syn := DetectCarrySynergy(img, avatarMatcher, syns, c3Lay)
	if p.MainDPSSlot > 0 {
		slot = p.MainDPSSlot
	}
	mainCharID := syn.ID
	if slot >= 1 && slot <= 4 && matches[slot-1].Hit {
		mainCharID = matches[slot-1].CharID
	}
	var audioTap c3.AudioTapReader
	if ch, ok := sess.Config().ChannelByID(""); ok {
		if pid, found := platform.FindWindowPID(ch.WindowClassRegex, ch.WindowTitleRegex); found {
			if tap, tErr := platform.StartProcessAudioTap(pid); tErr == nil {
				defer tap.Close()
				audioTap = tap
			}
		}
	}
	out, kErr := kernel.Run(sess, c3.CombatKernelConfig{
		Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
		Mode:            c3.CombatModeSimplifiedAssist,
		ArenaMinimap:    true,
		MainDPSSlot:     slot,
		MainDPSCharID:   mainCharID,
		SquadRoles:      squadRoles,
		AvatarMatcher:   avatarMatcher,
		IncludeSkill:    true,
		IncludeUltimate: true,
		AudioTap:        audioTap,
		CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			if !matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
				return c3.CombatVictory, true
			}
			return "", false
		},
	})
	cleared, maxRooms := 0, p.MaxRooms
	if out == c3.CombatVictory {
		cleared, maxRooms = a.tracker.RecordCombatVictory()
	} else {
		a.tracker.ResetNav()
	}
	reached, _, _ := a.tracker.QuotaReached()
	a.diag.Emit("hilbert", "combat_finished", map[string]any{
		"outcome":       out,
		"rooms_cleared": cleared,
		"max_rooms":     maxRooms,
		"quota_reached": reached,
	})
	return kErr == nil
}
