from __future__ import annotations

import json
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.c3 import Actuators3C, load_c3_layout
from maasp.cli import main as cli_main
from maasp.domains.combat import (
    COMBAT_SUBTREE_ANCHOR,
    ArenaState,
    BoundedArenaController,
    CombatConfig,
    CombatStopReason,
    StaminaCombatAction,
    StaminaStageEntry,
    build_combat_pipeline_override,
    classify_active_combat_fast,
    classify_arena_state,
    create_combat_actions,
    describe_module_anchors,
    home_to_reward_beacon,
    load_stamina_catalog,
    parse_stamina_counter,
    parse_weekly_attempts,
)
from maasp.host import create_runtime
from maasp.platform import InputBus, RecordingWin32Backend, create_tasker_ocr_reader
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT, RuntimeConfig, daily_resource_overlays
from maasp.platform.controller import StaticImageController
from maasp.platform.telemetry import StuckStateTracker

STAM, WLD = PROJECT_ROOT / "docs" / "captures" / "stamina", PROJECT_ROOT / "docs" / "captures" / "world"
_PROBES = [
    (STAM / "01_todo_entry.png", "SP_Stamina_TrialsReady", True),
    (STAM / "01_todo_entry.png", "SP_Stamina_Cat_DailyPrep", True),
    (STAM / "01_todo_entry.png", "SP_Stamina_RefillGuard", False),
    (STAM / "04_tab_daily_prep.png", "SP_Stamina_DailyPrep_Ready", True),
    (STAM / "04_tab_daily_prep.png", "SP_Stamina_Weekly_Ready", False),
    (STAM / "05_tab_potential_explore.png", "SP_Stamina_Potential_Ready", True),
    (STAM / "06_tab_equipment_prep.png", "SP_Stamina_Equipment_Ready", True),
    (STAM / "07_tab_skill_accum.png", "SP_Stamina_Skill_Ready", True),
    (STAM / "08_tab_major_case_review.png", "SP_Stamina_Weekly_Ready", True),
    (STAM / "09a_todo_hilbert_hotel.png", "SP_Stamina_SwitchToTrialsTab", True),
    (STAM / "12_goto_funds_result.png", "SP_Stamina_MapPin_FastTravel", True),
    (STAM / "15_goto_weekly_boss.png", "SP_Stamina_Weekly_EnterTrial", True),
    (WLD / "02_main_world.png", "SP_Stamina_PressF2FromWorld", True),
    (WLD / "02_main_world.png", "SP_Stamina_TrialsReady", False),
]


class _Job:
    def __init__(self, v: Any = None) -> None:
        self._v, self.succeeded = v, True

    def wait(self) -> _Job:
        return self

    def get(self) -> Any:
        return self._v


class _Ctrl:
    def __init__(self, fn: Any = None) -> None:
        self._fn, self.events = fn, []

    def post_screencap(self) -> _Job:
        return _Job(self._fn() if self._fn else np.zeros((720, 1280, 3), dtype=np.uint8))

    def post_click(self, x: int, y: int, contact: int = 0, pressure: int = 1) -> _Job:
        return self.events.append(("click", (x, y))) or _Job(True)

    def post_click_key(self, k: int) -> _Job:
        return self.events.append(("click_key", k)) or _Job(True)

    def post_key_down(self, k: int) -> _Job:
        return self.events.append(("key_down", k)) or _Job(True)

    def post_key_up(self, k: int) -> _Job:
        return self.events.append(("key_up", k)) or _Job(True)


class _Spy:
    def __init__(self) -> None:
        self.entered = self.exited = 0

    def __enter__(self) -> _Spy:
        self.entered += 1
        return self

    def __exit__(self, *_a: Any) -> None:
        self.exited += 1


def _frame(i: int) -> np.ndarray:
    f = np.zeros((720, 1280, 3), dtype=np.uint8)
    v = 10 + (i * 7) % 50
    f[:, :] = (v, v, v)
    return f


