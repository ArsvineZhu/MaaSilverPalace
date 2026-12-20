from __future__ import annotations

import functools
import json
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_RESOURCE_DIR

from .models import Box, EntryRoute, Point, StaminaCategoryEntry, StaminaStageEntry

DEFAULT_STAMINA_CATALOG_PATH = DEFAULT_RESOURCE_DIR / "data" / "stamina_stages.json"


def _to_box(raw: Any, label: str) -> Box:
    if not isinstance(raw, (list, tuple)) or len(raw) != 4:
        raise ValueError(f"Expected 4-int rect for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _to_point(raw: Any, label: str) -> Point:
    if not isinstance(raw, (list, tuple)) or len(raw) != 2:
        raise ValueError(f"Expected 2-int point for {label}, got {raw!r}.")
    return (int(raw[0]), int(raw[1]))


class StaminaStageCatalog:
    """Data-driven bilingual loader & lookup index for `resource/data/stamina_stages.json`.

    Zero hardcoded stage tables, pixel ROIs, click coordinates, or locale keywords live in Python.
    """

    def __init__(self, raw: Mapping[str, Any], *, source_path: Path | None = None) -> None:
        self._source_path = source_path
        self._raw = dict(raw)

        coord = raw.get("coordinate_space", {})
        self.width = int(coord.get("width", 1280))
        self.height = int(coord.get("height", 720))

        ui = raw.get("ui_layout", {})
        self._rois: dict[str, Box] = {
            str(k): _to_box(v, f"ui_layout.rois.{k}") for k, v in ui.get("rois", {}).items()
        }
        self._click_points: dict[str, Point] = {
            str(k): _to_point(v, f"ui_layout.click_points.{k}") for k, v in ui.get("click_points", {}).items()
        }

        arena_ui = ui.get("arena_ui", {})
        self._arena_rois: dict[str, Box] = {
            str(k): _to_box(v, f"ui_layout.arena_ui.rois.{k}") for k, v in arena_ui.get("rois", {}).items()
        }
        self._arena_click_points: dict[str, Point] = {
            str(k): _to_point(v, f"ui_layout.arena_ui.click_points.{k}")
            for k, v in arena_ui.get("click_points", {}).items()
        }
        self._arena_keywords: dict[str, tuple[str, ...]] = {
            str(k): tuple(str(item) for item in v) for k, v in arena_ui.get("ocr_keywords", {}).items()
        }

        categories: list[StaminaCategoryEntry] = []
        cat_by_id: dict[str, StaminaCategoryEntry] = {}
        for item in raw.get("categories", []):
            entry = StaminaCategoryEntry(
                id=str(item["id"]),
                names={str(k): str(v) for k, v in item["names"].items()},
                subtitles={str(k): str(v) for k, v in item.get("subtitles", {}).items()},
                aliases=tuple(str(a) for a in item.get("aliases", [])),
                tab_roi=_to_box(item["tab_roi"], f"category.{item['id']}.tab_roi"),
                tab_click_xy=_to_point(item["tab_click_xy"], f"category.{item['id']}.tab_click_xy"),
                layout_mode=str(item["layout_mode"]),
                entry_route=EntryRoute(str(item["entry_route"])),
                default_stamina_cost=int(item["default_stamina_cost"]),
                weekly_reward_limit=(
                    int(item["weekly_reward_limit"]) if item.get("weekly_reward_limit") is not None else None
                ),
                scroll_required=bool(item.get("scroll_required", False)),
                verified=bool(item.get("verified", True)),
            )
            if entry.id in cat_by_id:
                raise ValueError(f"Duplicate stamina category id: {entry.id!r}")
            categories.append(entry)
            cat_by_id[entry.id] = entry

        stages: list[StaminaStageEntry] = []
        stage_by_id: dict[str, StaminaStageEntry] = {}
        by_category: dict[str, list[StaminaStageEntry]] = {cid: [] for cid in cat_by_id}
        for item in raw.get("stages", []):
            cat_id = str(item["category_id"])
            if cat_id not in cat_by_id:
                raise ValueError(f"Stage {item.get('id')!r} references unknown category_id {cat_id!r}.")
            stage = StaminaStageEntry(
                id=str(item["id"]),
                category_id=cat_id,
                names={str(k): str(v) for k, v in item["names"].items()},
                descriptions={str(k): str(v) for k, v in item.get("descriptions", {}).items()},
                aliases=tuple(str(a) for a in item.get("aliases", [])),
                patterns=tuple(str(p) for p in item.get("patterns", [])),
                stamina_cost=int(item["stamina_cost"]),
                drop_tags=tuple(str(t) for t in item["drop_tags"]),
                entry_route=EntryRoute(str(item["entry_route"])),
                weekly_reward_limit=(
                    int(item["weekly_reward_limit"]) if item.get("weekly_reward_limit") is not None else None
                ),
                card_roi=_to_box(item["card_roi"], f"stage.{item['id']}.card_roi"),
                goto_click_xy=_to_point(item["goto_click_xy"], f"stage.{item['id']}.goto_click_xy"),
                scroll_steps=int(item.get("scroll_steps", 0)),
                map_location={str(k): str(v) for k, v in item.get("map_location", {}).items()},
                verified=bool(item.get("verified", True)),
            )
            if stage.id in stage_by_id:
                raise ValueError(f"Duplicate stamina stage id: {stage.id!r}")
            stages.append(stage)
            stage_by_id[stage.id] = stage
            by_category[cat_id].append(stage)

        self._categories: tuple[StaminaCategoryEntry, ...] = tuple(categories)
        self._categories_by_id: dict[str, StaminaCategoryEntry] = cat_by_id
        self._stages: tuple[StaminaStageEntry, ...] = tuple(stages)
        self._stages_by_id: dict[str, StaminaStageEntry] = stage_by_id
        self._stages_by_category: dict[str, tuple[StaminaStageEntry, ...]] = {
            cid: tuple(items) for cid, items in by_category.items()
        }

    @classmethod
    def from_file(cls, path: Path | str = DEFAULT_STAMINA_CATALOG_PATH) -> StaminaStageCatalog:
        src = Path(path)
        raw = json.loads(src.read_text(encoding="utf-8"))
        if not isinstance(raw, dict):
            raise ValueError(f"Stamina catalog root must be a JSON object: {src}")
        return cls(raw, source_path=src)

    @property
    def source_path(self) -> Path | None:
        return self._source_path

    @property
    def categories(self) -> tuple[StaminaCategoryEntry, ...]:
        return self._categories

    @property
    def stages(self) -> tuple[StaminaStageEntry, ...]:
        return self._stages

    def ui_roi(self, name: str) -> Box:
        if name not in self._rois:
            raise KeyError(f"Unknown stamina ui_layout.rois key: {name!r}")
        return self._rois[name]

    def ui_click_xy(self, name: str) -> Point:
        if name not in self._click_points:
            raise KeyError(f"Unknown stamina ui_layout.click_points key: {name!r}")
        return self._click_points[name]

    def arena_roi(self, name: str) -> Box:
        if name not in self._arena_rois:
            raise KeyError(f"Unknown stamina arena_ui.rois key: {name!r}")
        return self._arena_rois[name]

    def arena_click_xy(self, name: str) -> Point:
        if name not in self._arena_click_points:
            raise KeyError(f"Unknown stamina arena_ui.click_points key: {name!r}")
        return self._arena_click_points[name]

    def arena_keywords(self, state_key: str) -> tuple[str, ...]:
        if state_key not in self._arena_keywords:
            raise KeyError(f"Unknown stamina arena_ui.ocr_keywords key: {state_key!r}")
        return self._arena_keywords[state_key]

    def get_category(self, query: str) -> StaminaCategoryEntry:
        """Resolve category by canonical ID, localized name, or alias."""
        if query in self._categories_by_id:
            return self._categories_by_id[query]
        for cat in self._categories:
            if cat.matches_query(query):
                return cat
        valid = ", ".join(c.id for c in self._categories)
        raise KeyError(f"Unknown stamina category {query!r}. Valid categories: {valid}")

    def get_stage(self, query: str) -> StaminaStageEntry:
        """Resolve stage by canonical ID, localized name, or alias."""
        if query in self._stages_by_id:
            return self._stages_by_id[query]
        for stage in self._stages:
            if stage.matches_query(query):
                return stage
        raise KeyError(f"Unknown stamina stage {query!r}.")

    def list_stages(self, category: str | None = None) -> tuple[StaminaStageEntry, ...]:
        """List all stages, or all stages belonging to a resolved category."""
        if category is None:
            return self._stages
        cat = self.get_category(category)
        return self._stages_by_category[cat.id]

    def find_by_drop_tag(self, drop_tag: str) -> tuple[StaminaStageEntry, ...]:
        """Find all stages carrying a canonical snake_case drop tag."""
        tag = drop_tag.strip().lower()
        return tuple(s for s in self._stages if tag in s.drop_tags)

    def resolve_stage(self, category: str, stage_id: str) -> StaminaStageEntry:
        """Resolve target stage from `(category, stage_id)` where `stage_id='auto'` selects category default."""
        cat = self.get_category(category)
        cleaned = stage_id.strip()
        if not cleaned or cleaned.lower() == "auto":
            stages = self._stages_by_category[cat.id]
            if not stages:
                raise KeyError(f"Category {cat.id!r} has no configured stages.")
            return stages[0]

        stage = self.get_stage(cleaned)
        if stage.category_id != cat.id:
            raise ValueError(f"Stage {stage.id!r} belongs to category {stage.category_id!r}, not {cat.id!r}.")
        return stage


@functools.lru_cache(maxsize=4)
def _load_cached_catalog(resolved_path: str) -> StaminaStageCatalog:
    return StaminaStageCatalog.from_file(resolved_path)


def load_stamina_catalog(path: Path | str | None = None) -> StaminaStageCatalog:
    """Load and cache the externalized bilingual `历练` stamina stage catalog."""
    target = Path(path) if path is not None else DEFAULT_STAMINA_CATALOG_PATH
    return _load_cached_catalog(str(target.resolve()))
