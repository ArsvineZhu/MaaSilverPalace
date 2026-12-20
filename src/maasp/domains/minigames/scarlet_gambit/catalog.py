"""Data-driven bilingual catalog loader and unknown-item logger for Scarlet Gambit.

Loads all schema-validated game catalogs (`hand_types`, `informants`, `drinks`,
`wax_seals`, `insignias` + `editions`, `characters`, `chamber_effects` + `difficulties`,
and `ui_layout`) from `resource/data/` (or `assets/resource/base/data/`) with optional
locale/custom overlay merging, OCR-resilient NFKD + whitespace-normalized bilingual
(`en_us` + `zh_cn`) lookup, description-assisted disambiguation, and JSONL logging
compatible with `scripts/catalog_diff.py`.
"""

from __future__ import annotations

import json
import re
import unicodedata
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from datetime import UTC, datetime
from functools import lru_cache
from pathlib import Path
from typing import Any, Protocol

from maasp.platform.config import PROJECT_ROOT as _REPO_ROOT

_NON_WORD_RE = re.compile(r"[^\w]+", re.UNICODE)
_WHITESPACE_RE = re.compile(r"\s+")
_NUM_TOKEN_RE = re.compile(r"\d+(?:\.\d+)?")
_CJK_RE = re.compile(r"[\u4e00-\u9fff]")


def normalize_lookup_text(text: str) -> str:
    """Normalize text for OCR-resilient bilingual matching (NFKD + strip diacritics + lowercase)."""
    if not text:
        return ""
    decomposed = unicodedata.normalize("NFKD", text)
    stripped = "".join(ch for ch in decomposed if unicodedata.category(ch) != "Mn")
    lowered = stripped.lower().replace("_", " ").replace("-", " ")
    cleaned = _NON_WORD_RE.sub(" ", lowered)
    return _WHITESPACE_RE.sub(" ", cleaned).strip()


def compact_lookup_text(text: str) -> str:
    """Space-stripped normalized form for CJK/OCR inserted-space resilience."""
    return normalize_lookup_text(text).replace(" ", "")


def _clean_for_regex(text: str) -> str:
    """NFKD-normalize and collapse whitespace while preserving punctuation for regex patterns."""
    if not text:
        return ""
    decomposed = unicodedata.normalize("NFKD", text)
    stripped = "".join(ch for ch in decomposed if unicodedata.category(ch) != "Mn")
    return _WHITESPACE_RE.sub(" ", stripped).strip()


def _detect_locale(text: str, explicit: str | None = None) -> str:
    if explicit and re.fullmatch(r"[a-z]{2}_[a-z]{2}", explicit.strip().lower()):
        return explicit.strip().lower()
    if _CJK_RE.search(text):
        return "zh_cn"
    return "en_us"


def _resolve_data_dir(base: Path | None) -> Path:
    """Resolve a resource root or direct data directory containing `hand_types.json`."""
    if base is not None:
        resolved = Path(base)
        for candidate in (
            resolved / "base" / "data",
            resolved / "data",
            resolved,
        ):
            if candidate.is_dir() and (
                (candidate / "hand_types.json").is_file()
                or (candidate / "ui_layout.json").is_file()
                or (candidate / "informants.json").is_file()
            ):
                return candidate
        return resolved / "data" if (resolved / "data").is_dir() else resolved

    for candidate in (
        _REPO_ROOT / "assets" / "resource" / "base" / "data",
        _REPO_ROOT / "resource" / "base" / "data",
        _REPO_ROOT / "resource" / "data",
        Path.cwd() / "assets" / "resource" / "base" / "data",
        Path.cwd() / "resource" / "data",
    ):
        if candidate.is_dir() and (candidate / "hand_types.json").is_file():
            return candidate
    return _REPO_ROOT / "resource" / "data"


def _deep_merge_dict(base: Mapping[str, Any], overlay: Mapping[str, Any]) -> dict[str, Any]:
    merged: dict[str, Any] = dict(base)
    for key, val in overlay.items():
        existing = merged.get(key)
        if isinstance(existing, Mapping) and isinstance(val, Mapping):
            merged[key] = _deep_merge_dict(existing, val)
        else:
            merged[key] = val
    return merged