def _run(ctrl: _Ctrl, ocr: Any, cfg: CombatConfig, stg: StaminaStageEntry, stam: int, **kw: Any) -> Any:
    return BoundedArenaController(
        ctrl, ocr_fn=ocr, config=cfg, catalog=load_stamina_catalog(), sleep_fn=lambda _s: None, **kw
    ).run_stage(stg, initial_stamina=stam)


@pytest.mark.unit
def test_arena_victory_retry_and_reserve_stamina_stop() -> None:
    cat = load_stamina_catalog()
    b, a, c, it, st = (
        cat.arena_roi(k)
        for k in ("banner", "settlement_actions", "combat_hud", "interact_prompt", "stamina_counter")
    )
    win = {
        b: [((560, 180, 160, 40), "挑战成功")],
        a: [((420, 610, 80, 30), "退出历练"), ((780, 610, 80, 30), "再次挑战")],
    }
    combat1 = {c: [((950, 600, 120, 30), "简化模式")]}
    combat2 = {c: [((950, 600, 120, 30), "击败")]}
    scr = [
        {it: [((620, 350, 80, 30), "开启历练")]},
        *([combat1] * 8),
        {a: [((600, 580, 100, 30), "领取奖励")]},
        {**win, st: [((1053, 30, 65, 20), "65/240")]},
        *([combat2] * 8),
        {**win, st: [((1053, 30, 65, 20), "35/240")]},
    ]
    ctr, w32, spy = {"i": -1}, RecordingWin32Backend(foreground_hwnd=0x7777), _Spy()
    ctrl = _Ctrl(lambda: ctr.__setitem__("i", ctr["i"] + 1) or _frame(ctr["i"]))
    c3 = Actuators3C(InputBus(ctrl, hwnd=0x7777, win32=w32), load_c3_layout(), dry_run=False)
    cfg = CombatConfig(
        enabled=True,
        category="daily_prep",
        stage_id="fund_raising",
        max_runs=5,
        min_stamina_reserve=30,
        state_poll_interval_s=0.0,
    )
    res = _run(
        ctrl,
        lambda _f, r: list(scr[min(ctr["i"], len(scr) - 1)].get(r, [])),
        cfg,
        cat.get_stage("fund_raising"),
        95,
        controls_3c=c3,
        settings_guard=spy,
    )
    assert (res.succeeded, res.runs_completed, res.stamina_remaining, res.stamina_spent_estimate) == (
        True,
        2,
        35,
        60,
    )
    assert res.stop_reason is CombatStopReason.STAMINA_RESERVE_REACHED and spy.entered == spy.exited == 1
    assert {
        ("key_down", 0x46),
        ("key_up", 0x46),
        ("click", (650, 595)),
        ("click", (820, 625)),
        ("click", (460, 625)),
    }.issubset(ctrl.events)
    assert any(e[0] == "mouse_button" and e[1] == "middle" for e in w32.events)
    assert any(e[0] == "mouse_button" and e[1] == "left" for e in w32.events)


