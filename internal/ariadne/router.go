package ariadne

import (
	"container/heap"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type ApproachFunc func(skill string) error

type Router struct {
	topo          Topology
	approach      ApproachConfig
	cfg           config.NavigationConfig
	nodeByURI     map[StateURI]NodeSpec
	outEdges      map[StateURI][]EdgeSpec
	bannedEdges   map[string]bool
	stack         []StateURI
	worldSpot     string
	pinSpot       string
	approachFn    ApproachFunc
	captureFn     func() (*image.RGBA, error)
	clickRefFn    func(x, y int, anchor contract.AnchorMode, allowRedline bool) error
	clickActualFn func(x, y int, allowRedline bool) error
	tapKeyFn      func(vk int) error
	sleepFn       func(time.Duration) error
	nowFn         func() time.Time
}

func NewRouter(cfg config.NavigationConfig) (*Router, error) {
	topo, appr, err := DefaultTopology()
	if err != nil {
		return nil, err
	}
	r := &Router{
		topo: topo, approach: appr, cfg: cfg,
		nodeByURI: make(map[StateURI]NodeSpec, len(topo.Nodes)),
		outEdges:  make(map[StateURI][]EdgeSpec, len(topo.Nodes)),
	}
	for _, n := range topo.Nodes {
		r.nodeByURI[n.URI] = n
	}
	for _, e := range topo.Edges {
		r.outEdges[e.FromURI] = append(r.outEdges[e.FromURI], e)
	}
	r.synthesizeChromeEdges()
	return r, nil
}

func (r *Router) synthesizeChromeEdges() {
	g := r.topo.Globals
	addClose := func(from, to StateURI) {
		if to == "" || hasDirectEdge(r.outEdges[from], to) {
			return
		}
		xy := g.CloseXY
		r.outEdges[from] = append(r.outEdges[from], EdgeSpec{
			FromURI: from, ToURI: to, TriggerKind: "click", CostKey: "cost_2d_click",
			TriggerParam: TriggerParam{XY: &xy, Anchor: g.CloseAnchor, AllowRedline: true}, ExpectedURIs: []StateURI{to},
		})
	}
	addHome := func(from StateURI) {
		if hasDirectEdge(r.outEdges[from], URIWorldIdle) {
			return
		}
		xy := g.HomeXY
		r.outEdges[from] = append(r.outEdges[from], EdgeSpec{
			FromURI: from, ToURI: URIWorldIdle, TriggerKind: "home_shortcut", CostKey: "cost_home_shortcut",
			TriggerParam: TriggerParam{XY: &xy, Anchor: g.HomeAnchor, AllowRedline: true}, ExpectedURIs: []StateURI{URIWorldIdle}, ReplacesStackToWorld: true,
		})
	}
	for _, n := range r.topo.Nodes {
		if n.URI == URIBootBilibiliLogin {
			r.outEdges[n.URI] = append(r.outEdges[n.URI], EdgeSpec{
				FromURI: n.URI, ToURI: URIBootLogin, TriggerKind: "overlay_wait", CostKey: "cost_2d_click", ExpectedURIs: []StateURI{URIBootLogin},
			})
			continue
		}
		if n.URI == URIMenuRootP1 || n.URI == URIMenuRootP2 || n.Kind != NodeKindStackView {
			continue
		}
		switch n.ChromeClass {
		case ChromeClassBEscTrap:
			addClose(n.URI, n.ParentURI)
			addHome(n.URI)
		case ChromeClassCNoHome, ChromeClassDBackArrow:
			addClose(n.URI, n.ParentURI)
		default:
			if n.ParentURI != "" && !hasDirectEdge(r.outEdges[n.URI], n.ParentURI) {
				r.outEdges[n.URI] = append(r.outEdges[n.URI], EdgeSpec{
					FromURI: n.URI, ToURI: n.ParentURI, TriggerKind: "esc_pop", CostKey: "cost_2d_click",
					TriggerParam: TriggerParam{Key: "ESC"}, ExpectedURIs: []StateURI{n.ParentURI},
				})
			}
			addHome(n.URI)
		}
	}
}

func hasDirectEdge(edges []EdgeSpec, target StateURI) bool {
	return slices.ContainsFunc(edges, func(e EdgeSpec) bool { return e.ToURI == target })
}

func edgeKey(e EdgeSpec) string {
	return string(e.FromURI) + "->" + string(e.ToURI) + ":" + e.TriggerKind
}

func (r *Router) WithApproachFunc(fn ApproachFunc) *Router { r.approachFn = fn; return r }
func (r *Router) CurrentSpot() string                      { return r.worldSpot }
func (r *Router) ResetSpatialState()                       { r.worldSpot, r.pinSpot = "", ""; r.stack = r.stack[:0] }
func (r *Router) Observe(eng *vision.Engine, img *image.RGBA, expected []StateURI) (StateURI, error) {
	res, err := r.ObserveScored(eng, img, expected)
	return res.URI, err
}

func (r *Router) PlanRoute(from, target StateURI) ([]EdgeSpec, float64, error) {
	if !target.Valid() {
		return nil, 0, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("invalid StateURI %q", target))
	}
	if from == target || (target.Spot() == "" && from.Base() == target.Base()) {
		return nil, 0, nil
	}
	type sk struct {
		base StateURI
		spot string
	}
	start := sk{base: from.Base(), spot: from.Spot()}
	if start.spot == "" {
		switch start.base {
		case URIWorldIdle:
			start.spot = r.worldSpot
		case URIMenuMapPin:
			start.spot = r.pinSpot
		default:
		}
	}
	goalBase, goalSpot := target.Split()
	dist := map[sk]float64{start: 0}
	prev := map[sk]struct {
		p sk
		e EdgeSpec
	}{}
	pq := &dijkstraHeap{{base: start.base, spot: start.spot}}
	heap.Init(pq)
	var goal *sk
	for pq.Len() > 0 {
		item := heap.Pop(pq).(dijkstraItem)
		cur := sk{base: item.base, spot: item.spot}
		if d, ok := dist[cur]; ok && item.cost > d {
			continue
		}
		if cur.base == goalBase && (goalSpot == "" || cur.spot == goalSpot) {
			goal = &cur
			break
		}
		cands := append([]EdgeSpec(nil), r.outEdges[cur.base]...)
		if cur.spot != "" {
			cands = append(cands, r.outEdges[StateURI(fmt.Sprintf("%s@%s", cur.base, cur.spot))]...)
		}
		for _, edge := range cands {
			if r.bannedEdges[edgeKey(edge)] {
				continue
			}
			nb, ns := edge.ToURI.Split()
			if edge.GrantsSpot != nil && *edge.GrantsSpot != "" {
				ns = *edge.GrantsSpot
			}
			nxt, nc := sk{base: nb, spot: ns}, item.cost+r.cfg.CostByKey(edge.CostKey)
			if old, seen := dist[nxt]; !seen || nc < old {
				dist[nxt] = nc
				prev[nxt] = struct {
					p sk
					e EdgeSpec
				}{cur, edge}
				heap.Push(pq, dijkstraItem{base: nb, spot: ns, cost: nc})
			}
		}
	}
	if goal == nil {
		return nil, 0, contract.NewFault(contract.ErrNavigationStuck, fmt.Sprintf("no Ariadne route from %s to %s", from, target))
	}
	var path []EdgeSpec
	for cur := *goal; cur != start; {
		pe := prev[cur]
		path = append(path, pe.e)
		cur = pe.p
		if len(path) > max(r.cfg.MaxRouteSteps, 1) {
			return nil, 0, contract.NewFault(contract.ErrNavigationStuck, "route exceeded max_route_steps")
		}
	}
	slices.Reverse(path)
	return path, dist[*goal], nil
}

