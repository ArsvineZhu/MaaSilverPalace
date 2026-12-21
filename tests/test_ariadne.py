from __future__ import annotations

import ast
import json
from collections.abc import Callable, Mapping, Sequence
from contextlib import AbstractContextManager, nullcontext
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np

from maasp.ariadne import (
    SP_ARIADNE_GOTO,
    URI_BLANK,
    URI_COMBAT_TRIAL_MENU,
    URI_MENU_CITY_TRENDS,
    URI_MENU_ESTATE,
    URI_MENU_EVENTS,
    URI_MENU_MAIL,
    URI_MENU_MAP_PIN,
    URI_MENU_ROOT_P1,
    URI_MENU_SETTINGS,
    URI_MENU_TODO,
    URI_MINIGAME_COFFEEHOUSE,
    URI_MINIGAME_SCARLET_GAMBIT,
    URI_OVERLAY_REFILL_TRAP,
    URI_WORLD_IDLE,
    AriadneGotoAction,
    AriadneRouter,
    AutomationSettingsProfile,
    CombatControlMode,
    MinimapLockMode,
    NavigationStack,
    NodeKind,
    SettingsGuard,
    StateURI,
    TriggerKind,
    create_ariadne_actions,
    load_topology,
    resolve_navigation_target,
    shortest_ring_step,
)
from maasp.platform import AnchorMode, ErrorCode, Viewport
from maasp.vision import LocaleChain, RoiSpec

ARIADNE_SRC_DIR = Path(__file__).resolve().parents[1] / "src" / "maasp" / "ariadne"


@dataclass(frozen=True)
class _FakeHit:
    text: str


@dataclass(frozen=True)
class _FakeOutcome:
    succeeded: bool


class _FakeVision:
    def __init__(
        self, texts_fn: Callable[[np.ndarray], Sequence[str]], locales: LocaleChain | None = None
    ) -> None:
        self._texts_fn = texts_fn
        self._locales = locales or LocaleChain()
        self.bind_count = 0

    @property
    def locales(self) -> LocaleChain:
        return self._locales

    def bind_frame(self, frame: np.ndarray) -> np.ndarray:
        self.bind_count += 1
        return frame

    def find_text(
        self,
        target: Any,
        terms: Sequence[str] | Mapping[str, Sequence[str]],
        *,
        roi: RoiSpec | tuple[int, int, int, int] | None = None,
        exact: bool = False,
    ) -> _FakeHit | None:
        del roi
        avail = [t.lower() for t in self._texts_fn(target)]
        resolved = self._locales.resolve_terms(terms) if isinstance(terms, Mapping) else tuple(terms)
        for term in resolved:
            tl = term.lower()
            for item in avail:
                if (exact and item == tl) or (not exact and tl in item):
                    return _FakeHit(item)
        return None

    def has_text(self, target: Any, terms: Any, *, roi: Any = None, exact: bool = False) -> bool:
        return self.find_text(target, terms, roi=roi, exact=exact) is not None


class _FakeBus:
    def __init__(self, frame_fn: Callable[[], np.ndarray] | None = None) -> None:
        self._frame_fn = frame_fn or (lambda: np.zeros((720, 1280, 3), dtype=np.uint8))
        self.events: list[tuple[str, Any]] = []

    def capture(self) -> np.ndarray:
        return self._frame_fn()

    def viewport(self) -> Viewport:
        return Viewport.from_frame(self.capture())

    def click(
        self, x: int, y: int, *, anchor: AnchorMode = AnchorMode.PROPORTIONAL, allow_redline: bool = False
    ) -> bool:
        if not allow_redline:
            vp = self.viewport()
            vp.assert_click_safe(*vp.project_point((x, y), anchor))
        self.events.append(("click", (x, y, anchor, allow_redline)))
        return True

    def tap_key(self, vk: int, hold_ms: int = 0) -> bool:
        self.events.append(("tap_key", (vk, hold_ms)))
        return True

    def hold_keys(
        self, vks: Sequence[int], duration_s: float, *, cancel_check: Callable[[], bool] | None = None
    ) -> bool:
        self.events.append(("hold_keys", (tuple(vks), duration_s, cancel_check)))
        return True

    def key_held(self, _vk: int) -> AbstractContextManager[None]:
        return nullcontext()

    def foreground_lease(self) -> AbstractContextManager[Any]:
        return nullcontext()

    def release_all(self) -> None:
        self.events.append(("release_all", None))


