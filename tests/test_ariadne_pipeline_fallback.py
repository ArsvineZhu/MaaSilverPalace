from __future__ import annotations

import json
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest
from maa.custom_recognition import CustomRecognition
from maa.resource import Resource
from maa.tasker import Tasker

from maasp.ariadne import (
    SP_ARIADNE_GOTO,
    SP_ENSURE_MAIN_WORLD,
    AriadneGotoAction,
    AriadneRouter,
    NavigationStack,
)
from maasp.domains.combat import create_combat_actions
from maasp.platform import (
    DEFAULT_EN_US_OVERLAY,
    DEFAULT_RESOURCE_DIR,
    DEFAULT_ZH_CN_OVERLAY,
    ErrorCode,
    InputBus,
    InputSettings,
    RuntimeConfig,
    StaticImageController,
    init_maa_options,
)
from maasp.vision import LocaleChain, VisionEngine


@dataclass(frozen=True)
class _Hit:
    text: str


@dataclass(frozen=True)
class _Done:
    succeeded: bool = True


class _StateVision:
    def __init__(self, texts_fn: Callable[[], Sequence[str]]) -> None:
        self._texts_fn, self._locales = texts_fn, LocaleChain(active="zh_cn")

    @property
    def locales(self) -> LocaleChain:
        return self._locales

    def bind_frame(self, frame: np.ndarray) -> np.ndarray:
        return frame

    def find_text(self, target: Any, terms: Any, *, roi: Any = None, exact: bool = False) -> _Hit | None:
        del target, roi
        avail = [t.lower() for t in self._texts_fn()]
        for term in self._locales.resolve_terms(terms) if isinstance(terms, Mapping) else tuple(terms):
            tl = str(term).lower()
            for item in avail:
                if (exact and item == tl) or (not exact and tl in item):
                    return _Hit(item)
        return None

    def has_text(self, target: Any, terms: Any, *, roi: Any = None, exact: bool = False) -> bool:
        return self.find_text(target, terms, roi=roi, exact=exact) is not None


class _SceneMatchRecognition(CustomRecognition):
    def __init__(self, scene: dict[str, Any]) -> None:
        super().__init__()
        self._scene = scene

    def analyze(self, context: Any, argv: Any) -> CustomRecognition.AnalyzeResult:
        del context
        p = json.loads(getattr(argv, "custom_recognition_param", "{}") or "{}")
        b = p.get("box", [80, 30, 40, 20])
        hit = self._scene["state"] in set(p.get("states", ()))
        return CustomRecognition.AnalyzeResult(
            box=(int(b[0]), int(b[1]), int(b[2]), int(b[3])) if hit else None,
            detail={"state": self._scene["state"]},
        )


_HOME_STATES = {
    "mail",
    "estate",
    "events",
    "pass_page",
    "todo_roam",
    "trials_ready",
    "trials_daily_prep",
    "trial_pin",
    "trial_arena_outside",
    "city_trends",
    "affairs",
    "sg_pin",
    "cf_pin",
}

_SCENE_TEXTS: dict[str, tuple[str, ...]] = {
    "world_idle": ("功能轮盘",),
    "mail": ("邮件",),
    "estate": ("城市地产",),
    "events": ("城中大事",),
    "pass_page": ("侦探行令",),
    "todo_roam": ("城中漫游",),
    "trials_ready": ("历练",),
    "trials_daily_prep": ("历练",),
    "trial_pin": ("快速移动",),
    "trial_arena_outside": ("离开挑战",),
    "esc_p1": ("脱离卡死", "城中大事"),
    "city_trends": ("城中动向",),
    "affairs": ("城中动向", "万能事务"),
    "sg_pin": ("快速移动",),
    "cf_pin": ("快速移动",),
    "sg_walk": ("功能轮盘",),
    "cf_walk": ("功能轮盘",),
    "sg_prompt": ("功能轮盘",),
    "cf_prompt": ("功能轮盘",),
    "sg_lobby": ("红藤秘弈",),
    "cf_rules_modal": ("咖啡工坊",),
    "cf_exit_confirm": ("咖啡工坊",),
    "coffee_lobby": ("咖啡工坊",),
}