func (r *Router) Goto(eng *vision.Engine, bus *platform.InputBus, target StateURI) error {
	sess := eng.Session()
	if !target.Valid() {
		return contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("invalid Ariadne target URI %q", target))
	}
	r.bannedEdges = map[string]bool{}
	defer func() { r.bannedEdges = nil }()
	poll, maxSteps := time.Duration(max(r.cfg.PollIntervalMs, 1))*time.Millisecond, max(r.cfg.MaxRouteSteps, 1)
	edgeFails := map[string]int{}
	var expected []StateURI
	var pending *EdgeSpec
	var blankSince, unknownSince time.Time
	var blankNudged, hasLastFP bool
	var overlays, unwinds, steps, stuckFrames int
	var lastFP [576]uint8

	for steps < maxSteps {
		if sess != nil && sess.Stopping() {
			return contract.NewFault(contract.ErrCancelled, "navigation stopped")
		}
		img, err := r.doCapture(sess)
		if err != nil {
			return err
		}
		obs, err := r.ObserveScored(eng, img, expected)
		if err != nil {
			if contract.IsRedline(err) {
				_ = r.doTapKey(sess, bus, platform.VKEscape)
			}
			return err
		}
		cur := obs.URI
		if n, ok := r.nodeByURI[cur]; ok && n.Kind == NodeKindOverlay {
			if overlays, err = r.handleOverlay(sess, bus, cur, obs.MatchedAnchor, overlays, poll); err != nil {
				return err
			}
			continue
		}
		if cur == URIBlank || cur == URIBootLoading {
			if blankSince, blankNudged, err = r.handleBlankLoading(sess, bus, cur, target, pending, blankSince, blankNudged, poll); err != nil {
				return err
			}
			continue
		}
		blankSince, blankNudged = time.Time{}, false
		if cur == URIUnknown {
			if unknownSince, unwinds, err = r.handleUnknown(sess, bus, pending, unknownSince, unwinds, poll); err != nil {
				return err
			}
			continue
		}
		unknownSince, unwinds = time.Time{}, 0
		r.trackEdgeStall(img, cur, pending, edgeFails, &lastFP, &hasLastFP, &stuckFrames)
		r.commitTransition(cur, pending)
		pending = nil
		if r.isAtTarget(cur, target) {
			return nil
		}
		route, _, planErr := r.PlanRoute(r.qualifyCurrent(cur), target)
		if planErr != nil || len(route) == 0 {
			return planErr
		}
		edge := route[0]
		reached, err := r.executeEdge(eng, bus, img, edge)
		steps++
		if err != nil {
			return err
		}
		pending, expected = r.afterEdge(edge, reached)
		if err := r.doSleep(sess, max(poll, time.Duration(edge.TriggerParam.SettleMs)*time.Millisecond)); err != nil {
			return err
		}
	}
	return contract.NewFault(contract.ErrNavigationTimeout, fmt.Sprintf("failed to reach %s within %d steps", target, r.cfg.MaxRouteSteps))
}

