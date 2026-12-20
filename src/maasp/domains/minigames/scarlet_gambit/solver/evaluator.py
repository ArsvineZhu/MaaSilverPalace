"""Data-driven 4-step hand classifier and scoring evaluator for Scarlet Gambit.

Drives all hand base values, Insignias, Editions (`fear`, `cunning`, `delight`),
Drinks, Characters, and all 67 Informants from `CatalogRegistry` via a declarative
`effects[]` interpreter, with bilingual OCR description fallback and
`UnknownItemLogger` integration for uncataloged items.
"""

from __future__ import annotations

import re
from collections import Counter
from collections.abc import Sequence
from dataclasses import dataclass, replace
from functools import lru_cache
from pathlib import Path

from ..catalog import (
    CatalogRegistry,
    InformantEffectSpec,
    InformantEntry,
    UnknownItemLogger,
    get_default_catalog,
)
from .types import (
    Card,
    Edition,
    HandClassification,
    HandType,
    Informant,
    Insignia,
    Rank,
    RunContext,
    ScoreBreakdown,
    Suit,
)

WHEEL_RANKS: frozenset[Rank] = frozenset({Rank.ACE, Rank.TWO, Rank.THREE, Rank.FOUR, Rank.FIVE})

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


def _is_straight_ranks(
    rank_ints_sorted: list[int],
    *,
    required_len: int,
    shortcut: bool,
) -> bool:
    """Check whether sorted distinct rank integers form a Straight (regular, wheel, or Shortcut)."""
    if len(rank_ints_sorted) < required_len:
        return False
    max_gap = 2 if shortcut else 1

    # Check standard ascending runs
    run = 1
    for i in range(1, len(rank_ints_sorted)):
        diff = rank_ints_sorted[i] - rank_ints_sorted[i - 1]
        if 1 <= diff <= max_gap:
            run += 1
            if run >= required_len:
                return True
        else:
            run = 1

    # Check wheel (Ace counts as 1)
    if int(Rank.ACE) in rank_ints_sorted:
        low_sorted = sorted({1 if r == int(Rank.ACE) else r for r in rank_ints_sorted})
        run = 1
        for i in range(1, len(low_sorted)):
            diff = low_sorted[i] - low_sorted[i - 1]
            if 1 <= diff <= max_gap:
                run += 1
                if run >= required_len:
                    return True
            else:
                run = 1
    return False


def classify_hand(
    cards: Sequence[Card],
    *,
    suit_merge: bool = False,
    four_card_flush_straight: bool = False,
    shortcut_straight: bool = False,
    all_cards_score: bool = False,
) -> HandClassification:
    """Classify 1..5 played cards into one of the 9 Scarlet Gambit hand types.

    Supports base rules plus passive Informant modifiers (`alliance` suit merge,
    `leniency` 4-card Flush/Straight, `leap` Shortcut straights, `radiate` Splash).
    """
    n = len(cards)
    if n < 1 or n > 5:
        raise ValueError(f"A played hand must contain 1..5 cards, got {n}")

    # Fast path for standard rules with no Chaos/Morph/special Insignias (99% of subsets)
    if not (suit_merge or four_card_flush_straight or shortcut_straight or all_cards_score):
        all_plain = True
        for c in cards:
            if c.insignia is not Insignia.NONE or c.rank is None or c.suit is None:
                all_plain = False
                break
        if all_plain:
            return _classify_hand_plain(cards, n)

    always_score_indices: list[int] = []
    regular_indices: list[int] = []
    for i, card in enumerate(cards):
        if card.is_chaos:
            always_score_indices.append(i)
        else:
            regular_indices.append(i)
            if card.always_scores:
                always_score_indices.append(i)

    if not regular_indices:
        scoring = tuple(sorted(set(always_score_indices)))
        return HandClassification(
            hand_type=HandType.HIGH_CARD,
            scoring_indices=scoring,
            non_scoring_indices=(),
            included_hands=frozenset({HandType.HIGH_CARD}),
        )

    rank_groups: dict[Rank, list[int]] = {}
    for idx in regular_indices:
        r = cards[idx].rank
        if r is not None:
            rank_groups.setdefault(r, []).append(idx)

    sorted_groups = sorted(
        rank_groups.items(),
        key=lambda kv: (len(kv[1]), int(kv[0])),
        reverse=True,
    )
    counts = [len(idxs) for _, idxs in sorted_groups]

    req_fs = 4 if four_card_flush_straight else 5

    # Flush check (supports Morph wild suit & Alliance suit merge)
    is_flush = False
    flush_indices: list[int] = []
    if len(regular_indices) >= req_fs:
        suits_to_check = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
        for suit in suits_to_check:
            matched = [idx for idx in regular_indices if cards[idx].matches_suit(suit, suit_merge=suit_merge)]
            if len(matched) >= req_fs:
                is_flush = True
                flush_indices = matched
                break

    # Straight check (broadway, wheel, optional 4-card Leniency, optional 1-gap Leap)
    is_straight = False
    straight_indices: list[int] = []
    if len(rank_groups) >= req_fs:
        rank_ints = sorted(int(r) for r in rank_groups)
        if _is_straight_ranks(rank_ints, required_len=req_fs, shortcut=shortcut_straight):
            is_straight = True
            straight_indices = list(regular_indices)

    # Included hand types (for "includes ..." Informant conditions)
    included: set[HandType] = set()
    if counts and counts[0] >= 2:
        included.add(HandType.ONE_PAIR)
    if len(counts) >= 2 and counts[0] >= 2 and counts[1] >= 2:
        included.add(HandType.TWO_PAIR)
    if counts and counts[0] >= 3:
        included.add(HandType.THREE_OF_A_KIND)
    if len(counts) >= 2 and counts[0] >= 3 and counts[1] >= 2:
        included.add(HandType.FULL_HOUSE)
    if counts and counts[0] >= 4:
        included.add(HandType.FOUR_OF_A_KIND)
    if is_flush:
        included.add(HandType.FLUSH)
    if is_straight:
        included.add(HandType.STRAIGHT)
    if is_flush and is_straight:
        included.add(HandType.STRAIGHT_FLUSH)

    # Select highest-ranking hand type and exact scoring cards
    if is_flush and is_straight:
        hand_type = HandType.STRAIGHT_FLUSH
        core_scoring = list(set(flush_indices) | set(straight_indices))
    elif counts and counts[0] >= 4:
        hand_type = HandType.FOUR_OF_A_KIND
        core_scoring = list(sorted_groups[0][1][:4])
    elif len(counts) >= 2 and counts[0] >= 3 and counts[1] >= 2:
        hand_type = HandType.FULL_HOUSE
        core_scoring = list(sorted_groups[0][1][:3]) + list(sorted_groups[1][1][:2])
    elif is_flush:
        hand_type = HandType.FLUSH
        core_scoring = flush_indices
    elif is_straight:
        hand_type = HandType.STRAIGHT
        core_scoring = straight_indices
    elif counts and counts[0] >= 3:
        hand_type = HandType.THREE_OF_A_KIND
        core_scoring = list(sorted_groups[0][1][:3])
    elif len(counts) >= 2 and counts[0] >= 2 and counts[1] >= 2:
        hand_type = HandType.TWO_PAIR
        core_scoring = list(sorted_groups[0][1][:2]) + list(sorted_groups[1][1][:2])
    elif counts and counts[0] >= 2:
        hand_type = HandType.ONE_PAIR
        core_scoring = list(sorted_groups[0][1][:2])
    else:
        hand_type = HandType.HIGH_CARD
        best_idx = max(
            regular_indices,
            key=lambda i: (
                int(r) if (r := cards[i].rank) is not None else 0,
                -i,
            ),
        )
        core_scoring = [best_idx]

    included.add(hand_type)

    if all_cards_score:
        scoring_indices = tuple(range(n))
        non_scoring_indices: tuple[int, ...] = ()
    else:
        scoring_set = set(core_scoring) | set(always_score_indices)
        scoring_indices = tuple(sorted(scoring_set))
        non_scoring_indices = tuple(i for i in range(n) if i not in scoring_set)

    return HandClassification(
        hand_type=hand_type,
        scoring_indices=scoring_indices,
        non_scoring_indices=non_scoring_indices,
        included_hands=frozenset(included),
    )