def _merge_catalog_list(
    base_items: Sequence[Mapping[str, Any]],
    overlay_items: Sequence[Mapping[str, Any]],
) -> list[dict[str, Any]]:
    by_id: dict[str, dict[str, Any]] = {}
    order: list[str] = []
    for item in base_items:
        item_id = str(item.get("id", "")).strip()
        if not item_id:
            continue
        by_id[item_id] = dict(item)
        order.append(item_id)
    for item in overlay_items:
        item_id = str(item.get("id", "")).strip()
        if not item_id:
            continue
        if item_id in by_id:
            by_id[item_id] = _deep_merge_dict(by_id[item_id], item)
        else:
            by_id[item_id] = dict(item)
            order.append(item_id)
    return [by_id[k] for k in order]


def _load_json_doc(path: Path) -> dict[str, Any]:
    if not path.is_file():
        return {}
    raw = json.loads(path.read_text(encoding="utf-8"))
    return dict(raw) if isinstance(raw, dict) else {}


def _str_map(raw: Any) -> dict[str, str]:
    if not isinstance(raw, Mapping):
        return {}
    return {str(k): str(v) for k, v in raw.items() if isinstance(k, str) and isinstance(v, str) and v.strip()}


def _str_tuple(raw: Any) -> tuple[str, ...]:
    if not isinstance(raw, Sequence) or isinstance(raw, (str, bytes)):
        return ()
    return tuple(str(x) for x in raw if isinstance(x, str) and x.strip())


def _int_tuple(raw: Any) -> tuple[int, ...]:
    if not isinstance(raw, Sequence) or isinstance(raw, (str, bytes)):
        return ()
    out: list[int] = []
    for x in raw:
        if isinstance(x, (int, float)) and not isinstance(x, bool):
            out.append(int(x))
    return tuple(out)


def _opt_int(raw: Any) -> int | None:
    if raw is None or isinstance(raw, bool):
        return None
    if isinstance(raw, (int, float)):
        return int(raw)
    return None


def _opt_str(raw: Any) -> str | None:
    if isinstance(raw, str) and raw.strip():
        return raw.strip()
    return None


def _description_ngrams(text: str) -> set[str]:
    """Build language-agnostic tokens (ASCII words + CJK bigrams) for disambiguation."""
    norm = normalize_lookup_text(text)
    if not norm:
        return set()
    tokens: set[str] = set()
    for part in norm.split():
        if _CJK_RE.search(part):
            if len(part) == 1:
                tokens.add(part)
            else:
                for i in range(len(part) - 1):
                    tokens.add(part[i : i + 2])
        elif len(part) >= 2:
            tokens.add(part)
    return tokens


def _description_similarity(query_desc: str, entry_descs: Mapping[str, str]) -> float:
    q_grams = _description_ngrams(query_desc)
    if not q_grams or not entry_descs:
        return 0.0
    q_nums = set(_NUM_TOKEN_RE.findall(query_desc))
    best = 0.0
    for desc in entry_descs.values():
        e_grams = _description_ngrams(desc)
        if not e_grams:
            continue
        inter = len(q_grams & e_grams)
        union = len(q_grams | e_grams)
        if union == 0:
            continue
        jaccard = inter / union
        containment = inter / max(1, min(len(q_grams), len(e_grams)))
        score = 0.55 * jaccard + 0.45 * containment
        # Penalize conflicting numbers so unseen items with different numbers never collide
        e_nums = set(_NUM_TOKEN_RE.findall(desc))
        if q_nums and e_nums and q_nums != e_nums:
            score *= 0.4
        if score > best:
            best = score
    return best


class _NamedEntry(Protocol):
    @property
    def id(self) -> str: ...
    @property
    def names(self) -> Mapping[str, str]: ...
    @property
    def descriptions(self) -> Mapping[str, str]: ...
    @property
    def aliases(self) -> tuple[str, ...]: ...
    @property
    def patterns(self) -> tuple[str, ...]: ...


