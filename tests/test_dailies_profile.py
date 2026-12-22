from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest

from maasp.ariadne import SP_EXIT_SCARLET_GAMBIT, SP_GOTO_SCARLET_GAMBIT, resolve_navigation_target
from maasp.domains.dailies import (
    DAILY_TASK_BY_KEY,
    DEFAULT_DAILY_TASKS,
    build_starter_profile,
    compile_daily_profile,
    format_daily_tasks_table,
    parse_daily_tasks,
    write_starter_profile,
)
from maasp.platform.config import DEFAULT_RESOURCE_DIR, DEFAULT_ZH_CN_OVERLAY, PROJECT_ROOT


@pytest.mark.unit
def test_parse_daily_tasks_and_interface_json_contract() -> None:
    assert DEFAULT_DAILY_TASKS == ("mail", "estate", "todo", "pass")
    assert DAILY_TASK_BY_KEY["events"].default_enabled is False
    assert DAILY_TASK_BY_KEY["stamina"].default_enabled is False
    assert DAILY_TASK_BY_KEY["stamina"].zero_stamina is False
    assert "mail,estate,todo,pass" in format_daily_tasks_table()
    assert parse_daily_tasks("mail,estate,todo,pass,events") == [
        "SP_ClaimMail",
        "SP_ClaimEstate",
        "SP_ClaimTodo",
        "SP_ClaimPass",
        "SP_ClaimEvents",
    ]
    assert parse_daily_tasks("mail,SP_EnsureMainWorld") == ["SP_ClaimMail", "SP_EnsureMainWorld"]
    with pytest.raises(ValueError):
        parse_daily_tasks("unknown_task")

    assert resolve_navigation_target("scarlet-gambit").raw == "sp://minigame/scarlet_gambit"
    assert resolve_navigation_target("estate").raw == "sp://menu/estate"
    assert resolve_navigation_target("events").raw == "sp://menu/events"
    assert (SP_GOTO_SCARLET_GAMBIT, SP_EXIT_SCARLET_GAMBIT) == (
        "SP_Goto_ScarletGambit",
        "SP_Exit_ScarletGambit",
    )

    doc = json.loads((PROJECT_ROOT / "assets" / "interface.json").read_text(encoding="utf-8"))
    assert doc["interface_version"] == 2
    controllers = {c["name"]: c for c in doc["controller"]}
    assert controllers["Win32-Background"]["display_short_side"] == 720
    assert [g["name"] for g in doc["group"]] == ["daily", "events", "tools"]

    tasks = {t["name"]: t for t in doc["task"]}
    assert list(tasks) == [
        "StartGame",
        "ClaimMail",
        "ClaimEstate",
        "ScarletGambit",
        "Coffeehouse",
        "CombatStamina",
        "RunBounties",
        "RunHilbert",
        "ClaimTodo",
        "ClaimPass",
        "CloseGame",
        "ClaimEvents",
        "ReturnMainWorld",
    ]
    for opt_out in ("Coffeehouse", "CombatStamina", "RunBounties", "RunHilbert", "ClaimEvents", "CloseGame"):
        assert tasks[opt_out]["default_check"] is False
    assert doc["option"]["Coffee_ClaimRewards"]["default_case"] == "claim"
    assert doc["option"]["SG_ClaimRewards"]["default_case"] == "claim"
    assert "Stamina_SpendGuard" not in doc["option"]
    assert len(doc["option"]["Stamina_Stage"]["cases"]) == 25

    all_nodes: set[str] = set()
    for pipe_dir in (DEFAULT_RESOURCE_DIR / "pipeline", DEFAULT_ZH_CN_OVERLAY / "pipeline"):
        for pf in pipe_dir.rglob("*.json"):
            all_nodes.update(json.loads(pf.read_text(encoding="utf-8")).keys())
    for t in doc["task"]:
        assert set(t.get("pipeline_override", {})).issubset(all_nodes)
    for opt in doc["option"].values():
        for case in opt.get("cases", []):
            assert set(case.get("pipeline_override", {})).issubset(all_nodes)

    presets = {p["name"]: {t["name"]: t for t in p["task"]} for p in doc["preset"]}
    for pname in ("DailyRoutine", "QuickCollect", "CombatAndRoguelike", "ScarletGambitOnly"):
        assert "RunBounties" in presets[pname] and "RunHilbert" in presets[pname]
        assert presets[pname]["ClaimEvents"]["enabled"] is False
        assert presets[pname]["CloseGame"]["enabled"] is False
    for core in ("StartGame", "ClaimMail", "ClaimEstate", "ClaimTodo", "ClaimPass"):
        assert presets["DailyRoutine"][core]["enabled"] is True
        assert presets["QuickCollect"][core]["enabled"] is True
    assert presets["DailyRoutine"]["CombatStamina"]["enabled"] is True
    assert presets["DailyRoutine"]["ScarletGambit"]["option"]["SG_ClaimRewards"] == "claim"
    assert presets["QuickCollect"]["ScarletGambit"]["enabled"] is False
    assert presets["CombatAndRoguelike"]["RunHilbert"]["enabled"] is True


