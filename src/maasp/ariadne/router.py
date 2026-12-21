from __future__ import annotations

import heapq
import json
import time
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Protocol

import numpy as np

from maasp.c3 import ApproachOutcome, ApproachSkill
from maasp.platform import (
    AnchorMode,
    Box,
    ErrorCode,
    InputBusProtocol,
    MaaSPError,
    Point,
    load_registry,
)
from maasp.vision import LocaleChain, RoiSpec, TextHit

from .history import NavigationStack
from .uri import (
    URI_BLANK,
    URI_WORLD_IDLE,
    NodeKind,
    StateURI,
    TransitionEdge,
    TriggerKind,
    resolve_navigation_target,
)


class VisionPort(Protocol):
    """Structural visual gateway contract satisfied by ``VisionEngine``."""

    @property
    def locales(self) -> LocaleChain: ...

    def bind_frame(self, frame_bgr: np.ndarray, /) -> Any: ...

    def find_text(self, target: Any, terms: Any, *, roi: RoiSpec | None = None) -> TextHit | Any | None: ...
    def has_text(self, target: Any, terms: Any, *, roi: RoiSpec | None = None) -> bool: ...


VK_MAP: dict[str, int] = {
    "ESC": 0x1B,
    "E": 0x45,
    "Q": 0x51,
    "F": 0x46,
    "F1": 0x70,
    "F2": 0x71,
    "F3": 0x72,
    "F4": 0x73,
    "SPACE": 0x20,
    "ENTER": 0x0D,
}
DEFAULT_TOPOLOGY_PATH = Path(__file__).with_name("topology.json")


@dataclass(frozen=True, slots=True)
class TopologyNode:
    """Single node definition loaded from ``topology.json`` with open N-locale keywords."""

    uri: StateURI
    kind: NodeKind
    roi: RoiSpec | None
    keywords: dict[str, tuple[str, ...]] = field(default_factory=dict)


@dataclass(frozen=True, slots=True)
class ObservedState:
    """Result of observing one frame via ``AriadneRouter.observe``."""

    uri: StateURI
    kind: NodeKind
    confidence: float = 1.0
    frame_context: Any | None = None
    matched_text: str = ""


@dataclass(frozen=True, slots=True)
class Topology:
    """Loaded navigation graph definition (nodes, edges, and global anchor coordinates)."""

    reference_resolution: tuple[int, int]
    home_xy: Point
    home_anchor: AnchorMode
    close_xy: Point
    close_anchor: AnchorMode
    unstuck_xy: Point
    unstuck_anchor: AnchorMode
    overlay_dismiss_xy: Point
    overlay_dismiss_anchor: AnchorMode
    nodes: tuple[TopologyNode, ...]
    edges: tuple[TransitionEdge, ...]
    cost_2d_click: float
    cost_home_shortcut: float
    cost_fast_travel: float
    cost_3c_approach: float

    def node_map(self) -> dict[StateURI, TopologyNode]:
        return {node.uri: node for node in self.nodes}


def _parse_keywords(raw: Mapping[str, Any] | None) -> dict[str, tuple[str, ...]]:
    if not raw:
        return {}
    return {
        str(loc): tuple(str(t) for t in terms)
        for loc, terms in raw.items()
        if isinstance(terms, Sequence) and not isinstance(terms, (str, bytes))
    }


