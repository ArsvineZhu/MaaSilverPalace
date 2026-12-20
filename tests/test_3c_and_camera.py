from __future__ import annotations

import ast
import math
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.game import (
    DEFAULT_KEYMAP_3C,
    DEFAULT_MINIMAP_GEOMETRY,
    DEFAULT_SETTINGS_LAYOUT,
    TAB_COMBAT,
    TAB_CONTROL,
    TAB_OTHER,
    AutomationSettingsProfile,
    CameraCalibrationResult,
    CameraController,
    CombatControlMode,
    Controls3C,
    MinimapGeometry,
    MinimapLockMode,
    MoveDirection,
    SettingsGuard,
    SettingsSnapshot,
    angular_diff_deg,
    detect_settings_tab_index,
    estimate_minimap_background,
    extract_minimap_crop,
    load_calibration,
    make_tasker_ocr_fn,
    normalize_angle_deg,
    parse_combat_mode_text,
    parse_combat_tab_entries,
    parse_control_tab_entries,
    parse_int_text,
    parse_minimap_lock_text,
    parse_other_tab_entries,
    parse_toggle_text,
    read_minimap_yaw_deg,
    read_pair_yaw_delta_deg,
    save_calibration,
    validate_symmetric_pair,
)
from maasp.platform.config import PROJECT_ROOT, RuntimeConfig
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import MaaSPRuntime

STAMINA_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "stamina"
GAME_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "game"


# ---------------------------------------------------------------------------
# Lightweight test doubles (synthetic minimap & fake MaaFramework controller)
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
    """Minimal MaaFramework Controller duck-type for pure unit tests."""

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


def _render_synthetic_minimap_frame(
    yaw_deg: float,
    geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
) -> np.ndarray:
    """Render a deterministic 1280x720 frame with textured minimap and 90-deg white view cone."""
    frame = np.full((720, 1280, 3), 30, dtype=np.uint8)
    r = geometry.crop_radius
    cx, cy = geometry.center_x, geometry.center_y
    yy, xx = np.mgrid[-r : r + 1, -r : r + 1].astype(np.float32)
    dist = np.hypot(xx, yy)
    ang = (np.degrees(np.arctan2(xx, -yy)) + 360.0) % 360.0

    # Static terrain texture (roads + blocks)
    base = np.full((2 * r + 1, 2 * r + 1, 3), 78.0, dtype=np.float32)
    base[(np.abs(xx - 9.0) < 3.0), :] = 108.0
    base[(np.abs(yy + 7.0) < 2.5), :] = 96.0

    # Additive translucent white 90-deg flat-topped camera cone
    dth = ((ang - float(yaw_deg) + 180.0) % 360.0) - 180.0
    proj = dist * np.cos(np.radians(dth))
    inside = (
        (np.abs(dth) <= geometry.cone_half_angle_deg)
        & (dist >= geometry.cone_inner_radius_px)
        & (proj <= geometry.cone_max_forward_px)
    )
    fade_span = max(1.0, geometry.cone_max_forward_px - geometry.cone_inner_radius_px + 1.0)
    alpha = np.where(
        inside, 0.55 * np.clip(1.0 - (proj - geometry.cone_inner_radius_px) / fade_span, 0.15, 1.0), 0.0
    )
    lit = base * (1.0 - alpha[:, :, None]) + 255.0 * alpha[:, :, None]

    # Small golden player marker near center
    arrow = dist <= 5.0
    lit[arrow] = np.array([95.0, 210.0, 235.0], dtype=np.float32)

    frame[cy - r : cy + r + 1, cx - r : cx + r + 1] = np.clip(lit, 0, 255).astype(np.uint8)
    return frame


