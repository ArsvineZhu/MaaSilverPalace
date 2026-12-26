package bounties

import (
	"encoding/json"
	"image"
	"path/filepath"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// RuntimeTracker 在单次悬赏任务周期内跟踪已接取/点击的小悬赏与大悬赏数量，确保 scope 与限额严格生效。
type RuntimeTracker struct {
	mu              sync.Mutex
	smallSelections int
	bigSelections   int
	triedSmallIdx   map[int]bool
}

func NewRuntimeTracker() *RuntimeTracker {
	return &RuntimeTracker{triedSmallIdx: map[int]bool{}}
}

func (rt *RuntimeTracker) Reset() {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.smallSelections = 0
	rt.bigSelections = 0
	rt.triedSmallIdx = map[int]bool{}
}

func (rt *RuntimeTracker) counts() (small, big int, tried map[int]bool) {
	if rt == nil {
		return 0, 0, nil
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cp := make(map[int]bool, len(rt.triedSmallIdx))
	for k, v := range rt.triedSmallIdx {
		cp[k] = v
	}
	return rt.smallSelections, rt.bigSelections, cp
}

func (rt *RuntimeTracker) recordSelection(kind string, smallIdx int) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if kind == "small" {
		rt.smallSelections++
		if smallIdx >= 0 {
			rt.triedSmallIdx[smallIdx] = true
		}
		return
	}
	if kind == "big" {
		rt.bigSelections++
	}
}

// DecodeRunParams 先读取 SP_Bounty_Run.attach 配置，再叠加叶子节点自定义参数。
func DecodeRunParams(sess *platform.Session, paramJSON string) RunParams {
	p := DefaultParams()
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("SP_Bounty_Run"); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
				_ = json.Unmarshal(wrapper.Attach, &p)
			}
		}
	}
	if paramJSON != "" {
		_ = json.Unmarshal([]byte(paramJSON), &p)
	}
	return p
}

// InitAction 实现 SP_Bounty_Init CustomAction：重置悬赏会话计数并记录当前 Bounty_Scope 与限额策略。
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
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	a.tracker.Reset()
	a.diag.Emit("bounties", "session_init", map[string]any{
		"scope":         p.Scope,
		"max_bounties":  p.MaxBounties,
		"max_small":     p.MaxSmall,
		"main_dps_slot": p.MainDPSSlot,
		"dry_run":       p.DryRun,
	})
	return true
}

type detailNodeCandidate struct {
	Index     int
	Pos       [2]int
	HasMarker bool
	Completed bool
}

func hasSubNodePortrait(img *image.RGBA, center [2]int) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	x0 := max(center[0]-42, 0)
	y0 := max(center[1]-42, 0)
	x1 := min(center[0]+42, b.Dx())
	y1 := min(center[1]+42, b.Dy())
	whitePx := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 200 && c.G > 200 && c.B > 200 {
				whitePx++
			}
		}
	}
	return whitePx >= 80
}

func chooseDetailTarget(p RunParams, lay Layout, cands []detailNodeCandidate, smallUsed, bigUsed int, triedSmall map[int]bool) (kind string, idx int, pt [2]int, ok bool) {
	maxSmall := max(p.MaxSmall, 1)
	maxBig := max(p.MaxBounties, 1)
	if smallUsed < maxSmall {
		for _, c := range cands {
			if c.HasMarker && !c.Completed && !triedSmall[c.Index] {
				return "small", c.Index, c.Pos, true
			}
		}
	}
	if IsSmallOnlyScope(p) {
		return "", -1, [2]int{}, false
	}
	if bigUsed < maxBig {
		bigXY, hasBig := lay.ClickPoints["big_bounty_node"]
		if !hasBig || bigXY[0] <= 0 {
			bigXY = [2]int{640, 320}
		}
		return "big", -1, bigXY, true
	}
	return "", -1, [2]int{}, false
}

// SelectNodeRecognition 实现 SP_Bounty_SelectNode CustomRecognition：
// 在悬赏详情页按 SP_Bounty_Run.attach.scope（"all" / "small_only"）与限额挑选可点击节点。
type SelectNodeRecognition struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *RuntimeTracker
}

func NewSelectNodeRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *RuntimeTracker) *SelectNodeRecognition {
	return &SelectNodeRecognition{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomRecognitionRunner = (*SelectNodeRecognition)(nil)

func (r *SelectNodeRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomRecognitionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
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
	eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
	if !matchKWAt(eng, img, lay.ROIs["detail_header"], contract.AnchorLeft, lay.OCRKeywords["detail_page"]) {
		return nil, false
	}
	if matchKW(eng, img, lay.ROIs["target_panel_action"], lay.OCRKeywords["panel_track"]) {
		return nil, false
	}

	cands := make([]detailNodeCandidate, 0, len(lay.SubNodePositions))
	for i, pos := range lay.SubNodePositions {
		hasMarker := hasSubNodePortrait(img, pos)
		completed := false
		if hasMarker {
			compROI := [4]int{pos[0] - 70, pos[1] - 55, 140, 110}
			completed = matchKW(eng, img, compROI, lay.OCRKeywords["node_complete"])
		}
		cands = append(cands, detailNodeCandidate{
			Index:     i,
			Pos:       pos,
			HasMarker: hasMarker,
			Completed: completed,
		})
	}
	smallUsed, bigUsed, tried := r.tracker.counts()
	kind, idx, pt, ok := chooseDetailTarget(p, lay, cands, smallUsed, bigUsed, tried)
	if !ok {
		r.diag.Emit("bounties", "detail_scope_done", map[string]any{
			"scope":      p.Scope,
			"small_used": smallUsed,
			"big_used":   bigUsed,
		})
		return nil, false
	}
	r.tracker.recordSelection(kind, idx)
	type nodeSelectDetail struct {
		Kind  string `json:"kind"`
		Index int    `json:"index"`
		Scope string `json:"scope"`
	}
	detail, err := json.Marshal(nodeSelectDetail{
		Kind:  kind,
		Index: idx,
		Scope: p.Scope,
	})
	if err != nil {
		return nil, false
	}
	r.diag.Emit("bounties", "detail_node_selected", map[string]any{
		"kind":  kind,
		"index": idx,
		"scope": p.Scope,
		"x":     pt[0],
		"y":     pt[1],
	})
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{pt[0] - 15, pt[1] - 15, 30, 30},
		Detail: string(detail),
	}, true
}

// WalkToBoardAction 实现 SP_Bounty_WalkToBoard CustomAction 原子动作：
// 在大世界向「万事公契栏」前进步行并按 F 打开公契板（待补齐大世界公契栏交互实机截图）。
type WalkToBoardAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewWalkToBoardAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *WalkToBoardAction {
	return &WalkToBoardAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*WalkToBoardAction)(nil)

func (a *WalkToBoardAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	act := c3.NewActuators(a.bus, sess.Config().C3, c3.DefaultLayout())

	for step := range 8 {
		if sess.Stopping() {
			return false
		}
		img, cErr := sess.Capture()
		if cErr != nil {
			return false
		}
		if matchKWAt(eng, img, lay.ROIs["detail_header"], contract.AnchorLeft, lay.OCRKeywords["poster_wall"]) ||
			matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_accept"]) ||
			matchKW(eng, img, lay.ROIs["board_action"], lay.OCRKeywords["board_view"]) {
			a.diag.Emit("bounties", "walk_to_board_opened", map[string]any{"step": step})
			return true
		}
		if matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["poster_wall"]) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["board_view"]) ||
			matchKW(eng, img, lay.ROIs["interact_prompt"], lay.OCRKeywords["interact_talk"]) {
			_ = act.TapInteract(sess)
			_ = sess.SleepInterruptible(1200 * time.Millisecond)
			a.diag.Emit("bounties", "walk_to_board_interact", map[string]any{"step": step})
			return true
		}
		if !matchKWAt(eng, img, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]) {
			return false
		}
		_ = act.StepMove(sess, c3.MoveForward, 500)
		_ = sess.SleepInterruptible(260 * time.Millisecond)
	}
	return false
}

