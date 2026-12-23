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
	NeutralDismissXY      [2]int              `json:"neutral_dismiss_xy"`
	NeutralDismissAnchor  contract.AnchorMode `json:"neutral_dismiss_anchor"`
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
	OnTerms     map[string][]string `json:"on_terms"`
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
	HasMinimap      bool
	WasNorthLocked  bool
	HasCombat       bool
	WasSimplified   bool
	AssistsWereOff  map[string]bool
	Captured        bool
}

// SettingsGuard traverses the 9-tab circular Settings ring to enforce and optionally restore
// locked-north minimap and simplified combat mode.
type SettingsGuard struct {
	layout SettingsLayout
}

func NewSettingsGuard() (*SettingsGuard, error) {
	var lay SettingsLayout
	if err := json.Unmarshal(embeddedSettingsJSON, &lay); err != nil {
		return nil, err
	}
	return &SettingsGuard{layout: lay}, nil
}

func (sg *SettingsGuard) Apply(eng *vision.Engine, bus *platform.InputBus, lockNorth, simplified bool) (SettingsSnapshot, error) {
	var snap SettingsSnapshot
	sess := eng.Session()
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 250)) * time.Millisecond

	if err := sg.openSettings(eng, bus, poll); err != nil {
		return snap, err
	}
	tm := sg.layout.Timings
	defer func() {
		_ = bus.ClickRef(sess, sg.layout.HomeExitXY[0], sg.layout.HomeExitXY[1], sg.layout.HomeExitAnchor, true)
		_ = sess.SleepInterruptible(time.Duration(tm.ExitSettleMs) * time.Millisecond)
	}()

	if lockNorth {
		if err := sg.navigateToTab(eng, bus, sg.layout.MinimapLock.TabIndex, poll); err == nil {
			img, _ := sess.Capture()
			valROI := contract.RectFromArray(sg.layout.MinimapLock.ValueROI)
			_, _, isLocked := eng.MatchKeywords(img, valROI, sg.layout.MinimapLock.Anchor, sg.layout.MinimapLock.Keywords["lock_direction"])
			_, _, isView := eng.MatchKeywords(img, valROI, sg.layout.MinimapLock.Anchor, sg.layout.MinimapLock.Keywords["lock_player_view"])
			if isLocked || isView {
				snap.HasMinimap = true
				snap.WasNorthLocked = isLocked
			}
			if snap.HasMinimap && !snap.WasNorthLocked {
				_ = bus.ClickRef(sess, sg.layout.MinimapLock.DropdownXY[0], sg.layout.MinimapLock.DropdownXY[1], sg.layout.MinimapLock.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
				_ = bus.ClickRef(sess, sg.layout.MinimapLock.OptionNorthXY[0], sg.layout.MinimapLock.OptionNorthXY[1], sg.layout.MinimapLock.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
			}
		}
	}

	if simplified {
		if err := sg.navigateToTab(eng, bus, sg.layout.CombatMode.TabIndex, poll); err == nil {
			img, _ := sess.Capture()
			valROI := contract.RectFromArray(sg.layout.CombatMode.ValueROI)
			_, _, isSimp := eng.MatchKeywords(img, valROI, sg.layout.CombatMode.Anchor, sg.layout.CombatMode.Keywords["simplified"])
			_, _, isClassic := eng.MatchKeywords(img, valROI, sg.layout.CombatMode.Anchor, sg.layout.CombatMode.Keywords["classic"])
			if isSimp || isClassic {
				snap.HasCombat = true
				snap.WasSimplified = isSimp
			}
			if snap.HasCombat && !snap.WasSimplified {
				_ = bus.ClickRef(sess, sg.layout.CombatMode.DropdownXY[0], sg.layout.CombatMode.DropdownXY[1], sg.layout.CombatMode.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
				_ = bus.ClickRef(sess, sg.layout.CombatMode.OptionSimplifiedXY[0], sg.layout.CombatMode.OptionSimplifiedXY[1], sg.layout.CombatMode.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
			}
			snap.AssistsWereOff = sg.enforceCombatAssists(eng, bus, tm.DropdownSettleMs)
		}
	}
	snap.Captured = true
	return snap, nil
}

func (sg *SettingsGuard) Restore(eng *vision.Engine, bus *platform.InputBus, snap SettingsSnapshot, lockNorth, simplified bool) {
	needMinimap := lockNorth && snap.HasMinimap && !snap.WasNorthLocked
	needCombat := simplified && ((snap.HasCombat && !snap.WasSimplified) || len(snap.AssistsWereOff) > 0)
	if !snap.Captured || (!needMinimap && !needCombat) {
		return
	}
	sess := eng.Session()
	poll := time.Duration(max(sess.Config().Input.PollIntervalMs, 250)) * time.Millisecond
	if err := sg.openSettings(eng, bus, poll); err != nil {
		return
	}
	tm := sg.layout.Timings
	defer func() {
		_ = bus.ClickRef(sess, sg.layout.HomeExitXY[0], sg.layout.HomeExitXY[1], sg.layout.HomeExitAnchor, true)
		_ = sess.SleepInterruptible(time.Duration(tm.ExitSettleMs) * time.Millisecond)
	}()

	if needMinimap {
		if sg.navigateToTab(eng, bus, sg.layout.MinimapLock.TabIndex, poll) == nil {
			_ = bus.ClickRef(sess, sg.layout.MinimapLock.DropdownXY[0], sg.layout.MinimapLock.DropdownXY[1], sg.layout.MinimapLock.Anchor, false)
			_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
			_ = bus.ClickRef(sess, sg.layout.MinimapLock.OptionViewXY[0], sg.layout.MinimapLock.OptionViewXY[1], sg.layout.MinimapLock.Anchor, false)
			_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
		}
	}
	if needCombat {
		if sg.navigateToTab(eng, bus, sg.layout.CombatMode.TabIndex, poll) == nil {
			if len(snap.AssistsWereOff) > 0 {
				sg.restoreCombatAssists(eng, bus, snap.AssistsWereOff, tm.DropdownSettleMs)
			}
			if snap.HasCombat && !snap.WasSimplified {
				_ = bus.ClickRef(sess, sg.layout.CombatMode.DropdownXY[0], sg.layout.CombatMode.DropdownXY[1], sg.layout.CombatMode.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
				_ = bus.ClickRef(sess, sg.layout.CombatMode.OptionClassicXY[0], sg.layout.CombatMode.OptionClassicXY[1], sg.layout.CombatMode.Anchor, false)
				_ = sess.SleepInterruptible(time.Duration(tm.DropdownSettleMs) * time.Millisecond)
			}
		}
	}
}

func (sg *SettingsGuard) enforceCombatAssists(eng *vision.Engine, bus *platform.InputBus, settleMs int) map[string]bool {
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
			halfH := spec.StateH / 2
			stROI := contract.Rect{X: spec.StateX, Y: refY - halfH, W: spec.StateW, H: spec.StateH}
			if _, _, isOff := eng.MatchKeywords(img, stROI, spec.StateAnchor, spec.OffTerms); isOff {
				turnedOn[item.ID] = true
				_ = bus.ClickRef(sess, spec.ToggleX, refY, spec.StateAnchor, false)
				_ = sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
			}
			break
		}
	}
	return turnedOn
}

func (sg *SettingsGuard) restoreCombatAssists(eng *vision.Engine, bus *platform.InputBus, wereOff map[string]bool, settleMs int) {
	spec := sg.layout.CombatAssists
	sess := eng.Session()
	img, err := sess.Capture()
	if err != nil || img == nil {
		return
	}
	lines, err := eng.OCR(img, contract.RectFromArray(spec.ScanROI), spec.ScanAnchor, false)
	if err != nil || len(lines) == 0 {
		return
	}
	scaleY := sess.Viewport().ScaleY(img.Bounds().Dy())
	for _, item := range spec.Items {
		if !wereOff[item.ID] {
			continue
		}
		terms := eng.Locales().Terms(item.Keywords)
		for _, ln := range lines {
			if _, ok := vision.ContainsAnyNormalized(ln.Text, terms); !ok {
				continue
			}
			refY := int(float64(ln.Box.Center().Y) / scaleY)
			_ = bus.ClickRef(sess, spec.ToggleX, refY, spec.StateAnchor, false)
			_ = sess.SleepInterruptible(time.Duration(settleMs) * time.Millisecond)
			break
		}
	}
}

func (sg *SettingsGuard) detectTab(eng *vision.Engine, img *image.RGBA, roi contract.Rect) int {
	for _, t := range sg.layout.Tabs {
		if _, _, ok := eng.MatchKeywords(img, roi, sg.layout.TabHeaderAnchor, t.Keywords); ok {
			return t.Index
		}
	}
	return -1
}

func (sg *SettingsGuard) openSettings(eng *vision.Engine, bus *platform.InputBus, _ time.Duration) error {
	sess := eng.Session()
	headerROI := contract.RectFromArray(sg.layout.TabHeaderROI)
	if img, err := sess.Capture(); err == nil && sg.detectTab(eng, img, headerROI) >= 0 {
		return nil
	}
	tm := sg.layout.Timings
	inEsc := false
	sentEsc := false
	escROI := contract.RectFromArray(sg.layout.EscMenuROI)
	for attempt := range tm.OpenPollAttempts {
		if img, err := sess.Capture(); err == nil {
			if _, _, ok := eng.MatchKeywords(img, escROI, contract.AnchorCenter, sg.layout.EscMenuTerms); ok {
				inEsc = true
				break
			}
		}
		if attempt == 0 {
			if err := bus.TapKey(sess, sg.layout.VK.Esc, 0); err != nil {
				return err
			}
			sentEsc = true
			_ = sess.SleepInterruptible(time.Duration(tm.EscFadeMs) * time.Millisecond)
		} else if attempt < tm.OpenPollAttempts-1 {
			_ = sess.SleepInterruptible(time.Duration(tm.EscPollMs) * time.Millisecond)
		}
	}
	if !inEsc {
		return contract.NewFault(contract.ErrNavigationTimeout, "settings guard: ESC menu not visible")
	}
	if sentEsc {
		_ = sess.SleepInterruptible(time.Duration(tm.EscReadySettleMs) * time.Millisecond)
	}
	for attempt := range tm.GearClickAttempts {
		if err := bus.ClickRef(sess, sg.layout.EscSettingsGearXY[0], sg.layout.EscSettingsGearXY[1], sg.layout.EscSettingsGearAnchor, false); err != nil {
			return err
		}
		_ = sess.SleepInterruptible(time.Duration(tm.GearOpenMs) * time.Millisecond)
		for range 2 {
			if img, err := sess.Capture(); err == nil && sg.detectTab(eng, img, headerROI) >= 0 {
				return nil
			}
			_ = sess.SleepInterruptible(time.Duration(tm.GearPollMs) * time.Millisecond)
		}
		if attempt == 0 {
			if img, err := sess.Capture(); err == nil {
				if _, _, stillEsc := eng.MatchKeywords(img, escROI, contract.AnchorCenter, sg.layout.EscMenuTerms); stillEsc {
					_ = sess.SleepInterruptible(time.Duration(tm.GearPollMs) * time.Millisecond)
					continue
				}
			}
			break
		}
	}
	if img, err := sess.Capture(); err == nil {
		if _, _, stillEsc := eng.MatchKeywords(img, escROI, contract.AnchorCenter, sg.layout.EscMenuTerms); stillEsc {
			_ = bus.TapKey(sess, sg.layout.VK.Esc, 0)
			_ = sess.SleepInterruptible(time.Duration(tm.ExitSettleMs) * time.Millisecond)
		}
	}
	return contract.NewFault(contract.ErrNavigationTimeout, "settings guard: settings tab header not visible")
}

func (sg *SettingsGuard) navigateToTab(eng *vision.Engine, bus *platform.InputBus, targetIdx int, poll time.Duration) error {
	sess := eng.Session()
	ring := max(len(sg.layout.Tabs), sess.Config().Navigation.SettingsTabRingSize)
	headerROI := contract.RectFromArray(sg.layout.TabHeaderROI)
	misses := 0

	for range ring + 1 {
		img, err := sess.Capture()
		if err != nil {
			return err
		}
		curIdx := -1
		for _, t := range sg.layout.Tabs {
			if _, _, ok := eng.MatchKeywords(img, headerROI, sg.layout.TabHeaderAnchor, t.Keywords); ok {
				curIdx = t.Index
				break
			}
		}
		if curIdx == targetIdx {
			return nil
		}
		if curIdx < 0 {
			misses++
			if misses >= 2 {
				return contract.NewFault(contract.ErrNavigationTimeout, "settings guard: lost tab header")
			}
		} else {
			misses = 0
		}
		vk := sg.layout.VK.Next
		if curIdx >= 0 {
			fwd := (targetIdx - curIdx + ring) % ring
			bwd := (curIdx - targetIdx + ring) % ring
			if bwd < fwd {
				vk = sg.layout.VK.Prev
			}
		}
		if err := bus.TapKey(sess, vk, 0); err != nil {
			return err
		}
		if err := sess.SleepInterruptible(max(poll, time.Duration(sg.layout.Timings.TabStepMs)*time.Millisecond)); err != nil {
			return err
		}
	}
	return contract.NewFault(contract.ErrNavigationTimeout, "failed to reach target settings tab")
}
