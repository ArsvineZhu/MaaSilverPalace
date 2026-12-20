from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.cli import main as cli_main
from maasp.composition import create_runtime
from maasp.domains.dailies import (
    DAILY_TASK_BY_KEY,
    DEFAULT_DAILY_TASKS,
    build_starter_profile,
    compile_daily_profile,
    format_daily_tasks_table,
    parse_daily_tasks,
    write_starter_profile,
)
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.game import resolve_navigation_target
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    DEFAULT_ZH_CN_OVERLAY,
    PROJECT_ROOT,
    RuntimeConfig,
    daily_resource_overlays,
)
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import MaaSPRuntime

WORLD_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "world"
ZH_PIPELINE_DIR = DEFAULT_ZH_CN_OVERLAY / "pipeline"


@pytest.mark.unit
def test_parse_daily_tasks_and_navigation_targets() -> None:
    # Default dailies exclude volatile limited events and opt-in combat stamina
    assert DEFAULT_DAILY_TASKS == ("mail", "estate", "todo", "pass")
    assert DAILY_TASK_BY_KEY["events"].default_enabled is False
    assert DAILY_TASK_BY_KEY["stamina"].default_enabled is False
    assert DAILY_TASK_BY_KEY["stamina"].zero_stamina is False
    table = format_daily_tasks_table()
    assert "mail,estate,todo,pass" in table
    assert "opt-in" in table
    assert "daily stamina list" in table

    assert parse_daily_tasks(",".join(DEFAULT_DAILY_TASKS)) == [
        "SP_ClaimMail",
        "SP_ClaimEstate",
        "SP_ClaimTodo",
        "SP_ClaimPass",
    ]
    assert parse_daily_tasks("mail,estate,todo,pass,events") == [
        "SP_ClaimMail",
        "SP_ClaimEstate",
        "SP_ClaimTodo",
        "SP_ClaimPass",
        "SP_ClaimEvents",
    ]
    assert parse_daily_tasks("mail,SP_EnsureMainWorld") == [
        "SP_ClaimMail",
        "SP_EnsureMainWorld",
    ]
    with pytest.raises(ValueError):
        parse_daily_tasks("unknown_task")
    with pytest.raises(ValueError):
        parse_daily_tasks(" , ")

    sg_target = resolve_navigation_target("scarlet-gambit")
    assert sg_target.goto_entry == "SP_Goto_ScarletGambit"
    assert sg_target.exit_entry == "SP_Exit_ScarletGambit"
    assert resolve_navigation_target("sg").id == "scarlet-gambit"
    with pytest.raises(ValueError):
        resolve_navigation_target("unknown-target")


