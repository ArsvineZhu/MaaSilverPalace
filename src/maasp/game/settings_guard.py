from __future__ import annotations

import re
import time
import unicodedata
from collections.abc import Callable, Sequence
from dataclasses import dataclass, field
from enum import StrEnum
from types import TracebackType
from typing import Any

import numpy as np
from maa.controller import Controller
from maa.define import OCRResult
from maa.pipeline import JOCR, JRecognitionType
from maa.tasker import Tasker

from maasp.platform.controller import capture_frame

Box = tuple[int, int, int, int]
Point = tuple[int, int]
OcrEntry = tuple[Box, str]
OcrReader = Callable[[np.ndarray, Box], list[OcrEntry]]

_VK_ESC = 0x1B  # 27
_VK_Q = 0x51  # 81 (previous settings tab)
_VK_E = 0x45  # 69 (next settings tab)


class MinimapLockMode(StrEnum):
    """Minimap orientation mode in Settings -> 其他 -> 小地图锁定."""

    LOCK_DIRECTION = "lock_direction"  # 锁定方向 (North-up fixed; required for yaw calibration)
    LOCK_PLAYER_VIEW = "lock_player_view"  # 锁定玩家视角 (rotates with player camera)
    UNKNOWN = "unknown"


class CombatControlMode(StrEnum):
    """Combat control mode in Settings -> 战斗 -> 操作模式."""

    SIMPLIFIED = "simplified"  # 简化模式 (preset combo + auto-assist + slow-mo cues)
    CLASSIC = "classic"  # 经典模式 (manual inputs, 100% base damage)
    UNKNOWN = "unknown"


@dataclass(frozen=True)
class SettingsGuardLayout:
    """Verified 1280x720 Settings UI layout and ROIs for SilverPalace (zh_cn & en_us).

    9-tab circular ring (Q = prev, E = next):
      0: 图像  1: 声音  2: 控制  3: 键鼠  4: 控制器  5: 语言  6: 账户  7: 战斗  8: 其他
    """

    esc_settings_gear_xy: Point = (1038, 216)
    home_exit_xy: Point = (1179, 42)
    neutral_dismiss_xy: Point = (500, 144)

    world_hud_roi: Box = (1100, 650, 180, 70)
    esc_anchor_roi: Box = (980, 420, 130, 50)
    tab_header_roi: Box = (50, 15, 160, 60)

    # Tab 8 (其他) — Q x 1 from Tab 0 (图像), top row, zero scrolling needed
    minimap_value_roi: Box = (980, 118, 210, 48)
    minimap_dropdown_xy: Point = (1115, 144)
    minimap_dropdown_roi: Box = (960, 175, 270, 115)
    minimap_option_view_xy: Point = (1100, 202)
    minimap_option_north_xy: Point = (1100, 251)

    # Tab 7 (战斗) — Q x 2 from Tab 0 (图像), page 0, zero scrolling needed
    combat_mode_value_roi: Box = (980, 338, 210, 48)
    combat_mode_dropdown_xy: Point = (1115, 362)
    combat_mode_dropdown_roi: Box = (960, 395, 270, 115)
    combat_mode_option_classic_xy: Point = (1100, 420)
    combat_mode_option_simplified_xy: Point = (1100, 470)

    assist_parry_value_roi: Box = (1030, 404, 110, 44)
    assist_attack_value_roi: Box = (1030, 469, 110, 44)
    auto_execute_value_roi: Box = (1030, 534, 110, 44)
    auto_ultimate_value_roi: Box = (1030, 599, 110, 44)

    # Tab 2 (控制) — E x 2 from Tab 0 (图像), page 0, zero scrolling needed
    cam_h_sens_roi: Box = (910, 124, 75, 40)
    cam_v_sens_roi: Box = (910, 190, 75, 40)
    cam_move_corr_roi: Box = (1030, 380, 110, 44)

    # Normalized tab ring metadata (index -> canonical aliases)
    tab_aliases: tuple[tuple[str, ...], ...] = (
        ("图像", "graphics", "video"),
        ("声音", "audio", "sound"),
        ("控制", "control", "controls"),
        ("键鼠", "keyboard", "keybind"),
        ("控制器", "controller", "gamepad"),
        ("语言", "language"),
        ("账户", "account"),
        ("战斗", "combat", "battle"),
        ("其他", "other", "misc"),
    )


