from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import numpy as np
import pytest

from maasp.cli import main as cli_main
from maasp.domains.dailies import compile_daily_profile
from maasp.domains.minigames.scarlet_gambit import RunSession
from maasp.host import create_runtime
from maasp.platform.config import DEFAULT_RESOURCE_DIR, RuntimeConfig, daily_resource_overlays
from maasp.platform.controller import StaticImageController


@pytest.mark.unit
def test_live_suboption_gates_and_sg_autonavigate_in_maafw(tmp_path: Path) -> None:
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_path,
        inference_provider="cpu",
    )
    noop: dict[str, Any] = {
        "recognition": {"type": "DirectHit"},
        "action": {"type": "DoNothing"},
        "post_delay": 0,
    }
    with create_runtime(
        StaticImageController(np.zeros((720, 1280, 3), dtype=np.uint8)),
        cfg,
        session=RunSession(locale="zh_cn"),
    ) as rt:
        base_sg = {
            "SP_RunSG_AlreadyInSG": noop,
            "SG_Init": {"attach": {"runs": 0}},
            "SG_Entry": {**noop, "next": ["SG_Stop"]},
        }
        sg_cases = [
            (
                {**base_sg, "SP_Exit_ScarletGambit": {**noop, "next": []}},
                {"SP_RunSG_AutoEnter", "SG_Init", "SG_Stop", "SP_Exit_ScarletGambit"},
                set[str](),
            ),
            (
                {**base_sg, "SP_RunSG_PostExit": {"enabled": False}},
                {"SP_RunSG_AutoEnter", "SG_Init", "SG_Stop", "SP_RunSG_Done"},
                {"SP_Exit_ScarletGambit"},
            ),
            (
                {
                    **base_sg,
                    "SP_RunSG_AutoEnter": {"enabled": False},
                    "SP_RunSG_PostExit": {"enabled": False},
                },
                {"SG_Init", "SG_Stop", "SP_RunSG_Done"},
                {"SP_RunSG_AutoEnter", "SP_Exit_ScarletGambit"},
            ),
        ]
        for ov, req, forb in sg_cases:
            det = rt.run_task("SP_Run_ScarletGambit", pipeline_override=ov)
            assert det and det.status.succeeded
            visited = {x.name for x in det.nodes}
            assert req.issubset(visited) and not (forb & visited)

        sub_cases = [
            (
                "SP_Todo_RoamReady",
                "ClaimTodo",
                {"Todo_Actions": ["claim_tasks"]},
                {
                    "SP_Todo_RoamReady": noop,
                    "SP_Todo_ClaimTaskRow": {**noop, "max_hit": 1},
                    "SP_Todo_Exit": {**noop, "next": ["SP_Todo_Done"]},
                },
                {"SP_Todo_Tasks_Entry", "SP_Todo_Done"},
                {"SP_Todo_Milestones_Entry"},
            ),
            (
                "SP_Todo_RoamReady",
                "ClaimTodo",
                {"Todo_Actions": ["claim_milestones"]},
                {"SP_Todo_RoamReady": noop, "SP_Todo_ClaimMilestones": {**noop, "next": ["SP_Todo_Done"]}},
                {"SP_Todo_Milestones_Entry", "SP_Todo_Done"},
                {"SP_Todo_Tasks_Entry"},
            ),
            (
                "SP_Pass_PageReady",
                "ClaimPass",
                {"Pass_Scopes": ["level_rewards"]},
                {
                    "SP_Pass_PageReady": noop,
                    "SP_Pass_GoRewardsTab": {**noop, "next": ["SP_Pass_Exit"]},
                    "SP_Pass_Exit": {**noop, "next": ["SP_Pass_Done"]},
                },
                {"SP_Pass_Rewards_Entry", "SP_Pass_Done"},
                {"SP_Pass_Chronicles_Entry"},
            ),
            (
                "SP_Events_PageReady",
                "ClaimEvents",
                {"Event_Tabs": ["opening_signin"]},
                {"SP_Events_PageReady": noop, "SP_Events_TabOpening": {**noop, "next": ["SP_Events_Done"]}},
                {"SP_Events_Opening_Entry", "SP_Events_Done"},
                {"SP_Events_14Day_Entry"},
            ),
        ]
        for entry, tname, opts, extra, req, forb in sub_cases:
            plan = compile_daily_profile({"schema_version": 1, "tasks": [{"name": tname, "options": opts}]})
            det = rt.run_task(entry, pipeline_override={**plan.steps[0].pipeline_override, **extra})
            assert det and det.status.succeeded
            visited = {x.name for x in det.nodes}
            assert req.issubset(visited) and not (forb & visited)


@pytest.mark.ocr
def test_cli_daily_game_minigame_and_profile_dry_run(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    prof, udir = tmp_path / "daily_profile.json", str(tmp_path / "maa_user")
    assert cli_main(["daily", "inspect", "--json"]) == 0 and json.loads(capsys.readouterr().out)["ok"]
    assert (
        cli_main(["daily", "init-profile", str(prof), "--json"]) == 0
        and json.loads(capsys.readouterr().out)["ok"]
    )
    assert prof.is_file()
    argv_p = [
        "daily",
        "run",
        "--profile",
        str(prof),
        "--return-world",
        "--dry-run",
        "--json",
        "--ep",
        "cpu",
        "--user-dir",
        udir,
    ]
    assert cli_main(argv_p) == 0 and json.loads(capsys.readouterr().out)["data"]["dry_run"] is True
    for argv in (
        ["daily", "run", "--tasks", "mail,estate,todo,pass", "--return-world", "--dry-run", "--ep", "cpu"],
        ["game", "goto", "sp://world/idle", "--dry-run", "--ep", "cpu"],
        ["game", "goto", "coffeehouse", "--dry-run", "--ep", "cpu"],
        ["game", "goto", "estate", "--dry-run", "--ep", "cpu"],
        ["minigame", "scarlet-gambit", "--difficulty", "1", "--runs", "1", "--dry-run", "--ep", "cpu"],
        ["minigame", "coffeehouse", "--stage", "1", "--runs", "1", "--dry-run", "--ep", "cpu"],
    ):
        assert cli_main([*argv, "--user-dir", udir]) == 0
