from __future__ import annotations

import ast
import json
from typing import Any

import numpy as np
import pytest
from jsonschema import Draft202012Validator

from maasp.domains.combat import (
    DEFAULT_STAMINA_CATALOG_PATH,
    BoundedArenaController,
    CombatCategoryId,
    CombatConfig,
    CombatStopReason,
    EntryRoute,
    StaminaCombatAction,
    StaminaStageCatalog,
    can_afford_next_run,
    load_raw_stamina_catalog_doc,
    load_stamina_catalog,
    parse_stamina_counter,
    parse_weekly_attempts,
)
from maasp.platform.config import PROJECT_ROOT

COMBAT_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "combat"
STAMINA_SCHEMA_PATH = PROJECT_ROOT / "schemas" / "stamina_stages.schema.json"


class _NullController:
    def __init__(self) -> None:
        self.events: list[tuple[str, Any]] = []

    def post_screencap(self) -> Any:
        frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        return type("_Job", (), {"succeeded": True, "wait": lambda s: s, "get": lambda _s: frame})()


class _SpyGuard:
    def __init__(self) -> None:
        self.entered = 0

    def __enter__(self) -> _SpyGuard:
        self.entered += 1
        return self

    def __exit__(self, *_args: Any) -> None:
        return None


@pytest.mark.unit
def test_combat_layer2_ast_isolation() -> None:
    py_files = sorted(COMBAT_SRC_DIR.rglob("*.py"))
    assert len(py_files) >= 5
    allowed = ("maasp.platform", "maasp.vision", "maasp.c3", "maasp.ariadne", "maasp.domains.combat")
    for py_file in py_files:
        tree = ast.parse(py_file.read_text(encoding="utf-8"), filename=str(py_file))
        for node in ast.walk(tree):
            mods = (
                [a.name for a in node.names]
                if isinstance(node, ast.Import)
                else (
                    [node.module]
                    if isinstance(node, ast.ImportFrom) and node.level == 0 and node.module
                    else []
                )
            )
            for mod in mods:
                if mod == "maasp" or mod.startswith("maasp."):
                    assert mod.startswith(allowed), f"Forbidden import in {py_file.name}: {mod}"


@pytest.mark.unit
def test_stamina_schema_and_all_24_stages_catalog() -> None:
    schema_doc = json.loads(STAMINA_SCHEMA_PATH.read_text(encoding="utf-8"))
    data_doc = load_raw_stamina_catalog_doc(DEFAULT_STAMINA_CATALOG_PATH)
    Draft202012Validator.check_schema(schema_doc)
    assert list(Draft202012Validator(schema_doc).iter_errors(data_doc)) == []

    catalog = load_stamina_catalog()
    assert isinstance(catalog, StaminaStageCatalog)
    assert len(catalog.categories) == 5 and len(catalog.stages) == 24
    expected_counts = {
        CombatCategoryId.DAILY_PREP.value: 3,
        CombatCategoryId.POTENTIAL_EXPLORE.value: 7,
        CombatCategoryId.EQUIPMENT_PREP.value: 6,
        CombatCategoryId.SKILL_ACCUM.value: 6,
        CombatCategoryId.MAJOR_CASE_REVIEW.value: 2,
    }
    for cat_id, count in expected_counts.items():
        assert len(catalog.list_stages(cat_id)) == count

    seen_ids: set[str] = set()
    for stage in catalog.stages:
        assert stage.id not in seen_ids
        seen_ids.add(stage.id)
        x, y, w, h = stage.card_roi
        gx, gy = stage.goto_click_xy
        assert x >= 0 and x + w <= 1280 and y >= 0 and y + h <= 720
        assert 0 <= gx <= 1280 and 0 <= gy <= 720
        if stage.category_id == CombatCategoryId.MAJOR_CASE_REVIEW.value:
            assert (stage.stamina_cost, stage.weekly_reward_limit, stage.entry_route) == (
                60,
                3,
                EntryRoute.DIRECT_DIFFICULTY_SELECT,
            )
        else:
            assert (stage.stamina_cost, stage.weekly_reward_limit, stage.entry_route) == (
                30,
                None,
                EntryRoute.WORLD_MAP_FAST_TRAVEL,
            )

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
    combat_pipe_dir = PROJECT_ROOT / "assets" / "resource" / "base" / "pipeline" / "domains" / "combat"
    doc: dict[str, Any] = {}
    for pf in sorted(combat_pipe_dir.glob("*.json")):
        doc.update(json.loads(pf.read_text(encoding="utf-8")))

    assert "SP_StaminaDailyPrep" not in json.dumps(doc, ensure_ascii=False)
    for required in (
        "SP_ClaimStamina",
        "SP_Stamina_EnterTrialsLoop",
        "SP_Stamina_Ariadne_EnterTrials",
        "SP_Stamina_PressF2FromWorld",
        "SP_Stamina_SwitchToTrialsTab",
        "SP_Stamina_TrialsReady",
        "SP_Stamina_SelectCategory",
        "SP_Stamina_EnterTargetStage",
        "SP_Stamina_RouteToArena",
        "SP_Stamina_RefillGuard",
        "SP_Stamina_MapPin_FastTravel",
        "SP_Stamina_Weekly_EnterTrial",
        "SP_Stamina_CombatRun",
        "SP_Stamina_ReturnWorld",
        "SP_Stamina_Ariadne_ReturnWorld",
    ):
        assert required in doc

    combat_node = doc["SP_Stamina_CombatRun"]
    assert combat_node["action"]["param"]["custom_action"] == StaminaCombatAction.NAME
    assert combat_node["attach"]["enabled"] is False
    assert combat_node["attach"]["use_settings_guard"] is True
    assert combat_node["next"] == ["SP_Stamina_ReturnWorld"]
    assert doc["SP_Stamina_RouteToArena"]["next"][0] == "SP_Stamina_RefillGuard"

    trials_only = json.loads((combat_pipe_dir / "trials_select.json").read_text(encoding="utf-8"))
    assert trials_only["SP_Stamina_EnterTrialsLoop"]["next"][:2] == [
        "SP_Stamina_TrialsReady",
        "[JumpBack]SP_Stamina_Ariadne_EnterTrials",
    ]
    assert trials_only["SP_Stamina_Ariadne_EnterTrials"]["action"]["param"]["custom_action_param"] == {
        "target": "sp://combat/trial_menu",
        "fallback_on_failure": True,
    }
    assert trials_only["SP_Stamina_ReturnWorld"]["next"][:2] == [
        "SP_MainWorld_Reached",
        "[JumpBack]SP_Stamina_Ariadne_ReturnWorld",
    ]
    assert trials_only["SP_Stamina_Ariadne_ReturnWorld"]["action"]["param"]["custom_action_param"] == {
        "target": "sp://world/idle",
        "fallback_on_failure": True,
    }


