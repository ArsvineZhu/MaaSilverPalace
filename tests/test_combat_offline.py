from __future__ import annotations

import ast
import json
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import cv2
import numpy as np
import pytest
from jsonschema import Draft202012Validator

from maasp.cli import main as cli_main
from maasp.domains.combat import (
    COMBAT_SUBTREE_ANCHOR,
    DEFAULT_STAMINA_CATALOG_PATH,
    ArenaState,
    BoundedArenaController,
    CombatCategoryId,
    CombatConfig,
    CombatStopReason,
    EntryRoute,
    StaminaCombatAction,
    StaminaStageCatalog,
    StaminaStageEntry,
    can_afford_next_run,
    classify_arena_state,
    create_combat_actions,
    describe_module_anchors,
    load_stamina_catalog,
    parse_stamina_counter,
    parse_weekly_attempts,
)
from maasp.game import (
    Controls3C,
    make_tasker_ocr_fn,
)
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    DEFAULT_ZH_CN_OVERLAY,
    PROJECT_ROOT,
    RuntimeConfig,
    daily_resource_overlays,
)
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import MaaSPRuntime
from maasp.platform.telemetry import StuckStateTracker

COMBAT_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "combat"
STAMINA_SCHEMA_PATH = PROJECT_ROOT / "schemas" / "stamina_stages.schema.json"
STAMINA_PIPELINE_PATH = DEFAULT_ZH_CN_OVERLAY / "pipeline" / "stamina.json"
STAMINA_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "stamina"
WORLD_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "world"


# ---------------------------------------------------------------------------
# Lightweight offline test doubles (zero live window access)
# ---------------------------------------------------------------------------


class _FakeJob:
    def __init__(self, value: Any = None, succeeded: bool = True) -> None:
        self._value = value
        self.succeeded = succeeded

    def wait(self) -> _FakeJob:
        return self

    def get(self) -> Any:
        return self._value


class _FakeController:
    def __init__(self, frame_fn: Any = None) -> None:
        self._frame_fn = frame_fn
        self.events: list[tuple[str, Any]] = []

    def post_screencap(self) -> _FakeJob:
        frame = self._frame_fn() if self._frame_fn is not None else np.zeros((720, 1280, 3), dtype=np.uint8)
        return _FakeJob(frame, succeeded=True)

    def post_click(self, x: int, y: int, contact: int = 0, pressure: int = 1) -> _FakeJob:
        self.events.append(("click", (x, y)))
        return _FakeJob(True, succeeded=True)

    def post_click_key(self, keycode: int) -> _FakeJob:
        self.events.append(("click_key", keycode))
        return _FakeJob(True, succeeded=True)

    def post_key_down(self, keycode: int) -> _FakeJob:
        self.events.append(("key_down", keycode))
        return _FakeJob(True, succeeded=True)

    def post_key_up(self, keycode: int) -> _FakeJob:
        self.events.append(("key_up", keycode))
        return _FakeJob(True, succeeded=True)


class _SpySettingsGuard:
    """Context manager double recording enter/exit without touching Settings UI."""

    def __init__(self) -> None:
        self.entered = 0
        self.exited = 0

    def __enter__(self) -> _SpySettingsGuard:
        self.entered += 1
        return self

    def __exit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        self.exited += 1


def _make_scripted_ocr(
    frames: list[dict[tuple[int, int, int, int], list[tuple[tuple[int, int, int, int], str]]]],
    *,
    counter: dict[str, int],
):
    """Build an OcrReader that replays a scripted sequence of ROI->OCR maps per frame capture."""

    def _ocr(
        _frame: np.ndarray, roi: tuple[int, int, int, int]
    ) -> list[tuple[tuple[int, int, int, int], str]]:
        idx = min(counter["frame_idx"], len(frames) - 1)
        return list(frames[idx].get(roi, []))

    return _ocr


def _make_distinct_frame(idx: int) -> np.ndarray:
    frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    frame[:, :] = ((idx * 37) % 255, (idx * 73) % 255, (idx * 19) % 255)
    return frame


