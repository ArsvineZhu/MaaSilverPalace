"""Externalized JSON loader for `data/bounties/layout.json` (zero hardcoded ROIs in Python)."""

from __future__ import annotations

import functools
import json
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_DATA_DIR, DEFAULT_RESOURCE_DIR

from .models import Box, Point

DEFAULT_BOUNTY_LAYOUT_PATH = DEFAULT_DATA_DIR / "bounties" / "layout.json"


def _to_box(raw: Any, label: str) -> Box:
    if not isinstance(raw, (list, tuple)) or len(raw) != 4:
        raise ValueError(f"Expected 4-int rect for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _to_point(raw: Any, label: str) -> Point:
    if not isinstance(raw, (list, tuple)) or len(raw) != 2:
        raise ValueError(f"Expected 2-int point for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]))


class BountyLayout:
    """Immutable 720p layout, coordinates, marker template path, and bilingual keywords."""

    def __init__(self, raw: Mapping[str, Any], *, source_path: Path | None = None) -> None:
        self._source_path = source_path
        coord = raw.get("coordinate_space", {})
        self.width = int(coord.get("width", 1280))
        self.height = int(coord.get("height", 720))
        self._marker_rel = str(raw["marker_template"])
        self._rois: dict[str, Box] = {str(k): _to_box(v, f"rois.{k}") for k, v in raw.get("rois", {}).items()}
        self._points: dict[str, Point] = {
            str(k): _to_point(v, f"click_points.{k}") for k, v in raw.get("click_points", {}).items()
        }
        self.sub_node_positions: tuple[Point, ...] = tuple(
            _to_point(pt, f"sub_node_positions[{i}]")
            for i, pt in enumerate(raw.get("sub_node_positions", []))
        )
        self._keywords: dict[str, tuple[str, ...]] = {
            str(k): tuple(str(x) for x in v) for k, v in raw.get("ocr_keywords", {}).items()
        }

    @classmethod
    def from_file(cls, path: Path | str = DEFAULT_BOUNTY_LAYOUT_PATH) -> BountyLayout:
        src = Path(path)
        doc = json.loads(src.read_text(encoding="utf-8"))
        if not isinstance(doc, Mapping):
            raise ValueError(f"Bounty layout root must be a JSON object: {src}")
        return cls(doc, source_path=src)

    @property
    def source_path(self) -> Path | None:
        return self._source_path

    @property
    def marker_template_path(self) -> Path:
        return DEFAULT_RESOURCE_DIR / "image" / self._marker_rel

    def roi(self, name: str) -> Box:
        if name not in self._rois:
            raise KeyError(f"Unknown bounty roi key: {name!r}")
        return self._rois[name]

    def click_xy(self, name: str) -> Point:
        if name not in self._points:
            raise KeyError(f"Unknown bounty click_points key: {name!r}")
        return self._points[name]

    def keywords(self, name: str) -> tuple[str, ...]:
        if name not in self._keywords:
            raise KeyError(f"Unknown bounty ocr_keywords key: {name!r}")
        return self._keywords[name]


@functools.lru_cache(maxsize=4)
def _load_cached(resolved: str) -> BountyLayout:
    return BountyLayout.from_file(resolved)


def load_bounty_layout(path: Path | str | None = None) -> BountyLayout:
    """Load and cache `data/bounties/layout.json`."""
    target = Path(path) if path is not None else DEFAULT_BOUNTY_LAYOUT_PATH
    return _load_cached(str(target.resolve()))
