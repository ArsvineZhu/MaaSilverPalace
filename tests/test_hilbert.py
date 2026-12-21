"""Unit and offline tests for L3 Hilbert Hotel (`maasp.domains.hilbert`)."""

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

from maasp.c3 import Actuators3C, load_c3_layout
from maasp.cli import main as cli_main
from maasp.domains.hilbert import (
    DEFAULT_HILBERT_LAYOUT_PATH,
    HILBERT_SUBTREE_ANCHOR,
    HilbertConfig,
    HilbertRunAction,
    HilbertRunner,
    HilbertState,
    HilbertStopReason,
    classify_hilbert_state,
    create_hilbert_actions,
    describe_module_anchors,
    load_hilbert_layout,
)
from maasp.platform import InputBus, RecordingWin32Backend
from maasp.platform.config import PROJECT_ROOT

HILBERT_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "hilbert"
HILBERT_SCHEMA_PATH = PROJECT_ROOT / "schemas" / "hilbert.schema.json"
HILBERT_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "hilbert"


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

    def post_click(self, x: int, y: int, _c: int = 0, _p: int = 1) -> _Job:
        self.events.append(("click", (x, y)))
        return _Job(True)

    def post_click_key(self, k: int) -> _Job:
        self.events.append(("click_key", k))
        return _Job(True)

    def post_key_down(self, k: int) -> _Job:
        self.events.append(("key_down", k))
        return _Job(True)

    def post_key_up(self, k: int) -> _Job:
        self.events.append(("key_up", k))
        return _Job(True)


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
    v = 10 + (i * 7) % 60
    f[:, :] = (v, v, v)
    return f


@pytest.mark.unit
def test_hilbert_l3_ast_isolation_and_schema() -> None:
    py_files = sorted(HILBERT_SRC_DIR.rglob("*.py"))
    assert len(py_files) >= 5
    allowed = ("maasp.platform", "maasp.vision", "maasp.c3", "maasp.ariadne", "maasp.domains.hilbert")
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
    schema = json.loads(HILBERT_SCHEMA_PATH.read_text(encoding="utf-8"))
    doc = json.loads(DEFAULT_HILBERT_LAYOUT_PATH.read_text(encoding="utf-8"))
    Draft202012Validator.check_schema(schema)
    assert list(Draft202012Validator(schema).iter_errors(doc)) == []
    lo = load_hilbert_layout()
    assert (len(lo.tier_positions), len(lo.difficulty_positions), len(lo.card_positions)) == (3, 4, 3)


