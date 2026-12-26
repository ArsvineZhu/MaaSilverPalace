package coffeehouse

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func TestLoadCoffeehouseLayoutAndStateClassification(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatalf("LoadLayout(%s) failed: %v", dataDir, err)
	}
	if lay.Lobby.StageCount != 7 || len(lay.Lobby.Points) == 0 {
		t.Fatalf("expected 7 coffeehouse stages and lobby points, got count=%d", lay.Lobby.StageCount)
	}

	// Synthesize a 720p Settlement frame (gold claim button + dark skip button).
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 30, G: 30, B: 30, A: 255})
		}
	}
	fillROI := func(arr [4]int, c color.RGBA) {
		for y := arr[1]; y < arr[1]+arr[3]; y++ {
			for x := arr[0]; x < arr[0]+arr[2]; x++ {
				frame.SetRGBA(x, y, c)
			}
		}
	}
	fillROI(lay.Match.SettlementDetector.GoldClaimROI, color.RGBA{R: 225, G: 195, B: 140, A: 255})
	fillROI(lay.Match.SettlementDetector.SkipBtnROI, color.RGBA{R: 25, G: 25, B: 28, A: 255})
	if st := ClassifyState(frame, lay); st != StateSettlementReward {
		t.Fatalf("ClassifyState(settlement frame) = %q, want %q", st, StateSettlementReward)
	}
	// Small warm speck inside gold_claim_roi must NOT false-trigger settlement.
	speck := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			speck.SetRGBA(x, y, color.RGBA{R: 28, G: 24, B: 22, A: 255})
		}
	}
	gr := lay.Match.SettlementDetector.GoldClaimROI
	fillROI2 := func(x, y, w, h int, c color.RGBA) {
		for yy := y; yy < y+h; yy++ {
			for xx := x; xx < x+w; xx++ {
				speck.SetRGBA(xx, yy, c)
			}
		}
	}
	fillROI2(gr[0], gr[1], 12, 10, color.RGBA{R: 230, G: 200, B: 140, A: 255})
	if st := ClassifyState(speck, lay); st == StateSettlementReward {
		t.Fatalf("warm speck must NOT classify as StateSettlementReward")
	}
}

func TestTileClickPlanningAndHeatFoamQTEPhysics(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// Unselected matching tile -> DecisionClickTile; already selected -> DecisionServeNext.
	tiles := []TileObservation{
		{Index: 0, Center: contract.Point{X: 1003, Y: 178}, Selected: false, BestSlot: 0, Score: 0.91},
		{Index: 1, Center: contract.Point{X: 1100, Y: 178}, Selected: false, BestSlot: -1, Score: 0.25},
	}
	d1 := PlanTileClicks(tiles, lay, false)
	if d1.Kind != DecisionClickTile || d1.ClickXY.X != 1003 {
		t.Fatalf("PlanTileClicks expected DecisionClickTile at (1003,178), got %+v", d1)
	}
	tiles[0].Selected = true
	d2 := PlanTileClicks(tiles, lay, false)
	if d2.Kind != DecisionServeNext {
		t.Fatalf("PlanTileClicks when all matched tiles selected expected DecisionServeNext, got %+v", d2)
	}

	// Foam QTE gold band detection + lead-velocity trigger check.
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 24, G: 24, B: 28, A: 255})
		}
	}
	bar := lay.Match.QTE.Foam.BarROI
	for y := 320; y < 352; y++ {
		for x := bar[0]; x < bar[0]+bar[2]; x++ {
			frame.SetRGBA(x, y, color.RGBA{R: 235, G: 190, B: 90, A: 255})
		}
	}
	goldY, ok := DetectFoamGoldBandCenter(frame, lay)
	if !ok || goldY < 330 || goldY > 342 {
		t.Fatalf("DetectFoamGoldBandCenter = (%.1f, %v), expected ~336", goldY, ok)
	}
	// Arrow moving downward at +10 px/frame approaching goldY=336 from 329 -> lead projection lands inside tolerance!
	if !ShouldTriggerFoamSpace(goldY, 329.0, 319.0, true, lay) {
		t.Fatal("ShouldTriggerFoamSpace should fire when lead-compensated arrow enters gold band")
	}
	if ShouldTriggerFoamSpace(goldY, 220.0, 210.0, true, lay) {
		t.Fatal("ShouldTriggerFoamSpace must not fire far away from gold band")
	}

	// Coffeehouse daily lobby frame must classify as StateLobbyDaily (never StateMatchStepBeans / StateUnknown).
	lobby := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			lobby.SetRGBA(x, y, color.RGBA{R: 150, G: 145, B: 140, A: 255})
		}
	}
	for y := 605; y < 638; y++ {
		for x := 1040; x < 1185; x++ {
			lobby.SetRGBA(x, y, color.RGBA{R: 230, G: 198, B: 138, A: 255})
		}
	}
	for y := 142; y < 170; y++ {
		for x := 187; x < 225; x++ {
			lobby.SetRGBA(x, y, color.RGBA{R: 195, G: 190, B: 185, A: 255})
		}
	}
	if st := ClassifyState(lobby, lay); st != StateLobbyDaily {
		t.Fatalf("ClassifyState(lobby) = %q, want %q", st, StateLobbyDaily)
	}
}

