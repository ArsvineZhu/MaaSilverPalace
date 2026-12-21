from __future__ import annotations

import json
import re
from collections.abc import Mapping, Sequence
from datetime import UTC, datetime
from functools import lru_cache
from pathlib import Path
from typing import Any

from .catalog_models import (
    _CJK_RE,
    ChamberEffectEntry,
    CharacterEntry,
    DifficultyEntry,
    DrinkEntry,
    EditionEntry,
    HandConditionSpec,
    HandTypeEntry,
    InformantEffectSpec,
    InformantEntry,
    InsigniaEntry,
    RngEffectSpec,
    ScalingSpec,
    WaxSealEntry,
    _CatalogIndex,
    _clean_for_regex,
    _detect_locale,
    compact_lookup_text,
    normalize_lookup_text,
)
from .catalog_models import _description_ngrams as _description_ngrams
from .catalog_models import _description_similarity as _description_similarity
from .catalog_models import _NamedEntry as _NamedEntry
from .catalog_parsers import (
    _deep_merge_dict,
    _load_catalog_doc,
    _merge_catalog_list,
    _parse_chamber_effect,
    _parse_character,
    _parse_difficulty,
    _parse_drink,
    _parse_edition,
    _parse_hand_type,
    _parse_informant,
    _parse_insignia,
    _parse_wax_seal,
    _resolve_data_dir,
)
from .catalog_parsers import _int_tuple as _int_tuple
from .catalog_parsers import _opt_int as _opt_int
from .catalog_parsers import _opt_str as _opt_str
from .catalog_parsers import _parse_informant_effect as _parse_informant_effect
from .catalog_parsers import _str_map as _str_map
from .catalog_parsers import _str_tuple as _str_tuple


