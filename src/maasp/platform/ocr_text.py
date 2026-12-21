"""Layer 0 OCR text normalization and MaaFramework Context/Tasker OCR reader adapters."""

from __future__ import annotations

import re
import unicodedata
from collections.abc import Callable
from typing import Any

import numpy as np
from maa.context import Context
from maa.define import OCRResult, RecognitionDetail
from maa.pipeline import JOCR, JRecognitionType
from maa.tasker import Tasker

from maasp.platform.viewport import Box

OcrEntry = tuple[Box, str]
OcrReader = Callable[[np.ndarray, Box], list[OcrEntry]]

_NON_ALNUM_CJK_RE = re.compile(r"[\s·•:：/\\|_\-\[\]()（）<>\"'`]+")


def normalize_ocr_text(raw: str) -> str:
    """NFKD-normalize, lowercase, and strip punctuation/whitespace for multilingual OCR matching."""
    if not raw:
        return ""
    decomposed = unicodedata.normalize("NFKD", raw)
    stripped = "".join(ch for ch in decomposed if not unicodedata.combining(ch))
    return _NON_ALNUM_CJK_RE.sub("", stripped).casefold()


def _clamp_roi(frame_bgr: np.ndarray, roi: Box) -> Box:
    h, w = int(frame_bgr.shape[0]), int(frame_bgr.shape[1])
    rx = max(0, min(roi[0], w - 1))
    ry = max(0, min(roi[1], h - 1))
    rw = max(1, min(roi[2], w - rx))
    rh = max(1, min(roi[3], h - ry))
    return (rx, ry, rw, rh)


def _extract_ocr_entries(reco: RecognitionDetail | None) -> list[OcrEntry]:
    if reco is None:
        return []
    entries: list[OcrEntry] = []
    for item in reco.all_results:
        if isinstance(item, OCRResult) and item.text:
            bx, by, bw, bh = item.box
            entries.append(((int(bx), int(by), int(bw), int(bh)), str(item.text)))
    return entries


def create_context_ocr_reader(context: Context | Any) -> OcrReader:
    """Build a reentrant bounded-ROI ``OcrReader`` safe inside ``CustomAction.run`` / ``CustomRecognition``."""
    run_direct = getattr(context, "run_recognition_direct", None)
    if not callable(run_direct):
        return create_tasker_ocr_reader(context.tasker)

    def _read(frame_bgr: np.ndarray, roi: Box) -> list[OcrEntry]:
        rx, ry, rw, rh = _clamp_roi(frame_bgr, roi)
        reco: Any = run_direct(JRecognitionType.OCR, JOCR(roi=(rx, ry, rw, rh)), frame_bgr)
        return _extract_ocr_entries(reco)

    return _read


def create_tasker_ocr_reader(tasker: Tasker) -> OcrReader:
    """Build a bounded-ROI ``OcrReader`` for top-level host/CLI calls outside a running task."""

    def _read(frame_bgr: np.ndarray, roi: Box) -> list[OcrEntry]:
        rx, ry, rw, rh = _clamp_roi(frame_bgr, roi)
        detail = (
            tasker.post_recognition(
                JRecognitionType.OCR,
                JOCR(roi=(rx, ry, rw, rh)),
                frame_bgr,
            )
            .wait()
            .get()
        )
        if not detail or not detail.nodes:
            return []
        return _extract_ocr_entries(detail.nodes[0].recognition)

    return _read
