from __future__ import annotations

import re
import unicodedata
from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field
from functools import lru_cache
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_RESOURCE_DIR

from ..catalog import CatalogRegistry
from ..models import GameState

RectTuple = tuple[int, int, int, int]
PointTuple = tuple[int, int]

_ROMAN_TO_INT: dict[str, int] = {
    "I": 1,
    "II": 2,
    "III": 3,
    "IV": 4,
    "V": 5,
    "VI": 6,
    "VII": 7,
    "VIII": 8,
}


def _strip_combining_marks(text: str) -> str:
    """Strip Latin/Unicode combining diacritics after NFKD (handles multilingual OCR quirks like 'Ġain')."""
    decomposed = unicodedata.normalize("NFKD", text)
    return "".join(ch for ch in decomposed if unicodedata.category(ch) != "Mn")


def normalize_ocr_text(text: str) -> str:
    """Normalize OCR text with NFKC/NFKD diacritic folding, lowercase, and collapsed whitespace."""
    cleaned = _strip_combining_marks(unicodedata.normalize("NFKC", text))
    return re.sub(r"\s+", " ", cleaned).strip().lower()


def compact_ocr_text(text: str) -> str:
    """Normalize OCR text removing all whitespace (resilient to spaceless multilingual OCR)."""
    cleaned = _strip_combining_marks(unicodedata.normalize("NFKC", text))
    return re.sub(r"\s+", "", cleaned).lower()


def _to_rect(raw: Sequence[int | float]) -> RectTuple:
    if len(raw) != 4:
        raise ValueError(f"Expected 4-element [x, y, w, h] rect, got {raw!r}")
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _to_point(raw: Sequence[int | float]) -> PointTuple:
    if len(raw) != 2:
        raise ValueError(f"Expected 2-element [x, y] point, got {raw!r}")
    return (int(raw[0]), int(raw[1]))


@dataclass(frozen=True)
class StateLayoutSpec:
    hit_box: RectTuple
    click_points: dict[str, PointTuple] = field(default_factory=dict)
    rois: dict[str, RectTuple] = field(default_factory=dict)


@dataclass(frozen=True)
class StateAnchorSpec:
    locale: str
    roi_ref: str | None
    roi: RectTuple | None
    keywords: tuple[str, ...]
    patterns: tuple[re.Pattern[str], ...]
    match_mode: str = "any"
    min_score: float = 0.45


@dataclass(frozen=True)
class LocaleOcrSpec:
    locale: str
    states: dict[str, tuple[StateAnchorSpec, ...]]
    keywords: dict[str, tuple[str, ...]]
    patterns: dict[str, re.Pattern[str]]
    rarities: dict[str, str]
    suits: dict[str, str]


@dataclass(frozen=True)
class HandGeometrySpec:
    unselected_card_w: float
    unselected_card_h: int
    unselected_card_y1: int
    selected_card_w: int
    selected_card_h: int
    selected_card_y1: int
    hand_center_x: float
    click_y: int
    max_hand_cards: int
    scan_band_roi: RectTuple
    lift_y_range: tuple[int, int]
    white_rgb_threshold: int
    rank_crop_roi: RectTuple
    mini_suit_roi: RectTuple
    center_suit_roi: RectTuple
    suit_rgb_prototypes: dict[str, tuple[float, float, float]]


@dataclass(frozen=True)
class ShopSlotSpec:
    slot_index: int
    default_kind: str
    full_box: RectTuple
    text_roi: RectTuple
    price_roi: RectTuple
    purchase_point: PointTuple


@dataclass(frozen=True)
class DifficultyButtonsSpec:
    base_x: int
    base_y: int
    stride_y: int
    count: int
    explicit_points: tuple[PointTuple, ...] = ()

    def point_for(self, difficulty: int) -> PointTuple:
        clamped = max(1, min(self.count, int(difficulty)))
        if self.explicit_points and clamped <= len(self.explicit_points):
            return self.explicit_points[clamped - 1]
        return (self.base_x, self.base_y + (clamped - 1) * self.stride_y)


