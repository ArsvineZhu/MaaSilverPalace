package ariadne

import (
	_ "embed"
	"encoding/json"
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

//go:embed settings_layout.json
var embeddedSettingsJSON []byte

type SettingsLayout struct {
	VK struct {
		Esc  int `json:"esc"`
		Prev int `json:"prev"`
		Next int `json:"next"`
	} `json:"vk"`
	EscSettingsGearXY     [2]int              `json:"esc_settings_gear_xy"`
	EscSettingsGearAnchor contract.AnchorMode `json:"esc_settings_gear_anchor"`
	HomeExitXY            [2]int              `json:"home_exit_xy"`
	HomeExitAnchor        contract.AnchorMode `json:"home_exit_anchor"`
	TabHeaderROI          [4]int              `json:"tab_header_roi"`
	TabHeaderAnchor       contract.AnchorMode `json:"tab_header_anchor"`
	EscMenuROI            [4]int              `json:"esc_menu_roi"`
	Timings               struct {
		ExitSettleMs      int `json:"exit_settle_ms"`
		DropdownSettleMs  int `json:"dropdown_settle_ms"`
		EscFadeMs         int `json:"esc_fade_ms"`
		EscPollMs         int `json:"esc_poll_ms"`
		EscReadySettleMs  int `json:"esc_ready_settle_ms"`
		GearOpenMs        int `json:"gear_open_ms"`
		GearPollMs        int `json:"gear_poll_ms"`
		TabStepMs         int `json:"tab_step_ms"`
		OpenPollAttempts  int `json:"open_poll_attempts"`
		GearClickAttempts int `json:"gear_click_attempts"`
	} `json:"timings"`
	EscMenuTerms map[string][]string `json:"esc_menu_terms"`
	Tabs         []struct {
		Index    int                 `json:"index"`
		ID       string              `json:"id"`
		Keywords map[string][]string `json:"keywords"`
	} `json:"tabs"`
	MinimapLock   DropdownSettingSpec `json:"minimap_lock"`
	CombatMode    DropdownSettingSpec `json:"combat_mode"`
	CombatAssists CombatAssistsSpec   `json:"combat_assists"`
}

type CombatAssistsSpec struct {
	TabIndex    int                 `json:"tab_index"`
	ScanROI     [4]int              `json:"scan_roi"`
	ScanAnchor  contract.AnchorMode `json:"scan_anchor"`
	StateX      int                 `json:"state_x"`
	StateW      int                 `json:"state_w"`
	StateH      int                 `json:"state_h"`
	ToggleX     int                 `json:"toggle_x"`
	StateAnchor contract.AnchorMode `json:"state_anchor"`
	OffTerms    map[string][]string `json:"off_terms"`
	Items       []struct {
		ID       string              `json:"id"`
		Keywords map[string][]string `json:"keywords"`
	} `json:"items"`
}

type DropdownSettingSpec struct {
	TabIndex           int                            `json:"tab_index"`
	ValueROI           [4]int                         `json:"value_roi"`
	Anchor             contract.AnchorMode            `json:"anchor"`
	DropdownXY         [2]int                         `json:"dropdown_xy"`
	OptionViewXY       [2]int                         `json:"option_view_xy,omitempty"`
	OptionNorthXY      [2]int                         `json:"option_north_xy,omitempty"`
	OptionClassicXY    [2]int                         `json:"option_classic_xy,omitempty"`
	OptionSimplifiedXY [2]int                         `json:"option_simplified_xy,omitempty"`
	Keywords           map[string]map[string][]string `json:"keywords"`
}

type SettingsSnapshot struct {
	HasMinimap          bool
	WasNorthLocked      bool
	MinimapChanged      bool
	HasCombat           bool
	WasSimplified       bool
	AssistsWereOff      map[string]bool
	Captured            bool
	CombatChanged       bool
	CombatModeConfirmed bool
}

// SettingsGuard traverses the 9-tab circular Settings ring to enforce and optionally restore
// locked-north minimap, simplified combat mode, and Tab 7's 4 built-in combat assists.
type SettingsGuard struct {
	layout     SettingsLayout
	captureFn  func() (*image.RGBA, error)
	tapKeyFn   func(vk int) error
	clickRefFn func(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	sleepFn    func(time.Duration) error
	nowFn      func() time.Time
}

// SettingsGuardHooks 为单元测试提供可替换的截帧、按键、点击、休眠与时钟钩子。
type SettingsGuardHooks struct {
	Capture  func() (*image.RGBA, error)
	TapKey   func(vk int) error
	ClickRef func(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	Sleep    func(time.Duration) error
	Now      func() time.Time
}

// SetHooks 注入测试或仿真钩子，未设置的字段保持默认实机路径。
func (sg *SettingsGuard) SetHooks(h SettingsGuardHooks) {
	sg.captureFn = h.Capture
	sg.tapKeyFn = h.TapKey
	sg.clickRefFn = h.ClickRef
	sg.sleepFn = h.Sleep
	sg.nowFn = h.Now
}

// EscVK 返回嵌入式设置布局中的 ESC 虚拟键码。
func (sg *SettingsGuard) EscVK() int {
	return sg.layout.VK.Esc
}

func NewSettingsGuard() (*SettingsGuard, error) {
	var lay SettingsLayout
	if err := json.Unmarshal(embeddedSettingsJSON, &lay); err != nil {
		return nil, err
	}
	return &SettingsGuard{layout: lay}, nil
}

func (sg *SettingsGuard) Apply(eng *vision.Engine, bus *platform.InputBus, lockNorth, simplified bool, combatMode ...string) (SettingsSnapshot, error) {
	var snap SettingsSnapshot
	sess := eng.Session()
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 1)) * time.Millisecond
	if err := sg.OpenSettings(eng, bus); err != nil {
		return snap, err
	}
	snap.Captured = true
	tm := sg.layout.Timings
	defer sg.exitSettings(sess, bus, tm.ExitSettleMs)

	if lockNorth && sg.navigateToTab(eng, bus, sg.layout.MinimapLock.TabIndex, poll) == nil {
		img, _ := sess.Capture()
		ml := sg.layout.MinimapLock
		_, _, isLocked := eng.MatchKeywords(img, contract.RectFromArray(ml.ValueROI), ml.Anchor, ml.Keywords["lock_direction"])
		_, _, isView := eng.MatchKeywords(img, contract.RectFromArray(ml.ValueROI), ml.Anchor, ml.Keywords["lock_player_view"])
		snap.HasMinimap, snap.WasNorthLocked = isLocked || isView, isLocked
		if snap.HasMinimap && !snap.WasNorthLocked {
			snap.MinimapChanged = true
			if err := sg.selectDropdown(sess, bus, ml.DropdownXY, ml.OptionNorthXY, ml.Anchor, tm.DropdownSettleMs); err != nil {
				return snap, err
			}
		}
	}
	manageCombat := simplified || len(combatMode) > 0
	if manageCombat && sg.navigateToTab(eng, bus, sg.layout.CombatMode.TabIndex, poll) == nil {
		img, _ := sess.Capture()
		cm := sg.layout.CombatMode
		_, _, isSimp := eng.MatchKeywords(img, contract.RectFromArray(cm.ValueROI), cm.Anchor, cm.Keywords["simplified"])
		_, _, isClassic := eng.MatchKeywords(img, contract.RectFromArray(cm.ValueROI), cm.Anchor, cm.Keywords["classic"])
		snap.HasCombat, snap.WasSimplified = isSimp || isClassic, isSimp
		if snap.HasCombat && snap.WasSimplified != simplified {
			target := cm.OptionClassicXY
			if simplified {
				target = cm.OptionSimplifiedXY
			}
			snap.CombatChanged = true
			if err := sg.selectDropdown(sess, bus, cm.DropdownXY, target, cm.Anchor, tm.DropdownSettleMs); err != nil {
				return snap, err
			}
		}
		if simplified {
			snap.AssistsWereOff = sg.syncCombatAssists(eng, bus, tm.DropdownSettleMs)
		}
		snap.CombatModeConfirmed = sg.confirmCombatMode(eng, sess, simplified)
		if !snap.CombatModeConfirmed && snap.HasCombat {
			target := cm.OptionClassicXY
			if simplified {
				target = cm.OptionSimplifiedXY
			}
			snap.CombatChanged = true
			if err := sg.selectDropdown(sess, bus, cm.DropdownXY, target, cm.Anchor, tm.DropdownSettleMs); err != nil {
				return snap, err
			}
			snap.CombatModeConfirmed = sg.confirmCombatMode(eng, sess, simplified)
		}
	}
	snap.Captured = true
	if manageCombat && !snap.CombatModeConfirmed {
		return snap, contract.NewFault(contract.ErrNavigationTimeout, "未能确认游戏战斗模式已切换到目标选项")
	}
	if sess != nil && sess.Paths().UserDataDir != "" {
		store := platform.NewLocalStateStore(sess.Paths().UserDataDir)
		_, _ = store.Update(func(st *platform.LocalState) error {
			if snap.HasMinimap {
				v := lockNorth
				st.VerifiedSettings.NorthLocked = &v
			}
			if snap.HasCombat && snap.CombatModeConfirmed {
				v := simplified
				st.VerifiedSettings.SimplifiedCombat = &v
			}
			return nil
		})
	}
	return snap, nil
}

func (sg *SettingsGuard) confirmCombatMode(eng *vision.Engine, sess *platform.Session, simplified bool) bool {
	if eng == nil || sess == nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil || img == nil {
		return false
	}
	cm := sg.layout.CombatMode
	key := "classic"
	if simplified {
		key = "simplified"
	}
	_, _, ok := eng.MatchKeywords(img, contract.RectFromArray(cm.ValueROI), cm.Anchor, cm.Keywords[key])
	return ok
}

func (sg *SettingsGuard) Restore(eng *vision.Engine, bus *platform.InputBus, snap SettingsSnapshot, lockNorth, simplified bool) error {
	needMinimap := lockNorth && snap.MinimapChanged && snap.HasMinimap && !snap.WasNorthLocked
	needCombat := snap.CombatChanged || (simplified && len(snap.AssistsWereOff) > 0)
	if !snap.Captured || (!needMinimap && !needCombat) {
		return nil
	}
	sess := eng.Session()
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 1)) * time.Millisecond
	var store *platform.LocalStateStore
	if sess != nil && sess.Paths().UserDataDir != "" {
		store = platform.NewLocalStateStore(sess.Paths().UserDataDir)
	}
	if err := sg.OpenSettings(eng, bus); err != nil {
		return err
	}
	tm := sg.layout.Timings
	defer sg.exitSettings(sess, bus, tm.ExitSettleMs)

	if needMinimap {
		if err := sg.navigateToTab(eng, bus, sg.layout.MinimapLock.TabIndex, poll); err != nil {
			return err
		}
		ml := sg.layout.MinimapLock
		if err := sg.selectDropdown(sess, bus, ml.DropdownXY, ml.OptionViewXY, ml.Anchor, tm.DropdownSettleMs); err != nil {
			return err
		}
		img, err := sess.Capture()
		if err != nil {
			return err
		}
		if _, _, ok := eng.MatchKeywords(img, contract.RectFromArray(ml.ValueROI), ml.Anchor, ml.Keywords["lock_player_view"]); !ok {
			return contract.NewFault(contract.ErrNavigationTimeout, "未确认小地图设置已还原")
		}
	}
	if needCombat {
		if err := sg.navigateToTab(eng, bus, sg.layout.CombatMode.TabIndex, poll); err != nil {
			return err
		}
		if len(snap.AssistsWereOff) > 0 {
			if err := sg.restoreCombatAssists(eng, bus, snap.AssistsWereOff, tm.DropdownSettleMs); err != nil {
				return err
			}
		}
		if snap.CombatChanged {
			cm := sg.layout.CombatMode
			target := cm.OptionClassicXY
			if snap.WasSimplified {
				target = cm.OptionSimplifiedXY
			}
			if err := sg.selectDropdown(sess, bus, cm.DropdownXY, target, cm.Anchor, tm.DropdownSettleMs); err != nil {
				return err
			}
			if !sg.confirmCombatMode(eng, sess, snap.WasSimplified) {
				return contract.NewFault(contract.ErrNavigationTimeout, "未确认战斗模式已还原")
			}
		}
	}
	if store != nil {
		_, _ = store.Update(func(st *platform.LocalState) error {
			if needMinimap {
				v := snap.WasNorthLocked
				st.VerifiedSettings.NorthLocked = &v
			}
			if needCombat && snap.CombatChanged {
				v := snap.WasSimplified
				st.VerifiedSettings.SimplifiedCombat = &v
			}
			return nil
		})
	}
	return nil
}