@pytest.mark.unit
def test_interface_json_wires_all_verified_dailies_and_navigation() -> None:
    doc = json.loads((PROJECT_ROOT / "assets" / "interface.json").read_text(encoding="utf-8"))
    assert doc["interface_version"] == 2
    controllers = {c["name"]: c for c in doc["controller"]}
    assert controllers["Win32-Background"]["display_short_side"] == 720
    assert controllers["Win32-Background"]["win32"]["mouse"] == "SendMessageWithCursorPos"

    # Groups strictly follow player workflow: daily (expanded), events (collapsed), tools (collapsed)
    groups = doc["group"]
    assert [g["name"] for g in groups] == ["daily", "events", "tools"]
    assert groups[0]["default_expand"] is True
    assert groups[1]["default_expand"] is False
    assert groups[2]["default_expand"] is False

    # Tasks in exact player daily execution order (single self-contained ScarletGambit, no 3-box split)
    task_list = doc["task"]
    assert [t["name"] for t in task_list] == [
        "StartGame",
        "ClaimMail",
        "ClaimEstate",
        "ScarletGambit",
        "Coffeehouse",
        "CombatStamina",
        "ClaimTodo",
        "ClaimPass",
        "CloseGame",
        "ClaimEvents",
        "ReturnMainWorld",
    ]
    tasks = {t["name"]: t for t in task_list}
    assert "GotoScarletGambit" not in tasks
    assert "ExitScarletGambit" not in tasks

    for name, entry, group_name in (
        ("StartGame", "SP_StartGame", "daily"),
        ("ClaimMail", "SP_ClaimMail", "daily"),
        ("ClaimEstate", "SP_ClaimEstate", "daily"),
        ("ScarletGambit", "SP_Run_ScarletGambit", "daily"),
        ("Coffeehouse", "SP_Run_Coffeehouse", "daily"),
        ("CombatStamina", "SP_ClaimStamina", "daily"),
        ("ClaimTodo", "SP_ClaimTodo", "daily"),
        ("ClaimPass", "SP_ClaimPass", "daily"),
        ("CloseGame", "SP_CloseGame", "daily"),
        ("ClaimEvents", "SP_ClaimEvents", "events"),
        ("ReturnMainWorld", "SP_EnsureMainWorld", "tools"),
    ):
        assert tasks[name]["entry"] == entry
        assert tasks[name]["group"] == [group_name]
        assert tasks[name].get("description")

    # Volatile events, opt-in minigames, combat stamina & destructive close are unchecked by default
    assert tasks["Coffeehouse"]["default_check"] is False
    assert tasks["CombatStamina"]["default_check"] is False
    assert tasks["ClaimEvents"]["default_check"] is False
    assert tasks["CloseGame"]["default_check"] is False

    # Every daily task exposes granular sub-options (no bare black-box buttons!)
    assert tasks["StartGame"]["option"] == ["StartGame_LaunchMode", "StartGame_MonthlyCard"]
    assert tasks["ClaimMail"]["option"] == ["Mail_Actions"]
    assert tasks["ClaimEstate"]["option"] == ["Estate_Actions"]
    assert tasks["Coffeehouse"]["option"] == [
        "Coffee_AutoNavigate",
        "Coffee_Stage",
        "Coffee_Runs",
        "Coffee_ClaimRewards",
    ]
    assert tasks["CombatStamina"]["option"] == [
        "Stamina_SpendGuard",
        "Stamina_Category",
        "Stamina_Stage",
        "Stamina_MaxRuns",
        "Stamina_MinReserve",
        "Stamina_SettingsGuard",
    ]
    assert tasks["ClaimTodo"]["option"] == ["Todo_Actions"]
    assert tasks["ClaimPass"]["option"] == ["Pass_Scopes"]
    assert tasks["ClaimEvents"]["option"] == ["Event_Tabs"]
    assert tasks["CloseGame"]["option"] == ["CloseGameCloseLauncher"]
    assert "SG_AutoNavigate" in tasks["ScarletGambit"]["option"]
    assert doc["option"]["Coffee_AutoNavigate"]["default_case"] == "auto_enter_exit"
    assert doc["option"]["Coffee_Stage"]["default_case"] == "1"
    assert doc["option"]["Coffee_Runs"]["default_case"] == "1"
    assert doc["option"]["Coffee_ClaimRewards"]["default_case"] == "skip"
    assert doc["option"]["Stamina_SpendGuard"]["default_case"] == "dry_run_only"
    assert doc["option"]["Stamina_Category"]["default_case"] == "daily_prep"
    assert doc["option"]["Stamina_Stage"]["default_case"] == "auto"
    assert doc["option"]["Stamina_MaxRuns"]["default_case"] == "1"
    assert doc["option"]["Stamina_MinReserve"]["default_case"] == "0"
    assert doc["option"]["Stamina_SettingsGuard"]["default_case"] == "auto_restore"
    assert len(doc["option"]["Stamina_Stage"]["cases"]) == 25  # auto + 24 stages
    assert doc["option"]["StartGame_LaunchMode"]["default_case"] == "attach_existing"
    assert doc["option"]["StartGame_MonthlyCard"]["default_case"] == ["auto_claim_monthly_card"]
    assert doc["option"]["Mail_Actions"]["default_case"] == ["claim_all"]
    assert doc["option"]["Estate_Actions"]["default_case"] == ["normal_income"]
    assert doc["option"]["Todo_Actions"]["default_case"] == ["claim_tasks", "claim_milestones"]
    assert doc["option"]["Pass_Scopes"]["default_case"] == [
        "daily_chronicles",
        "weekly_chronicles",
        "season_chronicles",
        "level_rewards",
    ]
    assert doc["option"]["Event_Tabs"]["default_case"] == ["14day_deduction", "opening_signin"]
    assert doc["option"]["SG_AutoNavigate"]["default_case"] == "auto_enter_exit"
    assert doc["option"]["SG_ClaimRewards"]["default_case"] == "skip"

    # Verify every pipeline_override node key in assets/interface.json exists in base/zh_cn pipelines
    all_pipeline_nodes: set[str] = set()
    for pipe_dir in (DEFAULT_RESOURCE_DIR / "pipeline", ZH_PIPELINE_DIR):
        for pipe_path in pipe_dir.glob("*.json"):
            all_pipeline_nodes.update(json.loads(pipe_path.read_text(encoding="utf-8")).keys())

    for task_spec in task_list:
        for node_name in task_spec.get("pipeline_override", {}):
            assert node_name in all_pipeline_nodes, (
                f"interface.json task.{task_spec['name']}.pipeline_override references unknown node {node_name!r}"
            )
    for opt_name, opt_spec in doc["option"].items():
        for case in opt_spec.get("cases", []):
            for node_name in case.get("pipeline_override", {}):
                assert node_name in all_pipeline_nodes, (
                    f"interface.json option.{opt_name}.{case['name']}.pipeline_override "
                    f"references unknown node {node_name!r}"
                )

    # Clean player presets (events excluded from all default daily presets!)
    presets = {p["name"]: p for p in doc["preset"]}
    for pname in ("ZeroStaminaDaily", "DailyWithGambitZeroStamina", "DailyWithGambitFreeTime"):
        assert pname in presets
        ptasks = {t["name"]: t for t in presets[pname]["task"]}
        assert ptasks["StartGame"]["enabled"] is True
        assert ptasks["ClaimMail"]["enabled"] is True
        assert ptasks["ClaimEstate"]["enabled"] is True
        assert ptasks["ClaimTodo"]["enabled"] is True
        assert ptasks["ClaimPass"]["enabled"] is True
        assert ptasks["ClaimEvents"]["enabled"] is False
        assert ptasks["CloseGame"]["enabled"] is False

    zero_tasks = {t["name"]: t for t in presets["ZeroStaminaDaily"]["task"]}
    assert zero_tasks["ScarletGambit"]["enabled"] is False
    assert zero_tasks["Coffeehouse"]["enabled"] is False
    assert zero_tasks["CombatStamina"]["enabled"] is False

    gambit_zero = {t["name"]: t for t in presets["DailyWithGambitZeroStamina"]["task"]}["ScarletGambit"]
    assert gambit_zero["enabled"] is True
    assert gambit_zero["option"]["SG_AutoNavigate"] == "auto_enter_exit"
    assert gambit_zero["option"]["SG_ClaimRewards"] == "skip"

    gambit_ft = {t["name"]: t for t in presets["DailyWithGambitFreeTime"]["task"]}["ScarletGambit"]
    assert gambit_ft["enabled"] is True
    assert gambit_ft["option"]["SG_AutoNavigate"] == "auto_enter_exit"
    assert gambit_ft["option"]["SG_ClaimRewards"] == "claim"
    assert gambit_ft["option"]["SG_FinaleMode"] == "finale"


