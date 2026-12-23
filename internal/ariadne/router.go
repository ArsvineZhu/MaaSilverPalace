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
	topo       Topology
	approach   ApproachConfig
	cfg        config.NavigationConfig
	nodeByURI  map[StateURI]NodeSpec
	outEdges   map[StateURI][]EdgeSpec
	stack      []StateURI
	worldSpot  string
	pinSpot    string
	approachFn ApproachFunc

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
		topo:      topo,
		approach:  appr,
		cfg:       cfg,
		nodeByURI: make(map[StateURI]NodeSpec, len(topo.Nodes)),
		outEdges:  make(map[StateURI][]EdgeSpec, len(topo.Nodes)),
	}
	for _, n := range topo.Nodes {
		r.nodeByURI[n.URI] = n
	}
	for _, e := range topo.Edges {
		r.outEdges[e.FromURI] = append(r.outEdges[e.FromURI], e)
	}

	// Synthesize universal stack_view Home shortcut edges -> sp://world/idle and ESC unwind edges.
	homeXY := topo.Globals.HomeXY
	for _, n := range topo.Nodes {
		switch n.URI {
		case URIMenuRootP1, URIMenuRootP2:
			continue
		case URIMenuSettings:
			r.outEdges[n.URI] = append(r.outEdges[n.URI], EdgeSpec{
				FromURI:      n.URI,
				ToURI:        URIMenuRootP1,
				TriggerKind:  "esc_pop",
				CostKey:      "cost_2d_click",
				TriggerParam: TriggerParam{Key: "ESC"},
				ExpectedURIs: []StateURI{URIMenuRootP1},
			})
		case URIBootBilibiliLogin:
			r.outEdges[n.URI] = append(r.outEdges[n.URI], EdgeSpec{
				FromURI:      n.URI,
				ToURI:        URIBootLogin,
				TriggerKind:  "overlay_wait",
				CostKey:      "cost_2d_click",
				ExpectedURIs: []StateURI{URIBootLogin},
			})
		default:
			if n.Kind == NodeKindStackView && !hasDirectEdge(r.outEdges[n.URI], URIWorldIdle) {
				xyCopy := homeXY
				r.outEdges[n.URI] = append(r.outEdges[n.URI], EdgeSpec{
					FromURI:              n.URI,
					ToURI:                URIWorldIdle,
					TriggerKind:          "home_shortcut",
					CostKey:              "cost_home_shortcut",
					TriggerParam:         TriggerParam{XY: &xyCopy, Anchor: topo.Globals.HomeAnchor, AllowRedline: true},
					ExpectedURIs:         []StateURI{URIWorldIdle},
					ReplacesStackToWorld: true,
				})
			}
		}
	}
	return r, nil
}

func hasDirectEdge(edges []EdgeSpec, target StateURI) bool {
	for _, e := range edges {
		if e.ToURI == target {
			return true
		}
	}
	return false
}

func (r *Router) WithApproachFunc(fn ApproachFunc) *Router {
	r.approachFn = fn
	return r
}

func (r *Router) CurrentSpot() string { return r.worldSpot }