func TestPlanTileClicks_SyrupAndCupRadioExclusivityNoPingPong(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	// MIX step: both tile 3 (经典香草) and tile 4 (馥郁榛果) exceed 0.71; must select ONLY higher-scoring tile 4,
	// and once tile 4 is selected, immediately advance to DecisionServeNext (never ping-pong back to tile 3).
	mixTiles := []TileObservation{
		{Index: 0, Center: contract.Point{X: 1003, Y: 179}, Score: 0.35},
		{Index: 1, Center: contract.Point{X: 1100, Y: 179}, Score: 0.25},
		{Index: 2, Center: contract.Point{X: 1197, Y: 179}, Score: 0.30},
		{Index: 3, Center: contract.Point{X: 1003, Y: 329}, Selected: true, Score: 0.72},
		{Index: 4, Center: contract.Point{X: 1100, Y: 329}, Selected: false, Score: 0.84},
		{Index: 5, Center: contract.Point{X: 1197, Y: 329}, Selected: false, Score: 0.61},
		{Index: 6, Center: contract.Point{X: 1003, Y: 480}, Selected: false, Score: 0.20},
	}
	d1 := PlanTileClicks(mixTiles, lay, true)
	if d1.Kind != DecisionClickTile || d1.TileIndex != 4 {
		t.Fatalf("expected ClickTile(4) for best syrup, got %+v", d1)
	}
	// Clicking tile 4 unselects radio sibling tile 3; next tick MUST advance via DecisionServeNext.
	mixTiles[3].Selected = false
	mixTiles[4].Selected = true
	d2 := PlanTileClicks(mixTiles, lay, true)
	if d2.Kind != DecisionServeNext {
		t.Fatalf("expected DecisionServeNext after best syrup selected (no ping-pong), got %+v", d2)
	}
	// HSV fusion separates matching yellow syrup from mismatched blue syrup cleanly.
	if fuseNCCHSV(0.73, 88.0, 30.0, 0.89, 18.0) <= fuseNCCHSV(0.72, 88.0, 20.0, 0.51, 18.0)+0.12 {
		t.Fatal("expected fuseNCCHSV to cleanly separate matching vs mismatched colored syrups")
	}
}

func loadTestPNG(t *testing.T, rel string) *image.RGBA {
	t.Helper()
	p := filepath.Clean(filepath.Join("..", "..", "..", rel))
	f, err := os.Open(p)
	if err != nil {
		t.Skipf("capture %s unavailable: %v", p, err)
		return nil
	}
	defer func() { _ = f.Close() }()
	src, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
	return rgba
}