_CLICK_RULES: tuple[tuple[set[str], tuple[int, int, int, int], str], ...] = (
    (_HOME_STATES, (1160, 1195, 25, 60), "world_idle"),
    ({"sg_lobby"}, (1215, 1245, 25, 55), "world_idle"),
    ({"coffee_lobby"}, (1215, 1245, 25, 55), "cf_exit_confirm"),
    ({"cf_exit_confirm"}, (730, 775, 405, 445), "world_idle"),
    ({"esc_p1"}, (925, 965, 195, 235), "mail"),
    ({"esc_p1"}, (860, 950, 345, 425), "estate"),
    ({"esc_p1"}, (200, 360, 260, 350), "events"),
    ({"esc_p1"}, (925, 1035, 265, 345), "pass_page"),
    ({"esc_p1"}, (245, 320, 375, 415), "city_trends"),
    ({"esc_p1"}, (350, 395, 285, 325), "todo_roam"),
    ({"todo_roam"}, (350, 500, 130, 185), "trials_ready"),
    ({"trials_ready"}, (170, 330, 135, 180), "todo_roam"),
    ({"trials_ready"}, (180, 330, 260, 315), "trials_daily_prep"),
    ({"trials_daily_prep"}, (1055, 1115, 285, 325), "trial_pin"),
    ({"trial_pin"}, (1045, 1125, 635, 675), "trial_arena_outside"),
    ({"city_trends"}, (620, 660, 245, 285), "affairs"),
    ({"city_trends", "affairs"}, (505, 545, 380, 420), "sg_pin"),
    ({"city_trends", "affairs"}, (100, 140, 380, 420), "cf_pin"),
    ({"sg_pin"}, (1055, 1095, 635, 675), "sg_walk"),
    ({"cf_pin"}, (1055, 1095, 635, 675), "cf_walk"),
    ({"cf_rules_modal"}, (885, 925, 205, 245), "coffee_lobby"),
)


class _InteractiveController(StaticImageController):
    def __init__(self, scene: dict[str, Any]) -> None:
        super().__init__(lambda: np.zeros((720, 1280, 3), dtype=np.uint8))
        self.scene = scene

    def _on_point(self, x: int, y: int) -> None:
        st = self.scene["state"]
        for allowed, (x0, x1, y0, y1), nxt in _CLICK_RULES:
            if st in allowed and x0 <= x <= x1 and y0 <= y <= y1:
                self.scene["state"] = nxt
                return

    def _on_key(self, keycode: int) -> None:
        st = self.scene["state"]
        if keycode == 27 and st in {"world_idle", "esc_p1"}:
            self.scene["state"] = "esc_p1" if st == "world_idle" else "world_idle"
        elif keycode == 113 and st == "world_idle":
            self.scene["state"] = "todo_roam"
        elif keycode == 70 and st in {"sg_prompt", "cf_prompt"}:
            self.scene["state"] = "sg_lobby" if st == "sg_prompt" else "cf_rules_modal"
        elif keycode == 87 and st in {"sg_walk", "cf_walk"}:
            self.scene["state"] = "sg_prompt" if st == "sg_walk" else "cf_prompt"

    def click(self, x: int, y: int) -> bool:
        self._on_point(x, y)
        return super().click(x, y)

    def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
        self._on_point(x, y)
        return super().touch_down(contact, x, y, pressure)

    def click_key(self, keycode: int) -> bool:
        self._on_key(keycode)
        return super().click_key(keycode)

    def key_down(self, keycode: int) -> bool:
        self._on_key(keycode)
        return super().key_down(keycode)


