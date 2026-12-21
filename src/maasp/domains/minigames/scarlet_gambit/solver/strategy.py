from __future__ import annotations

import itertools
import random
from collections.abc import Sequence
from dataclasses import dataclass

from ..catalog import CatalogRegistry
from .consumable_planner import _resolve_wax_seal_entry as _resolve_wax_seal_entry
from .consumable_planner import _simulate_hand_best_score as _simulate_hand_best_score
from .consumable_planner import choose_wax_seal_action as choose_wax_seal_action
from .evaluator import (
    WHEEL_RANKS,
    PreparedContext,
    infer_remaining_deck,
    prepare_eval_context,
)
from .subset_search import (
    _attach_free_junk_kickers,
    _card_synergy_score,
    _eval_subset,
    _fast_best_play_metrics,
    _generate_smart_play_subsets,
    _has_held_card_insignia,
    _has_non_scoring_care,
)
from .subset_search import needs_informant_reorder as needs_informant_reorder
from .subset_search import recommend_informant_order as recommend_informant_order
from .types import (
    BoardAction,
    Card,
    DiscardAction,
    PlayAction,
    Rank,
    RunContext,
    ScoreBreakdown,
    Suit,
)


@dataclass(frozen=True)
class _DiscardCandidate:
    discard_indices: tuple[int, ...]
    keep_indices: tuple[int, ...]
    archetype: str


def _generate_discard_candidates(
    hand: Sequence[Card],
    prepared: PreparedContext,
    best_play_indices: tuple[int, ...],
) -> list[_DiscardCandidate]:
    """Generate targeted keep/discard plans covering flush, straight, pair, and synergy draws."""
    n = len(hand)
    all_idxs = set(range(n))
    synergy = [_card_synergy_score(c, prepared) for c in hand]
    regular = [i for i in range(n) if not hand[i].is_chaos and hand[i].rank is not None]
    suit_merge = prepared.suit_merge
    char = prepared.ctx.character_entry(prepared.catalog)
    is_gratia = char is not None and char.is_dual_suit_moon_feather

    seen_discards: set[tuple[int, ...]] = set()
    candidates: list[_DiscardCandidate] = []

    def _add_keep(keep: Sequence[int], archetype: str) -> None:
        keep_set = set(keep)
        disc = [i for i in range(n) if i not in keep_set]
        if not disc:
            return
        if len(disc) > 5:
            disc.sort(key=lambda i: (synergy[i], i))
            disc = disc[:5]
        disc_tup = tuple(sorted(disc))
        if disc_tup in seen_discards:
            return
        seen_discards.add(disc_tup)
        actual_keep = tuple(sorted(all_idxs - set(disc_tup)))
        candidates.append(
            _DiscardCandidate(
                discard_indices=disc_tup,
                keep_indices=actual_keep,
                archetype=archetype,
            )
        )

    if 0 < len(best_play_indices) < n:
        _add_keep(best_play_indices, "upgrade_best_hand")

    # 1. Flush draws (Gratia dual-suit Moon/Feather gets extra priority on 3/4-flush draws)
    suits_to_check = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
    for suit in suits_to_check:
        suited = [i for i in regular if hand[i].matches_suit(suit, suit_merge=suit_merge)]
        if len(suited) == 4:
            _add_keep(suited, f"flush_draw_{suit.value}")
        elif len(suited) == 3 and (is_gratia or len(suited) >= 3):
            _add_keep(suited, f"flush_3draw_{suit.value}")
        elif is_gratia and len(suited) >= 5:
            # On Gratia, consider digging for Straight Flush / higher suited cards
            suited_sorted = sorted(suited, key=lambda i: synergy[i], reverse=True)
            _add_keep(suited_sorted[:5], f"gratia_flush_upgrade_{suit.value}")

    # 2. 4-card Straight draws
    by_rank: dict[Rank, list[int]] = {}
    for i in regular:
        r = hand[i].rank
        assert r is not None
        by_rank.setdefault(r, []).append(i)
    for idxs in by_rank.values():
        idxs.sort(key=lambda i: synergy[i], reverse=True)

    unique_ranks = sorted(by_rank.keys(), key=int)
    if len(unique_ranks) >= 4:
        for comb in itertools.combinations(unique_ranks, 4):
            r_ints = [int(r) for r in comb]
            is_draw = (max(r_ints) - min(r_ints) <= 4) or set(comb).issubset(WHEEL_RANKS)
            if is_draw:
                _add_keep([by_rank[r][0] for r in comb], "straight_draw")

    # 3. Rank groups
    groups = sorted(
        by_rank.items(),
        key=lambda kv: (len(kv[1]), int(kv[0])),
        reverse=True,
    )
    paired_idxs = [i for _, idxs in groups if len(idxs) >= 2 for i in idxs]
    if paired_idxs:
        _add_keep(paired_idxs, "pair_trips_upgrade")
        if len(groups[0][1]) >= 2:
            _add_keep(groups[0][1], "top_group_upgrade")

    # 4. Informant synergy core
    synergy_core = [i for i in range(n) if synergy[i] >= 18.0]
    if 1 <= len(synergy_core) < n:
        _add_keep(synergy_core[:5], "informant_synergy")

    # 5. Dump weakest cards
    ranked_by_syn = sorted(range(n), key=lambda i: (synergy[i], i))
    if n >= 5:
        _add_keep(ranked_by_syn[5:], "cycle_5_weak")
    if n >= 4:
        _add_keep(ranked_by_syn[4:], "cycle_4_weak")
    if n >= 3:
        _add_keep(ranked_by_syn[3:], "cycle_3_weak")

    return candidates