func TestHighDiffMultiOrder_Scale50_LockedSuppression_CupDisambiguation_AndResetUndo(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if lay.Match.SelfTemplateScale != 0.5 {
		t.Fatalf("expected self_template_scale=0.5, got %.2f", lay.Match.SelfTemplateScale)
	}

	// 1. Live capture verification: locked syrups/snow-top (3..6) suppressed, unlocked tiles (0..2 & Step 1 0..5) preserved.
	if mixImg := loadTestPNG(t, "docs/captures/coffeehouse/live_match_03_step1_mix.png"); mixImg != nil {
		res := AnalyzeTilesWithOrder(mixImg, lay, true, nil)
		for _, idx := range []int{3, 4, 5, 6} {
			if !isTileLocked(mixImg, res.Tiles[idx].Center.X, res.Tiles[idx].Center.Y, lay) || res.Tiles[idx].Score != 0 {
				t.Fatalf("locked mix tile %d must be detected as locked with Score=0, got score=%.3f", idx, res.Tiles[idx].Score)
			}
		}
		for _, idx := range []int{0, 1, 2} {
			if isTileLocked(mixImg, res.Tiles[idx].Center.X, res.Tiles[idx].Center.Y, lay) {
				t.Fatalf("unlocked mix tile %d falsely flagged as locked", idx)
			}
		}
		decLive := PlanTileClicks(res.Tiles, lay, true)
		if res.Tiles[0].BestSlot != 1 || decLive.Kind != DecisionClickTile || decLive.TileIndex != 0 {
			t.Fatalf("expected PlanTileClicks to click milk tile 0 on live_match_03_step1_mix, got tile=%+v dec=%+v", res.Tiles[0], decLive)
		}
	}
	if beansImg := loadTestPNG(t, "docs/captures/coffeehouse/live_match_01_step0_beans.png"); beansImg != nil {
		res := AnalyzeTilesWithOrder(beansImg, lay, false, nil)
		for idx := range 6 {
			if isTileLocked(beansImg, res.Tiles[idx].Center.X, res.Tiles[idx].Center.Y, lay) {
				t.Fatalf("unlocked beans/cup tile %d falsely flagged as locked", idx)
			}
		}
		if pt := FindResetUndoPoint(beansImg, lay, 2); pt.X != 231 || pt.Y != 645 {
			t.Fatalf("FindResetUndoPoint(2 slots) = %+v, want (231,645)", pt)
		}
	}

	// 2. Step 1 cupSlot + Step 2 Bean/Cup template disambiguation prevents slot 1 cup from matching Mix tiles.
	// Synthesize a 720p Step 2 image where slot 1 has a distinct Cup icon and slot 2 has a Milk icon,
	// and pass Step 1 Cup template in OrderContext (with CupSlot=-1 to test template disambiguation directly!).
	synth := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			synth.SetRGBA(x, y, color.RGBA{R: 28, G: 28, B: 32, A: 255})
		}
	}
	paintPattern := func(cx, cy int, isCup bool, sc float64) {
		rLim := int(math.Round(14.0 * sc))
		wLim := int(math.Round(11.0 * sc))
		hLim := int(math.Round(22.0 * sc))
		bLim := int(math.Round(24.0 * sc))
		for dy := -bLim; dy <= bLim; dy++ {
			for dx := -bLim; dx <= bLim; dx++ {
				if isCup {
					if dx*dx+dy*dy <= rLim*rLim && (dx < -4 || dx > 4 || dy > 6) {
						synth.SetRGBA(cx+dx, cy+dy, color.RGBA{R: 180, G: 190, B: 210, A: 255})
					}
				} else {
					if dx >= -wLim && dx <= wLim && dy >= -hLim && dy <= hLim {
						synth.SetRGBA(cx+dx, cy+dy, color.RGBA{R: 235, G: 235, B: 230, A: 255})
					}
				}
			}
		}
	}
	// Order strip slot 0 (bean), slot 1 (cup), slot 2 (milk) at 0.75x size matching UI order strip icons.
	stripX := lay.Match.OrderStripROI[0] + lay.Match.OrderSlotHSVBoxXYWH[0] + lay.Match.OrderSlotHSVBoxXYWH[2]/2
	stripY := lay.Match.OrderStripROI[1] + lay.Match.OrderSlotHSVBoxXYWH[1] + lay.Match.OrderSlotHSVBoxXYWH[3]/2
	paintPattern(stripX, stripY, true, 0.75)
	paintPattern(stripX+int(lay.Match.OrderSlotStrideX), stripY, true, 0.75)
	paintPattern(stripX+2*int(lay.Match.OrderSlotStrideX), stripY, false, 0.75)
	// Mix tile 0 (milk) at (1003, 179), tile 1 (different pattern) at (1100, 179) at 1.0x tile size.
	paintPattern(1003, 179, false, 1.0)
	paintPattern(1100, 179, true, 1.0) // deliberately similar to cup to test Step 1 template disambiguation!

	step1Tpls := ExtractTileTemplates(synth, lay, 6, 3, 26, 27, 2, 22, 23)
	// Set Step 1 tile 3 (cup) identical to slot 1 pattern.
	step1CupOnly := []CachedTileTemplate{step1Tpls[1]}
	step1CupOnly[0].Index = 3
	analysis := AnalyzeTilesWithOrder(synth, lay, true, &OrderContext{
		BeanSlot:       0,
		CupSlot:        -1,
		Step1Templates: step1CupOnly,
	})
	if analysis.Tiles[1].BestSlot == 1 {
		t.Fatalf("Step 2 must not assign slot 1 (cup) to mix tile 1 when Step 1 cup template matches slot 1: %+v", analysis.Tiles[1])
	}
	if analysis.Tiles[0].BestSlot != 2 {
		t.Fatalf("expected milk tile 0 to match slot 2 cleanly, got %+v", analysis.Tiles[0])
	}

	// 3. RefineMatchDecision: forbid ServeNext when occupiedSlots > 0 && matchedCnt == 0, and trigger ResetOrder on streak >= 3.
	emptyAnalysis := TileAnalysisResult{
		Tiles:         []TileObservation{{Index: 0, BestSlot: -1, Score: 0.1}},
		OccupiedMask:  []bool{true, true, false, false},
		OccupiedCount: 2,
	}
	nxt := lay.Match.NextButton.ClickXY
	serveDec := TileDecision{Kind: DecisionServeNext, TileIndex: -1, ClickXY: contract.Point{X: nxt[0], Y: nxt[1]}}
	guarded, _, _ := RefineMatchDecision(StateMatchStepMix, lay, emptyAnalysis, serveDec, &OrderContext{BeanSlot: 0, CupSlot: -1}, 0, 0)
	if guarded.Kind != DecisionWait {
		t.Fatalf("RefineMatchDecision must forbid ServeNext when occupiedSlots>0 && matchedCnt==0, got %+v", guarded)
	}
	clickDec := TileDecision{Kind: DecisionClickTile, TileIndex: 0, ClickXY: contract.Point{X: 1003, Y: 179}, Score: 0.85}
	resetDec, _, _ := RefineMatchDecision(StateMatchStepMix, lay, analysis, clickDec, &OrderContext{BeanSlot: 0, CupSlot: 1}, 3, 3)
	if resetDec.Kind != DecisionResetOrder {
		t.Fatalf("expected DecisionResetOrder on sameTileStreak>=3, got %+v", resetDec)
	}
}

func TestCoffeehouse_InterferenceRecovery_WrongMixUnselect_AndDynamicResetUndo(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Interference clicked wrong Mix checkbox (tile 1 selected with low score 0.25) -> PlanTileClicks unselects it first.
	mixTiles := []TileObservation{
		{Index: 0, Center: contract.Point{X: 1003, Y: 179}, Selected: false, BestSlot: 1, Score: 0.80},
		{Index: 1, Center: contract.Point{X: 1100, Y: 179}, Selected: true, BestSlot: -1, Score: 0.25},
		{Index: 2, Center: contract.Point{X: 1197, Y: 179}, Selected: false, BestSlot: -1, Score: 0.20},
	}
	dUnselect := PlanTileClicks(mixTiles, lay, true)
	if dUnselect.Kind != DecisionClickTile || dUnselect.TileIndex != 1 {
		t.Fatalf("expected PlanTileClicks to unselect wrong Mix tile 1, got %+v", dUnselect)
	}

	// 2. Interference clicked a Cup when order has no cup -> PlanTileClicks unselects wrong cup (tile 4).
	beansTiles := []TileObservation{
		{Index: 0, Center: contract.Point{X: 1003, Y: 179}, Selected: true, BestSlot: 0, Score: 0.92},
		{Index: 1, Center: contract.Point{X: 1100, Y: 179}, Selected: false, BestSlot: -1, Score: 0.15},
		{Index: 2, Center: contract.Point{X: 1197, Y: 179}, Selected: false, BestSlot: -1, Score: 0.20},
		{Index: 3, Center: contract.Point{X: 1003, Y: 329}, Selected: false, BestSlot: -1, Score: 0.20},
		{Index: 4, Center: contract.Point{X: 1100, Y: 329}, Selected: true, BestSlot: -1, Score: 0.22},
		{Index: 5, Center: contract.Point{X: 1197, Y: 329}, Selected: false, BestSlot: -1, Score: 0.18},
	}
	dCupUnselect := PlanTileClicks(beansTiles, lay, false)
	if dCupUnselect.Kind != DecisionClickTile || dCupUnselect.TileIndex != 4 {
		t.Fatalf("expected PlanTileClicks to unselect spurious cup tile 4, got %+v", dCupUnselect)
	}

	// 3. Dynamic reset_undo scan for 3-slot (319) and 4-slot (407) with bright glare interference at wrong X.
	for _, tc := range []struct {
		slots int
		wantX int
		glare int
	}{
		{3, 319, 231},
		{4, 407, 319},
	} {
		frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for y := 625; y <= 665; y++ {
			for x := 200; x <= 440; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 120, G: 120, B: 120, A: 255})
			}
		}
		// Paint bright coffee machine glare at tc.glare (must be rejected because dark < 280).
		for y := 631; y <= 659; y++ {
			for x := tc.glare - 14; x <= tc.glare+14; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 235, G: 230, B: 220, A: 255})
			}
		}
		// Paint real dark circular button + compact white icon at tc.wantX.
		for y := 631; y <= 659; y++ {
			for x := tc.wantX - 14; x <= tc.wantX+14; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 25, G: 25, B: 28, A: 255})
			}
		}
		for y := 640; y <= 650; y++ {
			for x := tc.wantX - 3; x <= tc.wantX+3; x++ {
				frame.SetRGBA(x, y, color.RGBA{R: 245, G: 245, B: 245, A: 255})
			}
		}
		pt := FindResetUndoPoint(frame, lay, tc.slots)
		if pt.X != tc.wantX || pt.Y != 645 {
			t.Fatalf("FindResetUndoPoint(slots=%d) = %+v, want (%d, 645)", tc.slots, pt, tc.wantX)
		}
	}
}

