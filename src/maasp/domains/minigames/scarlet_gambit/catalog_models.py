from __future__ import annotations

import re
import unicodedata
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Protocol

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
