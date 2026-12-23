package ariadne

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

func TestStateURISpotLeaseParsing(t *testing.T) {
	u := StateURI("sp://world/idle@sg_table")
	if !u.Valid() {
		t.Fatalf("expected valid StateURI: %q", u)
	}
	base, spot := u.Split()
	if base != "sp://world/idle" || spot != "sg_table" || u.Base() != base || u.Spot() != "sg_table" {
		t.Fatalf("Split() = (%q, %q), expected (sp://world/idle, sg_table)", base, spot)
	}
	if StateURI("http://example.com").Valid() {
		t.Fatal("non-sp:// URI must be invalid")
	}
}

func TestTopologyIntegrityAndWeightedDijkstraRoutes(t *testing.T) {
	topo, approach, err := DefaultTopology()
	if err != nil {
		t.Fatalf("DefaultTopology() failed: %v", err)
	}
	hasBiliNode := false
	for _, n := range topo.Nodes {
		if n.URI == "sp://boot/bilibili_login" {
			hasBiliNode = true
			break
		}
	}
	if !hasBiliNode {
		t.Fatal("expected sp://boot/bilibili_login node in embedded topology.json")
	}
	if len(approach.Skills) == 0 {
		t.Fatal("expected embedded approach_terms.json skills")
	}

	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatalf("NewRouter() failed: %v", err)
	}

	routeCases := []struct {
		name string
		from StateURI
		to   StateURI
	}{
		{"bilibili_boot_to_world", "sp://boot/bilibili_login", "sp://world/idle"},
		{"world_to_mail", "sp://world/idle", "sp://menu/mail"},
		{"mail_home_to_world", "sp://menu/mail", "sp://world/idle"},
		{"todo_to_trial_menu_tab", "sp://menu/todo", "sp://combat/trial_menu"},
		{"world_to_scarlet_gambit", "sp://world/idle", "sp://minigame/scarlet_gambit"},
		{"world_to_coffeehouse", "sp://world/idle", "sp://minigame/coffeehouse"},
	}
	for _, tc := range routeCases {
		t.Run(tc.name, func(t *testing.T) {
			edges, cost, pErr := router.PlanRoute(tc.from, tc.to)
			if pErr != nil || len(edges) == 0 || cost <= 0 {
				t.Fatalf("PlanRoute(%s -> %s) = (%d edges, cost=%.2f, err=%v)", tc.from, tc.to, len(edges), cost, pErr)
			}
		})
	}
}

func TestRouterTwoSpeedObserveBlankWorldAndRedline(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}

	black := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for i := 3; i < len(black.Pix); i += 4 {
		black.Pix[i] = 255
	}
	ocrCalls := 0
	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		ocrCalls++
		return []vision.OCRLine{{Text: "邮件", Score: 0.99, Box: r}}, nil
	})
	gotBlank, err := router.Observe(eng, black, nil)
	if err != nil || gotBlank != URIBlank || ocrCalls != 0 {
		t.Fatalf("blank frame Observe = (%q, %v), ocrCalls=%d; expected about:blank with 0 OCR calls", gotBlank, err, ocrCalls)
	}

	lit := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			lit.SetRGBA(x, y, color.RGBA{R: 220, G: 220, B: 225, A: 255})
		}
	}
	gotMail, err := router.Observe(eng, lit, []StateURI{"sp://menu/mail"})
	if err != nil || gotMail != "sp://menu/mail" {
		t.Fatalf("Observe(expected mail) = (%q, %v)", gotMail, err)
	}

	redlineEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		return []vision.OCRLine{{Text: "补充精力", Score: 0.99, Box: r}}, nil
	})
	_, redErr := router.Observe(redlineEng, lit, nil)
	if !contract.IsRedline(redErr) {
		t.Fatalf("expected stamina refill text to trigger SAFETY_REDLINE_BLOCKED, got %v", redErr)
	}
}

func TestSettingsGuardEmbeddedLayoutLoads(t *testing.T) {
	sg, err := NewSettingsGuard()
	if err != nil || sg == nil {
		t.Fatalf("NewSettingsGuard() failed: %v", err)
	}
}