func (sg *SettingsGuard) selectDropdown(sess *platform.Session, bus *platform.InputBus, dropXY, optXY [2]int, anchor contract.AnchorMode, settleMs int) error {
	if err := bus.ClickRef(sess, dropXY[0], dropXY[1], anchor, false); err != nil {
		return err
	}
	if err := sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond); err != nil {
		return err
	}
	if err := bus.ClickRef(sess, optXY[0], optXY[1], anchor, false); err != nil {
		return err
	}
	return sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
}

func (sg *SettingsGuard) exitSettings(sess *platform.Session, bus *platform.InputBus, settleMs int) {
	_ = bus.ClickRef(sess, sg.layout.HomeExitXY[0], sg.layout.HomeExitXY[1], sg.layout.HomeExitAnchor, true)
	_ = sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
}

// syncCombatAssists enables off assists when restoreFilter == nil, or restores previously-off assists when non-nil.
func (sg *SettingsGuard) syncCombatAssists(eng *vision.Engine, bus *platform.InputBus, settleMs int) map[string]bool {
	spec := sg.layout.CombatAssists
	if len(spec.Items) == 0 {
		return nil
	}
	sess := eng.Session()
	img, err := sess.Capture()
	if err != nil || img == nil {
		return nil
	}
	lines, err := eng.OCR(img, contract.RectFromArray(spec.ScanROI), spec.ScanAnchor, false)
	if err != nil || len(lines) == 0 {
		return nil
	}
	turnedOn := map[string]bool{}
	scaleY := sess.Viewport().ScaleY(img.Bounds().Dy())
	for _, item := range spec.Items {
		terms := eng.Locales().Terms(item.Keywords)
		for _, ln := range lines {
			if _, ok := vision.ContainsAnyNormalized(ln.Text, terms); !ok {
				continue
			}
			refY := int(float64(ln.Box.Center().Y) / scaleY)
			stROI := contract.Rect{X: spec.StateX, Y: refY - spec.StateH/2, W: spec.StateW, H: spec.StateH}
			if _, _, isOff := eng.MatchKeywords(img, stROI, spec.StateAnchor, spec.OffTerms); !isOff {
				break
			}
			turnedOn[item.ID] = true
			_ = bus.ClickRef(sess, spec.ToggleX, refY, spec.StateAnchor, false)
			_ = sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
			break
		}
	}
	return turnedOn
}

