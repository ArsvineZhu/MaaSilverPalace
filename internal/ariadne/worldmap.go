package ariadne

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type MapAction string

const (
	MapActionFastTravel MapAction = "fast_travel"
	MapActionGoto       MapAction = "goto"
	MapActionTrack      MapAction = "track"
)

type DrawerBtnSpec struct {
	ROI      [4]int              `json:"roi"`
	XY       [2]int              `json:"xy"`
	Keywords map[string][]string `json:"keywords"`
}

type WorldMapLayout struct {
	HeaderROI      [4]int                      `json:"header_roi"`
	HeaderAnchor   contract.AnchorMode         `json:"header_anchor"`
	HeaderKeywords map[string][]string         `json:"header_keywords"`
	SafeClickRect  [4]int                      `json:"safe_click_rect"`
	ScanRect       [4]int                      `json:"scan_rect"`
	PanCenterXY    [2]int                      `json:"pan_center_xy"`
	PanTerrainROI  [4]int                      `json:"pan_terrain_roi"`
	EmptyDismissXY [2]int                      `json:"empty_dismiss_xy"`
	FloorBtnROI    [4]int                      `json:"floor_btn_roi"`
	FloorBtnXY     [2]int                      `json:"floor_btn_xy"`
	FloorKeywords  map[string][]string         `json:"floor_keywords"`
	DisambigROI    [4]int                      `json:"disambig_roi"`
	DrawerTitleROI [4]int                      `json:"drawer_title_roi"`
	Buttons        map[MapAction]DrawerBtnSpec `json:"buttons"`
	WheelTickDelta int                         `json:"wheel_tick_delta"`
	PanDurMs       int                         `json:"pan_dur_ms"`
	PanSettleMs    int                         `json:"pan_settle_ms"`
	ClickSettleMs  int                         `json:"click_settle_ms"`
	OpenSettleMs   int                         `json:"open_settle_ms"`
	MinFlowPx      float64                     `json:"min_flow_px"`
	MaxFlowShiftPx int                         `json:"max_flow_shift_px"`
	MaxAttempts    int                         `json:"max_attempts"`
	SpiralDirs     [][2]int                    `json:"spiral_dirs"`
}

type MapTarget struct {
	PinKeywords map[string][]string
	PinTemplate string
	Action      MapAction
	ResetZoom   bool
	ZoomInTicks int
	ToggleFloor bool
}