func (r *Router) PlanRoute(from, target StateURI) ([]EdgeSpec, float64, error) {
	if !target.Valid() {
		return nil, 0, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("invalid StateURI %q", target))
	}
	if from == target || (target.Spot() == "" && from.Base() == target.Base()) {
		return nil, 0, nil
	}

	type stateKey struct {
		base StateURI
		spot string
	}
	start := stateKey{base: from.Base(), spot: from.Spot()}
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

	dist := map[stateKey]float64{start: 0}
	type prevEntry struct {
		parent stateKey
		edge   EdgeSpec
	}
	prev := map[stateKey]prevEntry{}
	pq := &dijkstraHeap{{key: start, base: start.base, spot: start.spot, cost: 0}}
	heap.Init(pq)

	var goalReached *stateKey
	for pq.Len() > 0 {
		item := heap.Pop(pq).(dijkstraItem)
		cur := stateKey{base: item.base, spot: item.spot}
		if d, ok := dist[cur]; ok && item.cost > d {
			continue
		}
		if cur.base == goalBase && (goalSpot == "" || cur.spot == goalSpot) {
			goalReached = &cur
			break
		}

		var candidates []EdgeSpec
		candidates = append(candidates, r.outEdges[cur.base]...)
		if cur.spot != "" {
			qualified := StateURI(fmt.Sprintf("%s@%s", cur.base, cur.spot))
			candidates = append(candidates, r.outEdges[qualified]...)
		}

		for _, edge := range candidates {
			nextBase, nextSpot := edge.ToURI.Split()
			if edge.GrantsSpot != nil && *edge.GrantsSpot != "" {
				nextSpot = *edge.GrantsSpot
			}
			nxt := stateKey{base: nextBase, spot: nextSpot}
			w := r.cfg.CostByKey(edge.CostKey)
			newCost := item.cost + w
			if old, seen := dist[nxt]; !seen || newCost < old {
				dist[nxt] = newCost
				prev[nxt] = prevEntry{parent: cur, edge: edge}
				heap.Push(pq, dijkstraItem{key: nxt, base: nxt.base, spot: nxt.spot, cost: newCost})
			}
		}
	}

	if goalReached == nil {
		return nil, 0, contract.NewFault(contract.ErrNavigationStuck, fmt.Sprintf("no Ariadne route from %s to %s", from, target))
	}
	var path []EdgeSpec
	cur := *goalReached
	for cur != start {
		pe := prev[cur]
		path = append(path, pe.edge)
		cur = pe.parent
		if len(path) > max(r.cfg.MaxRouteSteps, 1) {
			return nil, 0, contract.NewFault(contract.ErrNavigationStuck, "route exceeded max_route_steps")
		}
	}
	slices.Reverse(path)
	return path, dist[*goalReached], nil
}

func (r *Router) Observe(eng *vision.Engine, img *image.RGBA, expected []StateURI) (StateURI, error) {
	uri, _, err := r.observeDetail(eng, img, expected)
	return uri, err
}

func (r *Router) observeDetail(eng *vision.Engine, img *image.RGBA, expected []StateURI) (StateURI, *vision.OCRLine, error) {
	if img == nil {
		var err error
		img, err = r.doCapture(eng.Session())
		if err != nil {
			return URIBlank, nil, err
		}
	}
	full := contract.Rect{X: 0, Y: 0, W: img.Bounds().Dx(), H: img.Bounds().Dy()}
	if vision.MeanLuma(img, full) < r.cfg.BlankLumaMax {
		return URIBlank, nil, nil
	}
	for _, n := range r.topo.Nodes {
		if n.Kind == NodeKindTrap {
			if _, ok := r.matchNodeLine(eng, img, n); ok {
				return n.URI, nil, contract.NewFault(contract.ErrSafetyRedlineBlocked, "detected stamina refill/purchase trap modal")
			}
		}
	}
	for _, n := range r.topo.Nodes {
		if n.Kind == NodeKindOverlay {
			if ln, ok := r.matchNodeLine(eng, img, n); ok {
				return n.URI, &ln, nil
			}
		}
	}
	checked := map[StateURI]bool{}
	for _, exp := range expected {
		base := exp.Base()
		checked[base] = true
		if n, ok := r.nodeByURI[base]; ok && n.Kind.IsNavigable() {
			if ln, hit := r.matchNodeLine(eng, img, n); hit {
				return base, &ln, nil
			}
		}
	}
	for _, n := range r.topo.Nodes {
		if n.Kind.IsNavigable() && !checked[n.URI] {
			if ln, hit := r.matchNodeLine(eng, img, n); hit {
				return n.URI, &ln, nil
			}
		}
	}
	return URIBlank, nil, nil
}