@pytest.mark.unit
def test_all_modules_wired_to_ariadne_primary_with_declarative_fallback() -> None:
    base_pipe = DEFAULT_RESOURCE_DIR / "pipeline"
    all_doc: dict[str, Any] = {}
    for pf in sorted(base_pipe.rglob("*.json")):
        all_doc.update(json.loads(pf.read_text(encoding="utf-8")))

    # Verify all 18 cross-scene entry & exit loops across lifecycle, navigation, combat, and all 5 dailies
    expected_ariadne_chains: list[tuple[str, str, str]] = [
        ("SP_StartGame", "SP_Boot_Ariadne_EnterWorld", "sp://world/idle"),
        ("SP_EnsureMainWorld", "SP_Ariadne_EnsureWorld", "sp://world/idle"),
        ("SP_OpenEscMenu", "SP_Ariadne_OpenEscMenu", "sp://menu/root/p1"),
        ("SP_Goto_ScarletGambit", "SP_Ariadne_GotoSG", "sp://minigame/scarlet_gambit"),
        ("SP_Exit_ScarletGambit", "SP_Ariadne_ExitSG", "sp://world/idle"),
        ("SP_Goto_Coffeehouse", "SP_Ariadne_GotoCoffee", "sp://minigame/coffeehouse"),
        ("SP_Exit_Coffeehouse", "SP_Ariadne_ExitCoffee", "sp://world/idle"),
        ("SP_Stamina_EnterTrialsLoop", "SP_Stamina_Ariadne_EnterTrials", "sp://combat/trial_menu"),
        ("SP_Stamina_ReturnWorld", "SP_Stamina_Ariadne_ReturnWorld", "sp://world/idle"),
        ("SP_ClaimMail_Loop", "SP_Mail_Ariadne_Enter", "sp://menu/mail"),
        ("SP_Mail_Exit", "SP_Mail_Ariadne_Exit", "sp://world/idle"),
        ("SP_ClaimEstate_Loop", "SP_Estate_Ariadne_Enter", "sp://menu/estate"),
        ("SP_Estate_Exit", "SP_Estate_Ariadne_Exit", "sp://world/idle"),
        ("SP_ClaimTodo_Loop", "SP_Todo_Ariadne_Enter", "sp://menu/todo"),
        ("SP_Todo_Exit", "SP_Todo_Ariadne_Exit", "sp://world/idle"),
        ("SP_ClaimPass_Loop", "SP_Pass_Ariadne_Enter", "sp://menu/detective_pass"),
        ("SP_Pass_Exit", "SP_Pass_Ariadne_Exit", "sp://world/idle"),
        ("SP_ClaimEvents_Loop", "SP_Events_Ariadne_Enter", "sp://menu/events"),
        ("SP_Events_Exit", "SP_Events_Ariadne_Exit", "sp://world/idle"),
    ]
    for parent_name, ariadne_node, target_uri in expected_ariadne_chains:
        parent_next = all_doc[parent_name]["next"]
        assert f"[JumpBack]{ariadne_node}" in parent_next, f"{parent_name} missing [JumpBack]{ariadne_node}"
        assert len(parent_next) >= 3, f"{parent_name} must retain declarative fallback nodes"
        node = all_doc[ariadne_node]
        assert node["max_hit"] == 1
        assert node["action"]["param"] == {
            "custom_action": "SP_AriadneGoto",
            "custom_action_param": {"target": target_uri, "fallback_on_failure": True},
        }

    for pass_claim in (
        "SP_Pass_ClickClaimAllSafe",
        "SP_Pass_ClickClaimAllSafe_Weekly",
        "SP_Pass_ClickClaimAllSafe_Season",
        "SP_Pass_ClickClaimAllSafe_Rewards",
    ):
        roi = all_doc[pass_claim]["recognition"]["param"]["roi"]
        assert roi == [780, 600, 280, 110] and roi[0] + roi[2] < 1081
    assert all_doc["SP_Estate_StagePlan_Entry"]["enabled"] is False
    assert "SP_Estate_StagePlan_ToastGuard" in all_doc["SP_Estate_StagePlan_Entry"]["next"]