func (r *Router) trackEdgeStall(img *image.RGBA, cur StateURI, pending *EdgeSpec, fails map[string]int, lastFP *[576]uint8, hasFP *bool, stuck *int) {
	fp := vision.Fingerprint32x18(img)
	if pending != nil && cur == pending.FromURI.Base() {
		ek := edgeKey(*pending)
		fails[ek]++
		if r.cfg.EdgeRetryLimit > 0 && fails[ek] >= r.cfg.EdgeRetryLimit {
			r.bannedEdges[ek] = true
		}
	}
	if *hasFP && vision.FingerprintL1(*lastFP, fp) <= r.topo.Globals.StuckFrameL1Max && pending != nil {
		*stuck++
		if r.cfg.StuckFrameLimit > 0 && *stuck >= r.cfg.StuckFrameLimit {
			r.bannedEdges[edgeKey(*pending)] = true
			*stuck = 0
		}
	} else {
		*stuck = 0
	}
	*lastFP, *hasFP = fp, true
}

func (r *Router) handleUnknown(sess *platform.Session, bus *platform.InputBus, pending *EdgeSpec, since time.Time, unwind int, poll time.Duration) (time.Time, int, error) {
	now := r.doNow()
	if since.IsZero() {
		since = now
	}
	if pending != nil {
		if ttlMs := max(pending.SplashTTLMs, r.cfg.SplashDefaultTTLMs); ttlMs > 0 && now.Sub(since) < time.Duration(ttlMs)*time.Millisecond {
			return since, unwind, r.doSleep(sess, poll)
		}
	}
	if unwind >= max(r.cfg.EscUnwindMaxSteps, 1) {
		return since, unwind, contract.NewFault(contract.ErrNavigationStuck, "unknown bright screen persisted after smart unwind")
	}
	unwind++
	switch unwind {
	case 1:
		xy := r.topo.Globals.OverlayDismissXY
		_ = r.doClickRef(sess, bus, xy[0], xy[1], r.topo.Globals.OverlayDismissAnchor, false)
	case 2:
		xy := r.topo.Globals.CloseXY
		_ = r.doClickRef(sess, bus, xy[0], xy[1], r.topo.Globals.CloseAnchor, true)
	default:
		_ = r.doTapKey(sess, bus, platform.VKEscape)
	}
	return since, unwind, r.doSleep(sess, poll)
}