func TestHeatQTE_InitialBlackBarDetection_AndGoalMarkRelease(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Blank dark loading frame must stay StateUnknown (not false-trigger Heat QTE).
	blankDark := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			blankDark.SetRGBA(x, y, color.RGBA{R: 12, G: 12, B: 14, A: 255})
		}
	}
	if st := ClassifyState(blankDark, lay); st != StateUnknown {
		t.Fatalf("blank dark frame classified as %q, want StateUnknown", st)
	}

	// 2. Initial Heat QTE frame (0 red pixels, dark vertical track [845..859], 精确火候 pill at y=294..304).
	heatInit := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			heatInit.SetRGBA(x, y, color.RGBA{R: 90, G: 85, B: 80, A: 255})
		}
	}
	for y := 200; y <= 490; y++ {
		for x := 847; x <= 857; x++ {
			heatInit.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 12, A: 255})
		}
	}
	for y := 293; y <= 305; y++ {
		for x := 882; x <= 955; x++ {
			c := color.RGBA{R: 25, G: 25, B: 28, A: 255}
			if x >= 895 && x <= 912 {
				c = color.RGBA{R: 235, G: 235, B: 235, A: 255}
			}
			heatInit.SetRGBA(x, y, c)
		}
	}
	if st := ClassifyState(heatInit, lay); st != StateMatchQTEHeat {
		t.Fatalf("initial heat QTE frame (0 red) = %q, want %q", st, StateMatchQTEHeat)
	}
	goalY, okGoal := DetectHeatMarkY(heatInit, lay)
	if !okGoal || math.Abs(goalY-299.0) > 2.0 {
		t.Fatalf("DetectHeatMarkY = (%.1f, %v), want ~299.0", goalY, okGoal)
	}
	if done, _ := ShouldReleaseHeat(heatInit, lay, goalY, true); done {
		t.Fatal("ShouldReleaseHeat must be false when bar has zero red fill")
	}

	// 3. Rising red bar reaching y=308 (within 12px of goalY=299) -> triggers release!
	for y := 308; y <= 524; y++ {
		for x := 847; x <= 857; x++ {
			heatInit.SetRGBA(x, y, color.RGBA{R: 215, G: 50, B: 40, A: 255})
		}
	}
	if done, _ := ShouldReleaseHeat(heatInit, lay, goalY, true); !done {
		t.Fatal("ShouldReleaseHeat should trigger once red top rises to goalY+12")
	}

	// 3b. Warm cream rising fill (RGB ~ 247,236,195) at 25% height (y=440..524) with top goal y=235 + stray red noise at y=190:
	// MUST stay StateMatchQTEHeat (not drop out at 22%), MUST ignore top stray red noise, MUST NOT release early, and MUST release when cream reaches goalY+12!
	heatCream := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			heatCream.SetRGBA(x, y, color.RGBA{R: 90, G: 85, B: 80, A: 255})
		}
	}
	for y := 185; y <= 524; y++ {
		for x := 847; x <= 857; x++ {
			heatCream.SetRGBA(x, y, color.RGBA{R: 8, G: 8, B: 10, A: 255})
		}
	}
	// Top 精确火候 banner at y=228..242 + grey target tick inside bar at y=233..237 + stray top red noise at y=188..194.
	for y := 228; y <= 242; y++ {
		for x := 882; x <= 955; x++ {
			c := color.RGBA{R: 22, G: 22, B: 25, A: 255}
			if x >= 895 && x <= 918 {
				c = color.RGBA{R: 235, G: 235, B: 235, A: 255}
			}
			heatCream.SetRGBA(x, y, c)
		}
	}
	for y := 233; y <= 237; y++ {
		for x := 847; x <= 857; x++ {
			heatCream.SetRGBA(x, y, color.RGBA{R: 135, G: 135, B: 135, A: 255})
		}
	}
	for y := 188; y <= 194; y++ {
		for x := 847; x <= 857; x++ {
			heatCream.SetRGBA(x, y, color.RGBA{R: 215, G: 55, B: 45, A: 255})
		}
	}
	// Cream fill at 25% from bottom (y=440..524).
	for y := 440; y <= 524; y++ {
		for x := 847; x <= 857; x++ {
			heatCream.SetRGBA(x, y, color.RGBA{R: 247, G: 236, B: 195, A: 255})
		}
	}
	if st := ClassifyState(heatCream, lay); st != StateMatchQTEHeat {
		t.Fatalf("cream fill at 25%% height classified as %q, want StateMatchQTEHeat", st)
	}
	creamGoalY, okCreamGoal := DetectHeatMarkY(heatCream, lay)
	if !okCreamGoal || math.Abs(creamGoalY-235.0) > 2.0 {
		t.Fatalf("DetectHeatMarkY(cream top goal) = (%.1f, %v), want ~235", creamGoalY, okCreamGoal)
	}
	if done, ratio := ShouldReleaseHeat(heatCream, lay, creamGoalY, true); done {
		t.Fatalf("ShouldReleaseHeat released prematurely at 25%% cream fill (ratio=%.2f) due to top noise!", ratio)
	}
	// Now raise cream fill to y=244 (within leadPx=12 of creamGoalY=235) -> MUST release!
	for y := 244; y <= 440; y++ {
		for x := 847; x <= 857; x++ {
			heatCream.SetRGBA(x, y, color.RGBA{R: 247, G: 236, B: 195, A: 255})
		}
	}
	if done, _ := ShouldReleaseHeat(heatCream, lay, creamGoalY, true); !done {
		t.Fatal("ShouldReleaseHeat must release once contiguous cream fill reaches goalY+12")
	}

	// 3c. 2-button settlement screen (gold claim centered at x=803, dark skip left, red cost at x=775,y=620) must be detected as StateSettlementReward with redCost=true!
	settle2Btn := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			settle2Btn.SetRGBA(x, y, color.RGBA{R: 24, G: 20, B: 16, A: 255})
		}
	}
	for y := 644; y <= 674; y++ {
		for x := 708; x <= 896; x++ {
			settle2Btn.SetRGBA(x, y, color.RGBA{R: 232, G: 215, B: 170, A: 255})
		}
	}
	for y := 615; y <= 628; y++ {
		for x := 770; x <= 786; x++ {
			settle2Btn.SetRGBA(x, y, color.RGBA{R: 210, G: 55, B: 48, A: 255})
		}
	}
	if st := ClassifyState(settle2Btn, lay); st != StateSettlementReward {
		t.Fatalf("2-button settlement screen classified as %q, want StateSettlementReward", st)
	}
	if !hasRedSettlementCost(settle2Btn, lay) {
		t.Fatal("2-button settlement screen with red stamina cost at x=770..786 must set hasRedSettlementCost=true")
	}

	if pt, ok := buttonPoint(lay.Match.Buttons, "failed_exit"); !ok || pt.X != 468 || pt.Y != 652 {
		t.Fatalf("failed_exit button = (%+v, %v), want (468,652)", pt, ok)
	}
	if pt, ok := buttonPoint(lay.Match.Buttons, "heat_hold_xy"); !ok || pt.X != 1116 || pt.Y != 560 {
		t.Fatalf("heat_hold_xy button = (%+v, %v), want (1116,560)", pt, ok)
	}

	// 4. Pure espresso [Bean] and [Bean, Cup] orders with zero Step 2 Mix slots must allow DecisionServeNext.
	nxt := lay.Match.NextButton.ClickXY
	serveDec := TileDecision{Kind: DecisionServeNext, TileIndex: -1, ClickXY: contract.Point{X: nxt[0], Y: nxt[1]}}
	espressoOnly := TileAnalysisResult{
		Tiles:         []TileObservation{{Index: 0, BestSlot: -1, Score: 0.1}},
		OccupiedMask:  []bool{true, false, false, false},
		OccupiedCount: 1,
	}
	if got, _, _ := RefineMatchDecision(StateMatchStepMix, lay, espressoOnly, serveDec, &OrderContext{BeanSlot: 0, CupSlot: -1}, 0, 0); got.Kind != DecisionServeNext {
		t.Fatalf("pure espresso (0 Step 2 slots) must allow ServeNext, got %+v", got)
	}
	beanCupOnly := TileAnalysisResult{
		Tiles:         []TileObservation{{Index: 0, BestSlot: -1, Score: 0.1}},
		OccupiedMask:  []bool{true, true, false, false},
		OccupiedCount: 2,
	}
	if got, _, _ := RefineMatchDecision(StateMatchStepMix, lay, beanCupOnly, serveDec, &OrderContext{BeanSlot: 0, CupSlot: 1}, 0, 0); got.Kind != DecisionServeNext {
		t.Fatalf("[Bean, Cup] (0 Step 2 slots) must allow ServeNext, got %+v", got)
	}
}

