"""Unit & offline tests for Layer 0 (platform), Layer 1 (vision + c3), and Layer 4 (catalog)."""

from __future__ import annotations

from pathlib import Path
from typing import Any, ClassVar

import cv2
import numpy as np
import pytest

from maasp.c3 import (
    Actuators3C,
    ApproachOutcome,
    ApproachSkill,
    CalibrationRecord,
    CameraServo,
    CombatMotorSkill,
    MarkerSensor,
    MinimapCompassSensor,
    MoveDirection,
    UnstuckOutcome,
    UnstuckSkill,
    WorldHudSensor,
    load_c3_layout,
)
from maasp.catalog import (
    DEFAULT_INTERFACE_PATH,
    REDLINE_OPTION_DEFAULTS,
    SafetyRedlineError,
    compile_interface_json,
    load_interface_json,
    render_interface_json,
    validate_safe_defaults,
)
from maasp.platform import (
    AnchorMode,
    DiagStream,
    ErrorCode,
    InputBus,
    MaaSPError,
    RecordingWin32Backend,
    TraceContext,
    Viewport,
    check_uipi_elevation,
    discover_install_paths,
    load_registry,
    spawn_detached_process,
)
from maasp.vision import LocaleChain, RoiSpec, VisionEngine

pytestmark = pytest.mark.unit


class _Stub:
    def __init__(self) -> None:
        self.frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        self.clicks: list[tuple[int, int]] = []
        self.keys_down: list[int] = []
        self.keys_up: list[int] = []

    def cached_image(self) -> np.ndarray:
        return self.frame

    def post_click(self, x: int, y: int) -> bool:
        self.clicks.append((x, y))
        return True

    def post_key_down(self, key: int) -> bool:
        self.keys_down.append(key)
        return True

    def post_key_up(self, key: int) -> bool:
        self.keys_up.append(key)
        return True


def test_registry_viewport_and_diag_stream(tmp_path: Path) -> None:
    reg = load_registry()
    assert (reg.viewport.reference_width, reg.viewport.reference_height) == (1280, 720)
    assert reg.navigation.cost_2d_click < reg.navigation.cost_fast_travel < reg.navigation.cost_3c_approach
    bad = tmp_path / "bad.toml"
    bad.write_text("[viewport]\nunknown_field = 123\n", encoding="utf-8")
    with pytest.raises(ValueError, match="Unknown override key"):
        load_registry(local_override_path=bad)
    stream = DiagStream(tmp_path / "diag.jsonl", max_stream_bytes=350, backup_count=2)
    trace = TraceContext(stream)
    for i in range(6):
        with trace.span(f"s{i}", layer="platform", step=i):
            pass
    assert len(stream.query(trace_id=trace.trace_id, limit=10)) >= 1 and (tmp_path / "diag.jsonl.1").is_file()

    vp16, vp10, vp21 = Viewport(1280, 720), Viewport(1152, 720), Viewport(1720, 720)
    assert vp16.project_point((1179, 42), AnchorMode.RIGHT) == (1179, 42)
    assert not vp16.is_click_forbidden(1190, 95) and vp16.is_click_forbidden(1210, 35)
    with pytest.raises(MaaSPError) as exc:
        vp16.assert_click_safe(1210, 35)
    assert exc.value.code is ErrorCode.SAFETY_REDLINE_BLOCKED and exc.value.exit_code == 4
    assert vp10.project_point((128, 95), AnchorMode.LEFT) == (128, 95)
    assert vp10.project_point((1179, 42), AnchorMode.RIGHT) == (1051, 42)
    assert vp21.project_point((640, 360), AnchorMode.CENTER) == (860, 360)