# ---------------------------------------------------------------------------
# 1. Layer 2 AST Isolation & Schema / 24-Stage Catalog Validation
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_combat_layer2_ast_isolation() -> None:
    """Strictly verify Layer 2 isolation: only maasp.platform / maasp.game imports allowed."""
    py_files = sorted(COMBAT_SRC_DIR.rglob("*.py"))
    assert len(py_files) >= 5, "Expected __init__.py, models.py, catalog.py, arena.py, actions.py"

    for py_file in py_files:
        tree = ast.parse(py_file.read_text(encoding="utf-8"), filename=str(py_file))
        for node in ast.walk(tree):
            imported: list[str] = []
            if isinstance(node, ast.Import):
                imported = [alias.name for alias in node.names]
            elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
                imported = [node.module]

            for mod in imported:
                if not (mod == "maasp" or mod.startswith("maasp.")):
                    continue
                assert not mod.startswith("maasp.domains.minigames"), (
                    f"Cross-domain violation: {py_file.name} imports {mod}"
                )
                assert not mod.startswith("maasp.domains.dailies"), (
                    f"Cross-domain violation: {py_file.name} imports {mod}"
                )
                assert not mod.startswith(("maasp.cli", "maasp.composition")), (
                    f"Upward-layer violation: {py_file.name} imports {mod}"
                )
                assert mod.startswith(("maasp.platform", "maasp.game", "maasp.domains.combat")), (
                    f"Unexpected maasp import in {py_file.name}: {mod}"
                )


@pytest.mark.unit
def test_stamina_schema_and_all_24_stages_catalog() -> None:
    schema_doc = json.loads(STAMINA_SCHEMA_PATH.read_text(encoding="utf-8"))
    data_doc = json.loads(DEFAULT_STAMINA_CATALOG_PATH.read_text(encoding="utf-8"))

    Draft202012Validator.check_schema(schema_doc)
    validator = Draft202012Validator(schema_doc)
    schema_errors = list(validator.iter_errors(data_doc))
    assert schema_errors == [], f"Schema validation errors: {[e.message for e in schema_errors]}"

    catalog = load_stamina_catalog()
    assert isinstance(catalog, StaminaStageCatalog)
    assert len(catalog.categories) == 5
    assert len(catalog.stages) == 24

    expected_counts = {
        CombatCategoryId.DAILY_PREP.value: 3,
        CombatCategoryId.POTENTIAL_EXPLORE.value: 7,
        CombatCategoryId.EQUIPMENT_PREP.value: 6,
        CombatCategoryId.SKILL_ACCUM.value: 6,
        CombatCategoryId.MAJOR_CASE_REVIEW.value: 2,
    }
    for cat_id, count in expected_counts.items():
        stages = catalog.list_stages(cat_id)
        assert len(stages) == count, f"Expected {count} stages in {cat_id}, got {len(stages)}"

    # Verify costs, entry routes, weekly limits, and 1280x720 coordinate bounds
    seen_ids: set[str] = set()
    for stage in catalog.stages:
        assert stage.id not in seen_ids
        seen_ids.add(stage.id)
        x, y, w, h = stage.card_roi
        assert x >= 0 and x + w <= 1280
        assert y >= 0 and y + h <= 720
        gx, gy = stage.goto_click_xy
        assert 0 <= gx <= 1280 and 0 <= gy <= 720
        if stage.category_id == CombatCategoryId.MAJOR_CASE_REVIEW.value:
            assert stage.stamina_cost == 60
            assert stage.weekly_reward_limit == 3
            assert stage.entry_route is EntryRoute.DIRECT_DIFFICULTY_SELECT
        else:
            assert stage.stamina_cost == 30
            assert stage.weekly_reward_limit is None
            assert stage.entry_route is EntryRoute.WORLD_MAP_FAST_TRAVEL

    # Bilingual & alias lookup checks
    assert catalog.get_category("日常筹备").id == "daily_prep"
    assert catalog.get_category("weekly_boss").id == "major_case_review"
    assert catalog.get_stage("资金筹集").id == "fund_raising"
    assert catalog.get_stage("狼王的狩猎").id == "wolf_king_hunt"
    assert catalog.get_stage("告别与焚毁").id == "farewell_and_immolation"
    assert catalog.resolve_stage("daily_prep", "auto").id == "combat_training"
    assert catalog.resolve_stage("equipment_prep", "火与烬").id == "wolf_king_hunt"
    assert [s.id for s in catalog.find_by_drop_tag("ounce_currency")] == ["fund_raising"]

    with pytest.raises(ValueError, match="belongs to category"):
        catalog.resolve_stage("daily_prep", "wolf_king_hunt")
    with pytest.raises(KeyError):
        catalog.get_category("nonexistent_cat")
    with pytest.raises(KeyError):
        catalog.get_stage("nonexistent_stage")


