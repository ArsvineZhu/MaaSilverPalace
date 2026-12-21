from __future__ import annotations

from collections import Counter
from collections.abc import Sequence
from dataclasses import replace

from ..catalog import CatalogRegistry, get_default_catalog
from .effect_compiler import KNOWN_INFORMANTS as KNOWN_INFORMANTS
from .effect_compiler import InformantEffect as InformantEffect
from .effect_compiler import _maybe_log_unknown as _maybe_log_unknown
from .effect_compiler import build_known_informants as build_known_informants
from .effect_compiler import detect_informant_edition as detect_informant_edition
from .effect_compiler import parse_drink_target as parse_drink_target
from .effect_compiler import parse_informant_description as parse_informant_description
from .effect_compiler import resolve_informant_effect as resolve_informant_effect
from .hand_patterns import _ALL_5_TUPLE as _ALL_5_TUPLE
from .hand_patterns import _INC_FLUSH as _INC_FLUSH
from .hand_patterns import _INC_FOUR as _INC_FOUR
from .hand_patterns import _INC_FULL_HOUSE as _INC_FULL_HOUSE
from .hand_patterns import _INC_HIGH_CARD as _INC_HIGH_CARD
from .hand_patterns import _INC_ONE_PAIR as _INC_ONE_PAIR
from .hand_patterns import _INC_STRAIGHT as _INC_STRAIGHT
from .hand_patterns import _INC_STRAIGHT_FLUSH as _INC_STRAIGHT_FLUSH
from .hand_patterns import _INC_THREE as _INC_THREE
from .hand_patterns import _INC_TWO_PAIR as _INC_TWO_PAIR
from .hand_patterns import WHEEL_RANKS as WHEEL_RANKS
from .hand_patterns import _classify_hand_plain as _classify_hand_plain
from .hand_patterns import _is_straight_ranks as _is_straight_ranks
from .hand_patterns import classify_hand
from .scoring_engine import (
    PreparedContext,
    _card_matches_compiled,
    _card_matches_fallback_effect,
    _compiled_hand_condition_matches,
    _fallback_condition_matches,
    _spec_hand_condition_matches,
    prepare_eval_context,
)
from .scoring_engine import _apply_edition_bonus as _apply_edition_bonus
from .scoring_engine import _card_matches_spec as _card_matches_spec
from .scoring_engine import _CompiledSpec as _CompiledSpec
from .scoring_engine import _PreparedInformant as _PreparedInformant
from .types import (
    Card,
    Edition,
    Informant,
    Insignia,
    Rank,
    RunContext,
    ScoreBreakdown,
    Suit,
)
from .types import HandClassification as HandClassification
from .types import HandType as HandType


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
