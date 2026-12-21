from __future__ import annotations

import itertools
from collections.abc import Sequence
from dataclasses import replace

from ..catalog import CatalogRegistry, WaxSealEntry, get_default_catalog
from .evaluator import PreparedContext, prepare_eval_context
from .subset_search import (
    _card_synergy_score,
    _eval_subset,
    _generate_smart_play_subsets,
    _has_held_card_insignia,
    _has_non_scoring_care,
)
from .types import Card, Edition, Insignia, Rank, RunContext, Suit, WaxSeal, WaxSealAction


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