@pytest.mark.unit
def test_fixed_pipeline_structural_guards() -> None:
    pass_doc = json.loads((ZH_PIPELINE_DIR / "pass.json").read_text(encoding="utf-8"))
    for node_name in (
        "SP_Pass_ClickClaimAllSafe",
        "SP_Pass_ClickClaimAllSafe_Weekly",
        "SP_Pass_ClickClaimAllSafe_Season",
        "SP_Pass_ClickClaimAllSafe_Rewards",
    ):
        roi = pass_doc[node_name]["recognition"]["param"]["roi"]
        assert roi == [780, 600, 280, 110]
        # Right edge 1060 must remain strictly left of paid button x=1081
        assert roi[0] + roi[2] < 1081

    events_doc = json.loads((ZH_PIPELINE_DIR / "events.json").read_text(encoding="utf-8"))
    assert events_doc["SP_Events_PageReady"]["next"][0] == "[JumpBack]SP_Events_14Day_Entry"
    assert events_doc["SP_Events_14Day_Entry"]["next"][0] == "SP_Events_Check14DayActive"
    assert events_doc["SP_Events_14Day_Entry"]["enabled"] is True
    assert events_doc["SP_Events_Opening_Entry"]["enabled"] is True

    mail_doc = json.loads((ZH_PIPELINE_DIR / "mail.json").read_text(encoding="utf-8"))
    assert mail_doc["SP_Mail_PageReady"]["next"][0] == "SP_Mail_ClaimAll_Entry"
    assert mail_doc["SP_Mail_ClaimAll_Entry"]["enabled"] is True

    todo_doc = json.loads((ZH_PIPELINE_DIR / "todo.json").read_text(encoding="utf-8"))
    assert todo_doc["SP_Todo_RoamReady"]["next"] == [
        "[JumpBack]SP_Todo_Tasks_Entry",
        "SP_Todo_Milestones_Entry",
        "SP_Todo_Exit",
    ]
    assert todo_doc["SP_Todo_Tasks_Entry"]["enabled"] is True
    assert todo_doc["SP_Todo_Milestones_Entry"]["enabled"] is True

    assert pass_doc["SP_Pass_PageReady"]["next"] == [
        "[JumpBack]SP_Pass_Chronicles_Entry",
        "SP_Pass_Rewards_Entry",
        "SP_Pass_Exit",
    ]
    for gate in (
        "SP_Pass_Chronicles_Entry",
        "SP_Pass_Daily_Entry",
        "SP_Pass_Weekly_Entry",
        "SP_Pass_Season_Entry",
        "SP_Pass_Rewards_Entry",
    ):
        assert pass_doc[gate]["enabled"] is True

    common_doc = json.loads((ZH_PIPELINE_DIR / "common.json").read_text(encoding="utf-8"))
    assert "[JumpBack]SP_Boot_MonthlyCardInterrupt" in common_doc["SP_StartGame"]["next"]
    assert "[JumpBack]SP_ReturnWorld_HomeIcon" in common_doc["SP_EnsureMainWorld"]["next"]
    assert "SP_Goto_ScarletGambit" in common_doc
    assert "SP_Exit_ScarletGambit" in common_doc
    assert "SP_Run_ScarletGambit" in common_doc
    assert common_doc["SP_Run_ScarletGambit"]["next"] == [
        "[JumpBack]SP_RunSG_AutoEnter",
        "[JumpBack]SP_RunSG_PlayOnce",
        "SP_RunSG_PostExit",
        "SP_RunSG_Done",
    ]
    assert common_doc["SP_RunSG_PlayOnce"]["next"] == ["SG_Init"]
    assert common_doc["SP_RunSG_PostExit"]["next"] == ["SP_Exit_ScarletGambit"]
    assert common_doc["SP_EscMenu_FromMainWorld"]["post_delay"] >= 2000

    sg_doc = json.loads(
        (DEFAULT_RESOURCE_DIR / "pipeline" / "scarlet_gambit.json").read_text(encoding="utf-8")
    )
    assert sg_doc["SP_Run_ScarletGambit"]["next"] == ["SG_Init"]
    # SG_Stop must be DoNothing (not StopTask) so SP_Run_ScarletGambit can proceed to SP_Exit_ScarletGambit
    assert sg_doc["SG_Stop"]["action"]["type"] == "DoNothing"
    assert sg_doc["SG_Stop"]["next"] == []

    fast_travel_next = common_doc["SP_SG_MapPin_FastTravel"]["next"]
    assert "SP_MainWorld_Reached" not in fast_travel_next
    assert "SP_SG_WalkToTable" in fast_travel_next
    assert fast_travel_next.index("SP_SG_InteractPrompt") < fast_travel_next.index("SP_SG_WalkToTable")

    goto_next = common_doc["SP_Goto_ScarletGambit"]["next"]
    assert "SP_SG_WalkToTable" in goto_next
    assert goto_next.index("SP_SG_InteractPrompt") < goto_next.index("SP_SG_WalkToTable")

    walk_node = common_doc["SP_SG_WalkToTable"]
    assert walk_node["action"]["type"] == "LongPressKey"
    assert walk_node["action"]["param"]["key"] in (87, [87])
    assert walk_node["action"]["param"]["duration"] >= 1000
    assert walk_node["max_hit"] >= 2

    estate_doc = json.loads((ZH_PIPELINE_DIR / "estate.json").read_text(encoding="utf-8"))
    assert estate_doc["SP_Estate_PageReady"]["next"][0] == "SP_Estate_NormalIncome_Entry"
    assert estate_doc["SP_Estate_NormalIncome_Entry"]["enabled"] is True
    assert estate_doc["SP_Estate_StagePlan_Entry"]["enabled"] is False
    assert "SP_Estate_StagePlan_ToastGuard" in estate_doc["SP_Estate_StagePlan_Entry"]["next"]
    assert "SP_Estate_StagePlan_StillOverview" in estate_doc["SP_Estate_StagePlan_Entry"]["next"]