# ---------------------------------------------------------------------------
# 1. Layer 1 AST Boundary Enforcement
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_layer1_game_ast_import_boundaries() -> None:
    """src/maasp/game/ must only depend on Layer 0 (maasp.platform) + stdlib/3rd-party."""
    forbidden_prefixes = ("maasp.domains", "maasp.cli", "maasp.composition")
    py_files = sorted(GAME_SRC_DIR.glob("*.py"))
    assert len(py_files) >= 4

    violations: list[str] = []
    for path in py_files:
        tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                for alias in node.names:
                    if alias.name.startswith(forbidden_prefixes):
                        violations.append(f"{path.name}:{node.lineno}: import {alias.name}")
            elif (
                isinstance(node, ast.ImportFrom)
                and node.module is not None
                and node.module.startswith(forbidden_prefixes)
            ):
                violations.append(f"{path.name}:{node.lineno}: from {node.module} import ...")

    assert violations == [], f"Layer 1 AST boundary violations: {violations}"


# ---------------------------------------------------------------------------
# 2. Pure Angle Math, Symmetry Rejection & Calibration Cache
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_angle_math_and_wraparound() -> None:
    assert normalize_angle_deg(0.0) == 0.0
    assert normalize_angle_deg(-90.0) == 270.0
    assert normalize_angle_deg(450.0) == 90.0

    assert angular_diff_deg(5.0, 355.0) == pytest.approx(10.0)
    assert angular_diff_deg(355.0, 5.0) == pytest.approx(-10.0)
    assert angular_diff_deg(180.0, 0.0) == pytest.approx(180.0)
    assert angular_diff_deg(0.0, 180.0) == pytest.approx(180.0)
    assert angular_diff_deg(90.0, 0.0) == pytest.approx(90.0)


@pytest.mark.unit
def test_validate_symmetric_pair_interference_rejection() -> None:
    # Clean symmetric (+dx, -dx) pair: ~2.2% asymmetry -> accepted
    ok, r1, r2, asym = validate_symmetric_pair(1800, 92.0, -1800, -90.0, max_asymmetry_ratio=0.25)
    assert ok is True
    assert r1 > 0 and r2 > 0
    assert asym < 0.03

    # Human mouse bump adds +50 deg on the second leg (>25% asymmetry) -> rejected
    ok_bump, _, _, asym_bump = validate_symmetric_pair(1800, 90.0, -1800, -140.0, max_asymmetry_ratio=0.25)
    assert ok_bump is False
    assert asym_bump > 0.25

    # Sign mismatch (human dragged harder in opposite direction) -> rejected
    ok_sign, _, _, _ = validate_symmetric_pair(1800, 90.0, -1800, 40.0, max_asymmetry_ratio=0.25)
    assert ok_sign is False

    # Degenerate tiny delta or zero dx -> rejected
    assert validate_symmetric_pair(1800, 1.0, -1800, -1.0)[0] is False
    assert validate_symmetric_pair(0, 90.0, -1800, -90.0)[0] is False


@pytest.mark.unit
def test_calibration_cache_save_and_load(tmp_path: Path) -> None:
    cache_file = tmp_path / "camera_calibration.json"
    valid_cal = CameraCalibrationResult(
        deg_per_px=0.0554,
        samples=((1800, 99.7, 0.0554), (-1800, -99.7, 0.0554)),
        std_deg_per_px=0.0012,
        initial_yaw_deg=10.0,
        final_yaw_deg=10.0,
        valid=True,
    )
    saved = save_calibration(valid_cal, cache_file, camera_h_sensitivity=10)
    assert saved == cache_file and cache_file.is_file()

    loaded = load_calibration(cache_file, expected_h_sensitivity=10)
    assert loaded is not None
    assert loaded.valid is True
    assert loaded.from_cache is True
    assert loaded.deg_per_px == pytest.approx(0.0554, rel=1e-4)

    # Sensitivity mismatch invalidates cache cleanly
    assert load_calibration(cache_file, expected_h_sensitivity=15) is None

    # Refuses to save invalid / corrupted calibration
    bad_cal = CameraCalibrationResult(
        deg_per_px=0.0,
        samples=(),
        std_deg_per_px=0.0,
        initial_yaw_deg=0.0,
        final_yaw_deg=0.0,
        valid=False,
    )
    with pytest.raises(ValueError):
        save_calibration(bad_cal, tmp_path / "bad.json")

    # Corrupted JSON returns None safely
    corrupt = tmp_path / "corrupt.json"
    corrupt.write_text("{not-json", encoding="utf-8")
    assert load_calibration(corrupt) is None


