from __future__ import annotations

import itertools
from collections import Counter
from collections.abc import Sequence

from ..catalog import CatalogRegistry, get_default_catalog
from .evaluator import (
    WHEEL_RANKS,
    PreparedContext,
    detect_informant_edition,
    evaluate_hand_prepared,
    resolve_informant_effect,
)
from .types import (
    Card,
    Edition,
    Informant,
    Insignia,
    Rank,
    ScoreBreakdown,
    Suit,
)


def recommend_informant_order(
    informants: Sequence[Informant],
    *,
    catalog: CatalogRegistry | None = None,
) -> list[int]:
    """Return optimal top-to-bottom slot permutation (original indices).

    Ordering tiers (stable within each tier to avoid unnecessary drag-reordering):
    - Tier 0: Pure utility, on-card-only without additive/mult edition, or +Chips-only.
    - Tier 1: Pure additive +Integrity panel Informants (including Cunning +10 Integrity).
    - Tier 2: Informants with BOTH additive +Integrity AND multiplicative xIntegrity.
    - Tier 3: Pure multiplicative xIntegrity Informants (e.g. Delight x1.5, xMult).
    """
    reg = catalog or get_default_catalog()

    def _tier(idx: int) -> tuple[int, int]:
        inf = informants[idx]
        eff = resolve_informant_effect(inf, catalog=reg)
        edition = detect_informant_edition(inf, catalog=reg)
        ed_entry = reg.get_edition(edition.value) if edition is not Edition.NONE else None

        has_add = (
            eff.has_panel_additive_integrity
            or inf.accumulated_integrity > 0.0
            or (ed_entry is not None and ed_entry.integrity > 0.0)
        )
        has_mult = (
            eff.has_panel_multiplicative_integrity
            or inf.accumulated_mult > 1.0
            or (ed_entry is not None and ed_entry.x_integrity > 1.0)
        )
        if has_add and not has_mult:
            tier = 1
        elif has_add and has_mult:
            tier = 2
        elif has_mult:
            tier = 3
        else:
            tier = 0
        return (tier, idx)

    return sorted(range(len(informants)), key=_tier)


def needs_informant_reorder(
    informants: Sequence[Informant],
    *,
    catalog: CatalogRegistry | None = None,
) -> bool:
    """Return True if reordering the Informants panel improves scoring order."""
    return recommend_informant_order(informants, catalog=catalog) != list(range(len(informants)))


def _card_synergy_score(card: Card, prepared: PreparedContext) -> float:
    """Intrinsic per-card value given current Informants, Character deck, and catalog enhancements."""
    reg = prepared.catalog
    if card.is_chaos:
        return 30.0
    score = float(card.base_chips)

    # Data-driven Insignia valuation
    if card.insignia is not Insignia.NONE:
        ins_entry = reg.get_insignia(card.insignia.value)
        if ins_entry is not None:
            score += ins_entry.chips * 0.6 + ins_entry.integrity * 6.0
            if ins_entry.x_integrity > 1.0:
                score += (ins_entry.x_integrity - 1.0) * 35.0
            if ins_entry.wild_suit:
                score += 14.0
            for rng in ins_entry.rng_effects:
                score += rng.probability * (rng.chips * 0.5 + rng.integrity * 4.0 + rng.insider_info * 1.5)

    # Data-driven Edition valuation (Fear, Cunning, Delight)
    if card.edition is not Edition.NONE:
        ed_entry = reg.get_edition(card.edition.value)
        if ed_entry is not None:
            score += ed_entry.chips * 0.5 + ed_entry.integrity * 3.0
            if ed_entry.x_integrity > 1.0:
                score += (ed_entry.x_integrity - 1.0) * 70.0

    # Informant on-card synergies
    for pi in prepared.prepared_informants:
        eff = pi.eff
        if eff.on_card_face and (card.is_face or prepared.all_cards_face):
            score += eff.on_card_integrity * 4.0 + eff.on_card_chips * 0.5 + eff.on_card_retriggers * 12.0
        if eff.on_card_suits and any(
            card.matches_suit(s, suit_merge=prepared.suit_merge) for s in eff.on_card_suits
        ):
            score += eff.on_card_integrity * 4.0 + eff.on_card_chips * 0.5
        if card.rank is not None and eff.on_card_ranks:
            if "even" in eff.on_card_ranks and card.rank.is_even:
                score += eff.on_card_integrity * 3.5 + eff.on_card_retriggers * 10.0
            if "odd" in eff.on_card_ranks and card.rank.is_odd:
                score += eff.on_card_chips * 0.4 + eff.on_card_retriggers * 10.0
            if card.rank.label in eff.on_card_ranks and eff.on_card_mult > 1.0:
                score += 24.0

    # Gratia (26 Moon + 26 Feather): boost Moon/Feather flush synergy slightly
    char = prepared.ctx.character_entry(reg)
    if char is not None and char.is_dual_suit_moon_feather and card.suit in (Suit.MOON, Suit.FEATHER):
        score += 3.0

    return score