func makeSolidRGBA(c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestPlanRouteMapPinUsesFastTravelNotHomeShortcut(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	edges, _, err := router.PlanRoute("sp://menu/map_pin@scarlet_gambit", URIMinigameSG)
	if err != nil || len(edges) == 0 {
		t.Fatalf("PlanRoute(map_pin@sg -> sg) failed: edges=%d err=%v", len(edges), err)
	}
	if edges[0].TriggerKind != "fast_travel" || edges[0].ToURI != "sp://world/idle@scarlet_gambit" {
		t.Fatalf("expected fast_travel to world/idle@scarlet_gambit, got %s -> %s", edges[0].TriggerKind, edges[0].ToURI)
	}

	full, _, err := router.PlanRoute(URIWorldIdle, URIMinigameSG)
	if err != nil {
		t.Fatalf("PlanRoute(world/idle -> sg) failed: %v", err)
	}
	want := []StateURI{
		URIMenuRootP1,
		URIMenuCityTrends,
		URIMenuUniversalAffairs,
		"sp://menu/map_pin@scarlet_gambit",
		"sp://world/idle@scarlet_gambit",
		URIMinigameSG,
	}
	if len(full) != len(want) {
		t.Fatalf("full route len=%d, want %d: %+v", len(full), len(want), full)
	}
	for i, w := range want {
		if full[i].ToURI != w {
			t.Fatalf("step %d ToURI=%s, want %s", i, full[i].ToURI, w)
		}
	}
}

func TestRouterGotoColdBootPollsDoNotBurnRouteSteps(t *testing.T) {
	cfg := config.Default().Navigation
	cfg.MaxRouteSteps = 4
	router, err := NewRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sceneImgs := map[string]*image.RGBA{
		"blank":        makeSolidRGBA(color.RGBA{A: 255}),
		"loading":      makeSolidRGBA(color.RGBA{R: 150, G: 150, B: 155, A: 255}),
		"login":        makeSolidRGBA(color.RGBA{R: 180, G: 180, B: 185, A: 255}),
		"monthly_card": makeSolidRGBA(color.RGBA{R: 210, G: 210, B: 215, A: 255}),
		"world":        makeSolidRGBA(color.RGBA{R: 240, G: 240, B: 245, A: 255}),
	}

	frames := make([]string, 0, 28)
	for range 12 {
		frames = append(frames, "blank")
	}
	for range 8 {
		frames = append(frames, "loading")
	}
	frames = append(frames, "login")
	for range 6 {
		frames = append(frames, "loading")
	}
	frames = append(frames, "monthly_card", "world")

	idx := -1
	cur := ""
	now := time.Unix(1000, 0)
	var refClicks, actualClicks [][2]int
	router.captureFn = func() (*image.RGBA, error) {
		idx++
		if idx >= len(frames) {
			cur = frames[len(frames)-1]
		} else {
			cur = frames[idx]
		}
		return sceneImgs[cur], nil
	}
	router.tapKeyFn = func(vk int) error {
		t.Fatalf("unexpected tapKey(%d) during cold boot on state %q", vk, cur)
		return nil
	}
	router.clickRefFn = func(x, y int, _ contract.AnchorMode, _ bool) error {
		refClicks = append(refClicks, [2]int{x, y})
		return nil
	}
	router.clickActualFn = func(x, y int, _ bool) error {
		actualClicks = append(actualClicks, [2]int{x, y})
		return nil
	}
	router.sleepFn = func(d time.Duration) error {
		now = now.Add(d)
		return nil
	}
	router.nowFn = func() time.Time { return now }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch cur {
		case "loading":
			if r.Y == 560 {
				return []vision.OCRLine{{Text: "重归白银城", Score: 0.99, Box: r}}, nil
			}
		case "login":
			if r.X == 460 && r.Y == 470 {
				return []vision.OCRLine{{Text: "CLICK TO START", Score: 0.99, Box: r}}, nil
			}
		case "monthly_card":
			if r.X == 460 && r.Y == 170 {
				return []vision.OCRLine{{Text: "点击领取", Score: 0.99, Box: contract.Rect{X: 580, Y: 590, W: 120, H: 40}}}, nil
			}
		case "world":
			if r.X == 1120 && r.Y == 665 {
				return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
			}
		}
		return nil, nil
	})

	if err := router.Goto(eng, nil, URIWorldIdle); err != nil {
		t.Fatalf("Goto(world/idle) failed during cold boot: %v", err)
	}
	if len(refClicks) != 1 || refClicks[0] != [2]int{639, 507} {
		t.Fatalf("unexpected ref clicks: %v", refClicks)
	}
	if len(actualClicks) != 1 || actualClicks[0] != [2]int{640, 610} {
		t.Fatalf("unexpected actual clicks: %v", actualClicks)
	}
}

