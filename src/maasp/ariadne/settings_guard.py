from __future__ import annotations

import json
import time
from collections.abc import Callable, Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from pathlib import Path
from types import TracebackType
from typing import Any

from maasp.platform import (
    AnchorMode,
    Box,
    ErrorCode,
    InputBusProtocol,
    MaaSPError,
    Point,
    load_registry,
)
from maasp.vision import RoiSpec

from .router import AriadneRouter, VisionPort
from .uri import URI_MENU_SETTINGS, URI_WORLD_IDLE

DEFAULT_SETTINGS_LAYOUT_PATH = Path(__file__).with_name("settings_layout.json")


class MinimapLockMode(StrEnum):
    """Minimap orientation mode in Settings -> Other (tab 8)."""

    LOCK_DIRECTION = "lock_direction"
    LOCK_PLAYER_VIEW = "lock_player_view"
    UNKNOWN = "unknown"


class CombatControlMode(StrEnum):
    """Combat control mode in Settings -> Combat (tab 7)."""

    SIMPLIFIED = "simplified"
    CLASSIC = "classic"
    UNKNOWN = "unknown"


@dataclass(frozen=True, slots=True)
class DropdownSpec:
    """Externalized coordinates and N-locale option keywords for a Settings dropdown."""

    tab_index: int
    value_roi: RoiSpec
    dropdown_xy: Point
    dropdown_roi: RoiSpec
    option_xys: dict[str, Point]
    keywords: dict[str, dict[str, tuple[str, ...]]]


@dataclass(frozen=True, slots=True)
class SettingsLayout:
    """Loaded 9-tab circular Settings ring layout from ``settings_layout.json``."""

    reference_resolution: tuple[int, int]
    vk_esc: int
    vk_prev: int
    vk_next: int
    esc_settings_gear_xy: Point
    esc_settings_gear_anchor: AnchorMode
    home_exit_xy: Point
    home_exit_anchor: AnchorMode
    neutral_dismiss_xy: Point
    neutral_dismiss_anchor: AnchorMode
    tab_header_roi: RoiSpec
    tab_keywords: tuple[dict[str, tuple[str, ...]], ...]
    esc_menu_terms: dict[str, tuple[str, ...]]
    minimap_lock: DropdownSpec
    combat_mode: DropdownSpec

    @property
    def ring_size(self) -> int:
        return len(self.tab_keywords)


def _kw_map(raw: Mapping[str, Any]) -> dict[str, tuple[str, ...]]:
    return {str(loc): tuple(str(t) for t in terms) for loc, terms in raw.items()}


def _box(raw: Any) -> Box:
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _pt(raw: Any) -> Point:
    return (int(raw[0]), int(raw[1]))