func (r *Router) Goto(eng *vision.Engine, bus *platform.InputBus, target StateURI) error {
	sess := eng.Session()
	if !target.Valid() {
		return contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("invalid Ariadne target URI %q", target))
	}
	poll := time.Duration(max(r.cfg.PollIntervalMs, 1)) * time.Millisecond
	maxSteps := max(r.cfg.MaxRouteSteps, 1)
	var expected []StateURI
	var pendingEdge *EdgeSpec
	overlayDismissals := 0
	blankSince := time.Time{}
	blankNudged := false
	steps := 0

	for steps < maxSteps {
		if sess != nil && sess.Stopping() {
			return contract.NewFault(contract.ErrCancelled, "navigation stopped")
		}
		img, err := r.doCapture(sess)
		if err != nil {
			return err
		}
		cur, matchedLine, err := r.observeDetail(eng, img, expected)
		if err != nil {
			if contract.IsRedline(err) {
				_ = r.doTapKey(sess, bus, platform.VKEscape, 0)
			}
			return err
		}

		if n, ok := r.nodeByURI[cur]; ok && n.Kind == NodeKindOverlay {
			overlayDismissals, err = r.handleOverlay(sess, bus, cur, matchedLine, overlayDismissals, poll)
			if err != nil {
				return err
			}
			continue
		}

		if cur == URIBlank || cur == URIBootLoading {
			blankSince, blankNudged, err = r.handleBlankLoading(sess, bus, cur, target, pendingEdge, blankSince, blankNudged, poll)
			if err != nil {
				return err
			}
			continue
		}
		blankSince = time.Time{}
		blankNudged = false

		r.commitTransition(cur, pendingEdge)
		pendingEdge = nil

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
		pendingEdge, expected = r.afterEdge(edge, reached)
		wait := max(poll, time.Duration(edge.TriggerParam.SettleMs)*time.Millisecond)
		if err := r.doSleep(sess, wait); err != nil {
			return err
		}
	}
	return contract.NewFault(contract.ErrNavigationTimeout, fmt.Sprintf("failed to reach %s within %d steps", target, r.cfg.MaxRouteSteps))
}

