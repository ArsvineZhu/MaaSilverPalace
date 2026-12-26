package ariadne

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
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
		{"hilbert_settlement_to_world", URIMinigameHilbertSettlement, URIWorldIdle},
		{"hilbert_defeat_to_world", URIMinigameHilbertDefeat, URIWorldIdle},
		{"hilbert_exit_confirm_to_world", URIMinigameHilbertExitConf, URIWorldIdle},
		{"hilbert_pause_to_world", URIMinigameHilbertPause, URIWorldIdle},
		{"hilbert_tier_to_world", URIMinigameHilbertTierSelect, URIWorldIdle},
		{"hilbert_lobby_to_world", URIMinigameHilbertLobby, URIWorldIdle},
		{"coffeehouse_settlement_to_world", URIMinigameCoffeeSettlement, URIWorldIdle},
		{"bounties_poster_wall_to_world", URIMenuBountiesPosterWall, URIWorldIdle},
		{"combat_victory_to_world", URICombatVictory, URIWorldIdle},
		{"combat_claim_modal_to_world", URICombatClaimModal, URIWorldIdle},
		{"sg_level_select_to_world", URIMinigameSGLevelSelect, URIWorldIdle},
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
		return []vision.OCRLine{{Text: "哲人石 充值", Score: 0.99, Box: r}}, nil
	})
	_, redErr := router.Observe(redlineEng, lit, nil)
	if !contract.IsRedline(redErr) {
		t.Fatalf("expected payment redline text to trigger SAFETY_REDLINE_BLOCKED, got %v", redErr)
	}

	refillEng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		return []vision.OCRLine{{Text: "空闲行程补充 选择空闲行程补充方式", Score: 0.99, Box: r}}, nil
	})
	gotRefill, refillErr := router.Observe(refillEng, lit, nil)
	if refillErr != nil || gotRefill != URIOverlayRefillModal {
		t.Fatalf("expected refill modal to be non-fatal overlay %q, got (%q, %v)", URIOverlayRefillModal, gotRefill, refillErr)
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

func TestClassifier_DistinguishesUnknownFromBlank(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, _ contract.Rect, _ bool) ([]vision.OCRLine, error) {
		return nil, nil
	})
	dark := makeSolidRGBA(color.RGBA{A: 255})
	bright := makeSolidRGBA(color.RGBA{R: 210, G: 210, B: 215, A: 255})

	rDark, err := router.ObserveScored(eng, dark, nil)
	if err != nil || rDark.URI != URIBlank {
		t.Fatalf("dark frame ObserveScored = (%+v, %v), want about:blank", rDark, err)
	}
	rBright, err := router.ObserveScored(eng, bright, nil)
	if err != nil || rBright.URI != URIUnknown {
		t.Fatalf("bright unrecognized frame ObserveScored = (%+v, %v), want sp://unknown", rBright, err)
	}
}

func TestRouter_RespectsSplashTTLBeforeUnwind(t *testing.T) {
	cfg := config.Default().Navigation
	cfg.PollIntervalMs = 500
	router, err := NewRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Review Focus #1: menu/root/p1 -> menu/estate displays a bright ~6.5s 3D splash (splash_ttl_ms=9000)
	// before "城市地产" renders. Router must NOT fire unwind ESC/clicks during the splash window.
	p1Img := makeSolidRGBA(color.RGBA{R: 180, G: 180, B: 185, A: 255})
	splashImg := makeSolidRGBA(color.RGBA{R: 230, G: 230, B: 235, A: 255})
	estateImg := makeSolidRGBA(color.RGBA{R: 200, G: 200, B: 205, A: 255})

	frames := []string{"p1", "splash", "splash", "splash", "splash", "splash", "estate"}
	idx := -1
	cur := ""
	now := time.Unix(5000, 0)
	escTapped := 0
	var clicks [][2]int
	router.captureFn = func() (*image.RGBA, error) {
		idx++
		if idx >= len(frames) {
			cur = frames[len(frames)-1]
		} else {
			cur = frames[idx]
		}
		switch cur {
		case "p1":
			return p1Img, nil
		case "splash":
			return splashImg, nil
		default:
			return estateImg, nil
		}
	}
	router.clickRefFn = func(x, y int, _ contract.AnchorMode, _ bool) error {
		clicks = append(clicks, [2]int{x, y})
		return nil
	}
	router.tapKeyFn = func(_ int) error {
		escTapped++
		return nil
	}
	router.sleepFn = func(d time.Duration) error { now = now.Add(d); return nil }
	router.nowFn = func() time.Time { return now }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		switch cur {
		case "p1":
			if r.Y == 295 {
				return []vision.OCRLine{{Text: "城中大事", Score: 0.99, Box: r}}, nil
			}
		case "estate":
			if r.Y == 15 || r.Y == 18 {
				return []vision.OCRLine{{Text: "城市地产", Score: 0.99, Box: r}}, nil
			}
		}
		return nil, nil
	})

	if err := router.Goto(eng, nil, URIMenuEstate); err != nil {
		t.Fatalf("Goto(estate) aborted during bright splash: %v", err)
	}
	if escTapped != 0 {
		t.Fatalf("expected 0 ESC taps during 3D splash settle, got %d", escTapped)
	}
	if len(clicks) != 1 {
		t.Fatalf("expected single click to enter estate without premature unwind clicks, got %v", clicks)
	}
}