func TestRefillGuard_Classification_SessionParam_AndSafetyPolicy(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. DefaultSessionParams & JSON decoding of free_time_refill.
	def := DefaultSessionParams()
	if def.FreeTimeRefill != "none" {
		t.Fatalf("DefaultSessionParams().FreeTimeRefill = %q, want \"none\"", def.FreeTimeRefill)
	}
	var parsed SessionParams
	if err := json.Unmarshal([]byte(`{"mode":"daily","free_time_refill":"schedule_item"}`), &parsed); err != nil || parsed.FreeTimeRefill != "schedule_item" {
		t.Fatalf("unmarshal free_time_refill failed: parsed=%+v err=%v", parsed, err)
	}

	// 2. Synthesize 14d_freetime_refill_modal.png signature: gold confirm (y=488..518), dark cancel (y=488..518), white title (310..490, 180..222).
	refillImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			refillImg.SetRGBA(x, y, color.RGBA{R: 18, G: 18, B: 22, A: 255})
		}
	}
	for y := 488; y < 518; y++ {
		for x := 655; x < 850; x++ {
			refillImg.SetRGBA(x, y, color.RGBA{R: 230, G: 205, B: 145, A: 255})
		}
	}
	for y := 190; y < 210; y++ {
		for x := 320; x < 345; x++ {
			refillImg.SetRGBA(x, y, color.RGBA{R: 230, G: 230, B: 230, A: 255})
		}
	}
	if st := ClassifyState(refillImg, lay); st != StateRefillGuard {
		t.Fatalf("ClassifyState(refill modal) = %q, want %q", st, StateRefillGuard)
	}

	// 3. Policy & safety redline enforcement.
	if got := ResolveRefillAction("none", "消耗 1 行程计划表补充 60 空闲行程"); got != "cancel" {
		t.Fatalf("policy=none must always cancel, got %q", got)
	}
	if got := ResolveRefillAction("schedule_item", "消耗 1 行程计划表补充 60 空闲行程"); got != "confirm" {
		t.Fatalf("policy=schedule_item with 行程计划表 must confirm, got %q", got)
	}
	for _, danger := range []string{
		"消耗 1 反应釜晶体补充 60 空闲行程",
		"消耗 60 哲人石补充",
		"当前空闲行程已满",
		"立即充值 ¥30",
		"未知道具描述",
	} {
		if got := ResolveRefillAction("schedule_item", danger); got != "cancel" {
			t.Fatalf("policy=schedule_item on %q must cancel safely, got %q", danger, got)
		}
	}
	for _, key := range []string{"refill_cancel", "refill_item_card", "refill_confirm"} {
		if _, ok := buttonPoint(lay.Match.Buttons, key); !ok {
			t.Fatalf("expected button %q in ui_layout.json", key)
		}
	}
}