@pytest.mark.unit
def test_reorderable_daily_profile_compilation_and_granular_overrides(tmp_path: Path) -> None:
    # 1. Starter profile generation & overwrite guard
    starter = build_starter_profile(preset_name="ZeroStaminaDaily")
    assert starter["schema_version"] == 1
    assert starter["name"] == "ZeroStaminaDaily"
    out_file = tmp_path / "daily_profile.json"
    write_starter_profile(out_file, preset_name="ZeroStaminaDaily")
    assert out_file.is_file()
    with pytest.raises(FileExistsError):
        write_starter_profile(out_file, preset_name="ZeroStaminaDaily", force=False)
    write_starter_profile(out_file, preset_name="DailyWithGambitZeroStamina", force=True)

    # 2. Arbitrary task reordering + per-task toggles + granular sub-options
    custom_doc: dict[str, Any] = {
        "schema_version": 1,
        "name": "CustomReorderTest",
        "return_world": True,
        "tasks": [
            {
                "name": "ClaimPass",
                "enabled": True,
                "options": {
                    "Pass_Scopes": ["level_rewards"],
                },
            },
            {
                "name": "ClaimMail",
                "enabled": False,
            },
            {
                "name": "ScarletGambit",
                "enabled": True,
                "options": {
                    "SG_AutoNavigate": "auto_enter_stay",
                    "SG_Difficulty": "3",
                    "SG_Character": "05_argos",
                    "SG_Runs": "2",
                    "SG_FinaleMode": "tally",
                    "SG_ClaimRewards": "skip",
                    "SG_ReorderInformants": "off",
                },
            },
            {
                "name": "ClaimEstate",
                "enabled": True,
                "options": {
                    "Estate_Actions": ["assist_dispatch"],
                },
            },
            {
                "name": "ClaimTodo",
                "enabled": True,
                "options": {
                    "Todo_Actions": ["claim_tasks"],
                },
            },
            {
                "name": "ClaimEvents",
                "enabled": True,
                "options": {
                    "Event_Tabs": ["opening_signin"],
                },
            },
            {
                "name": "StartGame",
                "enabled": True,
                "options": {
                    "StartGame_LaunchMode": "launch_client",
                    "StartGame_MonthlyCard": [],
                },
            },
        ],
    }

    plan = compile_daily_profile(custom_doc)
    # Exact user order preserved, disabled ClaimMail omitted, return_world appended
    assert [s.task_name for s in plan.steps] == [
        "ClaimPass",
        "ScarletGambit",
        "ClaimEstate",
        "ClaimTodo",
        "ClaimEvents",
        "StartGame",
        "ReturnMainWorld",
    ]
    assert [s.entry for s in plan.steps] == [
        "SP_ClaimPass",
        "SP_Run_ScarletGambit",
        "SP_ClaimEstate",
        "SP_ClaimTodo",
        "SP_ClaimEvents",
        "SP_StartGame",
        "SP_EnsureMainWorld",
    ]

    steps_by_name = {s.task_name: s for s in plan.steps}

    # Pass_Scopes=["level_rewards"] disables chronicles tab entirely & enables rewards only
    pass_ov = steps_by_name["ClaimPass"].pipeline_override
    assert pass_ov["SP_Pass_Chronicles_Entry"]["enabled"] is False
    assert pass_ov["SP_Pass_Daily_Entry"]["enabled"] is False
    assert pass_ov["SP_Pass_Weekly_Entry"]["enabled"] is False
    assert pass_ov["SP_Pass_Season_Entry"]["enabled"] is False
    assert pass_ov["SP_Pass_Rewards_Entry"]["enabled"] is True

    # ScarletGambit deep-merges all SG_Init.attach keys + auto-nav gates
    sg_ov = steps_by_name["ScarletGambit"].pipeline_override
    assert sg_ov["SP_RunSG_AutoEnter"]["enabled"] is True
    assert sg_ov["SP_RunSG_PostExit"]["enabled"] is False
    assert sg_ov["SG_Init"]["attach"] == {
        "difficulty": 3,
        "character": "05_argos",
        "runs": 2,
        "finale_mode": "tally",
        "claim_rewards": False,
        "reorder_informants": False,
    }

    # Estate_Actions=["assist_dispatch"] disables normal_income & stage_plan
    est_ov = steps_by_name["ClaimEstate"].pipeline_override
    assert est_ov["SP_Estate_NormalIncome_Entry"]["enabled"] is False
    assert est_ov["SP_Estate_AssistDispatch_Entry"]["enabled"] is True
    assert est_ov["SP_Estate_StagePlan_Entry"]["enabled"] is False

    # Todo_Actions=["claim_tasks"] disables milestones
    todo_ov = steps_by_name["ClaimTodo"].pipeline_override
    assert todo_ov["SP_Todo_Tasks_Entry"]["enabled"] is True
    assert todo_ov["SP_Todo_Milestones_Entry"]["enabled"] is False

    # Event_Tabs=["opening_signin"] disables 14-day tab
    ev_ov = steps_by_name["ClaimEvents"].pipeline_override
    assert ev_ov["SP_Events_14Day_Entry"]["enabled"] is False
    assert ev_ov["SP_Events_Opening_Entry"]["enabled"] is True

    # StartGame launch_client + monthly card disabled
    st_ov = steps_by_name["StartGame"].pipeline_override
    assert st_ov["SP_Launch_TryDirectClient"]["enabled"] is True
    assert st_ov["SP_Launch_TryLauncher"]["enabled"] is False
    assert st_ov["SP_StartGame_ClickMonthlyCard"]["enabled"] is False
    assert st_ov["SP_Boot_MonthlyCardInterrupt"]["enabled"] is False

    # Pass_Scopes=["weekly_chronicles"] enables chronicles + weekly only
    weekly_plan = compile_daily_profile(
        {
            "schema_version": 1,
            "tasks": [{"name": "pass", "options": {"Pass_Scopes": ["weekly_chronicles"]}}],
        }
    )
    w_ov = weekly_plan.steps[0].pipeline_override
    assert w_ov["SP_Pass_Chronicles_Entry"]["enabled"] is True
    assert w_ov["SP_Pass_Weekly_Entry"]["enabled"] is True
    assert w_ov["SP_Pass_Daily_Entry"]["enabled"] is False
    assert w_ov["SP_Pass_Season_Entry"]["enabled"] is False
    assert w_ov["SP_Pass_Rewards_Entry"]["enabled"] is False

    # Full lineup aliases: coffeehouse + stamina compile cleanly with deep-merged overrides
    full_plan = compile_daily_profile(
        {
            "schema_version": 1,
            "tasks": [
                {
                    "name": "coffeehouse",
                    "options": {
                        "Coffee_Stage": "2",
                        "Coffee_Runs": "2",
                        "Coffee_ClaimRewards": "skip",
                    },
                },
                {
                    "name": "stamina",
                    "options": {
                        "Stamina_SpendGuard": "spend_natural_stamina",
                        "Stamina_Category": "equipment_prep",
                        "Stamina_Stage": "wolf_king_hunt",
                        "Stamina_MaxRuns": "3",
                        "Stamina_MinReserve": "60",
                        "Stamina_SettingsGuard": "auto_restore",
                    },
                },
            ],
        }
    )
    assert [s.task_name for s in full_plan.steps] == ["Coffeehouse", "CombatStamina"]
    cf_ov = full_plan.steps[0].pipeline_override
    assert cf_ov["SP_Coffee_PlayMatch"]["attach"]["stage_index"] == 1
    assert cf_ov["SP_Coffee_PlayMatch"]["attach"]["claim_rewards"] is False
    stamina_ov = full_plan.steps[1].pipeline_override
    assert stamina_ov["SP_Stamina_Cat_EquipmentPrep"]["enabled"] is True
    assert stamina_ov["SP_Stamina_Cat_DailyPrep"]["enabled"] is False
    assert stamina_ov["SP_Stamina_CombatRun"]["attach"] == {
        "enabled": True,
        "dry_run": False,
        "category": "equipment_prep",
        "stage_id": "wolf_king_hunt",
        "max_runs": 3,
        "min_stamina_reserve": 60,
        "use_settings_guard": True,
        "restore_settings_on_exit": True,
    }

    # Negative validation checks
    with pytest.raises(ValueError, match="Unknown daily profile task"):
        compile_daily_profile({"schema_version": 1, "tasks": [{"name": "NoSuchTask"}]})
    with pytest.raises(ValueError, match="unknown option"):
        compile_daily_profile(
            {"schema_version": 1, "tasks": [{"name": "ClaimTodo", "options": {"BadOpt": ["x"]}}]}
        )
    with pytest.raises(ValueError, match="unknown case"):
        compile_daily_profile(
            {"schema_version": 1, "tasks": [{"name": "ClaimTodo", "options": {"Todo_Actions": ["bad"]}}]}
        )
    with pytest.raises(ValueError, match="no enabled tasks"):
        compile_daily_profile({"schema_version": 1, "tasks": [{"name": "ClaimMail", "enabled": False}]})