func (r *Router) handleOverlay(sess *platform.Session, bus *platform.InputBus, cur StateURI, matched *vision.OCRLine, dismissals int, poll time.Duration) (int, error) {
	if dismissals >= r.cfg.MaxOverlayDismissals {
		return dismissals, contract.NewFault(contract.ErrNavigationStuck, fmt.Sprintf("exceeded max_overlay_dismissals on %s", cur))
	}
	dismissals++
	if cur == URIBootBilibiliLogin {
		return dismissals, r.doSleep(sess, poll)
	}
	if cur == URIBootMonthlyCard && matched != nil && !matched.Box.Empty() {
		c := matched.Box.Center()
		if err := r.doClickActual(sess, c.X, c.Y, false); err != nil {
			return dismissals, err
		}
		return dismissals, r.doSleep(sess, poll)
	}
	xy := r.topo.Globals.OverlayDismissXY
	if err := r.doClickRef(sess, bus, xy[0], xy[1], r.topo.Globals.OverlayDismissAnchor, false); err != nil {
		return dismissals, err
	}
	return dismissals, r.doSleep(sess, poll)
}

func (r *Router) handleBlankLoading(sess *platform.Session, bus *platform.InputBus, cur, target StateURI, pending *EdgeSpec, since time.Time, nudged bool, poll time.Duration) (time.Time, bool, error) {
	if since.IsZero() {
		since = r.doNow()
	}
	if r.cfg.BlankLoadingTTLS <= 0 {
		return since, nudged, contract.NewFault(contract.ErrNavigationTimeout, "blank loading TTL expired immediately")
	}
	ttlS := r.cfg.BlankLoadingTTLS
	if cur == URIBootLoading || (pending == nil && target.Base() == URIWorldIdle) {
		ttlS = max(r.cfg.BootLoadingTTLS, r.cfg.BlankLoadingTTLS)
	}
	ttl := time.Duration(ttlS * float64(time.Second))
	if now := r.doNow(); now.Sub(since) > ttl {
		if cur == URIBootLoading || nudged {
			return since, nudged, contract.NewFault(contract.ErrNavigationTimeout, fmt.Sprintf("loading/blank timed out heading to %s", target))
		}
		_ = r.doTapKey(sess, bus, platform.VKEscape)
		return now.Add(-ttl / 2), true, r.doSleep(sess, poll)
	}
	return since, nudged, r.doSleep(sess, poll)
}

func (r *Router) commitTransition(cur StateURI, pending *EdgeSpec) {
	if pending != nil && cur == pending.ToURI.Base() {
		if pending.ReplacesStackToWorld {
			r.stack = r.stack[:0]
		} else if pending.PushesHistory {
			r.stack = append(r.stack, pending.FromURI)
		}
		if pending.GrantsSpot != nil && *pending.GrantsSpot != "" {
			switch cur {
			case URIMenuMapPin:
				r.pinSpot = *pending.GrantsSpot
			case URIWorldIdle:
				r.worldSpot = *pending.GrantsSpot
			default:
			}
		} else if cur == URIWorldIdle && pending.ReplacesStackToWorld {
			r.worldSpot = ""
		}
	}
	if cur != URIMenuMapPin {
		r.pinSpot = ""
	}
}