func TestClassifyState_AdversarialNonFalsePositives(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 14d refill modal: gold confirm button overlaps foam.bar_roi [853..861, 488..518] -> MUST NOT classify as match_qte_foam!
	refillOverlap := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			refillOverlap.SetRGBA(x, y, color.RGBA{R: 18, G: 18, B: 22, A: 255})
		}
	}
	for y := 488; y < 518; y++ {
		for x := 648; x < 862; x++ { // extends into foam.bar_roi [853..861]!
			refillOverlap.SetRGBA(x, y, color.RGBA{R: 235, G: 210, B: 145, A: 255})
		}
	}
	for y := 185; y < 215; y++ {
		for x := 315; x < 340; x++ {
			refillOverlap.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	if _, ok := DetectFoamGoldBandCenter(refillOverlap, lay); ok {
		t.Fatal("wide gold refill confirm button overlapping foam.bar_roi must NOT trigger DetectFoamGoldBandCenter")
	}
	if st := ClassifyState(refillOverlap, lay); st != StateRefillGuard {
		t.Fatalf("ClassifyState(refill modal overlap) = %q, want %q", st, StateRefillGuard)
	}

	// 2. 14g exit confirm modal: gold confirm button overlaps foam.bar_roi [853..861, 412..442] -> StateMatchEndConfirm!
	exitOverlap := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			exitOverlap.SetRGBA(x, y, color.RGBA{R: 18, G: 18, B: 22, A: 255})
		}
	}
	for y := 412; y < 442; y++ {
		for x := 648; x < 862; x++ {
			exitOverlap.SetRGBA(x, y, color.RGBA{R: 235, G: 210, B: 145, A: 255})
		}
	}
	for y := 270; y < 295; y++ {
		for x := 600; x < 625; x++ {
			exitOverlap.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	if _, ok := DetectFoamGoldBandCenter(exitOverlap, lay); ok {
		t.Fatal("wide gold exit confirm button overlapping foam.bar_roi must NOT trigger DetectFoamGoldBandCenter")
	}
	if st := ClassifyState(exitOverlap, lay); st != StateMatchEndConfirm {
		t.Fatalf("ClassifyState(exit modal overlap) = %q, want %q", st, StateMatchEndConfirm)
	}

	// 3. 14j_back_world loading screen: dark rooftops at panel_dark_roi + bright sky at row0_label_roi & drawer top [970,95,250,30] -> StateUnknown!
	loadingScreen := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			if y < 320 {
				loadingScreen.SetRGBA(x, y, color.RGBA{R: 155, G: 175, B: 195, A: 255}) // bright sky
			} else {
				loadingScreen.SetRGBA(x, y, color.RGBA{R: 24, G: 22, B: 20, A: 255}) // dark rooftops
			}
		}
	}
	if st := ClassifyState(loadingScreen, lay); st != StateUnknown {
		t.Fatalf("ClassifyState(14j_back_world loading screen) = %q, want %q", st, StateUnknown)
	}

	// 4. Real right-side match drawer (dark top [970,95,250,30] + left border + bottom + white row0 label) -> StateMatchStepBeans!
	matchDrawer := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			matchDrawer.SetRGBA(x, y, color.RGBA{R: 110, G: 90, B: 70, A: 255})
		}
	}
	for y := 90; y < 650; y++ {
		for x := 955; x < 1240; x++ {
			matchDrawer.SetRGBA(x, y, color.RGBA{R: 22, G: 22, B: 24, A: 255})
		}
	}
	r0 := lay.Match.StepDetector.Row0LabelROI
	for y := r0[1]; y < r0[1]+r0[3]; y++ {
		for x := r0[0]; x < r0[0]+r0[2]; x++ {
			matchDrawer.SetRGBA(x, y, color.RGBA{R: 210, G: 210, B: 210, A: 255})
		}
	}
	if st := ClassifyState(matchDrawer, lay); st != StateMatchStepBeans {
		t.Fatalf("ClassifyState(valid match drawer) = %q, want %q", st, StateMatchStepBeans)
	}

	// 5. 2-button vs 3-button settlement layout discrimination.
	settle2 := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 644; y < 672; y++ {
		for x := 700; x < 906; x++ {
			settle2.SetRGBA(x, y, color.RGBA{R: 228, G: 202, B: 145, A: 255})
		}
	}
	if IsThreeButtonSettlement(settle2, lay) {
		t.Fatal("2-button settlement (claim centered at 803) must return IsThreeButtonSettlement=false")
	}
	for y := 644; y < 672; y++ {
		for x := 906; x < 970; x++ {
			settle2.SetRGBA(x, y, color.RGBA{R: 228, G: 202, B: 145, A: 255})
		}
	}
	if !IsThreeButtonSettlement(settle2, lay) {
		t.Fatal("3-button settlement (claim extending to 970) must return IsThreeButtonSettlement=true")
	}
	if pt, ok := buttonPoint(lay.Match.Buttons, "settlement_single_skip"); !ok || pt.X != 485 || pt.Y != 658 {
		t.Fatalf("settlement_single_skip = (%+v, %v), want (485,658)", pt, ok)
	}
	if pt, ok := buttonPoint(lay.Match.Buttons, "settlement_skip_exit"); !ok || pt.X != 322 || pt.Y != 658 {
		t.Fatalf("settlement_skip_exit = (%+v, %v), want (322,658)", pt, ok)
	}
}