_INC_HIGH_CARD = frozenset({HandType.HIGH_CARD})
_INC_ONE_PAIR = frozenset({HandType.ONE_PAIR})
_INC_TWO_PAIR = frozenset({HandType.ONE_PAIR, HandType.TWO_PAIR})
_INC_THREE = frozenset({HandType.ONE_PAIR, HandType.THREE_OF_A_KIND})
_INC_STRAIGHT = frozenset({HandType.STRAIGHT})
_INC_FLUSH = frozenset({HandType.FLUSH})
_INC_FULL_HOUSE = frozenset(
    {HandType.ONE_PAIR, HandType.TWO_PAIR, HandType.THREE_OF_A_KIND, HandType.FULL_HOUSE}
)
_INC_FOUR = frozenset({HandType.ONE_PAIR, HandType.THREE_OF_A_KIND, HandType.FOUR_OF_A_KIND})
_INC_STRAIGHT_FLUSH = frozenset({HandType.STRAIGHT, HandType.FLUSH, HandType.STRAIGHT_FLUSH})
_ALL_5_TUPLE = (0, 1, 2, 3, 4)


def _classify_hand_plain(cards: Sequence[Card], n: int) -> HandClassification:
    """Zero-overhead fast classifier for 1..5 standard (non-Insignia) cards."""
    if n == 1:
        return HandClassification(HandType.HIGH_CARD, (0,), (), _INC_HIGH_CARD)

    rank_groups: dict[int, list[int]] = {}
    first_suit = cards[0].suit
    same_suit = n == 5
    max_rank = -1
    max_idx = 0
    min_rank = 99
    for i in range(n):
        c = cards[i]
        r_obj = c.rank
        assert r_obj is not None
        r = int(r_obj)
        if r > max_rank:
            max_rank = r
            max_idx = i
        if r < min_rank:
            min_rank = r
        if same_suit and c.suit is not first_suit:
            same_suit = False
        grp = rank_groups.get(r)
        if grp is None:
            rank_groups[r] = [i]
        else:
            grp.append(i)

    distinct = len(rank_groups)
    if distinct == n:
        # All distinct ranks: Straight Flush, Flush, Straight, or High Card
        if n == 5:
            is_straight = (max_rank - min_rank == 4) or (
                max_rank == 14
                and min_rank == 2
                and (
                    14 in rank_groups
                    and 5 in rank_groups
                    and 4 in rank_groups
                    and 3 in rank_groups
                    and 2 in rank_groups
                )
            )
            if same_suit and is_straight:
                return HandClassification(HandType.STRAIGHT_FLUSH, _ALL_5_TUPLE, (), _INC_STRAIGHT_FLUSH)
            if same_suit:
                return HandClassification(HandType.FLUSH, _ALL_5_TUPLE, (), _INC_FLUSH)
            if is_straight:
                return HandClassification(HandType.STRAIGHT, _ALL_5_TUPLE, (), _INC_STRAIGHT)
        non_sc = tuple(i for i in range(n) if i != max_idx)
        return HandClassification(HandType.HIGH_CARD, (max_idx,), non_sc, _INC_HIGH_CARD)

    # At least one duplicate rank: find top 2 groups without lambda sorting
    top1_len = 0
    top1_r = -1
    top1_idxs: list[int] = []
    top2_len = 0
    top2_r = -1
    top2_idxs: list[int] = []
    for r, idxs in rank_groups.items():
        ln = len(idxs)
        if ln > top1_len or (ln == top1_len and r > top1_r):
            top2_len, top2_r, top2_idxs = top1_len, top1_r, top1_idxs
            top1_len, top1_r, top1_idxs = ln, r, idxs
        elif ln > top2_len or (ln == top2_len and r > top2_r):
            top2_len, top2_r, top2_idxs = ln, r, idxs

    if top1_len >= 4:
        sc_set = set(top1_idxs[:4])
        sc = tuple(sorted(sc_set))
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        if same_suit:
            return HandClassification(HandType.FOUR_OF_A_KIND, sc, non_sc, _INC_FOUR | _INC_FLUSH)
        return HandClassification(HandType.FOUR_OF_A_KIND, sc, non_sc, _INC_FOUR)
    if top1_len == 3 and top2_len >= 2:
        if same_suit:
            return HandClassification(HandType.FULL_HOUSE, _ALL_5_TUPLE, (), _INC_FULL_HOUSE | _INC_FLUSH)
        return HandClassification(HandType.FULL_HOUSE, _ALL_5_TUPLE, (), _INC_FULL_HOUSE)
    if same_suit:
        inc: set[HandType] = {HandType.FLUSH, HandType.ONE_PAIR}
        if top1_len >= 3:
            inc.add(HandType.THREE_OF_A_KIND)
        if top2_len >= 2:
            inc.add(HandType.TWO_PAIR)
        return HandClassification(HandType.FLUSH, _ALL_5_TUPLE, (), frozenset(inc))
    if top1_len == 3:
        sc = tuple(top1_idxs)
        sc_set = set(top1_idxs)
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        return HandClassification(HandType.THREE_OF_A_KIND, sc, non_sc, _INC_THREE)
    if top1_len == 2 and top2_len == 2:
        sc_set = set(top1_idxs) | set(top2_idxs)
        sc = tuple(sorted(sc_set))
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        return HandClassification(HandType.TWO_PAIR, sc, non_sc, _INC_TWO_PAIR)
    sc = tuple(top1_idxs)
    sc_set = set(top1_idxs)
    non_sc = tuple(i for i in range(n) if i not in sc_set)
    return HandClassification(HandType.ONE_PAIR, sc, non_sc, _INC_ONE_PAIR)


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


