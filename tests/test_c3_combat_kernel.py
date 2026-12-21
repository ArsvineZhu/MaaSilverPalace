"""Unit and offline replay tests for unified L1 3C infrastructure and CombatKernel."""

from __future__ import annotations

import ast
import re
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.c3 import (
    Actuators3C,
    CombatKernel,
    CombatKernelConfig,
    CombatQteSensor,
    HomingConfig,
    MinimapRadarSensor,
    WorldMarkerHomingSkill,
    load_c3_layout,
)
from maasp.platform import InputBus, RecordingWin32Backend
from maasp.platform.config import PROJECT_ROOT
from maasp.vision import VisionEngine

SIGMA_DIR = PROJECT_ROOT / "docs" / "captures" / "c3_combat_study" / "sigma_big"
BOUNTY_DIR = PROJECT_ROOT / "docs" / "captures" / "bounty"
BOUNTY_DLG_DIR = PROJECT_ROOT / "docs" / "captures" / "bounty_dialogue"


class _Job:
    def __init__(self, v: Any = None) -> None:
        self._v, self.succeeded = v, True

    def wait(self) -> _Job:
        return self

    def get(self) -> Any:
        return self._v


class _Ctrl:
    def __init__(self, fn: Any) -> None:
        self._fn = fn

    def post_screencap(self) -> _Job:
        return _Job(self._fn())

    def post_click(self, _x: int, _y: int, _c: int = 0, _p: int = 1) -> _Job:
        return _Job(True)

    def post_click_key(self, _k: int) -> _Job:
        return _Job(True)


@pytest.mark.unit
def test_minimap_radar_disc_mask_and_synthetic_states() -> None:
    layout = load_c3_layout()
    radar = MinimapRadarSensor(layout)
    cx, cy = layout.minimap.center
    frame = np.zeros((720, 1280, 3), dtype=np.uint8)

    # Bright orange lantern OUTSIDE disc (r=72) must be strictly ignored
    cv2.circle(frame, (cx + 72, cy), 12, (0, 110, 255), -1)
    snap_empty = radar.sense(frame)
    assert not snap_empty.has_enemies and not snap_empty.any_attack_telegraph

    # Calm yellow dot inside disc (r=28)
    cv2.circle(frame, (cx, cy - 28), 3, (40, 220, 240), -1)
    snap_calm = radar.sense(frame)
    assert snap_calm.has_enemies and not snap_calm.any_attack_telegraph
    assert snap_calm.nearest_enemy is not None and snap_calm.nearest_enemy.state == "calm"

    # Orange parry telegraph inside disc
    cv2.circle(frame, (cx + 26, cy - 10), 4, (10, 120, 255), -1)
    snap_parry = radar.sense(frame)
    assert snap_parry.parry_telegraph_active and snap_parry.any_attack_telegraph

    # Off-map gold rim arc at r=60 (north)
    cv2.ellipse(frame, (cx, cy), (60, 60), 0, -110, -70, (20, 210, 250), 2)
    snap_rim = radar.sense(frame)
    assert len(snap_rim.offmap_arcs) >= 1


@pytest.mark.unit
def test_minimap_radar_and_qte_sensor_live_capture_replay() -> None:
    p_08b = BOUNTY_DIR / "08b_bounty_combat_active.png"
    p_13 = BOUNTY_DIR / "13_big_bounty_engage.png"
    if not (p_08b.is_file() and p_13.is_file()):
        pytest.skip("Local bounty captures not present in git clone")

    layout = load_c3_layout()
    radar = MinimapRadarSensor(layout)
    qte = CombatQteSensor(layout)
    assert qte.has_templates

    img08 = cv2.imread(str(p_08b))
    img13 = cv2.imread(str(p_13))
    assert img08 is not None and img13 is not None

    snap08 = radar.sense(img08)
    assert snap08.dodge_telegraph_active
    q08 = qte.sense(img08, radar=snap08)
    assert q08.dodge and not q08.parry and q08.method == "template"

    snap13 = radar.sense(img13)
    assert snap13.has_enemies and not snap13.any_attack_telegraph and len(snap13.offmap_arcs) >= 1
    q13 = qte.sense(img13, radar=snap13)
    assert not q13.parry and not q13.dodge

    p_rmb = SIGMA_DIR / "qte" / "0424.png"
    p_mm_org = SIGMA_DIR / "mm" / "0121.png"
    p_mm_calm = SIGMA_DIR / "mm" / "0210.png"
    if p_rmb.is_file() and p_mm_org.is_file() and p_mm_calm.is_file():
        full_rmb = np.zeros((720, 1280, 3), dtype=np.uint8)
        crop_rmb = cv2.imread(str(p_rmb))
        assert crop_rmb is not None
        full_rmb[380:580, 460:820] = crop_rmb
        assert qte.sense(full_rmb).parry is True

        full_org = np.zeros((720, 1280, 3), dtype=np.uint8)
        mm_org = cv2.imread(str(p_mm_org))
        assert mm_org is not None
        full_org[0:220, 0:240] = mm_org
        assert radar.sense(full_org).parry_telegraph_active is True

        full_calm = np.zeros((720, 1280, 3), dtype=np.uint8)
        mm_calm = cv2.imread(str(p_mm_calm))
        assert mm_calm is not None
        full_calm[0:220, 0:240] = mm_calm
        sc = radar.sense(full_calm)
        assert sc.has_enemies and not sc.any_attack_telegraph