@dataclass(frozen=True)
class UILayout:
    """Typed, 100% data-driven representation of resource/data/ui_layout.json."""

    width: int
    height: int
    states: dict[str, StateLayoutSpec]
    buttons: dict[str, PointTuple]
    rois: dict[str, RectTuple]
    hand_geometry: HandGeometrySpec
    shop_slots: tuple[ShopSlotSpec, ...]
    informant_slots: dict[str, tuple[PointTuple, ...]]
    wax_seal_slots_board: tuple[PointTuple, ...]
    wax_seal_popup_sell: PointTuple
    wax_seal_popup_use: PointTuple
    difficulty_buttons: DifficultyButtonsSpec
    timings_ms: dict[str, int]
    ocr_anchors: dict[str, LocaleOcrSpec]
    preferred_locale: str | None = None

    @property
    def ordered_locales(self) -> tuple[str, ...]:
        keys = list(self.ocr_anchors.keys())
        if self.preferred_locale and self.preferred_locale in keys:
            keys.remove(self.preferred_locale)
            keys.insert(0, self.preferred_locale)
        return tuple(keys)

    @classmethod
    def from_dict(cls, raw: Mapping[str, Any], *, preferred_locale: str | None = None) -> UILayout:
        coord = raw.get("coordinate_space", {})
        width = int(coord.get("width", 1280))
        height = int(coord.get("height", 720))

        states: dict[str, StateLayoutSpec] = {}
        for st_name, st_raw in raw.get("states", {}).items():
            states[str(st_name)] = StateLayoutSpec(
                hit_box=_to_rect(st_raw["hit_box"]),
                click_points={k: _to_point(v) for k, v in st_raw.get("click_points", {}).items()},
                rois={k: _to_rect(v) for k, v in st_raw.get("rois", {}).items()},
            )

        buttons = {str(k): _to_point(v) for k, v in raw.get("buttons", {}).items()}
        rois = {str(k): _to_rect(v) for k, v in raw.get("rois", {}).items()}

        hg_raw = raw["hand_geometry"]
        suit_protos: dict[str, tuple[float, float, float]] = {}
        for suit_name, rgb_raw in hg_raw["suit_rgb_prototypes"].items():
            suit_protos[str(suit_name)] = (float(rgb_raw[0]), float(rgb_raw[1]), float(rgb_raw[2]))

        hand_geometry = HandGeometrySpec(
            unselected_card_w=float(hg_raw["unselected_card_w"]),
            unselected_card_h=int(hg_raw["unselected_card_h"]),
            unselected_card_y1=int(hg_raw["unselected_card_y1"]),
            selected_card_w=int(hg_raw["selected_card_w"]),
            selected_card_h=int(hg_raw["selected_card_h"]),
            selected_card_y1=int(hg_raw["selected_card_y1"]),
            hand_center_x=float(hg_raw["hand_center_x"]),
            click_y=int(hg_raw.get("click_y", 565)),
            max_hand_cards=int(hg_raw.get("max_hand_cards", 12)),
            scan_band_roi=_to_rect(hg_raw["scan_band_roi"]),
            lift_y_range=(int(hg_raw["lift_y_range"][0]), int(hg_raw["lift_y_range"][1])),
            white_rgb_threshold=int(hg_raw["white_rgb_threshold"]),
            rank_crop_roi=_to_rect(hg_raw["rank_crop_roi"]),
            mini_suit_roi=_to_rect(hg_raw["mini_suit_roi"]),
            center_suit_roi=_to_rect(hg_raw["center_suit_roi"]),
            suit_rgb_prototypes=suit_protos,
        )

        shop_slots = tuple(
            sorted(
                (
                    ShopSlotSpec(
                        slot_index=int(s["slot_index"]),
                        default_kind=str(s["default_kind"]),
                        full_box=_to_rect(s["full_box"]),
                        text_roi=_to_rect(s["text_roi"]),
                        price_roi=_to_rect(s["price_roi"]),
                        purchase_point=_to_point(s["purchase_point"]),
                    )
                    for s in raw.get("shop_slots", [])
                ),
                key=lambda s: s.slot_index,
            )
        )

        inf_raw = raw.get("informant_slots", {})
        informant_slots = {
            str(surface): tuple(_to_point(pt) for pt in pts) for surface, pts in inf_raw.items()
        }

        ws_raw = raw.get("wax_seal_slots", {})
        ws_board = tuple(_to_point(pt) for pt in ws_raw.get("board", []))
        ws_sell = _to_point(ws_raw["popup_sell"])
        ws_use = _to_point(ws_raw["popup_use"])

        db_raw = raw["difficulty_buttons"]
        difficulty_buttons = DifficultyButtonsSpec(
            base_x=int(db_raw["base_x"]),
            base_y=int(db_raw["base_y"]),
            stride_y=int(db_raw["stride_y"]),
            count=int(db_raw["count"]),
            explicit_points=tuple(_to_point(pt) for pt in db_raw.get("explicit_points", [])),
        )

        timings_ms = {str(k): int(v) for k, v in raw.get("timings_ms", {}).items()}

        ocr_anchors: dict[str, LocaleOcrSpec] = {}
        for loc, loc_raw in raw.get("ocr_anchors", {}).items():
            loc_states: dict[str, tuple[StateAnchorSpec, ...]] = {}
            for st_name, anchor_list in loc_raw.get("states", {}).items():
                specs: list[StateAnchorSpec] = []
                for a in anchor_list:
                    specs.append(
                        StateAnchorSpec(
                            locale=str(loc),
                            roi_ref=str(a["roi_ref"]) if a.get("roi_ref") else None,
                            roi=_to_rect(a["roi"]) if a.get("roi") else None,
                            keywords=tuple(str(kw) for kw in a.get("keywords", [])),
                            patterns=tuple(
                                re.compile(str(pat), re.IGNORECASE) for pat in a.get("patterns", [])
                            ),
                            match_mode=str(a.get("match_mode", "any")),
                            min_score=float(a.get("min_score", 0.45)),
                        )
                    )
                loc_states[str(st_name)] = tuple(specs)

            loc_keywords = {
                str(k): tuple(str(v) for v in vals) for k, vals in loc_raw.get("keywords", {}).items()
            }
            loc_patterns = {
                str(k): re.compile(str(pat), re.IGNORECASE) for k, pat in loc_raw.get("patterns", {}).items()
            }
            loc_rarities = {str(k).lower(): str(v) for k, v in loc_raw.get("rarities", {}).items()}
            loc_suits = {str(k).lower(): str(v) for k, v in loc_raw.get("suits", {}).items()}
            ocr_anchors[str(loc)] = LocaleOcrSpec(
                locale=str(loc),
                states=loc_states,
                keywords=loc_keywords,
                patterns=loc_patterns,
                rarities=loc_rarities,
                suits=loc_suits,
            )

        return cls(
            width=width,
            height=height,
            states=states,
            buttons=buttons,
            rois=rois,
            hand_geometry=hand_geometry,
            shop_slots=shop_slots,
            informant_slots=informant_slots,
            wax_seal_slots_board=ws_board,
            wax_seal_popup_sell=ws_sell,
            wax_seal_popup_use=ws_use,
            difficulty_buttons=difficulty_buttons,
            timings_ms=timings_ms,
            ocr_anchors=ocr_anchors,
            preferred_locale=preferred_locale,
        )

    def roi(self, key: str) -> RectTuple:
        return self.rois[key]

    def button(self, key: str) -> PointTuple:
        return self.buttons[key]

    def state_hit_box(self, state: GameState | str) -> RectTuple:
        key = str(state)
        spec = self.states.get(key)
        if spec is not None:
            return spec.hit_box
        return (0, 0, self.width, self.height)

    def state_click_point(self, state: GameState | str, name: str) -> PointTuple:
        return self.states[str(state)].click_points[name]

    def state_roi(self, state: GameState | str, name: str) -> RectTuple:
        return self.states[str(state)].rois[name]

    def difficulty_point(self, difficulty: int) -> PointTuple:
        return self.difficulty_buttons.point_for(difficulty)

    def informant_slot_points(self, surface: str = "board") -> tuple[PointTuple, ...]:
        return self.informant_slots.get(surface, ())

    def informant_slot_points_for_count(
        self,
        count: int,
        *,
        surface: str = "board",
    ) -> tuple[PointTuple, ...]:
        """Compute exact Informant slot centers for N slots (5-slot 44px vs compressed 6-slot Alf)."""
        pts = self.informant_slots.get(surface, ())
        if not pts or count <= 0:
            return ()
        if count >= len(pts):
            return pts[:count]
        x = pts[0][0]
        y_first = pts[0][1]
        y_last = pts[-1][1]
        # Fixed 220px container: <=5 slots use 44px stride; 6+ slots compress evenly into [y_first..y_last]
        stride = min(44.0, (y_last - y_first) / max(1, count - 1))
        return tuple((x, round(y_first + idx * stride)) for idx in range(count))

    def wax_seal_point(self, slot_index: int = 0, *, total_seals: int = 1) -> PointTuple:
        """Return click point for a held Wax Seal slot (single-centered vs two-side-by-side)."""
        pts = list(self.wax_seal_slots_board)
        if not pts:
            raise ValueError("ui_layout.json defines no wax_seal_slots.board points.")
        if total_seals <= 1 or len(pts) < 3:
            return pts[0]
        # ui_layout.json stores [center_single, left_of_two, right_of_two]
        idx = 1 if slot_index <= 0 else 2
        return pts[idx]

    def wax_seal_use_point(self, slot_index: int = 0, *, total_seals: int = 1) -> PointTuple:
        sx, _ = self.wax_seal_point(slot_index, total_seals=total_seals)
        return (sx, self.wax_seal_popup_use[1])

    def wax_seal_sell_point(self, slot_index: int = 0, *, total_seals: int = 1) -> PointTuple:
        sx, _ = self.wax_seal_point(slot_index, total_seals=total_seals)
        return (sx, self.wax_seal_popup_sell[1])

    def timing_s(self, key: str, default_s: float = 0.0) -> float:
        ms = self.timings_ms.get(key)
        if ms is None:
            return default_s
        return ms / 1000.0

    def all_keywords(self, key: str) -> tuple[str, ...]:
        out: list[str] = []
        for loc in self.ordered_locales:
            out.extend(self.ocr_anchors[loc].keywords.get(key, ()))
        return tuple(out)

    def match_keyword(self, text: str, key: str) -> str | None:
        compact = compact_ocr_text(text)
        if not compact:
            return None
        for kw in self.all_keywords(key):
            if compact_ocr_text(kw) in compact:
                return kw
        return None

    def match_any_keyword(self, text: str, keys: Sequence[str]) -> str | None:
        for key in keys:
            hit = self.match_keyword(text, key)
            if hit is not None:
                return hit
        return None

    def compiled_patterns(self, key: str) -> tuple[re.Pattern[str], ...]:
        out: list[re.Pattern[str]] = []
        for loc in self.ordered_locales:
            pat = self.ocr_anchors[loc].patterns.get(key)
            if pat is not None:
                out.append(pat)
        return tuple(out)

    def state_anchor_specs(
        self,
        state: GameState | str,
        roi_ref: str | None = None,
    ) -> tuple[StateAnchorSpec, ...]:
        st_key = str(state)
        specs: list[StateAnchorSpec] = []
        for loc in self.ordered_locales:
            for spec in self.ocr_anchors[loc].states.get(st_key, ()):
                if roi_ref is None or spec.roi_ref == roi_ref:
                    specs.append(spec)
        return tuple(specs)

    def match_state_anchor(
        self,
        state: GameState | str,
        roi_ref: str,
        text: str,
    ) -> list[str]:
        """Match OCR text against bilingual state anchor rules for `(state, roi_ref)`."""
        compact = compact_ocr_text(text)
        normalized = normalize_ocr_text(text)
        if not compact:
            return []

        for spec in self.state_anchor_specs(state, roi_ref=roi_ref):
            hits: list[str] = []
            for kw in spec.keywords:
                if compact_ocr_text(kw) in compact:
                    hits.append(kw)
            for pat in spec.patterns:
                if pat.search(normalized) or pat.search(compact):
                    hits.append(pat.pattern)

            if spec.match_mode == "all":
                if len(hits) >= len(spec.keywords) and spec.keywords:
                    return hits
            elif hits:
                return hits
        return []

    def match_state_anchor_keywords_all(
        self,
        state: GameState | str,
        roi_ref: str,
        text: str,
    ) -> list[str]:
        """Return every keyword matched across all locales for `(state, roi_ref)`."""
        compact = compact_ocr_text(text)
        if not compact:
            return []
        hits: list[str] = []
        for spec in self.state_anchor_specs(state, roi_ref=roi_ref):
            for kw in spec.keywords:
                if compact_ocr_text(kw) in compact and kw not in hits:
                    hits.append(kw)
        return hits

    def match_rarity(self, text: str) -> str:
        """Map localized OCR rarity token to canonical Title-Case rarity string ('Common', ...)."""
        norm = compact_ocr_text(text)
        if not norm:
            return ""
        for loc in self.ordered_locales:
            rar_map = self.ocr_anchors[loc].rarities
            for token, canonical in rar_map.items():
                tok_norm = compact_ocr_text(token)
                if norm == tok_norm:
                    return canonical.title()
                if len(tok_norm) >= 3 and tok_norm.isascii() and norm.startswith(tok_norm[:3]):
                    return canonical.title()
        return ""

    def detect_edition(
        self,
        text: str,
        extra_edition_tokens: Mapping[str, Sequence[str]] | None = None,
    ) -> str:
        """Detect card/Informant edition ('delight', 'cunning', 'fear', or 'none') from OCR text."""
        compact = compact_ocr_text(text)
        if not compact:
            return "none"
        for ed_id, kw_key in (
            ("delight", "edition_delight"),
            ("cunning", "edition_cunning"),
            ("fear", "edition_fear"),
        ):
            if self.match_keyword(text, kw_key) is not None:
                return ed_id
            if extra_edition_tokens:
                for tok in extra_edition_tokens.get(ed_id, ()):
                    if compact_ocr_text(tok) in compact:
                        return ed_id
        return "none"

    def parse_purchase_price(self, text: str) -> int | None:
        """Extract shop item price from a '9 Purchase' / '9 购买' line using locale patterns."""
        for pat in self.compiled_patterns("purchase_price"):
            m = pat.search(text)
            if m:
                return int(m.group(1))
        return None

    def parse_difficulty(self, texts: Sequence[str]) -> int | None:
        """Parse Difficulty level (1..8) from bilingual OCR texts using locale regex patterns."""
        patterns = self.compiled_patterns("difficulty_header")
        for text in texts:
            norm = normalize_ocr_text(text)
            compact = compact_ocr_text(text)
            for pat in patterns:
                match = pat.search(norm) or pat.search(compact)
                if not match:
                    continue
                token = match.group(1).strip().upper()
                if token.isdigit():
                    val = int(token)
                    if 1 <= val <= 8:
                        return val
                roman = token.replace("L", "I").replace("|", "I").replace("1", "I")
                if roman in _ROMAN_TO_INT:
                    return _ROMAN_TO_INT[roman]
        return None