class _CatalogIndex[TEntry: _NamedEntry]:
    """Indexed bilingual lookup table supporting id, names, aliases, regex patterns, and disambiguation."""

    def __init__(self, entries: Sequence[TEntry]) -> None:
        self.entries: tuple[TEntry, ...] = tuple(entries)
        self.by_id: dict[str, TEntry] = {}
        self._exact_norm: dict[str, list[TEntry]] = {}
        self._compact_norm: dict[str, list[TEntry]] = {}
        self._patterns: list[tuple[re.Pattern[str], TEntry]] = []

        for entry in self.entries:
            self.by_id[entry.id] = entry
            keys = [entry.id, *entry.names.values(), *entry.aliases]
            for raw_key in keys:
                norm = normalize_lookup_text(raw_key)
                if norm:
                    bucket = self._exact_norm.setdefault(norm, [])
                    if entry not in bucket:
                        bucket.append(entry)
                comp = compact_lookup_text(raw_key)
                if comp:
                    c_bucket = self._compact_norm.setdefault(comp, [])
                    if entry not in c_bucket:
                        c_bucket.append(entry)
            for pat in entry.patterns:
                try:
                    self._patterns.append((re.compile(pat, re.IGNORECASE), entry))
                except re.error:
                    continue

    def get(self, entry_id: str) -> TEntry | None:
        return self.by_id.get(entry_id.strip().lower())

    def _disambiguate(self, candidates: Sequence[TEntry], description: str) -> TEntry:
        if len(candidates) == 1 or not description.strip():
            return candidates[0]
        return max(
            candidates,
            key=lambda e: _description_similarity(description, e.descriptions),
        )

    def find(
        self,
        query: str,
        *,
        description: str = "",
        allow_description_fallback: bool = True,
    ) -> TEntry | None:
        raw_q = query.strip()
        if not raw_q and not description.strip():
            return None

        # 1. Exact canonical id
        if raw_q:
            q_lower = raw_q.lower()
            if q_lower in self.by_id:
                return self.by_id[q_lower]

            # 2. Exact normalized match (names + aliases + id)
            norm_q = normalize_lookup_text(raw_q)
            if norm_q and norm_q in self._exact_norm:
                return self._disambiguate(self._exact_norm[norm_q], description)

            # 3. Space-stripped compact match (handles OCR split/merged characters)
            comp_q = compact_lookup_text(raw_q)
            if comp_q and comp_q in self._compact_norm:
                return self._disambiguate(self._compact_norm[comp_q], description)

            # 4. Compiled regex pattern match on NFKD-cleaned query
            cleaned_q = _clean_for_regex(raw_q)
            pattern_hits: list[tuple[int, float, TEntry]] = []
            seen_ids: set[str] = set()
            for pat, entry in self._patterns:
                m = pat.search(cleaned_q) or (pat.search(comp_q) if comp_q != cleaned_q else None)
                if m is not None and entry.id not in seen_ids:
                    seen_ids.add(entry.id)
                    span_len = m.end() - m.start()
                    desc_sim = (
                        _description_similarity(description, entry.descriptions) if description else 0.0
                    )
                    pattern_hits.append((span_len, desc_sim, entry))
            if pattern_hits:
                pattern_hits.sort(key=lambda h: (h[1], h[0]), reverse=True)
                return pattern_hits[0][2]

        # 5. Description-assisted high-confidence disambiguation (e.g., corrupted OCR name)
        if allow_description_fallback and description.strip():
            best_entry: TEntry | None = None
            best_sim = 0.0
            for entry in self.entries:
                sim = _description_similarity(description, entry.descriptions)
                if sim > best_sim:
                    best_sim = sim
                    best_entry = entry
            if best_entry is not None and best_sim >= 0.72:
                return best_entry

        return None


# ---------------------------------------------------------------------------
# Typed Catalog Entries
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class HandTypeEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    strength_rank: int
    base_chips: int
    base_integrity: int
    chips_per_level: int
    integrity_per_level: int
    drink_id: str | None = None
    shop_drink_base_power: float = 24.0

    def display_name(self, locale: str = "en_us") -> str:
        return self.names.get(locale) or self.names.get("en_us") or next(iter(self.names.values()), self.id)


