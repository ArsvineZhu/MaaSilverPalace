package integration_test

import (
	"encoding/json"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type prologueController struct {
	*interactiveController
	hits chan string
}

func (c *prologueController) Click(x, y int32) bool {
	state := c.getState()
	switch {
	case state == "story" && x >= 1200 && y < 65:
		c.setState("confirm", false)
	case state == "confirm" && x >= 750 && y >= 520:
		c.setState("next", false)
	case state == "next" && x >= 960 && y >= 240 && y < 380:
		c.setState("last", false)
	case state == "last" && x >= 500 && y >= 630:
		c.setState("done", false)
	case state == "confirm_en" && x >= 730 && x <= 950 && y >= 540 && y <= 585:
		c.setState("done", false)
	case state == "confirm_en_wide" && x >= 890 && x <= 1110 && y >= 540 && y <= 585:
		c.setState("done", false)
	case state == "last_en" && x >= 500 && y >= 630:
		c.setState("done", false)
	case state == "battle" && x >= 630 && x <= 650 && y >= 350 && y <= 370:
		c.setState("done", false)
	}
	c.hits <- state
	return true
}

func (c *prologueController) ClickKey(key int32) bool {
	state := c.getState()
	if key == 70 {
		if state == "grapple" {
			c.setState("pickup", false)
		}
		if state == "pickup" {
			c.setState("chest", false)
		}
		if state == "chest" {
			c.setState("battle", false)
		}
		c.hits <- state
	}
	return true
}

func newPrologueHarness(t *testing.T, controller string) (string, *prologueController, *maa.Tasker) {
	t.Helper()
	root := resolveRepoRoot(t)
	ensureMaaBinaryEnv(t, root)
	t.Setenv("PI_CONTROLLER", controller)
	t.Setenv("PI_RESOURCE", `{"name":"Global-EN"}`)
	rt, err := host.NewRuntime(root, sharedLogUserDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	if err := rt.InitMaa(); err != nil {
		t.Fatal(err)
	}
	res, err := maa.NewResource()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Destroy() })
	_ = res.UseCPU()
	if err := rt.BindResource(res); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"base", "en_us"} {
		job, err := res.PostBundle(filepath.Join(root, "assets", "resource", name))
		if err != nil || !job.Wait().Success() {
			t.Fatalf("load %s: %v", name, err)
		}
	}

	sim := &prologueController{newInteractiveController("blocked"), make(chan string, 32)}
	sim.frames = prologueFrames(t, root)
	ctrl, err := maa.NewCustomController(sim)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ctrl.Destroy() })
	if job, err := ctrl.PostConnect(); err != nil || !job.Wait().Success() {
		t.Fatalf("connect: %v", err)
	}
	tasker, err := maa.NewTasker()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tasker.Destroy() })
	_ = tasker.BindResource(res)
	_ = tasker.BindController(ctrl)

	return root, sim, tasker
}

const prologueEntry = "SP_PrologueAssist"

