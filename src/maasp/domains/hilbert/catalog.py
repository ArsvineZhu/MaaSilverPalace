"""Externalized JSON loader for `data/hilbert/layout.json` (zero hardcoded ROIs in Python)."""

from __future__ import annotations

import functools
import json
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_DATA_DIR, DEFAULT_RESOURCE_DIR

from .models import Box, Point

DEFAULT_HILBERT_LAYOUT_PATH = DEFAULT_DATA_DIR / "hilbert" / "layout.json"


def _to_box(raw: Any, label: str) -> Box:
    if not isinstance(raw, (list, tuple)) or len(raw) != 4:
        raise ValueError(f"Expected 4-int rect for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _to_point(raw: Any, label: str) -> Point:
    if not isinstance(raw, (list, tuple)) or len(raw) != 2:
        raise ValueError(f"Expected 2-int point for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]))


class HilbertLayout:
    """Immutable 720p layout, coordinates, and bilingual OCR keywords for Hilbert Hotel."""

    def __init__(self, raw: Mapping[str, Any], *, source_path: Path | None = None) -> None:
        self._source_path = source_path
        coord = raw.get("coordinate_space", {})
        self.width = int(coord.get("width", 1280))
        self.height = int(coord.get("height", 720))
        self._templates: dict[str, str] = {str(k): str(v) for k, v in raw.get("templates", {}).items()}
        self._rois: dict[str, Box] = {str(k): _to_box(v, f"rois.{k}") for k, v in raw.get("rois", {}).items()}
        self._points: dict[str, Point] = {
            str(k): _to_point(v, f"click_points.{k}") for k, v in raw.get("click_points", {}).items()
        }
        self.tier_positions: tuple[Point, ...] = tuple(
            _to_point(pt, f"tier_positions[{i}]") for i, pt in enumerate(raw.get("tier_positions", []))
        )
        self.difficulty_positions: tuple[Point, ...] = tuple(
            _to_point(pt, f"difficulty_positions[{i}]")
            for i, pt in enumerate(raw.get("difficulty_positions", []))
        )
        self.card_positions: tuple[Point, ...] = tuple(
            _to_point(pt, f"card_positions[{i}]") for i, pt in enumerate(raw.get("card_positions", []))
        )
        self._keywords: dict[str, tuple[str, ...]] = {
            str(k): tuple(str(x) for x in v) for k, v in raw.get("ocr_keywords", {}).items()
        }

    @classmethod
    def from_file(cls, path: Path | str = DEFAULT_HILBERT_LAYOUT_PATH) -> HilbertLayout:
        src = Path(path)
        doc = json.loads(src.read_text(encoding="utf-8"))
        if not isinstance(doc, Mapping):
            raise ValueError(f"Hilbert layout root must be a JSON object: {src}")
        return cls(doc, source_path=src)

    @property
    def source_path(self) -> Path | None:
        return self._source_path

    def template_path(self, name: str) -> Path | None:
        rel = self._templates.get(name)
        return (DEFAULT_RESOURCE_DIR / "image" / rel) if rel else None

    def roi(self, name: str) -> Box:
        if name not in self._rois:
            raise KeyError(f"Unknown hilbert roi key: {name!r}")
        return self._rois[name]

    def click_xy(self, name: str) -> Point:
        if name not in self._points:
            raise KeyError(f"Unknown hilbert click_points key: {name!r}")
        return self._points[name]

    def keywords(self, name: str) -> tuple[str, ...]:
        if name not in self._keywords:
            raise KeyError(f"Unknown hilbert ocr_keywords key: {name!r}")
        return self._keywords[name]


@functools.lru_cache(maxsize=4)
def _load_cached(resolved: str) -> HilbertLayout:
    return HilbertLayout.from_file(resolved)


def load_hilbert_layout(path: Path | str | None = None) -> HilbertLayout:
    """Load and cache `data/hilbert/layout.json`."""
    target = Path(path) if path is not None else DEFAULT_HILBERT_LAYOUT_PATH
    return _load_cached(str(target.resolve()))
