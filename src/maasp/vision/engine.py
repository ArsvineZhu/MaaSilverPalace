"""Unified Layer 1 VisionEngine and memoized single-frame FrameContext."""

from __future__ import annotations

import itertools
from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any

import cv2
import numpy as np
from maa.context import Context
from maa.tasker import Tasker

from maasp.platform import (
    AnchorMode,
    Box,
    OcrReader,
    Point,
    Viewport,
    ViewportSettings,
    create_context_ocr_reader,
    create_tasker_ocr_reader,
)
from maasp.vision.locales import LocaleChain, normalize_vision_text

_FRAME_COUNTER = itertools.count(1)


@dataclass(frozen=True, slots=True)
class RoiSpec:
    """Reference-space 1280x720 ROI paired with an explicit ``AnchorMode``."""

    box: Box
    anchor: AnchorMode = AnchorMode.PROPORTIONAL
    label: str = ""

    def project(self, viewport: Viewport) -> Box:
        return viewport.project_box(self.box, self.anchor)


@dataclass(frozen=True, slots=True)
class TextHit:
    """Normalized OCR detection inside projected frame coordinates."""

    box: Box
    text: str
    normalized: str
    score: float = 1.0

    @property
    def center(self) -> Point:
        return (self.box[0] + self.box[2] // 2, self.box[1] + self.box[3] // 2)


@dataclass(frozen=True, slots=True)
class TemplateHit:
    """Unified template-matching result in current viewport pixel coordinates."""

    found: bool
    box: Box
    center: Point
    error_x_px: int
    score: float


@dataclass(frozen=True, slots=True)
class ColorMetric:
    """Mean BGR and HSV color measurements inside a projected ROI."""

    mean_bgr: tuple[float, float, float]
    mean_hsv: tuple[float, float, float]


@dataclass
class FrameContext:
    """Single captured frame bound to its ``Viewport`` with per-ROI OCR memoization."""

    frame_bgr: np.ndarray
    viewport: Viewport
    locales: LocaleChain = field(default_factory=LocaleChain)
    frame_id: int = field(default_factory=lambda: next(_FRAME_COUNTER))
    _ocr_cache: dict[Box, tuple[TextHit, ...]] = field(default_factory=dict, repr=False)
    _fingerprint: bytes | None = field(default=None, repr=False)

    @property
    def ocr_cache_size(self) -> int:
        return len(self._ocr_cache)

    def resolve_box(self, roi: RoiSpec | Box | None) -> Box:
        if roi is None:
            return (0, 0, self.viewport.width, self.viewport.height)
        if isinstance(roi, RoiSpec):
            return roi.project(self.viewport)
        x, y, w, h = roi
        x0 = max(0, min(self.viewport.width - 1, x))
        y0 = max(0, min(self.viewport.height - 1, y))
        pw = max(1, min(w, self.viewport.width - x0))
        ph = max(1, min(h, self.viewport.height - y0))
        return (x0, y0, pw, ph)

    def fingerprint(self) -> bytes:
        """Compute and cache a deterministic 32x18 quantized luma frame fingerprint."""
        if self._fingerprint is None:
            small = cv2.resize(self.frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
            gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
            self._fingerprint = bytes((gray // 16).astype(np.uint8).tobytes())
        return self._fingerprint


class VisionEngine:
    """Single Layer 1 gateway for all OCR, template, color, and frame-fingerprint queries."""

    def __init__(
        self,
        ocr_reader: OcrReader | None = None,
        *,
        locales: LocaleChain | None = None,
        viewport_settings: ViewportSettings | None = None,
    ) -> None:
        self._ocr_reader = ocr_reader
        self._locales = locales if locales is not None else LocaleChain()
        self._viewport_settings = viewport_settings

    @classmethod
    def from_context(
        cls,
        context: Context | Any,
        *,
        locales: LocaleChain | None = None,
        viewport_settings: ViewportSettings | None = None,
    ) -> VisionEngine:
        """Construct a reentrant ``VisionEngine`` for use inside ``CustomAction.run`` / ``CustomRecognition``."""
        return cls(
            create_context_ocr_reader(context),
            locales=locales,
            viewport_settings=viewport_settings,
        )

    @classmethod
    def from_tasker(
        cls,
        tasker: Tasker,
        *,
        locales: LocaleChain | None = None,
        viewport_settings: ViewportSettings | None = None,
    ) -> VisionEngine:
        """Construct a ``VisionEngine`` backed by a bound MaaFramework 6.0 ``Tasker`` (outside running tasks)."""
        return cls(
            create_tasker_ocr_reader(tasker),
            locales=locales,
            viewport_settings=viewport_settings,
        )

    @property
    def locales(self) -> LocaleChain:
        return self._locales

    def bind_frame(
        self,
        frame_bgr: np.ndarray,
        *,
        viewport: Viewport | None = None,
    ) -> FrameContext:
        """Wrap a raw BGR frame into a memoized ``FrameContext``."""
        vp = (
            viewport
            if viewport is not None
            else Viewport.from_frame(frame_bgr, settings=self._viewport_settings)
        )
        return FrameContext(frame_bgr=frame_bgr, viewport=vp, locales=self._locales)

    def _ensure_ctx(self, target: FrameContext | np.ndarray) -> FrameContext:
        return target if isinstance(target, FrameContext) else self.bind_frame(target)

    def ocr(
        self,
        target: FrameContext | np.ndarray,
        roi: RoiSpec | Box | None = None,
    ) -> tuple[TextHit, ...]:
        """Run (or fetch cached) OCR on ``roi`` within ``target``."""
        ctx = self._ensure_ctx(target)
        proj_box = ctx.resolve_box(roi)
        cached = ctx._ocr_cache.get(proj_box)
        if cached is not None:
            return cached
        if self._ocr_reader is None:
            ctx._ocr_cache[proj_box] = ()
            return ()

        raw_entries = self._ocr_reader(ctx.frame_bgr, proj_box)
        rx, ry, _, _ = proj_box
        hits: list[TextHit] = []
        for hit_box, raw_text in raw_entries:
            text = raw_text.strip()
            if not text:
                continue
            bx, by, bw, bh = hit_box
            abs_box: Box = (bx, by, bw, bh) if (bx >= rx and by >= ry) else (rx + bx, ry + by, bw, bh)
            hits.append(TextHit(box=abs_box, text=text, normalized=normalize_vision_text(text)))
        result = tuple(hits)
        ctx._ocr_cache[proj_box] = result
        return result

    def find_text(
        self,
        target: FrameContext | np.ndarray,
        terms: Mapping[str, Sequence[str]] | Sequence[str],
        *,
        roi: RoiSpec | Box | None = None,
        include_fallbacks: bool = True,
    ) -> TextHit | None:
        """Return the first ``TextHit`` matching any N-locale candidate term inside ``roi``."""
        ctx = self._ensure_ctx(target)
        candidates = [
            normalize_vision_text(term)
            for term in ctx.locales.resolve_terms(terms, include_fallbacks=include_fallbacks)
        ]
        valid_terms = [t for t in candidates if t]
        if not valid_terms:
            return None
        for hit in self.ocr(ctx, roi):
            if hit.normalized and any(term in hit.normalized for term in valid_terms):
                return hit
        return None

    def has_text(
        self,
        target: FrameContext | np.ndarray,
        terms: Mapping[str, Sequence[str]] | Sequence[str],
        *,
        roi: RoiSpec | Box | None = None,
    ) -> bool:
        """Return True iff ``find_text`` matches inside ``roi``."""
        return self.find_text(target, terms, roi=roi) is not None

    def find_template(
        self,
        target: FrameContext | np.ndarray,
        template_bgr: np.ndarray,
        *,
        roi: RoiSpec | Box | None = None,
        mask_rois: Sequence[RoiSpec | Box] = (),
        min_score: float = 0.60,
    ) -> TemplateHit:
        """Match a BGR template inside ``roi`` while masking out excluded regions."""
        ctx = self._ensure_ctx(target)
        sx, sy, sw, sh = ctx.resolve_box(roi)
        th, tw = int(template_bgr.shape[0]), int(template_bgr.shape[1])
        if th <= 0 or tw <= 0 or sh < th or sw < tw:
            return TemplateHit(found=False, box=(0, 0, 0, 0), center=(0, 0), error_x_px=0, score=0.0)

        patch = ctx.frame_bgr[sy : sy + sh, sx : sx + sw]
        res = cv2.matchTemplate(patch, template_bgr, cv2.TM_CCOEFF_NORMED)

        for mask_item in mask_rois:
            mx, my, mw, mh = ctx.resolve_box(mask_item)
            lx0, ly0 = mx - sx, my - sy
            rx0 = max(0, lx0 - tw + 1)
            ry0 = max(0, ly0 - th + 1)
            rx1 = min(res.shape[1], lx0 + mw)
            ry1 = min(res.shape[0], ly0 + mh)
            if rx1 > rx0 and ry1 > ry0:
                res[ry0:ry1, rx0:rx1] = -1.0

        _, max_val, _, max_loc = cv2.minMaxLoc(res)
        score = float(max(0.0, max_val))
        bx = int(sx + max_loc[0])
        by = int(sy + max_loc[1])
        cx = bx + tw // 2
        cy = by + th // 2
        found = score >= min_score
        err_x = (cx - ctx.viewport.width // 2) if found else 0
        return TemplateHit(
            found=found,
            box=(bx, by, tw, th),
            center=(cx, cy),
            error_x_px=err_x,
            score=score,
        )

    def measure_color(
        self,
        target: FrameContext | np.ndarray,
        roi: RoiSpec | Box,
    ) -> ColorMetric:
        """Measure mean BGR and HSV values inside ``roi``."""
        ctx = self._ensure_ctx(target)
        x, y, w, h = ctx.resolve_box(roi)
        patch = ctx.frame_bgr[y : y + h, x : x + w]
        hsv = cv2.cvtColor(patch, cv2.COLOR_BGR2HSV)
        mb = tuple(float(v) for v in patch.mean(axis=(0, 1))[:3])
        mh = tuple(float(v) for v in hsv.mean(axis=(0, 1))[:3])
        return ColorMetric(
            mean_bgr=(mb[0], mb[1], mb[2]),
            mean_hsv=(mh[0], mh[1], mh[2]),
        )

    def as_ocr_reader(self) -> OcrReader:
        """Expose an ``OcrReader`` callable routed through ``VisionEngine``."""

        def _reader(frame_bgr: np.ndarray, box: Box) -> list[tuple[Box, str]]:
            return [(hit.box, hit.text) for hit in self.ocr(frame_bgr, box)]

        return _reader