# ---------------------------------------------------------------------------
# Declarative Effect Interpreter & Prepared Fast Path (Argos <10ms)
# ---------------------------------------------------------------------------


@dataclass(frozen=True, slots=True)
class _CompiledSpec:
    spec: InformantEffectSpec
    hc_exact: frozenset[HandType] | None
    hc_includes: frozenset[HandType] | None
    suits: tuple[Suit, ...]
    ranks: tuple[Rank, ...]
    wants_face: bool
    wants_even: bool
    wants_odd: bool
    unenhanced_only: bool


@dataclass(frozen=True, slots=True)
class _PreparedInformant:
    inf: Informant
    eff: InformantEffect
    compiled_specs: tuple[_CompiledSpec, ...]
    on_card_specs: tuple[_CompiledSpec, ...]
    retrigger_specs: tuple[_CompiledSpec, ...]
    panel_specs: tuple[_CompiledSpec, ...]
    ed_chips: float
    ed_integrity: float
    ed_x_integrity: float
    has_edition: bool
    acc_chips: float
    acc_integrity: float
    acc_mult: float


@dataclass(frozen=True, slots=True)
class PreparedContext:
    """Pre-resolved Informants, editions, passives, and hand values for fast batch evaluation."""

    ctx: RunContext
    catalog: CatalogRegistry
    resolved: tuple[tuple[Informant, InformantEffect, Edition], ...]
    prepared_informants: tuple[_PreparedInformant, ...]
    suit_merge: bool
    four_card_flush_straight: bool
    shortcut_straight: bool
    all_cards_score: bool
    all_cards_face: bool
    has_retriggers: bool
    has_on_card_informants: bool
    total_hand_levels_sum: int
    levels_by_type: dict[HandType, int]
    base_values_by_type: dict[HandType, tuple[int, int]]
    edition_deltas: dict[Edition, tuple[float, float, float]]