func (sg *SettingsGuard) restoreCombatAssists(eng *vision.Engine, bus *platform.InputBus, items map[string]bool, settleMs int) error {
	sess := eng.Session()
	spec := sg.layout.CombatAssists
	for _, item := range spec.Items {
		if !items[item.ID] {
			continue
		}
		img, err := sess.Capture()
		if err != nil {
			return err
		}
		lines, err := eng.OCR(img, contract.RectFromArray(spec.ScanROI), spec.ScanAnchor, false)
		if err != nil {
			return err
		}
		found := false
		for _, ln := range lines {
			if _, ok := vision.ContainsAnyNormalized(ln.Text, eng.Locales().Terms(item.Keywords)); !ok {
				continue
			}
			found = true
			scaleY := sess.Viewport().ScaleY(img.Bounds().Dy())
			y := int(float64(ln.Box.Center().Y) / scaleY)
			roi := contract.Rect{X: spec.StateX, Y: y - spec.StateH/2, W: spec.StateW, H: spec.StateH}
			if _, _, off := eng.MatchKeywords(img, roi, spec.StateAnchor, spec.OffTerms); off {
				break
			}
			if err := bus.ClickRef(sess, spec.ToggleX, y, spec.StateAnchor, false); err != nil {
				return err
			}
			if err := sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond); err != nil {
				return err
			}
			fresh, err := sess.Capture()
			if err != nil {
				return err
			}
			if _, _, off := eng.MatchKeywords(fresh, roi, spec.StateAnchor, spec.OffTerms); !off {
				return contract.NewFault(contract.ErrNavigationTimeout, "未确认战斗辅助已还原")
			}
			break
		}
		if !found {
			return contract.NewFault(contract.ErrNavigationTimeout, "未找到需要还原的战斗辅助")
		}
	}
	return nil
}
