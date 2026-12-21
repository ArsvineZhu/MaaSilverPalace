"""L1 zero-OCR language-independent combat QTE icon sensor with optional OCR fallback."""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path
from typing import Literal

import cv2
import numpy as np

from maasp.c3.layout import C3Layout
from maasp.c3.minimap import MinimapRadarSnapshot
from maasp.c3.sensors import WorldHudSensor
from maasp.platform import OcrReader, Viewport
from maasp.platform.config import DEFAULT_RESOURCE_DIR
from maasp.vision import LocaleChain

QteMethod = Literal["template", "ocr_fallback", "none"]


@dataclass(frozen=True, slots=True)
class QteCueReading:
    """Fast bottom-center QTE icon detection fused with minimap telegraph pre-alerts."""

    parry: bool
    dodge: bool
    parry_score: float
    dodge_score: float
    pre_alert_parry: bool
    pre_alert_dodge: bool
    method: QteMethod

    @property
    def any_cue(self) -> bool:
        return self.parry or self.dodge

    @property
    def any_pre_alert(self) -> bool:
        return self.pre_alert_parry or self.pre_alert_dodge


class CombatQteSensor:
    """Detects `[RMB]` parry and `[Shift]` dodge icons via `<2.5ms` template matching."""

    def __init__(
        self,
        layout: C3Layout,
        *,
        resource_dir: Path = DEFAULT_RESOURCE_DIR,
        parry_template_bgr: np.ndarray | None = None,
        dodge_template_bgr: np.ndarray | None = None,
    ) -> None:
        self._layout = layout
        self._cfg = layout.qte_icons
        self._parry_tpl = (
            parry_template_bgr
            if parry_template_bgr is not None
            else self._load_template(resource_dir / "image" / self._cfg.parry_template)
        )
        self._dodge_tpl = (
            dodge_template_bgr
            if dodge_template_bgr is not None
            else self._load_template(resource_dir / "image" / self._cfg.dodge_template)
        )
        self._hud_fallback = WorldHudSensor(layout)

    @staticmethod
    def _load_template(path: Path) -> np.ndarray | None:
        if not path.is_file():
            return None
        img = cv2.imread(str(path), cv2.IMREAD_COLOR)
        return img if img is not None and img.size > 0 else None

    @property
    def has_templates(self) -> bool:
        return self._parry_tpl is not None and self._dodge_tpl is not None

    def sense(
        self,
        frame_bgr: np.ndarray,
        *,
        radar: MinimapRadarSnapshot | None = None,
        viewport: Viewport | None = None,
        ocr_fallback: OcrReader | None = None,
        locales: LocaleChain | None = None,
    ) -> QteCueReading:
        """Detect live `[RMB]` / `[Shift]` QTE icons inside the tight center ROI."""
        pre_parry = bool(radar is not None and radar.parry_telegraph_active)
        pre_dodge = bool(radar is not None and radar.dodge_telegraph_active)

        vp = viewport if viewport is not None else Viewport.from_frame(frame_bgr)
        rx, ry, rw, rh = vp.project_box(self._cfg.roi_spec.box, self._cfg.anchor)
        h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
        x0, y0 = max(0, rx), max(0, ry)
        x1, y1 = min(w, rx + rw), min(h, ry + rh)

        if self.has_templates and x1 > x0 and y1 > y0:
            roi = frame_bgr[y0:y1, x0:x1]
            parry_score = self._match(roi, self._parry_tpl)
            dodge_score = self._match(roi, self._dodge_tpl)
            p_thresh = self._cfg.parry_pre_alert_threshold if pre_parry else self._cfg.parry_threshold
            d_thresh = self._cfg.dodge_pre_alert_threshold if pre_dodge else self._cfg.dodge_threshold
            return QteCueReading(
                parry=parry_score >= p_thresh,
                dodge=dodge_score >= d_thresh,
                parry_score=parry_score,
                dodge_score=dodge_score,
                pre_alert_parry=pre_parry,
                pre_alert_dodge=pre_dodge,
                method="template",
            )

        if ocr_fallback is not None:
            parry, dodge = self._hud_fallback.sense_combat_cue(
                frame_bgr, ocr_fallback, viewport=vp, locales=locales
            )
            return QteCueReading(
                parry=parry,
                dodge=dodge,
                parry_score=1.0 if parry else 0.0,
                dodge_score=1.0 if dodge else 0.0,
                pre_alert_parry=pre_parry,
                pre_alert_dodge=pre_dodge,
                method="ocr_fallback",
            )

        return QteCueReading(False, False, 0.0, 0.0, pre_parry, pre_dodge, "none")

    @staticmethod
    def _match(roi_bgr: np.ndarray, tpl_bgr: np.ndarray | None) -> float:
        if tpl_bgr is None:
            return 0.0
        th, tw = int(tpl_bgr.shape[0]), int(tpl_bgr.shape[1])
        rh, rw = int(roi_bgr.shape[0]), int(roi_bgr.shape[1])
        if rh < th or rw < tw:
            return 0.0
        res = cv2.matchTemplate(roi_bgr, tpl_bgr, cv2.TM_CCOEFF_NORMED)
        return max(0.0, min(1.0, float(res.max())))