func TestRouterGotoUniversalAffairsMissedClickNeverTriggersHomeShortcut(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	sceneImgs := map[string]*image.RGBA{
		"trends":  makeSolidRGBA(color.RGBA{R: 130, G: 130, B: 135, A: 255}),
		"affairs": makeSolidRGBA(color.RGBA{R: 155, G: 155, B: 160, A: 255}),
		"map_pin": makeSolidRGBA(color.RGBA{R: 180, G: 180, B: 185, A: 255}),
		"loading": makeSolidRGBA(color.RGBA{R: 205, G: 205, B: 210, A: 255}),
		"world":   makeSolidRGBA(color.RGBA{R: 225, G: 225, B: 230, A: 255}),
		"sg":      makeSolidRGBA(color.RGBA{R: 245, G: 245, B: 250, A: 255}),
	}
	frames := []string{"trends", "affairs", "affairs", "map_pin", "loading", "world", "sg"}
	idx := -1
	cur := ""
	now := time.Unix(2000, 0)
	var refClicks, actualClicks [][2]int
	var approached []string

	router.captureFn = func() (*image.RGBA, error) {
		idx++
		if idx >= len(frames) {
			cur = frames[len(frames)-1]
		} else {
			cur = frames[idx]
		}
		return sceneImgs[cur], nil
	}
	router.clickRefFn = func(x, y int, _ contract.AnchorMode, _ bool) error {
		refClicks = append(refClicks, [2]int{x, y})
		return nil
	}
	router.clickActualFn = func(x, y int, _ bool) error {
		actualClicks = append(actualClicks, [2]int{x, y})
		return nil
	}
	router.sleepFn = func(d time.Duration) error {
		now = now.Add(d)
		return nil
	}
	router.nowFn = func() time.Time { return now }
	router.WithApproachFunc(func(skill string) error {
		approached = append(approached, skill)
		return nil
	})

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch cur {
		case "trends":
			if r.X == 50 && r.Y == 15 {
				return []vision.OCRLine{{Text: "城中动向", Score: 0.99, Box: r}}, nil
			}
		case "affairs":
			if r.X == 50 && r.Y == 15 {
				return []vision.OCRLine{{Text: "万能事务", Score: 0.99, Box: r}}, nil
			}
			if r.Y == 460 {
				return []vision.OCRLine{{Text: "红藤秘弈", Score: 0.99, Box: contract.Rect{X: 493, Y: 512, W: 64, H: 18}}}, nil
			}
		case "map_pin":
			if r.X == 960 && r.Y == 620 {
				return []vision.OCRLine{{Text: "快速移动", Score: 0.99, Box: contract.Rect{X: 1010, Y: 625, W: 140, H: 60}}}, nil
			}
		case "loading":
			if r.Y == 560 {
				return []vision.OCRLine{{Text: "重归白银城", Score: 0.99, Box: r}}, nil
			}
		case "world":
			if r.X == 1120 && r.Y == 665 {
				return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
			}
		case "sg":
			if r.X == 40 && r.Y == 15 {
				return []vision.OCRLine{{Text: "红藤秘弈", Score: 0.99, Box: r}}, nil
			}
		}
		return nil, nil
	})

	if err := router.Goto(eng, nil, URIMinigameSG); err != nil {
		t.Fatalf("Goto(scarlet_gambit) failed: %v", err)
	}
	for _, pt := range refClicks {
		if pt == [2]int{1179, 42} {
			t.Fatalf("unexpected home_shortcut click during Scarlet Gambit navigation: %v", refClicks)
		}
	}
	if len(refClicks) != 1 || refClicks[0] != [2]int{639, 267} {
		t.Fatalf("expected single ref click on 万能事务 (639,267), got %v", refClicks)
	}
	wantActual := [][2]int{{525, 411}, {525, 411}, {1080, 655}}
	if len(actualClicks) != len(wantActual) {
		t.Fatalf("actualClicks=%v, want %v", actualClicks, wantActual)
	}
	for i, w := range wantActual {
		if actualClicks[i] != w {
			t.Fatalf("actualClicks[%d]=%v, want %v", i, actualClicks[i], w)
		}
	}
	if len(approached) != 1 || approached[0] != "scarlet_gambit_entry" {
		t.Fatalf("approached=%v, want [scarlet_gambit_entry]", approached)
	}
}
