"""L1 circular combat minimap radar sensor (enemy dots, telegraph halos, off-map rim arcs)."""

from __future__ import annotations

import math
from dataclasses import dataclass
from typing import Literal

import cv2
import numpy as np

from maasp.c3.layout import C3Layout, HsvBandLayout
from maasp.platform import Viewport

BlipState = Literal["calm", "parry_telegraph", "dodge_telegraph"]


@dataclass(frozen=True, slots=True)
class MinimapBlip:
    """Detected enemy blip clustered strictly inside the circular minimap disc."""

    dx_px: float
    dy_px: float
    dist_px: float
    bearing_deg: float
    area_px: int
    state: BlipState


@dataclass(frozen=True, slots=True)
class OffmapIndicator:
    """Distant off-map enemy directional gold arc on the outer minimap rim ring."""

    bearing_deg: float
    arc_pixels: int


@dataclass(frozen=True, slots=True)
class MinimapRadarSnapshot:
    """Read-only frame snapshot of inner enemy blips, telegraphs, and off-map rim arcs."""

    blips: tuple[MinimapBlip, ...]
    offmap_arcs: tuple[OffmapIndicator, ...]
    parry_orange_pixels: int
    dodge_red_pixels: int
    calm_yellow_pixels: int
    rim_gold_pixels: int

    @property
    def has_enemies(self) -> bool:
        return bool(self.blips or self.offmap_arcs)

    @property
    def parry_telegraph_active(self) -> bool:
        return any(b.state == "parry_telegraph" for b in self.blips)

    @property
    def dodge_telegraph_active(self) -> bool:
        return any(b.state == "dodge_telegraph" for b in self.blips)

    @property
    def any_attack_telegraph(self) -> bool:
        return self.parry_telegraph_active or self.dodge_telegraph_active

    @property
    def nearest_enemy(self) -> MinimapBlip | None:
        return min(self.blips, key=lambda b: b.dist_px) if self.blips else None

    @property
    def primary_bearing_deg(self) -> float | None:
        if self.blips:
            return self.nearest_enemy.bearing_deg if self.nearest_enemy is not None else None
        if self.offmap_arcs:
            return max(self.offmap_arcs, key=lambda a: a.arc_pixels).bearing_deg
        return None


def _band_mask(hsv: np.ndarray, band: HsvBandLayout) -> np.ndarray:
    h = hsv[..., 0]
    s = hsv[..., 1]
    v = hsv[..., 2]
    sat_val = (s >= band.s_min) & (v >= band.v_min)
    if band.h_low_max is not None and band.h_high_min is not None:
        hue_ok = (h <= band.h_low_max) | (h >= band.h_high_min)
    elif band.h_min is not None and band.h_max is not None:
        hue_ok = (h >= band.h_min) & (h <= band.h_max)
    else:
        hue_ok = np.ones_like(sat_val, dtype=bool)
    return hue_ok & sat_val


def _bearing_deg(dx: float, dy: float) -> float:
    return math.degrees(math.atan2(dx, -dy)) % 360.0


def _cluster_blips(
    mask: np.ndarray,
    *,
    cx_local: float,
    cy_local: float,
    state: BlipState,
    min_area: int,
) -> list[MinimapBlip]:
    if int(mask.sum()) < min_area:
        return []
    num_labels, _, stats, centroids = cv2.connectedComponentsWithStats(mask.astype(np.uint8), connectivity=8)
    blips: list[MinimapBlip] = []
    for label in range(1, int(num_labels)):
        area = int(stats[label, cv2.CC_STAT_AREA])
        if area < min_area:
            continue
        dx = float(centroids[label, 0]) - cx_local
        dy = float(centroids[label, 1]) - cy_local
        dist = math.hypot(dx, dy)
        blips.append(
            MinimapBlip(
                dx_px=dx,
                dy_px=dy,
                dist_px=dist,
                bearing_deg=_bearing_deg(dx, dy),
                area_px=area,
                state=state,
            )
        )
    return blips