func TestRouter_ChromeClassesAndArenaExitAndSiblingRoute(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}

	// Review Focus #2a: Class B ESC-trap (sp://menu/bounties) MUST NOT emit esc_pop to parent.
	bountyEdges, _, err := router.PlanRoute(URIMenuBounties, URIMenuRootP2)
	if err != nil || len(bountyEdges) == 0 {
		t.Fatalf("PlanRoute(bounties -> p2) failed: %v", err)
	}
	if bountyEdges[0].TriggerKind == "esc_pop" || bountyEdges[0].TriggerKind == "key" {
		t.Fatalf("Class B ESC-trap sp://menu/bounties must not use ESC exit, got %+v", bountyEdges[0])
	}

	// Review Focus #2b: Class C No-Home (sp://menu/newspaper, sp://menu/exploration) MUST NOT use home_shortcut (1179,42).
	for _, u := range []StateURI{URIMenuNewspaper, URIMenuExploration} {
		for _, e := range router.outEdges[u] {
			if e.TriggerKind == "home_shortcut" {
				t.Fatalf("Class C No-Home %s must not have home_shortcut edge: %+v", u, e)
			}
		}
	}

	// Real 2-step combat arena exit: arena -> ESC -> combat/pause -> combat/exit_confirm -> world/idle.
	arenaPath, _, err := router.PlanRoute(URICombatArena, URIWorldIdle)
	if err != nil || len(arenaPath) != 3 {
		t.Fatalf("PlanRoute(combat/arena -> world/idle) = (%d edges, err=%v), want 3-step pause exit", len(arenaPath), err)
	}
	if arenaPath[0].ToURI != URICombatPause || arenaPath[1].ToURI != URICombatExitConfirm || arenaPath[2].ToURI != URIWorldIdle {
		t.Fatalf("unexpected arena exit chain: %+v", arenaPath)
	}

	// Sibling 2D route (mail -> estate) must route via menu/root/p1 (cost 2.0) instead of world/idle (cost >= 4.5).
	sibPath, _, err := router.PlanRoute(URIMenuMail, URIMenuEstate)
	if err != nil || len(sibPath) != 2 || sibPath[0].ToURI != URIMenuRootP1 || sibPath[1].ToURI != URIMenuEstate {
		t.Fatalf("expected 2D sibling route mail -> p1 -> estate, got %+v (err=%v)", sibPath, err)
	}
}

func TestRouter_EdgeBanAndRetryLimit(t *testing.T) {
	cfg := config.Default().Navigation
	cfg.EdgeRetryLimit = 2
	cfg.MaxRouteSteps = 10
	router, err := NewRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Mail -> world/idle has 2 routes: esc_pop -> p1 -> world (cost 2.0) vs home_shortcut -> world (cost 2.5).
	// If ESC fails twice (stuck on mail), router must ban esc_pop and replan via home_shortcut!
	mailImg := makeSolidRGBA(color.RGBA{R: 185, G: 185, B: 190, A: 255})
	worldImg := makeSolidRGBA(color.RGBA{R: 235, G: 235, B: 240, A: 255})
	onWorld := false
	escCount := 0
	homeClicks := 0

	router.captureFn = func() (*image.RGBA, error) {
		if onWorld {
			return worldImg, nil
		}
		return mailImg, nil
	}
	router.tapKeyFn = func(_ int) error {
		escCount++
		return nil // ESC ignored/missed!
	}
	router.clickRefFn = func(x, y int, _ contract.AnchorMode, _ bool) error {
		if x == 1179 && y == 42 {
			homeClicks++
			onWorld = true
		}
		return nil
	}
	router.sleepFn = func(_ time.Duration) error { return nil }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if onWorld && r.X >= 1100 {
			return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
		}
		if !onWorld && r.Y <= 20 {
			return []vision.OCRLine{{Text: "邮件", Score: 0.99, Box: r}}, nil
		}
		return nil, nil
	})

	if err := router.Goto(eng, nil, URIWorldIdle); err != nil {
		t.Fatalf("expected edge-ban fallback to home_shortcut, got err=%v", err)
	}
	if escCount != 2 || homeClicks != 1 {
		t.Fatalf("expected 2 ESC retries then 1 home_shortcut click, got esc=%d home=%d", escCount, homeClicks)
	}
}