def prepare_eval_context(
    ctx: RunContext | None = None,
    *,
    catalog: CatalogRegistry | None = None,
) -> PreparedContext:
    """Resolve all RunContext Informants & passives once before evaluating hundreds of subsets."""
    run_ctx = ctx if ctx is not None else RunContext()
    reg = catalog or get_default_catalog()

    edition_deltas: dict[Edition, tuple[float, float, float]] = {}
    for ed_enum in Edition:
        if ed_enum is Edition.NONE:
            continue
        ed_entry = reg.get_edition(ed_enum.value)
        if ed_entry is not None:
            edition_deltas[ed_enum] = (ed_entry.chips, ed_entry.integrity, ed_entry.x_integrity)

    resolved_list: list[tuple[Informant, InformantEffect, Edition]] = []
    prep_infs: list[_PreparedInformant] = []
    suit_merge = False
    four_card_fs = False
    shortcut = False
    all_score = False
    all_face = False
    has_retriggers = False
    has_on_card = False

    for inf in run_ctx.informants:
        eff = resolve_informant_effect(
            inf,
            catalog=reg,
            unknown_log_path=run_ctx.unknown_items_log_path,
        )
        ed = detect_informant_edition(inf, catalog=reg)
        resolved_list.append((inf, eff, ed))

        ed_c, ed_i, ed_x = edition_deltas.get(ed, (0.0, 0.0, 1.0))
        desc_c, desc_i, desc_m = (
            _parse_current_scaling_from_desc(inf.description)
            if inf.description and ("当前" in inf.description or "currently" in inf.description.lower())
            else (0.0, 0.0, 1.0)
        )
        unenhanced_only = "unenhanced" in eff.tags
        c_specs: list[_CompiledSpec] = []
        on_c: list[_CompiledSpec] = []
        retrig: list[_CompiledSpec] = []
        panel_s: list[_CompiledSpec] = []
        for sp in eff.effects:
            hc_exact: frozenset[HandType] | None = None
            hc_inc: frozenset[HandType] | None = None
            if sp.hand_condition is not None and sp.hand_condition.hand_types:
                hts = frozenset(
                    ht
                    for raw_ht in sp.hand_condition.hand_types
                    if (ht := HandType.parse(raw_ht, catalog=reg)) is not None
                )
                if sp.hand_condition.mode == "exact":
                    hc_exact = hts
                else:
                    hc_inc = hts
            suits_t = tuple(
                s for raw_s in sp.suit_filter if (s := Suit.parse(raw_s, catalog=reg)) is not None
            )
            wants_face = "face" in sp.rank_filter
            wants_even = "even" in sp.rank_filter
            wants_odd = "odd" in sp.rank_filter
            ranks_t = tuple(
                r
                for raw_r in sp.rank_filter
                if raw_r not in ("face", "even", "odd") and (r := Rank.parse(raw_r)) is not None
            )
            cs = _CompiledSpec(
                spec=sp,
                hc_exact=hc_exact,
                hc_includes=hc_inc,
                suits=suits_t,
                ranks=ranks_t,
                wants_face=wants_face,
                wants_even=wants_even,
                wants_odd=wants_odd,
                unenhanced_only=unenhanced_only,
            )
            c_specs.append(cs)
            if sp.trigger == "on_scored_card":
                if sp.retriggers > 0:
                    retrig.append(cs)
                else:
                    on_c.append(cs)
            elif sp.trigger in ("on_hand_played", "per_non_scoring_card", "per_remaining_discard"):
                panel_s.append(cs)

        prep_infs.append(
            _PreparedInformant(
                inf=inf,
                eff=eff,
                compiled_specs=tuple(c_specs),
                on_card_specs=tuple(on_c),
                retrigger_specs=tuple(retrig),
                panel_specs=tuple(panel_s),
                ed_chips=ed_c,
                ed_integrity=ed_i,
                ed_x_integrity=ed_x,
                has_edition=ed in edition_deltas,
                acc_chips=max(inf.accumulated_chips, desc_c),
                acc_integrity=max(inf.accumulated_integrity, desc_i),
                acc_mult=max(inf.accumulated_mult, desc_m),
            )
        )

        if eff.suit_merge:
            suit_merge = True
        if eff.four_card_flush_straight:
            four_card_fs = True
        if eff.shortcut_straight:
            shortcut = True
        if eff.all_cards_score:
            all_score = True
        if eff.all_cards_face:
            all_face = True
        if eff.on_card_retriggers > 0:
            has_retriggers = True
        if (
            eff.on_card_chips != 0.0
            or eff.on_card_integrity != 0.0
            or eff.on_card_mult != 1.0
            or any(s.trigger == "on_scored_card" and s.retriggers == 0 for s in eff.effects)
        ):
            has_on_card = True

    base_map: dict[HandType, tuple[int, int]] = {}
    levels_map: dict[HandType, int] = {}
    levels_sum = 0
    for ht in HandType:
        lv = run_ctx.hand_level(ht)
        levels_map[ht] = lv
        levels_sum += lv
        base_map[ht] = ht.base_values(lv, catalog=reg)

    return PreparedContext(
        ctx=run_ctx,
        catalog=reg,
        resolved=tuple(resolved_list),
        prepared_informants=tuple(prep_infs),
        suit_merge=suit_merge,
        four_card_flush_straight=four_card_fs,
        shortcut_straight=shortcut,
        all_cards_score=all_score,
        all_cards_face=all_face,
        has_retriggers=has_retriggers,
        has_on_card_informants=has_on_card,
        total_hand_levels_sum=levels_sum,
        levels_by_type=levels_map,
        base_values_by_type=base_map,
        edition_deltas=edition_deltas,
    )


def _card_matches_spec(
    card: Card,
    spec: InformantEffectSpec,
    eff: InformantEffect,
    *,
    suit_merge: bool,
    all_cards_face: bool,
) -> bool:
    if "unenhanced" in eff.tags and (card.insignia is not Insignia.NONE or card.edition is not Edition.NONE):
        return False
    if spec.suit_filter and not any(
        (s := Suit.parse(sf)) is not None and card.matches_suit(s, suit_merge=suit_merge)
        for sf in spec.suit_filter
    ):
        return False
    if spec.rank_filter:
        if card.is_chaos or card.rank is None:
            return False
        matched_rank = False
        for rf in spec.rank_filter:
            if rf == "face":
                if card.is_face or all_cards_face:
                    matched_rank = True
                    break
            elif rf == "even":
                if card.rank.is_even:
                    matched_rank = True
                    break
            elif rf == "odd":
                if card.rank.is_odd:
                    matched_rank = True
                    break
            else:
                parsed_r = Rank.parse(rf)
                if parsed_r is not None and card.rank is parsed_r:
                    matched_rank = True
                    break
        if not matched_rank:
            return False
    if spec.insignia_filter and card.insignia.value not in spec.insignia_filter:
        return False
    return not (spec.edition_filter and card.edition.value not in spec.edition_filter)


def _card_matches_fallback_effect(
    card: Card,
    eff: InformantEffect,
    *,
    suit_merge: bool,
    all_cards_face: bool,
) -> bool:
    if eff.on_card_face and (card.is_face or (all_cards_face and not card.is_chaos)):
        return True
    if eff.on_card_suit is not None and card.matches_suit(eff.on_card_suit, suit_merge=suit_merge):
        return True
    if eff.on_card_rank is not None and not card.is_chaos and card.rank is eff.on_card_rank:
        return True
    return eff.on_card_any


def _spec_hand_condition_matches(
    spec: InformantEffectSpec,
    eff: InformantEffect,
    classification: HandClassification,
    cards: Sequence[Card],
    run_ctx: RunContext,
    *,
    suit_merge: bool,
) -> bool:
    if spec.hand_condition is not None and spec.hand_condition.hand_types:
        if spec.hand_condition.mode == "exact":
            if classification.hand_type.value not in spec.hand_condition.hand_types:
                return False
        elif not any(ht.value in spec.hand_condition.hand_types for ht in classification.included_hands):
            return False

    played_n = len(cards)
    if spec.min_played_cards > 0 and played_n < spec.min_played_cards:
        return False
    if spec.max_played_cards > 0 and played_n > spec.max_played_cards:
        return False

    scoring_n = len(classification.scoring_indices)
    if spec.min_scoring_cards > 0 and scoring_n < spec.min_scoring_cards:
        return False
    if spec.max_scoring_cards > 0 and scoring_n > spec.max_scoring_cards:
        return False

    if spec.min_distinct_ranks > 0:
        scored_regular = [
            cards[i].rank
            for i in classification.scoring_indices
            if not cards[i].is_chaos and cards[i].rank is not None
        ]
        distinct_ranks = set(scored_regular)
        if len(distinct_ranks) < spec.min_distinct_ranks:
            return False
        if "distinct_ranks" in eff.tags and len(distinct_ranks) != len(scored_regular):
            return False

    # Context-dependent catalog rules
    cid = eff.catalog_id
    if cid == "last_stand" or "final_play" in eff.tags:
        if run_ctx.plays_left > 1:
            return False
    elif cid == "desperation_crown":
        if run_ctx.discards_left < 2:
            return False
    elif cid == "stable_structure":
        if len(classification.non_scoring_indices) != 2:
            return False
    elif cid == "win_over":
        suits = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
        has_3_suit = any(
            sum(1 for c in cards if c.matches_suit(s, suit_merge=suit_merge)) >= 3 for s in suits
        )
        if not has_3_suit:
            return False

    return True