def _has_non_scoring_care(prepared: PreparedContext) -> bool:
    if prepared.all_cards_score:
        return True
    for pi in prepared.prepared_informants:
        eff = pi.eff
        if (
            eff.per_non_scoring_chips > 0.0
            or eff.per_non_scoring_integrity > 0.0
            or eff.catalog_id in ("solitary_crown", "stable_structure", "win_over")
            or eff.max_scoring_cards > 0
            or eff.min_scoring_cards >= 4
        ):
            return True
    return False


def _has_held_card_insignia(hand: Sequence[Card], catalog: CatalogRegistry) -> bool:
    for card in hand:
        if card.insignia is Insignia.NONE:
            continue
        ins = catalog.get_insignia(card.insignia.value)
        if ins is not None and ins.trigger == "on_held_card":
            return True
    return False


def _eval_subset(
    hand: Sequence[Card],
    indices: tuple[int, ...],
    prepared: PreparedContext,
    *,
    track_held: bool,
    use_expected_rng: bool = True,
) -> ScoreBreakdown:
    subset_cards = [hand[i] for i in indices]
    if track_held:
        idx_set = set(indices)
        held = [hand[i] for i in range(len(hand)) if i not in idx_set]
        return evaluate_hand_prepared(
            subset_cards,
            prepared,
            held_cards=held,
            use_expected_rng=use_expected_rng,
        )
    return evaluate_hand_prepared(
        subset_cards,
        prepared,
        use_expected_rng=use_expected_rng,
    )


def _attach_free_junk_kickers(
    hand: Sequence[Card],
    chosen_indices: tuple[int, ...],
    chosen_breakdown: ScoreBreakdown,
    prepared: PreparedContext,
    *,
    track_held: bool,
) -> tuple[tuple[int, ...], ScoreBreakdown]:
    """On a non-lethal <5-card play with plays remaining, attach low-value junk cards
    for free card cycling without reducing score or discarding valuable core cards.
    """
    ctx = prepared.ctx
    if len(chosen_indices) >= 5 or ctx.plays_left <= 1:
        return chosen_indices, chosen_breakdown

    chosen_set = set(chosen_indices)
    remaining_indices = [i for i in range(len(hand)) if i not in chosen_set]
    if not remaining_indices:
        return chosen_indices, chosen_breakdown

    rem_rank_counts = Counter(
        hand[i].rank for i in remaining_indices if not hand[i].is_chaos and hand[i].rank is not None
    )
    rem_suit_counts = Counter(
        hand[i].suit for i in remaining_indices if not hand[i].is_chaos and hand[i].suit is not None
    )
    char = ctx.character_entry(prepared.catalog)
    flush_hold_thresh = 4
    syn_cap = 15.0 if (char is not None and char.is_dual_suit_moon_feather) else 12.0

    junk_candidates: list[tuple[float, int]] = []
    for idx in remaining_indices:
        card = hand[idx]
        if card.is_chaos or card.insignia is not Insignia.NONE or card.edition is not Edition.NONE:
            continue
        if card.rank is not None and rem_rank_counts[card.rank] >= 2:
            continue
        if card.suit is not None and rem_suit_counts[card.suit] >= flush_hold_thresh:
            continue
        if card.rank is not None and card.rank >= Rank.JACK:
            continue
        syn = _card_synergy_score(card, prepared)
        if syn > syn_cap:
            continue
        junk_candidates.append((syn, idx))

    if not junk_candidates:
        return chosen_indices, chosen_breakdown

    junk_candidates.sort(key=lambda item: (item[0], item[1]))

    best_indices = list(chosen_indices)
    best_breakdown = chosen_breakdown
    base_scaling = sum(chosen_breakdown.scaling_gains.values())

    for _, junk_idx in junk_candidates:
        if len(best_indices) >= 5:
            break
        trial = tuple(sorted([*best_indices, junk_idx]))
        trial_bd = _eval_subset(hand, trial, prepared, track_held=track_held)
        trial_scaling = sum(trial_bd.scaling_gains.values())
        if trial_bd.total_score >= best_breakdown.total_score and trial_scaling >= base_scaling:
            best_indices = list(trial)
            best_breakdown = trial_bd

    return tuple(best_indices), best_breakdown