func TestRouter_ScarletGambitStraightWalkMode(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	sk, ok := router.approach.Skills["scarlet_gambit_entry"]
	if !ok || sk.Mode != "straight_walk" || sk.StepMs < 500 || sk.StepMs > 650 {
		t.Fatalf("scarlet_gambit_entry config unexpected: ok=%v spec=%+v", ok, sk)
	}

	step := 0
	var walkDurs []time.Duration
	var fTaps int
	router.captureFn = func() (*image.RGBA, error) {
		v := uint8(200 + step*7)
		img := makeSolidRGBA(color.RGBA{R: v, G: v, B: v + 5, A: 255})
		// Paint bright offscreen diamond on the right edge (x=1104, y=348) to ensure straight_walk ignores it completely.
		for y := 342; y <= 354; y++ {
			for x := 1098; x <= 1110; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 245, G: 250, B: 255, A: 255})
			}
		}
		return img, nil
	}
	router.holdMoveFn = func(vk int, dur time.Duration) error {
		if vk != platform.VKW {
			t.Fatalf("expected W key hold in straight_walk, got vk=%d", vk)
		}
		walkDurs = append(walkDurs, dur)
		step++
		return nil
	}
	router.tapKeyFn = func(vk int) error {
		if vk == platform.VKF {
			fTaps++
		}
		return nil
	}
	router.sleepFn = func(_ time.Duration) error { return nil }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r.X == 1120 && r.Y == 665 {
			return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
		}
		if step >= 2 && r == (contract.Rect{X: 580, Y: 320, W: 260, H: 90}) {
			return []vision.OCRLine{{Text: "红藤秘弈", Score: 0.99, Box: contract.Rect{X: 670, Y: 350, W: 70, H: 24}}}, nil
		}
		return nil, nil
	})

	reached, err := router.executeApproachEdge(eng, nil, TriggerParam{Skill: "scarlet_gambit_entry", InteractKey: "F"})
	if err != nil || !reached {
		t.Fatalf("executeApproachEdge straight_walk = (%v, %v), want (true, nil)", reached, err)
	}
	if len(walkDurs) != 2 || fTaps != 1 {
		t.Fatalf("expected 2 straight W steps + 1 F tap, got walks=%v fTaps=%d", walkDurs, fTaps)
	}
	for _, d := range walkDurs {
		if d < 500*time.Millisecond || d > 650*time.Millisecond {
			t.Fatalf("walk duration %v outside [500ms, 650ms]", d)
		}
	}
}