# ---------------------------------------------------------------------------
# 3. Synthetic Closed-Loop CameraController & Human-Interference Hardening
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_camera_controller_symmetric_calibration_and_interference_rejection(tmp_path: Path) -> None:
    state = {"yaw": 40.0, "pulse_idx": 0}
    true_rate = 0.05  # 1800 px -> 90 deg

    def move_with_first_pair_bump(dx: int, _dy: int) -> None:
        idx = state["pulse_idx"]
        state["pulse_idx"] += 1
        # Simulate a strong human mouse bump (+55 deg) on the 2nd pulse of pair 0
        bump = 55.0 if idx == 1 else 0.0
        state["yaw"] = normalize_angle_deg(state["yaw"] + dx * true_rate + bump)

    ctrl = _FakeController(frame_fn=lambda: _render_synthetic_minimap_frame(state["yaw"]))
    cal_path = tmp_path / "camera_calibration.json"
    cam = CameraController(
        ctrl,  # type: ignore[arg-type]
        mouse_mover=move_with_first_pair_bump,
        calibration_path=cal_path,
        sleep_fn=lambda _s: None,
    )

    res = cam.calibrate_sensitivity(
        probe_dx=1800, pairs=2, max_asymmetry_ratio=0.25, max_retries=2, settle_s=0.0
    )
    assert res.valid is True
    assert res.rejected_pairs == 1
    assert len(res.samples) == 4  # 2 accepted pairs * 2 legs
    assert res.deg_per_px == pytest.approx(true_rate, abs=0.0025)
    assert cal_path.is_file()

    # Closed-loop alignment to North (0.0) and East (90.0)
    r0 = cam.rotate_to_yaw(0.0, tolerance_deg=4.0, max_iters=5, settle_s=0.0)
    assert r0.converged is True
    assert abs(r0.error_deg) <= 4.0

    r90 = cam.rotate_to_yaw(90.0, tolerance_deg=4.0, max_iters=5, settle_s=0.0)
    assert r90.converged is True
    assert abs(r90.error_deg) <= 4.0

    # New controller loads cached calibration without sending any mouse pulses
    moved: list[tuple[int, int]] = []
    cam_cached = CameraController(
        ctrl,  # type: ignore[arg-type]
        mouse_mover=lambda dx, dy: moved.append((dx, dy)),
        calibration_path=cal_path,
        sleep_fn=lambda _s: None,
    )
    cached_res = cam_cached.calibrate_sensitivity(use_cache=True)
    assert cached_res.valid is True
    assert cached_res.from_cache is True
    assert moved == []


@pytest.mark.unit
def test_camera_controller_rejects_foreground_loss(tmp_path: Path) -> None:
    yaw = 20.0
    ctrl = _FakeController(frame_fn=lambda: _render_synthetic_minimap_frame(yaw))
    cal_path = tmp_path / "should_not_exist.json"
    cam = CameraController(
        ctrl,  # type: ignore[arg-type]
        mouse_mover=lambda _dx, _dy: None,
        foreground_check=lambda: False,
        calibration_path=cal_path,
        sleep_fn=lambda _s: None,
    )

    res = cam.calibrate_sensitivity(probe_dx=1800, pairs=2, max_retries=1, settle_s=0.0)
    assert res.valid is False
    assert res.rejected_pairs == 3
    assert cam.is_calibrated is False
    assert not cal_path.exists()

    # rotate_to_yaw aborts cleanly if foreground is lost
    cam_pre = CameraController(
        ctrl,  # type: ignore[arg-type]
        deg_per_px=0.05,
        mouse_mover=lambda _dx, _dy: None,
        foreground_check=lambda: False,
        sleep_fn=lambda _s: None,
    )
    rot = cam_pre.rotate_to_yaw(180.0, tolerance_deg=5.0, max_iters=3, settle_s=0.0)
    assert rot.converged is False
    assert rot.iterations == 0