def load_ui_layout_dict(
    resource_dir: Path | None = None,
    *,
    overlay_dir: Path | None = None,
) -> dict[str, Any]:
    """Load ui_layout.json directly via CatalogRegistry (with optional locale overlay dir)."""
    base_dir = Path(resource_dir) if resource_dir is not None else DEFAULT_RESOURCE_DIR
    registry = CatalogRegistry.load(base_dir, overlay_dir=overlay_dir)
    return dict(registry.ui_layout)


@lru_cache(maxsize=8)
def _cached_layout(
    resource_dir_str: str,
    overlay_dir_str: str,
    preferred_locale: str | None,
) -> UILayout:
    res = Path(resource_dir_str)
    ov = Path(overlay_dir_str) if overlay_dir_str else None
    raw = load_ui_layout_dict(res, overlay_dir=ov)
    return UILayout.from_dict(raw, preferred_locale=preferred_locale)


def load_ui_layout(
    resource_dir: Path | None = None,
    *,
    overlay_dir: Path | None = None,
    preferred_locale: str | None = None,
) -> UILayout:
    """Return cached typed UILayout loaded from CatalogRegistry (`resource/data/ui_layout.json`)."""
    res_str = str((resource_dir or DEFAULT_RESOURCE_DIR).resolve())
    ov_str = str(overlay_dir.resolve()) if overlay_dir is not None else ""
    return _cached_layout(res_str, ov_str, preferred_locale)