@pytest.mark.unit
def test_stamina_pipeline_v2_structural_guards() -> None:
    doc = json.loads(STAMINA_PIPELINE_PATH.read_text(encoding="utf-8"))

    # Old stub completely removed
    assert "SP_StaminaDailyPrep" not in json.dumps(doc, ensure_ascii=False)
    assert "SP_Stamina_RunDailyPrep" not in doc

    for required in (
        "SP_ClaimStamina",
        "SP_Stamina_EnterTrialsLoop",
        "SP_Stamina_PressF2FromWorld",
        "SP_Stamina_SwitchToTrialsTab",
        "SP_Stamina_TrialsReady",
        "SP_Stamina_SelectCategory",
        "SP_Stamina_Cat_DailyPrep",
        "SP_Stamina_Cat_PotentialExplore",
        "SP_Stamina_Cat_EquipmentPrep",
        "SP_Stamina_Cat_SkillAccum",
        "SP_Stamina_Cat_MajorCaseReview",
        "SP_Stamina_DailyPrep_Ready",
        "SP_Stamina_Potential_Ready",
        "SP_Stamina_Equipment_Ready",
        "SP_Stamina_Skill_Ready",
        "SP_Stamina_Weekly_Ready",
        "SP_Stamina_EnterTargetStage",
        "SP_Stamina_RouteToArena",
        "SP_Stamina_RefillGuard",
        "SP_Stamina_MapPin_FastTravel",
        "SP_Stamina_Weekly_EnterTrial",
        "SP_Stamina_WaitArenaEntry",
        "SP_Stamina_CombatRun",
        "SP_Stamina_ReturnWorld",
    ):
        assert required in doc

    # 0-Stamina default guardrail enforced in pipeline attach
    combat_node = doc["SP_Stamina_CombatRun"]
    assert combat_node["action"]["type"] == "Custom"
    assert combat_node["action"]["param"]["custom_action"] == StaminaCombatAction.NAME
    assert combat_node["attach"]["enabled"] is False
    assert combat_node["attach"]["use_settings_guard"] is True
    assert combat_node["attach"]["restore_settings_on_exit"] is True
    assert combat_node["next"] == ["SP_Stamina_ReturnWorld"]
    assert combat_node["on_error"] == ["SP_Stamina_ReturnWorld"]

    # Refill guard takes highest priority in route branching
    route_next = doc["SP_Stamina_RouteToArena"]["next"]
    assert route_next[0] == "SP_Stamina_RefillGuard"
    assert doc["SP_Stamina_ReturnWorld"]["next"] == ["SP_EnsureMainWorld"]


# ---------------------------------------------------------------------------
# 2. Pure Parsers & BoundedArenaController State-Machine Unit Tests
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_stamina_parsers_and_affordability_guardrails() -> None:
    assert parse_stamina_counter("88/240") == (88, 240)
    assert parse_stamina_counter("  89 / 240 ") == (89, 240)
    assert parse_stamina_counter("invalid") is None
    assert parse_weekly_attempts("本周可收取奖励次数:0/3") == (0, 3)
    assert parse_weekly_attempts("本周剩余收取奖励次数：2/3") == (2, 3)
    assert parse_weekly_attempts("none") is None

    assert can_afford_next_run(90, 30, 60) is True
    assert can_afford_next_run(89, 30, 60) is False
    assert can_afford_next_run(29, 30, 0) is False
    assert can_afford_next_run(None, 30, 0) is False
    assert can_afford_next_run(60, 60, 0) is True

    # CombatConfig strict default 0-stamina opt-in
    cfg_default = CombatConfig()
    assert cfg_default.enabled is False
    cfg_parsed = CombatConfig.from_params({"enabled": True, "max_runs": 3, "min_stamina_reserve": 30})
    assert cfg_parsed.enabled is True
    assert cfg_parsed.max_runs == 3
    assert cfg_parsed.min_stamina_reserve == 30


@pytest.mark.unit
def test_arena_opt_in_disabled_and_preflight_reserve_and_weekly_limit() -> None:
    catalog = load_stamina_catalog()
    stage = catalog.get_stage("fund_raising")
    weekly_stage = catalog.get_stage("farewell_and_immolation")
    ctrl = _FakeController()
    spy_guard = _SpySettingsGuard()

    # 1. Opt-in disabled (default) -> 0 inputs, 0 guard touches
    arena_off = BoundedArenaController(
        ctrl,  # type: ignore[arg-type]
        ocr_fn=lambda _f, _r: [],
        config=CombatConfig(enabled=False, max_runs=5),
        catalog=catalog,
        settings_guard=spy_guard,  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
    )
    res_off = arena_off.run_stage(stage, initial_stamina=240)
    assert res_off.succeeded is True
    assert res_off.stop_reason is CombatStopReason.OPT_IN_DISABLED
    assert res_off.runs_completed == 0
    assert ctrl.events == []
    assert spy_guard.entered == 0

    # 2. Pre-flight stamina reserve stop (80 - 30 = 50 < reserve 60)
    arena_res = BoundedArenaController(
        ctrl,  # type: ignore[arg-type]
        ocr_fn=lambda _f, _r: [],
        config=CombatConfig(enabled=True, max_runs=2, min_stamina_reserve=60),
        catalog=catalog,
        settings_guard=spy_guard,  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
    )
    res_reserve = arena_res.run_stage(stage, initial_stamina=80)
    assert res_reserve.succeeded is True
    assert res_reserve.stop_reason is CombatStopReason.STAMINA_RESERVE_REACHED
    assert res_reserve.runs_completed == 0
    assert ctrl.events == []

    # 3. Weekly boss 0/3 limit guard
    res_weekly = arena_res.run_stage(weekly_stage, initial_stamina=240, weekly_attempts_remaining=0)
    assert res_weekly.succeeded is True
    assert res_weekly.stop_reason is CombatStopReason.WEEKLY_LIMIT_REACHED
    assert res_weekly.runs_completed == 0