@pytest.mark.unit
def test_qte_pre_alert_boost_and_combat_kernel_aggressive_dps() -> None:
    layout = load_c3_layout()
    # Create a controlled template & test context-boosted threshold logic
    tpl = np.zeros((22, 16, 3), dtype=np.uint8)
    cv2.rectangle(tpl, (2, 2), (13, 19), (220, 220, 220), 2)
    blank_dodge = np.zeros((20, 48, 3), dtype=np.uint8)
    qte = CombatQteSensor(layout, parry_template_bgr=tpl, dodge_template_bgr=blank_dodge)

    # Frame with orange parry telegraph + full RMB icon -> triggers parry immediately
    cx, cy = layout.minimap.center
    f_tele = np.zeros((720, 1280, 3), dtype=np.uint8)
    cv2.circle(f_tele, (cx + 22, cy), 4, (10, 120, 255), -1)  # parry orange halo
    w32 = RecordingWin32Backend(foreground_hwnd=0x4444)
    ctrl = _Ctrl(lambda: f_tele)
    bus = InputBus(ctrl, hwnd=0x4444, win32=w32)
    act = Actuators3C(bus, layout, dry_run=False)
    clock = {"t": 0.0}

    def _tick_clock() -> float:
        clock["t"] += 0.1
        return clock["t"]

    kernel = CombatKernel(ctrl, act, layout, qte_sensor=qte, sleep_fn=lambda _s: None, clock_fn=_tick_clock)
    calls = {"exit_checks": 0}

    def _exit(_f: np.ndarray) -> str | None:
        calls["exit_checks"] += 1
        return "done" if calls["exit_checks"] >= 1 else None

    kcfg = CombatKernelConfig(max_duration_s=1.0, main_dps_slot=1, hot_sleep_s=0.0)
    res = kernel.run(kcfg, check_exit=_exit)
    # Never runs OCR exit check while telegraph is active, AND keeps attacking aggressively with LMB!
    assert res.stop_reason == "timeout"
    assert res.pre_alerts >= 1 and calls["exit_checks"] == 0
    assert any(e[0] == "mouse_button" and e[1] == "left" for e in w32.events)
    assert not any(e[0] == "key_tap" and e[1] == layout.keymap.skill for e in w32.events)


@pytest.mark.unit
def test_world_marker_homing_anti_runaway_guards() -> None:
    layout = load_c3_layout()
    tpl = np.zeros((16, 16, 3), dtype=np.uint8)
    cv2.line(tpl, (2, 8), (14, 8), (240, 240, 240), 2)
    cv2.line(tpl, (8, 2), (8, 14), (240, 240, 240), 2)

    blank = np.zeros((720, 1280, 3), dtype=np.uint8)
    w32 = RecordingWin32Backend(foreground_hwnd=0x5555)
    ctrl = _Ctrl(lambda: blank)
    act = Actuators3C(InputBus(ctrl, hwnd=0x5555, win32=w32), layout, dry_run=True)
    skill = WorldMarkerHomingSkill(
        ctrl,
        act,
        layout,
        vision=VisionEngine(ocr_reader=lambda _f, _r: []),
        ocr_fn=lambda _f, _r: [],
        sleep_fn=lambda _s: None,
    )
    res = skill.home(
        tpl,
        HomingConfig(
            prompt_roi=(520, 290, 400, 140),
            prompt_terms=("interact",),
            max_steps=16,
            max_consecutive_misses=3,
        ),
    )
    assert not res.reached and res.steps_taken == 3
    assert not any("backward" in e for e in act.action_log)

    # Immediate yield on focus loss
    class _UnfocusedWin32(RecordingWin32Backend):
        def set_foreground_window(self, hwnd: int) -> bool:
            _ = hwnd
            return False

    w32_unfocused = _UnfocusedWin32(foreground_hwnd=0x9999)
    act_lost = Actuators3C(InputBus(ctrl, hwnd=0x5555, win32=w32_unfocused), layout, dry_run=False)
    skill_lost = WorldMarkerHomingSkill(
        ctrl,
        act_lost,
        layout,
        vision=VisionEngine(ocr_reader=lambda _f, _r: []),
        ocr_fn=lambda _f, _r: [],
        sleep_fn=lambda _s: None,
    )
    res_lost = skill_lost.home(
        tpl, HomingConfig(prompt_roi=(520, 290, 400, 140), prompt_terms=("interact",), max_steps=10)
    )
    assert not res_lost.reached and res_lost.steps_taken == 0


@pytest.mark.unit
def test_zero_hardcoded_cjk_ui_literals_in_core_packages() -> None:
    cjk_re = re.compile(r"[\u4e00-\u9fff]")
    targets = (
        "src/maasp/c3",
        "src/maasp/ariadne",
        "src/maasp/domains/combat",
        "src/maasp/domains/bounties",
        "src/maasp/domains/hilbert",
    )
    offenders: list[str] = []
    for rel in targets:
        base = PROJECT_ROOT / rel
        if not base.is_dir():
            continue
        for py in sorted(base.rglob("*.py")):
            tree = ast.parse(py.read_text(encoding="utf-8"), filename=str(py))
            doc_ids: set[int] = set()
            for node in ast.walk(tree):
                if (
                    isinstance(node, (ast.Module, ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef))
                    and node.body
                ):
                    first = node.body[0]
                    if (
                        isinstance(first, ast.Expr)
                        and isinstance(first.value, ast.Constant)
                        and isinstance(first.value.value, str)
                    ):
                        doc_ids.add(id(first.value))
            for node in ast.walk(tree):
                if (
                    isinstance(node, ast.Constant)
                    and isinstance(node.value, str)
                    and id(node) not in doc_ids
                    and cjk_re.search(node.value)
                ):
                    offenders.append(f"{py.relative_to(PROJECT_ROOT)}:{node.lineno}:{node.value!r}")
    assert not offenders, f"Hardcoded CJK UI literals found: {offenders}"