@pytest.mark.unit
def test_stamina_parsers_and_opt_in_reserve_guardrails() -> None:
    assert parse_stamina_counter("88/240") == (88, 240)
    assert parse_stamina_counter("  89 / 240 ") == (89, 240)
    assert parse_stamina_counter("invalid") is None
    assert parse_weekly_attempts("本周可收取奖励次数:0/3") == (0, 3)
    assert parse_weekly_attempts("本周剩余收取奖励次数：2/3") == (2, 3)
    assert parse_weekly_attempts("none") is None

    assert can_afford_next_run(90, 30, 60) is True
    assert can_afford_next_run(89, 30, 60) is False
    assert can_afford_next_run(None, 30, 0) is False
    assert CombatConfig().enabled is False
    cfg = CombatConfig.from_params({"enabled": True, "max_runs": 3, "min_stamina_reserve": 30})
    assert (cfg.enabled, cfg.max_runs, cfg.min_stamina_reserve) == (True, 3, 30)

    catalog = load_stamina_catalog()
    stage = catalog.get_stage("fund_raising")
    weekly_stage = catalog.get_stage("farewell_and_immolation")
    ctrl = _NullController()
    spy = _SpyGuard()

    off = BoundedArenaController(
        ctrl,
        ocr_fn=lambda _f, _r: [],
        config=CombatConfig(enabled=False),
        catalog=catalog,
        settings_guard=spy,
    ).run_stage(stage, initial_stamina=240)
    assert (off.succeeded, off.stop_reason, off.runs_completed, spy.entered) == (
        True,
        CombatStopReason.OPT_IN_DISABLED,
        0,
        0,
    )

    arena_on = BoundedArenaController(
        ctrl,
        ocr_fn=lambda _f, _r: [],
        config=CombatConfig(enabled=True, max_runs=2, min_stamina_reserve=60),
        catalog=catalog,
        settings_guard=spy,
        sleep_fn=lambda _s: None,
    )
    res_reserve = arena_on.run_stage(stage, initial_stamina=80)
    assert (res_reserve.succeeded, res_reserve.stop_reason) == (
        True,
        CombatStopReason.STAMINA_RESERVE_REACHED,
    )
    res_weekly = arena_on.run_stage(weekly_stage, initial_stamina=240, weekly_attempts_remaining=0)
    assert (res_weekly.succeeded, res_weekly.stop_reason) == (True, CombatStopReason.WEEKLY_LIMIT_REACHED)