func (r *Router) isAtTarget(cur, target StateURI) bool {
	spot := target.Spot()
	return cur == target.Base() && (spot == "" || (cur == URIWorldIdle && r.worldSpot == spot) || (cur == URIMenuMapPin && r.pinSpot == spot))
}

func (r *Router) qualifyCurrent(cur StateURI) StateURI {
	spot := ""
	switch cur {
	case URIWorldIdle:
		spot = r.worldSpot
	case URIMenuMapPin:
		spot = r.pinSpot
	default:
	}
	if spot != "" {
		return StateURI(fmt.Sprintf("%s@%s", cur, spot))
	}
	return cur
}

func (r *Router) afterEdge(edge EdgeSpec, reached bool) (*EdgeSpec, []StateURI) {
	if (edge.TriggerKind == "c3_approach" || edge.TriggerKind == "approach") && !reached {
		r.worldSpot = ""
		return nil, []StateURI{URIWorldIdle}
	}
	eCopy := edge
	return &eCopy, edge.ExpectedURIs
}

func (r *Router) executeEdge(eng *vision.Engine, bus *platform.InputBus, curImg *image.RGBA, edge EdgeSpec) (bool, error) {
	sess, p := eng.Session(), edge.TriggerParam
	switch edge.TriggerKind {
	case "overlay_wait":
		return true, r.doSleep(sess, time.Duration(max(r.cfg.PollIntervalMs, 1))*time.Millisecond)
	case "click", "home_shortcut", "pin_travel", "fast_travel":
		return r.executeClickEdge(eng, bus, curImg, edge)
	case "key", "esc_pop":
		keyName := p.Key
		if keyName == "" {
			keyName = "ESC"
		}
		vk, ok := platform.ResolveVK(keyName)
		if !ok {
			return false, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown key %q in topology", keyName))
		}
		return true, r.doTapKey(sess, bus, vk)
	case "approach", "c3_approach":
		return r.executeApproachEdge(eng, bus, p)
	default:
		return false, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unsupported edge trigger_kind %q", edge.TriggerKind))
	}
}

func (r *Router) executeClickEdge(eng *vision.Engine, bus *platform.InputBus, curImg *image.RGBA, edge EdgeSpec) (bool, error) {
	sess, p := eng.Session(), edge.TriggerParam
	anchor := p.Anchor
	if anchor == "" {
		anchor = contract.AnchorCenter
	}
	allowRedline := p.AllowRedline || (p.XY != nil && (*p.XY == r.topo.Globals.HomeXY || *p.XY == r.topo.Globals.CloseXY))
	if len(p.ClickKeywords) > 0 && p.ClickROI != nil {
		roi, roiAnchor := contract.RectFromArray(*p.ClickROI), anchor
		if roi.W >= r.topo.ReferenceResolution[0] {
			roiAnchor = contract.AnchorProportional
		}
		if ln, _, ok := eng.MatchKeywords(curImg, roi, roiAnchor, p.ClickKeywords); ok && !ln.Box.Empty() {
			return true, r.clickMatchedLine(sess, curImg, ln, p.ClickOffsetY, allowRedline)
		}
		_ = r.doSleep(sess, max(time.Duration(max(r.cfg.PollIntervalMs, 1))*time.Millisecond/2, time.Millisecond))
		if retryImg, cErr := r.doCapture(sess); cErr == nil && retryImg != nil {
			if ln, _, ok := eng.MatchKeywords(retryImg, roi, roiAnchor, p.ClickKeywords); ok && !ln.Box.Empty() {
				return true, r.clickMatchedLine(sess, retryImg, ln, p.ClickOffsetY, allowRedline)
			}
		}
	}
	if p.XY == nil {
		return false, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("edge %s->%s missing trigger xy", edge.FromURI, edge.ToURI))
	}
	return true, r.doClickRef(sess, bus, p.XY[0], p.XY[1], anchor, allowRedline)
}