@dataclass(frozen=True)
class DrinkEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    target_hand_type: str
    chips_delta: int
    integrity_delta: int
    base_cost: int = 3
    shop_base_power: float = 24.0
    verified: bool = False


@dataclass(frozen=True)
class RngEffectSpec:
    probability: float
    chips: float = 0.0
    integrity: float = 0.0
    x_integrity: float = 1.0
    insider_info: float = 0.0
    destroy_self: bool = False


@dataclass(frozen=True)
class InsigniaEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    trigger: str
    chips: float = 0.0
    integrity: float = 0.0
    x_integrity: float = 1.0
    always_scores: bool = False
    wild_suit: bool = False
    no_rank_no_suit: bool = False
    rng_effects: tuple[RngEffectSpec, ...] = ()
    verified: bool = False


@dataclass(frozen=True)
class EditionEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    applies_to: tuple[str, ...] = ("card", "informant")
    chips: float = 0.0
    integrity: float = 0.0
    x_integrity: float = 1.0
    shop_bonus_power: float = 0.0
    shop_synergy_bonus_power: float = 0.0


@dataclass(frozen=True)
class HandConditionSpec:
    mode: str  # "exact" | "includes"
    hand_types: tuple[str, ...]


@dataclass(frozen=True)
class ScalingSpec:
    stat: str  # "chips" | "integrity" | "x_integrity"
    delta: float
    initial: float = 0.0
    scope: str = "run"
    reset_on: str = "never"


@dataclass(frozen=True)
class InformantEffectSpec:
    trigger: str
    hand_condition: HandConditionSpec | None = None
    suit_filter: tuple[str, ...] = ()
    rank_filter: tuple[str, ...] = ()
    insignia_filter: tuple[str, ...] = ()
    edition_filter: tuple[str, ...] = ()
    min_distinct_ranks: int = 0
    min_played_cards: int = 0
    max_played_cards: int = 0
    min_scoring_cards: int = 0
    max_scoring_cards: int = 0
    probability: float = 1.0
    chips: float = 0.0
    integrity: float = 0.0
    x_integrity: float = 1.0
    insider_info: float = 0.0
    scaling: ScalingSpec | None = None
    max_hand_size_delta: int = 0
    extra_discards: int = 0
    extra_plays: int = 0
    adds_random_insignia: bool = False
    retriggers: int = 0
    note: str = ""


@dataclass(frozen=True)
class InformantEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    rarity: str
    base_cost: int | None
    shop_base_power: float | None
    tags: tuple[str, ...]
    effects: tuple[InformantEffectSpec, ...]
    verified: bool = False


@dataclass(frozen=True)
class WaxSealEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    base_cost: int | None
    effect_kind: str
    target_cards_min: int = 0
    target_cards_max: int = 0
    applies_insignia: str | None = None
    applies_edition: str | None = None
    target_suit: str | None = None
    rank_delta: int = 0
    insider_info_gain: int = 0
    shop_base_power: float = 20.0
    synergy_tags: tuple[str, ...] = ()
    verified: bool = False


@dataclass(frozen=True)
class CharacterEntry:
    id: str
    deck_number: int
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    starting_insider_info_bonus: int = 0
    starting_plays_delta: int = 0
    starting_discards_delta: int = 0
    starting_hand_size_delta: int = 0
    max_informants_delta: int = 0
    max_wax_seals_delta: int = 0
    starting_informant_ids: tuple[str, ...] = ()
    starting_wax_seal_ids: tuple[str, ...] = ()
    verified: bool = False

    @property
    def _all_desc_lower(self) -> str:
        return " ".join(self.descriptions.values()).lower()

    @property
    def no_face_cards(self) -> bool:
        desc = self._all_desc_lower
        return self.id == "03_lorin" or "no face cards" in desc or "0 j/q/k" in desc

    @property
    def disables_interest(self) -> bool:
        desc = self._all_desc_lower
        return self.id == "04_bentham" or "no longer gain any extra insider info" in desc

    @property
    def discards_grant_insider_info(self) -> bool:
        desc = self._all_desc_lower
        return self.id == "04_bentham" or ("remaining plays and discards" in desc and "insider info" in desc)

    @property
    def is_dual_suit_moon_feather(self) -> bool:
        desc = self._all_desc_lower
        return self.id == "06_gratia" or ("26 moon" in desc and "26 feather" in desc)

    @property
    def base_hand_size(self) -> int:
        return max(1, 8 + self.starting_hand_size_delta)

    @property
    def base_max_informants(self) -> int:
        return max(1, 5 + self.max_informants_delta)

    @property
    def base_plays(self) -> int:
        return max(1, 4 + self.starting_plays_delta)

    @property
    def base_discards(self) -> int:
        return max(0, 4 + self.starting_discards_delta)