def test_input_bus_vision_and_redlines(tmp_path: Path) -> None:
    stub, win32 = _Stub(), RecordingWin32Backend(foreground_hwnd=0x5000)
    bus = InputBus(stub, hwnd=0x5000, win32=win32)
    assert bus.click(640, 500, anchor=AnchorMode.CENTER) is True
    with pytest.raises(MaaSPError):
        bus.click(1220, 30, anchor=AnchorMode.RIGHT)
    with pytest.raises(RuntimeError, match="boom"):
        with bus.key_held(0x12):
            raise RuntimeError("boom")
    assert stub.keys_down == [0x12] and stub.keys_up == [0x12]
    with bus.foreground_lease() as lease:
        assert lease.mouse_delta(120, -15, steps=3) and lease.mouse_button("middle", hold_ms=1)
    assert len([ev for ev in win32.events if ev[0] == "mouse_delta"]) == 3

    calls = 0

    def fake_ocr(
        _f: np.ndarray, roi: tuple[int, int, int, int]
    ) -> list[tuple[tuple[int, int, int, int], str]]:
        nonlocal calls
        calls += 1
        return [((0, 0, roi[2], roi[3]), "機能ホイール")]

    chain = LocaleChain(active="ja_jp", fallbacks=("en_us", "zh_cn"))
    terms = {"zh_cn": ["功能轮盘"], "en_us": ["Function Wheel"], "ja_jp": ["機能ホイール"]}
    assert (
        chain.ordered[:3] == ("ja_jp", "en_us", "zh_cn") and chain.resolve_terms(terms)[0] == "機能ホイール"
    )
    eng = VisionEngine(ocr_reader=fake_ocr, locales=chain)
    ctx = eng.bind_frame(np.zeros((720, 1280, 3), dtype=np.uint8))
    roi = RoiSpec((1120, 665, 155, 45), AnchorMode.RIGHT, "wheel")
    assert eng.has_text(ctx, terms, roi=roi) and eng.has_text(ctx, terms, roi=roi)
    assert calls == 1 and ctx.ocr_cache_size == 1

    assert isinstance(check_uipi_elevation(), bool)
    assert set(discover_install_paths(())) == {"client", "launcher"}
    assert spawn_detached_process(tmp_path / "none.exe", dry_run=True) == "dry_run"
    doc = load_interface_json(DEFAULT_INTERFACE_PATH)
    assert validate_safe_defaults(doc) == [] and compile_interface_json(DEFAULT_INTERFACE_PATH, check=True)
    k = next(iter(REDLINE_OPTION_DEFAULTS))
    bad: dict[str, Any] = {
        **doc,
        "option": {**doc["option"], k: {**doc["option"][k], "default_case": "claim_and_spend"}},
    }
    assert validate_safe_defaults(bad) != []
    with pytest.raises(SafetyRedlineError):
        render_interface_json(bad)


def test_c3_actuators_sensors_servo_and_unstuck_skills(tmp_path: Path) -> None:
    stub, win32 = _Stub(), RecordingWin32Backend(foreground_hwnd=0x9001)
    bus, lo = InputBus(stub, hwnd=0x9001, win32=win32), load_c3_layout()
    act = Actuators3C(bus, lo, dry_run=False)
    ok = [
        act.move(MoveDirection.FORWARD_RIGHT, 10, sprint=True),
        act.tap_interact(),
        act.tap_lock_on(),
        act.switch_party(2),
        act.combat_burst(clicks=2, click_hold_ms=1, click_gap_ms=0, lock_on=True),
    ]
    assert all(ok) and len(act.action_log) == 5

    compass = MinimapCompassSensor(lo)
    syn = np.zeros((720, 1280, 3), dtype=np.uint8)
    cx, cy = lo.minimap.center
    cv2.fillConvexPoly(
        syn, np.array([[cx, cy], [cx + 24, cy - 10], [cx + 24, cy + 10]], np.int32), (240, 240, 240)
    )
    rd = compass.read_yaw(syn, reference_bg=np.zeros_like(compass.crop_minimap(syn)))
    assert rd is not None and abs(rd.yaw_deg - 90.0) <= 10.0

    rec_p = tmp_path / "calib.json"
    rec = CalibrationRecord(deg_per_px=0.08, sensitivity_setting=50, layout_digest=lo.digest)
    rec.save(rec_p)
    assert CalibrationRecord.load(rec_p, expected_digest=lo.digest) == rec
    assert CalibrationRecord.load(rec_p, expected_digest="mismatch") is None

    servo, reg = CameraServo(bus, act, compass, lo), load_registry()
    assert servo.set_calibration(rec) and servo.step_screen_tracking(260, 0, reg.camera) == (True, 1)
    unstuck = UnstuckSkill(act, lo)
    outs = [
        unstuck.observe_and_recover((640, 360), reg.locomotion)
        for _ in range(1 + reg.locomotion.stuck_streak_limit * 4)
    ]
    assert UnstuckOutcome.RECOVERED in outs and outs[-1] is UnstuckOutcome.ESCALATE_TELEPORT

    vis = VisionEngine(ocr_reader=lambda _f, _r: [((0, 0, 100, 30), "功能轮盘 F 交谈")])
    hud, marker = WorldHudSensor(lo), MarkerSensor(lo)
    app = ApproachSkill(
        bus=bus,
        vision=vis,
        actuators=act,
        servo=servo,
        hud_sensor=hud,
        marker_sensor=marker,
        unstuck=unstuck,
        layout=lo,
    )
    assert (
        app.run(reg.camera, reg.locomotion, expected_prompt_terms={"zh_cn": ["交谈"]})
        is ApproachOutcome.INTERACTED
    )
    assert CombatMotorSkill(bus, vis, act, hud, lo).run(reg.combat, stop_when=lambda _c, _h: True) is True