_NODE_STATES: dict[str, list[str]] = {
    "SP_MainWorld_Reached": ["world_idle"],
    "SP_StartGame_WaitLoading": [],
    "SP_StartGame_ClickMonthlyCard": [],
    "SP_StartGame_ClickToStart": [],
    "SP_StartGame_TitleIdleWake": [],
    "SP_Pass_ChroniclesReady": ["pass_page"],
    "SP_Pass_RewardsReady": ["pass_page"],
    "SP_Pass_ClickClaimAllSafe": [],
    "SP_Pass_ClickClaimAllSafe_Weekly": [],
    "SP_Pass_ClickClaimAllSafe_Season": [],
    "SP_Pass_ClickClaimAllSafe_Rewards": [],
    "SP_Events_Check14DayActive": ["events"],
    "SP_Events_Tab14Day": [],
    "SP_Events_Claim14Day": [],
    "SP_Events_TabOpening": [],
    "SP_Events_ClaimOpening": [],
    "SP_Overlay_Dismiss": [],
    "SP_EscMenu_Page1_Ready": ["esc_p1"],
    "SP_EscMenu_ExitToWorld": ["esc_p1"],
    "SP_ReturnWorld_HomeIcon": sorted(_HOME_STATES),
    "SP_EscMenu_Page2_Back": [],
    "SP_EscMenu_FromMainWorld": ["world_idle"],
    "SP_SG_LobbyReached": ["sg_lobby"],
    "SP_SG_ClickExitX": ["sg_lobby"],
    "SP_SG_Menu_ClickCityTrends": ["esc_p1"],
    "SP_SG_Trends_ClickAffairs": ["city_trends"],
    "SP_SG_Affairs_ClickSG": ["affairs"],
    "SP_SG_MapPin_FastTravel": ["sg_pin"],
    "SP_SG_WalkToTable": ["sg_walk"],
    "SP_SG_InteractPrompt": ["sg_prompt"],
    "SP_Coffee_LobbyReached": ["coffee_lobby"],
    "SP_Coffee_ClickExitX": ["coffee_lobby"],
    "SP_Coffee_ConfirmExit": ["cf_exit_confirm"],
    "SP_Coffee_DismissRulesModal": ["cf_rules_modal"],
    "SP_Coffee_Menu_ClickCityTrends": ["esc_p1"],
    "SP_Coffee_Trends_ClickAffairs": ["city_trends"],
    "SP_Coffee_Affairs_ClickCoffeehouse": ["affairs"],
    "SP_Coffee_MapPin_FastTravel": ["cf_pin"],
    "SP_Coffee_WalkToCounter": ["cf_walk"],
    "SP_Coffee_InteractPrompt": ["cf_prompt"],
    "SP_Stamina_PressF2FromWorld": ["world_idle"],
    "SP_Stamina_SwitchToTrialsTab": ["todo_roam"],
    "SP_Stamina_TrialsReady": ["trials_ready", "trials_daily_prep"],
    "SP_Stamina_Cat_DailyPrep": ["trials_ready"],
    "SP_Stamina_DailyPrep_Ready": ["trials_daily_prep"],
    "SP_Stamina_RefillGuard": [],
    "SP_Stamina_MapPin_FastTravel": ["trial_pin"],
    "SP_Stamina_Weekly_EnterTrial": [],
    "SP_Mail_EnterFromMenu": ["esc_p1"],
    "SP_Mail_PageReady": ["mail"],
    "SP_Mail_ClickClaimAll": [],
    "SP_Estate_EnterFromMenu": ["esc_p1"],
    "SP_Estate_DismissTutorialConfirm": [],
    "SP_Estate_PageReady": ["estate"],
    "SP_Estate_ClickNormalIncome": [],
    "SP_Todo_PressF2FromWorld": ["world_idle"],
    "SP_Todo_SwitchToRoamTab": ["trials_ready"],
    "SP_Todo_RoamReady": ["todo_roam"],
    "SP_Todo_ClaimTaskRow": [],
    "SP_Pass_EnterFromMenu": ["esc_p1"],
    "SP_Pass_PageReady": ["pass_page"],
    "SP_Events_EnterFromMenu": ["esc_p1"],
    "SP_Events_PageReady": ["events"],
}