def load_settings_layout(path: Path | None = None) -> SettingsLayout:
    """Load the externalized 9-tab circular Settings ring definition."""
    target = path if path is not None else DEFAULT_SETTINGS_LAYOUT_PATH
    data = json.loads(target.read_text(encoding="utf-8"))
    ref = data.get("reference_resolution", [1280, 720])
    vks = data["vk"]
    tabs = sorted(data["tabs"], key=lambda item: int(item["index"]))

    mm = data["minimap_lock"]
    mm_anchor = AnchorMode(str(mm.get("anchor", AnchorMode.RIGHT.value)))
    mm_spec = DropdownSpec(
        tab_index=int(mm["tab_index"]),
        value_roi=RoiSpec(box=_box(mm["value_roi"]), anchor=mm_anchor, label="minimap_lock.value"),
        dropdown_xy=_pt(mm["dropdown_xy"]),
        dropdown_roi=RoiSpec(box=_box(mm["dropdown_roi"]), anchor=mm_anchor, label="minimap_lock.dropdown"),
        option_xys={
            MinimapLockMode.LOCK_PLAYER_VIEW.value: _pt(mm["option_view_xy"]),
            MinimapLockMode.LOCK_DIRECTION.value: _pt(mm["option_north_xy"]),
        },
        keywords={k: _kw_map(v) for k, v in mm["keywords"].items()},
    )

    cm = data["combat_mode"]
    cm_anchor = AnchorMode(str(cm.get("anchor", AnchorMode.RIGHT.value)))
    cm_spec = DropdownSpec(
        tab_index=int(cm["tab_index"]),
        value_roi=RoiSpec(box=_box(cm["value_roi"]), anchor=cm_anchor, label="combat_mode.value"),
        dropdown_xy=_pt(cm["dropdown_xy"]),
        dropdown_roi=RoiSpec(box=_box(cm["dropdown_roi"]), anchor=cm_anchor, label="combat_mode.dropdown"),
        option_xys={
            CombatControlMode.CLASSIC.value: _pt(cm["option_classic_xy"]),
            CombatControlMode.SIMPLIFIED.value: _pt(cm["option_simplified_xy"]),
        },
        keywords={k: _kw_map(v) for k, v in cm["keywords"].items()},
    )

    return SettingsLayout(
        reference_resolution=(int(ref[0]), int(ref[1])),
        vk_esc=int(vks["esc"]),
        vk_prev=int(vks["prev"]),
        vk_next=int(vks["next"]),
        esc_settings_gear_xy=_pt(data["esc_settings_gear_xy"]),
        esc_settings_gear_anchor=AnchorMode(
            str(data.get("esc_settings_gear_anchor", AnchorMode.CENTER.value))
        ),
        home_exit_xy=_pt(data["home_exit_xy"]),
        home_exit_anchor=AnchorMode(str(data.get("home_exit_anchor", AnchorMode.RIGHT.value))),
        neutral_dismiss_xy=_pt(data["neutral_dismiss_xy"]),
        neutral_dismiss_anchor=AnchorMode(str(data.get("neutral_dismiss_anchor", AnchorMode.CENTER.value))),
        tab_header_roi=RoiSpec(
            box=_box(data["tab_header_roi"]),
            anchor=AnchorMode(str(data.get("tab_header_anchor", AnchorMode.LEFT.value))),
            label="settings.tab_header",
        ),
        tab_keywords=tuple(_kw_map(item["keywords"]) for item in tabs),
        esc_menu_terms=_kw_map(data.get("esc_menu_terms", {})),
        minimap_lock=mm_spec,
        combat_mode=cm_spec,
    )


def shortest_ring_step(
    current_tab: int,
    target_tab: int,
    *,
    ring_size: int | None = None,
    vk_prev: int = 0x51,
    vk_next: int = 0x45,
) -> tuple[int, int]:
    """Compute shortest modular ring navigation returning ``(vk_code, steps)`` (``<= ring_size // 2``)."""
    n = ring_size if ring_size is not None else int(load_registry().navigation.settings_tab_ring_size)
    fwd = (target_tab - current_tab) % n
    bwd = (current_tab - target_tab) % n
    if fwd <= bwd:
        return (vk_next, fwd)
    return (vk_prev, bwd)


@dataclass(frozen=True, slots=True)
class AutomationSettingsProfile:
    """Desired temporary in-game settings enforced while automation runs."""

    simplified_combat: bool = True
    minimap_lock_north: bool = True
    restore_on_exit: bool = True


@dataclass(frozen=True, slots=True)
class SettingsSnapshot:
    """Point-in-time snapshot of live SilverPalace Settings."""

    combat_mode: CombatControlMode = CombatControlMode.UNKNOWN
    minimap_lock: MinimapLockMode = MinimapLockMode.UNKNOWN
    captured_at_monotonic: float = 0.0

    def required_changes(self, profile: AutomationSettingsProfile) -> dict[str, str]:
        changes: dict[str, str] = {}
        if profile.simplified_combat and self.combat_mode != CombatControlMode.SIMPLIFIED:
            changes["combat_mode"] = CombatControlMode.SIMPLIFIED.value
        if profile.minimap_lock_north and self.minimap_lock != MinimapLockMode.LOCK_DIRECTION:
            changes["minimap_lock"] = MinimapLockMode.LOCK_DIRECTION.value
        return changes


@dataclass(frozen=True, slots=True)
class SettingsGuardResult:
    """Outcome of an ``apply()`` or ``restore()`` operation."""

    succeeded: bool
    changed_fields: tuple[str, ...] = ()
    snapshot: SettingsSnapshot | None = None
    notes: tuple[str, ...] = field(default_factory=tuple)