func TestCoffeehouseAutoMaxStageDetection(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 合成大厅帧：关卡 0..4 为已解锁亮色数字（亮度 ~210），关卡 5..6 为锁定暗灰（亮度 ~104）。
	frame := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			frame.SetRGBA(x, y, color.RGBA{R: 40, G: 36, B: 32, A: 255})
		}
	}
	for idx := range lay.Lobby.StageCount {
		cy := int(math.Round(lay.Lobby.StageCardY0 + float64(idx)*lay.Lobby.StageCardDY))
		c := color.RGBA{R: 104, G: 104, B: 104, A: 255}
		if idx <= 4 {
			c = color.RGBA{R: 212, G: 208, B: 202, A: 255}
		}
		x0, x1 := lay.Lobby.UnlockedXSlice[0], lay.Lobby.UnlockedXSlice[1]
		y0, y1 := cy+lay.Lobby.UnlockedYOffsets[0], cy+lay.Lobby.UnlockedYOffsets[1]
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				frame.SetRGBA(x, y, c)
			}
		}
	}
	if !IsStageUnlocked(frame, lay, 4) || IsStageUnlocked(frame, lay, 5) {
		t.Fatalf("IsStageUnlocked boundary mismatch: stage4=%v stage5=%v", IsStageUnlocked(frame, lay, 4), IsStageUnlocked(frame, lay, 5))
	}
	if got := DetectHighestUnlockedStage(frame, lay); got != 4 {
		t.Fatalf("DetectHighestUnlockedStage = %d, want 4", got)
	}

	// 全部锁定（极端暗帧）应安全回退第 1 关（索引 0）。
	dark := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	if got := DetectHighestUnlockedStage(dark, lay); got != 0 {
		t.Fatalf("DetectHighestUnlockedStage(dark) = %d, want 0", got)
	}

	// 若仓库存在实机大厅截图 12_coffeehouse_lobby.png，验证其最高已解锁关卡索引有效且与逐关检测一致。
	if live := loadTestPNG(t, "docs/captures/coffeehouse/12_coffeehouse_lobby.png"); live != nil {
		got := DetectHighestUnlockedStage(live, lay)
		if got < 0 || got >= lay.Lobby.StageCount || !IsStageUnlocked(live, lay, got) {
			t.Fatalf("live 12_coffeehouse_lobby.png DetectHighestUnlockedStage = %d invalid", got)
		}
		if st := ClassifyState(live, lay); st != StateLobbyDaily {
			t.Fatalf("live 12_coffeehouse_lobby.png ClassifyState = %q, want %q", st, StateLobbyDaily)
		}
	}
	if peakLocked := loadTestPNG(t, "docs/captures/coffeehouse/13c_coffeehouse_peak.png"); peakLocked != nil {
		if st := ClassifyState(peakLocked, lay); st != StateLobbyPeak {
			t.Fatalf("live 13c_coffeehouse_peak.png ClassifyState = %q, want %q", st, StateLobbyPeak)
		}
		if IsPeakStartUnlocked(peakLocked, lay) {
			t.Fatal("live 13c_coffeehouse_peak.png (locked peak) must report IsPeakStartUnlocked=false")
		}
	}
}