@pytest.mark.unit
def test_reorderable_daily_profile_compilation_and_overrides(tmp_path: Path) -> None:
    starter = build_starter_profile(preset_name="DailyRoutine")
    assert (starter["schema_version"], starter["name"]) == (1, "DailyRoutine")
    out_file = tmp_path / "daily_profile.json"
    write_starter_profile(out_file, preset_name="DailyRoutine")
    with pytest.raises(FileExistsError):
        write_starter_profile(out_file, preset_name="DailyRoutine", force=False)
    write_starter_profile(out_file, preset_name="QuickCollect", force=True)

    plan = compile_daily_profile(
        {
            "schema_version": 1,
            "name": "CustomReorderTest",
            "return_world": True,
            "tasks": [
                {"name": "ClaimPass", "enabled": True, "options": {"Pass_Scopes": ["level_rewards"]}},
                {"name": "ClaimMail", "enabled": False},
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
                {"name": "ClaimEstate", "enabled": True, "options": {"Estate_Actions": ["assist_dispatch"]}},
                {"name": "ClaimTodo", "enabled": True, "options": {"Todo_Actions": ["claim_tasks"]}},
                {"name": "ClaimEvents", "enabled": True, "options": {"Event_Tabs": ["opening_signin"]}},
                {
                    "name": "StartGame",
                    "enabled": True,
                    "options": {"StartGame_LaunchMode": "launch_client", "StartGame_MonthlyCard": []},
                },
            ],
        }
    )
    assert [s.task_name for s in plan.steps] == [
        "ClaimPass",
        "ScarletGambit",
        "ClaimEstate",
        "ClaimTodo",
        "ClaimEvents",
        "StartGame",
        "ReturnMainWorld",
    ]
    by_name = {s.task_name: s.pipeline_override for s in plan.steps}
    assert by_name["ClaimPass"]["SP_Pass_Chronicles_Entry"]["enabled"] is False
    assert by_name["ClaimPass"]["SP_Pass_Rewards_Entry"]["enabled"] is True
    assert by_name["ScarletGambit"]["SP_RunSG_PostExit"]["enabled"] is False
    assert by_name["ScarletGambit"]["SG_Init"]["attach"]["character"] == "05_argos"
    assert by_name["ClaimEstate"]["SP_Estate_AssistDispatch_Entry"]["enabled"] is True
    assert by_name["ClaimTodo"]["SP_Todo_Milestones_Entry"]["enabled"] is False
    assert by_name["ClaimEvents"]["SP_Events_14Day_Entry"]["enabled"] is False
    assert by_name["StartGame"]["SP_Boot_MonthlyCardInterrupt"]["enabled"] is False

    full = compile_daily_profile(
        {
            "schema_version": 1,
            "tasks": [
                {"name": "coffeehouse", "options": {"Coffee_Stage": "2", "Coffee_ClaimRewards": "skip"}},
                {
                    "name": "stamina",
                    "options": {
                        "Stamina_Category": "equipment_prep",
                        "Stamina_Stage": "wolf_king_hunt",
                        "Stamina_MaxRuns": "3",
                        "Stamina_MinReserve": "60",
                    },
                },
            ],
        }
    )
    assert full.steps[0].pipeline_override["SP_Coffee_PlayMatch"]["attach"]["stage_index"] == 1
    assert full.steps[1].pipeline_override["SP_Stamina_CombatRun"]["attach"]["stage_id"] == "wolf_king_hunt"

    for bad_doc, err in (
        ({"schema_version": 1, "tasks": [{"name": "NoSuchTask"}]}, "Unknown daily profile task"),
        (
            {"schema_version": 1, "tasks": [{"name": "ClaimTodo", "options": {"Bad": ["x"]}}]},
            "unknown option",
        ),
        ({"schema_version": 1, "tasks": [{"name": "ClaimMail", "enabled": False}]}, "no enabled tasks"),
    ):
        with pytest.raises(ValueError, match=err):
            compile_daily_profile(bad_doc)


def test_interface_i18n_purity_and_logo() -> None:
    import re

    doc = json.loads((PROJECT_ROOT / "assets" / "interface.json").read_text(encoding="utf-8"))
    assert doc["icon"] == "locales/logo.png"
    assert (PROJECT_ROOT / "assets" / doc["icon"]).is_file()
    zh = json.loads((PROJECT_ROOT / "assets" / doc["languages"]["zh_cn"]).read_text(encoding="utf-8"))
    en = json.loads((PROJECT_ROOT / "assets" / doc["languages"]["en_us"]).read_text(encoding="utf-8"))

    refs: set[str] = set()

    def _walk(node: object) -> None:
        if isinstance(node, dict):
            for v in node.values():
                _walk(v)
        elif isinstance(node, list):
            for item in node:
                _walk(item)
        elif isinstance(node, str) and node.startswith("$"):
            refs.add(node[1:])

    _walk(doc)
    assert refs and refs.issubset(zh) and refs.issubset(en)
    cjk = re.compile(r"[\u4e00-\u9fff]")
    assert all(" / " not in v for v in (*zh.values(), *en.values()))
    assert all(not cjk.search(v) for v in en.values())
