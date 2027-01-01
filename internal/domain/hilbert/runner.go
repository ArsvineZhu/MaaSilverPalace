package hilbert

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// Layout 定义希尔伯特旅馆所需 ROI、选卡坐标与多语系 OCR 关键词配置（对应 data/hilbert/layout.json）。
type Layout struct {
	ROIs              map[string][4]int              `json:"rois"`
	ClickPoints       map[string][2]int              `json:"click_points"`
	CardPositions     [][2]int                       `json:"card_positions"`
	CardBoxes         [][4]int                       `json:"card_boxes"`
	ShopCourtesySlots [][2]int                       `json:"shop_courtesy_slots"`
	ShopCatalystSlots [][2]int                       `json:"shop_catalyst_slots"`
	OCRKeywords       map[string]map[string][]string `json:"ocr_keywords"`
}

// Keywords 按确定顺序合并指定词条键的全部语系关键词。
func (l Layout) Keywords(key string) []string {
	return platform.MergeLocaleTerms(l.OCRKeywords[key])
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
	Tier               int     `json:"tier"`
	Difficulty         int     `json:"difficulty"`
	MaxRooms           int     `json:"max_rooms"`
	Continuous         bool    `json:"continuous"`
	Runs               int     `json:"runs"`
	MaxMinutes         int     `json:"max_minutes"`
	MainDPSSlot        int     `json:"main_dps_slot"`
	PreferredCardIndex int     `json:"preferred_card_index"`
	RouteStrategy      string  `json:"route_strategy"` // "balanced" | "fast_safe" | "combat_max"
	UseCatalystRefresh bool    `json:"use_catalyst_refresh"`
	UseShop            bool    `json:"use_shop"`
	CombatTimeoutS     float64 `json:"combat_timeout_s"`
	DryRun             bool    `json:"dry_run"`
}

// DefaultParams 返回希尔伯特旅馆默认安全参数。
func DefaultParams() RunParams {
	return RunParams{
		Tier:               1,
		Difficulty:         1,
		MaxRooms:           8,
		Runs:               1,
		MainDPSSlot:        0,
		PreferredCardIndex: 0,
		RouteStrategy:      "balanced",
		UseCatalystRefresh: true,
		UseShop:            true,
		CombatTimeoutS:     180.0,
	}
}

func decodeRunAttach(sess *platform.Session, arg *maa.CustomActionArg) RunParams {
	p := DefaultParams()
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("RunHilbert_Run"); err == nil && rawNode != "" {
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

// 入馆赠卡和战后选卡共用界面。战斗结束须同时观察到战斗与后续界面。
func hilbertCombatEnded(eng *vision.Engine, img *image.RGBA, lay Layout, sawCombat *bool) bool {
	if matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active")) {
		*sawCombat = true
		return false
	}
	if !*sawCombat {
		return false
	}
	for _, key := range []string{"catalyst_pick", "courtesy_pick", "souvenir_pick"} {
		if matchKW(eng, img, lay.ROIs["modal_title"], lay.Keywords(key)) {
			return true
		}
	}
	return matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_transition")) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_idle")) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_event")) ||
		matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_checkout"))
}

// RoomNavAction 实现 RunHilbert_NavigateRoom CustomAction 原子动作：
// 复用已冻结的 navigation.go 契约完成室内无小地图 3D 寻门、钩索、补给点与事件/退房桌趋近。
type RoomNavAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

// NewRoomNavAction 创建希尔伯特旅馆室内寻路动作。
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
	c3Lay := c3.ResolveLayout(sess)
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)

	return a.tracker.WithNav(func(nav *NavState) bool {
		switch {
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_checkout")):
			a.tracker.MarkRoomActivity("checkout")
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_checkout"), nav)
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_event")):
			a.tracker.MarkRoomActivity("event")
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_event"), nav)
		case matchKWAt(eng, img, lay.ROIs["room_objective"], contract.AnchorLeft, lay.Keywords("room_transition")):
			a.tracker.CommitPendingRoomOnTransition()
			if nav.BlindTurns >= 14 {
				_ = a.bus.TapKey(sess, platform.VKEscape, 0)
				nav.Reset()
				return true
			}
			if p.UseShop && (matchKW(eng, img, lay.ROIs["door_scan"], lay.Keywords("room_shop")) ||
				matchKW(eng, img, lay.ROIs["interact_prompt"], lay.Keywords("room_shop"))) {
				if matchKW(eng, img, lay.ROIs["interact_prompt"], eng.TermList("hilbert.shop_interact")) {
					_ = act.TapInteract(sess)
					_ = sess.SleepInterruptible(900 * time.Millisecond)
					return true
				}
				return StepRoomObjectApproach(sess, eng, act, servo, img, lay, lay.Keywords("room_shop"), nav)
			}
			return StepRoomDoorTransition(sess, eng, act, servo, img, lay, p.RouteStrategy, nav)
		default:
			a.tracker.MarkRoomActivity("combat")
			return StepRoomObjectApproach(sess, eng, act, servo, img, lay, eng.TermList("hilbert.room_combat"), nav)
		}
	})
}

// CombatKernelAction 实现 RunHilbert_CombatKernel CustomAction 原子动作：
// 驱动旅馆房间内的有界实时战斗内核（CombatKernel）。
type CombatKernelAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

// NewCombatKernelAction 创建旅馆室内战斗内核动作。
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
	c3Lay := c3.ResolveLayout(sess)
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), c3.NewRadarSensor(c3Lay), servo, sess.Config().C3.Combat)
	syns := LoadCharacterSynergies(a.paths.DataPath())
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
	squadRoles := BuildSquadRolesFromSynergies(syns, matches)
	slot, syn := DetectCarrySynergyFromMatches(matches, syns)
	if p.MainDPSSlot > 0 {
		slot = p.MainDPSSlot
	}
	mainCharID := syn.ID
	if slot >= 1 && slot <= 4 && matches[slot-1].Hit {
		mainCharID = matches[slot-1].CharID
	}
	cue := c3.StartLiveSilverCueSensor(sess)
	if cue != nil {
		defer cue.Close()
	}
	sawCombat := matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.Keywords("combat_active"))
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
		SilverCue:       cue,
		CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			if hilbertCombatEnded(eng, f, lay, &sawCombat) {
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