DEFAULT_SETTINGS_LAYOUT = SettingsGuardLayout()

TAB_GRAPHICS = 0
TAB_CONTROL = 2
TAB_COMBAT = 7
TAB_OTHER = 8


@dataclass(frozen=True)
class AutomationSettingsProfile:
    """Desired temporary in-game settings while 3D automation / combat runs."""

    simplified_combat: bool = True
    minimap_lock_north: bool = True
    restore_on_exit: bool = True

    def desired_combat_mode(self) -> CombatControlMode | None:
        return CombatControlMode.SIMPLIFIED if self.simplified_combat else None

    def desired_minimap_lock(self) -> MinimapLockMode | None:
        return MinimapLockMode.LOCK_DIRECTION if self.minimap_lock_north else None


@dataclass(frozen=True)
class SettingsSnapshot:
    """Point-in-time snapshot of the user's live SilverPalace settings."""

    combat_mode: CombatControlMode = CombatControlMode.UNKNOWN
    minimap_lock: MinimapLockMode = MinimapLockMode.UNKNOWN
    assist_parry: bool | None = None
    assist_attack: bool | None = None
    auto_execute: bool | None = None
    auto_ultimate: bool | None = None
    camera_h_sensitivity: int | None = None
    camera_v_sensitivity: int | None = None
    camera_move_correction: bool | None = None
    captured_at_monotonic: float = 0.0

    def required_changes(self, profile: AutomationSettingsProfile) -> dict[str, str]:
        """Compute mapping of field_name -> target_enum_value needed to satisfy ``profile``."""
        changes: dict[str, str] = {}
        target_combat = profile.desired_combat_mode()
        if target_combat is not None and self.combat_mode != target_combat:
            changes["combat_mode"] = target_combat.value
        target_minimap = profile.desired_minimap_lock()
        if target_minimap is not None and self.minimap_lock != target_minimap:
            changes["minimap_lock"] = target_minimap.value
        return changes

    def to_dict(self) -> dict[str, Any]:
        return {
            "combat_mode": self.combat_mode.value,
            "minimap_lock": self.minimap_lock.value,
            "assist_parry": self.assist_parry,
            "assist_attack": self.assist_attack,
            "auto_execute": self.auto_execute,
            "auto_ultimate": self.auto_ultimate,
            "camera_h_sensitivity": self.camera_h_sensitivity,
            "camera_v_sensitivity": self.camera_v_sensitivity,
            "camera_move_correction": self.camera_move_correction,
        }


@dataclass(frozen=True)
class SettingsGuardResult:
    """Result summary for apply() or restore() operations."""

    succeeded: bool
    changed_fields: tuple[str, ...] = ()
    snapshot: SettingsSnapshot | None = None
    dry_run: bool = False
    notes: tuple[str, ...] = field(default_factory=tuple)


# ---------------------------------------------------------------------------
# Bilingual OCR text normalization and pure parsers
# ---------------------------------------------------------------------------


def normalize_ocr_text(text: str) -> str:
    """NFKD-normalize, strip combining marks & whitespace, and lowercase OCR text."""
    decomposed = unicodedata.normalize("NFKD", text)
    stripped = "".join(ch for ch in decomposed if not unicodedata.combining(ch))
    return re.sub(r"\s+", "", stripped).lower()


def parse_combat_mode_text(text: str) -> CombatControlMode:
    """Parse OCR text from Tab 7 (战斗) 操作模式 value ROI."""
    norm = normalize_ocr_text(text)
    if any(tok in norm for tok in ("简化模式", "简化", "simplified", "simple")):
        return CombatControlMode.SIMPLIFIED
    if any(tok in norm for tok in ("经典模式", "经典", "classic", "standard")):
        return CombatControlMode.CLASSIC
    return CombatControlMode.UNKNOWN