def _fallback_condition_matches(
    eff: InformantEffect,
    classification: HandClassification,
    cards: Sequence[Card],
) -> bool:
    if (
        eff.requires_included_hand is not None
        and eff.requires_included_hand not in classification.included_hands
    ):
        return False
    if eff.requires_exact_hand is not None and classification.hand_type is not eff.requires_exact_hand:
        return False
    if eff.requires_distinct_ranks > 0:
        scored_regular = [
            cards[i].rank
            for i in classification.scoring_indices
            if not cards[i].is_chaos and cards[i].rank is not None
        ]
        if len(set(scored_regular)) < eff.requires_distinct_ranks:
            return False
    return True


def _apply_edition_bonus(
    edition: Edition,
    catalog: CatalogRegistry,
    chips: float,
    integrity: float,
) -> tuple[float, float, bool]:
    if edition is Edition.NONE:
        return chips, integrity, False
    ed_entry = catalog.get_edition(edition.value)
    if ed_entry is None:
        return chips, integrity, False
    chips += ed_entry.chips
    integrity += ed_entry.integrity
    if ed_entry.x_integrity != 1.0:
        integrity *= ed_entry.x_integrity
    return chips, integrity, True


def _card_matches_compiled(
    card: Card,
    cs: _CompiledSpec,
    *,
    suit_merge: bool,
    all_cards_face: bool,
) -> bool:
    if cs.unenhanced_only and (card.insignia is not Insignia.NONE or card.edition is not Edition.NONE):
        return False
    if cs.suits and not any(card.matches_suit(s, suit_merge=suit_merge) for s in cs.suits):
        return False
    spec = cs.spec
    if spec.rank_filter:
        if card.is_chaos or card.rank is None:
            return False
        matched = (
            (cs.wants_face and (card.rank.is_face or all_cards_face))
            or (cs.wants_even and card.rank.is_even)
            or (cs.wants_odd and card.rank.is_odd)
            or (bool(cs.ranks) and card.rank in cs.ranks)
        )
        if not matched:
            return False
    if spec.insignia_filter and card.insignia.value not in spec.insignia_filter:
        return False
    return not (spec.edition_filter and card.edition.value not in spec.edition_filter)


def _compiled_hand_condition_matches(
    cs: _CompiledSpec,
    eff: InformantEffect,
    classification: HandClassification,
    cards: Sequence[Card],
    run_ctx: RunContext,
    *,
    suit_merge: bool,
) -> bool:
    if cs.hc_exact is not None and classification.hand_type not in cs.hc_exact:
        return False
    if cs.hc_includes is not None and classification.included_hands.isdisjoint(cs.hc_includes):
        return False

    spec = cs.spec
    played_n = len(cards)
    if spec.min_played_cards > 0 and played_n < spec.min_played_cards:
        return False
    if spec.max_played_cards > 0 and played_n > spec.max_played_cards:
        return False

    scoring_n = len(classification.scoring_indices)
    if spec.min_scoring_cards > 0 and scoring_n < spec.min_scoring_cards:
        return False
    if spec.max_scoring_cards > 0 and scoring_n > spec.max_scoring_cards:
        return False

    if spec.min_distinct_ranks > 0:
        scored_regular = [
            cards[i].rank
            for i in classification.scoring_indices
            if not cards[i].is_chaos and cards[i].rank is not None
        ]
        distinct_ranks = set(scored_regular)
        if len(distinct_ranks) < spec.min_distinct_ranks:
            return False
        if "distinct_ranks" in eff.tags and len(distinct_ranks) != len(scored_regular):
            return False

    cid = eff.catalog_id
    if cid == "last_stand" or "final_play" in eff.tags:
        if run_ctx.plays_left > 1:
            return False
    elif cid == "desperation_crown":
        if run_ctx.discards_left < 2:
            return False
    elif cid == "stable_structure":
        if len(classification.non_scoring_indices) != 2:
            return False
    elif cid == "win_over":
        suits = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
        has_3_suit = any(
            sum(1 for c in cards if c.matches_suit(s, suit_merge=suit_merge)) >= 3 for s in suits
        )
        if not has_3_suit:
            return False
    return True


