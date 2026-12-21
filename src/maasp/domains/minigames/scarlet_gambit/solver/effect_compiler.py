from __future__ import annotations

import re
from dataclasses import dataclass
from functools import lru_cache
from pathlib import Path

from ..catalog import (
    CatalogRegistry,
    InformantEffectSpec,
    InformantEntry,
    UnknownItemLogger,
    get_default_catalog,
)
from .types import Edition, HandType, Informant, Rank, Suit

_EDITION_LINE_RE = re.compile(r"(?im)^\s*(?:fear|cunning|delight|恐惧|狡猾|[愉怵]悦)\s*[:：][^\n]*$")
_INLINE_EDITION_RE = re.compile(
    r"(?i)(?:\b(?:fear\s*:\s*\+?\s*50\s*chips?\.?|"
    r"cunning\s*:\s*\+?\s*10\s*integrity\.?|"
    r"delight\s*:\s*(?:1\.5\s*[x×]|[x×]\s*1\.5)\s*integrity\.?)|"
    r"恐惧[：:]\s*(?:传闻\s*\+?\s*50|\+?\s*50\s*传闻)|"
    r"狡猾[：:]\s*(?:可信度\s*\+?\s*10|\+?\s*10\s*可信度)|"
    r"[愉怵]悦[：:]\s*(?:可信度\s*[x×]\s*1\.5|[x×]\s*1\.5\s*可信度))"
)
_CURRENT_SCALING_RE = re.compile(
    r"(?i)(?:当前|currently)\s*(?:(传闻|chips?)|(可信度|integrity))\s*(?:(\+)\s*(\d+(?:\.\d+)?)|([x×])\s*(\d+(?:\.\d+)?))"
)


@dataclass(frozen=True)
class InformantEffect:
    """Normalized scoring behavior derived from a catalog `InformantEntry` or OCR description."""

    catalog_id: str | None = None
    tags: tuple[str, ...] = ()
    effects: tuple[InformantEffectSpec, ...] = ()

    # Summary fields used by strategy, ordering, and shop heuristics
    on_card_suit: Suit | None = None
    on_card_suits: tuple[Suit, ...] = ()
    on_card_face: bool = False
    on_card_rank: Rank | None = None
    on_card_ranks: tuple[str, ...] = ()
    on_card_any: bool = False
    on_card_chips: float = 0.0
    on_card_integrity: float = 0.0
    on_card_mult: float = 1.0
    on_card_retriggers: int = 0

    panel_chips: float = 0.0
    panel_integrity: float = 0.0
    panel_mult: float = 1.0

    requires_included_hand: HandType | None = None
    requires_exact_hand: HandType | None = None
    requires_distinct_ranks: int = 0
    min_scoring_cards: int = 0
    max_scoring_cards: int = 0
    per_non_scoring_chips: float = 0.0
    per_non_scoring_integrity: float = 0.0
    per_remaining_discard_chips: float = 0.0
    per_remaining_discard_integrity: float = 0.0

    scales_integrity: float = 0.0
    scales_chips: float = 0.0
    scales_mult: float = 0.0
    scaling_initial: float = 0.0

    is_utility_only: bool = False
    max_hand_size_delta: int = 0
    extra_discards: int = 0
    extra_plays: int = 0

    # Passive board rules
    suit_merge: bool = False
    four_card_flush_straight: bool = False
    shortcut_straight: bool = False
    all_cards_score: bool = False
    all_cards_face: bool = False

    @property
    def has_panel_additive_integrity(self) -> bool:
        return (
            self.panel_integrity > 0.0
            or self.scales_integrity > 0.0
            or self.per_non_scoring_integrity > 0.0
            or self.per_remaining_discard_integrity > 0.0
            or self.catalog_id in ("credibility_crown", "accomplice", "assassin")
        )

    @property
    def has_panel_multiplicative_integrity(self) -> bool:
        return (
            self.panel_mult > 1.0
            or self.scales_mult > 0.0
            or self.catalog_id
            in (
                "lurker",
                "completionist",
                "philanthropy",
                "mole",
                "speculator",
                "wax_seal_collector",
                "asceticism",
            )
        )