def test_uri_spot_matching_and_all_module_targets() -> None:
    coffee_world = StateURI.parse("sp://world/idle@coffeehouse")
    plain_world = StateURI.parse("sp://world/idle")
    assert coffee_world.is_world and coffee_world.spot == "coffeehouse"
    assert coffee_world.matches(plain_world) and not plain_world.matches(coffee_world)
    assert StateURI.parse("sp://minigame/scarlet-gambit") == URI_MINIGAME_SCARLET_GAMBIT
    assert URI_BLANK.is_blank and URI_MENU_ROOT_P1.is_menu_root and not URI_MENU_SETTINGS.is_menu_root

    for slug, uri in (
        ("main-world", URI_WORLD_IDLE),
        ("coffeehouse", URI_MINIGAME_COFFEEHOUSE),
        ("scarlet-gambit", URI_MINIGAME_SCARLET_GAMBIT),
        ("trials", URI_COMBAT_TRIAL_MENU),
        ("estate", URI_MENU_ESTATE),
        ("events", URI_MENU_EVENTS),
        ("mail", URI_MENU_MAIL),
        ("todo", URI_MENU_TODO),
        ("settings", URI_MENU_SETTINGS),
    ):
        assert resolve_navigation_target(slug) == uri


def test_dijkstra_weights_pins_and_bidirectional_menus() -> None:
    bus = _FakeBus()
    stack = NavigationStack()
    router = AriadneRouter(_FakeVision(lambda _f: ()), bus, stack=stack, sleep_fn=lambda _s: None)

    assert router.plan_route(URI_MENU_SETTINGS, URI_WORLD_IDLE)[0].trigger_kind == TriggerKind.HOME_SHORTCUT
    stack.push(URI_MENU_ROOT_P1)
    stack.push(URI_MENU_MAIL)
    assert [e.trigger_kind for e in router.plan_route(URI_MENU_MAIL, URI_MENU_SETTINGS)] == [
        TriggerKind.ESC_POP,
        TriggerKind.CLICK,
    ]
    assert router.plan_route(URI_MENU_ROOT_P1, URI_MENU_ESTATE)[0].trigger_param["xy"] == [905, 385]
    assert router.plan_route(URI_MENU_ROOT_P1, URI_MENU_EVENTS)[0].trigger_param["xy"] == [280, 305]

    stack.clear()
    cf_pin = next(
        e
        for e in router.plan_route(URI_WORLD_IDLE, URI_MINIGAME_COFFEEHOUSE)
        if e.from_uri == URI_MENU_CITY_TRENDS
    )
    sg_pin = next(
        e
        for e in router.plan_route(URI_WORLD_IDLE, URI_MINIGAME_SCARLET_GAMBIT)
        if e.from_uri == URI_MENU_CITY_TRENDS
    )
    assert (cf_pin.trigger_param["xy"], sg_pin.trigger_param["xy"]) == ([121, 400], [525, 400])

    trials_route = router.plan_route(URI_WORLD_IDLE, URI_COMBAT_TRIAL_MENU)
    assert (trials_route[0].trigger_param["key"], trials_route[1].trigger_param["xy"]) == ("F2", [425, 156])
    assert router.plan_route(URI_COMBAT_TRIAL_MENU, URI_MENU_TODO)[0].trigger_param["xy"] == [250, 157]
    assert (
        router.plan_route(URI_COMBAT_TRIAL_MENU, URI_WORLD_IDLE)[0].trigger_kind == TriggerKind.HOME_SHORTCUT
    )

    stack.grant_spot("scarlet_gambit")
    assert stack.effective_uri(URI_MENU_MAP_PIN) == URI_MENU_MAP_PIN.with_spot("scarlet_gambit")
    topo = router.topology
    assert topo.cost_2d_click < topo.cost_home_shortcut < topo.cost_fast_travel < topo.cost_3c_approach