@pytest.mark.unit
def test_arena_refill_timeout_defeat_stuck_and_hook() -> None:
    cat = load_stamina_catalog()
    stg = cat.get_stage("wolf_king_hunt")
    refill, combat, banner, actions = (
        cat.arena_roi(k) for k in ("refill_modal", "combat_hud", "banner", "settlement_actions")
    )
    cr, sr = _Ctrl(), _Spy()
    rr = _run(
        cr,
        lambda _f, r: [((500, 300, 120, 30), "补充精力")] if r == refill else [],
        CombatConfig(enabled=True, max_runs=2, state_poll_interval_s=0.0),
        stg,
        60,
        settings_guard=sr,
    )
    assert (
        rr.succeeded
        and rr.stop_reason is CombatStopReason.REFILL_PROMPT_ABORTED
        and ("click_key", 0x1B) in cr.events
        and sr.exited == 1
    )
    now, ct, st = {"t": 0.0}, _Ctrl(), _Spy()
    rt = _run(
        ct,
        lambda _f, r: [((950, 600, 100, 30), "简化模式")] if r == combat else [],
        CombatConfig(enabled=True, combat_timeout_s=30.0, state_poll_interval_s=0.0),
        stg,
        120,
        controls_3c=Actuators3C(InputBus(ct), load_c3_layout(), dry_run=True),
        settings_guard=st,
        clock_fn=lambda: now.__setitem__("t", now["t"] + 20.0) or now["t"],
    )
    assert (
        not rt.succeeded
        and rt.stop_reason is CombatStopReason.TIMEOUT
        and ("click", cat.arena_click_xy("exit")) in ct.events
        and st.exited == 1
    )
    rd = _run(
        _Ctrl(),
        lambda _f, r: (
            [((560, 180, 120, 30), "挑战失败")]
            if r == banner
            else ([((420, 610, 80, 30), "退出"), ((780, 610, 80, 30), "再次挑战")] if r == actions else [])
        ),
        CombatConfig(enabled=True, max_runs=3, max_defeats=2, state_poll_interval_s=0.0),
        stg,
        120,
        settings_guard=_Spy(),
    )
    assert not rd.succeeded and rd.defeats == 2 and rd.stop_reason is CombatStopReason.DEFEAT_LIMIT
    rs = _run(
        _Ctrl(),
        lambda _f, _r: [],
        CombatConfig(enabled=True, state_poll_interval_s=0.0),
        stg,
        120,
        settings_guard=_Spy(),
        stuck_tracker=StuckStateTracker(warn_threshold=2, max_repeats=3, max_unknown_retries=4),
    )
    assert (
        not rs.succeeded
        and rs.stop_reason is CombatStopReason.STUCK_ABORT
        and rs.telemetry_summary["stuck_recoveries"] >= 1
    )

    class _Hook:
        def __init__(self) -> None:
            self.ticks: list[int] = []

        def should_continue_after_victory(self, *, runs_completed: int, **_kw: Any) -> bool | None:
            return runs_completed < 1

        def on_combat_tick(self, *, tick_index: int, **_kw: Any) -> None:
            self.ticks.append(tick_index)

    hk, hc = _Hook(), {"i": -1}
    hs = [{combat: [((950, 600, 100, 30), "波次")]}, {banner: [((560, 180, 120, 30), "通关")]}]
    ch = _Ctrl(lambda: hc.__setitem__("i", hc["i"] + 1) or _frame(hc["i"]))
    rh = _run(
        ch,
        lambda _f, r: list(hs[min(hc["i"], 1)].get(r, [])),
        CombatConfig(enabled=True, max_runs=10, state_poll_interval_s=0.0),
        stg,
        240,
        controls_3c=Actuators3C(InputBus(ch), load_c3_layout(), dry_run=True),
        settings_guard=_Spy(),
        extension_hook=hk,
    )
    assert rh.succeeded and rh.runs_completed == 1 and 0 in hk.ticks