def _compile_informant_entry(entry: InformantEntry) -> InformantEffect:
    """Compile a schema-validated `InformantEntry` into an `InformantEffect` summary."""
    on_card_suits: list[Suit] = []
    on_card_ranks: list[str] = []
    on_card_face = False
    on_card_rank: Rank | None = None
    on_card_any = False
    on_card_chips = 0.0
    on_card_integrity = 0.0
    on_card_mult = 1.0
    on_card_retriggers = 0

    panel_chips = 0.0
    panel_integrity = 0.0
    panel_mult = 1.0

    req_inc: HandType | None = None
    req_exact: HandType | None = None
    req_dist = 0
    min_sc = 0
    max_sc = 0
    per_ns_chips = 0.0
    per_ns_int = 0.0
    per_disc_chips = 0.0
    per_disc_int = 0.0

    scales_int = 0.0
    scales_chips = 0.0
    scales_mult = 0.0
    scaling_init = 0.0

    hs_delta = 0
    extra_disc = 0
    extra_plays = 0

    for spec in entry.effects:
        hs_delta += spec.max_hand_size_delta
        extra_disc += spec.extra_discards
        extra_plays += spec.extra_plays
        if spec.min_distinct_ranks > req_dist:
            req_dist = spec.min_distinct_ranks
        if spec.min_scoring_cards > min_sc:
            min_sc = spec.min_scoring_cards
        if spec.max_scoring_cards > 0:
            max_sc = spec.max_scoring_cards
        if spec.hand_condition is not None and spec.hand_condition.hand_types:
            ht = HandType.parse(spec.hand_condition.hand_types[0])
            if ht is not None:
                if spec.hand_condition.mode == "exact":
                    req_exact = ht
                else:
                    req_inc = ht

        if spec.scaling is not None:
            scaling_init = spec.scaling.initial
            if spec.scaling.stat == "integrity":
                scales_int += spec.scaling.delta
            elif spec.scaling.stat == "chips":
                scales_chips += spec.scaling.delta
            elif spec.scaling.stat == "x_integrity":
                scales_mult += spec.scaling.delta

        if spec.trigger == "on_scored_card":
            for s in spec.suit_filter:
                parsed_s = Suit.parse(s)
                if parsed_s is not None and parsed_s not in on_card_suits:
                    on_card_suits.append(parsed_s)
            for rk in spec.rank_filter:
                on_card_ranks.append(rk)
                if rk == "face":
                    on_card_face = True
                elif rk not in ("even", "odd"):
                    pr = Rank.parse(rk)
                    if pr is not None and on_card_rank is None:
                        on_card_rank = pr
            if not spec.suit_filter and not spec.rank_filter and not spec.insignia_filter:
                on_card_any = True
            on_card_chips += spec.chips
            on_card_integrity += spec.integrity
            if spec.x_integrity != 1.0:
                on_card_mult *= spec.x_integrity
            on_card_retriggers += spec.retriggers
        elif spec.trigger == "per_non_scoring_card":
            per_ns_chips += spec.chips
            per_ns_int += spec.integrity
        elif spec.trigger == "per_remaining_discard":
            per_disc_chips += spec.chips
            per_disc_int += spec.integrity
        elif spec.trigger == "on_hand_played":
            panel_chips += spec.chips
            panel_integrity += spec.integrity
            if spec.x_integrity != 1.0:
                panel_mult *= spec.x_integrity

    tags_set = set(entry.tags)
    suit_merge = "suit_merge" in tags_set or entry.id == "alliance"
    four_card_fs = entry.id == "leniency"
    shortcut = entry.id == "leap"
    all_score = "all_cards_score" in tags_set or entry.id == "radiate"
    all_face = entry.id == "ensemble_cast"

    has_scoring = any(
        (
            on_card_chips > 0.0,
            on_card_integrity > 0.0,
            on_card_mult != 1.0,
            on_card_retriggers > 0,
            panel_chips > 0.0,
            panel_integrity > 0.0,
            panel_mult != 1.0,
            per_ns_chips > 0.0,
            per_ns_int > 0.0,
            per_disc_chips > 0.0,
            per_disc_int > 0.0,
            scales_int > 0.0,
            scales_chips > 0.0,
            scales_mult > 0.0,
            suit_merge,
            four_card_fs,
            shortcut,
            all_score,
            all_face,
            entry.id
            in ("credibility_crown", "higher_education", "accomplice", "assassin", "chaos_crown", "lurker"),
        )
    )

    return InformantEffect(
        catalog_id=entry.id,
        tags=entry.tags,
        effects=entry.effects,
        on_card_suit=on_card_suits[0] if on_card_suits else None,
        on_card_suits=tuple(on_card_suits),
        on_card_face=on_card_face,
        on_card_rank=on_card_rank,
        on_card_ranks=tuple(on_card_ranks),
        on_card_any=on_card_any,
        on_card_chips=on_card_chips,
        on_card_integrity=on_card_integrity,
        on_card_mult=on_card_mult,
        on_card_retriggers=on_card_retriggers,
        panel_chips=panel_chips,
        panel_integrity=panel_integrity,
        panel_mult=panel_mult,
        requires_included_hand=req_inc,
        requires_exact_hand=req_exact,
        requires_distinct_ranks=req_dist,
        min_scoring_cards=min_sc,
        max_scoring_cards=max_sc,
        per_non_scoring_chips=per_ns_chips,
        per_non_scoring_integrity=per_ns_int,
        per_remaining_discard_chips=per_disc_chips,
        per_remaining_discard_integrity=per_disc_int,
        scales_integrity=scales_int,
        scales_chips=scales_chips,
        scales_mult=scales_mult,
        scaling_initial=scaling_init,
        is_utility_only=not has_scoring,
        max_hand_size_delta=hs_delta,
        extra_discards=extra_disc,
        extra_plays=extra_plays,
        suit_merge=suit_merge,
        four_card_flush_straight=four_card_fs,
        shortcut_straight=shortcut,
        all_cards_score=all_score,
        all_cards_face=all_face,
    )