class MinimapRadarSensor:
    """Fast (<1.5ms) circular-masked minimap radar separating blips, telegraphs, and rim arcs."""

    def __init__(self, layout: C3Layout) -> None:
        self._layout = layout
        self._radar = layout.minimap.radar
        self._radius_px = math.ceil(self._radar.rim_outer_radius_px) + 1
        size = 2 * self._radius_px + 1
        yy, xx = np.mgrid[0:size, 0:size].astype(np.float32)
        dist = np.hypot(xx - float(self._radius_px), yy - float(self._radius_px))
        self._inner_mask = (dist >= self._radar.inner_exclude_radius_px) & (
            dist < self._radar.rim_inner_radius_px
        )
        self._rim_mask = (dist >= self._radar.rim_inner_radius_px) & (dist <= self._radar.rim_outer_radius_px)

    def sense(
        self,
        frame_bgr: np.ndarray,
        *,
        viewport: Viewport | None = None,
    ) -> MinimapRadarSnapshot:
        """Analyze one BGR frame strictly inside the projected circular minimap disc."""
        vp = viewport if viewport is not None else Viewport.from_frame(frame_bgr)
        mm = self._layout.minimap
        cx, cy = vp.project_point(mm.center, mm.anchor)
        r = self._radius_px
        h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
        x0, y0 = cx - r, cy - r
        x1, y1 = cx + r + 1, cy + r + 1
        pad_l, pad_t = max(0, -x0), max(0, -y0)
        pad_r, pad_b = max(0, x1 - w), max(0, y1 - h)
        crop = frame_bgr[max(0, y0) : min(h, y1), max(0, x0) : min(w, x1)]
        if crop.size == 0:
            return MinimapRadarSnapshot((), (), 0, 0, 0, 0)
        if pad_l or pad_t or pad_r or pad_b:
            crop = cv2.copyMakeBorder(crop, pad_t, pad_b, pad_l, pad_r, cv2.BORDER_CONSTANT, value=(0, 0, 0))

        hsv = cv2.cvtColor(crop, cv2.COLOR_BGR2HSV)
        rd = self._radar

        parry_mask = _band_mask(hsv, rd.parry_orange) & self._inner_mask
        dodge_mask = _band_mask(hsv, rd.dodge_red) & self._inner_mask
        calm_mask = _band_mask(hsv, rd.calm_yellow) & self._inner_mask
        rim_mask = _band_mask(hsv, rd.rim_arc_gold) & self._rim_mask

        parry_px = int(parry_mask.sum())
        dodge_px = int(dodge_mask.sum())
        calm_px = int(calm_mask.sum())
        rim_px = int(rim_mask.sum())

        c_loc = float(r)
        blips: list[MinimapBlip] = []
        # Cluster telegraph halos first so a glowing orange/red dot isn't duplicated as calm.
        blips.extend(
            _cluster_blips(
                dodge_mask,
                cx_local=c_loc,
                cy_local=c_loc,
                state="dodge_telegraph",
                min_area=rd.dodge_red.min_pixels,
            )
        )
        blips.extend(
            _cluster_blips(
                parry_mask,
                cx_local=c_loc,
                cy_local=c_loc,
                state="parry_telegraph",
                min_area=rd.parry_orange.min_pixels,
            )
        )
        if not blips or calm_px >= rd.calm_yellow.min_pixels:
            blips.extend(
                _cluster_blips(
                    calm_mask,
                    cx_local=c_loc,
                    cy_local=c_loc,
                    state="calm",
                    min_area=rd.calm_yellow.min_pixels,
                )
            )
        blips.sort(key=lambda b: b.dist_px)

        offmap: list[OffmapIndicator] = []
        if rim_px >= rd.rim_arc_gold.min_pixels:
            n_labels, _, stats, centroids = cv2.connectedComponentsWithStats(
                rim_mask.astype(np.uint8), connectivity=8
            )
            for label in range(1, int(n_labels)):
                area = int(stats[label, cv2.CC_STAT_AREA])
                if area < rd.rim_arc_gold.min_pixels:
                    continue
                dx = float(centroids[label, 0]) - c_loc
                dy = float(centroids[label, 1]) - c_loc
                offmap.append(OffmapIndicator(bearing_deg=_bearing_deg(dx, dy), arc_pixels=area))
            offmap.sort(key=lambda a: a.arc_pixels, reverse=True)

        return MinimapRadarSnapshot(
            blips=tuple(blips),
            offmap_arcs=tuple(offmap),
            parry_orange_pixels=parry_px,
            dodge_red_pixels=dodge_px,
            calm_yellow_pixels=calm_px,
            rim_gold_pixels=rim_px,
        )