@pytest.fixture(scope="module")
def world_daily_harness(tmp_path_factory: pytest.TempPathFactory):
    """Shared MaaFramework runtime loading base + ppocr_v6/small + zh_cn SP_* daily pipelines."""
    tmp_dir = tmp_path_factory.mktemp("maa_dailies_offline")
    frame_box: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    controller = StaticImageController(lambda: frame_box["img"])
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_dir,
        inference_provider="cpu",
    )
    with create_runtime(controller, cfg, session=RunSession(locale="zh_cn")) as runtime:
        yield runtime, frame_box


def _probe_node_hit_path(
    runtime: MaaSPRuntime,
    frame_box: dict[str, np.ndarray],
    path: Path,
    node_name: str,
) -> tuple[bool, Any]:
    assert path.is_file(), f"Missing capture: {path}"
    img = cv2.imread(str(path))
    assert img is not None
    frame_box["img"] = img

    detail = runtime.run_task(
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
    if not detail or not detail.nodes:
        return False, None
    reco = detail.nodes[0].recognition
    if reco is None:
        return False, None
    return bool(reco.hit), reco.best_result


def _probe_node_hit(
    runtime: MaaSPRuntime,
    frame_box: dict[str, np.ndarray],
    capture_name: str,
    node_name: str,
) -> tuple[bool, Any]:
    return _probe_node_hit_path(runtime, frame_box, WORLD_CAPTURES_DIR / capture_name, node_name)


@pytest.mark.ocr
@pytest.mark.slow
def test_bug1_pass_claim_all_safe_roi_hits_without_touching_paid(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness

    # Previously failed 100% on tight ROI [820,625,220,65] (dropped leading '一' -> '键收取')
    hit_chr, _ = _probe_node_hit(runtime, frame_box, "10b_pass_chronicles.png", "SP_Pass_ChroniclesReady")
    assert hit_chr is True
    for node_name in (
        "SP_Pass_ClickClaimAllSafe",
        "SP_Pass_ClickClaimAllSafe_Weekly",
        "SP_Pass_ClickClaimAllSafe_Season",
        "SP_Pass_ClickClaimAllSafe_Rewards",
    ):
        hit, best = _probe_node_hit(runtime, frame_box, "10b_pass_chronicles.png", node_name)
        assert hit is True, f"{node_name} missed 一键收取 on 10b_pass_chronicles.png"
        assert best is not None
        assert int(best.box[0] + best.box[2]) < 1081

    # Rewards page ready & never clicks paid button
    hit_ready, _ = _probe_node_hit(runtime, frame_box, "10_pass_rewards.png", "SP_Pass_PageReady")
    hit_rew, _ = _probe_node_hit(runtime, frame_box, "10_pass_rewards.png", "SP_Pass_RewardsReady")
    assert hit_ready is True
    assert hit_rew is True


@pytest.mark.ocr
@pytest.mark.slow
def test_bug2_events_14day_default_gold_tab_and_negative_safety(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness

    # Default gold-selected tab on 06_events.png now caught cleanly via right-panel header check!
    hit_page, _ = _probe_node_hit(runtime, frame_box, "06_events.png", "SP_Events_PageReady")
    hit_active, _ = _probe_node_hit(runtime, frame_box, "06_events.png", "SP_Events_Check14DayActive")
    hit_claim_neg, _ = _probe_node_hit(runtime, frame_box, "06_events.png", "SP_Events_Claim14Day")
    assert hit_page is True
    assert hit_active is True
    assert hit_claim_neg is False  # Must NOT click 明日可领 / 已领取

    # Opening check-in tab & negative safety guard
    hit_tab14, _ = _probe_node_hit(runtime, frame_box, "06b_events_opening.png", "SP_Events_Tab14Day")
    hit_open_neg, _ = _probe_node_hit(runtime, frame_box, "06b_events_opening.png", "SP_Events_ClaimOpening")
    assert hit_tab14 is True
    assert hit_open_neg is False


@pytest.mark.ocr
@pytest.mark.slow
def test_bug3_and_bug4_common_boot_loading_and_esc_page2_and_home_icon(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness

    # /boot/login anchors
    hit_start, _ = _probe_node_hit(runtime, frame_box, "00a_login.png", "SP_StartGame_ClickToStart")
    hit_exit, _ = _probe_node_hit(runtime, frame_box, "00a_login.png", "SP_StartGame_TitleIdleWake")
    assert hit_start is True
    assert hit_exit is True

    # Bug 3 fix: /boot/loading & /world/loading recognized cleanly on 00b_entering and 01_exit_sg
    hit_load_boot, _ = _probe_node_hit(runtime, frame_box, "00b_entering.png", "SP_StartGame_WaitLoading")
    hit_load_exit, _ = _probe_node_hit(runtime, frame_box, "01_exit_sg.png", "SP_StartGame_WaitLoading")
    hit_load_neg, _ = _probe_node_hit(
        runtime, frame_box, "00d_world_after_login.png", "SP_StartGame_WaitLoading"
    )
    assert hit_load_boot is True
    assert hit_load_exit is True
    assert hit_load_neg is False

    # /world/idle anchor (outdoor & indoor)
    assert _probe_node_hit(runtime, frame_box, "00d_world_after_login.png", "SP_InMainWorld_Check")[0] is True
    assert _probe_node_hit(runtime, frame_box, "02_main_world.png", "SP_MainWorld_Reached")[0] is True

    # /menu/root/page1 & Bug 4 fix: /menu/root/page2 with shifted 侦探联盟 [344,311]
    assert _probe_node_hit(runtime, frame_box, "03_esc_menu_p1.png", "SP_InEscMenu_Check")[0] is True
    assert _probe_node_hit(runtime, frame_box, "03_esc_menu_p1.png", "SP_EscMenu_Page1_Ready")[0] is True
    assert _probe_node_hit(runtime, frame_box, "04_esc_menu_p2.png", "SP_EscMenu_Page2_Back")[0] is True

    # O(1) Home-icon return hits deep menus and does NOT hit Main World
    assert _probe_node_hit(runtime, frame_box, "05_mail.png", "SP_ReturnWorld_HomeIcon")[0] is True
    assert (
        _probe_node_hit(runtime, frame_box, "07c_universal_affairs.png", "SP_ReturnWorld_HomeIcon")[0] is True
    )
    assert _probe_node_hit(runtime, frame_box, "02_main_world.png", "SP_ReturnWorld_HomeIcon")[0] is False


@pytest.mark.ocr
@pytest.mark.slow
def test_bug5_estate_toast_guard_and_mail_todo_and_sg_navigation(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness

    # Core Mail & Todo checks
    assert _probe_node_hit(runtime, frame_box, "05_mail.png", "SP_Mail_PageReady")[0] is True
    assert _probe_node_hit(runtime, frame_box, "05_mail.png", "SP_Mail_ClickClaimAll")[0] is True
    assert _probe_node_hit(runtime, frame_box, "08_todo_default.png", "SP_Todo_PageReady")[0] is True
    assert _probe_node_hit(runtime, frame_box, "08b_todo_roam.png", "SP_Todo_RoamReady")[0] is True

    # Core Estate & Bug 5 fix (Stage Plan toast guard on 11c_estate_stage_plan.png)
    assert _probe_node_hit(runtime, frame_box, "11_estate.png", "SP_Estate_PageReady")[0] is True
    assert _probe_node_hit(runtime, frame_box, "11_estate.png", "SP_Estate_ClickNormalIncome")[0] is True
    assert (
        _probe_node_hit(runtime, frame_box, "11c_estate_stage_plan.png", "SP_Estate_StagePlan_ToastGuard")[0]
        is True
    )
    assert (
        _probe_node_hit(runtime, frame_box, "11c_estate_stage_plan.png", "SP_Estate_StagePlan_StillOverview")[
            0
        ]
        is True
    )

    # Global HSM Scarlet Gambit subtree mount & unmount edges
    assert _probe_node_hit(runtime, frame_box, "03_esc_menu_p1.png", "SP_SG_Menu_ClickCityTrends")[0] is True
    assert _probe_node_hit(runtime, frame_box, "07_city_trends.png", "SP_SG_Trends_ClickAffairs")[0] is True
    assert (
        _probe_node_hit(runtime, frame_box, "07c_universal_affairs.png", "SP_SG_Affairs_ClickSG")[0] is True
    )
    assert (
        _probe_node_hit(runtime, frame_box, "07d_sg_from_affairs.png", "SP_SG_MapPin_FastTravel")[0] is True
    )
    assert _probe_node_hit(runtime, frame_box, "02_main_world.png", "SP_SG_InteractPrompt")[0] is True
    assert _probe_node_hit(runtime, frame_box, "00_sg_lobby.png", "SP_SG_LobbyReached")[0] is True
    assert _probe_node_hit(runtime, frame_box, "00_sg_lobby.png", "SP_SG_ClickExitX")[0] is True

    # Negative guards: SP_SG_WalkToTable floating-marker ROI [480,90,300,190] must not hit UI screens
    for neg_capture in (
        "00_sg_lobby.png",
        "07c_universal_affairs.png",
        "07d_sg_from_affairs.png",
        "00d_world_after_login.png",
    ):
        assert _probe_node_hit(runtime, frame_box, neg_capture, "SP_SG_WalkToTable")[0] is False

    # Self-contained SP_RunSG_AlreadyInSG hits SG Lobby and does NOT false-positive on Main World / ESC Menu
    assert _probe_node_hit(runtime, frame_box, "00_sg_lobby.png", "SP_RunSG_AlreadyInSG")[0] is True
    assert _probe_node_hit(runtime, frame_box, "02_main_world.png", "SP_RunSG_AlreadyInSG")[0] is False
    assert _probe_node_hit(runtime, frame_box, "03_esc_menu_p1.png", "SP_RunSG_AlreadyInSG")[0] is False

    # Optional local QA captures from live fast-travel spawn & post-walk probe
    spawn_cap = PROJECT_ROOT / "debug" / "daily_qa_fail_goto_sg.png"
    if spawn_cap.is_file():
        assert _probe_node_hit_path(runtime, frame_box, spawn_cap, "SP_SG_InteractPrompt")[0] is False
        assert _probe_node_hit_path(runtime, frame_box, spawn_cap, "SP_SG_WalkToTable")[0] is True

    probe_cap = PROJECT_ROOT / "debug" / "daily_qa_probe_w_sendmsg.png"
    if probe_cap.is_file():
        assert _probe_node_hit_path(runtime, frame_box, probe_cap, "SP_SG_InteractPrompt")[0] is True


@pytest.mark.ocr
@pytest.mark.slow
def test_self_contained_sp_run_scarlet_gambit_auto_enter_and_exit_modes(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness
    lobby_img = cv2.imread(str(WORLD_CAPTURES_DIR / "00_sg_lobby.png"))
    assert lobby_img is not None
    frame_box["img"] = lobby_img

    # Mode 1: auto_enter_exit (default) -> recognizes lobby, runs SG_Init -> SG_Stop -> enters SP_Exit_ScarletGambit
    detail_exit = runtime.run_task(
        "SP_Run_ScarletGambit",
        pipeline_override={
            "SG_Init": {"attach": {"runs": 0}},
            "SP_Exit_ScarletGambit": {"action": {"type": "DoNothing"}, "next": []},
        },
    )
    assert detail_exit is not None
    assert detail_exit.status.succeeded
    names_exit = [n.name for n in detail_exit.nodes]
    assert "SP_RunSG_AutoEnter" in names_exit
    assert "SP_SG_LobbyReached" in names_exit
    assert "SG_Init" in names_exit
    assert "SG_Stop" in names_exit
    assert "SP_RunSG_PostExit" in names_exit
    assert "SP_Exit_ScarletGambit" in names_exit

    # Mode 2: auto_enter_stay -> skips SP_Exit_ScarletGambit and stops cleanly at SP_RunSG_Done
    detail_stay = runtime.run_task(
        "SP_Run_ScarletGambit",
        pipeline_override={
            "SG_Init": {"attach": {"runs": 0}},
            "SP_RunSG_PostExit": {"enabled": False},
        },
    )
    assert detail_stay is not None
    assert detail_stay.status.succeeded
    names_stay = [n.name for n in detail_stay.nodes]
    assert "SP_RunSG_AutoEnter" in names_stay
    assert "SG_Init" in names_stay
    assert "SG_Stop" in names_stay
    assert "SP_Exit_ScarletGambit" not in names_stay
    assert "SP_RunSG_Done" in names_stay

    # Mode 3: lobby_only -> skips both AutoEnter and PostExit
    detail_manual = runtime.run_task(
        "SP_Run_ScarletGambit",
        pipeline_override={
            "SG_Init": {"attach": {"runs": 0}},
            "SP_RunSG_AutoEnter": {"enabled": False},
            "SP_RunSG_PostExit": {"enabled": False},
        },
    )
    assert detail_manual is not None
    assert detail_manual.status.succeeded
    names_manual = [n.name for n in detail_manual.nodes]
    assert "SP_RunSG_AutoEnter" not in names_manual
    assert "SG_Init" in names_manual
    assert "SG_Stop" in names_manual
    assert "SP_Exit_ScarletGambit" not in names_manual
    assert "SP_RunSG_Done" in names_manual


@pytest.mark.ocr
@pytest.mark.slow
def test_granular_suboption_gates_branch_cleanly_in_runtime(world_daily_harness) -> None:
    runtime, frame_box = world_daily_harness

    # 1. Todo_Actions=["claim_tasks"] skips milestones; ["claim_milestones"] skips task claiming
    todo_img = cv2.imread(str(WORLD_CAPTURES_DIR / "08b_todo_roam.png"))
    assert todo_img is not None
    frame_box["img"] = todo_img

    plan_tasks_only = compile_daily_profile(
        {"schema_version": 1, "tasks": [{"name": "ClaimTodo", "options": {"Todo_Actions": ["claim_tasks"]}}]}
    )
    ov_todo_tasks = dict(plan_tasks_only.steps[0].pipeline_override)
    ov_todo_tasks["SP_Todo_Exit"] = {
        "action": {"type": "DoNothing"},
        "post_delay": 0,
        "next": ["SP_Todo_Done"],
    }
    ov_todo_tasks["SP_Todo_ClaimTaskRow"] = {"action": {"type": "DoNothing"}, "post_delay": 0, "max_hit": 1}
    d_tasks = runtime.run_task("SP_Todo_RoamReady", pipeline_override=ov_todo_tasks)
    assert d_tasks is not None and d_tasks.status.succeeded
    n_tasks = [n.name for n in d_tasks.nodes]
    assert "SP_Todo_Tasks_Entry" in n_tasks
    assert "SP_Todo_Milestones_Entry" not in n_tasks
    assert "SP_Todo_Done" in n_tasks

    plan_ms_only = compile_daily_profile(
        {
            "schema_version": 1,
            "tasks": [{"name": "ClaimTodo", "options": {"Todo_Actions": ["claim_milestones"]}}],
        }
    )
    ov_todo_ms = dict(plan_ms_only.steps[0].pipeline_override)
    ov_todo_ms["SP_Todo_ClaimMilestones"] = {"action": {"type": "DoNothing"}, "next": ["SP_Todo_Done"]}
    d_ms = runtime.run_task("SP_Todo_RoamReady", pipeline_override=ov_todo_ms)
    assert d_ms is not None and d_ms.status.succeeded
    n_ms = [n.name for n in d_ms.nodes]
    assert "SP_Todo_Tasks_Entry" not in n_ms
    assert "SP_Todo_Milestones_Entry" in n_ms
    assert "SP_Todo_Done" in n_ms

    # 2. Pass_Scopes=["level_rewards"] skips Chronicles tab and enters Rewards directly
    pass_img = cv2.imread(str(WORLD_CAPTURES_DIR / "10_pass_rewards.png"))
    assert pass_img is not None
    frame_box["img"] = pass_img

    plan_pass_rew = compile_daily_profile(
        {"schema_version": 1, "tasks": [{"name": "ClaimPass", "options": {"Pass_Scopes": ["level_rewards"]}}]}
    )
    ov_pass_rew = dict(plan_pass_rew.steps[0].pipeline_override)
    ov_pass_rew["SP_Pass_GoRewardsTab"] = {
        "action": {"type": "DoNothing"},
        "post_delay": 0,
        "next": ["SP_Pass_RewardsReady"],
    }
    ov_pass_rew["SP_Pass_Exit"] = {"action": {"type": "DoNothing"}, "post_delay": 0, "next": ["SP_Pass_Done"]}
    d_pass = runtime.run_task("SP_Pass_PageReady", pipeline_override=ov_pass_rew)
    assert d_pass is not None and d_pass.status.succeeded
    n_pass = [n.name for n in d_pass.nodes]
    assert "SP_Pass_Chronicles_Entry" not in n_pass
    assert "SP_Pass_Rewards_Entry" in n_pass
    assert "SP_Pass_Done" in n_pass

    # 3. Event_Tabs=["opening_signin"] skips 14-day tab and runs Opening entry only
    ev_img = cv2.imread(str(WORLD_CAPTURES_DIR / "06_events.png"))
    assert ev_img is not None
    frame_box["img"] = ev_img

    plan_ev_open = compile_daily_profile(
        {
            "schema_version": 1,
            "tasks": [{"name": "ClaimEvents", "options": {"Event_Tabs": ["opening_signin"]}}],
        }
    )
    ov_ev = dict(plan_ev_open.steps[0].pipeline_override)
    ov_ev["SP_Events_TabOpening"] = {
        "action": {"type": "DoNothing"},
        "post_delay": 0,
        "next": ["SP_Events_Done"],
    }
    ov_ev["SP_Events_Exit"] = {"action": {"type": "DoNothing"}, "post_delay": 0, "next": ["SP_Events_Done"]}
    d_ev = runtime.run_task("SP_Events_PageReady", pipeline_override=ov_ev)
    assert d_ev is not None and d_ev.status.succeeded
    n_ev = [n.name for n in d_ev.nodes]
    assert "SP_Events_14Day_Entry" not in n_ev
    assert "SP_Events_Opening_Entry" in n_ev
    assert "SP_Events_Done" in n_ev


@pytest.mark.ocr
def test_cli_daily_game_minigame_and_task_dry_run_validate_all_nodes(
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    capsys.readouterr()
    assert cli_main(["daily", "--list", "--json"]) == 0
    listed = json.loads(capsys.readouterr().out)
    assert [item["key"] for item in listed if item["default_enabled"]] == [
        "mail",
        "estate",
        "todo",
        "pass",
    ]

    # Init a starter profile via CLI, reorder tasks + tweak sub-options, and verify --profile --dry-run
    profile_path = tmp_path / "daily_profile.json"
    capsys.readouterr()
    assert cli_main(["daily", "--init-profile", str(profile_path), "--json"]) == 0
    init_res = json.loads(capsys.readouterr().out)
    assert init_res["ok"] is True
    assert profile_path.is_file()

    # Reorder tasks arbitrarily & customize sub-options
    profile_doc = json.loads(profile_path.read_text(encoding="utf-8"))
    by_name = {t["name"]: t for t in profile_doc["tasks"]}
    reordered_tasks = [
        {
            **by_name["ClaimPass"],
            "enabled": True,
            "options": {"Pass_Scopes": ["daily_chronicles", "level_rewards"]},
        },
        {
            **by_name["ClaimEstate"],
            "enabled": True,
            "options": {"Estate_Actions": ["normal_income", "assist_dispatch"]},
        },
        {**by_name["ClaimMail"], "enabled": False},
        {
            **by_name["ScarletGambit"],
            "enabled": True,
            "options": {**by_name["ScarletGambit"]["options"], "SG_Difficulty": "2"},
        },
        {**by_name["ClaimTodo"], "enabled": True, "options": {"Todo_Actions": ["claim_tasks"]}},
    ]
    profile_doc["tasks"] = reordered_tasks
    profile_path.write_text(json.dumps(profile_doc, indent=2, ensure_ascii=False), encoding="utf-8")

    capsys.readouterr()
    assert (
        cli_main(
            [
                "daily",
                "--profile",
                str(profile_path),
                "--dry-run",
                "--json",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "daily_profile_dry"),
            ]
        )
        == 0
    )
    prof_dry = json.loads(capsys.readouterr().out)
    assert prof_dry["ok"] is True
    assert prof_dry["entries"] == [
        "SP_ClaimPass",
        "SP_ClaimEstate",
        "SP_Run_ScarletGambit",
        "SP_ClaimTodo",
        "SP_EnsureMainWorld",
    ]
    assert prof_dry["steps"][0]["pipeline_override"]["SP_Pass_Weekly_Entry"]["enabled"] is False
    assert prof_dry["steps"][0]["pipeline_override"]["SP_Pass_Daily_Entry"]["enabled"] is True
    assert prof_dry["steps"][2]["pipeline_override"]["SG_Init"]["attach"]["difficulty"] == 2
    assert prof_dry["steps"][3]["pipeline_override"]["SP_Todo_Milestones_Entry"]["enabled"] is False

    assert (
        cli_main(
            [
                "daily",
                "--return-world",
                "--dry-run",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "daily_default_dry"),
            ]
        )
        == 0
    )

    assert (
        cli_main(
            [
                "daily",
                "--tasks",
                "mail,todo,events",
                "--return-world",
                "--dry-run",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "daily_dry"),
            ]
        )
        == 0
    )

    assert (
        cli_main(
            [
                "daily",
                "minigame",
                "sg",
                "run",
                "--difficulty",
                "1",
                "--runs",
                "1",
                "--dry-run",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "sg_dry"),
            ]
        )
        == 0
    )

    capsys.readouterr()
    assert (
        cli_main(
            [
                "daily",
                "minigame",
                "sg",
                "analyze",
                str(PROJECT_ROOT / "docs" / "captures" / "06_match_board.png"),
                "--json",
                "--locale",
                "en_us",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "sg_analyze"),
            ]
        )
        == 0
    )
    analyzed = json.loads(capsys.readouterr().out)
    assert analyzed["state"]["state"] == "match_board"
    assert "decision" in analyzed

    for sub_argv in (
        ["game", "start", "--dry-run", "--ep", "cpu", "--user-dir", str(tmp_path / "g_start")],
        ["game", "home", "--dry-run", "--ep", "cpu", "--user-dir", str(tmp_path / "g_home")],
        [
            "game",
            "goto",
            "scarlet-gambit",
            "--dry-run",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "g_goto"),
        ],
        [
            "game",
            "exit",
            "scarlet-gambit",
            "--dry-run",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "g_exit"),
        ],
        [
            "game",
            "close",
            "--close-launcher",
            "--dry-run",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "g_close"),
        ],
        [
            "task",
            "SP_EnsureMainWorld",
            "--dry-run",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "t_world"),
        ],
        [
            "task",
            "SP_Run_ScarletGambit",
            "--dry-run",
            "--ep",
            "cpu",
            "--user-dir",
            str(tmp_path / "t_run_sg"),
        ],
    ):
        assert cli_main(sub_argv) == 0, f"Failed dry-run for {sub_argv}"
