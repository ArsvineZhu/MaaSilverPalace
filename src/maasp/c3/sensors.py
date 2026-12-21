"""L1-B pure read-only spatial, HUD, compass, and marker sensors routed via VisionEngine."""

from __future__ import annotations

import math
import re
import unicodedata
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Literal

import cv2
import numpy as np

from maasp.c3.layout import C3Layout
from maasp.platform import OcrReader, Point, Viewport
from maasp.vision import FrameContext, LocaleChain, VisionEngine, normalize_vision_text

_STAMINA_RE = re.compile(r"(\d{1,4})\s*/\s*(\d{2,4})")


@dataclass(frozen=True, slots=True)
class WorldHudSnapshot:
    """Read-only snapshot of world/combat HUD state extracted via VisionEngine."""

    in_world_idle: bool
    natural_stamina: tuple[int, int] | None
    interact_prompts: tuple[str, ...]
    combat_active: bool
    parry_cue: bool
    dodge_cue: bool


class WorldHudSensor:
    """Reads open N-locale HUD cues from declarative anchored ROIs via ``VisionEngine``."""

    def __init__(self, layout: C3Layout) -> None:
        self._layout = layout

    def sense(
        self,
        target: FrameContext | np.ndarray,
        vision: VisionEngine,
        *,
        viewport: Viewport | None = None,
    ) -> WorldHudSnapshot:
        """Inspect HUD ROIs through ``VisionEngine`` (reusing per-frame OCR cache)."""
        ctx = target if isinstance(target, FrameContext) else vision.bind_frame(target, viewport=viewport)
        ly = self._layout

        in_world_idle = vision.has_text(ctx, ly.world_wheel.terms, roi=ly.world_wheel.roi_spec)

        natural_stamina: tuple[int, int] | None = None
        for hit in vision.ocr(ctx, ly.stamina_counter.roi_spec):
            match = _STAMINA_RE.search(unicodedata.normalize("NFKC", hit.text))
            if match is not None:
                cur, cap = int(match.group(1)), int(match.group(2))
                if 60 <= cap <= 1000:
                    natural_stamina = (cur, cap)
                    break

        interact_prompts = tuple(hit.text for hit in vision.ocr(ctx, ly.center_interact.roi_spec))
        combat_active = vision.has_text(ctx, ly.combat_status.terms, roi=ly.combat_status.roi_spec)

        cue_spec = ly.center_combat_cue
        cutoff_x: int | None = None
        if cue_spec.ignore_x_gte_ref is not None:
            cutoff_x = ctx.viewport.project_point((cue_spec.ignore_x_gte_ref, 0), cue_spec.anchor)[0]

        parry_norm = [
            normalize_vision_text(t)
            for t in ctx.locales.resolve_terms(cue_spec.parry_terms or {})
            if normalize_vision_text(t)
        ]
        dodge_norm = [
            normalize_vision_text(t)
            for t in ctx.locales.resolve_terms(cue_spec.dodge_terms or {})
            if normalize_vision_text(t)
        ]
        parry_cue = False
        dodge_cue = False
        for hit in vision.ocr(ctx, cue_spec.roi_spec):
            if cutoff_x is not None and hit.box[0] >= cutoff_x:
                continue
            if any(term in hit.normalized for term in parry_norm):
                parry_cue = True
            if any(term in hit.normalized for term in dodge_norm):
                dodge_cue = True

        return WorldHudSnapshot(
            in_world_idle=in_world_idle,
            natural_stamina=natural_stamina,
            interact_prompts=interact_prompts,
            combat_active=combat_active,
            parry_cue=parry_cue,
            dodge_cue=dodge_cue,
        )

    def sense_combat_cue(
        self,
        frame_bgr: np.ndarray,
        ocr_fn: OcrReader,
        *,
        viewport: Viewport | None = None,
        locales: LocaleChain | None = None,
    ) -> tuple[bool, bool]:
        """Fast 2x-upscaled OCR on the bottom-center Simplified Mode prompt (`[RMB] 化解` / `[Shift] 闪避`)."""
        vp = viewport if viewport is not None else Viewport.from_frame(frame_bgr)
        cue_spec = self._layout.center_combat_cue
        rx, ry, rw, rh = vp.project_box(cue_spec.roi_spec.box, cue_spec.anchor)
        h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
        x0, y0 = max(0, rx), max(0, ry)
        x1, y1 = min(w, rx + rw), min(h, ry + rh)
        if x1 <= x0 or y1 <= y0:
            return False, False
        patch = frame_bgr[y0:y1, x0:x1]
        patch2x = cv2.resize(patch, (0, 0), fx=2.0, fy=2.0, interpolation=cv2.INTER_CUBIC)
        hits = ocr_fn(patch2x, (0, 0, int(patch2x.shape[1]), int(patch2x.shape[0])))
        joined = "".join(normalize_vision_text(text) for _, text in hits if text)
        if not joined:
            return False, False
        chain = locales if locales is not None else LocaleChain()
        parry_norm = [
            normalize_vision_text(t)
            for t in chain.resolve_terms(cue_spec.parry_terms or {})
            if normalize_vision_text(t)
        ]
        dodge_norm = [
            normalize_vision_text(t)
            for t in chain.resolve_terms(cue_spec.dodge_terms or {})
            if normalize_vision_text(t)
        ]
        return (
            any(term in joined for term in parry_norm),
            any(term in joined for term in dodge_norm),
        )