def parse_minimap_lock_text(text: str) -> MinimapLockMode:
    """Parse OCR text from Tab 8 (其他) 小地图锁定 value ROI."""
    norm = normalize_ocr_text(text)
    if any(tok in norm for tok in ("锁定方向", "固定方向", "lockdirection", "northup", "fixed")):
        return MinimapLockMode.LOCK_DIRECTION
    if any(
        tok in norm for tok in ("锁定玩家视角", "锁定角色朝向", "玩家视角", "角色朝向", "lockview", "rotate")
    ):
        return MinimapLockMode.LOCK_PLAYER_VIEW
    return MinimapLockMode.UNKNOWN


def parse_toggle_text(text: str) -> bool | None:
    """Parse localized ON/OFF setting text ('开'/'关', 'on'/'off')."""
    norm = normalize_ocr_text(text)
    if not norm:
        return None
    if norm in ("开", "开启", "on", "enabled", "true"):
        return True
    if norm in ("关", "关闭", "off", "disabled", "false"):
        return False
    if "开" in norm and "关" not in norm:
        return True
    if "关" in norm and "开" not in norm:
        return False
    return None


def parse_int_text(text: str) -> int | None:
    """Extract the first integer from an OCR sensitivity value."""
    match = re.search(r"\d+", normalize_ocr_text(text))
    return int(match.group(0)) if match else None


def detect_settings_tab_index(
    header_texts: Sequence[str],
    layout: SettingsGuardLayout = DEFAULT_SETTINGS_LAYOUT,
) -> int | None:
    """Identify the active Settings tab index (0..8) from top-left header OCR texts."""
    joined = normalize_ocr_text("".join(header_texts))
    if not joined:
        return None
    # Match longest alias first so '控制器' beats '控制'
    candidates: list[tuple[int, int]] = []
    for idx, aliases in enumerate(layout.tab_aliases):
        for alias in aliases:
            a_norm = normalize_ocr_text(alias)
            if a_norm and a_norm in joined:
                candidates.append((len(a_norm), idx))
    if not candidates:
        return None
    candidates.sort(reverse=True)
    return candidates[0][1]