_CUSTOM_BOXES: dict[str, list[int]] = {
    "SP_Stamina_SwitchToTrialsTab": [410, 146, 30, 20],
    "SP_Stamina_Cat_DailyPrep": [220, 275, 40, 20],
    "SP_Estate_EnterFromMenu": [900, 380, 30, 20],
    "SP_Todo_SwitchToRoamTab": [245, 152, 30, 20],
    "SP_Pass_EnterFromMenu": [970, 300, 30, 20],
    "SP_Events_EnterFromMenu": [275, 300, 30, 20],
}


def _fast_overrides(*, stop_ready: str | None = None) -> dict[str, dict[str, Any]]:
    ov: dict[str, dict[str, Any]] = {
        k: {"pre_delay": 0, "post_delay": 0, "rate_limit": 10}
        for k in (
            "SP_PressEsc_Step",
            "SP_EscMenu_PressEscFallback",
            "SP_Stamina_EnterTargetStage",
            "SP_Pass_GoChroniclesTab",
            "SP_Pass_GoRewardsTab",
            "SP_Pass_GoWeeklySub",
            "SP_Pass_GoSeasonSub",
            "SP_Todo_Milestone_20",
            "SP_Todo_Milestone_40",
            "SP_Todo_Milestone_60",
            "SP_Todo_Milestone_80",
            "SP_Todo_Milestone_100",
        )
    }
    for name, states in _NODE_STATES.items():
        box = _CUSTOM_BOXES.get(name, [80, 30, 40, 20])
        ov[name] = {
            "recognition": {
                "type": "Custom",
                "param": {
                    "custom_recognition": "TestSceneMatch",
                    "custom_recognition_param": {"states": states, "box": box},
                },
            },
            "pre_delay": 0,
            "post_delay": 0,
            "rate_limit": 10,
        }
    if stop_ready is not None:
        ov[stop_ready]["next"] = []
    return ov


@pytest.fixture(scope="module")
def nav_cpp_bundle(tmp_path_factory: pytest.TempPathFactory) -> Resource:
    init_maa_options(
        RuntimeConfig(
            resource_dir=DEFAULT_RESOURCE_DIR,
            resource_overlays=(DEFAULT_ZH_CN_OVERLAY,),
            user_dir=tmp_path_factory.mktemp("nav_cpp"),
            inference_provider="cpu",
        )
    )
    res = Resource()
    res.use_cpu()
    assert res.post_bundle(DEFAULT_RESOURCE_DIR).wait().succeeded
    assert res.post_bundle(DEFAULT_ZH_CN_OVERLAY).wait().succeeded
    return res


def _executed(tasker: Tasker, job_id: int) -> list[str]:
    detail = tasker.get_task_detail(job_id)
    assert detail is not None
    return [n.name for n in detail.nodes if n.action is not None and n.action.success]