# ---------------------------------------------------------------------------
# 4. Controls3C Unit Tests
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_controls_3c_keymap_and_guaranteed_key_release() -> None:
    assert DEFAULT_KEYMAP_3C.direction_keys(MoveDirection.FORWARD) == (0x57,)
    assert DEFAULT_KEYMAP_3C.direction_keys("forward_right") == (0x57, 0x44)
    assert DEFAULT_KEYMAP_3C.direction_keys("backward_left") == (0x53, 0x41)
    with pytest.raises(ValueError):
        DEFAULT_KEYMAP_3C.direction_keys("upwards")

    # Even if sleep raises mid-move, key_up MUST execute in finally
    ctrl = _FakeController()

    def boom(_s: float) -> None:
        raise RuntimeError("interrupted")

    c3 = Controls3C(ctrl, sleep_fn=boom)  # type: ignore[arg-type]
    with pytest.raises(RuntimeError, match="interrupted"):
        c3.move(MoveDirection.FORWARD_LEFT, 200, sprint=True)

    assert ("key_down", 0x57) in ctrl.events
    assert ("key_down", 0x41) in ctrl.events
    assert ("click_key", 0x10) in ctrl.events
    assert ("key_up", 0x41) in ctrl.events
    assert ("key_up", 0x57) in ctrl.events


@pytest.mark.unit
def test_controls_3c_simplified_combat_cycle_and_stop_check() -> None:
    ctrl = _FakeController()
    mouse_calls: list[tuple[str, int]] = []
    c3 = Controls3C(
        ctrl,  # type: ignore[arg-type]
        mouse_button_fn=lambda btn, ms: mouse_calls.append((btn, ms)),
        sleep_fn=lambda _s: None,
    )

    assert c3.switch_character(2) is True
    assert c3.interact() is True
    assert c3.jump() is True
    assert c3.parry(hold_ms=50) is True
    assert c3.lock_on() is True
    with pytest.raises(ValueError):
        c3.switch_character(5)

    # Stop after 1 full cycle
    ticks = {"done": 0}

    def stop_after_one() -> bool:
        return ticks["done"] >= 1

    # Wrap skill to increment ticks once per cycle
    orig_skill = c3.skill

    def tracked_skill(*, hold_ms: int = 0) -> bool:
        ticks["done"] += 1
        return orig_skill(hold_ms=hold_ms)

    c3.skill = tracked_skill  # type: ignore[method-assign]
    completed = c3.simplified_combat_cycle(
        cycles=3,
        attack_bursts=2,
        attack_hold_ms=200,
        interval_ms=0,
        include_skill=True,
        include_ultimate=False,
        stop_check=stop_after_one,
    )
    assert completed == 1
    assert any(btn == "left" and ms == 200 for btn, ms in mouse_calls)

    # Dry-run produces zero controller / mouse calls
    ctrl_dry = _FakeController()
    c3_dry = Controls3C(ctrl_dry, dry_run=True, sleep_fn=lambda _s: None)  # type: ignore[arg-type]
    assert c3_dry.simplified_combat_cycle(cycles=2, attack_bursts=2) == 2
    assert ctrl_dry.events == []
    assert len(c3_dry.action_log) >= 4