def _generate_smart_play_subsets(
    hand: Sequence[Card],
    prepared: PreparedContext,
    *,
    non_scoring_care: bool,
) -> list[tuple[int, ...]]:
    """Generate a compact, lossless set of candidate play subsets for large hands (Argos n=9..12).

    Evaluates ~40-100 subsets instead of all 637 for n=10 while covering every optimal
    rank group, flush, straight, straight flush, Chaos attachment, and kicker fill.
    """
    n = len(hand)
    synergy = [_card_synergy_score(c, prepared) for c in hand]
    regular = [i for i in range(n) if not hand[i].is_chaos and hand[i].rank is not None]
    chaos = [i for i in range(n) if hand[i].is_chaos]
    suit_merge = prepared.suit_merge
    req_fs = 4 if prepared.four_card_flush_straight else 5
    shortcut = prepared.shortcut_straight

    # Indices sorted by non-scoring attachment preference (low synergy first; if all_cards_score, high synergy first)
    kicker_order = sorted(
        range(n),
        key=lambda i: synergy[i],
        reverse=prepared.all_cards_score,
    )

    candidates: set[tuple[int, ...]] = set()

    def _add_core(core: Sequence[int]) -> None:
        if not core or len(core) > 5:
            return
        core_tup = tuple(sorted(core))
        candidates.add(core_tup)
        if chaos and len(core_tup) < 5:
            with_c = list(core_tup)
            for ci in chaos:
                if ci not in with_c and len(with_c) < 5:
                    with_c.append(ci)
            candidates.add(tuple(sorted(with_c)))
        if non_scoring_care and len(core_tup) < 5:
            core_set = set(core_tup)
            extras = [i for i in kicker_order if i not in core_set]
            # Full 5-card fill (Sacrificial / Solitary / Radiate)
            filled5 = list(core_tup) + extras[: 5 - len(core_tup)]
            candidates.add(tuple(sorted(filled5)))
            # Exact +2 non-scoring fill (Stable Structure)
            if len(core_tup) + 2 <= 5 and len(extras) >= 2:
                filled2 = list(core_tup) + extras[:2]
                candidates.add(tuple(sorted(filled2)))

    # 1. Rank groupings (4OAK, FH, 3OAK, 2P, 1P, top High Cards)
    by_rank: dict[Rank, list[int]] = {}
    for i in regular:
        r = hand[i].rank
        assert r is not None
        by_rank.setdefault(r, []).append(i)
    for idxs in by_rank.values():
        idxs.sort(key=lambda i: synergy[i], reverse=True)

    groups = sorted(
        by_rank.items(),
        key=lambda kv: (len(kv[1]), int(kv[0]), sum(synergy[i] for i in kv[1])),
        reverse=True,
    )

    pairs: list[list[int]] = []
    trips: list[list[int]] = []
    for _, idxs in groups:
        if len(idxs) >= 4:
            _add_core(idxs[:4])
        if len(idxs) >= 3:
            trips.append(idxs[:3])
            _add_core(idxs[:3])
        if len(idxs) >= 2:
            pairs.append(idxs[:2])
            _add_core(idxs[:2])

    # Full houses (all trip + distinct pair combos)
    for tr in trips:
        tr_set = set(tr)
        for pr in pairs:
            if not tr_set.intersection(pr):
                _add_core(tr + pr)

    # Two pairs (all pair + pair combos, top 6 pairs)
    top_pairs = sorted(pairs, key=lambda p: sum(synergy[i] for i in p), reverse=True)[:6]
    for a, b in itertools.combinations(top_pairs, 2):
        _add_core(a + b)

    # Top 3 individual High Cards + any standalone Chaos card
    top_singles = sorted(range(n), key=lambda i: synergy[i], reverse=True)[:3]
    for si in top_singles:
        _add_core([si])
    if chaos:
        _add_core(chaos[:5])

    # 2. Flushes (including Morph wild cards & Alliance suit_merge)
    suits_to_check = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
    for suit in suits_to_check:
        suited = [i for i in regular if hand[i].matches_suit(suit, suit_merge=suit_merge)]
        if len(suited) >= req_fs:
            suited.sort(key=lambda i: synergy[i], reverse=True)
            _add_core(suited[:5])
            if req_fs == 4:
                _add_core(suited[:4])
            # Also try highest-chip / distinct-rank flush if >5 suited cards exist
            if len(suited) > 5:
                by_rank_suited = sorted(
                    suited,
                    key=lambda i: (int(hand[i].rank or 0), synergy[i]),
                    reverse=True,
                )
                _add_core(by_rank_suited[:5])
                # Also flush without duplicate ranks (for Diversity Set)
                seen_r: set[Rank | None] = set()
                uniq_suited: list[int] = []
                for idx in suited:
                    if hand[idx].rank not in seen_r:
                        seen_r.add(hand[idx].rank)
                        uniq_suited.append(idx)
                if len(uniq_suited) >= 5:
                    _add_core(uniq_suited[:5])

    # 3. Straights & Straight Flushes (including wheel, Leniency 4-card, Leap shortcut)
    unique_ranks = sorted(by_rank.keys(), key=int)
    max_gap = 2 if shortcut else 1
    if len(unique_ranks) >= req_fs:
        # Build all valid ascending rank windows of length req_fs (and 5 if req_fs==4)
        lengths = (4, 5) if req_fs == 4 else (5,)
        for target_len in lengths:
            if len(unique_ranks) < target_len:
                continue
            for comb in itertools.combinations(unique_ranks, target_len):
                r_ints = [int(r) for r in comb]
                valid = all(1 <= r_ints[j] - r_ints[j - 1] <= max_gap for j in range(1, target_len))
                if not valid and Rank.ACE in comb:
                    low_ints = sorted(1 if r is Rank.ACE else int(r) for r in comb)
                    valid = all(1 <= low_ints[j] - low_ints[j - 1] <= max_gap for j in range(1, target_len))
                if not valid:
                    continue
                _add_core([by_rank[r][0] for r in comb])
                # Check suited Straight Flush variant
                for suit in suits_to_check:
                    sf_idxs: list[int] = []
                    for r in comb:
                        matched = [i for i in by_rank[r] if hand[i].matches_suit(suit, suit_merge=suit_merge)]
                        if not matched:
                            break
                        sf_idxs.append(matched[0])
                    if len(sf_idxs) == target_len:
                        _add_core(sf_idxs)

    if not candidates:
        candidates.add((0,))

    return list(candidates)