def build_known_informants(
    catalog: CatalogRegistry | None = None,
) -> dict[str, InformantEffect]:
    """Dynamically compile all cataloged Informants from `informants.json` (zero hardcoding)."""
    reg = catalog or get_default_catalog()
    out: dict[str, InformantEffect] = {}
    for entry in reg.informants.values():
        compiled = _compile_informant_entry(entry)
        out[entry.id] = compiled
        for name_val in entry.names.values():
            norm = " ".join(name_val.strip().lower().split())
            if norm:
                out[norm] = compiled
    return out


# Dynamically populated from resource/data/informants.json (zero hardcoded dicts)
KNOWN_INFORMANTS: dict[str, InformantEffect] = build_known_informants()


def detect_informant_edition(
    informant: Informant,
    *,
    catalog: CatalogRegistry | None = None,
) -> Edition:
    """Resolve an Informant's Edition from its explicit field or bilingual OCR description."""
    if informant.edition is not Edition.NONE:
        return informant.edition
    if not informant.description:
        return Edition.NONE
    reg = catalog or get_default_catalog()
    found = reg.detect_edition_in_text(informant.description)
    if found is None:
        return Edition.NONE
    try:
        return Edition(found.id)
    except ValueError:
        return Edition.NONE


def _strip_edition_text(description: str) -> str:
    text = _EDITION_LINE_RE.sub(" ", description)
    text = _INLINE_EDITION_RE.sub(" ", text)
    return " ".join(text.split())


def _extract_bonuses(text: str) -> tuple[float, float, float]:
    """Extract (+chips, +integrity, x_mult) from bilingual EN/ZH rule text."""
    chips = 0.0
    integrity = 0.0
    mult = 1.0

    # Strip "Currently / 当前..." status suffixes before summing rule deltas
    base_text = _CURRENT_SCALING_RE.sub(" ", text)

    for m in re.finditer(r"(?i)\+\s*(\d+(?:\.\d+)?)\s*(?:chips?|传闻)", base_text):
        chips += float(m.group(1))
    for m in re.finditer(r"(?i)\+\s*(\d+(?:\.\d+)?)\s*(?:integrity|可信度)", base_text):
        integrity += float(m.group(1))
    for m in re.finditer(
        r"(?i)(?:[x×]\s*(\d+(?:\.\d+)?)|(\d+(?:\.\d+)?)\s*[x×])\s*(?:integrity|可信度)",
        base_text,
    ):
        val = float(m.group(1) or m.group(2))
        if val > 0:
            mult *= val

    return chips, integrity, mult