@pytest.mark.unit
def test_arena_victory_retry_and_reserve_stamina_stop_with_settings_guard() -> None:
    catalog = load_stamina_catalog()
    stage = catalog.get_stage("fund_raising")  # cost = 30
    banner_roi = catalog.arena_roi("banner")
    actions_roi = catalog.arena_roi("settlement_actions")
    combat_roi = catalog.arena_roi("combat_hud")
    interact_roi = catalog.arena_roi("interact_prompt")
    stamina_roi = catalog.arena_roi("stamina_counter")

    # Script:
    # Frame 0: INTERACT_START ([F] 开启历练)
    # Frame 1: COMBAT_ACTIVE
    # Frame 2: CLAIM_REWARDS
    # Frame 3: VICTORY (stamina 65/240 -> 65-30=35 >= reserve 30 -> click 再次挑战!)
    # Frame 4: COMBAT_ACTIVE (run 2)
    # Frame 5: VICTORY (stamina 35/240 -> 35-30=5 < reserve 30 -> click 退出!)
    script = [
        {interact_roi: [((620, 350, 80, 30), "开启历练")]},
        {combat_roi: [((950, 600, 120, 30), "简化模式")]},
        {actions_roi: [((600, 580, 100, 30), "领取奖励")]},
        {
            banner_roi: [((560, 180, 160, 40), "挑战成功")],
            actions_roi: [
                ((420, 610, 80, 30), "退出历练"),
                ((780, 610, 80, 30), "再次挑战"),
            ],
            stamina_roi: [((1053, 30, 65, 20), "65/240")],
        },
        {combat_roi: [((950, 600, 120, 30), "击败")]},
        {
            banner_roi: [((560, 180, 160, 40), "挑战成功")],
            actions_roi: [
                ((420, 610, 80, 30), "退出历练"),
                ((780, 610, 80, 30), "再次挑战"),
            ],
            stamina_roi: [((1053, 30, 65, 20), "35/240")],
        },
    ]

    counter = {"frame_idx": -1}

    def next_frame() -> np.ndarray:
        counter["frame_idx"] += 1
        return _make_distinct_frame(counter["frame_idx"])

    ctrl = _FakeController(frame_fn=next_frame)
    mouse_calls: list[tuple[str, int]] = []
    c3 = Controls3C(
        ctrl,  # type: ignore[arg-type]
        mouse_button_fn=lambda btn, ms: mouse_calls.append((btn, ms)),
        sleep_fn=lambda _s: None,
    )
    spy_guard = _SpySettingsGuard()

    arena = BoundedArenaController(
        ctrl,  # type: ignore[arg-type]
        ocr_fn=_make_scripted_ocr(script, counter=counter),
        config=CombatConfig(
            enabled=True,
            category="daily_prep",
            stage_id="fund_raising",
            max_runs=5,
            min_stamina_reserve=30,
            state_poll_interval_s=0.0,
        ),
        catalog=catalog,
        controls_3c=c3,
        settings_guard=spy_guard,  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
    )

    res = arena.run_stage(stage, initial_stamina=95)
    assert res.succeeded is True
    assert res.runs_completed == 2
    assert res.runs_attempted == 2
    assert res.stamina_initial == 95
    assert res.stamina_remaining == 35
    assert res.stamina_spent_estimate == 60
    assert res.stop_reason is CombatStopReason.STAMINA_RESERVE_REACHED
    assert res.settings_guarded is True
    assert res.settings_restored is True
    assert spy_guard.entered == 1 and spy_guard.exited == 1

    # Verify interaction F, lock-on MMB, LMB combat bursts, claim click, retry click, and exit click
    assert ("click_key", 0x46) in ctrl.events  # F interact
    assert any(btn == "middle" for btn, _ in mouse_calls)  # MMB lock-on
    assert any(btn == "left" for btn, _ in mouse_calls)  # LMB simplified combo
    assert ("click", (650, 595)) in ctrl.events  # Claim rewards center
    assert ("click", (820, 625)) in ctrl.events  # Retry center
    assert ("click", (460, 625)) in ctrl.events  # Exit center