@dataclass(frozen=True)
class ChamberEffectEntry:
    id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    victory_reward_delta: int = 0
    target_score_multiplier: float = 1.0
    plays_delta: int = 0
    discards_delta: int = 0
    hand_size_delta: int = 0
    reroll_cost_delta: int = 0
    interest_cap_delta: int = 0
    verified: bool = False


@dataclass(frozen=True)
class DifficultyEntry:
    id: str
    level: int
    roman: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    regular_rounds: int
    intrigue_reward: int | None
    has_scarlet_finale: bool
    chamber_effect_ids: tuple[str, ...]
    observed_round_targets: tuple[int, ...]
    verified: bool = False


# ---------------------------------------------------------------------------
# Entry Parsers
# ---------------------------------------------------------------------------


def _parse_hand_type(raw: Mapping[str, Any]) -> HandTypeEntry:
    return HandTypeEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        strength_rank=int(raw.get("strength_rank", 1)),
        base_chips=int(raw.get("base_chips", 0)),
        base_integrity=int(raw.get("base_integrity", 1)),
        chips_per_level=int(raw.get("chips_per_level", 0)),
        integrity_per_level=int(raw.get("integrity_per_level", 0)),
        drink_id=_opt_str(raw.get("drink_id")),
        shop_drink_base_power=float(raw.get("shop_drink_base_power", 24.0)),
    )


def _parse_drink(raw: Mapping[str, Any]) -> DrinkEntry:
    return DrinkEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        target_hand_type=str(raw.get("target_hand_type", "high_card")),
        chips_delta=int(raw.get("chips_delta", 0)),
        integrity_delta=int(raw.get("integrity_delta", 0)),
        base_cost=int(raw.get("base_cost", 3)),
        shop_base_power=float(raw.get("shop_base_power", 24.0)),
        verified=bool(raw.get("verified", False)),
    )


def _parse_insignia(raw: Mapping[str, Any]) -> InsigniaEntry:
    rng_raw = raw.get("rng_effects")
    rng_list: list[RngEffectSpec] = []
    if isinstance(rng_raw, Sequence) and not isinstance(rng_raw, (str, bytes)):
        for item in rng_raw:
            if isinstance(item, Mapping):
                rng_list.append(
                    RngEffectSpec(
                        probability=float(item.get("probability", 0.0)),
                        chips=float(item.get("chips", 0.0)),
                        integrity=float(item.get("integrity", 0.0)),
                        x_integrity=float(item.get("x_integrity", 1.0)),
                        insider_info=float(item.get("insider_info", 0.0)),
                        destroy_self=bool(item.get("destroy_self", False)),
                    )
                )
    return InsigniaEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        trigger=str(raw.get("trigger", "passive")),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        always_scores=bool(raw.get("always_scores", False)),
        wild_suit=bool(raw.get("wild_suit", False)),
        no_rank_no_suit=bool(raw.get("no_rank_no_suit", False)),
        rng_effects=tuple(rng_list),
        verified=bool(raw.get("verified", False)),
    )


def _parse_edition(raw: Mapping[str, Any]) -> EditionEntry:
    return EditionEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        applies_to=_str_tuple(raw.get("applies_to")) or ("card", "informant"),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        shop_bonus_power=float(raw.get("shop_bonus_power", 0.0)),
        shop_synergy_bonus_power=float(raw.get("shop_synergy_bonus_power", 0.0)),
    )


