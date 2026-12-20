from __future__ import annotations

import json
import re
from typing import Any

import cv2
import numpy as np
from maa.context import Context
from maa.custom_recognition import CustomRecognition
from maa.define import OCRResult, Rect, RectType
from maa.pipeline import JOCR, JRecognitionType

_INT_RE = re.compile(r"\d+")
_FRAC_RE = re.compile(r"(\d+)\s*/\s*(\d+)")
_ISOLATED_O_RE = re.compile(r"(?<![A-Za-z])[Oo](?![A-Za-z])")


class BaseCustomRecognition(CustomRecognition):
    """Shared helpers for Scarlet Gambit MaaFramework 6.0 CustomRecognition subclasses."""

    @staticmethod
    def parse_param(raw_param: str) -> dict[str, Any]:
        """Decode MaaFramework custom_recognition_param JSON string into a dict."""
        if not raw_param:
            return {}
        try:
            parsed = json.loads(raw_param)
        except json.JSONDecodeError:
            return {"raw": raw_param}
        return parsed if isinstance(parsed, dict) else {"value": parsed}

    @staticmethod
    def normalize_digit_text(text: str) -> str:
        """Normalize isolated OCR 'O'/'o' -> '0' (e.g. 'O/2' -> '0/2') without corrupting words."""
        cleaned = text.replace(",", "")
        return _ISOLATED_O_RE.sub("0", cleaned)

    @classmethod
    def extract_first_int(cls, texts: list[str]) -> int | None:
        for text in texts:
            cleaned = cls.normalize_digit_text(text)
            match = _INT_RE.search(cleaned)
            if match:
                return int(match.group(0))
        return None

    @classmethod
    def extract_fraction(cls, texts: list[str]) -> tuple[int, int] | None:
        for text in texts:
            cleaned = cls.normalize_digit_text(text)
            match = _FRAC_RE.search(cleaned)
            if match:
                return int(match.group(1)), int(match.group(2))
        return None

    @staticmethod
    def run_ocr(
        context: Context,
        image: np.ndarray,
        *,
        roi: RectType = (0, 0, 0, 0),
        expected: list[str] | None = None,
        threshold: float = 0.3,
        only_rec: bool = False,
    ) -> list[OCRResult]:
        """Invoke MaaFramework's built-in OCR engine directly via Context.run_recognition_direct."""
        if isinstance(roi, Rect):
            rx, ry, rw, rh = int(roi.x), int(roi.y), int(roi.w), int(roi.h)
        else:
            rx, ry, rw, rh = int(roi[0]), int(roi[1]), int(roi[2]), int(roi[3])

        param = JOCR(
            expected=expected or [],
            roi=(rx, ry, rw, rh),
            threshold=threshold,
            only_rec=only_rec,
        )
        detail = context.run_recognition_direct(JRecognitionType.OCR, param, image)
        if detail is None:
            return []
        results = detail.filtered_results if expected else detail.all_results
        return [r for r in results if isinstance(r, OCRResult)]

    @classmethod
    def run_ocr_crop(
        cls,
        context: Context,
        image: np.ndarray,
        roi: tuple[int, int, int, int],
        *,
        scale: int = 1,
        max_channel: bool = False,
        only_rec: bool = False,
        pad: int = 0,
        min_score: float = 0.0,
    ) -> list[OCRResult]:
        """Crop a region, optionally enhance/upscale for small or red-on-dark UI text, and run MaaFW OCR."""
        img_h, img_w = image.shape[:2]
        x, y, w, h = roi
        x1 = max(0, min(img_w, int(x)))
        y1 = max(0, min(img_h, int(y)))
        x2 = max(x1, min(img_w, int(x + w)))
        y2 = max(y1, min(img_h, int(y + h)))
        if x2 <= x1 or y2 <= y1:
            return []

        crop = image[y1:y2, x1:x2]
        if max_channel:
            gray = crop.max(axis=2)
            crop = cv2.cvtColor(gray, cv2.COLOR_GRAY2BGR)
        if scale > 1:
            crop = cv2.resize(
                crop,
                (crop.shape[1] * scale, crop.shape[0] * scale),
                interpolation=cv2.INTER_CUBIC,
            )
        if pad > 0:
            crop = cv2.copyMakeBorder(crop, pad, pad, pad, pad, cv2.BORDER_REPLICATE)

        crop = np.ascontiguousarray(crop, dtype=np.uint8)
        results = cls.run_ocr(
            context,
            crop,
            roi=(0, 0, int(crop.shape[1]), int(crop.shape[0])),
            only_rec=only_rec,
        )
        if min_score > 0.0:
            return [r for r in results if r.score >= min_score]
        return results