class CatalogRegistry:
    """Cached, schema-backed bilingual registry for all Scarlet Gambit data catalogs."""

    def __init__(
        self,
        *,
        data_dir: Path,
        overlay_dir: Path | None,
        hand_types: Sequence[HandTypeEntry],
        informants: Sequence[InformantEntry],
        drinks: Sequence[DrinkEntry],
        wax_seals: Sequence[WaxSealEntry],
        insignias: Sequence[InsigniaEntry],
        editions: Sequence[EditionEntry],
        characters: Sequence[CharacterEntry],
        chamber_effects: Sequence[ChamberEffectEntry],
        difficulties: Sequence[DifficultyEntry],
        ui_layout: dict[str, Any],
    ) -> None:
        self.data_dir = data_dir
        self.overlay_dir = overlay_dir
        self.ui_layout = ui_layout

        self._hand_types = _CatalogIndex(hand_types)
        self._informants = _CatalogIndex(informants)
        self._drinks = _CatalogIndex(drinks)
        self._wax_seals = _CatalogIndex(wax_seals)
        self._insignias = _CatalogIndex(insignias)
        self._editions = _CatalogIndex(editions)
        self._characters = _CatalogIndex(characters)
        self._chamber_effects = _CatalogIndex(chamber_effects)
        self._difficulties = _CatalogIndex(difficulties)

        self.hand_types: dict[str, HandTypeEntry] = dict(self._hand_types.by_id)
        self.informants: dict[str, InformantEntry] = dict(self._informants.by_id)
        self.drinks: dict[str, DrinkEntry] = dict(self._drinks.by_id)
        self.wax_seals: dict[str, WaxSealEntry] = dict(self._wax_seals.by_id)
        self.insignias: dict[str, InsigniaEntry] = dict(self._insignias.by_id)
        self.editions: dict[str, EditionEntry] = dict(self._editions.by_id)
        self.characters: dict[str, CharacterEntry] = dict(self._characters.by_id)
        self.chamber_effects: dict[str, ChamberEffectEntry] = dict(self._chamber_effects.by_id)
        self.difficulties: dict[str, DifficultyEntry] = dict(self._difficulties.by_id)

        self._drinks_by_hand_type: dict[str, DrinkEntry] = {
            d.target_hand_type: d for d in self._drinks.entries
        }
        self._difficulties_by_level: dict[int, DifficultyEntry] = {
            d.level: d for d in self._difficulties.entries
        }

        # Build localized suit & rarity lookup tables from ui_layout ocr_anchors
        self._suit_tokens: dict[str, str] = {}
        self._rarity_tokens: dict[str, str] = {}
        anchors = ui_layout.get("ocr_anchors")
        if isinstance(anchors, Mapping):
            for locale_block in anchors.values():
                if not isinstance(locale_block, Mapping):
                    continue
                suits_map = locale_block.get("suits")
                if isinstance(suits_map, Mapping):
                    for tok, canonical in suits_map.items():
                        norm_tok = normalize_lookup_text(str(tok))
                        if norm_tok:
                            self._suit_tokens[norm_tok] = str(canonical)
                rarities_map = locale_block.get("rarities")
                if isinstance(rarities_map, Mapping):
                    for tok, canonical in rarities_map.items():
                        norm_tok = normalize_lookup_text(str(tok))
                        if norm_tok:
                            self._rarity_tokens[norm_tok] = str(canonical)

    @classmethod
    def load(
        cls,
        resource_dir: Path | str | None = None,
        *,
        overlay_dir: Path | str | None = None,
    ) -> CatalogRegistry:
        """Load and cache the catalog registry from ``data/scarlet_gambit/`` (with optional overlay)."""
        base_dir = _resolve_data_dir(
            Path(resource_dir) if resource_dir is not None else None,
            fallback_to_default=True,
        )
        ov_dir = (
            _resolve_data_dir(Path(overlay_dir), fallback_to_default=False)
            if overlay_dir is not None
            else None
        )
        return _load_cached_registry(
            str(base_dir.resolve()),
            str(ov_dir.resolve()) if ov_dir is not None else "",
        )

    @classmethod
    def clear_cache(cls) -> None:
        global _DEFAULT_CATALOG
        _DEFAULT_CATALOG = None
        _load_cached_registry.cache_clear()

    # -- Direct ID accessors --

    def get_hand_type(self, entry_id: str) -> HandTypeEntry | None:
        return self._hand_types.get(entry_id)

    def get_informant(self, entry_id: str) -> InformantEntry | None:
        return self._informants.get(entry_id)

    def get_drink(self, entry_id: str) -> DrinkEntry | None:
        return self._drinks.get(entry_id)

    def get_wax_seal(self, entry_id: str) -> WaxSealEntry | None:
        return self._wax_seals.get(entry_id)

    def get_insignia(self, entry_id: str) -> InsigniaEntry | None:
        return self._insignias.get(entry_id)

    def get_edition(self, entry_id: str) -> EditionEntry | None:
        return self._editions.get(entry_id)

    def get_character(self, entry_id: str) -> CharacterEntry | None:
        return self._characters.get(entry_id)

    def get_chamber_effect(self, entry_id: str) -> ChamberEffectEntry | None:
        return self._chamber_effects.get(entry_id)

    def get_difficulty(self, entry_id: str) -> DifficultyEntry | None:
        return self._difficulties.get(entry_id)

    def drink_for_hand_type(self, hand_type_id: str) -> DrinkEntry | None:
        return self._drinks_by_hand_type.get(hand_type_id)

    def difficulty_by_level(self, level: int) -> DifficultyEntry | None:
        return self._difficulties_by_level.get(int(level))

    # -- Bilingual OCR-resilient lookup with description-assisted disambiguation --

    def find_hand_type(self, query: str, *, description: str = "") -> HandTypeEntry | None:
        return self._hand_types.find(query, description=description, allow_description_fallback=False)

    def find_informant(self, query: str, *, description: str = "") -> InformantEntry | None:
        return self._informants.find(query, description=description, allow_description_fallback=True)

    def find_drink(self, query: str, *, description: str = "") -> DrinkEntry | None:
        return self._drinks.find(query, description=description, allow_description_fallback=True)

    def find_wax_seal(self, query: str, *, description: str = "") -> WaxSealEntry | None:
        return self._wax_seals.find(query, description=description, allow_description_fallback=True)

    def find_insignia(self, query: str, *, description: str = "") -> InsigniaEntry | None:
        return self._insignias.find(query, description=description, allow_description_fallback=False)

    def find_edition(self, query: str, *, description: str = "") -> EditionEntry | None:
        return self._editions.find(query, description=description, allow_description_fallback=False)

    def find_character(self, query: str, *, description: str = "") -> CharacterEntry | None:
        return self._characters.find(query, description=description, allow_description_fallback=True)

    def find_chamber_effect(self, query: str, *, description: str = "") -> ChamberEffectEntry | None:
        return self._chamber_effects.find(query, description=description, allow_description_fallback=True)

    def find_difficulty(self, query: str, *, description: str = "") -> DifficultyEntry | None:
        return self._difficulties.find(query, description=description, allow_description_fallback=False)

    def detect_edition_in_text(self, text: str) -> EditionEntry | None:
        """Scan a tooltip or OCR snippet for an Edition marker (Fear/恐惧, Cunning/狡猾, Delight/愉悦)."""
        if not text:
            return None
        cleaned = _clean_for_regex(text)
        for pat, entry in self._editions._patterns:
            if pat.search(cleaned):
                return entry
        norm = normalize_lookup_text(text)
        tokens = set(norm.split())
        for entry in self._editions.entries:
            for candidate in (entry.id, *entry.names.values(), *entry.aliases):
                c_norm = normalize_lookup_text(candidate)
                if not c_norm:
                    continue
                if _CJK_RE.search(c_norm):
                    if c_norm in norm:
                        return entry
                elif c_norm in tokens:
                    return entry
        return None

    def find_suit(self, text: str) -> str | None:
        """Resolve a localized EN/ZH suit token to its canonical suit id via ``ui_layout``."""
        norm = normalize_lookup_text(text)
        if not norm:
            return None
        if norm in self._suit_tokens:
            return self._suit_tokens[norm]
        for tok, canonical in self._suit_tokens.items():
            if _CJK_RE.search(tok):
                if tok in norm:
                    return canonical
            elif re.search(rf"\b{re.escape(tok)}\b", norm):
                return canonical
        return None

    def find_rarity(self, text: str) -> str | None:
        """Resolve a localized EN/ZH rarity token to its canonical rarity id via ``ui_layout``."""
        norm = normalize_lookup_text(text)
        if not norm:
            return None
        if norm in self._rarity_tokens:
            return self._rarity_tokens[norm]
        for tok, canonical in self._rarity_tokens.items():
            if tok in norm:
                return canonical
        return None

    def all_edition_patterns(self) -> tuple[re.Pattern[str], ...]:
        """Return compiled edition regexes from `insignias.json` for stripping edition lines."""
        return tuple(pat for pat, _ in self._editions._patterns)


