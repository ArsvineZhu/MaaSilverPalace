from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass

from ..catalog import CatalogRegistry, InformantEffectSpec, get_default_catalog
from .effect_compiler import (
    InformantEffect,
    _parse_current_scaling_from_desc,
    detect_informant_edition,
    resolve_informant_effect,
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
    Suit,
)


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