@pytest.mark.unit
def test_stamina_combat_action_and_cli(capsys: pytest.CaptureFixture[str], tmp_path: Path) -> None:
    cat, z = load_stamina_catalog(), np.zeros((720, 1280, 3), dtype=np.uint8)
    assert (
        classify_arena_state(
            z, lambda _f, r: [((1200, 640, 50, 20), "68%")] if r == cat.arena_roi("loading") else [], cat
        )[0]
        is ArenaState.LOADING
    )
    assert (
        classify_arena_state(
            z,
            lambda _f, r: [((1150, 680, 60, 20), "功能轮盘")] if r == cat.arena_roi("world_hud") else [],
            cat,
        )[0]
        is ArenaState.WORLD_IDLE
    )
    act = StaminaCombatAction(
        catalog=cat,
        ocr_fn_override=lambda _f, r: (
            [((1053, 30, 65, 20), "120/240")] if r == cat.arena_roi("stamina_counter") else []
        ),
    )
    attach = {
        "enabled": True,
        "category": "equipment_prep",
        "stage_id": "wolf_king_hunt",
        "max_runs": 2,
        "min_stamina_reserve": 30,
        "dry_run": True,
    }
    ctx = SimpleNamespace(
        get_node_data=lambda _n: {"attach": attach},
        tasker=SimpleNamespace(controller=_Ctrl(), stopping=False),
    )
    assert act.run(ctx, SimpleNamespace(node_name="SP_Stamina_CombatRun", custom_action_param="{}")).success
    assert act.last_result is not None and (
        act.last_result.stage_id,
        act.last_result.stamina_initial,
        act.last_result.stop_reason,
    ) == ("wolf_king_hunt", 120, CombatStopReason.DRY_RUN_COMPLETE)
    assert (
        StaminaCombatAction.NAME in create_combat_actions(catalog=cat)
        and describe_module_anchors()["subtree_anchor"] == COMBAT_SUBTREE_ANCHOR
    )
    assert (
        cli_main(["combat", "list", "--json"]) == 0
        and json.loads(capsys.readouterr().out)["data"]["count"] == 24
    )
    assert cli_main(["combat", "list", "--category", "major_case_review", "--json"]) == 0
    assert {s["id"] for s in json.loads(capsys.readouterr().out)["data"]["stages"]} == {
        "eternity_and_instant",
        "farewell_and_immolation",
    }
    assert (
        cli_main(["combat", "run", "--category", "daily_prep", "--stage", "fund_raising"]) == 4
        and "--allow-stamina" in capsys.readouterr().err
    )
    assert (
        cli_main(
            [
                "combat",
                "run",
                "--category",
                "equipment_prep",
                "--stage",
                "wolf_king_hunt",
                "--max-runs",
                "2",
                "--min-reserve",
                "30",
                "--dry-run",
                "--json",
                "--ep",
                "cpu",
                "--user-dir",
                str(tmp_path / "u"),
            ]
        )
        == 0
    )
    assert json.loads(capsys.readouterr().out)["data"]["dry_run"] is True
    assert (
        cli_main(["combat", "run", "--category", "daily_prep", "--stage", "wolf_king_hunt", "--dry-run"]) == 2
        and "belongs to category" in capsys.readouterr().err
    )


@pytest.mark.ocr
@pytest.mark.slow
def test_stamina_pipeline_offline_ocr_probes(tmp_path: Path) -> None:
    if not (STAM / "01_todo_entry.png").is_file():
        pytest.skip("Local stamina captures not present in git clone")
    fbox: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_path,
        inference_provider="cpu",
    )
    ov_base = {
        "enabled": True,
        "action": {"type": "DoNothing"},
        "next": [],
        "on_error": [],
        "pre_delay": 0,
        "post_delay": 0,
        "timeout": 200,
        "rate_limit": 50,
    }
    with create_runtime(StaticImageController(lambda: fbox["img"]), cfg) as rt:
        assert rt.tasker is not None
        ocr_fn, cat = create_tasker_ocr_reader(rt.tasker), load_stamina_catalog()
        for path, node, exp in _PROBES:
            if not path.is_file():
                continue
            img = cv2.imread(str(path))
            assert img is not None
            fbox["img"] = img
            det: Any = rt.run_task(node, pipeline_override={node: ov_base})
            assert (
                bool(
                    det
                    and det.nodes
                    and det.nodes[0].recognition is not None
                    and det.nodes[0].recognition.hit
                )
                is exp
            )
            if path.name == "01_todo_entry.png" and node == "SP_Stamina_TrialsReady":
                assert parse_stamina_counter(
                    " ".join(t for _, t in ocr_fn(img, cat.ui_roi("stamina_counter")))
                ) == (88, 240)
            if path.name == "15_goto_weekly_boss.png" and node == "SP_Stamina_Weekly_EnterTrial":
                assert parse_weekly_attempts(
                    " ".join(t for _, t in ocr_fn(img, cat.ui_roi("weekly_attempts")))
                ) == (0, 3)
                assert parse_stamina_counter(
                    " ".join(t for _, t in ocr_fn(img, cat.ui_roi("stamina_counter")))
                ) == (89, 240)