@dataclass(frozen=True, slots=True)
class MinimapThreatReading:
    """Fast (<0.5ms) HSV minimap enemy dot and orange attack-warning halo summary."""

    enemy_detected: bool
    attack_warning: bool
    orange_pixels: int
    red_pixels: int
    enemy_dx_px: float
    enemy_dy_px: float


def sense_minimap_threat(
    frame_bgr: np.ndarray,
    layout: C3Layout,
    *,
    viewport: Viewport | None = None,
) -> MinimapThreatReading:
    """Detect enemy dots and orange attack-warning rings on the top-left minimap via HSV."""
    vp = viewport if viewport is not None else Viewport.from_frame(frame_bgr)
    mm = layout.minimap
    cx, cy = vp.project_point(mm.center, mm.anchor)
    radius = 38
    h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
    x0, y0 = max(0, cx - radius), max(0, cy - radius)
    x1, y1 = min(w, cx + radius + 1), min(h, cy + radius + 1)
    if x1 <= x0 or y1 <= y0:
        return MinimapThreatReading(False, False, 0, 0, 0.0, 0.0)
    crop = frame_bgr[y0:y1, x0:x1]
    hsv = cv2.cvtColor(crop, cv2.COLOR_BGR2HSV)
    orange_mask = (hsv[..., 0] >= 8) & (hsv[..., 0] <= 26) & (hsv[..., 1] >= 140) & (hsv[..., 2] >= 160)
    red_mask = ((hsv[..., 0] <= 7) | (hsv[..., 0] >= 170)) & (hsv[..., 1] >= 150) & (hsv[..., 2] >= 140)
    orange_px = int(np.sum(orange_mask))
    red_px = int(np.sum(red_mask))
    combined = orange_mask | red_mask
    ys, xs = np.where(combined)
    if xs.size > 0:
        dx = float(np.mean(xs) + x0 - cx)
        dy = float(np.mean(ys) + y0 - cy)
    else:
        dx = 0.0
        dy = 0.0
    return MinimapThreatReading(
        enemy_detected=(orange_px + red_px) >= 6,
        attack_warning=orange_px >= 18,
        orange_pixels=orange_px,
        red_pixels=red_px,
        enemy_dx_px=dx,
        enemy_dy_px=dy,
    )


@dataclass(frozen=True, slots=True)
class YawReading:
    """Estimated minimap camera yaw in degrees [0, 360)."""

    yaw_deg: float
    confidence: float
    mode: Literal["bg_diff", "pair_delta", "single_frame"]


def _wrap_signed_deg(delta_deg: float) -> float:
    return ((delta_deg + 180.0) % 360.0) - 180.0