@pytest.mark.unit
def test_arena_refill_guard_timeout_defeat_stuck_and_hilbert_hook() -> None:
    catalog = load_stamina_catalog()
    stage = catalog.get_stage("wolf_king_hunt")
    refill_roi = catalog.arena_roi("refill_modal")
    combat_roi = catalog.arena_roi("combat_hud")
    banner_roi = catalog.arena_roi("banner")
    actions_roi = catalog.arena_roi("settlement_actions")

    # 1. Refill popup guard -> immediately presses ESC and aborts cleanly
    ctrl_refill = _FakeController()
    spy_guard = _SpySettingsGuard()
    arena_refill = BoundedArenaController(
        ctrl_refill,  # type: ignore[arg-type]
        ocr_fn=lambda _f, roi: [((500, 300, 120, 30), "补充精力")] if roi == refill_roi else [],
        config=CombatConfig(enabled=True, max_runs=2, state_poll_interval_s=0.0),
        catalog=catalog,
        settings_guard=spy_guard,  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
    )
    res_refill = arena_refill.run_stage(stage, initial_stamina=60)
    assert res_refill.succeeded is True
    assert res_refill.stop_reason is CombatStopReason.REFILL_PROMPT_ABORTED
    assert ("click_key", 0x1B) in ctrl_refill.events
    assert spy_guard.exited == 1

    # 2. Timeout recovery -> clicks exit & restores settings guard
    now = {"t": 0.0}

    def advancing_clock() -> float:
        now["t"] += 20.0
        return now["t"]

    ctrl_to = _FakeController()
    c3_to = Controls3C(ctrl_to, mouse_button_fn=lambda _b, _m: None, sleep_fn=lambda _s: None)  # type: ignore[arg-type]
    spy_to = _SpySettingsGuard()
    arena_to = BoundedArenaController(
        ctrl_to,  # type: ignore[arg-type]
        ocr_fn=lambda _f, roi: [((950, 600, 100, 30), "简化模式")] if roi == combat_roi else [],
        config=CombatConfig(enabled=True, combat_timeout_s=30.0, state_poll_interval_s=0.0),
        catalog=catalog,
        controls_3c=c3_to,
        settings_guard=spy_to,  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
        clock_fn=advancing_clock,
    )
    res_to = arena_to.run_stage(stage, initial_stamina=120)
    assert res_to.succeeded is False
    assert res_to.stop_reason is CombatStopReason.TIMEOUT
    assert ("click", catalog.arena_click_xy("exit")) in ctrl_to.events
    assert spy_to.exited == 1

    # 3. Defeat limit -> stops after max_defeats
    ctrl_def = _FakeController()
    arena_def = BoundedArenaController(
        ctrl_def,  # type: ignore[arg-type]
        ocr_fn=lambda _f, roi: (
            [((560, 180, 120, 30), "挑战失败")]
            if roi == banner_roi
            else (
                [((420, 610, 80, 30), "退出"), ((780, 610, 80, 30), "再次挑战")] if roi == actions_roi else []
            )
        ),
        config=CombatConfig(enabled=True, max_runs=3, max_defeats=2, state_poll_interval_s=0.0),
        catalog=catalog,
        settings_guard=_SpySettingsGuard(),  # type: ignore[arg-type]
        sleep_fn=lambda _s: None,
    )
    res_def = arena_def.run_stage(stage, initial_stamina=120)
    assert res_def.succeeded is False
    assert res_def.defeats == 2
    assert res_def.stop_reason is CombatStopReason.DEFEAT_LIMIT

    # 4. Stuck detection abort on repeated unknown frames
    ctrl_stuck = _FakeController()
    arena_stuck = BoundedArenaController(
        ctrl_stuck,  # type: ignore[arg-type]
        ocr_fn=lambda _f, _r: [],
        config=CombatConfig(enabled=True, state_poll_interval_s=0.0),
        catalog=catalog,
        settings_guard=_SpySettingsGuard(),  # type: ignore[arg-type]
        stuck_tracker=StuckStateTracker(warn_threshold=2, max_repeats=3, max_unknown_retries=4),
        sleep_fn=lambda _s: None,
    )
    res_stuck = arena_stuck.run_stage(stage, initial_stamina=120)
    assert res_stuck.succeeded is False
    assert res_stuck.stop_reason is CombatStopReason.STUCK_ABORT
    assert res_stuck.telemetry_summary["stuck_recoveries"] >= 1

    # 5. Extension hook (future Hilbert Hotel wave/score integration)
    class _HilbertMockHook:
        def __init__(self) -> None:
            self.ticks: list[int] = []

        def should_continue_after_victory(
            self,
            *,
            runs_completed: int,
            stamina_remaining: int | None,
            stage: StaminaStageEntry,
        ) -> bool | None:
            return runs_completed < 1

        def on_combat_tick(self, *, tick_index: int, controls: Controls3C) -> None:
            self.ticks.append(tick_index)

    hook = _HilbertMockHook()
    hook_counter = {"frame_idx": -1}
    hook_script = [
        {combat_roi: [((950, 600, 100, 30), "波次")]},
        {banner_roi: [((560, 180, 120, 30), "通关")]},
    ]
    ctrl_hook = _FakeController(
        frame_fn=lambda: (
            hook_counter.__setitem__("frame_idx", hook_counter["frame_idx"] + 1)
            or _make_distinct_frame(hook_counter["frame_idx"])
        )
    )
    c3_hook = Controls3C(ctrl_hook, mouse_button_fn=lambda _b, _m: None, sleep_fn=lambda _s: None)  # type: ignore[arg-type]
    arena_hook = BoundedArenaController(
        ctrl_hook,  # type: ignore[arg-type]
        ocr_fn=_make_scripted_ocr(hook_script, counter=hook_counter),
        config=CombatConfig(enabled=True, max_runs=10, state_poll_interval_s=0.0),
        catalog=catalog,
        controls_3c=c3_hook,
        settings_guard=_SpySettingsGuard(),  # type: ignore[arg-type]
        extension_hook=hook,
        sleep_fn=lambda _s: None,
    )
    res_hook = arena_hook.run_stage(stage, initial_stamina=240)
    assert res_hook.succeeded is True
    assert res_hook.runs_completed == 1
    assert hook.ticks == [0]