@pytest.mark.unit
def test_hilbert_state_classification_and_room_loop() -> None:
    lo = load_hilbert_layout()
    blank = _frame(0)
    cases = [
        ({lo.roi("modal_title"): "催化剂选择"}, HilbertState.CATALYST_PICK),
        ({lo.roi("modal_title"): "礼宾卡选择"}, HilbertState.COURTESY_CARD_PICK),
        ({lo.roi("modal_title"): "暂停中"}, HilbertState.PAUSE_MENU),
        ({lo.roi("weekly_title"): "每周报酬"}, HilbertState.WEEKLY_REWARD_MODAL),
        ({lo.roi("checkin_action"): "登记入住"}, HilbertState.TIER_SELECT),
        ({lo.roi("checkin_action"): "续订客房"}, HilbertState.TIER_SELECT),
        ({lo.roi("zone_left_rail"): "会员特权"}, HilbertState.ZONE_LOBBY),
        ({lo.roi("todo_tab_bar"): "城中漫游"}, HilbertState.TODO_PANEL),
        ({lo.roi("combat_objective"): "击败所有敌人: 0/6"}, HilbertState.COMBAT_ACTIVE),
        ({lo.roi("room_objective"): "与目标交互后开启战斗"}, HilbertState.ROOM_IDLE),
        ({lo.roi("room_objective"): "选择一扇门进入下一房间"}, HilbertState.ROOM_TRANSITION),
        ({lo.roi("exit_confirm_title"): "客房寻珍"}, HilbertState.EXIT_CONFIRM),
        ({lo.roi("banner"): "住宿中止"}, HilbertState.SETTLEMENT),
        ({lo.roi("world_hud"): "功能轮盘"}, HilbertState.WORLD_IDLE),
    ]
    for rmap, exp in cases:
        res = classify_hilbert_state(blank, lambda _f, r, m=rmap: [(r, m[r])] if r in m else [], lo)
        assert res is exp

    combat = {lo.roi("combat_objective"): [((20, 160, 160, 20), "击败所有敌人: 0/6")]}
    seq = [
        {lo.roi("zone_left_rail"): [((30, 130, 100, 20), "会员特权")]},
        {lo.roi("checkin_action"): [((1040, 645, 90, 24), "登记入住")]},
        {lo.roi("room_objective"): [((30, 190, 180, 22), "与目标交互后开启战斗")]},
        *([combat] * 8),
        {lo.roi("modal_title"): [((50, 25, 130, 24), "催化剂选择")]},
        {lo.roi("modal_title"): [((50, 25, 130, 24), "礼宾卡选择")]},
        {lo.roi("room_objective"): [((30, 190, 190, 22), "选择一扇门进入下一房间")]},
        {lo.roi("modal_title"): [((50, 25, 100, 24), "暂停中")]},
        {lo.roi("world_hud"): [((1140, 670, 90, 22), "功能轮盘")]},
    ]
    idx = {"i": -1}
    ctrl = _Ctrl(lambda: idx.__setitem__("i", idx["i"] + 1) or _frame(idx["i"]))
    spy = _Spy()
    w32 = RecordingWin32Backend(foreground_hwnd=0x2222)
    act = Actuators3C(InputBus(ctrl, hwnd=0x2222, win32=w32), load_c3_layout(), dry_run=True)
    run = HilbertRunner(
        ctrl,
        ocr_fn=lambda _f, r: list(seq[min(idx["i"], len(seq) - 1)].get(r, [])),
        config=HilbertConfig(tier=1, difficulty=1, max_rooms=1, main_dps_slot=1),
        layout=lo,
        controls_3c=act,
        settings_guard=spy,
        sleep_fn=lambda _s: None,
    ).run()
    assert run.succeeded and run.rooms_cleared == 1 and spy.entered == spy.exited == 1
    assert run.stop_reason is HilbertStopReason.COMPLETED_ROOMS


@pytest.mark.unit
def test_hilbert_action_cli_and_captures(capsys: pytest.CaptureFixture[str], tmp_path: Path) -> None:
    assert describe_module_anchors()["subtree_anchor"] == HILBERT_SUBTREE_ANCHOR
    act = create_hilbert_actions()[HilbertRunAction.NAME]
    assert isinstance(act, HilbertRunAction)
    ctx = SimpleNamespace(
        get_node_data=lambda _n: {"attach": {"tier": 2, "difficulty": 4, "max_rooms": 3, "dry_run": True}},
        tasker=SimpleNamespace(controller=_Ctrl(), stopping=False),
    )
    argv = SimpleNamespace(node_name="SP_Hilbert_Run", custom_action_param="{}")
    assert act.run(ctx, argv).success
    assert act.last_result is not None and act.last_result.stop_reason is HilbertStopReason.DRY_RUN_COMPLETE
    assert (act.last_result.tier, act.last_result.difficulty) == (2, 4)

    capsys.readouterr()
    rc = cli_main(
        ["combat", "hilbert", "--dry-run", "--json", "--ep", "cpu", "--user-dir", str(tmp_path / "u")]
    )
    assert rc == 0 and json.loads(capsys.readouterr().out)["data"]["dry_run"] is True

    sample = HILBERT_CAPTURES_DIR / "06_hilbert_zones.png"
    if sample.is_file():
        img = cv2.imread(str(sample))
        assert img is not None and img.shape == (720, 1280, 3)