func TestRouter_ScarletGambitStraightWalk_InterferenceRecovery(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	step := 0
	var moves []int
	var turns []float64
	var fTaps int

	router.captureFn = func() (*image.RGBA, error) {
		v := uint8(190 + step*9)
		return makeSolidRGBA(color.RGBA{R: v, G: v, B: v + 3, A: 255}), nil
	}
	router.holdMoveFn = func(vk int, _ time.Duration) error {
		moves = append(moves, vk)
		if vk == platform.VKW {
			step++
		}
		return nil
	}
	router.turnCameraFn = func(deg float64) error {
		turns = append(turns, deg)
		return nil
	}
	router.tapKeyFn = func(vk int) error {
		if vk == platform.VKF {
			fTaps++
		}
		return nil
	}
	router.sleepFn = func(_ time.Duration) error { return nil }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r.X == 1120 && r.Y == 665 {
			return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
		}
		// Step 1: simulated camera nudge pushes floating marker to x=830 inside [360,70,560,260].
		if step == 1 && r == (contract.Rect{X: 360, Y: 70, W: 560, H: 260}) {
			return []vision.OCRLine{{Text: "红藤秘弈", Score: 0.99, Box: contract.Rect{X: 800, Y: 180, W: 60, H: 24}}}, nil
		}
		// Step 3 (after lateral sidestep bypasses NPC/chair): [F] prompt hits!
		if step >= 3 && r == (contract.Rect{X: 580, Y: 320, W: 260, H: 90}) {
			return []vision.OCRLine{{Text: "红藤秘弈", Score: 0.99, Box: contract.Rect{X: 670, Y: 350, W: 70, H: 24}}}, nil
		}
		return nil, nil
	})

	reached, err := router.executeApproachEdge(eng, nil, TriggerParam{Skill: "scarlet_gambit_entry", InteractKey: "F"})
	if err != nil || !reached {
		t.Fatalf("interference straight_walk failed: (%v, %v)", reached, err)
	}
	if len(turns) == 0 || math.Abs(turns[0]) > 35.0 {
		t.Fatalf("expected gentle bounded turn <=35 deg toward off-center table marker, got %v", turns)
	}
	hasSidestep := false
	for _, vk := range moves {
		if vk == platform.VKA || vk == platform.VKD {
			hasSidestep = true
			break
		}
	}
	if !hasSidestep || fTaps != 1 {
		t.Fatalf("expected obstacle sidestep + 1 F tap, moves=%v fTaps=%d", moves, fTaps)
	}
}

func TestRouter_CoffeehouseStraightWalkMode(t *testing.T) {
	router, err := NewRouter(config.Default().Navigation)
	if err != nil {
		t.Fatal(err)
	}
	sk, ok := router.approach.Skills["coffeehouse_entry"]
	if !ok || sk.Mode != "straight_walk" || sk.StepMs != 500 || sk.InteractROI == nil || *sk.InteractROI != [4]int{660, 345, 160, 60} {
		t.Fatalf("coffeehouse_entry config unexpected: ok=%v spec=%+v", ok, sk)
	}

	step := 0
	var walkDurs []time.Duration
	var turns []float64
	var fTaps int
	router.captureFn = func() (*image.RGBA, error) {
		v := uint8(180 + step*7)
		return makeSolidRGBA(color.RGBA{R: v, G: v, B: v + 5, A: 255}), nil
	}
	router.holdMoveFn = func(vk int, dur time.Duration) error {
		if vk != platform.VKW {
			t.Fatalf("expected straight W walk, got vk=%d", vk)
		}
		walkDurs = append(walkDurs, dur)
		step++
		return nil
	}
	router.turnCameraFn = func(deg float64) error {
		turns = append(turns, deg)
		return nil
	}
	router.tapKeyFn = func(vk int) error {
		if vk == platform.VKF {
			fTaps++
		}
		return nil
	}
	router.sleepFn = func(_ time.Duration) error { return nil }

	eng := vision.NewEngineWithOCR(nil, contract.LocaleZHCN, func(_ *image.RGBA, r contract.Rect, _ bool) ([]vision.OCRLine, error) {
		if r.X == 1120 && r.Y == 665 {
			return []vision.OCRLine{{Text: "功能轮盘", Score: 0.99, Box: r}}, nil
		}
		// 实机传送落地时悬浮标位于 [514, 315, 91, 28]（dx=-81px 处于死区内，不应转视角且不误触右侧 [F] 提示）。
		if r == (contract.Rect{X: 320, Y: 120, W: 640, H: 240}) {
			return []vision.OCRLine{{Text: "咖啡工坊", Score: 0.99, Box: contract.Rect{X: 514, Y: 315, W: 91, H: 28}}}, nil
		}
		if step >= 2 && r == (contract.Rect{X: 660, Y: 345, W: 160, H: 60}) {
			return []vision.OCRLine{{Text: "咖啡工坊", Score: 0.99, Box: contract.Rect{X: 685, Y: 360, W: 70, H: 24}}}, nil
		}
		return nil, nil
	})

	reached, err := router.executeApproachEdge(eng, nil, TriggerParam{Skill: "coffeehouse_entry", InteractKey: "F"})
	if err != nil || !reached {
		t.Fatalf("coffeehouse straight_walk = (%v, %v), want (true, nil)", reached, err)
	}
	if len(turns) != 0 || len(walkDurs) != 2 || fTaps != 1 {
		t.Fatalf("expected 0 camera turns + 2 W steps + 1 F tap, got turns=%v walks=%v fTaps=%d", turns, walkDurs, fTaps)
	}
}