@lru_cache(maxsize=8)
def _load_cached_registry(base_dir_str: str, overlay_dir_str: str) -> CatalogRegistry:
    data_dir = Path(base_dir_str)
    ov_dir = Path(overlay_dir_str) if overlay_dir_str else None

    def _load_list(filename: str, root_key: str) -> list[dict[str, Any]]:
        base_doc = _load_catalog_doc(data_dir, filename, list_key=root_key)
        base_items = base_doc.get(root_key, [])
        items: list[dict[str, Any]] = [dict(x) for x in base_items if isinstance(x, Mapping)]
        if ov_dir is not None:
            ov_doc = _load_catalog_doc(ov_dir, filename, list_key=root_key)
            ov_items = ov_doc.get(root_key, [])
            if isinstance(ov_items, Sequence) and not isinstance(ov_items, (str, bytes)):
                items = _merge_catalog_list(items, [x for x in ov_items if isinstance(x, Mapping)])
        return items

    hand_types = [_parse_hand_type(x) for x in _load_list("hand_types.json", "hand_types")]
    informants = [_parse_informant(x) for x in _load_list("informants.json", "informants")]
    drinks = [_parse_drink(x) for x in _load_list("drinks.json", "drinks")]
    wax_seals = [_parse_wax_seal(x) for x in _load_list("wax_seals.json", "wax_seals")]
    insignias = [_parse_insignia(x) for x in _load_list("insignias.json", "insignias")]
    editions = [_parse_edition(x) for x in _load_list("insignias.json", "editions")]
    characters = [_parse_character(x) for x in _load_list("characters.json", "characters")]
    chamber_effects = [
        _parse_chamber_effect(x) for x in _load_list("chamber_effects.json", "chamber_effects")
    ]
    difficulties = [_parse_difficulty(x) for x in _load_list("chamber_effects.json", "difficulties")]

    ui_layout = _load_catalog_doc(data_dir, "ui_layout.json")
    if ov_dir is not None:
        ov_ui = _load_catalog_doc(ov_dir, "ui_layout.json")
        if ov_ui:
            ui_layout = _deep_merge_dict(ui_layout, ov_ui)

    return CatalogRegistry(
        data_dir=data_dir,
        overlay_dir=ov_dir,
        hand_types=hand_types,
        informants=informants,
        drinks=drinks,
        wax_seals=wax_seals,
        insignias=insignias,
        editions=editions,
        characters=characters,
        chamber_effects=chamber_effects,
        difficulties=difficulties,
        ui_layout=ui_layout,
    )