// WorldMap controls the live M World Map: zoom reset, optical-flow PanBy, safe-zone pin recentering,
// overlapping pin disambiguation (sp://map/disambig), right-drawer fast_travel/goto/track, and wrong-pin recovery.
type WorldMap struct {
	eng           *vision.Engine
	bus           *platform.InputBus
	cfg           config.NavigationConfig
	layout        WorldMapLayout
	captureFn     func() (*image.RGBA, error)
	clickRefFn    func(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	clickActualFn func(x, y int, allowRedline bool) error
	tapKeyFn      func(vk int) error
	wheelFn       func(delta int) error
	dragFn        func(x1, y1, x2, y2 int) error
	sleepFn       func(time.Duration) error
}

func NewWorldMap(eng *vision.Engine, bus *platform.InputBus, cfg config.NavigationConfig) *WorldMap {
	return &WorldMap{eng: eng, bus: bus, cfg: cfg, layout: DefaultWorldMapLayout()}
}

func (wm *WorldMap) TeleportTo(sess *platform.Session, target MapTarget) error {
	if target.Action == "" {
		target.Action = MapActionFastTravel
	}
	if err := wm.ensureMapOpen(sess); err != nil {
		return err
	}
	settle := time.Duration(wm.layout.ClickSettleMs) * time.Millisecond
	if target.ResetZoom {
		for range max(wm.cfg.MapZoomResetTicks, 1) {
			if err := wm.wheel(sess, -wm.layout.WheelTickDelta); err != nil {
				return err
			}
		}
		for range max(target.ZoomInTicks, 0) {
			_ = wm.wheel(sess, wm.layout.WheelTickDelta)
		}
		_ = wm.sleep(sess, settle)
	}
	if target.ToggleFloor {
		if img, err := wm.capture(sess); err == nil {
			if _, _, ok := wm.eng.MatchKeywords(img, contract.RectFromArray(wm.layout.FloorBtnROI), contract.AnchorLeft, wm.layout.FloorKeywords); ok {
				_ = wm.clickRef(sess, wm.layout.FloorBtnXY[0], wm.layout.FloorBtnXY[1], contract.AnchorLeft, false)
				_ = wm.sleep(sess, settle)
			}
		}
	}
	var tpl *vision.GrayTemplate
	if target.PinTemplate != "" && wm.eng != nil {
		tpl, _ = wm.eng.LoadTemplate(target.PinTemplate, 0)
	}
	for attempt := range max(wm.layout.MaxAttempts, 1) {
		img, err := wm.capture(sess)
		if err != nil {
			return err
		}
		pt, found := wm.findPin(img, target, tpl)
		if !found {
			if attempt < len(wm.layout.SpiralDirs) {
				d := wm.layout.SpiralDirs[attempt]
				_, _, _ = wm.PanBy(sess, d[0]*wm.cfg.MapPanStepPx, d[1]*wm.cfg.MapPanStepPx)
				continue
			}
			return contract.NewFault(contract.ErrNavigationStuck, "world map target pin not found")
		}
		if !contract.RectFromArray(wm.layout.SafeClickRect).Contains(pt.X, pt.Y) {
			_, _, _ = wm.PanBy(sess, wm.layout.PanCenterXY[0]-pt.X, wm.layout.PanCenterXY[1]-pt.Y)
			if refreshed, cErr := wm.capture(sess); cErr == nil {
				if pt2, ok2 := wm.findPin(refreshed, target, tpl); ok2 {
					pt = pt2
				}
			}
		}
		if err := wm.clickActual(sess, pt.X, pt.Y, false); err != nil {
			return err
		}
		_ = wm.sleep(sess, settle)
		if done, err := wm.resolvePostClick(sess, target, settle); done || err != nil {
			return err
		}
	}
	return contract.NewFault(contract.ErrNavigationStuck, "world map teleport exhausted retries")
}

// PanBy drags map terrain and verifies actual shift via vision.EstimateShift2D (detects map boundaries).
func (wm *WorldMap) PanBy(sess *platform.Session, dx, dy int) (float64, float64, bool) {
	before, err := wm.capture(sess)
	if err != nil {
		return 0, 0, false
	}
	cx, cy := wm.layout.PanCenterXY[0], wm.layout.PanCenterXY[1]
	if wm.dragFn != nil {
		err = wm.dragFn(cx, cy, cx+dx, cy+dy)
	} else {
		err = wm.bus.DragRef(sess, cx, cy, cx+dx, cy+dy, contract.AnchorCenter, time.Duration(wm.layout.PanDurMs)*time.Millisecond, wm.layout.PanSettleMs, false)
	}
	after, aErr := wm.capture(sess)
	if err != nil || aErr != nil {
		return 0, 0, false
	}
	adx, ady, conf := vision.EstimateShift2D(before, after, contract.RectFromArray(wm.layout.PanTerrainROI), wm.layout.MaxFlowShiftPx)
	return adx, ady, conf >= wm.cfg.MapPanMinFlowConf && math.Hypot(adx, ady) >= wm.layout.MinFlowPx
}

func (wm *WorldMap) ensureMapOpen(sess *platform.Session) error {
	img, err := wm.capture(sess)
	if err != nil {
		return err
	}
	if _, _, ok := wm.eng.MatchKeywords(img, contract.RectFromArray(wm.layout.HeaderROI), wm.layout.HeaderAnchor, wm.layout.HeaderKeywords); ok {
		return nil
	}
	if wm.tapKeyFn != nil {
		err = wm.tapKeyFn(platform.VKM)
	} else {
		err = wm.bus.TapKey(sess, platform.VKM, 0)
	}
	if err != nil {
		return err
	}
	return wm.sleep(sess, time.Duration(wm.layout.OpenSettleMs)*time.Millisecond)
}

func (wm *WorldMap) findPin(img *image.RGBA, target MapTarget, tpl *vision.GrayTemplate) (contract.Point, bool) {
	scan := contract.RectFromArray(wm.layout.ScanRect)
	if len(target.PinKeywords) > 0 {
		if ln, _, ok := wm.eng.MatchKeywords(img, scan, contract.AnchorCenter, target.PinKeywords); ok && !ln.Box.Empty() {
			return ln.Box.Center(), true
		}
	}
	if tpl != nil && tpl.Valid {
		if res := vision.MatchTemplateNCC(img, scan, tpl, wm.cfg.MapPanMinFlowConf, nil, 1); res.Hit {
			return res.Center, true
		}
	}
	return contract.Point{}, false
}

func (wm *WorldMap) resolvePostClick(sess *platform.Session, target MapTarget, settle time.Duration) (bool, error) {
	img, err := wm.capture(sess)
	if err != nil {
		return false, err
	}
	if len(target.PinKeywords) > 0 {
		titleROI := contract.RectFromArray(wm.layout.DrawerTitleROI)
		if _, _, matchTitle := wm.eng.MatchKeywords(img, titleROI, contract.AnchorRight, target.PinKeywords); !matchTitle {
			if ln, _, ok := wm.eng.MatchKeywords(img, contract.RectFromArray(wm.layout.DisambigROI), contract.AnchorCenter, target.PinKeywords); ok && !ln.Box.Empty() {
				if err = wm.clickActual(sess, ln.Box.Center().X, ln.Box.Center().Y, false); err != nil {
					return false, err
				}
				_ = wm.sleep(sess, settle)
				if img, err = wm.capture(sess); err != nil {
					return false, err
				}
				_, _, matchTitle = wm.eng.MatchKeywords(img, titleROI, contract.AnchorRight, target.PinKeywords)
			}
			if !matchTitle {
				_ = wm.clickRef(sess, wm.layout.EmptyDismissXY[0], wm.layout.EmptyDismissXY[1], contract.AnchorCenter, false)
				return false, wm.sleep(sess, settle)
			}
		}
	}
	if btn, ok := wm.layout.Buttons[target.Action]; ok {
		if _, _, hit := wm.eng.MatchKeywords(img, contract.RectFromArray(btn.ROI), contract.AnchorRight, btn.Keywords); hit {
			return true, wm.clickRef(sess, btn.XY[0], btn.XY[1], contract.AnchorRight, false)
		}
	}
	return false, fmt.Errorf("world map drawer action %q unavailable", target.Action)
}

func (wm *WorldMap) capture(s *platform.Session) (*image.RGBA, error) {
	if wm.captureFn != nil {
		return wm.captureFn()
	}
	return s.Capture()
}
func (wm *WorldMap) clickRef(s *platform.Session, x, y int, a contract.AnchorMode, red bool) error {
	if wm.clickRefFn != nil {
		return wm.clickRefFn(x, y, a, red)
	}
	return wm.bus.ClickRef(s, x, y, a, red)
}
func (wm *WorldMap) clickActual(s *platform.Session, x, y int, red bool) error {
	if wm.clickActualFn != nil {
		return wm.clickActualFn(x, y, red)
	}
	return s.ClickActual(x, y, red)
}
func (wm *WorldMap) wheel(s *platform.Session, d int) error {
	if wm.wheelFn != nil {
		return wm.wheelFn(d)
	}
	return wm.bus.MouseWheel(s, d)
}
func (wm *WorldMap) sleep(s *platform.Session, d time.Duration) error {
	if wm.sleepFn != nil {
		return wm.sleepFn(d)
	}
	return s.SleepInterruptible(d)
}