// WorldHomingAndEngageAction 实现 SP_Bounty_WorldHomingAndEngage CustomAction 原子动作：
// 执行大世界 3C 目标趋近、主动开怪与有界战斗内核（CombatKernel）。
type WorldHomingAndEngageAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewWorldHomingAndEngageAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *WorldHomingAndEngageAction {
	return &WorldHomingAndEngageAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*WorldHomingAndEngageAction)(nil)

func (a *WorldHomingAndEngageAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	var sg *ariadne.SettingsGuard
	var snap ariadne.SettingsSnapshot
	sgApplied := false
	if p.UseSettingsGuard {
		if frame, cErr := sess.Capture(); cErr == nil &&
			matchKWAt(eng, frame, lay.ROIs["world_hud"], contract.AnchorRight, lay.OCRKeywords["world_idle"]) {
			sg, _ = ariadne.NewSettingsGuard()
			if sg != nil {
				snap, _ = sg.Apply(eng, a.bus, true, true)
				sgApplied = true
			}
		}
	}
	defer func() {
		if sgApplied && p.RestoreSettingsOnExit && sg != nil {
			sg.Restore(eng, a.bus, snap, true, true)
		}
	}()

	c3Lay := c3.DefaultLayout()
	act := c3.NewActuators(a.bus, sess.Config().C3, c3Lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(c3Lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	radar := c3.NewRadarSensor(c3Lay)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
	engage := c3.NewEngageCombatSkill(eng, act, servo, radar, sess.Config().C3)
	kernel := c3.NewCombatKernel(act, c3.NewQTESensor(eng, c3Lay), radar, servo, sess.Config().C3.Combat)
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	ultRolesByID := c3.LoadCharacterUltRoles(a.paths.DataPath())

	img, err := sess.Capture()
	if err != nil {
		return false
	}
	var squadRoles []c3.SquadSlotRole
	mainDPSCharID := ""

	if matchKWAt(eng, img, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
		runBountyCombat(sess, eng, kernel, avatarMatcher, ultRolesByID, c3Lay, lay, img, p, &squadRoles, &mainDPSCharID)
		a.diag.Emit("bounties", "world_combat_finished", map[string]any{"direct_combat": true})
		return true
	}

	interacted, _ := homing.Run(sess, c3.HomingOptions{
		MarkerTemplateRel: lay.MarkerTemplate,
		InteractROI:       contract.RectFromArray(lay.ROIs["interact_prompt"]),
		InteractAnchor:    contract.AnchorCenter,
		InteractTerms:     map[string][]string{"zh_cn": lay.OCRKeywords["interact_talk"], "en_us": lay.OCRKeywords["interact_talk"]},
		FloatingROI:       contract.Rect{},
		MaxSteps:          16,
		SearchYawOnMiss:   true,
		EngageAttackClose: true,
		AllowMount:        true,
	})
	if !interacted {
		if afterImg, cErr := sess.Capture(); cErr == nil &&
			!matchKWAt(eng, afterImg, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) &&
			!matchKW(eng, afterImg, lay.ROIs["dialogue_controls"], lay.OCRKeywords["dialogue_controls"]) {
			res := engage.Engage(sess, c3.EngageOptions{
				ArenaMinimap:      false,
				OpeningStrikes:    2,
				CombatCheckROI:    contract.RectFromArray(lay.ROIs["combat_objective"]),
				CombatCheckAnchor: contract.AnchorLeft,
				CombatTerms:       map[string][]string{"zh_cn": lay.OCRKeywords["combat_active"], "en_us": lay.OCRKeywords["combat_active"]},
			})
			a.diag.Emit("bounties", "world_engage_result", map[string]any{"aggro": res.AggroVerified})
		}
	}
	if postImg, cErr := sess.Capture(); cErr == nil &&
		matchKWAt(eng, postImg, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
		runBountyCombat(sess, eng, kernel, avatarMatcher, ultRolesByID, c3Lay, lay, postImg, p, &squadRoles, &mainDPSCharID)
	}
	a.diag.Emit("bounties", "world_homing_finished", map[string]any{"interacted": interacted})
	return true
}

// ClueObserveAction 实现 SP_Bounty_ClueObserve CustomAction 原子动作：
// 基于模板匹配定位线索观察准星，未命中时前后微调站位推进观察进度（待补齐线索观察实机截图）。
type ClueObserveAction struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	bus   *platform.InputBus
}

func NewClueObserveAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus) *ClueObserveAction {
	return &ClueObserveAction{cfg: cfg, paths: paths, diag: diag, bus: bus}
}