@pytest.mark.unit
def test_stamina_combat_action_custom_action_wiring_and_classify() -> None:
    catalog = load_stamina_catalog()
    ctrl = _FakeController()

    # Pure classify_arena_state checks
    state_load, _ = classify_arena_state(
        np.zeros((720, 1280, 3), dtype=np.uint8),
        lambda _f, roi: [((1200, 640, 50, 20), "68%")] if roi == catalog.arena_roi("loading") else [],
        catalog,
    )
    assert state_load is ArenaState.LOADING

    state_world, _ = classify_arena_state(
        np.zeros((720, 1280, 3), dtype=np.uint8),
        lambda _f, roi: [((1150, 680, 60, 20), "功能轮盘")] if roi == catalog.arena_roi("world_hud") else [],
        catalog,
    )
    assert state_world is ArenaState.WORLD_IDLE

    # StaminaCombatAction with mocked MaaFramework Context + RunArg (dry_run=True)
    action = StaminaCombatAction(
        catalog=catalog,
        ocr_fn_override=lambda _f, roi: (
            [((1053, 30, 65, 20), "120/240")] if roi == catalog.arena_roi("stamina_counter") else []
        ),
    )
    fake_context = SimpleNamespace(
        get_node_data=lambda _name: {
            "attach": {
                "enabled": True,
                "category": "equipment_prep",
                "stage_id": "wolf_king_hunt",
                "max_runs": 2,
                "min_stamina_reserve": 30,
                "dry_run": True,
            }
        },
        tasker=SimpleNamespace(controller=ctrl, stopping=False),
    )
    fake_argv = SimpleNamespace(
        node_name="SP_Stamina_CombatRun",
        custom_action_param="{}",
    )
    run_res = action.run(fake_context, fake_argv)  # type: ignore[arg-type]
    assert run_res.success is True
    assert action.last_result is not None
    assert action.last_result.stage_id == "wolf_king_hunt"
    assert action.last_result.stamina_initial == 120
    assert action.last_result.stop_reason is CombatStopReason.DRY_RUN_COMPLETE

    # Factory & HSM anchor descriptor
    actions_map = create_combat_actions(catalog=catalog)
    assert StaminaCombatAction.NAME in actions_map
    anchors = describe_module_anchors()
    assert anchors["subtree_anchor"] == COMBAT_SUBTREE_ANCHOR
    assert anchors["custom_action"] == StaminaCombatAction.NAME