func (r *Router) executeApproachEdge(eng *vision.Engine, bus *platform.InputBus, p TriggerParam) (bool, error) {
	skillName := p.Skill
	if skillName == "" {
		skillName = p.ApproachSkill
	}
	if r.approachFn != nil {
		return true, r.approachFn(skillName)
	}
	sess, lay := eng.Session(), c3.DefaultLayout()
	act := c3.NewActuators(bus, sess.Config().C3, lay)
	homing := c3.NewWorldMarkerHomingSkill(eng, act, c3.NewCameraServo(act, c3.NewCompassSensor(lay), sess.Config().C3.Camera, sess.Paths().UserDataDir), sess.Config().C3)
	terms, stepMs := r.approach.DefaultTerms, sess.Config().C3.Locomotion.StepHoldMs
	if sk, ok := r.approach.Skills[skillName]; ok {
		terms = sk.Terms
		if sk.StepMs > 0 {
			stepMs = sk.StepMs
		}
	}
	return homing.Run(sess, c3.HomingOptions{
		InteractROI: contract.RectFromArray(r.approach.InteractPromptROI.Box), InteractAnchor: r.approach.InteractPromptROI.Anchor,
		InteractTerms: terms, FloatingROI: contract.RectFromArray(r.approach.FloatingMarkerROI.Box), StepHoldMs: stepMs,
	})
}

func (r *Router) clickMatchedLine(sess *platform.Session, img *image.RGBA, ln vision.OCRLine, offsetY int, allowRedline bool) error {
	b, c := img.Bounds(), ln.Box.Center()
	cx, cy := c.X, c.Y
	if offsetY != 0 {
		cy += int(float64(offsetY) * float64(b.Dy()) / float64(max(r.topo.ReferenceResolution[1], 1)))
	}
	if b.Dx() > 2 && b.Dy() > 2 {
		cx, cy = min(max(cx, 1), b.Dx()-2), min(max(cy, 1), b.Dy()-2)
	}
	return r.doClickActual(sess, cx, cy, allowRedline)
}

func (r *Router) doCapture(s *platform.Session) (*image.RGBA, error) {
	if r.captureFn != nil {
		return r.captureFn()
	}
	return s.Capture()
}
func (r *Router) doClickRef(s *platform.Session, b *platform.InputBus, x, y int, a contract.AnchorMode, red bool) error {
	if r.clickRefFn != nil {
		return r.clickRefFn(x, y, a, red)
	}
	return b.ClickRef(s, x, y, a, red)
}
func (r *Router) doClickActual(s *platform.Session, x, y int, red bool) error {
	if r.clickActualFn != nil {
		return r.clickActualFn(x, y, red)
	}
	return s.ClickActual(x, y, red)
}
func (r *Router) doTapKey(s *platform.Session, b *platform.InputBus, vk int) error {
	if r.tapKeyFn != nil {
		return r.tapKeyFn(vk)
	}
	return b.TapKey(s, vk, 0)
}
func (r *Router) doSleep(s *platform.Session, d time.Duration) error {
	if r.sleepFn != nil {
		return r.sleepFn(d)
	}
	return s.SleepInterruptible(d)
}
func (r *Router) doNow() time.Time {
	if r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

type dijkstraItem struct {
	base StateURI
	spot string
	cost float64
}
type dijkstraHeap []dijkstraItem

func (h dijkstraHeap) Len() int           { return len(h) }
func (h dijkstraHeap) Less(i, j int) bool { return h[i].cost < h[j].cost }
func (h dijkstraHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *dijkstraHeap) Push(x any)        { *h = append(*h, x.(dijkstraItem)) }
func (h *dijkstraHeap) Pop() any          { old := *h; it := old[len(old)-1]; *h = old[:len(old)-1]; return it }