def _parse_informant_effect(raw: Mapping[str, Any]) -> InformantEffectSpec:
    hc_raw = raw.get("hand_condition")
    hc: HandConditionSpec | None = None
    if isinstance(hc_raw, Mapping):
        hc = HandConditionSpec(
            mode=str(hc_raw.get("mode", "includes")),
            hand_types=_str_tuple(hc_raw.get("hand_types")),
        )

    sc_raw = raw.get("scaling")
    sc: ScalingSpec | None = None
    if isinstance(sc_raw, Mapping):
        stat = str(sc_raw.get("stat", "integrity"))
        default_init = 1.0 if stat == "x_integrity" else 0.0
        sc = ScalingSpec(
            stat=stat,
            delta=float(sc_raw.get("delta", 0.0)),
            initial=float(sc_raw.get("initial", default_init)),
            scope=str(sc_raw.get("scope", "run")),
            reset_on=str(sc_raw.get("reset_on", "never")),
        )

    return InformantEffectSpec(
        trigger=str(raw.get("trigger", "passive")),
        hand_condition=hc,
        suit_filter=_str_tuple(raw.get("suit_filter")),
        rank_filter=_str_tuple(raw.get("rank_filter")),
        insignia_filter=_str_tuple(raw.get("insignia_filter")),
        edition_filter=_str_tuple(raw.get("edition_filter")),
        min_distinct_ranks=int(raw.get("min_distinct_ranks", 0)),
        min_played_cards=int(raw.get("min_played_cards", 0)),
        max_played_cards=int(raw.get("max_played_cards", 0)),
        min_scoring_cards=int(raw.get("min_scoring_cards", 0)),
        max_scoring_cards=int(raw.get("max_scoring_cards", 0)),
        probability=float(raw.get("probability", 1.0)),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        insider_info=float(raw.get("insider_info", 0.0)),
        scaling=sc,
        max_hand_size_delta=int(raw.get("max_hand_size_delta", 0)),
        extra_discards=int(raw.get("extra_discards", 0)),
        extra_plays=int(raw.get("extra_plays", 0)),
        adds_random_insignia=bool(raw.get("adds_random_insignia", False)),
        retriggers=int(raw.get("retriggers", 0)),
        note=str(raw.get("note", "")),
    )


def _parse_informant(raw: Mapping[str, Any]) -> InformantEntry:
    effs_raw = raw.get("effects", ())
    effects: list[InformantEffectSpec] = []
    if isinstance(effs_raw, Sequence) and not isinstance(effs_raw, (str, bytes)):
        for e in effs_raw:
            if isinstance(e, Mapping):
                effects.append(_parse_informant_effect(e))
    pwr_raw = raw.get("shop_base_power")
    shop_pwr = float(pwr_raw) if isinstance(pwr_raw, (int, float)) and not isinstance(pwr_raw, bool) else None
    return InformantEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        rarity=str(raw.get("rarity", "unknown")),
        base_cost=_opt_int(raw.get("base_cost")),
        shop_base_power=shop_pwr,
        tags=_str_tuple(raw.get("tags")),
        effects=tuple(effects),
        verified=bool(raw.get("verified", False)),
    )


def _parse_wax_seal(raw: Mapping[str, Any]) -> WaxSealEntry:
    return WaxSealEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        base_cost=_opt_int(raw.get("base_cost")),
        effect_kind=str(raw.get("effect_kind", "utility")),
        target_cards_min=int(raw.get("target_cards_min", 0)),
        target_cards_max=int(raw.get("target_cards_max", 0)),
        applies_insignia=_opt_str(raw.get("applies_insignia")),
        applies_edition=_opt_str(raw.get("applies_edition")),
        target_suit=_opt_str(raw.get("target_suit")),
        rank_delta=int(raw.get("rank_delta", 0)),
        insider_info_gain=int(raw.get("insider_info_gain", 0)),
        shop_base_power=float(raw.get("shop_base_power", 20.0)),
        synergy_tags=_str_tuple(raw.get("synergy_tags")),
        verified=bool(raw.get("verified", False)),
    )