def _build_crn_draws(
    remaining_deck: Sequence[Card],
    ctx: RunContext,
    max_draw: int = 5,
    n_samples: int = 36,
) -> list[list[Card]]:
    """Pre-sample deterministic Common Random Numbers draw prefixes from remaining_deck."""
    deck_list = list(remaining_deck)
    k = min(max_draw, len(deck_list))
    if k <= 0:
        return []
    seed_val = ctx.round_num * 1009 + ctx.target_score * 37 + ctx.discards_left * 13 + len(deck_list) * 7
    rng = random.Random(seed_val)
    return [rng.sample(deck_list, k) for _ in range(n_samples)]


def _evaluate_discard_candidate(
    cand: _DiscardCandidate,
    hand: Sequence[Card],
    remaining_deck: Sequence[Card],
    crn_draws: Sequence[Sequence[Card]],
    prepared: PreparedContext,
    non_scoring_care: bool,
    track_held: bool,
) -> tuple[float, float, float]:
    """Estimate `(ev_best_score, p_lethal, ev_scaling)` after executing `cand`."""
    ctx = prepared.ctx
    keep_cards = [hand[i] for i in cand.keep_indices]
    draw_count = min(len(cand.discard_indices), len(remaining_deck))
    if draw_count <= 0:
        score, scaling = _fast_best_play_metrics(keep_cards, prepared, non_scoring_care, track_held)
        return float(score), 1.0 if score >= ctx.remaining_score else 0.0, scaling

    if draw_count == 1 and len(remaining_deck) <= 44:
        total_score = 0.0
        total_scaling = 0.0
        lethal_hits = 0
        for drawn in remaining_deck:
            sim_hand = [*keep_cards, drawn]
            sc, scal = _fast_best_play_metrics(sim_hand, prepared, non_scoring_care, track_held)
            total_score += sc
            total_scaling += scal
            if sc >= ctx.remaining_score:
                lethal_hits += 1
        denom = float(len(remaining_deck))
        return total_score / denom, lethal_hits / denom, total_scaling / denom

    total_score = 0.0
    total_scaling = 0.0
    lethal_hits = 0
    for prefix in crn_draws:
        sim_hand = keep_cards + list(prefix[:draw_count])
        sc, scal = _fast_best_play_metrics(sim_hand, prepared, non_scoring_care, track_held)
        total_score += sc
        total_scaling += scal
        if sc >= ctx.remaining_score:
            lethal_hits += 1

    denom = float(len(crn_draws))
    return total_score / denom, lethal_hits / denom, total_scaling / denom


def _discard_opportunity_penalty(prepared: PreparedContext) -> float:
    """Extra EV threshold multiplier when spending a discard has direct economy/scoring cost."""
    ctx = prepared.ctx
    char = ctx.character_entry(prepared.catalog)
    penalty = 0.0
    # 04 Bentham: remaining discards directly convert to Insider Info at round end!
    if char is not None and char.discards_grant_insider_info:
        penalty += 0.25
    # Informants that reward holding remaining discards
    for pi in prepared.prepared_informants:
        cid = pi.eff.catalog_id
        if cid == "frugality":
            penalty += 0.08
        elif cid == "desperation_crown" and ctx.discards_left == 2:
            penalty += 0.22
        elif cid == "asceticism" and ctx.discards_left == 3:
            penalty += 0.28
    return penalty


