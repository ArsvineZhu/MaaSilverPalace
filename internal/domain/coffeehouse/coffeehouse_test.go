package coffeehouse

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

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