def _box_center(box: Box) -> Point:
    return (box[0] + box[2] // 2, box[1] + box[3] // 2)


def _in_roi(box: Box, roi: Box) -> bool:
    cx, cy = _box_center(box)
    rx, ry, rw, rh = roi
    return rx <= cx <= rx + rw and ry <= cy <= ry + rh


def _roi_joined_text(entries: Sequence[OcrEntry], roi: Box) -> str:
    return " ".join(text for box, text in entries if _in_roi(box, roi))


def parse_combat_tab_entries(
    entries: Sequence[OcrEntry],
    layout: SettingsGuardLayout = DEFAULT_SETTINGS_LAYOUT,
) -> dict[str, Any]:
    """Parse Tab 7 (战斗) page-0 OCR entries into structured combat settings."""
    return {
        "combat_mode": parse_combat_mode_text(_roi_joined_text(entries, layout.combat_mode_value_roi)),
        "assist_parry": parse_toggle_text(_roi_joined_text(entries, layout.assist_parry_value_roi)),
        "assist_attack": parse_toggle_text(_roi_joined_text(entries, layout.assist_attack_value_roi)),
        "auto_execute": parse_toggle_text(_roi_joined_text(entries, layout.auto_execute_value_roi)),
        "auto_ultimate": parse_toggle_text(_roi_joined_text(entries, layout.auto_ultimate_value_roi)),
    }


def parse_other_tab_entries(
    entries: Sequence[OcrEntry],
    layout: SettingsGuardLayout = DEFAULT_SETTINGS_LAYOUT,
) -> MinimapLockMode:
    """Parse Tab 8 (其他) page-0 OCR entries into MinimapLockMode."""
    return parse_minimap_lock_text(_roi_joined_text(entries, layout.minimap_value_roi))


def parse_control_tab_entries(
    entries: Sequence[OcrEntry],
    layout: SettingsGuardLayout = DEFAULT_SETTINGS_LAYOUT,
) -> dict[str, Any]:
    """Parse Tab 2 (控制) page-0 OCR entries into camera sensitivity & correction fields."""
    return {
        "camera_h_sensitivity": parse_int_text(_roi_joined_text(entries, layout.cam_h_sens_roi)),
        "camera_v_sensitivity": parse_int_text(_roi_joined_text(entries, layout.cam_v_sens_roi)),
        "camera_move_correction": parse_toggle_text(_roi_joined_text(entries, layout.cam_move_corr_roi)),
    }


def make_tasker_ocr_fn(tasker: Tasker) -> OcrReader:
    """Wrap a MaaFramework Tasker as a ROI OCR reader compatible with SettingsGuard."""

    def _read(frame_bgr: np.ndarray, roi: Box) -> list[OcrEntry]:
        job = tasker.post_recognition(
            JRecognitionType.OCR,
            JOCR(roi=roi),
            frame_bgr,
        ).wait()
        detail = job.get()
        if not detail or not detail.nodes or detail.nodes[0].recognition is None:
            return []
        out: list[OcrEntry] = []
        for item in detail.nodes[0].recognition.all_results:
            if isinstance(item, OCRResult):
                bx, by, bw, bh = item.box
                out.append(((int(bx), int(by), int(bw), int(bh)), str(item.text)))
        return out

    return _read


# ---------------------------------------------------------------------------
# MaaZZZ-style SettingsGuard (Snapshot -> Apply -> Deterministic Restore)
# ---------------------------------------------------------------------------


class SettingsGuard:
    """Snapshot, temporarily enforce automation-safe settings, and restore on exit.

    Operates exclusively through non-intrusive ``SendMessageWithCursorPos``
    (ESC -> Settings gear -> Q/E cyclic tab navigation -> Home icon exit),
    requiring zero foreground focus stealing (no ``Seize``).
    """

    def __init__(
        self,
        controller: Controller,
        *,
        ocr_fn: OcrReader | None = None,
        tasker: Tasker | None = None,
        profile: AutomationSettingsProfile = AutomationSettingsProfile(),
        layout: SettingsGuardLayout = DEFAULT_SETTINGS_LAYOUT,
        dry_run: bool = False,
        sleep_fn: Callable[[float], None] = time.sleep,
    ) -> None:
        if ocr_fn is None and tasker is not None:
            ocr_fn = make_tasker_ocr_fn(tasker)
        if ocr_fn is None and not dry_run:
            raise ValueError("SettingsGuard requires either ocr_fn or tasker when dry_run=False.")

        self._controller = controller
        self._ocr_fn = ocr_fn
        self._profile = profile
        self._layout = layout
        self._dry_run = dry_run
        self._sleep = sleep_fn

        self._snapshot: SettingsSnapshot | None = None
        self._modified_fields: dict[str, str] = {}

    @property
    def profile(self) -> AutomationSettingsProfile:
        return self._profile

    @property
    def layout(self) -> SettingsGuardLayout:
        return self._layout

    @property
    def last_snapshot(self) -> SettingsSnapshot | None:
        return self._snapshot

    @property
    def modified_fields(self) -> dict[str, str]:
        """Mapping of field_name -> original value modified by apply() and pending restore()."""
        return dict(self._modified_fields)

    def _ocr_roi(self, frame: np.ndarray, roi: Box) -> list[OcrEntry]:
        if self._ocr_fn is None:
            return []
        return self._ocr_fn(frame, roi)

    def _is_in_world_idle(self, frame: np.ndarray) -> bool:
        entries = self._ocr_roi(frame, self._layout.world_hud_roi)
        joined = normalize_ocr_text(" ".join(t for _, t in entries))
        return any(tok in joined for tok in ("功能轮盘", "tab", "wheel"))

    def _is_in_esc_menu(self, frame: np.ndarray) -> bool:
        entries = self._ocr_roi(frame, self._layout.esc_anchor_roi)
        joined = normalize_ocr_text(" ".join(t for _, t in entries))
        return any(tok in joined for tok in ("脱离卡死", "unstuck"))

    def _current_settings_tab(self, frame: np.ndarray) -> int | None:
        entries = self._ocr_roi(frame, self._layout.tab_header_roi)
        return detect_settings_tab_index([t for _, t in entries], self._layout)

    def _open_settings(self) -> int:
        """Open /menu/settings from /world/idle or /menu/root and return active tab index."""
        frame = capture_frame(self._controller)
        tab = self._current_settings_tab(frame)
        if tab is not None:
            return tab

        if not self._is_in_esc_menu(frame):
            self._controller.post_click_key(_VK_ESC).wait()
            self._sleep(1.5)

        gx, gy = self._layout.esc_settings_gear_xy
        self._controller.post_click(gx, gy).wait()
        self._sleep(1.4)

        for _ in range(3):
            frame = capture_frame(self._controller)
            tab = self._current_settings_tab(frame)
            if tab is not None:
                return tab
            self._sleep(0.5)
        raise RuntimeError("Failed to open /menu/settings (tab header OCR anchor not detected).")

    def _close_to_world_idle(self) -> bool:
        """Return deterministically from /menu/settings to /world/idle via universal Home icon."""
        hx, hy = self._layout.home_exit_xy
        self._controller.post_click(hx, hy).wait()
        self._sleep(1.4)
        frame = capture_frame(self._controller)
        if self._is_in_world_idle(frame):
            return True
        # Fallback: ESC unwinding up to 2 steps (never blindly spam ESC once in world)
        for _ in range(2):
            self._controller.post_click_key(_VK_ESC).wait()
            self._sleep(1.2)
            frame = capture_frame(self._controller)
            if self._is_in_world_idle(frame):
                return True
        return False

    def _navigate_to_tab(self, current_tab: int, target_tab: int) -> int:
        """Navigate along the 9-tab cyclic bar using shortest Q/E step count."""
        n_tabs = len(self._layout.tab_aliases)
        fwd = (target_tab - current_tab) % n_tabs
        bwd = (current_tab - target_tab) % n_tabs
        vk = _VK_E if fwd <= bwd else _VK_Q
        steps = min(fwd, bwd)

        for _ in range(steps):
            self._controller.post_click_key(vk).wait()
            self._sleep(0.65)

        # Verify landed tab and correct up to 2 steps if a keypress was dropped
        for _ in range(3):
            frame = capture_frame(self._controller)
            landed = self._current_settings_tab(frame)
            if landed == target_tab:
                return target_tab
            if landed is not None:
                f2 = (target_tab - landed) % n_tabs
                b2 = (landed - target_tab) % n_tabs
                self._controller.post_click_key(_VK_E if f2 <= b2 else _VK_Q).wait()
            self._sleep(0.65)

        raise RuntimeError(f"Failed to navigate to Settings tab {target_tab}.")

    def _select_dropdown_option(
        self,
        *,
        trigger_xy: Point,
        dropdown_roi: Box,
        fallback_xy: Point,
        expected_matcher: Callable[[str], bool],
        value_roi: Box,
    ) -> bool:
        """Open a dropdown, click the matching option (OCR box or fallback), and verify."""
        tx, ty = trigger_xy
        self._controller.post_click(tx, ty).wait()
        self._sleep(0.45)

        frame = capture_frame(self._controller)
        entries = self._ocr_roi(frame, dropdown_roi)
        target_xy = fallback_xy
        for box, text in entries:
            if expected_matcher(text):
                target_xy = _box_center(box)
                break

        self._controller.post_click(target_xy[0], target_xy[1]).wait()
        self._sleep(0.45)

        # Verify updated value in the closed row ROI
        verify_frame = capture_frame(self._controller)
        val_entries = self._ocr_roi(verify_frame, value_roi)
        joined = " ".join(t for _, t in val_entries)
        if expected_matcher(joined):
            return True

        # Dismiss any stray open dropdown before reporting failure
        nx, ny = self._layout.neutral_dismiss_xy
        self._controller.post_click(nx, ny).wait()
        self._sleep(0.3)
        return False

    def snapshot(self, *, include_control_tab: bool = False) -> SettingsSnapshot:
        """Read the user's current live settings without modifying anything, then return to /world/idle."""
        if self._dry_run and self._ocr_fn is None:
            snap = SettingsSnapshot(
                combat_mode=CombatControlMode.SIMPLIFIED,
                minimap_lock=MinimapLockMode.LOCK_DIRECTION,
                captured_at_monotonic=time.monotonic(),
            )
            self._snapshot = snap
            return snap

        try:
            cur_tab = self._open_settings()

            # Tab 8 (其他) is 1 Q-step from Tab 0 (图像)
            cur_tab = self._navigate_to_tab(cur_tab, TAB_OTHER)
            frame_other = capture_frame(self._controller)
            other_entries = self._ocr_roi(frame_other, self._layout.minimap_value_roi)
            minimap_lock = parse_other_tab_entries(other_entries, self._layout)

            # Tab 7 (战斗) is 1 Q-step from Tab 8 (其他)
            cur_tab = self._navigate_to_tab(cur_tab, TAB_COMBAT)
            frame_combat = capture_frame(self._controller)
            combat_roi: Box = (960, 330, 240, 320)
            combat_entries = self._ocr_roi(frame_combat, combat_roi)
            combat_data = parse_combat_tab_entries(combat_entries, self._layout)

            ctrl_data: dict[str, Any] = {
                "camera_h_sensitivity": None,
                "camera_v_sensitivity": None,
                "camera_move_correction": None,
            }
            if include_control_tab:
                cur_tab = self._navigate_to_tab(cur_tab, TAB_CONTROL)
                frame_ctrl = capture_frame(self._controller)
                ctrl_entries = self._ocr_roi(frame_ctrl, (900, 110, 280, 330))
                ctrl_data = parse_control_tab_entries(ctrl_entries, self._layout)

            snap = SettingsSnapshot(
                combat_mode=combat_data["combat_mode"],
                minimap_lock=minimap_lock,
                assist_parry=combat_data["assist_parry"],
                assist_attack=combat_data["assist_attack"],
                auto_execute=combat_data["auto_execute"],
                auto_ultimate=combat_data["auto_ultimate"],
                camera_h_sensitivity=ctrl_data["camera_h_sensitivity"],
                camera_v_sensitivity=ctrl_data["camera_v_sensitivity"],
                camera_move_correction=ctrl_data["camera_move_correction"],
                captured_at_monotonic=time.monotonic(),
            )
            self._snapshot = snap
            return snap
        finally:
            self._close_to_world_idle()

    def _apply_field_values(self, desired: dict[str, str]) -> tuple[list[str], bool]:
        """Navigate to required tabs and apply each field -> enum_value mapping."""
        applied: list[str] = []
        all_ok = True
        try:
            cur_tab = self._open_settings()
            if "minimap_lock" in desired:
                target_mode = MinimapLockMode(desired["minimap_lock"])
                cur_tab = self._navigate_to_tab(cur_tab, TAB_OTHER)
                fallback_xy = (
                    self._layout.minimap_option_north_xy
                    if target_mode == MinimapLockMode.LOCK_DIRECTION
                    else self._layout.minimap_option_view_xy
                )
                ok = self._select_dropdown_option(
                    trigger_xy=self._layout.minimap_dropdown_xy,
                    dropdown_roi=self._layout.minimap_dropdown_roi,
                    fallback_xy=fallback_xy,
                    expected_matcher=lambda t, m=target_mode: parse_minimap_lock_text(t) == m,
                    value_roi=self._layout.minimap_value_roi,
                )
                if ok:
                    applied.append("minimap_lock")
                else:
                    all_ok = False

            if "combat_mode" in desired:
                target_combat = CombatControlMode(desired["combat_mode"])
                cur_tab = self._navigate_to_tab(cur_tab, TAB_COMBAT)
                fallback_xy = (
                    self._layout.combat_mode_option_simplified_xy
                    if target_combat == CombatControlMode.SIMPLIFIED
                    else self._layout.combat_mode_option_classic_xy
                )
                ok = self._select_dropdown_option(
                    trigger_xy=self._layout.combat_mode_dropdown_xy,
                    dropdown_roi=self._layout.combat_mode_dropdown_roi,
                    fallback_xy=fallback_xy,
                    expected_matcher=lambda t, m=target_combat: parse_combat_mode_text(t) == m,
                    value_roi=self._layout.combat_mode_value_roi,
                )
                if ok:
                    applied.append("combat_mode")
                else:
                    all_ok = False
        finally:
            self._close_to_world_idle()
        return applied, all_ok

    def apply(self, profile: AutomationSettingsProfile | None = None) -> SettingsGuardResult:
        """Ensure automation-safe settings match ``profile``, recording diffs for restore()."""
        active_profile = profile or self._profile
        snap = self._snapshot if self._snapshot is not None else self.snapshot()
        changes = snap.required_changes(active_profile)

        if not changes:
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=(),
                snapshot=snap,
                dry_run=self._dry_run,
                notes=("Settings already match target automation profile; no edits needed.",),
            )

        if self._dry_run:
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=tuple(changes),
                snapshot=snap,
                dry_run=True,
                notes=(f"Dry-run: would update {changes}.",),
            )

        applied, all_ok = self._apply_field_values(changes)
        for field_name in applied:
            if field_name == "combat_mode" and field_name not in self._modified_fields:
                self._modified_fields[field_name] = snap.combat_mode.value
            elif field_name == "minimap_lock" and field_name not in self._modified_fields:
                self._modified_fields[field_name] = snap.minimap_lock.value

        return SettingsGuardResult(
            succeeded=all_ok,
            changed_fields=tuple(applied),
            snapshot=snap,
            dry_run=False,
            notes=(f"Applied fields: {applied}",),
        )

    def restore(self) -> SettingsGuardResult:
        """Restore any settings previously modified by apply() back to the original snapshot."""
        if not self._profile.restore_on_exit:
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=(),
                snapshot=self._snapshot,
                dry_run=self._dry_run,
                notes=("restore_on_exit=False; skipped restore.",),
            )
        if not self._modified_fields:
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=(),
                snapshot=self._snapshot,
                dry_run=self._dry_run,
                notes=("No modified settings to restore.",),
            )

        to_restore = {
            k: v
            for k, v in self._modified_fields.items()
            if v not in (CombatControlMode.UNKNOWN.value, MinimapLockMode.UNKNOWN.value)
        }
        if not to_restore:
            self._modified_fields.clear()
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=(),
                snapshot=self._snapshot,
                dry_run=self._dry_run,
                notes=("Original setting value was unknown; nothing safe to restore.",),
            )

        if self._dry_run:
            restored_keys = tuple(to_restore)
            self._modified_fields.clear()
            return SettingsGuardResult(
                succeeded=True,
                changed_fields=restored_keys,
                snapshot=self._snapshot,
                dry_run=True,
                notes=(f"Dry-run: would restore {to_restore}.",),
            )

        applied, all_ok = self._apply_field_values(to_restore)
        for key in applied:
            self._modified_fields.pop(key, None)
        return SettingsGuardResult(
            succeeded=all_ok,
            changed_fields=tuple(applied),
            snapshot=self._snapshot,
            dry_run=False,
            notes=(f"Restored fields: {applied}",),
        )

    def __enter__(self) -> SettingsGuard:
        self.snapshot()
        self.apply()
        return self

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc_val: BaseException | None,
        exc_tb: TracebackType | None,
    ) -> None:
        self.restore()