def _parse_current_scaling_from_desc(description: str) -> tuple[float, float, float]:
    """Parse live OCR'd scaling counters like `当前可信度+16` / `当前传闻+50` / `当前可信度x1.6`."""
    chips = 0.0
    integrity = 0.0
    mult = 1.0
    for m in _CURRENT_SCALING_RE.finditer(description):
        is_chips = m.group(1) is not None
        is_add = m.group(3) is not None
        val = float(m.group(4) or m.group(6) or 0.0)
        if is_chips and is_add:
            chips = max(chips, val)
        elif not is_chips and is_add:
            integrity = max(integrity, val)
        elif not is_chips and not is_add and val > 1.0:
            mult = max(mult, val)
    return chips, integrity, mult


@lru_cache(maxsize=256)
def parse_informant_description(description: str) -> InformantEffect:
    """Bilingual (EN+ZH) rule parser fallback for uncataloged OCR'd Informant descriptions."""
    cleaned = _strip_edition_text(description)
    if not cleaned:
        return InformantEffect()

    lower = cleaned.lower()
    chips, integrity, mult = _extract_bonuses(cleaned)
    reg = get_default_catalog()

    if chips == 0.0 and integrity == 0.0 and mult == 1.0:
        hand_delta = 0
        extra_discards = 0
        m_hs = re.search(r"(?:hand\s*size|手牌上限)\s*[:：]?\s*([+-]?\d+)", lower)
        if m_hs:
            hand_delta = int(m_hs.group(1))
        m_disc = re.search(r"(?:\+\s*(\d+)\s*discards?|弃牌次数\s*\+\s*(\d+))", lower)
        if m_disc:
            extra_discards = int(m_disc.group(1) or m_disc.group(2))
        return InformantEffect(
            is_utility_only=True,
            max_hand_size_delta=hand_delta,
            extra_discards=extra_discards,
        )

    # 1. Per non-scoring card
    if any(k in lower for k in ("non-scoring", "non scoring", "unscored", "未被计分", "不参与计分")):
        return InformantEffect(
            per_non_scoring_chips=chips,
            per_non_scoring_integrity=integrity,
        )

    # 2. Per remaining discard
    if any(k in lower for k in ("remaining discard", "each discard", "每剩余", "每次弃牌")):
        return InformantEffect(
            per_remaining_discard_chips=chips,
            per_remaining_discard_integrity=integrity,
        )

    # 3. On-card triggers (face cards, suits, even/odd)
    found_suit_id = reg.find_suit(cleaned)
    found_suit = Suit(found_suit_id) if found_suit_id is not None else None
    is_on_card_phrase = any(k in lower for k in ("during scoring", "when scored", "played grant", "计分时"))
    if is_on_card_phrase or found_suit is not None or "face card" in lower or "人物传闻" in cleaned:
        if "face card" in lower or "人物传闻" in cleaned:
            return InformantEffect(
                on_card_face=True,
                on_card_ranks=("face",),
                on_card_chips=chips,
                on_card_integrity=integrity,
                on_card_mult=mult,
            )
        if found_suit is not None:
            return InformantEffect(
                on_card_suit=found_suit,
                on_card_suits=(found_suit,),
                on_card_chips=chips,
                on_card_integrity=integrity,
                on_card_mult=mult,
            )
        if is_on_card_phrase and any(k in lower for k in ("each scored card", "played cards grant", "每张")):
            return InformantEffect(
                on_card_any=True,
                on_card_chips=chips,
                on_card_integrity=integrity,
                on_card_mult=mult,
            )

    # 4. Distinct ranks condition
    m_distinct = re.search(r"(?:>=|at least|不少于)\s*(\d+)", lower)
    if any(k in lower for k in ("distinct point", "distinct rank", "点数各不相同")):
        req = int(m_distinct.group(1)) if m_distinct else 2
        return InformantEffect(
            requires_distinct_ranks=req,
            min_scoring_cards=req,
            panel_chips=chips,
            panel_integrity=integrity,
            panel_mult=mult,
        )

    # 5. Hand-type condition
    req_included: HandType | None = None
    req_exact: HandType | None = None
    detected_ht = HandType.parse(cleaned, catalog=reg)
    if detected_ht is not None:
        if any(k in lower for k in ("include", "contain", "包含")):
            req_included = detected_ht
        else:
            req_exact = detected_ht

    # 6. Permanent scaling
    if any(k in lower for k in ("permanently", "permanent", "当前可信度", "当前传闻")):
        return InformantEffect(
            requires_included_hand=req_included,
            requires_exact_hand=req_exact,
            scales_chips=chips,
            scales_integrity=integrity,
            scales_mult=(mult - 1.0) if mult > 1.0 else 0.0,
        )

    return InformantEffect(
        requires_included_hand=req_included,
        requires_exact_hand=req_exact,
        panel_chips=chips,
        panel_integrity=integrity,
        panel_mult=mult,
    )