def test_input_bus_auto_hwnd_reentrant_scancode_and_cue_sensors() -> None:
    from maasp.c3 import compute_adaptive_step_ms, sense_marker_approach, sense_minimap_threat

    class _Win32Stub(_Stub):
        info: ClassVar[dict[str, Any]] = {"type": "win32", "hwnd": 0x4321}

    w32 = RecordingWin32Backend(foreground_hwnd=0x4321)
    bus = InputBus(_Win32Stub(), win32=w32)
    with bus.foreground_lease() as outer:
        with bus.foreground_lease() as inner:
            assert inner is outer and outer.ownership_valid
            assert outer.key_tap(0x10, hold_ms=1) is True
    assert ("key", 0x10, True) in w32.events and ("key", 0x10, False) in w32.events
    assert ("clear_topmost", 0x4321) in w32.events

    lo = load_c3_layout()
    act = Actuators3C(bus, lo, dry_run=False)
    assert act.tap_parry(hold_ms=1) and act.tap_dodge(hold_ms=1) and act.switch_party(1)
    assert act.combat_burst(clicks=1, click_hold_ms=1, click_gap_ms=0, parry=True, dodge=True)
    hud = WorldHudSensor(lo)
    frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    assert hud.sense_combat_cue(
        frame, lambda _f, r: [((0, 0, r[2], r[3]), "化"), ((10, 0, 20, 20), "解")]
    ) == (
        True,
        False,
    )
    assert hud.sense_combat_cue(frame, lambda _f, r: [((0, 0, r[2], r[3]), "Shift 闪避")]) == (False, True)

    mm_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    cx, cy = lo.minimap.center
    cv2.circle(mm_frame, (cx + 12, cy - 8), 8, (20, 150, 250), -1)
    threat = sense_minimap_threat(mm_frame, lo)
    assert threat.enemy_detected and threat.attack_warning and threat.enemy_dx_px > 0

    tpl = np.zeros((24, 24, 3), dtype=np.uint8)
    cv2.line(tpl, (4, 12), (20, 12), (240, 240, 240), 2)
    cv2.line(tpl, (12, 4), (12, 20), (240, 240, 240), 2)
    mk_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    cv2.circle(mk_frame, (640, 350), 22, (40, 190, 240), 4)
    mk_frame[338:362, 628:652] = tpl
    vis = VisionEngine(ocr_reader=lambda _f, _r: [((0, 0, 40, 20), "9m")])
    reading = sense_marker_approach(
        mk_frame, tpl, lo, vis, lambda _f, _r: [((0, 0, 40, 20), "9m")], min_confidence=0.6
    )
    assert reading.found and reading.in_front and reading.distance_m == 9.0
    assert 140 <= compute_adaptive_step_ms(4.0, 4.0) <= 260
    assert 160 <= compute_adaptive_step_ms(12.0, 3.0) <= 550