def load_character_specs(resource_dir: Path | None = None) -> list[dict[str, Any]]:
    """Load character definitions from CatalogRegistry (`resource/data/characters.json`)."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    return [
        {
            "id": ch.id,
            "deck_number": ch.deck_number,
            "names": dict(ch.names),
            "descriptions": dict(ch.descriptions),
            "aliases": list(ch.aliases),
            "patterns": list(ch.patterns),
            "starting_insider_info_bonus": ch.starting_insider_info_bonus,
            "starting_plays_delta": ch.starting_plays_delta,
            "starting_discards_delta": ch.starting_discards_delta,
            "starting_hand_size_delta": ch.starting_hand_size_delta,
            "max_informants_delta": ch.max_informants_delta,
            "max_wax_seals_delta": ch.max_wax_seals_delta,
        }
        for ch in registry.characters.values()
    ]


def load_difficulty_specs(resource_dir: Path | None = None) -> dict[int, dict[str, Any]]:
    """Load difficulty definitions keyed by level (1..8) from CatalogRegistry."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    return {
        diff.level: {
            "id": diff.id,
            "level": diff.level,
            "roman": diff.roman,
            "regular_rounds": diff.regular_rounds,
            "has_scarlet_finale": diff.has_scarlet_finale,
            "observed_round_targets": list(diff.observed_round_targets),
        }
        for diff in registry.difficulties.values()
    }