def choose_board_action(
    hand: Sequence[Card],
    ctx: RunContext,
    *,
    catalog: CatalogRegistry | None = None,
) -> BoardAction:
    """Choose the optimal Play or Discard action for the current Match Board state.

    Character-aware across all 6 characters (incl. Argos 10-card `<10ms` fast path,
    Lorin 40-card no-face deck, Bentham discard-preservation economy, Gratia dual-suit
    Moon/Feather flush EV, Alf 3-play pacing).
    """
    n = len(hand)
    if n == 0:
        raise ValueError("Cannot choose a board action for an empty hand")

    prepared = prepare_eval_context(ctx, catalog=catalog)
    remaining_needed = ctx.remaining_score
    is_final_round = ctx.round_num >= ctx.total_rounds
    non_scoring_care = _has_non_scoring_care(prepared)
    track_held = _has_held_card_insignia(hand, prepared.catalog)

    # Exhaustive C(n, 1..5) for n <= 8 (<= 218 subsets, ~4ms);
    # lossless canonical generator for Argos n >= 9 (40-100 subsets, <4ms!).
    if n <= 8:
        max_k = min(5, n)
        subset_iter: Sequence[tuple[int, ...]] = [
            indices for k in range(1, max_k + 1) for indices in itertools.combinations(range(n), k)
        ]
    else:
        subset_iter = _generate_smart_play_subsets(hand, prepared, non_scoring_care=non_scoring_care)

    best_lethal: tuple[tuple[int, ...], ScoreBreakdown] | None = None
    best_lethal_key: tuple[float, int, int] = (-1.0, -1, -1)

    best_play: tuple[tuple[int, ...], ScoreBreakdown] | None = None
    best_play_key: tuple[float, int, float, int] = (-1.0, -1, -1.0, -1)

    pace_target = remaining_needed / max(1, ctx.plays_left)

    for indices in subset_iter:
        bd = _eval_subset(hand, indices, prepared, track_held=track_held)
        scaling = 0.0 if is_final_round else sum(bd.scaling_gains.values())

        if remaining_needed == 0 or bd.total_score >= remaining_needed:
            key = (scaling, bd.total_score, -len(indices))
            if key > best_lethal_key:
                best_lethal_key = key
                best_lethal = (indices, bd)

        scaling_bonus = scaling * 15.0 if bd.total_score >= pace_target * 0.7 else scaling * 4.0
        eff_val = float(bd.total_score) + scaling_bonus
        play_key = (eff_val, bd.total_score, scaling, -len(indices))
        if play_key > best_play_key:
            best_play_key = play_key
            best_play = (indices, bd)

    if best_lethal is not None:
        l_idxs, l_bd = best_lethal
        reason = (
            f"1-play lethal ({l_bd.total_score} >= {remaining_needed}) with {l_bd.hand_type.display_name}"
        )
        if l_bd.scaling_gains:
            reason += f" + scaling {l_bd.scaling_gains}"
        return PlayAction(
            card_indices=l_idxs,
            hand_type=l_bd.hand_type,
            expected_score=l_bd.total_score,
            breakdown=l_bd,
            is_lethal=True,
            reason=reason,
        )

    assert best_play is not None
    p_idxs, p_bd = best_play

    # Evaluate discards if we have discards remaining and cards left in deck.
    if ctx.discards_left > 0:
        remaining_deck = infer_remaining_deck(hand, ctx, catalog=prepared.catalog)
        if remaining_deck:
            # Adjust discard context (1 fewer discard after spending this discard)
            discard_penalty = _discard_opportunity_penalty(prepared)
            char = ctx.character_entry(prepared.catalog)
            is_bentham = char is not None and char.discards_grant_insider_info
            is_gratia = char is not None and char.is_dual_suit_moon_feather

            # For Bentham: if already comfortably on pace with plays left, save discards for Insider Info!
            bentham_on_pace = is_bentham and ctx.plays_left >= 2 and p_bd.total_score >= pace_target * 0.90

            candidates = _generate_discard_candidates(hand, prepared, p_idxs)
            max_disc = max((len(c.discard_indices) for c in candidates), default=0)
            # Keep Argos Monte Carlo tight (<10ms total budget!)
            n_samples = 20 if n >= 9 else 36
            crn_draws = _build_crn_draws(remaining_deck, ctx, max_draw=max_disc, n_samples=n_samples)

            best_disc: _DiscardCandidate | None = None
            best_disc_ev = 0.0
            best_disc_plethal = 0.0
            best_disc_util = -1.0

            for cand in candidates:
                ev_score, p_lethal, ev_scaling = _evaluate_discard_candidate(
                    cand,
                    hand,
                    remaining_deck,
                    crn_draws,
                    prepared,
                    non_scoring_care,
                    track_held,
                )
                preserves_core = set(p_idxs).issubset(cand.keep_indices)
                gratia_bonus = (
                    12.0 if is_gratia and ("flush" in cand.archetype or "gratia" in cand.archetype) else 0.0
                )
                util = (
                    p_lethal * max(remaining_needed, 100) * 1.25
                    + ev_score
                    + (0.0 if is_final_round else ev_scaling * 10.0)
                    + (8.0 if preserves_core else 0.0)
                    + gratia_bonus
                )
                if util > best_disc_util:
                    best_disc_util = util
                    best_disc = cand
                    best_disc_ev = ev_score
                    best_disc_plethal = p_lethal

            if best_disc is not None:
                preserves_core = set(p_idxs).issubset(best_disc.keep_indices)
                behind_pace = p_bd.total_score < pace_target
                p_scaling = 0.0 if is_final_round else sum(p_bd.scaling_gains.values())

                should_discard = False
                reason = ""

                if bentham_on_pace:
                    # Bentham only spends a discard when on-pace if it yields strong 1-play lethal
                    # (saving a play = +1 info cancels out -1 discard info!)
                    if best_disc_plethal >= 0.45 and best_disc_ev >= p_bd.total_score * 1.30:
                        should_discard = True
                        reason = (
                            f"Bentham lethal-trade discard ({best_disc.archetype}): "
                            f"P(lethal)={best_disc_plethal:.0%}, EV {best_disc_ev:.0f}"
                        )
                elif (
                    preserves_core
                    and discard_penalty == 0.0
                    and (best_disc_plethal >= 0.12 or best_disc_ev >= p_bd.total_score * 1.05)
                ):
                    should_discard = True
                    reason = (
                        f"Free core-preserving dig ({best_disc.archetype}): "
                        f"EV {best_disc_ev:.0f} vs play {p_bd.total_score}, "
                        f"P(lethal)={best_disc_plethal:.0%}"
                    )
                elif best_disc_plethal >= (
                    0.25 + discard_penalty * 0.4
                ) and best_disc_ev >= p_bd.total_score * (1.05 + discard_penalty):
                    if not (
                        p_scaling > 0
                        and p_bd.total_score >= remaining_needed * 0.55
                        and best_disc_plethal < 0.40
                    ):
                        should_discard = True
                        reason = (
                            f"Digging for 1-play lethal ({best_disc.archetype}): "
                            f"P(lethal)={best_disc_plethal:.0%}, EV {best_disc_ev:.0f} vs {p_bd.total_score}"
                        )
                elif best_disc_ev >= p_bd.total_score * (1.22 + discard_penalty):
                    should_discard = True
                    reason = (
                        f"High-EV discard ({best_disc.archetype}): "
                        f"EV {best_disc_ev:.0f} vs play {p_bd.total_score}"
                    )
                elif behind_pace and best_disc_ev >= p_bd.total_score * (1.08 + discard_penalty * 0.5):
                    should_discard = True
                    reason = (
                        f"Behind pace ({p_bd.total_score} < {pace_target:.0f}/play), "
                        f"digging ({best_disc.archetype}): EV {best_disc_ev:.0f}"
                    )

                if should_discard:
                    return DiscardAction(
                        card_indices=best_disc.discard_indices,
                        keep_indices=best_disc.keep_indices,
                        expected_best_score_after=best_disc_ev,
                        target_archetype=best_disc.archetype,
                        reason=reason,
                    )

    final_idxs, final_bd = _attach_free_junk_kickers(hand, p_idxs, p_bd, prepared, track_held=track_held)
    extra_note = ""
    if len(final_idxs) > len(p_idxs):
        extra_note = f" (+{len(final_idxs) - len(p_idxs)} junk kicker(s) cycled)"

    return PlayAction(
        card_indices=final_idxs,
        hand_type=final_bd.hand_type,
        expected_score=final_bd.total_score,
        breakdown=final_bd,
        is_lethal=False,
        reason=(
            f"Best play {final_bd.hand_type.display_name} "
            f"({final_bd.total_score}/{remaining_needed}){extra_note}"
        ),
    )