func postPrologue(t *testing.T, tasker *maa.Tasker, flags map[string]bool) *maa.TaskJob {
	t.Helper()
	job, err := tasker.PostTask(prologueEntry, map[string]any{
		prologueEntry: map[string]any{"attach": flags},
	})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func stopPrologue(t *testing.T, tasker *maa.Tasker) {
	t.Helper()
	job, err := tasker.PostStop()
	if err != nil || !job.Wait().Success() {
		t.Fatalf("stop: %v", err)
	}
}

func expectPrologue(t *testing.T, sim *prologueController, wants ...string) {
	t.Helper()
	for _, want := range wants {
		select {
		case hit := <-sim.hits:
			if hit != want {
				t.Fatalf("click order: got %s want %s", hit, want)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("no click for %s; last scene %s", want, sim.getState())
		}
	}
}

func noPrologueInput(t *testing.T, sim *prologueController, duration time.Duration) {
	t.Helper()
	select {
	case hit := <-sim.hits:
		t.Fatalf("unexpected input at %s", hit)
	case <-time.After(duration):
	}
}

func TestPrologueAssistPipeline(t *testing.T) {
	root, sim, tasker := newPrologueHarness(t, `{"type":"Custom"}`)

	postPrologue(t, tasker, map[string]bool{"story": true})
	noPrologueInput(t, sim, 1200*time.Millisecond)
	stopPrologue(t, tasker)

	sim.setState("grapple", false)
	postPrologue(t, tasker, map[string]bool{"interact": true})
	noPrologueInput(t, sim, 800*time.Millisecond)
	stopPrologue(t, tasker)

	for _, scene := range []string{"confirm_en", "confirm_en_wide"} {
		sim.setState(scene, false)
		postPrologue(t, tasker, map[string]bool{"story": true})
		expectPrologue(t, sim, scene)
		stopPrologue(t, tasker)
	}
	sim.setState("last_en_no_dots", false)
	postPrologue(t, tasker, map[string]bool{"tutorial": true})
	noPrologueInput(t, sim, 700*time.Millisecond)
	sim.setState("last_en", false)
	expectPrologue(t, sim, "last_en")
	stopPrologue(t, tasker)

	// Use the same PI preset and per-case override array emitted by MXU,
	// verifying the default preset (interact + combat + tutorial) and full 5-assist combo.
	entry, defaultOverrides, allOverrides := prologuePreset(t, root)
	sim.setState("story", false)
	if _, err := tasker.PostTask(entry, defaultOverrides); err != nil {
		t.Fatal(err)
	}
	noPrologueInput(t, sim, 900*time.Millisecond)
	sim.setState("next", false)
	expectPrologue(t, sim, "next", "last")
	sim.setState("pickup", false)
	expectPrologue(t, sim, "pickup", "chest", "battle")
	stopPrologue(t, tasker)

	sim.setState("story", false)
	if _, err := tasker.PostTask(entry, allOverrides); err != nil {
		t.Fatal(err)
	}
	expectPrologue(t, sim, "story", "confirm", "next", "last")
	sim.setState("grapple", false)
	expectPrologue(t, sim, "grapple", "pickup", "chest", "battle")
	sim.setState("story", false)
	expectPrologue(t, sim, "story", "confirm", "next", "last")
	stopPrologue(t, tasker)

	// Gameplay-only and narrative-only options remain independently opt-in.
	sim.setState("story", false)
	postPrologue(t, tasker, map[string]bool{"interact": true})
	noPrologueInput(t, sim, 900*time.Millisecond)
	sim.setState("pickup", false)
	expectPrologue(t, sim, "pickup", "chest")
	stopPrologue(t, tasker)

	sim.setState("grapple", false)
	postPrologue(t, tasker, map[string]bool{"story": true})
	noPrologueInput(t, sim, 900*time.Millisecond)
	sim.setState("story", false)
	expectPrologue(t, sim, "story", "confirm")
	noPrologueInput(t, sim, 900*time.Millisecond)
	stopPrologue(t, tasker)

	for _, tc := range []struct {
		scene   string
		grapple bool
	}{
		{"grapple_en", true}, {"ascent_en", true}, {"rummage_en", false}, {"food_cn", false}, {"visual_world_hud", false},
	} {
		sim.setState(tc.scene, false)
		postPrologue(t, tasker, map[string]bool{"grapple": !tc.grapple, "interact": tc.grapple})
		noPrologueInput(t, sim, 800*time.Millisecond)
		stopPrologue(t, tasker)
		postPrologue(t, tasker, map[string]bool{"grapple": tc.grapple, "interact": !tc.grapple})
		expectPrologue(t, sim, tc.scene)
		stopPrologue(t, tasker)
	}
	for _, scene := range []string{"no_world_hud", "paid_interaction"} {
		sim.setState(scene, false)
		postPrologue(t, tasker, map[string]bool{"grapple": true, "interact": true})
		noPrologueInput(t, sim, 800*time.Millisecond)
		stopPrologue(t, tasker)
	}
}

// Reproduce MXU v2.13.1's checkbox pipeline override order for the actual
// native preset: task order, option order, then case declaration order.
func prologuePreset(t *testing.T, root string) (string, []map[string]any, []map[string]any) {
	t.Helper()
	var pi struct {
		Task []struct {
			Name         string
			Entry        string
			Option       []string
			Controller   []string
			DefaultCheck bool `json:"default_check"`
		}
		Preset []struct {
			Name       string
			Controller []string
			Task       []struct {
				Name    string
				Enabled bool
				Option  map[string]json.RawMessage
			}
		}
		Option map[string]struct {
			Controller []string
			Cases      []struct {
				Name     string
				Override map[string]any `json:"pipeline_override"`
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "assets", "interface.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &pi); err != nil {
		t.Fatal(err)
	}
	winOnly := []string{"Win32-Background", "Win32-Front"}
	for _, preset := range pi.Preset {
		if preset.Name != "Prologue" {
			continue
		}
		var selectedIdx = -1
		for i, pt := range preset.Task {
			if pt.Name == "PrologueAssist" && pt.Enabled {
				selectedIdx = i
				break
			}
		}
		if selectedIdx < 0 {
			t.Fatal("expected enabled PrologueAssist task in Prologue preset")
		}
		selected := preset.Task[selectedIdx]
		for _, td := range pi.Task {
			if td.Name != selected.Name {
				continue
			}
			if !slices.Contains(td.Controller, "ADB") || !slices.Contains(td.Controller, "PlayCover") {
				t.Fatal("merged task must support both mobile controllers")
			}
			if !slices.Equal(pi.Option["Prologue_Features"].Controller, winOnly) ||
				len(pi.Option["Prologue_StoryTutorial"].Controller) != 0 {
				t.Fatal("only gameplay options may be limited to Windows")
			}
			if td.DefaultCheck {
				t.Fatal("prologue must be opt-in")
			}
			defaultOverrides := []map[string]any{}
			allOverrides := []map[string]any{}
			for _, key := range td.Option {
				var names []string
				if err := json.Unmarshal(selected.Option[key], &names); err != nil {
					t.Fatal(err)
				}
				for _, c := range pi.Option[key].Cases {
					allOverrides = append(allOverrides, c.Override)
					if slices.Contains(names, c.Name) {
						defaultOverrides = append(defaultOverrides, c.Override)
					}
				}
			}
			if len(defaultOverrides) != 3 {
				t.Fatalf("expected three default prologue assists (interact, combat, tutorial), got %d", len(defaultOverrides))
			}
			if len(allOverrides) != 5 {
				t.Fatalf("expected five total prologue assists, got %d", len(allOverrides))
			}
			return td.Entry, defaultOverrides, allOverrides
		}
	}
	t.Fatal("missing prologue preset or task")
	return "", nil, nil
}

// Simulate the actual PI-provided controller metadata while driving screenshots
// through MaaFramework's in-process controller. The merged entry must ignore
// stale or intentionally supplied gameplay flags on both mobile controllers.
func TestPrologueMobileControllerBoundary(t *testing.T) {
	for _, metadata := range []string{`{"name":"ADB","type":"Adb"}`, `{"name":"PlayCover","type":"PlayCover"}`} {
		t.Run(metadata, func(t *testing.T) {
			_, sim, tasker := newPrologueHarness(t, metadata)
			// Gameplay-only stale values should terminate without any input.
			sim.setState("grapple", false)
			if job := postPrologue(t, tasker, map[string]bool{"grapple": true, "interact": true, "combat": true}); !job.Wait().Success() {
				t.Fatal("mobile gameplay-only config should be a safe no-op")
			}
			select {
			case hit := <-sim.hits:
				t.Fatalf("mobile gameplay-only config acted: %s", hit)
			default:
			}
			postPrologue(t, tasker, map[string]bool{"story": true, "tutorial": true, "grapple": true, "interact": true, "combat": true})
			// Real captured world prompts and a synthetic combat HUD must not
			// send keyboard or mouse attacks when the controller is mobile.
			for _, scene := range []string{"grapple", "pickup", "battle"} {
				sim.setState(scene, false)
				noPrologueInput(t, sim, 800*time.Millisecond)
			}
			sim.setState("confirm_en_wide", false)
			expectPrologue(t, sim, "confirm_en_wide")
			sim.setState("last_en", false)
			expectPrologue(t, sim, "last_en")
			stopPrologue(t, tasker)
		})
	}
}

func prologueFrames(t *testing.T, root string) map[string]*image.RGBA {
	t.Helper()
	load := func(path string) *image.RGBA {
		pic, err := vision.LoadImageRGBA(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return pic
	}
	labels := load("tests/integration/testdata/prologue_labels.png")
	frame := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		draw.Draw(img, img.Bounds(), image.NewUniform(labels.RGBAAt(0, 0)), image.Point{}, draw.Src)
		return img
	}
	label := func(img *image.RGBA, index, x, y int) {
		draw.Draw(img, image.Rect(x, y, x+170, y+40), labels, image.Pt(0, index*40), draw.Src)
	}
	put := func(img *image.RGBA, name string, x, y int, masked bool) {
		pic := load("assets/resource/base/image/prologue/" + name + ".png")
		for py := 0; py < pic.Bounds().Dy(); py++ {
			for px := 0; px < pic.Bounds().Dx(); px++ {
				pixel := pic.RGBAAt(px, py)
				if !masked || pixel.R != 0 || pixel.G != 255 || pixel.B != 0 {
					img.SetRGBA(x+px, y+py, pixel)
				}
			}
		}
	}
	frames := map[string]*image.RGBA{}
	for _, name := range []string{"blocked", "story", "confirm", "next", "last", "grapple", "pickup", "chest", "battle", "done", "confirm_en", "last_en", "last_en_no_dots", "grapple_en", "ascent_en", "rummage_en", "food_cn", "no_world_hud", "paid_interaction", "visual_world_hud"} {
		frames[name] = frame()
	}
	for _, name := range []string{"story", "blocked"} {
		put(frames[name], "skip_button", 1210, 34, true)
		label(frames[name], 0, 1010, 24)
	}
	label(frames["blocked"], 4, 540, 250)
	put(frames["confirm"], "skip_confirm", 690, 520, false)
	label(frames["confirm"], 1, 540, 210)
	put(frames["next"], "page_next", 1030, 270, false)
	put(frames["last"], "tutorial_confirm", 540, 652, false)
	for y := 628; y < 634; y++ {
		for x := 635; x < 645; x++ {
			px := labels.RGBAAt(0, 0)
			px.R, px.G, px.B = 200, 200, 200
			frames["last"].SetRGBA(x, y, px)
		}
	}
	// Cropped, non-identifying prompt fixtures from the user's gameplay.
	crop := func(img *image.RGBA, file string, x, y int) {
		pic := load("tests/integration/testdata/" + file + ".png")
		draw.Draw(img, pic.Bounds().Add(image.Pt(x, y)), pic, image.Point{}, draw.Src)
	}
	crop(frames["grapple"], "prologue_feedback1", 600, 238)
	crop(frames["pickup"], "prologue_feedback2", 615, 352)
	crop(frames["chest"], "prologue_feedback3", 615, 352)
	crop(frames["grapple_en"], "prologue_feedback_en1", 590, 203)
	crop(frames["rummage_en"], "prologue_feedback_en2", 615, 352)
	crop(frames["food_cn"], "prologue_feedback_en3", 615, 352)
	crop(frames["ascent_en"], "prologue_feedback_en4", 650, 281)
	crop(frames["no_world_hud"], "prologue_feedback_en2", 615, 352)
	crop(frames["paid_interaction"], "prologue_feedback_en3", 615, 352)
	crop(frames["visual_world_hud"], "prologue_feedback_en2", 615, 352)
	put(frames["visual_world_hud"], "world_tab", 1214, 684, false)
	put(frames["visual_world_hud"], "world_alt", 1206, 60, false)
	label(frames["paid_interaction"], 4, 705, 356)
	for _, scene := range []string{"grapple", "pickup", "chest", "food_cn", "paid_interaction"} {
		crop(frames[scene], "prologue_world_hud_cn", 1150, 675)
	}
	for _, scene := range []string{"grapple_en", "rummage_en", "ascent_en"} {
		crop(frames[scene], "prologue_world_hud_en", 1150, 675)
	}
	crop(frames["confirm_en"], "prologue_feedback4", 580, 183)
	put(frames["confirm_en"], "skip_confirm_en", 730, 544, false)
	for _, scene := range []string{"last_en", "last_en_no_dots"} {
		crop(frames[scene], "prologue_confirm_en_sim", 540, 652)
	}
	draw.Draw(frames["last_en"], image.Rect(635, 628, 645, 634), frames["last"], image.Pt(635, 628), draw.Src)
	// Optional local full captures: never packaged/committed.
	if dir := os.Getenv("MAASP_PROLOGUE_FEEDBACK_DIR"); dir != "" {
		for i, scene := range []string{"grapple", "pickup", "chest", "confirm_en"} {
			f, err := vision.LoadImageRGBA(filepath.Join(dir, "feedback"+string(rune('1'+i))+".png"))
			if err != nil {
				t.Fatal(err)
			}
			frames[scene] = f
		}
	}
	if dir := os.Getenv("MAASP_PROLOGUE_FEEDBACK_V3_DIR"); dir != "" {
		for i, scene := range []string{"grapple_en", "rummage_en", "food_cn", "ascent_en"} {
			f, err := vision.LoadImageRGBA(filepath.Join(dir, "frame"+string(rune('1'+i))+".png"))
			if err != nil {
				t.Fatal(err)
			}
			frames[scene] = f
		}
	}
	wide := image.NewRGBA(image.Rect(0, 0, 1600, 720))
	draw.Draw(wide, image.Rect(160, 0, 1440, 720), frames["confirm_en"], image.Point{}, draw.Src)
	frames["confirm_en_wide"] = wide
	put(frames["battle"], "combat_e_icon", 790, 650, false)
	draw.Draw(frames["battle"], image.Rect(524, 668, 756, 674), image.NewUniform(image.White), image.Point{}, draw.Src)
	return frames
}