_CASES: tuple[tuple[str, str, str, str, str, str | None], ...] = (
    ("SP_EnsureMainWorld", "SP_Ariadne_EnsureWorld", "mail", "world_idle", "SP_ReturnWorld_HomeIcon", None),
    ("SP_OpenEscMenu", "SP_Ariadne_OpenEscMenu", "world_idle", "esc_p1", "SP_EscMenu_FromMainWorld", None),
    ("SP_Goto_ScarletGambit", "SP_Ariadne_GotoSG", "world_idle", "sg_lobby", "SP_SG_MapPin_FastTravel", None),
    ("SP_Exit_ScarletGambit", "SP_Ariadne_ExitSG", "sg_lobby", "world_idle", "SP_SG_ClickExitX", None),
    (
        "SP_Goto_Coffeehouse",
        "SP_Ariadne_GotoCoffee",
        "world_idle",
        "coffee_lobby",
        "SP_Coffee_MapPin_FastTravel",
        None,
    ),
    (
        "SP_Exit_Coffeehouse",
        "SP_Ariadne_ExitCoffee",
        "coffee_lobby",
        "world_idle",
        "SP_Coffee_ConfirmExit",
        None,
    ),
    (
        "SP_Stamina_EnterTrialsLoop",
        "SP_Stamina_Ariadne_EnterTrials",
        "world_idle",
        "trials_ready",
        "SP_Stamina_SwitchToTrialsTab",
        "SP_Stamina_TrialsReady",
    ),
    (
        "SP_Stamina_ReturnWorld",
        "SP_Stamina_Ariadne_ReturnWorld",
        "trials_ready",
        "world_idle",
        "SP_ReturnWorld_HomeIcon",
        None,
    ),
    (
        "SP_ClaimMail_Loop",
        "SP_Mail_Ariadne_Enter",
        "world_idle",
        "mail",
        "SP_Mail_EnterFromMenu",
        "SP_Mail_PageReady",
    ),
    (
        "SP_ClaimEstate_Loop",
        "SP_Estate_Ariadne_Enter",
        "world_idle",
        "estate",
        "SP_Estate_EnterFromMenu",
        "SP_Estate_PageReady",
    ),
    (
        "SP_ClaimTodo_Loop",
        "SP_Todo_Ariadne_Enter",
        "trials_ready",
        "todo_roam",
        "SP_Todo_SwitchToRoamTab",
        "SP_Todo_RoamReady",
    ),
    (
        "SP_ClaimPass_Loop",
        "SP_Pass_Ariadne_Enter",
        "world_idle",
        "pass_page",
        "SP_Pass_EnterFromMenu",
        "SP_Pass_PageReady",
    ),
    (
        "SP_ClaimEvents_Loop",
        "SP_Events_Ariadne_Enter",
        "world_idle",
        "events",
        "SP_Events_EnterFromMenu",
        "SP_Events_PageReady",
    ),
)


@pytest.mark.unit
@pytest.mark.parametrize(("entry", "ariadne_node", "init_st", "done_st", "fb_node", "stop_ready"), _CASES)
def test_live_maafw_all_modules_primary_fallback_and_redline(
    nav_cpp_bundle: Resource,
    entry: str,
    ariadne_node: str,
    init_st: str,
    done_st: str,
    fb_node: str,
    stop_ready: str | None,
) -> None:
    scene: dict[str, Any] = {"state": done_st}
    ctrl = _InteractiveController(scene)
    assert ctrl.post_connection().wait().succeeded
    if "TestSceneMatch" in nav_cpp_bundle.custom_recognition_list:
        nav_cpp_bundle.unregister_custom_recognition("TestSceneMatch")
    scene_reco = _SceneMatchRecognition(scene)
    nav_cpp_bundle.register_custom_recognition("TestSceneMatch", scene_reco)

    overrides = _fast_overrides(stop_ready=stop_ready)
    overrides[entry] = {"rate_limit": 10, "timeout": 5000}
    calls = {"ariadne": 0, "mode": "primary"}

    def build_router(_ctx: Any) -> AriadneRouter:
        calls["ariadne"] += 1
        bus = InputBus(ctrl, settings=InputSettings(0, 0, 0, 0))
        if calls["mode"] == "fallback":
            return AriadneRouter(
                _StateVision(lambda: ()),
                bus,
                blank_loading_ttl_s=0.0,
                sleep_fn=lambda _s: None,
                monotonic_fn=iter([1.0, 2.0]).__next__,
            )
        if calls["mode"] == "redline":
            return AriadneRouter(_StateVision(lambda: ("补充精力",)), bus, sleep_fn=lambda _s: None)

        def approach(params: Mapping[str, Any]) -> _Done:
            scene["state"] = "sg_lobby" if params.get("skill") == "scarlet_gambit_entry" else "cf_rules_modal"
            return _Done(True)

        return AriadneRouter(
            _StateVision(lambda: _SCENE_TEXTS[str(scene["state"])]),
            bus,
            stack=NavigationStack(),
            approach_skill=approach,
            sleep_fn=lambda _s: None,
        )

    action = AriadneGotoAction(router_factory=build_router)
    if SP_ARIADNE_GOTO in nav_cpp_bundle.custom_action_list:
        nav_cpp_bundle.unregister_custom_action(SP_ARIADNE_GOTO)
    nav_cpp_bundle.register_custom_action(SP_ARIADNE_GOTO, action)
    tasker = Tasker()
    assert tasker.bind(nav_cpp_bundle, ctrl)

    scene["state"] = done_st
    assert tasker.post_task(entry, overrides).wait().succeeded and calls["ariadne"] == 0

    calls["ariadne"], calls["mode"], scene["state"] = 0, "primary", init_st
    j1 = tasker.post_task(entry, overrides).wait()
    assert j1.succeeded and scene["state"] == done_st and calls["ariadne"] == 1
    if entry != "SP_Exit_Coffeehouse":
        assert fb_node not in _executed(tasker, j1.job_id)

    calls["ariadne"], calls["mode"], scene["state"] = 0, "fallback", init_st
    j2 = tasker.post_task(entry, overrides).wait()
    assert (
        j2.succeeded
        and scene["state"] == done_st
        and calls["ariadne"] == 1
        and fb_node in _executed(tasker, j2.job_id)
    )

    calls["ariadne"], calls["mode"], scene["state"] = 0, "redline", init_st
    assert not tasker.post_task(entry, overrides).wait().succeeded
    assert action.last_outcome == ("aborted_redline", ErrorCode.SAFETY_REDLINE_BLOCKED.value)


