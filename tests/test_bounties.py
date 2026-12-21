"""Unit and offline tests for L3 Bounties (`maasp.domains.bounties`)."""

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
from maasp.domains.bounties import (
    BOUNTIES_SUBTREE_ANCHOR,
    DEFAULT_BOUNTY_LAYOUT_PATH,
    BountyConfig,
    BountyRunAction,
    BountyRunner,
    BountyScope,
    BountyState,
    BountyStopReason,
    classify_bounty_state,
    create_bounty_actions,
    describe_module_anchors,
    load_bounty_layout,
)
from maasp.platform import InputBus, RecordingWin32Backend
from maasp.platform.config import PROJECT_ROOT

BOUNTIES_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "bounties"
BOUNTIES_SCHEMA_PATH = PROJECT_ROOT / "schemas" / "bounties.schema.json"
BOUNTY_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "bounty"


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
def test_bounties_l3_ast_isolation_and_schema() -> None:
    py_files = sorted(BOUNTIES_SRC_DIR.rglob("*.py"))
    assert len(py_files) >= 5
    allowed = ("maasp.platform", "maasp.vision", "maasp.c3", "maasp.ariadne", "maasp.domains.bounties")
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

    schema = json.loads(BOUNTIES_SCHEMA_PATH.read_text(encoding="utf-8"))
    doc = json.loads(DEFAULT_BOUNTY_LAYOUT_PATH.read_text(encoding="utf-8"))
    Draft202012Validator.check_schema(schema)
    assert list(Draft202012Validator(schema).iter_errors(doc)) == []
    layout = load_bounty_layout()
    assert len(layout.sub_node_positions) >= 3 and layout.marker_template_path.is_file()


@pytest.mark.unit
def test_bounty_runner_full_flow_dialogue_and_combat() -> None:
    lo = load_bounty_layout()
    combat_small = {lo.roi("combat_objective"): [((23, 170, 147, 20), "击败所有敌人:0/1")]}
    combat_big = {lo.roi("combat_objective"): [((23, 170, 147, 20), "击败所有敌人:0/3")]}
    screens = [
        {lo.roi("records_center"): [((580, 369, 120, 20), "前往万事公契栏")]},
        {lo.roi("board_action"): [((714, 466, 35, 20), "接取")]},
        {lo.roi("detail_header"): [((70, 30, 70, 24), "悬赏缉录")]},
        {lo.roi("target_panel_action"): [((1048, 648, 65, 20), "追踪调查")]},
        {lo.roi("target_panel_action"): [((1050, 647, 66, 22), "快速移动")]},
        {lo.roi("dialogue_area"): [((420, 620, 200, 24), "哈曼特在哪里？")]},
        *([combat_small] * 8),
        {lo.roi("banner"): [((588, 180, 105, 18), "悬赏目标已发现")]},
        {
            lo.roi("detail_header"): [((70, 30, 70, 24), "悬赏缉录")],
            lo.roi("detail_left_node_status"): [((344, 394, 117, 50), "Complete")],
        },
        {lo.roi("target_panel_action"): [((1048, 648, 65, 20), "追踪调查")]},
        *([combat_big] * 8),
        {lo.roi("banner"): [((588, 180, 105, 18), "悬赏目标已达成")]},
    ]
    idx = {"i": -1}
    ctrl = _Ctrl(lambda: idx.__setitem__("i", idx["i"] + 1) or _frame(idx["i"]))
    spy = _Spy()
    res = BountyRunner(
        ctrl,
        ocr_fn=lambda _f, r: list(screens[min(idx["i"], len(screens) - 1)].get(r, [])),
        config=BountyConfig(scope=BountyScope.ALL, max_bounties=1, main_dps_slot=1),
        layout=lo,
        controls_3c=Actuators3C(
            InputBus(ctrl, hwnd=0x3333, win32=RecordingWin32Backend(foreground_hwnd=0x3333)),
            load_c3_layout(),
            dry_run=True,
        ),
        settings_guard=spy,
        sleep_fn=lambda _s: None,
    ).run()
    assert res.succeeded and (res.small_completed, res.big_completed) == (1, 1)
    assert res.stop_reason is BountyStopReason.COMPLETED_TARGET and spy.entered == spy.exited == 1
    assert ("click_key", 0x20) in ctrl.events
    assert ("click", lo.click_xy("big_bounty_node")) in ctrl.events


@pytest.mark.unit
def test_bounty_action_and_cli_dry_run(capsys: pytest.CaptureFixture[str], tmp_path: Path) -> None:
    act = BountyRunAction(ocr_fn_override=lambda _f, _r: [])
    ctx = SimpleNamespace(
        get_node_data=lambda _n: {"attach": {"scope": "small_only", "dry_run": True}},
        tasker=SimpleNamespace(controller=_Ctrl(), stopping=False),
    )
    assert act.run(ctx, SimpleNamespace(node_name="SP_Bounty_Run", custom_action_param="{}")).success
    assert act.last_result is not None and act.last_result.stop_reason is BountyStopReason.DRY_RUN_COMPLETE
    assert BountyRunAction.NAME in create_bounty_actions()
    assert describe_module_anchors()["subtree_anchor"] == BOUNTIES_SUBTREE_ANCHOR

    capsys.readouterr()
    assert (
        cli_main(
            ["combat", "bounties", "--dry-run", "--json", "--ep", "cpu", "--user-dir", str(tmp_path / "u")]
        )
        == 0
    )
    assert json.loads(capsys.readouterr().out)["data"]["dry_run"] is True


@pytest.mark.ocr
@pytest.mark.slow
def test_bounty_capture_state_classification() -> None:
    p = BOUNTY_CAPTURES_DIR / "01_after_goto_board.png"
    if not p.is_file():
        pytest.skip("Local bounty captures not present in git clone")
    from maasp.host import create_runtime
    from maasp.platform import create_tasker_ocr_reader
    from maasp.platform.config import RuntimeConfig
    from maasp.platform.controller import StaticImageController

    img = cv2.imread(str(p))
    assert img is not None
    lo = load_bounty_layout()
    with create_runtime(StaticImageController(img), RuntimeConfig(inference_provider="cpu")) as rt:
        assert rt.tasker is not None
        st = classify_bounty_state(img, create_tasker_ocr_reader(rt.tasker), lo)
        assert st is BountyState.BOUNTY_BOARD
