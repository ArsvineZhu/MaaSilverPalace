"""Data-driven board strategy, Informant ordering, and Wax Seal advisor for Scarlet Gambit."""

from __future__ import annotations

import itertools
import random
from collections import Counter
from collections.abc import Sequence
from dataclasses import dataclass, replace

from ..catalog import CatalogRegistry, WaxSealEntry, get_default_catalog
from .evaluator import (
    WHEEL_RANKS,
    PreparedContext,
    detect_informant_edition,
    evaluate_hand_prepared,
    infer_remaining_deck,
    prepare_eval_context,
    resolve_informant_effect,
)
from .types import (
    BoardAction,
    Card,
    DiscardAction,
    Edition,
    Informant,
    Insignia,
    PlayAction,
    Rank,
    RunContext,
    ScoreBreakdown,
    Suit,
    WaxSeal,
    WaxSealAction,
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


# ---------------------------------------------------------------------------
# Wax Seal Usage Advisor (data-driven from wax_seals.json)
# ---------------------------------------------------------------------------


def _resolve_wax_seal_entry(
    seal: WaxSeal,
    catalog: CatalogRegistry,
) -> WaxSealEntry | None:
    if seal.catalog_id:
        entry = catalog.get_wax_seal(seal.catalog_id)
        if entry is not None:
            return entry
    if seal.name:
        return catalog.find_wax_seal(seal.name, description=seal.description)
    return None


def _simulate_hand_best_score(
    hand: Sequence[Card],
    prepared: PreparedContext,
    *,
    non_scoring_care: bool,
) -> tuple[int, tuple[int, ...]]:
    n = len(hand)
    if n == 0:
        return 0, ()
    track_held = _has_held_card_insignia(hand, prepared.catalog)
    subsets = (
        [idxs for k in range(1, min(5, n) + 1) for idxs in itertools.combinations(range(n), k)]
        if n <= 8
        else _generate_smart_play_subsets(hand, prepared, non_scoring_care=non_scoring_care)
    )
    best_score = -1
    best_idxs: tuple[int, ...] = (0,)
    for idxs in subsets:
        bd = _eval_subset(hand, idxs, prepared, track_held=track_held)
        if bd.total_score > best_score:
            best_score = bd.total_score
            best_idxs = idxs
    return best_score, best_idxs


def choose_wax_seal_action(
    hand: Sequence[Card],
    wax_seals: Sequence[WaxSeal],
    ctx: RunContext,
    *,
    catalog: CatalogRegistry | None = None,
) -> WaxSealAction | None:
    """Choose the best held Wax Seal to use on optimal target card(s) before playing.

    Driven 100% by `resource/data/wax_seals.json`:
    - `gain_insider_info` (e.g., Overflow): fires immediately with 0 targets.
    - `apply_insignia` (Seize, Bellow, Chaos, Opportune Chance, Morph, Sacrifice, Lurk, Bind):
      selects optimal unenhanced target cards (or dead junk for Chaos, held cards for Lurk/Bind).
    - `apply_edition` (Fear, Cunning, Delight): selects optimal unedited high-value scoring card.
    - `change_suit` (Moon/Rose/Snowflake/Feather): converts off-suit cards when completing a
      Flush or feeding an owned suit-synergy Informant.
    - `destroy_cards` (Decay): prunes dead low-value junk cards (or Face cards with Mole).
    """
    if not wax_seals or not hand:
        return None

    reg = catalog or get_default_catalog()
    prepared = prepare_eval_context(ctx, catalog=reg)
    non_scoring_care = _has_non_scoring_care(prepared)
    n = len(hand)
    synergy = [_card_synergy_score(c, prepared) for c in hand]
    base_score, best_play_idxs = _simulate_hand_best_score(hand, prepared, non_scoring_care=non_scoring_care)
    best_play_set = set(best_play_idxs)
    already_lethal = base_score >= ctx.remaining_score

    owned_suit_synergies: set[Suit] = set()
    has_mole = False
    has_destroy_synergy = False
    for pi in prepared.prepared_informants:
        for s in pi.eff.on_card_suits:
            owned_suit_synergies.add(s)
        if pi.eff.catalog_id == "mole":
            has_mole = True
            has_destroy_synergy = True
        elif pi.eff.catalog_id in ("assassin", "bandit"):
            has_destroy_synergy = True

    best_action: WaxSealAction | None = None
    best_priority = -1.0

    for list_idx, seal in enumerate(wax_seals):
        slot_idx = seal.slot_index if seal.slot_index is not None else list_idx
        entry = _resolve_wax_seal_entry(seal, reg)
        if entry is None:
            continue

        kind = entry.effect_kind
        max_targets = min(entry.target_cards_max, n)
        min_targets = entry.target_cards_min

        # 1. Instant economy Wax Seal (0 card targets, e.g. Overflow +20 Insider Info)
        if kind == "gain_insider_info":
            gain = float(entry.insider_info_gain)
            prio = 200.0 + gain
            if prio > best_priority:
                best_priority = prio
                best_action = WaxSealAction(
                    seal_index=slot_idx,
                    seal_name=seal.name,
                    seal_id=entry.id,
                    target_card_indices=(),
                    expected_score_gain=0.0,
                    reason=f"Immediate +{entry.insider_info_gain} Insider Info ({entry.id})",
                )
            continue

        if max_targets <= 0 or n < max(1, min_targets):
            continue

        # 2. Apply Insignia
        if kind == "apply_insignia" and entry.applies_insignia:
            target_ins = Insignia.parse(entry.applies_insignia, catalog=reg)
            ins_entry = reg.get_insignia(target_ins.value)
            if target_ins is Insignia.NONE or ins_entry is None:
                continue

            # Sacrifice has 25% destroy risk -> skip if already lethal without it
            if target_ins is Insignia.SACRIFICE and already_lethal:
                continue

            eligible = [i for i in range(n) if hand[i].insignia is Insignia.NONE]
            if len(eligible) < max(1, min_targets):
                continue

            if ins_entry.no_rank_no_suit:
                # Chaos: apply to lowest-value junk card NOT in best play core
                non_core = [i for i in eligible if i not in best_play_set]
                pool = non_core if non_core else eligible
                pool.sort(key=lambda i: (synergy[i], i))
                chosen = tuple(sorted(pool[:max_targets]))
            elif ins_entry.trigger in ("on_held_card", "on_round_end"):
                # Lurk / Bind: apply to card that stays HELD in hand (outside best_play_set)
                non_core = [i for i in eligible if i not in best_play_set]
                if not non_core:
                    continue
                non_core.sort(key=lambda i: (synergy[i], i))
                chosen = tuple(sorted(non_core[:max_targets]))
            else:
                # Seize, Bellow, Opportune Chance, Morph, Sacrifice: prioritize scoring core + highest synergy
                ranked = sorted(
                    eligible,
                    key=lambda i: (1 if i in best_play_set else 0, synergy[i], -i),
                    reverse=True,
                )
                chosen = tuple(sorted(ranked[:max_targets]))

            sim_hand = list(hand)
            for idx in chosen:
                if ins_entry.no_rank_no_suit:
                    sim_hand[idx] = Card(
                        rank=None,
                        suit=None,
                        insignia=target_ins,
                        edition=hand[idx].edition,
                        slot_index=hand[idx].slot_index,
                    )
                else:
                    sim_hand[idx] = replace(hand[idx], insignia=target_ins)
            new_score, _ = _simulate_hand_best_score(sim_hand, prepared, non_scoring_care=non_scoring_care)
            gain = float(new_score - base_score)
            # Permanent upgrades (Bind, Opportune Chance, etc.) still have strong run value even at 0 immediate delta
            run_bonus = 25.0 if ins_entry.trigger == "on_round_end" else 15.0
            prio = gain + run_bonus
            if (
                gain > 0.0 or ins_entry.trigger in ("on_held_card", "on_round_end") or not already_lethal
            ) and prio > best_priority:
                best_priority = prio
                best_action = WaxSealAction(
                    seal_index=slot_idx,
                    seal_name=seal.name,
                    seal_id=entry.id,
                    target_card_indices=chosen,
                    expected_score_gain=max(0.0, gain),
                    reason=f"Apply {ins_entry.id} to {[hand[i].short_label() for i in chosen]} (delta={gain:+.0f})",
                )

        # 3. Apply Edition (Fear +50 Chips, Cunning +10 Integrity, Delight x1.5 Integrity)
        elif kind == "apply_edition" and entry.applies_edition:
            target_ed = Edition.parse(entry.applies_edition, catalog=reg)
            if target_ed is Edition.NONE:
                continue
            eligible = [i for i in range(n) if hand[i].edition is Edition.NONE]
            if len(eligible) < max(1, min_targets):
                continue
            ranked = sorted(
                eligible,
                key=lambda i: (1 if i in best_play_set else 0, synergy[i], -i),
                reverse=True,
            )
            chosen = tuple(sorted(ranked[:max_targets]))
            sim_hand = list(hand)
            for idx in chosen:
                sim_hand[idx] = replace(hand[idx], edition=target_ed)
            new_score, _ = _simulate_hand_best_score(sim_hand, prepared, non_scoring_care=non_scoring_care)
            gain = float(new_score - base_score)
            prio = gain + 35.0
            if prio > best_priority:
                best_priority = prio
                best_action = WaxSealAction(
                    seal_index=slot_idx,
                    seal_name=seal.name,
                    seal_id=entry.id,
                    target_card_indices=chosen,
                    expected_score_gain=max(0.0, gain),
                    reason=f"Apply {target_ed.value} edition to {[hand[i].short_label() for i in chosen]} (delta={gain:+.0f})",
                )

        # 4. Change Suit (up to 3 cards -> target suit)
        elif kind == "change_suit" and entry.target_suit:
            target_suit = Suit.parse(entry.target_suit, catalog=reg)
            if target_suit is None:
                continue
            already_suit = [
                i
                for i in range(n)
                if not hand[i].is_chaos and hand[i].matches_suit(target_suit, suit_merge=prepared.suit_merge)
            ]
            convertible = [
                i
                for i in range(n)
                if not hand[i].is_chaos
                and not hand[i].matches_suit(target_suit, suit_merge=prepared.suit_merge)
            ]
            if not convertible:
                continue
            need_for_flush = max(0, (4 if prepared.four_card_flush_straight else 5) - len(already_suit))
            matches_informant = target_suit in owned_suit_synergies
            can_complete_flush = 0 < need_for_flush <= min(max_targets, len(convertible))

            if not (can_complete_flush or matches_informant):
                continue

            convertible.sort(key=lambda i: (synergy[i], -i), reverse=True)
            pick_n = min(max_targets, len(convertible))
            chosen = tuple(sorted(convertible[:pick_n]))
            sim_hand = list(hand)
            for idx in chosen:
                sim_hand[idx] = replace(hand[idx], suit=target_suit)
            new_score, _ = _simulate_hand_best_score(sim_hand, prepared, non_scoring_care=non_scoring_care)
            gain = float(new_score - base_score)
            if gain <= 0.0 and not matches_informant:
                continue
            prio = gain + (20.0 if matches_informant else 5.0)
            if prio > best_priority:
                best_priority = prio
                best_action = WaxSealAction(
                    seal_index=slot_idx,
                    seal_name=seal.name,
                    seal_id=entry.id,
                    target_card_indices=chosen,
                    expected_score_gain=max(0.0, gain),
                    reason=f"Convert {[hand[i].short_label() for i in chosen]} to {target_suit.value} (delta={gain:+.0f})",
                )

        # 5. Destroy Cards (Decay: prune dead junk or trigger Mole/Assassin/Bandit)
        elif kind == "destroy_cards":
            if has_mole:
                # Mole scales +0.3x Integrity per destroyed Face card
                candidates_d = [
                    i
                    for i in range(n)
                    if i not in best_play_set
                    and hand[i].is_face
                    and hand[i].insignia is Insignia.NONE
                    and hand[i].edition is Edition.NONE
                ]
            else:
                candidates_d = [
                    i
                    for i in range(n)
                    if i not in best_play_set
                    and not hand[i].is_chaos
                    and hand[i].insignia is Insignia.NONE
                    and hand[i].edition is Edition.NONE
                    and (rk := hand[i].rank) is not None
                    and rk <= Rank.SIX
                ]
            if len(candidates_d) < max(1, min_targets):
                continue
            candidates_d.sort(key=lambda i: (synergy[i], i))
            chosen = tuple(sorted(candidates_d[:max_targets]))
            prio = 45.0 if has_destroy_synergy else 12.0
            if prio > best_priority:
                best_priority = prio
                best_action = WaxSealAction(
                    seal_index=slot_idx,
                    seal_name=seal.name,
                    seal_id=entry.id,
                    target_card_indices=chosen,
                    expected_score_gain=0.0,
                    reason=f"Deck-thin {[hand[i].short_label() for i in chosen]} via {entry.id}",
                )

    return best_action
