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
class HsvBandLayout:
    """HSV band and minimum pixel threshold for minimap radar classification."""

    s_min: int
    v_min: int
    min_pixels: int
    h_min: int | None = None
    h_max: int | None = None
    h_low_max: int | None = None
    h_high_min: int | None = None


@dataclass(frozen=True, slots=True)
class RadarLayout:
    """Calibrated circular combat-minimap radar geometry and telegraph bands."""

    inner_exclude_radius_px: float
    rim_inner_radius_px: float
    rim_outer_radius_px: float
    melee_radius_px: float
    parry_orange: HsvBandLayout
    dodge_red: HsvBandLayout
    calm_yellow: HsvBandLayout
    rim_arc_gold: HsvBandLayout


@dataclass(frozen=True, slots=True)
class QteIconsLayout:
    """Language-independent bottom-center QTE icon templates and ROI settings."""

    roi_box: Box
    anchor: AnchorMode
    parry_template: str
    dodge_template: str
    parry_threshold: float
    dodge_threshold: float
    parry_pre_alert_threshold: float
    dodge_pre_alert_threshold: float
    cooldown_ms: int

    @property
    def roi_spec(self) -> RoiSpec:
        return RoiSpec(box=self.roi_box, anchor=self.anchor)


@dataclass(frozen=True, slots=True)
class MinimapLayout:
    """Reference geometry for the top-left minimap compass and combat radar."""

    center: Point
    crop_radius: int
    mask_rect: Box
    anchor: AnchorMode
    frustum: FrustumLayout
    radar: RadarLayout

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
    qte_icons: QteIconsLayout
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


def _parse_hsv_band(raw: dict[str, Any], name: str) -> HsvBandLayout:
    if not isinstance(raw, dict):
        raise ValueError(f"Expected mapping for {name}")
    return HsvBandLayout(
        s_min=int(raw["s_min"]),
        v_min=int(raw["v_min"]),
        min_pixels=int(raw["min_pixels"]),
        h_min=int(raw["h_min"]) if "h_min" in raw else None,
        h_max=int(raw["h_max"]) if "h_max" in raw else None,
        h_low_max=int(raw["h_low_max"]) if "h_low_max" in raw else None,
        h_high_min=int(raw["h_high_min"]) if "h_high_min" in raw else None,
    )


def _parse_radar(raw: dict[str, Any]) -> RadarLayout:
    return RadarLayout(
        inner_exclude_radius_px=float(raw["inner_exclude_radius_px"]),
        rim_inner_radius_px=float(raw["rim_inner_radius_px"]),
        rim_outer_radius_px=float(raw["rim_outer_radius_px"]),
        melee_radius_px=float(raw["melee_radius_px"]),
        parry_orange=_parse_hsv_band(raw["parry_orange"], "minimap.radar.parry_orange"),
        dodge_red=_parse_hsv_band(raw["dodge_red"], "minimap.radar.dodge_red"),
        calm_yellow=_parse_hsv_band(raw["calm_yellow"], "minimap.radar.calm_yellow"),
        rim_arc_gold=_parse_hsv_band(raw["rim_arc_gold"], "minimap.radar.rim_arc_gold"),
    )


def _parse_qte_icons(raw: dict[str, Any]) -> QteIconsLayout:
    return QteIconsLayout(
        roi_box=_as_box(raw.get("roi_box"), "qte_icons.roi_box"),
        anchor=AnchorMode(str(raw["anchor"]).lower()),
        parry_template=str(raw["parry_template"]),
        dodge_template=str(raw["dodge_template"]),
        parry_threshold=float(raw["parry_threshold"]),
        dodge_threshold=float(raw["dodge_threshold"]),
        parry_pre_alert_threshold=float(raw.get("parry_pre_alert_threshold", raw["parry_threshold"])),
        dodge_pre_alert_threshold=float(raw.get("dodge_pre_alert_threshold", raw["dodge_threshold"])),
        cooldown_ms=int(raw["cooldown_ms"]),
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
        radar=_parse_radar(mm["radar"]),
    )
    rois = data["hud_rois"]
    qte_icons = _parse_qte_icons(data["qte_icons"])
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
        qte_icons=qte_icons,
        timing=timing,
        digest=digest,
    )
