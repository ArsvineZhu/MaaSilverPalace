"""Declarative 3C HUD/minimap/keymap layout loader and validator (Layer 1)."""

from __future__ import annotations

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from maasp.platform import AnchorMode, Box, MouseButton, Point
from maasp.vision import RoiSpec

DEFAULT_LAYOUT_PATH = Path(__file__).with_name("c3_layout.json")


def _as_mouse_button(raw: Any, name: str) -> MouseButton:
    if raw == "left":
        return "left"
    if raw == "right":
        return "right"
    if raw == "middle":
        return "middle"
    raise ValueError(f"Invalid mouse button for {name}: {raw!r}")


@dataclass(frozen=True, slots=True)
class KeymapLayout:
    """Verified SilverPalace PC virtual key codes and mouse buttons."""

    forward: int
    backward: int
    left: int
    right: int
    walk_toggle: int
    sprint: int
    jump: int
    skill: int
    ult: int
    interact: int
    quest_track: int
    mount: int
    unlock_cursor: int
    party: tuple[int, int, int, int]
    attack_button: MouseButton
    parry_button: MouseButton
    lock_on_button: MouseButton


@dataclass(frozen=True, slots=True)
class FrustumLayout:
    """Minimap camera-frustum template and brightness-mask parameters."""

    half_angle_deg: float
    inner_radius_px: float
    outer_depth_px: float
    arrow_mask_radius_px: float
    white_luma_min: int
    white_chroma_max: int


@dataclass(frozen=True, slots=True)
class MinimapLayout:
    """Reference geometry for the top-left minimap compass."""

    center: Point
    crop_radius: int
    mask_rect: Box
    anchor: AnchorMode
    frustum: FrustumLayout

    @property
    def mask_roi(self) -> RoiSpec:
        return RoiSpec(box=self.mask_rect, anchor=self.anchor)


@dataclass(frozen=True, slots=True)
class HudRoiSpec:
    """Reference ROI box, anchor mode, and open N-locale term tables."""

    box: Box
    anchor: AnchorMode
    terms: dict[str, tuple[str, ...]]
    ignore_x_gte_ref: int | None = None
    parry_terms: dict[str, tuple[str, ...]] | None = None
    dodge_terms: dict[str, tuple[str, ...]] | None = None

    @property
    def roi_spec(self) -> RoiSpec:
        return RoiSpec(box=self.box, anchor=self.anchor)


@dataclass(frozen=True, slots=True)
class TimingLayout:
    """Default pulse and settle timings loaded from layout metadata."""

    interact_hold_ms: int
    party_switch_hold_ms: int
    skill_hold_ms: int
    ult_hold_ms: int
    parry_hold_ms: int
    dodge_hold_ms: int
    lock_on_hold_ms: int
    vault_jump_delay_ms: int
    vault_jump_hold_ms: int
    unstuck_back_ms: int
    calibration_settle_s: float
    turn_settle_s: float
    approach_poll_s: float
    combat_poll_s: float


@dataclass(frozen=True, slots=True)
class C3Layout:
    """Immutable validated container for all Layer 1 3C layout metadata."""

    reference_width: int
    reference_height: int
    keymap: KeymapLayout
    minimap: MinimapLayout
    world_wheel: HudRoiSpec
    stamina_counter: HudRoiSpec
    center_interact: HudRoiSpec
    combat_status: HudRoiSpec
    combat_banner: HudRoiSpec
    center_combat_cue: HudRoiSpec
    timing: TimingLayout
    digest: str


def _as_box(raw: Any, name: str) -> Box:
    if not isinstance(raw, list) or len(raw) != 4 or not all(isinstance(v, int) for v in raw):
        raise ValueError(f"Expected 4-int box for {name}, got {raw!r}")
    return (raw[0], raw[1], raw[2], raw[3])


def _as_point(raw: Any, name: str) -> Point:
    if not isinstance(raw, list) or len(raw) != 2 or not all(isinstance(v, int) for v in raw):
        raise ValueError(f"Expected 2-int point for {name}, got {raw!r}")
    return (raw[0], raw[1])


def _as_terms(raw: Any, name: str) -> dict[str, tuple[str, ...]]:
    if raw is None:
        return {}
    if not isinstance(raw, dict):
        raise ValueError(f"Expected locale->list[str] mapping for {name}, got {raw!r}")
    parsed: dict[str, tuple[str, ...]] = {}
    for loc, items in raw.items():
        if not isinstance(items, list) or not all(isinstance(v, str) for v in items):
            raise ValueError(f"Expected list[str] for {name}.{loc}")
        parsed[str(loc)] = tuple(items)
    return parsed