def evaluate_hand_prepared(
    cards: Sequence[Card],
    prepared: PreparedContext,
    *,
    held_cards: Sequence[Card] | None = None,
    use_expected_rng: bool = False,
) -> ScoreBreakdown:
    """Fast 4-step evaluator using a `PreparedContext` (ideal for Argos 637-subset search)."""
    run_ctx = prepared.ctx
    reg = prepared.catalog
    prep_infs = prepared.prepared_informants
    ed_deltas = prepared.edition_deltas
    suit_merge = prepared.suit_merge
    all_cards_face = prepared.all_cards_face

    classification = classify_hand(
        cards,
        suit_merge=suit_merge,
        four_card_flush_straight=prepared.four_card_flush_straight,
        shortcut_straight=prepared.shortcut_straight,
        all_cards_score=prepared.all_cards_score,
    )
    hand_type = classification.hand_type
    level = prepared.levels_by_type[hand_type]

    # Step 1: Base Hand Value (from hand_types.json)
    base_chips_int, base_integrity_int = prepared.base_values_by_type[hand_type]
    chips = float(base_chips_int)
    integrity = float(base_integrity_int)

    triggered: list[str] = []
    triggered_seen: set[int] = set()
    scaling_gains: dict[str, float] = {}

    has_retriggers = prepared.has_retriggers
    has_on_card = prepared.has_on_card_informants

    # Step 2: Played Scoring Cards (left to right, including retriggers)
    for card_idx in classification.scoring_indices:
        card = cards[card_idx]

        retriggers = 0
        if has_retriggers:
            for pi in prep_infs:
                for cs in pi.retrigger_specs:
                    if _card_matches_compiled(card, cs, suit_merge=suit_merge, all_cards_face=all_cards_face):
                        retriggers += cs.spec.retriggers

        ins_entry = reg.get_insignia(card.insignia.value) if card.insignia is not Insignia.NONE else None
        card_ed = ed_deltas.get(card.edition) if card.edition is not Edition.NONE else None
        card_rank_chips = float(card.base_chips)

        for _trigger_iter in range(1 + retriggers):
            # 2a. Rank base chips
            chips += card_rank_chips

            # 2b. Card Insignia (100% data-driven from insignias.json)
            if ins_entry is not None and ins_entry.trigger == "on_scored_card":
                chips += ins_entry.chips
                integrity += ins_entry.integrity
                if ins_entry.x_integrity != 1.0:
                    integrity *= ins_entry.x_integrity
                if use_expected_rng and ins_entry.rng_effects:
                    for rng in ins_entry.rng_effects:
                        chips += rng.probability * rng.chips
                        integrity += rng.probability * rng.integrity
                        if rng.x_integrity != 1.0:
                            integrity *= 1.0 + rng.probability * (rng.x_integrity - 1.0)

            # 2c. Card Edition (fear +50 Chips, cunning +10 Integrity, delight x1.5 Integrity)
            if card_ed is not None:
                chips += card_ed[0]
                integrity += card_ed[1]
                if card_ed[2] != 1.0:
                    integrity *= card_ed[2]

            # 2d. On-card Informants (top to bottom)
            if has_on_card:
                for inf_idx, pi in enumerate(prep_infs):
                    matched_any = False
                    if pi.on_card_specs:
                        for cs in pi.on_card_specs:
                            if not _card_matches_compiled(
                                card, cs, suit_merge=suit_merge, all_cards_face=all_cards_face
                            ):
                                continue
                            spec = cs.spec
                            if spec.chips:
                                chips += spec.chips
                                matched_any = True
                            if spec.integrity:
                                integrity += spec.integrity
                                matched_any = True
                            if spec.x_integrity != 1.0:
                                integrity *= spec.x_integrity
                                matched_any = True
                            if (
                                spec.scaling is not None
                                and spec.scaling.stat == "x_integrity"
                                and use_expected_rng
                            ):
                                prob = 0.2 if "opportune_chance" in spec.insignia_filter else spec.probability
                                gain = spec.scaling.delta * prob
                                if gain > 0.0:
                                    scaling_gains[pi.inf.name] = scaling_gains.get(pi.inf.name, 0.0) + gain
                                    matched_any = True
                    elif not pi.compiled_specs:
                        eff = pi.eff
                        if (
                            eff.on_card_chips != 0.0
                            or eff.on_card_integrity != 0.0
                            or eff.on_card_mult != 1.0
                        ) and _card_matches_fallback_effect(
                            card,
                            eff,
                            suit_merge=suit_merge,
                            all_cards_face=all_cards_face,
                        ):
                            chips += eff.on_card_chips
                            integrity += eff.on_card_integrity
                            if eff.on_card_mult != 1.0:
                                integrity *= eff.on_card_mult
                            matched_any = True

                    if matched_any and inf_idx not in triggered_seen:
                        triggered_seen.add(inf_idx)
                        triggered.append(pi.inf.name)

    # Step 2e: Held-in-hand card Insignias (e.g., Lurk x1.5 Integrity while held)
    if held_cards:
        for hcard in held_cards:
            if hcard.insignia is Insignia.NONE:
                continue
            h_ins = reg.get_insignia(hcard.insignia.value)
            if h_ins is not None and h_ins.trigger == "on_held_card":
                chips += h_ins.chips
                integrity += h_ins.integrity
                if h_ins.x_integrity != 1.0:
                    integrity *= h_ins.x_integrity

    # Step 3: Informant Panel (top to bottom, Slots 1 -> N)
    non_scoring_count = len(classification.non_scoring_indices)
    for inf_idx, pi in enumerate(prep_infs):
        inf = pi.inf
        eff = pi.eff
        inf_triggered_now = False
        eff_acc_chips = pi.acc_chips
        eff_acc_int = pi.acc_integrity
        eff_acc_mult = pi.acc_mult

        if pi.compiled_specs:
            scaling_applied = False
            for cs in pi.panel_specs:
                spec = cs.spec
                trig = spec.trigger
                if trig == "per_non_scoring_card":
                    if spec.scaling is not None:
                        base_val = (
                            max(eff_acc_int, spec.scaling.initial)
                            if spec.scaling.stat == "integrity"
                            else max(eff_acc_chips, spec.scaling.initial)
                        )
                        gain = spec.scaling.delta * non_scoring_count
                        if gain > 0.0:
                            scaling_gains[inf.name] = scaling_gains.get(inf.name, 0.0) + gain
                        total_val = base_val + gain
                        if total_val > 0.0:
                            if spec.scaling.stat == "integrity":
                                integrity += total_val
                            elif spec.scaling.stat == "chips":
                                chips += total_val
                            inf_triggered_now = True
                        scaling_applied = True
                    elif non_scoring_count > 0:
                        chips += spec.chips * non_scoring_count
                        integrity += spec.integrity * non_scoring_count
                        inf_triggered_now = True

                elif trig == "per_remaining_discard":
                    if run_ctx.discards_left > 0:
                        chips += spec.chips * run_ctx.discards_left
                        integrity += spec.integrity * run_ctx.discards_left
                        inf_triggered_now = True

                elif trig == "on_hand_played":
                    cond_met = _compiled_hand_condition_matches(
                        cs,
                        eff,
                        classification,
                        cards,
                        run_ctx,
                        suit_merge=suit_merge,
                    )
                    if spec.scaling is not None:
                        st = spec.scaling.stat
                        if st == "integrity":
                            val = max(eff_acc_int, spec.scaling.initial)
                            if cond_met and spec.scaling.delta > 0.0:
                                val += spec.scaling.delta
                                scaling_gains[inf.name] = (
                                    scaling_gains.get(inf.name, 0.0) + spec.scaling.delta
                                )
                            if val > 0.0:
                                integrity += val
                                inf_triggered_now = True
                        elif st == "chips":
                            val = max(eff_acc_chips, spec.scaling.initial)
                            if cond_met and spec.scaling.delta > 0.0:
                                val += spec.scaling.delta
                                scaling_gains[inf.name] = (
                                    scaling_gains.get(inf.name, 0.0) + spec.scaling.delta
                                )
                            if val > 0.0:
                                chips += val
                                inf_triggered_now = True
                        elif st == "x_integrity":
                            val = max(eff_acc_mult, spec.scaling.initial)
                            if val > 1.0:
                                integrity *= val
                                inf_triggered_now = True
                        scaling_applied = True
                    elif cond_met:
                        if spec.chips:
                            chips += spec.chips
                            inf_triggered_now = True
                        if spec.integrity:
                            integrity += spec.integrity
                            inf_triggered_now = True
                        if spec.x_integrity != 1.0:
                            integrity *= spec.x_integrity
                            inf_triggered_now = True

            # Dynamic formula informants (driven by catalog_id)
            cid = eff.catalog_id
            if cid == "credibility_crown":
                integrity += float(2 * prepared.total_hand_levels_sum)
                inf_triggered_now = True
            elif cid == "higher_education":
                chips += float(15 * level)
                inf_triggered_now = True
            elif cid == "accomplice":
                integrity += float(3 * len(prep_infs))
                inf_triggered_now = True
            elif cid == "assassin":
                bonus = max(eff_acc_int, float(10 * max(0, run_ctx.destroyed_cards_count)))
                if bonus > 0.0:
                    integrity += bonus
                    inf_triggered_now = True
            elif cid == "wax_seal_collector" and not scaling_applied:
                mult_val = max(eff_acc_mult, 1.0 + 0.1 * run_ctx.wax_seals_used)
                if mult_val > 1.0:
                    integrity *= mult_val
                    inf_triggered_now = True
                    scaling_applied = True
            elif cid == "bandit" and not scaling_applied:
                c_val = max(eff_acc_chips, 20.0 * run_ctx.destroyed_cards_count)
                if c_val > 0.0:
                    chips += c_val
                    inf_triggered_now = True
                    scaling_applied = True
            elif cid == "philanthropy" and not scaling_applied:
                m_val = max(eff_acc_mult, 1.0 + 0.2 * run_ctx.added_cards_count)
                if m_val > 1.0:
                    integrity *= m_val
                    inf_triggered_now = True
                    scaling_applied = True

            if not scaling_applied:
                if eff_acc_chips > 0.0:
                    chips += eff_acc_chips
                    inf_triggered_now = True
                if eff_acc_int > 0.0:
                    integrity += eff_acc_int
                    inf_triggered_now = True
                if eff_acc_mult > 1.0:
                    integrity *= eff_acc_mult
                    inf_triggered_now = True
        else:
            # Dynamic OCR description fallback path
            if eff.scales_integrity > 0.0 or eff.scales_chips > 0.0 or eff.scales_mult > 0.0:
                cond_met = _fallback_condition_matches(eff, classification, cards)
                new_int = eff_acc_int
                new_chips = eff_acc_chips
                new_mult = eff_acc_mult
                if cond_met:
                    if eff.scales_integrity > 0.0:
                        new_int += eff.scales_integrity
                        scaling_gains[inf.name] = scaling_gains.get(inf.name, 0.0) + eff.scales_integrity
                    if eff.scales_chips > 0.0:
                        new_chips += eff.scales_chips
                        scaling_gains[inf.name] = scaling_gains.get(inf.name, 0.0) + eff.scales_chips
                    if eff.scales_mult > 0.0:
                        new_mult += eff.scales_mult
                        scaling_gains[inf.name] = scaling_gains.get(inf.name, 0.0) + eff.scales_mult
                if new_chips > 0.0:
                    chips += new_chips
                    inf_triggered_now = True
                if new_int > 0.0:
                    integrity += new_int
                    inf_triggered_now = True
                if new_mult > 1.0:
                    integrity *= new_mult
                    inf_triggered_now = True
            else:
                if eff_acc_chips > 0.0:
                    chips += eff_acc_chips
                    inf_triggered_now = True
                if eff_acc_int > 0.0:
                    integrity += eff_acc_int
                    inf_triggered_now = True
                if eff_acc_mult > 1.0:
                    integrity *= eff_acc_mult
                    inf_triggered_now = True

            if (
                non_scoring_count > 0
                and (eff.per_non_scoring_chips > 0.0 or eff.per_non_scoring_integrity > 0.0)
                and _fallback_condition_matches(eff, classification, cards)
            ):
                chips += eff.per_non_scoring_chips * non_scoring_count
                integrity += eff.per_non_scoring_integrity * non_scoring_count
                inf_triggered_now = True

            if (
                run_ctx.discards_left > 0
                and (eff.per_remaining_discard_chips > 0.0 or eff.per_remaining_discard_integrity > 0.0)
                and _fallback_condition_matches(eff, classification, cards)
            ):
                chips += eff.per_remaining_discard_chips * run_ctx.discards_left
                integrity += eff.per_remaining_discard_integrity * run_ctx.discards_left
                inf_triggered_now = True

            if (
                eff.panel_chips != 0.0 or eff.panel_integrity != 0.0 or eff.panel_mult != 1.0
            ) and _fallback_condition_matches(eff, classification, cards):
                chips += eff.panel_chips
                integrity += eff.panel_integrity
                if eff.panel_mult != 1.0:
                    integrity *= eff.panel_mult
                inf_triggered_now = True

        # 3f. Informant Edition (fear +50 Chips, cunning +10 Integrity, delight x1.5 Integrity)
        if pi.has_edition:
            chips += pi.ed_chips
            integrity += pi.ed_integrity
            if pi.ed_x_integrity != 1.0:
                integrity *= pi.ed_x_integrity
            inf_triggered_now = True

        if inf_triggered_now and inf_idx not in triggered_seen:
            triggered_seen.add(inf_idx)
            triggered.append(inf.name)

    # Step 4: Final Hand Score (preserving fractional Integrity until rounding)
    raw_score = chips * integrity
    total_score = round(raw_score)

    return ScoreBreakdown(
        hand_type=hand_type,
        hand_level=level,
        base_chips=float(base_chips_int),
        base_integrity=float(base_integrity_int),
        final_chips=chips,
        final_integrity=integrity,
        raw_score=raw_score,
        total_score=total_score,
        scoring_indices=classification.scoring_indices,
        non_scoring_indices=classification.non_scoring_indices,
        triggered_informants=tuple(triggered),
        scaling_gains=scaling_gains,
    )