@pytest.mark.unit
def test_cli_daily_stamina_list_refusal_guard_and_dry_run(
    capsys: pytest.CaptureFixture[str],
    tmp_path: Path,
) -> None:
    # 1. `maasp daily stamina list --json` prints all 24 stages
    rc_list = cli_main(["daily", "stamina", "list", "--json"])
    assert rc_list == 0
    list_out = json.loads(capsys.readouterr().out)
    assert list_out["count"] == 24
    assert len(list_out["stages"]) == 24

    # 2. Category filter returns 2 weekly bosses
    rc_wk = cli_main(["daily", "stamina", "list", "--category", "major_case_review", "--json"])
    assert rc_wk == 0
    wk_out = json.loads(capsys.readouterr().out)
    assert wk_out["count"] == 2
    assert {s["id"] for s in wk_out["stages"]} == {"eternity_and_instant", "farewell_and_immolation"}

    # 3. 0-stamina refusal guard: live run without --allow-spend-stamina exits 2 without touching window
    rc_refuse = cli_main(["daily", "stamina", "run", "--category", "daily_prep", "--stage", "fund_raising"])
    assert rc_refuse == 2
    assert "--allow-spend-stamina" in capsys.readouterr().err

    # 4. Dry-run validates all pipeline nodes and overrides offline
    rc_dry = cli_main(
        [
            "daily",
            "stamina",
            "run",
            "--category",
            "equipment_prep",
            "--stage",
            "wolf_king_hunt",
            "--max-runs",
            "2",
            "--min-reserve",
            "30",
            "--settings-guard",
            "auto_restore",
            "--dry-run",
            "--json",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "maa_user"),
        ]
    )
    assert rc_dry == 0
    dry_out = json.loads(capsys.readouterr().out)
    assert dry_out["ok"] is True
    assert dry_out["dry_run"] is True
    assert dry_out["stage_id"] == "wolf_king_hunt"
    assert dry_out["min_stamina_reserve"] == 30
    assert dry_out["missing"] == []

    # 5. Category/stage mismatch fails fast with exit 2
    rc_bad = cli_main(
        ["daily", "stamina", "run", "--category", "daily_prep", "--stage", "wolf_king_hunt", "--dry-run"]
    )
    assert rc_bad == 2
    assert "belongs to category" in capsys.readouterr().err


# ---------------------------------------------------------------------------
# 3. Offline MaaFramework OCR Replay on Real Stamina Captures (ocr + slow)
# ---------------------------------------------------------------------------


@pytest.fixture(scope="module")
def stamina_ocr_harness(tmp_path_factory: pytest.TempPathFactory):
    tmp_dir = tmp_path_factory.mktemp("maa_stamina_offline")
    frame_box: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    controller = StaticImageController(lambda: frame_box["img"])
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_dir,
        inference_provider="cpu",
    )
    with MaaSPRuntime(controller, cfg) as runtime:
        yield runtime, frame_box


def _probe_node(
    runtime: MaaSPRuntime,
    frame_box: dict[str, np.ndarray],
    path: Path,
    node_name: str,
) -> bool:
    assert path.is_file(), f"Missing capture: {path}"
    img = cv2.imread(str(path))
    assert img is not None
    frame_box["img"] = img
    detail: Any = runtime.run_task(
        node_name,
        pipeline_override={
            node_name: {
                "enabled": True,
                "action": {"type": "DoNothing"},
                "next": [],
                "on_error": [],
                "pre_delay": 0,
                "post_delay": 0,
                "timeout": 200,
                "rate_limit": 50,
            }
        },
    )
    if not detail or not detail.nodes or detail.nodes[0].recognition is None:
        return False
    return bool(detail.nodes[0].recognition.hit)