def _parse_roi(raw: dict[str, Any], key: str) -> HudRoiSpec:
    spec = raw.get(key)
    if not isinstance(spec, dict):
        raise ValueError(f"Missing hud_rois.{key} mapping")
    ignore_x = spec.get("ignore_x_gte_ref")
    if ignore_x is not None and not isinstance(ignore_x, int):
        raise ValueError(f"hud_rois.{key}.ignore_x_gte_ref must be int or null")
    return HudRoiSpec(
        box=_as_box(spec.get("box"), f"hud_rois.{key}.box"),
        anchor=AnchorMode(str(spec["anchor"]).lower()),
        terms=_as_terms(spec.get("terms"), f"hud_rois.{key}.terms"),
        ignore_x_gte_ref=ignore_x,
        parry_terms=_as_terms(spec.get("parry_terms"), f"hud_rois.{key}.parry_terms"),
        dodge_terms=_as_terms(spec.get("dodge_terms"), f"hud_rois.{key}.dodge_terms"),
    )


def load_c3_layout(path: Path | None = None) -> C3Layout:
    """Load, validate, and fingerprint the declarative 3C layout JSON."""
    raw_bytes = (DEFAULT_LAYOUT_PATH if path is None else path).read_bytes()
    digest = hashlib.sha256(raw_bytes).hexdigest()[:16]
    data: dict[str, Any] = json.loads(raw_bytes.decode("utf-8"))

    ref_w, ref_h = _as_point(data.get("reference_resolution"), "reference_resolution")
    km = data["keymap"]
    party = km["party"]
    if not isinstance(party, list) or len(party) != 4:
        raise ValueError("keymap.party must contain exactly 4 virtual key codes")

    keymap = KeymapLayout(
        forward=int(km["forward"]),
        backward=int(km["backward"]),
        left=int(km["left"]),
        right=int(km["right"]),
        walk_toggle=int(km["walk_toggle"]),
        sprint=int(km["sprint"]),
        jump=int(km["jump"]),
        skill=int(km["skill"]),
        ult=int(km["ult"]),
        interact=int(km["interact"]),
        quest_track=int(km["quest_track"]),
        mount=int(km["mount"]),
        unlock_cursor=int(km["unlock_cursor"]),
        party=(int(party[0]), int(party[1]), int(party[2]), int(party[3])),
        attack_button=_as_mouse_button(km["attack_button"], "keymap.attack_button"),
        parry_button=_as_mouse_button(km["parry_button"], "keymap.parry_button"),
        lock_on_button=_as_mouse_button(km["lock_on_button"], "keymap.lock_on_button"),
    )
    mm = data["minimap"]
    fr = mm["frustum"]
    minimap = MinimapLayout(
        center=_as_point(mm["center"], "minimap.center"),
        crop_radius=int(mm["crop_radius"]),
        mask_rect=_as_box(mm["mask_rect"], "minimap.mask_rect"),
        anchor=AnchorMode(str(mm["anchor"]).lower()),
        frustum=FrustumLayout(
            half_angle_deg=float(fr["half_angle_deg"]),
            inner_radius_px=float(fr["inner_radius_px"]),
            outer_depth_px=float(fr["outer_depth_px"]),
            arrow_mask_radius_px=float(fr["arrow_mask_radius_px"]),
            white_luma_min=int(fr["white_luma_min"]),
            white_chroma_max=int(fr["white_chroma_max"]),
        ),
    )
    rois = data["hud_rois"]
    tm = data["timing"]
    timing = TimingLayout(
        interact_hold_ms=int(tm["interact_hold_ms"]),
        party_switch_hold_ms=int(tm["party_switch_hold_ms"]),
        skill_hold_ms=int(tm["skill_hold_ms"]),
        ult_hold_ms=int(tm["ult_hold_ms"]),
        parry_hold_ms=int(tm["parry_hold_ms"]),
        dodge_hold_ms=int(tm["dodge_hold_ms"]),
        lock_on_hold_ms=int(tm["lock_on_hold_ms"]),
        vault_jump_delay_ms=int(tm["vault_jump_delay_ms"]),
        vault_jump_hold_ms=int(tm["vault_jump_hold_ms"]),
        unstuck_back_ms=int(tm["unstuck_back_ms"]),
        calibration_settle_s=float(tm["calibration_settle_s"]),
        turn_settle_s=float(tm["turn_settle_s"]),
        approach_poll_s=float(tm["approach_poll_s"]),
        combat_poll_s=float(tm["combat_poll_s"]),
    )
    return C3Layout(
        reference_width=ref_w,
        reference_height=ref_h,
        keymap=keymap,
        minimap=minimap,
        world_wheel=_parse_roi(rois, "world_wheel"),
        stamina_counter=_parse_roi(rois, "stamina_counter"),
        center_interact=_parse_roi(rois, "center_interact"),
        combat_status=_parse_roi(rois, "combat_status"),
        combat_banner=_parse_roi(rois, "combat_banner"),
        center_combat_cue=_parse_roi(rois, "center_combat_cue"),
        timing=timing,
        digest=digest,
    )