@pytest.mark.unit
def test_live_maafw_full_claim_mail_and_claim_stamina_end_to_end(nav_cpp_bundle: Resource) -> None:
    scene: dict[str, Any] = {"state": "world_idle"}
    ctrl = _InteractiveController(scene)
    assert ctrl.post_connection().wait().succeeded
    if "TestSceneMatch" in nav_cpp_bundle.custom_recognition_list:
        nav_cpp_bundle.unregister_custom_recognition("TestSceneMatch")
    scene_reco = _SceneMatchRecognition(scene)
    nav_cpp_bundle.register_custom_recognition("TestSceneMatch", scene_reco)
    for name, act in create_combat_actions().items():
        if name in nav_cpp_bundle.custom_action_list:
            nav_cpp_bundle.unregister_custom_action(name)
        nav_cpp_bundle.register_custom_action(name, act)

    targets: list[str] = []

    class _TrackAction(AriadneGotoAction):
        def run(self, context: Any, argv: Any) -> Any:
            targets.append(str(self.merged_params(context, argv).get("target", "")))
            return super().run(context, argv)

    act = _TrackAction(
        router_factory=lambda _c: AriadneRouter(
            _StateVision(lambda: _SCENE_TEXTS[str(scene["state"])]),
            InputBus(ctrl, settings=InputSettings(0, 0, 0, 0)),
            sleep_fn=lambda _s: None,
        )
    )
    if SP_ARIADNE_GOTO in nav_cpp_bundle.custom_action_list:
        nav_cpp_bundle.unregister_custom_action(SP_ARIADNE_GOTO)
    nav_cpp_bundle.register_custom_action(SP_ARIADNE_GOTO, act)

    tasker = Tasker()
    assert tasker.bind(nav_cpp_bundle, ctrl)
    ov = _fast_overrides()
    ov["SP_Stamina_CombatRun"] = {"attach": {"dry_run": True}}
    for task_name in (
        "SP_ClaimMail",
        "SP_ClaimEstate",
        "SP_ClaimTodo",
        "SP_ClaimPass",
        "SP_ClaimEvents",
        "SP_ClaimStamina",
    ):
        assert tasker.post_task(task_name, ov).wait().succeeded and scene["state"] == "world_idle"
    assert targets == [
        "sp://menu/mail",
        "sp://world/idle",
        "sp://menu/estate",
        "sp://world/idle",
        "sp://menu/todo",
        "sp://world/idle",
        "sp://menu/detective_pass",
        "sp://world/idle",
        "sp://menu/events",
        "sp://world/idle",
        "sp://combat/trial_menu",
        "sp://world/idle",
    ]