def _fast_best_play_metrics(
    hand: Sequence[Card],
    prepared: PreparedContext,
    non_scoring_care: bool,
    track_held: bool,
) -> tuple[int, float]:
    """Fast heuristic subset generator for Monte Carlo discard evaluation."""
    n = len(hand)
    if n == 0:
        return 0, 0.0

    synergy = [_card_synergy_score(c, prepared) for c in hand]
    regular = [i for i in range(n) if not hand[i].is_chaos and hand[i].rank is not None]
    chaos = [i for i in range(n) if hand[i].is_chaos]
    suit_merge = prepared.suit_merge
    req_fs = 4 if prepared.four_card_flush_straight else 5

    candidate_sets: set[tuple[int, ...]] = set()

    def _add_with_kickers(core: list[int]) -> None:
        if not core:
            return
        core_tup = tuple(sorted(core[:5]))
        candidate_sets.add(core_tup)
        if chaos and len(core_tup) < 5:
            with_chaos = list(core_tup)
            for ci in chaos:
                if ci not in with_chaos and len(with_chaos) < 5:
                    with_chaos.append(ci)
            candidate_sets.add(tuple(sorted(with_chaos)))
        if non_scoring_care and len(core_tup) < 5:
            core_set = set(core_tup)
            extras = [i for i in range(n) if i not in core_set]
            extras.sort(key=lambda i: synergy[i], reverse=prepared.all_cards_score)
            filled = list(core_tup) + extras[: 5 - len(core_tup)]
            candidate_sets.add(tuple(sorted(filled)))

    by_rank: dict[Rank, list[int]] = {}
    for i in regular:
        r = hand[i].rank
        assert r is not None
        by_rank.setdefault(r, []).append(i)
    for idxs in by_rank.values():
        idxs.sort(key=lambda i: synergy[i], reverse=True)

    groups = sorted(
        by_rank.items(),
        key=lambda kv: (len(kv[1]), int(kv[0]), sum(synergy[i] for i in kv[1])),
        reverse=True,
    )
    if groups:
        top_group = groups[0][1]
        _add_with_kickers(top_group[:4])
        if len(groups) >= 2:
            second_group = groups[1][1]
            if len(top_group) >= 3 and len(second_group) >= 2:
                _add_with_kickers(top_group[:3] + second_group[:2])
            if len(top_group) >= 2 and len(second_group) >= 2:
                _add_with_kickers(top_group[:2] + second_group[:2])
        pairs = [idxs[:2] for _, idxs in groups if len(idxs) >= 2]
        if len(pairs) >= 2:
            pairs_by_syn = sorted(pairs, key=lambda p: sum(synergy[i] for i in p), reverse=True)
            _add_with_kickers(pairs_by_syn[0])
            _add_with_kickers(pairs_by_syn[0] + pairs_by_syn[1])
        best_single = max(range(n), key=lambda i: synergy[i])
        _add_with_kickers([best_single])

    suits_to_check = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
    for suit in suits_to_check:
        suited = [i for i in regular if hand[i].matches_suit(suit, suit_merge=suit_merge)]
        if len(suited) >= req_fs:
            suited.sort(key=lambda i: synergy[i], reverse=True)
            candidate_sets.add(tuple(sorted(suited[:5])))

    unique_ranks = sorted(by_rank.keys(), key=int)
    if len(unique_ranks) >= 5:
        for start in range(len(unique_ranks) - 4):
            window = unique_ranks[start : start + 5]
            if int(window[-1]) - int(window[0]) == 4:
                candidate_sets.add(tuple(sorted(by_rank[r][0] for r in window)))
                for suit in suits_to_check:
                    sf_idxs: list[int] = []
                    for r in window:
                        matched = [i for i in by_rank[r] if hand[i].matches_suit(suit, suit_merge=suit_merge)]
                        if not matched:
                            break
                        sf_idxs.append(matched[0])
                    if len(sf_idxs) == 5:
                        candidate_sets.add(tuple(sorted(sf_idxs)))
        if WHEEL_RANKS.issubset(by_rank.keys()):
            candidate_sets.add(tuple(sorted(by_rank[r][0] for r in WHEEL_RANKS)))

    if not candidate_sets:
        candidate_sets.add((0,))

    best_score = 0
    best_scaling = 0.0
    for idxs in candidate_sets:
        bd = _eval_subset(hand, idxs, prepared, track_held=track_held)
        sc = sum(bd.scaling_gains.values())
        if bd.total_score > best_score or (bd.total_score == best_score and sc > best_scaling):
            best_score = bd.total_score
            best_scaling = sc

    return best_score, best_scaling