def test_c3_replan_action_fallback_trap_and_blank_ttl() -> None:
    state = {"screen": "world_idle", "attempts": 0, "affairs": False}
    texts_map = {
        "world_idle": ("功能轮盘",),
        "menu_p1": ("脱离卡死", "城中大事"),
        "city_trends": ("城中动向",),
        "map_pin": ("快速移动",),
        "coffeehouse": ("咖啡工坊",),
    }

    class _ScenarioBus(_FakeBus):
        def click(
            self, x: int, y: int, *, anchor: AnchorMode = AnchorMode.PROPORTIONAL, allow_redline: bool = False
        ) -> bool:
            super().click(x, y, anchor=anchor, allow_redline=allow_redline)
            if (x, y) == (260, 384):
                state["screen"] = "city_trends"
            elif (x, y) == (639, 267):
                state["affairs"] = True
            elif (x, y) == (121, 400) and state["affairs"]:
                state["screen"] = "map_pin"
            elif (x, y) == (1077, 658):
                state["screen"] = "world_idle"
            return True

        def tap_key(self, vk: int, hold_ms: int = 0) -> bool:
            super().tap_key(vk, hold_ms=hold_ms)
            if vk == 0x1B and state["screen"] == "world_idle":
                state["screen"] = "menu_p1"
            return True

    def approach(_params: Mapping[str, Any]) -> _FakeOutcome:
        state["attempts"] += 1
        if state["attempts"] == 1:
            return _FakeOutcome(False)
        state["screen"] = "coffeehouse"
        return _FakeOutcome(True)

    bus = _ScenarioBus()
    router = AriadneRouter(
        _FakeVision(lambda _f: texts_map[str(state["screen"])]),
        bus,
        stack=NavigationStack(active_spot="coffeehouse"),
        approach_skill=approach,
        sleep_fn=lambda _s: None,
    )
    assert router.goto(URI_MINIGAME_COFFEEHOUSE, max_steps=10).uri == URI_MINIGAME_COFFEEHOUSE
    assert state["attempts"] == 2 and set(create_ariadne_actions(router)) == {SP_ARIADNE_GOTO}

    stopped = {"n": 0}
    ctx = type(
        "_Ctx",
        (),
        {
            "tasker": type("_T", (), {"post_stop": lambda _s: stopped.__setitem__("n", stopped["n"] + 1)})(),
            "get_node_object": lambda _s, _n: None,
        },
    )()

    def mk_argv(p):
        return type("_A", (), {"node_name": "N", "custom_action_param": json.dumps(p)})()

    def blank_router():
        return AriadneRouter(
            _FakeVision(lambda _f: ()),
            _FakeBus(),
            blank_loading_ttl_s=0.0,
            sleep_fn=lambda _s: None,
            monotonic_fn=iter([1.0, 2.0]).__next__,
        )

    act_fb = AriadneGotoAction(blank_router())
    assert (
        act_fb.run(ctx, mk_argv({"target": "sp://world/idle", "fallback_on_failure": True})).success is True
    )
    assert act_fb.last_outcome == ("fallback_to_declarative", ErrorCode.LOADING_TTL_EXCEEDED.value)
    assert AriadneGotoAction(blank_router()).run(ctx, mk_argv({"target": "sp://world/idle"})).success is False

    trap_router = AriadneRouter(
        _FakeVision(lambda _f: ("补充精力", "功能轮盘")), _FakeBus(), sleep_fn=lambda _s: None
    )
    assert trap_router.observe(np.zeros((720, 1280, 3), dtype=np.uint8)).uri == URI_OVERLAY_REFILL_TRAP
    act_trap = AriadneGotoAction(trap_router)
    assert (
        act_trap.run(ctx, mk_argv({"target": "sp://world/idle", "fallback_on_failure": True})).success
        is False
    )
    assert (
        act_trap.last_outcome == ("aborted_redline", ErrorCode.SAFETY_REDLINE_BLOCKED.value)
        and stopped["n"] == 1
    )