def _parse_box(raw: Sequence[Any] | None) -> Box | None:
    if raw is None or len(raw) != 4:
        return None
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def load_topology(path: Path | None = None, *, nav_config: Any | None = None) -> Topology:
    """Load and validate ``topology.json`` with edge weights resolved from ``config/registry.toml``."""
    cfg = nav_config if nav_config is not None else load_registry().navigation
    data = json.loads((path if path is not None else DEFAULT_TOPOLOGY_PATH).read_text(encoding="utf-8"))
    ref_raw = data.get("reference_resolution", [1280, 720])
    globs = data.get("globals", {})

    def pt(k: str) -> tuple[int, int]:
        return (int(globs[k][0]), int(globs[k][1]))

    nodes: list[TopologyNode] = []
    for raw_node in data.get("nodes", []):
        uri = StateURI.parse(str(raw_node["uri"]))
        anchor = AnchorMode(str(raw_node.get("anchor", AnchorMode.PROPORTIONAL.value)))
        box = _parse_box(raw_node.get("roi"))
        roi = RoiSpec(box=box, anchor=anchor, label=uri.raw) if box is not None else None
        nodes.append(
            TopologyNode(uri, NodeKind(str(raw_node["kind"])), roi, _parse_keywords(raw_node.get("keywords")))
        )

    cost_table: dict[str, float] = {
        "cost_2d_click": float(cfg.cost_2d_click),
        "cost_home_shortcut": float(cfg.cost_home_shortcut),
        "cost_fast_travel": float(cfg.cost_fast_travel),
        "cost_3c_approach": float(cfg.cost_3c_approach),
    }
    edges: list[TransitionEdge] = []
    for raw_edge in data.get("edges", []):
        cost_key = raw_edge.get("cost_key")
        cost = cost_table[str(cost_key)] if cost_key is not None else float(raw_edge["cost"])
        raw_spot = raw_edge.get("grants_spot")
        edges.append(
            TransitionEdge(
                from_uri=StateURI.parse(str(raw_edge["from_uri"])),
                to_uri=StateURI.parse(str(raw_edge["to_uri"])),
                trigger_kind=TriggerKind(str(raw_edge["trigger_kind"])),
                cost=cost,
                trigger_param=dict(raw_edge.get("trigger_param", {})),
                expected_uris=tuple(StateURI.parse(str(u)) for u in raw_edge.get("expected_uris", ())),
                pushes_history=bool(raw_edge.get("pushes_history", False)),
                replaces_stack_to_world=bool(raw_edge.get("replaces_stack_to_world", False)),
                grants_spot=str(raw_spot) if raw_spot is not None else None,
            )
        )

    return Topology(
        reference_resolution=(int(ref_raw[0]), int(ref_raw[1])),
        home_xy=pt("home_xy"),
        home_anchor=AnchorMode(str(globs.get("home_anchor", AnchorMode.RIGHT.value))),
        close_xy=pt("close_xy"),
        close_anchor=AnchorMode(str(globs.get("close_anchor", AnchorMode.RIGHT.value))),
        unstuck_xy=pt("unstuck_xy"),
        unstuck_anchor=AnchorMode(str(globs.get("unstuck_anchor", AnchorMode.CENTER.value))),
        overlay_dismiss_xy=pt("overlay_dismiss_xy"),
        overlay_dismiss_anchor=AnchorMode(str(globs.get("overlay_dismiss_anchor", AnchorMode.CENTER.value))),
        nodes=tuple(nodes),
        edges=tuple(edges),
        **cost_table,
    )


