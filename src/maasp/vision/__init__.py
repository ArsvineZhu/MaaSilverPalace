"""Layer 1 Vision pillar: unified single-frame visual gateway and open N-locale matching."""

from __future__ import annotations

from .engine import ColorMetric, FrameContext, RoiSpec, TemplateHit, TextHit, VisionEngine
from .locales import LocaleChain, LocaleTag, normalize_locale_tag, normalize_vision_text

__all__ = [
    "ColorMetric",
    "FrameContext",
    "LocaleChain",
    "LocaleTag",
    "RoiSpec",
    "TemplateHit",
    "TextHit",
    "VisionEngine",
    "normalize_locale_tag",
    "normalize_vision_text",
]