func TestCoffeehouseFreeTimePrecheckAndPeakUnlock(t *testing.T) {
	dataDir := filepath.Clean(filepath.Join("..", "..", "..", "data"))
	lay, err := LoadLayout(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 解析右上角「当前/300」空闲行程与关卡消耗药丸。
	if cur, mx, ok := ParseFreeTimeCounter("4/300"); !ok || cur != 4 || mx != 300 {
		t.Fatalf("ParseFreeTimeCounter(4/300) = (%d,%d,%v)", cur, mx, ok)
	}
	if cur, mx, ok := ParseFreeTimeCounter(" 146 / 300 + "); !ok || cur != 146 || mx != 300 {
		t.Fatalf("ParseFreeTimeCounter(146/300) = (%d,%d,%v)", cur, mx, ok)
	}
	if _, _, ok := ParseFreeTimeCounter("3/5"); ok {
		t.Fatal("ParseFreeTimeCounter must reject non-capacity ratios like 3/5")
	}
	if c, ok := ParseStageCostPill("奶与咖的交织 6"); !ok || c != 6 {
		t.Fatalf("ParseStageCostPill(奶与咖的交织 6) = (%d,%v)", c, ok)
	}
	if c, ok := ParseStageCostPill("一点小小的挑战 15"); !ok || c != 15 {
		t.Fatalf("ParseStageCostPill(一点小小的挑战 15) = (%d,%v)", c, ok)
	}
	if c, ok := ParseStageCostPill("2"); !ok || c != 2 {
		t.Fatalf("ParseStageCostPill(2) = (%d,%v)", c, ok)
	}

	// 2. 统一状态矩阵校验。
	cases := []struct {
		name      string
		claim     bool
		refill    string
		ft, cost  int
		hasFT     bool
		hasCost   bool
		exhausted bool
		wantSkip  bool
	}{
		{"claim_none_sufficient", true, "none", 15, 15, true, true, false, false},
		{"claim_none_insufficient", true, "none", 3, 15, true, true, false, true},
		{"claim_none_peak_ok", true, "none", 4, 2, true, true, false, false},
		{"claim_none_peak_short", true, "none", 1, 2, true, true, false, true},
		{"claim_none_zero_no_cost", true, "none", 0, 0, true, false, false, true},
		{"claim_schedule_item_short_ok", true, "schedule_item", 3, 15, true, true, false, false},
		{"claim_schedule_item_exhausted_skip", true, "schedule_item", 3, 15, true, true, true, true},
		{"skip_rewards_zero_still_runs", false, "none", 0, 15, true, true, true, false},
	}
	for _, tc := range cases {
		p := SessionParams{ClaimRewards: tc.claim, FreeTimeRefill: tc.refill}
		gotSkip, reason := ShouldSkipCoffeeEntry(p, tc.ft, tc.cost, tc.hasFT, tc.hasCost, tc.exhausted)
		if gotSkip != tc.wantSkip {
			t.Errorf("%s: ShouldSkipCoffeeEntry = (%v,%q), want %v", tc.name, gotSkip, reason, tc.wantSkip)
		}
	}

	// 3. 合成已解锁峰值营业大厅帧（白底峰值页签 + 金色开始制作按钮）。
	peakUnlocked := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 62; y < 98; y++ {
		for x := 210; x < 355; x++ {
			peakUnlocked.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	for y := 612; y < 642; y++ {
		for x := 1022; x < 1172; x++ {
			peakUnlocked.SetRGBA(x, y, color.RGBA{R: 228, G: 205, B: 145, A: 255})
		}
	}
	if st := ClassifyState(peakUnlocked, lay); st != StateLobbyPeak {
		t.Fatalf("synthetic unlocked peak ClassifyState = %q, want %q", st, StateLobbyPeak)
	}
	if !IsPeakStartUnlocked(peakUnlocked, lay) {
		t.Fatal("synthetic unlocked peak must report IsPeakStartUnlocked=true")
	}

	// 4. 两段式补体弹窗（步骤 2 兑换次数确认页按钮 y≈463..493，标题 y≈207..240）应命中 StateRefillGuard 且允许确认。
	step2Modal := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 207; y < 235; y++ {
		for x := 385; x < 480; x++ {
			step2Modal.SetRGBA(x, y, color.RGBA{R: 235, G: 235, B: 235, A: 255})
		}
	}
	for y := 464; y < 492; y++ {
		for x := 660; x < 845; x++ {
			step2Modal.SetRGBA(x, y, color.RGBA{R: 232, G: 212, B: 155, A: 255})
		}
	}
	if st := ClassifyState(step2Modal, lay); st != StateRefillGuard {
		t.Fatalf("step2 exchange refill modal ClassifyState = %q, want %q", st, StateRefillGuard)
	}
	if got := ResolveRefillAction("schedule_item", "行程计划表 兑换次数：1 空闲行程"); got != "confirm" {
		t.Fatalf("ResolveRefillAction(step2 schedule_item) = %q, want confirm", got)
	}
	if got := ResolveRefillAction("schedule_item", "反应釜晶体 兑换次数：1 空闲行程"); got != "cancel" {
		t.Fatalf("ResolveRefillAction(step2 crystal) = %q, want cancel", got)
	}

	// 5. 火候 QTE 亚帧速度与延迟预测：远离目标继续轮询、距目标 < 1 帧返回精确等待、已达提前量立即松手。
	if rel, wait := PlanHeatRelease(360, 299, 220, 0.036); rel || wait != 0 {
		t.Fatalf("far from target should keep polling, got (%v, %v)", rel, wait)
	}
	if rel, wait := PlanHeatRelease(315, 299, 220, 0.036); !rel || wait <= 0 || wait > 60*time.Millisecond {
		t.Fatalf("within 1 frame of target should return sub-frame wait in (0,60ms], got (%v, %v)", rel, wait)
	}
	if rel, wait := PlanHeatRelease(305, 299, 220, 0.036); !rel || wait != 0 {
		t.Fatalf("within latency lead should release immediately, got (%v, %v)", rel, wait)
	}
	// 底缘反光 (y=515..525) 不得被 DetectHeatMarkY 误判为精确火候标。
	bottomNoise := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 508; y <= 526; y++ {
		for x := 882; x <= 955; x++ {
			c := color.RGBA{R: 20, G: 20, B: 22, A: 255}
			if x >= 895 && x <= 915 {
				c = color.RGBA{R: 235, G: 235, B: 235, A: 255}
			}
			bottomNoise.SetRGBA(x, y, c)
		}
	}
	if y, ok := DetectHeatMarkY(bottomNoise, lay); ok {
		t.Fatalf("DetectHeatMarkY must ignore bottom rim noise y>470, got y=%.1f", y)
	}
}