var _ maa.CustomActionRunner = (*ClueObserveAction)(nil)

func (a *ClueObserveAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomActionParam
	}
	p := DecodeRunParams(sess, paramJSON)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	act := c3.NewActuators(a.bus, sess.Config().C3, c3.DefaultLayout())
	clueTpl, _ := eng.LoadTemplate(clueEyeTemplateRel, 0)

	for step := range 10 {
		if sess.Stopping() {
			return false
		}
		img, cErr := sess.Capture()
		if cErr != nil {
			return false
		}
		if matchKW(eng, img, lay.ROIs["clue_finish_btn"], lay.OCRKeywords["clue_complete"]) ||
			matchKW(eng, img, lay.ROIs["clue_hud"], lay.OCRKeywords["clue_complete"]) {
			finXY := lay.ClickPoints["clue_finish"]
			_ = a.bus.ClickRef(sess, finXY[0], finXY[1], contract.AnchorRight, false)
			a.diag.Emit("bounties", "clue_completed", map[string]any{"steps": step})
			return true
		}
		if !matchKW(eng, img, lay.ROIs["clue_hud"], lay.OCRKeywords["clue_observe"]) {
			return true
		}
		if pt, score, hit := FindClueReticle(img, clueTpl); hit {
			_ = sess.ClickActual(pt.X, pt.Y, false)
			_ = sess.SleepInterruptible(250 * time.Millisecond)
			_ = sess.ClickActual(pt.X, pt.Y, false)
			a.diag.Emit("bounties", "clue_reticle_clicked", map[string]any{"x": pt.X, "y": pt.Y, "score": score})
			_ = sess.SleepInterruptible(300 * time.Millisecond)
			continue
		}
		dir := c3.MoveForward
		if step%5 < 2 {
			dir = c3.MoveBackward
		}
		_ = act.StepMove(sess, dir, 620)
		_ = sess.SleepInterruptible(250 * time.Millisecond)
	}
	return true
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

func runBountyCombat(
	sess *platform.Session,
	eng *vision.Engine,
	kernel *c3.CombatKernel,
	avatarMatcher *vision.AvatarMatcher,
	ultRolesByID map[string]c3.SquadSlotRole,
	c3Lay c3.Layout,
	lay Layout,
	img *image.RGBA,
	p RunParams,
	squadRoles *[]c3.SquadSlotRole,
	mainDPSCharID *string,
) {
	mainSlot := p.MainDPSSlot
	if len(*squadRoles) == 0 && avatarMatcher != nil {
		matches := c3.ScanSquadWheel(img, avatarMatcher, c3Lay)
		*squadRoles = c3.RolesFromWheelMatches(matches, ultRolesByID)
		if mainSlot < 1 || mainSlot > 4 {
			mainSlot = 1
		}
		if matches[mainSlot-1].Hit {
			*mainDPSCharID = matches[mainSlot-1].CharID
		}
	}
	if mainSlot < 1 || mainSlot > 4 {
		mainSlot = 1
	}
	_, _ = kernel.Run(sess, c3.CombatKernelConfig{
		Timeout:         time.Duration(max(p.CombatTimeoutS, 20.0) * float64(time.Second)),
		Mode:            c3.CombatModeSimplifiedAssist,
		ArenaMinimap:    false,
		MainDPSSlot:     mainSlot,
		MainDPSCharID:   *mainDPSCharID,
		SquadRoles:      *squadRoles,
		AvatarMatcher:   avatarMatcher,
		AttackHoldMs:    p.AttackHoldMs,
		IncludeSkill:    true,
		IncludeUltimate: true,
		CheckTerminal: func(f *image.RGBA, _ int) (c3.CombatOutcome, bool) {
			if !matchKWAt(eng, f, lay.ROIs["combat_objective"], contract.AnchorLeft, lay.OCRKeywords["combat_active"]) {
				return c3.CombatVictory, true
			}
			return "", false
		},
	})
	_ = sess.SleepInterruptible(900 * time.Millisecond)
}