@pytest.mark.ocr
def test_live_onnx_ocr_en_us_world_and_trials_via_ariadne(tmp_path: Path) -> None:
    init_maa_options(
        RuntimeConfig(
            resource_dir=DEFAULT_RESOURCE_DIR,
            resource_overlays=(DEFAULT_EN_US_OVERLAY,),
            user_dir=tmp_path,
            inference_provider="cpu",
        )
    )
    state = {"kind": "mail"}

    def draw() -> np.ndarray:
        img = np.full((720, 1280, 3), 245, dtype=np.uint8)
        if state["kind"] == "mail":
            cv2.putText(img, "Mail", (60, 52), cv2.FONT_HERSHEY_SIMPLEX, 1.05, (15, 15, 15), 2, cv2.LINE_AA)
        elif state["kind"] == "todo":
            cv2.putText(img, "Todo", (65, 50), cv2.FONT_HERSHEY_SIMPLEX, 0.9, (15, 15, 15), 2, cv2.LINE_AA)
            cv2.putText(
                img, "Trials", (385, 165), cv2.FONT_HERSHEY_SIMPLEX, 0.85, (15, 15, 15), 2, cv2.LINE_AA
            )
        elif state["kind"] == "trials":
            cv2.putText(img, "Trials", (68, 50), cv2.FONT_HERSHEY_SIMPLEX, 0.85, (15, 15, 15), 2, cv2.LINE_AA)
        else:
            cv2.putText(
                img,
                "Function Wheel",
                (1126, 693),
                cv2.FONT_HERSHEY_SIMPLEX,
                0.56,
                (10, 10, 10),
                2,
                cv2.LINE_AA,
            )
        return img

    class _EnCtrl(StaticImageController):
        def __init__(self) -> None:
            super().__init__(draw)

        def _pt(self, x: int, y: int) -> None:
            if 1160 <= x <= 1195 and 25 <= y <= 60:
                state["kind"] = "world"
            elif state["kind"] == "todo" and 350 <= x <= 500 and 130 <= y <= 185:
                state["kind"] = "trials"

        def click(self, x: int, y: int) -> bool:
            self._pt(x, y)
            return super().click(x, y)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            self._pt(x, y)
            return super().touch_down(contact, x, y, pressure)

        def key_down(self, keycode: int) -> bool:
            if keycode == 113 and state["kind"] == "world":
                state["kind"] = "todo"
            return super().key_down(keycode)

    res = Resource()
    res.use_cpu()
    assert res.post_bundle(DEFAULT_RESOURCE_DIR).wait().succeeded
    assert res.post_bundle(DEFAULT_EN_US_OVERLAY).wait().succeeded
    res.register_custom_action(SP_ARIADNE_GOTO, AriadneGotoAction(locale="en_us"))
    ctrl = _EnCtrl()
    assert ctrl.post_connection().wait().succeeded
    tasker = Tasker()
    assert tasker.bind(res, ctrl)
    assert VisionEngine.from_tasker(tasker, locales=LocaleChain(active="en_us")).has_text(
        ctrl.screencap(), ("Mail",), roi=(50, 15, 180, 60)
    )
    assert tasker.post_task(SP_ENSURE_MAIN_WORLD).wait().succeeded and state["kind"] == "world"
    assert (
        tasker.post_task("SP_Stamina_EnterTrialsLoop", {"SP_Stamina_TrialsReady": {"next": []}})
        .wait()
        .succeeded
        and state["kind"] == "trials"
    )
    assert tasker.post_task("SP_Stamina_ReturnWorld").wait().succeeded and state["kind"] == "world"