@pytest.mark.ocr
@pytest.mark.slow
def test_stamina_pipeline_offline_ocr_verification_all_captures(stamina_ocr_harness) -> None:
    runtime, frame_box = stamina_ocr_harness
    catalog = load_stamina_catalog()
    assert runtime.tasker is not None
    ocr_fn = make_tasker_ocr_fn(runtime.tasker)

    # 01_todo_entry.png: Trials tab active, sidebar visible, stamina 88/240
    cap01 = STAMINA_CAPTURES_DIR / "01_todo_entry.png"
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_TrialsReady") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_Cat_DailyPrep") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_Cat_PotentialExplore") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_Cat_EquipmentPrep") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_Cat_SkillAccum") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_Cat_MajorCaseReview") is True
    assert _probe_node(runtime, frame_box, cap01, "SP_Stamina_RefillGuard") is False
    img01 = cv2.imread(str(cap01))
    assert img01 is not None
    st_entries = ocr_fn(img01, catalog.ui_roi("stamina_counter"))
    assert parse_stamina_counter(" ".join(t for _, t in st_entries)) == (88, 240)

    # 04..08 category tabs -> ready nodes match exclusively on their respective tabs
    cap04 = STAMINA_CAPTURES_DIR / "04_tab_daily_prep.png"
    assert _probe_node(runtime, frame_box, cap04, "SP_Stamina_DailyPrep_Ready") is True
    assert _probe_node(runtime, frame_box, cap04, "SP_Stamina_Potential_Ready") is False
    assert _probe_node(runtime, frame_box, cap04, "SP_Stamina_Weekly_Ready") is False

    cap05 = STAMINA_CAPTURES_DIR / "05_tab_potential_explore.png"
    cap05b = STAMINA_CAPTURES_DIR / "05b_potential_scrolled.png"
    assert _probe_node(runtime, frame_box, cap05, "SP_Stamina_Potential_Ready") is True
    assert _probe_node(runtime, frame_box, cap05b, "SP_Stamina_Potential_Ready") is True

    cap06 = STAMINA_CAPTURES_DIR / "06_tab_equipment_prep.png"
    cap06b = STAMINA_CAPTURES_DIR / "06b_equipment_scrolled.png"
    assert _probe_node(runtime, frame_box, cap06, "SP_Stamina_Equipment_Ready") is True
    assert _probe_node(runtime, frame_box, cap06b, "SP_Stamina_Equipment_Ready") is True
    assert _probe_node(runtime, frame_box, cap06, "SP_Stamina_DailyPrep_Ready") is False

    cap07 = STAMINA_CAPTURES_DIR / "07_tab_skill_accum.png"
    assert _probe_node(runtime, frame_box, cap07, "SP_Stamina_Skill_Ready") is True
    assert _probe_node(runtime, frame_box, cap07, "SP_Stamina_Equipment_Ready") is False

    cap08 = STAMINA_CAPTURES_DIR / "08_tab_major_case_review.png"
    assert _probe_node(runtime, frame_box, cap08, "SP_Stamina_Weekly_Ready") is True
    assert _probe_node(runtime, frame_box, cap08, "SP_Stamina_Skill_Ready") is False

    # 09a_todo_hilbert_hotel.png: NOT on Trials header, CAN click top 历练 tab to switch back
    cap09a = STAMINA_CAPTURES_DIR / "09a_todo_hilbert_hotel.png"
    assert _probe_node(runtime, frame_box, cap09a, "SP_Stamina_TrialsReady") is False
    assert _probe_node(runtime, frame_box, cap09a, "SP_Stamina_SwitchToTrialsTab") is True

    # 12 & 14: World map fast travel confirmation screens (funds & wolf king)
    cap12 = STAMINA_CAPTURES_DIR / "12_goto_funds_result.png"
    cap14 = STAMINA_CAPTURES_DIR / "14_goto_equip_wolf.png"
    assert _probe_node(runtime, frame_box, cap12, "SP_Stamina_MapPin_FastTravel") is True
    assert _probe_node(runtime, frame_box, cap14, "SP_Stamina_MapPin_FastTravel") is True
    assert _probe_node(runtime, frame_box, cap12, "SP_Stamina_Weekly_EnterTrial") is False

    # 15: Weekly boss difficulty page (direct enter + 0/3 attempts + 89/240 stamina)
    cap15 = STAMINA_CAPTURES_DIR / "15_goto_weekly_boss.png"
    assert _probe_node(runtime, frame_box, cap15, "SP_Stamina_Weekly_EnterTrial") is True
    assert _probe_node(runtime, frame_box, cap15, "SP_Stamina_MapPin_FastTravel") is False
    img15 = cv2.imread(str(cap15))
    assert img15 is not None
    wk_entries = ocr_fn(img15, catalog.ui_roi("weekly_attempts"))
    assert parse_weekly_attempts(" ".join(t for _, t in wk_entries)) == (0, 3)
    st15_entries = ocr_fn(img15, catalog.ui_roi("stamina_counter"))
    assert parse_stamina_counter(" ".join(t for _, t in st15_entries)) == (89, 240)

    # Negative check on /world/idle -> F2 trigger hits, TrialsReady does NOT
    world_cap = WORLD_CAPTURES_DIR / "02_main_world.png"
    assert _probe_node(runtime, frame_box, world_cap, "SP_Stamina_PressF2FromWorld") is True
    assert _probe_node(runtime, frame_box, world_cap, "SP_Stamina_TrialsReady") is False