class AriadneRouter:
    """Weighted Dijkstra graph navigator with two-speed observation and reactive re-planning."""

    def __init__(
        self,
        vision: VisionPort,
        bus: InputBusProtocol,
        *,
        topology: Topology | None = None,
        stack: NavigationStack | None = None,
        approach_skill: Callable[[Mapping[str, Any]], Any] | ApproachSkill | None = None,
        poll_interval_ms: int | None = None,
        max_route_steps: int | None = None,
        blank_loading_ttl_s: float | None = None,
        max_overlay_dismissals: int | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
        monotonic_fn: Callable[[], float] = time.monotonic,
    ) -> None:
        nav_cfg = load_registry().navigation
        self._vision = vision
        self._bus = bus
        self._topology = topology if topology is not None else load_topology(nav_config=nav_cfg)
        self._node_map = self._topology.node_map()
        self._stack = stack if stack is not None else NavigationStack()
        self._approach_skill = approach_skill
        self._poll_interval_ms = int(
            nav_cfg.poll_interval_ms if poll_interval_ms is None else poll_interval_ms
        )
        self._max_route_steps = int(nav_cfg.max_route_steps if max_route_steps is None else max_route_steps)
        self._blank_loading_ttl_s = float(
            nav_cfg.blank_loading_ttl_s if blank_loading_ttl_s is None else blank_loading_ttl_s
        )
        self._max_overlay_dismissals = int(
            nav_cfg.max_overlay_dismissals if max_overlay_dismissals is None else max_overlay_dismissals
        )
        self._sleep = sleep_fn
        self._monotonic = monotonic_fn

    @property
    def topology(self) -> Topology:
        return self._topology

    @property
    def stack(self) -> NavigationStack:
        return self._stack

    def _match_node(self, ctx: Any, node: TopologyNode) -> ObservedState | None:
        if (
            not node.roi
            or not node.keywords
            or (hit := self._vision.find_text(ctx, node.keywords, roi=node.roi)) is None
        ):
            return None
        u, k, t = self._stack.effective_uri(node.uri), node.kind, str(getattr(hit, "text", ""))
        return ObservedState(u, k, frame_context=ctx, matched_text=t)

    def observe(self, frame: np.ndarray, *, expected: Sequence[StateURI] = ()) -> ObservedState:
        """Two-speed hot/cold observation binding a single ``FrameContext`` per frame."""
        ctx = self._vision.bind_frame(frame)
        seen: set[StateURI] = set()

        for guard_kind in (NodeKind.TRAP, NodeKind.OVERLAY, NodeKind.BLANK):
            for node in self._topology.nodes:
                if node.kind == guard_kind:
                    seen.add(node.uri)
                    if (obs := self._match_node(ctx, node)) is not None:
                        return obs

        for uri in expected:
            node = self._node_map.get(uri.base_uri)
            if node is not None and node.uri not in seen:
                seen.add(node.uri)
                if (obs := self._match_node(ctx, node)) is not None:
                    return obs

        for node in self._topology.nodes:
            if node.uri not in seen and (obs := self._match_node(ctx, node)) is not None:
                return obs

        return ObservedState(uri=URI_BLANK, kind=NodeKind.BLANK, confidence=0.0, frame_context=ctx)

    def _outgoing_edges(self, current: StateURI) -> list[TransitionEdge]:
        edges: list[TransitionEdge] = [e for e in self._topology.edges if current.matches(e.from_uri)]

        node = self._node_map.get(current.base_uri)
        if node is not None and node.kind == NodeKind.STACK_VIEW:
            parent = self._stack.parent_for(current)
            if parent is not None and parent != current.base_uri:
                edges.append(
                    TransitionEdge(
                        from_uri=current,
                        to_uri=parent,
                        trigger_kind=TriggerKind.ESC_POP,
                        cost=self._topology.cost_2d_click,
                        trigger_param={"key": "ESC"},
                        expected_uris=(parent,),
                        replaces_stack_to_world=(parent.base_uri == URI_WORLD_IDLE),
                    )
                )

        if current.is_menu and not current.is_menu_root:
            edges.append(
                TransitionEdge(
                    from_uri=current,
                    to_uri=URI_WORLD_IDLE,
                    trigger_kind=TriggerKind.HOME_SHORTCUT,
                    cost=self._topology.cost_home_shortcut,
                    trigger_param={
                        "xy": list(self._topology.home_xy),
                        "anchor": self._topology.home_anchor.value,
                    },
                    expected_uris=(URI_WORLD_IDLE,),
                    replaces_stack_to_world=True,
                )
            )
        return edges

    def plan_route(self, current: StateURI, target: StateURI) -> tuple[TransitionEdge, ...]:
        """Compute the minimum-cost path from ``current`` to ``target`` using Dijkstra."""
        if current.matches(target):
            return ()

        heap: list[tuple[float, int, StateURI, tuple[TransitionEdge, ...]]] = [(0.0, 0, current, ())]
        best_cost: dict[StateURI, float] = {current: 0.0}
        counter = 1

        while heap:
            cost, _, node, path = heapq.heappop(heap)
            if node.matches(target):
                return path
            if cost > best_cost.get(node, float("inf")):
                continue
            for edge in self._outgoing_edges(node):
                nxt = edge.to_uri.with_spot(edge.grants_spot) if edge.grants_spot else edge.to_uri
                new_cost = cost + edge.cost
                if new_cost < best_cost.get(nxt, float("inf")):
                    best_cost[nxt] = new_cost
                    heapq.heappush(heap, (new_cost, counter, nxt, (*path, edge)))
                    counter += 1

        raise MaaSPError(
            ErrorCode.NAVIGATION_FAILED,
            f"No Ariadne route from {current} to {target}.",
            details={"from": current.raw, "to": target.raw},
        )

    def _execute_edge(self, edge: TransitionEdge) -> bool:
        params = edge.trigger_param
        if edge.trigger_kind in (TriggerKind.CLICK, TriggerKind.HOME_SHORTCUT, TriggerKind.FAST_TRAVEL):
            anchor = AnchorMode(str(params.get("anchor", AnchorMode.PROPORTIONAL.value)))
            via_xy = params.get("via_affairs_xy")
            if isinstance(via_xy, (list, tuple)) and len(via_xy) == 2:
                self._bus.click(int(via_xy[0]), int(via_xy[1]), anchor=AnchorMode.CENTER)
                self._sleep(self._poll_interval_ms / 1000.0)
            xy = params.get("xy", self._topology.home_xy)
            allow_redline = edge.trigger_kind is TriggerKind.HOME_SHORTCUT or bool(
                params.get("allow_redline")
            )
            ok = self._bus.click(int(xy[0]), int(xy[1]), anchor=anchor, allow_redline=allow_redline)
            if ok:
                if edge.replaces_stack_to_world:
                    self._stack.replace_to_world()
                elif edge.pushes_history:
                    self._stack.push(edge.to_uri)
                if edge.grants_spot is not None:
                    self._stack.grant_spot(edge.grants_spot)
            return ok

        if edge.trigger_kind in (TriggerKind.KEY, TriggerKind.ESC_POP):
            vk = VK_MAP.get(str(params.get("key", "ESC")).upper(), VK_MAP["ESC"])
            ok = self._bus.tap_key(vk)
            if ok:
                if edge.trigger_kind == TriggerKind.ESC_POP:
                    self._stack.pop()
                elif edge.replaces_stack_to_world:
                    self._stack.replace_to_world()
                elif edge.pushes_history:
                    self._stack.push(edge.to_uri)
            return ok

        if edge.trigger_kind == TriggerKind.C3_APPROACH and self._approach_skill is not None:
            runner: Any = self._approach_skill
            outcome: Any = runner(edge.trigger_param) if callable(runner) else runner.run()
            if outcome in {ApproachOutcome.INTERACTED, ApproachOutcome.ALREADY_OPEN} or bool(
                getattr(outcome, "succeeded", False)
            ):
                self._stack.replace_to_world()
                return True
        return False

    def goto(self, target: str | StateURI, *, max_steps: int | None = None) -> ObservedState:
        """Reactively navigate to ``target``, re-observing and re-planning at every step."""
        target_uri = target if isinstance(target, StateURI) else resolve_navigation_target(target)
        step_limit = max_steps if max_steps is not None else self._max_route_steps
        poll_s = self._poll_interval_ms / 1000.0
        expected: tuple[StateURI, ...] = (target_uri,)
        blank_started_at: float | None = None
        overlay_dismissals = 0
        steps = 0

        while steps <= step_limit:
            obs = self.observe(self._bus.capture(), expected=expected)

            if obs.kind == NodeKind.TRAP:
                self._bus.tap_key(VK_MAP["ESC"])
                raise MaaSPError(
                    ErrorCode.SAFETY_REDLINE_BLOCKED,
                    f"Redline trap detected during navigation to {target_uri}: {obs.uri}",
                    details={"trap_uri": obs.uri.raw, "target": target_uri.raw},
                )

            if obs.kind == NodeKind.OVERLAY:
                overlay_dismissals += 1
                if overlay_dismissals > self._max_overlay_dismissals:
                    raise MaaSPError(
                        ErrorCode.NAVIGATION_FAILED,
                        f"Exceeded max overlay dismissals ({self._max_overlay_dismissals}) at {obs.uri}.",
                        recoverable=True,
                        details={"overlay_uri": obs.uri.raw},
                    )
                dx, dy = self._topology.overlay_dismiss_xy
                self._bus.click(dx, dy, anchor=self._topology.overlay_dismiss_anchor)
                self._sleep(poll_s)
                continue

            if obs.kind == NodeKind.BLANK:
                now = self._monotonic()
                if blank_started_at is None:
                    blank_started_at = now
                elif (now - blank_started_at) > self._blank_loading_ttl_s:
                    raise MaaSPError(
                        ErrorCode.LOADING_TTL_EXCEEDED,
                        f"Loading/blank screen exceeded TTL ({self._blank_loading_ttl_s}s) heading to {target_uri}.",
                        recoverable=True,
                        details={"target": target_uri.raw, "elapsed_s": now - blank_started_at},
                    )
                self._sleep(poll_s)
                continue

            blank_started_at = None
            if obs.uri.matches(target_uri):
                return obs

            edge = self.plan_route(obs.uri, target_uri)[0]
            ok = self._execute_edge(edge)
            steps += 1
            if edge.trigger_kind == TriggerKind.C3_APPROACH and not ok:
                self._stack.invalidate_spot()
                expected = (URI_WORLD_IDLE,)
            else:
                expected = edge.expected_uris or (edge.to_uri,)
            self._sleep(poll_s)

        raise MaaSPError(
            ErrorCode.NAVIGATION_FAILED,
            f"Exceeded max route steps ({step_limit}) navigating to {target_uri}.",
            recoverable=True,
            details={"target": target_uri.raw, "steps": steps},
        )