class SettingsGuard:
    """Context manager performing deterministic ``snapshot -> apply -> restore`` on Settings."""

    def __init__(
        self,
        vision: VisionPort,
        bus: InputBusProtocol,
        *,
        router: AriadneRouter | None = None,
        profile: AutomationSettingsProfile = AutomationSettingsProfile(),
        layout: SettingsLayout | None = None,
        dry_run: bool = False,
        sleep_fn: Callable[[float], None] = time.sleep,
        monotonic_fn: Callable[[], float] = time.monotonic,
    ) -> None:
        self._vision = vision
        self._bus = bus
        self._router = router
        self._profile = profile
        self._layout = layout if layout is not None else load_settings_layout()
        self._dry_run = dry_run
        self._sleep = sleep_fn
        self._monotonic = monotonic_fn
        self._snapshot: SettingsSnapshot | None = None
        self._modified_fields: dict[str, str] = {}

    @property
    def layout(self) -> SettingsLayout:
        return self._layout

    @property
    def last_snapshot(self) -> SettingsSnapshot | None:
        return self._snapshot

    @property
    def modified_fields(self) -> dict[str, str]:
        return dict(self._modified_fields)

    def _detect_tab_index(self, frame: Any) -> int | None:
        ctx = self._vision.bind_frame(frame)
        candidates: list[tuple[int, int]] = []
        for idx, kw_dict in enumerate(self._layout.tab_keywords):
            terms = self._vision.locales.resolve_terms(kw_dict)
            for term in terms:
                if self._vision.has_text(ctx, (term,), roi=self._layout.tab_header_roi):
                    candidates.append((len(term), idx))
        if not candidates:
            return None
        candidates.sort(reverse=True)
        return candidates[0][1]

    def _open_settings(self) -> int:
        if self._router is not None:
            self._router.goto(URI_MENU_SETTINGS)
        tab = self._detect_tab_index(self._bus.capture())
        if tab is not None:
            return tab
        gx, gy = self._layout.esc_settings_gear_xy
        for _ in range(4):
            # Only press ESC when not already on the ESC menu (otherwise ESC closes it).
            probe_ctx = self._vision.bind_frame(self._bus.capture())
            in_esc = bool(self._layout.esc_menu_terms) and self._vision.has_text(
                probe_ctx, self._layout.esc_menu_terms
            )
            if not in_esc:
                self._bus.tap_key(self._layout.vk_esc)
                self._sleep(1.1)
            self._bus.click(gx, gy, anchor=self._layout.esc_settings_gear_anchor)
            self._sleep(1.1)
            for _ in range(4):
                tab = self._detect_tab_index(self._bus.capture())
                if tab is not None:
                    return tab
                self._sleep(0.3)
        raise MaaSPError(
            ErrorCode.SETTINGS_GUARD_FAILED,
            "Failed to open Settings UI (tab header anchor not detected).",
            recoverable=True,
        )

    def _close_settings(self) -> None:
        if self._router is not None:
            self._router.goto(URI_WORLD_IDLE)
            return
        hx, hy = self._layout.home_exit_xy
        self._bus.click(hx, hy, anchor=self._layout.home_exit_anchor, allow_redline=True)
        self._sleep(1.2)

    def _navigate_to_tab(self, current_tab: int, target_tab: int) -> int:
        vk, steps = shortest_ring_step(
            current_tab,
            target_tab,
            ring_size=self._layout.ring_size,
            vk_prev=self._layout.vk_prev,
            vk_next=self._layout.vk_next,
        )
        for _ in range(steps):
            self._bus.tap_key(vk)
            self._sleep(0.35)
        for _ in range(5):
            landed = self._detect_tab_index(self._bus.capture())
            if landed == target_tab:
                return target_tab
            if landed is not None:
                fix_vk, _ = shortest_ring_step(
                    landed,
                    target_tab,
                    ring_size=self._layout.ring_size,
                    vk_prev=self._layout.vk_prev,
                    vk_next=self._layout.vk_next,
                )
                self._bus.tap_key(fix_vk)
                self._sleep(0.35)
            else:
                self._sleep(0.25)
        raise MaaSPError(
            ErrorCode.SETTINGS_GUARD_FAILED,
            f"Failed to navigate to Settings tab {target_tab}.",
            recoverable=True,
            details={"target_tab": target_tab},
        )

    def _read_dropdown_mode(self, spec: DropdownSpec) -> str | None:
        ctx = self._vision.bind_frame(self._bus.capture())
        for mode_value, kw_dict in spec.keywords.items():
            if self._vision.has_text(ctx, kw_dict, roi=spec.value_roi):
                return mode_value
        return None

    def _select_dropdown(self, spec: DropdownSpec, target_value: str) -> bool:
        tx, ty = spec.dropdown_xy
        self._bus.click(tx, ty, anchor=spec.value_roi.anchor)
        self._sleep(0.45)
        opt_xy = spec.option_xys[target_value]
        self._bus.click(opt_xy[0], opt_xy[1], anchor=spec.value_roi.anchor)
        self._sleep(0.45)
        if self._read_dropdown_mode(spec) == target_value:
            return True
        nx, ny = self._layout.neutral_dismiss_xy
        self._bus.click(nx, ny, anchor=self._layout.neutral_dismiss_anchor)
        self._sleep(0.3)
        return False

    def snapshot(self) -> SettingsSnapshot:
        """Read current live combat mode and minimap lock without modifying settings."""
        try:
            cur = self._open_settings()
            cur = self._navigate_to_tab(cur, self._layout.minimap_lock.tab_index)
            mm_raw = self._read_dropdown_mode(self._layout.minimap_lock)
            mm_mode = MinimapLockMode(mm_raw) if mm_raw else MinimapLockMode.UNKNOWN

            cur = self._navigate_to_tab(cur, self._layout.combat_mode.tab_index)
            cm_raw = self._read_dropdown_mode(self._layout.combat_mode)
            cm_mode = CombatControlMode(cm_raw) if cm_raw else CombatControlMode.UNKNOWN

            snap = SettingsSnapshot(
                combat_mode=cm_mode,
                minimap_lock=mm_mode,
                captured_at_monotonic=self._monotonic(),
            )
            self._snapshot = snap
            return snap
        finally:
            self._close_settings()

    def _apply_changes(self, changes: Mapping[str, str]) -> tuple[list[str], bool]:
        applied: list[str] = []
        all_ok = True
        try:
            cur = self._open_settings()
            if "minimap_lock" in changes:
                cur = self._navigate_to_tab(cur, self._layout.minimap_lock.tab_index)
                if self._select_dropdown(self._layout.minimap_lock, changes["minimap_lock"]):
                    applied.append("minimap_lock")
                else:
                    all_ok = False
            if "combat_mode" in changes:
                cur = self._navigate_to_tab(cur, self._layout.combat_mode.tab_index)
                if self._select_dropdown(self._layout.combat_mode, changes["combat_mode"]):
                    applied.append("combat_mode")
                else:
                    all_ok = False
        finally:
            self._close_settings()
        return applied, all_ok

    def apply(self, profile: AutomationSettingsProfile | None = None) -> SettingsGuardResult:
        """Apply ``profile`` edits and record original values for ``restore()``."""
        active = profile if profile is not None else self._profile
        snap = self._snapshot if self._snapshot is not None else self.snapshot()
        changes = snap.required_changes(active)
        if not changes:
            return SettingsGuardResult(succeeded=True, changed_fields=(), snapshot=snap)
        applied, ok = self._apply_changes(changes)
        for name in applied:
            if name not in self._modified_fields:
                orig = snap.minimap_lock.value if name == "minimap_lock" else snap.combat_mode.value
                self._modified_fields[name] = orig
        return SettingsGuardResult(succeeded=ok, changed_fields=tuple(applied), snapshot=snap)

    def restore(self) -> SettingsGuardResult:
        """Restore any settings modified by ``apply()`` back to their snapshot values."""
        if not self._profile.restore_on_exit or not self._modified_fields:
            return SettingsGuardResult(succeeded=True, changed_fields=(), snapshot=self._snapshot)
        safe = {
            k: v
            for k, v in self._modified_fields.items()
            if v not in (CombatControlMode.UNKNOWN.value, MinimapLockMode.UNKNOWN.value)
        }
        if not safe:
            self._modified_fields.clear()
            return SettingsGuardResult(succeeded=True, changed_fields=(), snapshot=self._snapshot)
        applied, ok = self._apply_changes(safe)
        for key in applied:
            self._modified_fields.pop(key, None)
        return SettingsGuardResult(succeeded=ok, changed_fields=tuple(applied), snapshot=self._snapshot)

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