func (r *Router) handleOverlay(sess *platform.Session, bus *platform.InputBus, cur StateURI, matchedLine *vision.OCRLine, dismissals int, poll time.Duration) (int, error) {
	if dismissals >= r.cfg.MaxOverlayDismissals {
		return dismissals, contract.NewFault(contract.ErrNavigationStuck, fmt.Sprintf("exceeded max_overlay_dismissals on %s", cur))
	}
	dismissals++
	if cur == URIBootBilibiliLogin {
		return dismissals, r.doSleep(sess, poll)
	}
	if cur == URIBootMonthlyCard && matchedLine != nil && !matchedLine.Box.Empty() {
		c := matchedLine.Box.Center()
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

func (r *Router) handleBlankLoading(
	sess *platform.Session,
	bus *platform.InputBus,
	cur, target StateURI,
	pendingEdge *EdgeSpec,
	blankSince time.Time,
	blankNudged bool,
	poll time.Duration,
) (time.Time, bool, error) {
	if blankSince.IsZero() {
		blankSince = r.doNow()
	}
	if r.cfg.BlankLoadingTTLS <= 0 {
		return blankSince, blankNudged, contract.NewFault(contract.ErrNavigationTimeout, "blank loading TTL expired immediately")
	}
	ttlSeconds := r.cfg.BlankLoadingTTLS
	if cur == URIBootLoading || (pendingEdge == nil && target.Base() == URIWorldIdle) {
		ttlSeconds = max(r.cfg.BootLoadingTTLS, r.cfg.BlankLoadingTTLS)
	}
	ttl := time.Duration(ttlSeconds * float64(time.Second))
	now := r.doNow()
	if now.Sub(blankSince) > ttl {
		if cur == URIBootLoading || blankNudged {
			return blankSince, blankNudged, contract.NewFault(contract.ErrNavigationTimeout, fmt.Sprintf("loading/blank timed out heading to %s", target))
		}
		_ = r.doTapKey(sess, bus, platform.VKEscape, 0)
		blankNudged = true
		blankSince = now.Add(-ttl / 2)
	}
	return blankSince, blankNudged, r.doSleep(sess, poll)
}

func (r *Router) commitTransition(cur StateURI, pendingEdge *EdgeSpec) {
	if pendingEdge != nil && cur == pendingEdge.ToURI.Base() {
		if pendingEdge.ReplacesStackToWorld {
			r.stack = r.stack[:0]
		} else if pendingEdge.PushesHistory {
			r.stack = append(r.stack, pendingEdge.FromURI)
		}
		if pendingEdge.GrantsSpot != nil && *pendingEdge.GrantsSpot != "" {
			switch cur {
			case URIMenuMapPin:
				r.pinSpot = *pendingEdge.GrantsSpot
			case URIWorldIdle:
				r.worldSpot = *pendingEdge.GrantsSpot
			default:
			}
		} else if cur == URIWorldIdle && pendingEdge.ReplacesStackToWorld {
			r.worldSpot = ""
		}
	}
	if cur != URIMenuMapPin {
		r.pinSpot = ""
	}
}

func (r *Router) isAtTarget(cur, target StateURI) bool {
	if cur != target.Base() {
		return false
	}
	spot := target.Spot()
	return spot == "" || (cur == URIWorldIdle && r.worldSpot == spot) || (cur == URIMenuMapPin && r.pinSpot == spot)
}

func (r *Router) qualifyCurrent(cur StateURI) StateURI {
	if cur == URIWorldIdle && r.worldSpot != "" {
		return StateURI(fmt.Sprintf("%s@%s", cur, r.worldSpot))
	}
	if cur == URIMenuMapPin && r.pinSpot != "" {
		return StateURI(fmt.Sprintf("%s@%s", cur, r.pinSpot))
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
	sess := eng.Session()
	p := edge.TriggerParam
	switch edge.TriggerKind {
	case "overlay_wait":
		return true, r.doSleep(sess, time.Duration(max(r.cfg.PollIntervalMs, 1))*time.Millisecond)

	case "click", "home_shortcut", "pin_travel", "fast_travel":
		anchor := p.Anchor
		if anchor == "" {
			anchor = contract.AnchorCenter
		}
		allowRedline := p.AllowRedline
		if p.XY != nil {
			allowRedline = allowRedline || r.isVerifiedSafeTopRight(*p.XY)
		}
		if len(p.ClickKeywords) > 0 && p.ClickROI != nil {
			roi := contract.RectFromArray(*p.ClickROI)
			roiAnchor := anchor
			if roi.W >= r.topo.ReferenceResolution[0] {
				roiAnchor = contract.AnchorProportional
			}
			if ln, _, ok := eng.MatchKeywords(curImg, roi, roiAnchor, p.ClickKeywords); ok && !ln.Box.Empty() {
				return true, r.clickMatchedLine(sess, curImg, ln, p.ClickOffsetY, allowRedline)
			}
			retryWait := max(time.Duration(max(r.cfg.PollIntervalMs, 1))*time.Millisecond/2, time.Millisecond)
			if err := r.doSleep(sess, retryWait); err != nil {
				return false, err
			}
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

	case "key", "esc_pop":
		keyName := p.Key
		if keyName == "" {
			keyName = "ESC"
		}
		vk, ok := platform.ResolveVK(keyName)
		if !ok {
			return false, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unknown key %q in topology", keyName))
		}
		return true, r.doTapKey(sess, bus, vk, 0)

	case "approach", "c3_approach":
		skillName := p.Skill
		if skillName == "" {
			skillName = p.ApproachSkill
		}
		if r.approachFn != nil {
			if err := r.approachFn(skillName); err != nil {
				return false, err
			}
			return true, nil
		}
		lay := c3.DefaultLayout()
		act := c3.NewActuators(bus, sess.Config().C3, lay)
		servo := c3.NewCameraServo(act, c3.NewCompassSensor(lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
		homing := c3.NewWorldMarkerHomingSkill(eng, act, servo, sess.Config().C3)
		terms := r.approach.DefaultTerms
		stepMs := sess.Config().C3.Locomotion.StepHoldMs
		if sk, ok := r.approach.Skills[skillName]; ok {
			terms = sk.Terms
			if sk.StepMs > 0 {
				stepMs = sk.StepMs
			}
		}
		return homing.Run(sess, c3.HomingOptions{
			InteractROI:    contract.RectFromArray(r.approach.InteractPromptROI.Box),
			InteractAnchor: r.approach.InteractPromptROI.Anchor,
			InteractTerms:  terms,
			FloatingROI:    contract.RectFromArray(r.approach.FloatingMarkerROI.Box),
			StepHoldMs:     stepMs,
		})

	default:
		return false, contract.NewFault(contract.ErrConfigInvalid, fmt.Sprintf("unsupported edge trigger_kind %q", edge.TriggerKind))
	}
}

func (r *Router) clickMatchedLine(sess *platform.Session, img *image.RGBA, ln vision.OCRLine, offsetY int, allowRedline bool) error {
	b := img.Bounds()
	c := ln.Box.Center()
	cx, cy := c.X, c.Y
	if offsetY != 0 {
		scaleY := float64(b.Dy()) / float64(max(r.topo.ReferenceResolution[1], 1))
		cy = int(float64(cy) + float64(offsetY)*scaleY)
	}
	if b.Dx() > 2 {
		cx = min(max(cx, 1), b.Dx()-2)
	}
	if b.Dy() > 2 {
		cy = min(max(cy, 1), b.Dy()-2)
	}
	return r.doClickActual(sess, cx, cy, allowRedline)
}

func (r *Router) doCapture(sess *platform.Session) (*image.RGBA, error) {
	if r.captureFn != nil {
		return r.captureFn()
	}
	return sess.Capture()
}

func (r *Router) doClickRef(sess *platform.Session, bus *platform.InputBus, x, y int, anchor contract.AnchorMode, allowRedline bool) error {
	if r.clickRefFn != nil {
		return r.clickRefFn(x, y, anchor, allowRedline)
	}
	return bus.ClickRef(sess, x, y, anchor, allowRedline)
}

func (r *Router) doClickActual(sess *platform.Session, x, y int, allowRedline bool) error {
	if r.clickActualFn != nil {
		return r.clickActualFn(x, y, allowRedline)
	}
	return sess.ClickActual(x, y, allowRedline)
}

func (r *Router) doTapKey(sess *platform.Session, bus *platform.InputBus, vk, holdMs int) error {
	if r.tapKeyFn != nil {
		return r.tapKeyFn(vk)
	}
	return bus.TapKey(sess, vk, holdMs)
}

func (r *Router) doSleep(sess *platform.Session, d time.Duration) error {
	if r.sleepFn != nil {
		return r.sleepFn(d)
	}
	return sess.SleepInterruptible(d)
}

func (r *Router) doNow() time.Time {
	if r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

func (r *Router) isVerifiedSafeTopRight(xy [2]int) bool {
	return (xy[0] == r.topo.Globals.HomeXY[0] && xy[1] == r.topo.Globals.HomeXY[1]) ||
		(xy[0] == r.topo.Globals.CloseXY[0] && xy[1] == r.topo.Globals.CloseXY[1])
}

func (r *Router) matchNodeLine(eng *vision.Engine, img *image.RGBA, n NodeSpec) (vision.OCRLine, bool) {
	rc, hasROI := n.Rect()
	if !hasROI || len(n.Keywords) == 0 {
		return vision.OCRLine{}, false
	}
	ln, _, hit := eng.MatchKeywords(img, rc, n.Anchor, n.Keywords)
	return ln, hit
}

type dijkstraItem struct {
	key  any
	base StateURI
	spot string
	cost float64
}

type dijkstraHeap []dijkstraItem

func (h dijkstraHeap) Len() int           { return len(h) }
func (h dijkstraHeap) Less(i, j int) bool { return h[i].cost < h[j].cost }
func (h dijkstraHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *dijkstraHeap) Push(x any)        { *h = append(*h, x.(dijkstraItem)) }
func (h *dijkstraHeap) Pop() any {
	old := *h
	n := len(old)
	it := old[n-1]
	*h = old[:n-1]
	return it
}