def test_settings_guard_n_locale_and_ast_boundaries(tmp_path: Path) -> None:
    assert shortest_ring_step(0, 8, ring_size=9) == (0x51, 1)
    assert shortest_ring_step(0, 2, ring_size=9) == (0x45, 2)
    ui: dict[str, Any] = {"screen": "world", "tab": 0, "lock": "锁定玩家视角", "combat": "经典模式"}
    tabs = ("图像", "声音", "控制", "键鼠", "控制器", "语言", "账户", "战斗", "其他")

    class _SettingsBus(_FakeBus):
        def tap_key(self, vk: int, hold_ms: int = 0) -> bool:
            super().tap_key(vk, hold_ms=hold_ms)
            if vk == 0x1B:
                ui["screen"] = "esc" if ui["screen"] == "world" else "world"
            elif ui["screen"] == "settings":
                ui["tab"] = (ui["tab"] + (-1 if vk == 0x51 else 1)) % 9
            return True

        def click(self, x: int, y: int, **kw: Any) -> bool:
            super().click(x, y, **kw)
            if ui["screen"] == "esc" and (x, y) == (1038, 216):
                ui["screen"], ui["tab"] = "settings", 0
            elif ui["screen"] == "settings":
                if (x, y) == (1179, 42):
                    ui["screen"] = "world"
                updates = {
                    (8, 251): ("lock", "锁定方向"),
                    (8, 202): ("lock", "锁定玩家视角"),
                    (7, 470): ("combat", "简化模式"),
                    (7, 420): ("combat", "经典模式"),
                }
                if x == 1100 and (ui["tab"], y) in updates:
                    k, v = updates[(ui["tab"], y)]
                    ui[k] = v
            return True

    def texts_fn(_f: np.ndarray) -> Sequence[str]:
        if ui["screen"] != "settings":
            return ("功能轮盘",)
        extra = [ui["lock"]] if ui["tab"] == 8 else ([ui["combat"]] if ui["tab"] == 7 else [])
        return [tabs[ui["tab"]], *extra]

    guard = SettingsGuard(
        _FakeVision(texts_fn),
        _SettingsBus(),
        profile=AutomationSettingsProfile(
            simplified_combat=True, minimap_lock_north=True, restore_on_exit=True
        ),
        sleep_fn=lambda _s: None,
    )
    with guard:
        assert guard.last_snapshot is not None
        assert (guard.last_snapshot.minimap_lock, guard.last_snapshot.combat_mode) == (
            MinimapLockMode.LOCK_PLAYER_VIEW,
            CombatControlMode.CLASSIC,
        )
        assert (ui["lock"], ui["combat"]) == ("锁定方向", "简化模式")
    assert (ui["lock"], ui["combat"], ui["screen"]) == ("锁定玩家视角", "经典模式", "world")

    raw = json.loads((ARIADNE_SRC_DIR / "topology.json").read_text(encoding="utf-8"))
    next(n for n in raw["nodes"] if n["uri"] == "sp://world/idle")["keywords"]["ja_jp"] = ["機能ホイール"]
    ja_path = tmp_path / "topology_ja.json"
    ja_path.write_text(json.dumps(raw, ensure_ascii=False), encoding="utf-8")
    ja_obs = AriadneRouter(
        _FakeVision(lambda _f: ("機能ホイール",), LocaleChain(active="ja_jp", fallbacks=("zh_cn",))),
        _FakeBus(),
        topology=load_topology(ja_path),
    ).observe(np.zeros((720, 1280, 3), dtype=np.uint8))
    assert (ja_obs.uri, ja_obs.kind) == (URI_WORLD_IDLE, NodeKind.ANCHOR)

    forbidden = (
        "maasp.domains",
        "maasp.catalog",
        "maasp.host",
        "maasp.cli",
        "ctypes",
        "winreg",
        "subprocess",
    )
    for path in sorted(ARIADNE_SRC_DIR.glob("*.py")):
        src = path.read_text(encoding="utf-8")
        assert len(src.splitlines()) <= 450
        for node in ast.walk(ast.parse(src, filename=str(path))):
            if isinstance(node, ast.Import):
                assert all(not a.name.startswith(forbidden) for a in node.names)
            elif isinstance(node, ast.ImportFrom) and node.module:
                assert not node.module.startswith(forbidden)