_DEFAULT_CATALOG: CatalogRegistry | None = None


def get_default_catalog() -> CatalogRegistry:
    """Return the cached default `CatalogRegistry` loaded from `data/scarlet_gambit/`."""
    global _DEFAULT_CATALOG
    if _DEFAULT_CATALOG is None:
        _DEFAULT_CATALOG = CatalogRegistry.load()
    return _DEFAULT_CATALOG


# ---------------------------------------------------------------------------
# UnknownItemLogger (compatible with scripts/catalog_diff.py)
# ---------------------------------------------------------------------------


class UnknownItemLogger:
    """Append deduplicated uncataloged Informant/Drink/Wax Seal sightings to a JSONL file.

    Output records follow the exact schema consumed by `scripts/catalog_diff.py`:
    `kind`, `name`, `description`, `rarity`, `price`, `edition`, `locale`, `ts`.
    """

    VALID_KINDS = frozenset({"informant", "drink", "wax_seal"})

    def __init__(
        self,
        log_path: Path | str = Path("logs/unknown_items.jsonl"),
        *,
        catalog: CatalogRegistry | None = None,
    ) -> None:
        self.log_path = Path(log_path)
        self._catalog = catalog
        self._seen: set[tuple[str, str]] = set()
        self._preload_existing()

    def _preload_existing(self) -> None:
        if not self.log_path.is_file():
            return
        try:
            for line in self.log_path.read_text(encoding="utf-8").splitlines():
                stripped = line.strip()
                if not stripped:
                    continue
                rec = json.loads(stripped)
                if isinstance(rec, Mapping):
                    kind = str(rec.get("kind", "informant")).strip().lower()
                    name = normalize_lookup_text(str(rec.get("name", "")))
                    if name:
                        self._seen.add((kind, name))
        except OSError, json.JSONDecodeError:
            return

    def _is_known_in_catalog(self, kind: str, name: str) -> bool:
        if self._catalog is None:
            return False
        if kind == "informant":
            return self._catalog.find_informant(name) is not None
        if kind == "drink":
            return self._catalog.find_drink(name) is not None
        if kind == "wax_seal":
            return self._catalog.find_wax_seal(name) is not None
        return False

    def log(
        self,
        *,
        kind: str,
        name: str,
        description: str = "",
        rarity: str = "",
        price: int | None = None,
        edition: str = "",
        locale: str | None = None,
        extra: Mapping[str, Any] | None = None,
    ) -> bool:
        """Append one unknown item sighting if not already logged or known in catalog.

        Returns True when a new JSONL line was appended, False when skipped.
        """
        clean_name = name.strip()
        if not clean_name:
            return False
        norm_kind = kind.strip().lower()
        if norm_kind not in self.VALID_KINDS:
            norm_kind = "informant"

        if self._is_known_in_catalog(norm_kind, clean_name):
            return False

        dedup_key = (norm_kind, normalize_lookup_text(clean_name))
        if dedup_key in self._seen:
            return False
        self._seen.add(dedup_key)

        record: dict[str, Any] = {
            "kind": norm_kind,
            "name": clean_name,
            "description": description.strip(),
            "rarity": rarity.strip().lower(),
            "price": price,
            "edition": edition.strip().lower(),
            "locale": _detect_locale(f"{clean_name} {description}", explicit=locale),
            "ts": datetime.now(tz=UTC).isoformat(),
        }
        if extra:
            for k, v in extra.items():
                if k not in record:
                    record[k] = v

        self.log_path.parent.mkdir(parents=True, exist_ok=True)
        with self.log_path.open("a", encoding="utf-8") as fh:
            fh.write(json.dumps(record, ensure_ascii=False) + "\n")
        return True


__all__ = [
    "CatalogRegistry",
    "ChamberEffectEntry",
    "CharacterEntry",
    "DifficultyEntry",
    "DrinkEntry",
    "EditionEntry",
    "HandConditionSpec",
    "HandTypeEntry",
    "InformantEffectSpec",
    "InformantEntry",
    "InsigniaEntry",
    "RngEffectSpec",
    "ScalingSpec",
    "UnknownItemLogger",
    "WaxSealEntry",
    "compact_lookup_text",
    "get_default_catalog",
    "normalize_lookup_text",
]