def load_edition_tokens(resource_dir: Path | None = None) -> dict[str, tuple[str, ...]]:
    """Load bilingual edition names/aliases from CatalogRegistry (`resource/data/insignias.json`)."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    out: dict[str, tuple[str, ...]] = {}
    for ed in registry.editions.values():
        tokens: list[str] = [ed.id, *ed.names.values(), *ed.aliases]
        out[ed.id] = tuple(dict.fromkeys(tokens))
    return out


def match_character_from_texts(
    texts: Sequence[str],
    characters: Sequence[Mapping[str, Any]],
) -> dict[str, Any] | None:
    """Resolve a character entry from bilingual Lobby OCR texts (name/pattern + passive description)."""
    joined = " ".join(t for t in texts if t.strip())
    if not joined:
        return None
    norm = normalize_ocr_text(joined)
    compact = compact_ocr_text(joined)

    # 1. Exact ID, regex patterns, names, and aliases first
    for ch in characters:
        cid = str(ch.get("id", ""))
        if cid and compact_ocr_text(cid) == compact:
            return dict(ch)
        for pat_str in ch.get("patterns", ()):
            pat = re.compile(str(pat_str), re.IGNORECASE)
            if pat.search(norm) or pat.search(compact):
                return dict(ch)
        names = ch.get("names", {})
        if isinstance(names, Mapping):
            for name_val in names.values():
                nv = compact_ocr_text(str(name_val))
                if nv and nv in compact:
                    return dict(ch)
        for alias in ch.get("aliases", ()):
            av = compact_ocr_text(str(alias))
            if av and av in compact:
                return dict(ch)

    # 2. Fallback: passive description overlap (handles bright portrait backgrounds obscuring title, e.g. 02 Alf)
    ocr_tokens = {
        tok for tok in re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+", norm) if len(tok) >= 3 or not tok.isascii()
    }
    best_char: dict[str, Any] | None = None
    best_score = 0.0
    for ch in characters:
        descs = ch.get("descriptions", {})
        if not isinstance(descs, Mapping):
            continue
        for desc_val in descs.values():
            desc_norm = normalize_ocr_text(str(desc_val))
            desc_compact = compact_ocr_text(str(desc_val))
            if not desc_compact:
                continue
            # Direct phrase match across 12+ character spans
            overlap_chars = 0
            for raw_line in texts:
                line_c = compact_ocr_text(raw_line)
                if len(line_c) >= 6 and line_c in desc_compact:
                    overlap_chars += len(line_c)
            desc_tokens = {
                tok
                for tok in re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+", desc_norm)
                if len(tok) >= 3 or not tok.isascii()
            }
            shared = len(ocr_tokens & desc_tokens)
            score = overlap_chars * 2.0 + shared * 3.0
            if score > best_score:
                best_score = score
                best_char = dict(ch)

    if best_char is not None and best_score >= 12.0:
        return best_char
    return None


def resolve_character_spec(
    query: str | int | None,
    characters: Sequence[Mapping[str, Any]],
) -> dict[str, Any] | None:
    """Resolve CLI/option character query (1..6, '05_argos', 'Argos', '阿芙', etc.) to character spec."""
    if query is None:
        return None
    if isinstance(query, int):
        for ch in characters:
            if int(ch.get("deck_number", -1)) == query:
                return dict(ch)
        return None

    raw = str(query).strip()
    if not raw or raw.lower() == "auto":
        return None
    if raw.isdigit():
        return resolve_character_spec(int(raw), characters)

    norm = compact_ocr_text(raw)
    for ch in characters:
        if compact_ocr_text(str(ch.get("id", ""))) == norm:
            return dict(ch)
    return match_character_from_texts([raw], characters)