# ---------------------------------------------------------------------------
# 5. SettingsGuard Pure Parsers & Snapshot -> Apply -> Restore Contract
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_settings_guard_bilingual_parsers() -> None:
    assert parse_combat_mode_text("简化模式") == CombatControlMode.SIMPLIFIED
    assert parse_combat_mode_text("Simplified Mode") == CombatControlMode.SIMPLIFIED
    assert parse_combat_mode_text("经典模式") == CombatControlMode.CLASSIC
    assert parse_combat_mode_text("Classic") == CombatControlMode.CLASSIC
    assert parse_combat_mode_text("???") == CombatControlMode.UNKNOWN

    assert parse_minimap_lock_text("锁定方向") == MinimapLockMode.LOCK_DIRECTION
    assert parse_minimap_lock_text("North-Up Fixed") == MinimapLockMode.LOCK_DIRECTION
    assert parse_minimap_lock_text("锁定玩家视角") == MinimapLockMode.LOCK_PLAYER_VIEW
    assert parse_minimap_lock_text("锁定角色朝向") == MinimapLockMode.LOCK_PLAYER_VIEW
    assert parse_minimap_lock_text("") == MinimapLockMode.UNKNOWN

    assert parse_toggle_text("开") is True
    assert parse_toggle_text("ON") is True
    assert parse_toggle_text("关") is False
    assert parse_toggle_text("Off") is False
    assert parse_toggle_text("") is None

    assert parse_int_text("10") == 10
    assert parse_int_text("sens: 8") == 8
    assert parse_int_text("none") is None

    # Longest-alias match ensures '控制器' (tab 4) beats '控制' (tab 2)
    assert detect_settings_tab_index(["设置", "控制"]) == TAB_CONTROL
    assert detect_settings_tab_index(["设置", "控制器"]) == 4
    assert detect_settings_tab_index(["设置", "战斗"]) == TAB_COMBAT
    assert detect_settings_tab_index(["设置", "其他"]) == TAB_OTHER