def evaluate_hand(
    cards: Sequence[Card],
    ctx: RunContext | None = None,
    *,
    held_cards: Sequence[Card] | None = None,
    use_expected_rng: bool = False,
    catalog: CatalogRegistry | None = None,
) -> ScoreBreakdown:
    """Compute exact 4-step Scarlet Gambit score for 1..5 played cards."""
    prepared = prepare_eval_context(ctx, catalog=catalog)
    return evaluate_hand_prepared(
        cards,
        prepared,
        held_cards=held_cards,
        use_expected_rng=use_expected_rng,
    )


def update_informants_after_play(
    informants: Sequence[Informant],
    played_cards: Sequence[Card],
    *,
    ctx: RunContext | None = None,
) -> list[Informant]:
    """Return updated Informants with permanent scaling increments applied after a play."""
    run_ctx = ctx if ctx is not None else RunContext(informants=list(informants))
    prepared = prepare_eval_context(replace(run_ctx, informants=list(informants)))
    classification = classify_hand(
        played_cards,
        suit_merge=prepared.suit_merge,
        four_card_flush_straight=prepared.four_card_flush_straight,
        shortcut_straight=prepared.shortcut_straight,
        all_cards_score=prepared.all_cards_score,
    )
    non_scoring_count = len(classification.non_scoring_indices)

    updated: list[Informant] = []
    for inf, eff, _ in prepared.resolved:
        add_chips = 0.0
        add_int = 0.0
        add_mult = 0.0

        if eff.effects:
            for spec in eff.effects:
                if spec.scaling is None:
                    continue
                if spec.trigger == "per_non_scoring_card" and non_scoring_count > 0:
                    delta = spec.scaling.delta * non_scoring_count
                    if spec.scaling.stat == "integrity":
                        base = max(inf.accumulated_integrity, spec.scaling.initial)
                        add_int += (base - inf.accumulated_integrity) + delta
                    elif spec.scaling.stat == "chips":
                        base = max(inf.accumulated_chips, spec.scaling.initial)
                        add_chips += (base - inf.accumulated_chips) + delta
                elif spec.trigger == "on_hand_played" and _spec_hand_condition_matches(
                    spec,
                    eff,
                    classification,
                    played_cards,
                    run_ctx,
                    suit_merge=prepared.suit_merge,
                ):
                    if spec.scaling.stat == "integrity":
                        base = max(inf.accumulated_integrity, spec.scaling.initial)
                        add_int += (base - inf.accumulated_integrity) + spec.scaling.delta
                    elif spec.scaling.stat == "chips":
                        base = max(inf.accumulated_chips, spec.scaling.initial)
                        add_chips += (base - inf.accumulated_chips) + spec.scaling.delta
                    elif spec.scaling.stat == "x_integrity":
                        base = max(inf.accumulated_mult, spec.scaling.initial)
                        add_mult += (base - inf.accumulated_mult) + spec.scaling.delta
        elif (
            eff.scales_integrity > 0.0 or eff.scales_chips > 0.0 or eff.scales_mult > 0.0
        ) and _fallback_condition_matches(eff, classification, played_cards):
            add_int += eff.scales_integrity
            add_chips += eff.scales_chips
            add_mult += eff.scales_mult

        if add_chips != 0.0 or add_int != 0.0 or add_mult != 0.0:
            updated.append(
                replace(
                    inf,
                    accumulated_chips=inf.accumulated_chips + add_chips,
                    accumulated_integrity=inf.accumulated_integrity + add_int,
                    accumulated_mult=inf.accumulated_mult + add_mult,
                )
            )
        else:
            updated.append(replace(inf))
    return updated