def _parabolic_peak_deg(scores: np.ndarray) -> tuple[float, float]:
    n = int(scores.shape[0])
    peak_idx = int(np.argmax(scores))
    y0 = float(scores[(peak_idx - 1) % n])
    y1 = float(scores[peak_idx])
    y2 = float(scores[(peak_idx + 1) % n])
    denom = y0 - 2.0 * y1 + y2
    shift = 0.0
    if abs(denom) > 1e-12:
        shift = max(-0.5, min(0.5, 0.5 * (y0 - y2) / denom))
    yaw = (peak_idx + shift) % 360.0
    return yaw, max(-1.0, min(1.0, y1))


class MinimapCompassSensor:
    """360-degree cosine frustum template matcher with parabolic sub-degree interpolation."""

    def __init__(self, layout: C3Layout) -> None:
        self._layout = layout
        self._radius = layout.minimap.crop_radius
        self._size = 2 * self._radius + 1
        self._templates, self._annulus_mask = self._build_templates()

    def _build_templates(self) -> tuple[np.ndarray, np.ndarray]:
        fr = self._layout.minimap.frustum
        size = self._size
        yy, xx = np.mgrid[0:size, 0:size].astype(np.float32)
        dx = xx - float(self._radius)
        dy = yy - float(self._radius)
        dist = np.hypot(dx, dy)
        azimuth_deg = np.degrees(np.arctan2(dx, -dy)) % 360.0

        valid_mask = (dist >= fr.arrow_mask_radius_px) & (dist <= fr.outer_depth_px)
        az_valid = azimuth_deg[valid_mask]
        dist_valid = dist[valid_mask]
        span = max(1e-3, fr.outer_depth_px - fr.inner_radius_px)
        radial_weight = 0.35 + 0.65 * np.clip(1.0 - (dist_valid - fr.inner_radius_px) / span, 0.0, 1.0)

        templates = np.zeros((360, az_valid.shape[0]), dtype=np.float32)
        half_ang = max(1.0, fr.half_angle_deg)
        for deg in range(360):
            ang_diff = np.abs(((az_valid - float(deg) + 180.0) % 360.0) - 180.0)
            inside = ang_diff <= half_ang
            vals = np.zeros_like(az_valid)
            vals[inside] = radial_weight[inside] * np.cos((math.pi * 0.5) * (ang_diff[inside] / half_ang))
            vals -= float(np.mean(vals))
            norm = float(np.linalg.norm(vals))
            if norm > 1e-8:
                vals /= norm
            templates[deg] = vals
        return templates, valid_mask

    def crop_minimap(self, frame_bgr: np.ndarray, viewport: Viewport | None = None) -> np.ndarray:
        """Extract a square BGR patch centered on the projected minimap center."""
        mm = self._layout.minimap
        cx, cy = mm.center if viewport is None else viewport.project_point(mm.center, mm.anchor)
        r = self._radius
        h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
        x0, y0 = cx - r, cy - r
        x1, y1 = cx + r + 1, cy + r + 1
        pad_l, pad_t = max(0, -x0), max(0, -y0)
        pad_r, pad_b = max(0, x1 - w), max(0, y1 - h)
        crop = frame_bgr[max(0, y0) : min(h, y1), max(0, x0) : min(w, x1)]
        if pad_l or pad_t or pad_r or pad_b:
            crop = cv2.copyMakeBorder(crop, pad_t, pad_b, pad_l, pad_r, cv2.BORDER_REPLICATE)
        return crop

    def estimate_background(self, frames_bgr: Sequence[np.ndarray]) -> np.ndarray:
        """Compute pixelwise minimum minimap crop to suppress the bright white frustum."""
        if not frames_bgr:
            raise ValueError("estimate_background requires at least one minimap crop")
        acc = frames_bgr[0].astype(np.uint8).copy()
        for crop in frames_bgr[1:]:
            if crop.shape != acc.shape:
                raise ValueError(f"Mismatched minimap crop shape {crop.shape} != {acc.shape}")
            np.minimum(acc, crop, out=acc)
        return acc

    def _white_frustum_signal(self, crop_bgr: np.ndarray) -> np.ndarray:
        fr = self._layout.minimap.frustum
        f_img = crop_bgr.astype(np.float32)
        b, g, r = f_img[..., 0], f_img[..., 1], f_img[..., 2]
        luma = 0.114 * b + 0.587 * g + 0.299 * r
        chroma = np.maximum(np.maximum(b, g), r) - np.minimum(np.maximum(b, b), np.minimum(g, r))
        neutral = np.minimum(np.minimum(b, g), r)
        annulus_vals = neutral[self._annulus_mask]
        baseline = float(np.median(annulus_vals)) if annulus_vals.size > 0 else 0.0
        excess = np.maximum(neutral - baseline, 0.0)
        soft_gate = np.clip(1.0 - np.maximum(chroma - float(fr.white_chroma_max), 0.0) / 30.0, 0.0, 1.0)
        if float(np.max(luma[self._annulus_mask])) < float(fr.white_luma_min) * 0.5:
            return np.zeros_like(luma)
        return excess * soft_gate

    def _score_vector(self, signal_2d: np.ndarray) -> tuple[float, float]:
        vec = signal_2d[self._annulus_mask].astype(np.float32)
        vec = vec - float(np.mean(vec))
        norm = float(np.linalg.norm(vec))
        if norm <= 1e-6:
            return 0.0, 0.0
        scores = self._templates @ (vec / norm)
        yaw, peak = _parabolic_peak_deg(scores)
        return yaw, max(0.0, peak)

    def read_yaw(
        self,
        frame_bgr: np.ndarray,
        *,
        reference_bg: np.ndarray | None = None,
        viewport: Viewport | None = None,
    ) -> YawReading:
        """Recover absolute camera yaw in degrees from a full frame or minimap crop."""
        crop = (
            frame_bgr
            if frame_bgr.shape[0] == self._size and frame_bgr.shape[1] == self._size
            else self.crop_minimap(frame_bgr, viewport=viewport)
        )
        if reference_bg is not None and reference_bg.shape == crop.shape:
            diff = np.maximum(crop.astype(np.float32) - reference_bg.astype(np.float32), 0.0)
            signal = 0.114 * diff[..., 0] + 0.587 * diff[..., 1] + 0.299 * diff[..., 2]
            yaw, conf = self._score_vector(signal)
            return YawReading(yaw_deg=yaw, confidence=conf, mode="bg_diff")

        signal = self._white_frustum_signal(crop)
        yaw, conf = self._score_vector(signal)
        return YawReading(yaw_deg=yaw, confidence=conf, mode="single_frame")

    def read_pair_yaw_delta(
        self,
        before_bgr: np.ndarray,
        after_bgr: np.ndarray,
        *,
        viewport: Viewport | None = None,
    ) -> tuple[float, float]:
        """Compute signed yaw change ``(after - before)`` in ``[-180, 180]`` via pair difference."""
        c0 = (
            before_bgr
            if before_bgr.shape[0] == self._size and before_bgr.shape[1] == self._size
            else self.crop_minimap(before_bgr, viewport=viewport)
        )
        c1 = (
            after_bgr
            if after_bgr.shape[0] == self._size and after_bgr.shape[1] == self._size
            else self.crop_minimap(after_bgr, viewport=viewport)
        )
        diff = c1.astype(np.float32) - c0.astype(np.float32)
        gray_diff = 0.114 * diff[..., 0] + 0.587 * diff[..., 1] + 0.299 * diff[..., 2]
        pos_yaw, pos_conf = self._score_vector(np.maximum(gray_diff, 0.0))
        neg_yaw, neg_conf = self._score_vector(np.maximum(-gray_diff, 0.0))
        if pos_conf >= 0.35 and neg_conf >= 0.35:
            return _wrap_signed_deg(pos_yaw - neg_yaw), min(pos_conf, neg_conf)
        r0 = self.read_yaw(c0)
        r1 = self.read_yaw(c1)
        return _wrap_signed_deg(r1.yaw_deg - r0.yaw_deg), min(r0.confidence, r1.confidence)