@pytest.mark.unit
def test_combat_extensions_override_fast_claim_guard_and_homing(tmp_path: Path) -> None:
    from maasp.c3 import MarkerSensor
    from maasp.vision import VisionEngine

    cat = load_stamina_catalog()
    stg = cat.get_stage("wolf_king_hunt")
    ov = build_combat_pipeline_override(
        cat,
        stg,
        enabled=True,
        dry_run=False,
        max_runs=2,
        min_stamina_reserve=30,
        reward_multiplier=2,
        claim_rewards=False,
        main_dps_slot=1,
    )
    assert ov["SP_Stamina_Cat_EquipmentPrep"]["enabled"] is True
    assert ov["SP_Stamina_Cat_DailyPrep"]["enabled"] is False
    assert ov["SP_Stamina_CombatRun"]["attach"]["reward_multiplier"] == 2
    assert ov["SP_Stamina_CombatRun"]["attach"]["claim_rewards"] is False
    assert ov["SP_Stamina_CombatRun"]["attach"]["main_dps_slot"] == 1

    z = np.zeros((720, 1280, 3), dtype=np.uint8)
    assert (
        classify_active_combat_fast(
            z,
            lambda _f, r: (
                [((25, 165, 120, 20), "击败所有敌人:0/1")] if r == cat.arena_roi("combat_objective") else []
            ),
            cat,
        )[0]
        is ArenaState.COMBAT_ACTIVE
    )
    assert (
        classify_arena_state(
            z,
            lambda _f, r: (
                [((1050, 645, 90, 22), "进入历练")] if r == cat.ui_roi("weekly_enter_trial") else []
            ),
            cat,
        )[0]
        is ArenaState.TIER_SELECT
    )
    assert (
        classify_arena_state(
            z,
            lambda _f, r: [((620, 350, 90, 22), "领取奖励")] if r == cat.arena_roi("interact_prompt") else [],
            cat,
        )[0]
        is ArenaState.REWARD_BEACON_INTERACT
    )
    # Claim button MUST never resolve to 放弃奖励
    st_claim, meta_claim = classify_arena_state(
        z,
        lambda _f, r: (
            [((493, 497, 64, 22), "放弃奖励"), ((721, 497, 64, 22), "领取奖励")]
            if r == cat.arena_roi("settlement_actions")
            else []
        ),
        cat,
    )
    assert st_claim is ArenaState.CLAIM_REWARDS and meta_claim["claim_xy"] == (753, 508)

    tpl_path = tmp_path / "tpl.png"
    tpl = np.zeros((24, 24, 3), dtype=np.uint8)
    cv2.line(tpl, (4, 12), (20, 12), (240, 240, 240), 2)
    cv2.line(tpl, (12, 4), (12, 20), (240, 240, 240), 2)
    cv2.imwrite(str(tpl_path), tpl)
    plain_top = np.zeros((720, 1280, 3), dtype=np.uint8)
    plain_top[105:129, 628:652] = tpl  # No gold ring -> behind/overshot!
    ctrl_h = _Ctrl(lambda: plain_top)
    act_h = Actuators3C(
        InputBus(ctrl_h, hwnd=0x2222, win32=RecordingWin32Backend(foreground_hwnd=0x2222)),
        load_c3_layout(),
        dry_run=True,
    )
    ok = home_to_reward_beacon(
        ctrl_h,
        act_h,
        VisionEngine(ocr_reader=lambda _f, _r: []),
        MarkerSensor(load_c3_layout()),
        cat,
        ocr_fn=lambda _f, _r: [],
        template_path=tpl_path,
        sleep_fn=lambda _s: None,
    )
    assert ok is False and any(e.startswith("move:backward:") for e in act_h.action_log)