def standard_deck(
    character_id: str | None = None,
    *,
    catalog: CatalogRegistry | None = None,
) -> list[Card]:
    """Return the starting deck for the active character (52 standard, 40 Lorin, 26M+26F Gratia)."""
    reg = catalog or get_default_catalog()
    char = (reg.get_character(character_id) or reg.find_character(character_id)) if character_id else None
    if char is not None and char.no_face_cards:
        # 03 Lorin: 40-card deck (A and 2..10 across all 4 suits; 0 J/Q/K)
        ranks = [r for r in Rank if not r.is_face]
        return [Card(rank=r, suit=s) for s in Suit for r in ranks]
    if char is not None and char.is_dual_suit_moon_feather:
        # 06 Gratia: 52-card deck with 26 Moon + 26 Feather (2 copies each of 2..A)
        return [Card(rank=r, suit=s) for s in (Suit.MOON, Suit.FEATHER) for _copy in range(2) for r in Rank]
    return [Card(rank=r, suit=s) for s in Suit for r in Rank]


def infer_remaining_deck(
    hand: Sequence[Card],
    ctx: RunContext,
    *,
    catalog: CatalogRegistry | None = None,
) -> list[Card]:
    """Return remaining unseen deck cards (from `ctx.deck_remaining` or character deck minus hand)."""
    if ctx.deck_remaining is not None:
        return list(ctx.deck_remaining)
    hand_counts: Counter[tuple[Rank | None, Suit | None]] = Counter(
        (c.rank, c.suit) for c in hand if not c.is_chaos and c.rank is not None and c.suit is not None
    )
    remaining: list[Card] = []
    for card in standard_deck(ctx.character_id, catalog=catalog):
        key = (card.rank, card.suit)
        if hand_counts[key] > 0:
            hand_counts[key] -= 1
        else:
            remaining.append(card)
    return remaining