@lru_cache(maxsize=512)
def _resolve_cached(
    catalog_id: str | None,
    name: str,
    description: str,
) -> tuple[InformantEffect, bool]:
    """Return `(InformantEffect, found_in_catalog)` cached by key."""
    reg = get_default_catalog()
    entry: InformantEntry | None = None
    if catalog_id:
        entry = reg.get_informant(catalog_id)
    if entry is None and name:
        entry = reg.find_informant(name, description=description)
    if entry is not None:
        return _compile_informant_entry(entry), True
    if description:
        return parse_informant_description(description), False
    return InformantEffect(), False


_UNKNOWN_LOGGERS: dict[str, UnknownItemLogger] = {}


def _maybe_log_unknown(
    *,
    log_path: Path | None,
    kind: str,
    name: str,
    description: str = "",
    rarity: str = "",
    price: int | None = None,
    edition: str = "",
) -> None:
    if log_path is None or not name.strip():
        return
    if name.lower().startswith("unknown "):
        return
    key = str(log_path.resolve())
    logger = _UNKNOWN_LOGGERS.get(key)
    if logger is None:
        logger = UnknownItemLogger(log_path, catalog=get_default_catalog())
        _UNKNOWN_LOGGERS[key] = logger
    logger.log(
        kind=kind,
        name=name,
        description=description,
        rarity=rarity,
        price=price,
        edition=edition,
    )


def resolve_informant_effect(
    informant: Informant,
    *,
    catalog: CatalogRegistry | None = None,
    unknown_log_path: Path | None = None,
) -> InformantEffect:
    """Resolve an Informant's declarative effect via `CatalogRegistry`, with OCR fallback."""
    if catalog is None:
        eff, found = _resolve_cached(
            informant.catalog_id,
            informant.name,
            informant.description,
        )
    else:
        entry = catalog.get_informant(informant.catalog_id) if informant.catalog_id else None
        if entry is None and informant.name:
            entry = catalog.find_informant(
                informant.name,
                description=informant.description,
            )
        if entry is not None:
            eff, found = _compile_informant_entry(entry), True
        elif informant.description:
            eff, found = parse_informant_description(informant.description), False
        else:
            eff, found = InformantEffect(), False

    if not found and unknown_log_path is not None:
        _maybe_log_unknown(
            log_path=unknown_log_path,
            kind="informant",
            name=informant.name,
            description=informant.description,
            rarity=informant.rarity,
            price=informant.cost if informant.cost > 0 else None,
            edition=informant.edition.value if informant.edition is not Edition.NONE else "",
        )
    return eff


def parse_drink_target(
    name: str,
    description: str = "",
    *,
    catalog: CatalogRegistry | None = None,
    unknown_log_path: Path | None = None,
) -> HandType | None:
    """Identify which HandType a Table Service Drink upgrades (bilingual EN+ZH)."""
    reg = catalog or get_default_catalog()
    drink = reg.find_drink(name, description=description)
    if drink is not None:
        return HandType.parse(drink.target_hand_type, catalog=reg)
    if unknown_log_path is not None and name.strip():
        _maybe_log_unknown(
            log_path=unknown_log_path,
            kind="drink",
            name=name,
            description=description,
        )
    if description:
        parsed = HandType.parse(description, catalog=reg)
        if parsed is not None:
            return parsed
    return HandType.parse(name, catalog=reg)