@pytest.mark.unit
def test_settings_guard_snapshot_apply_restore_lifecycle() -> None:
    # Simulate full in-game settings UI state machine
    ui_state: dict[str, Any] = {
        "screen": "world",  # "world" | "esc" | "settings"
        "tab": 0,
        "dropdown": None,  # None | "minimap" | "combat"
        "combat_mode": "经典模式",
        "minimap_lock": "锁定玩家视角",
    }
    tab_names = ("图像", "声音", "控制", "键鼠", "控制器", "语言", "账户", "战斗", "其他")

    class _FakeSettingsController(_FakeController):
        def post_click_key(self, keycode: int) -> _FakeJob:
            super().post_click_key(keycode)
            if keycode == 0x1B:  # ESC
                if ui_state["screen"] == "world":
                    ui_state["screen"] = "esc"
                elif ui_state["screen"] == "esc":
                    ui_state["screen"] = "world"
                else:
                    ui_state["screen"] = "esc"
            elif ui_state["screen"] == "settings":
                if keycode == 0x51:  # Q
                    ui_state["tab"] = (ui_state["tab"] - 1) % 9
                elif keycode == 0x45:  # E
                    ui_state["tab"] = (ui_state["tab"] + 1) % 9
                ui_state["dropdown"] = None
            return _FakeJob(True, succeeded=True)

        def post_click(self, x: int, y: int, contact: int = 0, pressure: int = 1) -> _FakeJob:
            super().post_click(x, y, contact, pressure)
            lay = DEFAULT_SETTINGS_LAYOUT
            if ui_state["screen"] == "esc" and (x, y) == lay.esc_settings_gear_xy:
                ui_state["screen"] = "settings"
                ui_state["tab"] = 0
                ui_state["dropdown"] = None
            elif ui_state["screen"] == "settings":
                if (x, y) == lay.home_exit_xy:
                    ui_state["screen"] = "world"
                    ui_state["dropdown"] = None
                elif ui_state["tab"] == TAB_OTHER:
                    if (x, y) == lay.minimap_dropdown_xy:
                        ui_state["dropdown"] = "minimap"
                    elif ui_state["dropdown"] == "minimap":
                        ui_state["minimap_lock"] = "锁定方向" if y > 225 else "锁定玩家视角"
                        ui_state["dropdown"] = None
                elif ui_state["tab"] == TAB_COMBAT:
                    if (x, y) == lay.combat_mode_dropdown_xy:
                        ui_state["dropdown"] = "combat"
                    elif ui_state["dropdown"] == "combat":
                        ui_state["combat_mode"] = "简化模式" if y > 445 else "经典模式"
                        ui_state["dropdown"] = None
            return _FakeJob(True, succeeded=True)

    def fake_ocr(
        _frame: np.ndarray, roi: tuple[int, int, int, int]
    ) -> list[tuple[tuple[int, int, int, int], str]]:
        lay = DEFAULT_SETTINGS_LAYOUT
        if ui_state["screen"] == "world" and roi == lay.world_hud_roi:
            return [((1160, 683, 48, 16), "功能轮盘")]
        if ui_state["screen"] == "esc" and roi == lay.esc_anchor_roi:
            return [((1008, 435, 69, 24), "脱离卡死")]
        if ui_state["screen"] == "settings":
            if roi == lay.tab_header_roi:
                return [((72, 26, 26, 15), "设置"), ((72, 43, 34, 17), tab_names[ui_state["tab"]])]
            if ui_state["tab"] == TAB_OTHER:
                if roi == lay.minimap_value_roi:
                    return [((1045, 130, 90, 24), ui_state["minimap_lock"])]
                if roi == lay.minimap_dropdown_roi and ui_state["dropdown"] == "minimap":
                    return [
                        ((1050, 190, 100, 24), "锁定玩家视角"),
                        ((1050, 240, 100, 24), "锁定方向"),
                    ]
            if ui_state["tab"] == TAB_COMBAT:
                if roi == lay.combat_mode_value_roi or roi == (960, 330, 240, 320):
                    return [
                        ((1050, 350, 72, 24), ui_state["combat_mode"]),
                        ((1074, 416, 24, 23), "开"),
                        ((1074, 481, 24, 24), "开"),
                        ((1074, 546, 24, 24), "开"),
                        ((1074, 611, 24, 24), "开"),
                    ]
                if roi == lay.combat_mode_dropdown_roi and ui_state["dropdown"] == "combat":
                    return [
                        ((1050, 410, 72, 24), "经典模式"),
                        ((1050, 460, 72, 24), "简化模式"),
                    ]
        return []

    ctrl = _FakeSettingsController()
    guard = SettingsGuard(
        ctrl,  # type: ignore[arg-type]
        ocr_fn=fake_ocr,
        profile=AutomationSettingsProfile(
            simplified_combat=True, minimap_lock_north=True, restore_on_exit=True
        ),
        sleep_fn=lambda _s: None,
    )

    with guard:
        assert guard.last_snapshot is not None
        assert guard.last_snapshot.combat_mode == CombatControlMode.CLASSIC
        assert guard.last_snapshot.minimap_lock == MinimapLockMode.LOCK_PLAYER_VIEW
        assert ui_state["combat_mode"] == "简化模式"
        assert ui_state["minimap_lock"] == "锁定方向"
        assert ui_state["screen"] == "world"
        assert guard.modified_fields == {
            "combat_mode": "classic",
            "minimap_lock": "lock_player_view",
        }

    # On exit, original user settings are deterministically restored and game is back at /world/idle
    assert ui_state["combat_mode"] == "经典模式"
    assert ui_state["minimap_lock"] == "锁定玩家视角"
    assert ui_state["screen"] == "world"
    assert guard.modified_fields == {}

    # Dry-run checks required changes without mutating state
    snap = SettingsSnapshot(
        combat_mode=CombatControlMode.CLASSIC,
        minimap_lock=MinimapLockMode.LOCK_DIRECTION,
    )
    assert snap.required_changes(AutomationSettingsProfile()) == {"combat_mode": "simplified"}