@dataclass(frozen=True, slots=True)
class MarkerDetection:
    """Result of template-matching a 3D world marker icon in the game viewport."""

    found: bool
    center: Point
    error_x_px: int
    confidence: float


@dataclass(frozen=True, slots=True)
class MarkerApproachReading:
    """Pitch-safe 3D marker reading combining template score, golden-ring front check, and distance OCR."""

    found: bool
    in_front: bool
    center: Point
    distance_m: float | None
    gold_pixels: int
    confidence: float


_DIST_METERS_RE = re.compile(r"(\d{1,3})\s*m", re.IGNORECASE)
_GOLD_RING_HALF_PX = 28
_GOLD_RING_MIN_PIXELS = 40


def compute_adaptive_step_ms(distance_m: float | None, est_mps: float = 4.0) -> int:
    """Compute a conservative non-overshooting forward hold duration in [140, 550] ms."""
    speed = max(1.5, min(10.0, float(est_mps)))
    if distance_m is None:
        return 340
    if distance_m <= 5.0:
        return max(140, min(260, round((distance_m * 0.45 / speed) * 1000.0)))
    target_step_m = max(1.2, min(distance_m * 0.40, 2.2))
    return max(160, min(550, round((target_step_m / speed) * 1000.0)))


def sense_marker_approach(
    frame_bgr: np.ndarray,
    template_bgr: np.ndarray,
    layout: C3Layout,
    vision: VisionEngine,
    ocr_fn: OcrReader,
    *,
    min_confidence: float,
    viewport: Viewport | None = None,
) -> MarkerApproachReading:
    """Detect a 3D world marker, reject behind/overshot plain icons via gold ring, and OCR meters."""
    det = MarkerSensor(layout).detect(
        frame_bgr,
        template_bgr,
        vision,
        min_confidence=min_confidence,
        viewport=viewport,
    )
    if not det.found:
        return MarkerApproachReading(False, False, det.center, None, 0, det.confidence)
    h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
    cx, cy = int(det.center[0]), int(det.center[1])
    x0, y0 = max(0, cx - _GOLD_RING_HALF_PX), max(0, cy - _GOLD_RING_HALF_PX)
    x1, y1 = min(w, cx + _GOLD_RING_HALF_PX), min(h, cy + _GOLD_RING_HALF_PX)
    gold_px = 0
    if x1 > x0 and y1 > y0:
        hsv = cv2.cvtColor(frame_bgr[y0:y1, x0:x1], cv2.COLOR_BGR2HSV)
        gold = (hsv[..., 0] >= 14) & (hsv[..., 0] <= 34) & (hsv[..., 1] >= 80) & (hsv[..., 2] >= 140)
        gold_px = int(np.sum(gold))
    in_front = gold_px >= _GOLD_RING_MIN_PIXELS
    dist_m: float | None = None
    if in_front:
        dx0 = max(0, cx - 36)
        dy0 = max(0, cy + 10)
        dw = min(72, w - dx0)
        dh = min(32, h - dy0)
        if dw > 0 and dh > 0:
            hits = ocr_fn(frame_bgr, (dx0, dy0, dw, dh))
            match = _DIST_METERS_RE.search(" ".join(t for _, t in hits))
            if match is not None:
                dist_m = float(match.group(1))
    return MarkerApproachReading(True, in_front, (cx, cy), dist_m, gold_px, det.confidence)


class MarkerSensor:
    """Matches a 3D world marker template via ``VisionEngine`` while masking the minimap corner."""

    def __init__(self, layout: C3Layout) -> None:
        self._layout = layout

    def detect(
        self,
        target: FrameContext | np.ndarray,
        template_bgr: np.ndarray,
        vision: VisionEngine,
        *,
        min_confidence: float,
        viewport: Viewport | None = None,
    ) -> MarkerDetection:
        """Locate ``template_bgr`` via ``VisionEngine.find_template`` excluding minimap mask."""
        ctx = target if isinstance(target, FrameContext) else vision.bind_frame(target, viewport=viewport)
        hit = vision.find_template(
            ctx,
            template_bgr,
            mask_rois=(self._layout.minimap.mask_roi,),
            min_score=min_confidence,
        )
        return MarkerDetection(
            found=hit.found,
            center=hit.center,
            error_x_px=hit.error_x_px,
            confidence=hit.score,
        )