def _parse_character(raw: Mapping[str, Any]) -> CharacterEntry:
    return CharacterEntry(
        id=str(raw["id"]),
        deck_number=int(raw.get("deck_number", 1)),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        starting_insider_info_bonus=int(raw.get("starting_insider_info_bonus", 0)),
        starting_plays_delta=int(raw.get("starting_plays_delta", 0)),
        starting_discards_delta=int(raw.get("starting_discards_delta", 0)),
        starting_hand_size_delta=int(raw.get("starting_hand_size_delta", 0)),
        max_informants_delta=int(raw.get("max_informants_delta", 0)),
        max_wax_seals_delta=int(raw.get("max_wax_seals_delta", 0)),
        starting_informant_ids=_str_tuple(raw.get("starting_informant_ids")),
        starting_wax_seal_ids=_str_tuple(raw.get("starting_wax_seal_ids")),
        verified=bool(raw.get("verified", False)),
    )


def _parse_chamber_effect(raw: Mapping[str, Any]) -> ChamberEffectEntry:
    return ChamberEffectEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        victory_reward_delta=int(raw.get("victory_reward_delta", 0)),
        target_score_multiplier=float(raw.get("target_score_multiplier", 1.0)),
        plays_delta=int(raw.get("plays_delta", 0)),
        discards_delta=int(raw.get("discards_delta", 0)),
        hand_size_delta=int(raw.get("hand_size_delta", 0)),
        reroll_cost_delta=int(raw.get("reroll_cost_delta", 0)),
        interest_cap_delta=int(raw.get("interest_cap_delta", 0)),
        verified=bool(raw.get("verified", False)),
    )


def _parse_difficulty(raw: Mapping[str, Any]) -> DifficultyEntry:
    return DifficultyEntry(
        id=str(raw["id"]),
        level=int(raw.get("level", 1)),
        roman=str(raw.get("roman", "I")),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        regular_rounds=int(raw.get("regular_rounds", 6)),
        intrigue_reward=_opt_int(raw.get("intrigue_reward")),
        has_scarlet_finale=bool(raw.get("has_scarlet_finale", False)),
        chamber_effect_ids=_str_tuple(raw.get("chamber_effect_ids")),
        observed_round_targets=_int_tuple(raw.get("observed_round_targets")),
        verified=bool(raw.get("verified", False)),
    )


# ---------------------------------------------------------------------------
# CatalogRegistry
# ---------------------------------------------------------------------------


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

        # Build localized suit & rarity lookup tables from ui_layout.json ocr_anchors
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
        """Load and cache the catalog registry from `resource/data/` (with optional overlay)."""
        base_dir = _resolve_data_dir(Path(resource_dir) if resource_dir is not None else None)
        ov_dir = _resolve_data_dir(Path(overlay_dir)) if overlay_dir is not None else None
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
        # Prefer explicit colon-delimited patterns first (from editions[].patterns)
        for pat, entry in self._editions._patterns:
            if pat.search(cleaned):
                return entry
        # Fallback: word-level match on names/aliases (e.g. standalone "Delight", "恐惧", "狡猾")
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
        """Resolve a localized EN/ZH suit token to its canonical suit id via `ui_layout.json`."""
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
        """Resolve a localized EN/ZH rarity token to its canonical rarity id via `ui_layout.json`."""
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
        base_doc = _load_json_doc(data_dir / filename)
        base_items = base_doc.get(root_key, [])
        items: list[dict[str, Any]] = [dict(x) for x in base_items if isinstance(x, Mapping)]
        if ov_dir is not None:
            ov_doc = _load_json_doc(ov_dir / filename)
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

    ui_layout = _load_json_doc(data_dir / "ui_layout.json")
    if ov_dir is not None:
        ov_ui = _load_json_doc(ov_dir / "ui_layout.json")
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
    """Return the cached default `CatalogRegistry` loaded from `resource/data/`."""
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