# ---------------------------------------------------------------------------
# 6. Offline Real-Capture Tests (cam_yaw_0..3.png & settings_tab*.png)
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_offline_cam_yaw_captures_differential_and_pair_accuracy() -> None:
    paths = [STAMINA_CAPTURES_DIR / f"cam_yaw_{i}.png" for i in range(4)]
    if not all(p.is_file() for p in paths):
        pytest.skip("cam_yaw_0..3.png captures not present")

    frames = [cv2.imread(str(p)) for p in paths]
    assert all(f is not None and f.shape == (720, 1280, 3) for f in frames)

    crop0 = extract_minimap_crop(frames[0])
    assert crop0.shape == (57, 57, 3)

    bg = estimate_minimap_background(frames)
    ests = [read_minimap_yaw_deg(f, reference_bg=bg) for f in frames]
    assert all(e.valid and e.mode == "differential" and e.confidence >= 0.70 for e in ests)

    # 4 cardinal-ish camera positions (~0, ~84, ~172, ~277 deg), each step clockwise ~80..110 deg
    deltas = [angular_diff_deg(ests[i + 1].yaw_deg, ests[i].yaw_deg) for i in range(3)]
    for d in deltas:
        assert 75.0 <= d <= 115.0

    # Two-frame pair differential (without cached background) also recovers clockwise ~85..110 deg steps
    for i in range(3):
        eb, ea, d_pair = read_pair_yaw_delta_deg(frames[i], frames[i + 1])
        assert eb.valid and ea.valid
        assert 75.0 <= d_pair <= 115.0
        assert math.isfinite(d_pair)


@pytest.mark.ocr
def test_offline_settings_captures_ocr_parsers(runtime_config: RuntimeConfig) -> None:
    tab2_path = STAMINA_CAPTURES_DIR / "settings_tab2.png"
    tab7_path = STAMINA_CAPTURES_DIR / "settings_tab7.png"
    if not (tab2_path.is_file() and tab7_path.is_file()):
        pytest.skip("settings_tab*.png captures not present")

    img2 = cv2.imread(str(tab2_path))
    img7 = cv2.imread(str(tab7_path))
    assert img2 is not None and img7 is not None

    ctrl = StaticImageController(img7)
    rt = MaaSPRuntime(ctrl, runtime_config).initialize()
    assert rt.tasker is not None
    ocr = make_tasker_ocr_fn(rt.tasker)

    # Verify all 8 captured settings tab headers (tabs 0..7)
    for expected_idx in range(8):
        p = STAMINA_CAPTURES_DIR / f"settings_tab{expected_idx}.png"
        img = cv2.imread(str(p))
        assert img is not None
        hdr = ocr(img, DEFAULT_SETTINGS_LAYOUT.tab_header_roi)
        assert detect_settings_tab_index([t for _, t in hdr]) == expected_idx

    # Verify Tab 2 (控制) camera sensitivity & correction parsing
    ctrl_entries = ocr(img2, (900, 110, 280, 330))
    parsed_ctrl = parse_control_tab_entries(ctrl_entries)
    assert parsed_ctrl["camera_h_sensitivity"] == 10
    assert parsed_ctrl["camera_v_sensitivity"] == 8
    assert parsed_ctrl["camera_move_correction"] is True

    # Verify Tab 7 (战斗) Simplified Mode & 4 auto-assist toggles
    combat_entries = ocr(img7, (960, 330, 240, 320))
    parsed_combat = parse_combat_tab_entries(combat_entries)
    assert parsed_combat["combat_mode"] == CombatControlMode.SIMPLIFIED
    assert parsed_combat["assist_parry"] is True
    assert parsed_combat["assist_attack"] is True
    assert parsed_combat["auto_execute"] is True
    assert parsed_combat["auto_ultimate"] is True

    # Verify parse_other_tab_entries with synthetic OCR box matching Tab 8 layout
    assert parse_other_tab_entries([((1050, 130, 90, 24), "锁定方向")]) == MinimapLockMode.LOCK_DIRECTION
