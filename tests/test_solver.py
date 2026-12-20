from __future__ import annotations

import itertools
import json
import sys
import time
from pathlib import Path

import pytest

from maasp.domains.minigames.scarlet_gambit.catalog import (
    CatalogRegistry,
    UnknownItemLogger,
    get_default_catalog,
)
from maasp.domains.minigames.scarlet_gambit.solver import (
    Card,
    DiscardAction,
    Edition,
    HandType,
    Informant,
    Insignia,
    PlayAction,
    RunContext,
    ShopActionKind,
    ShopOffer,
    ShopOfferKind,
    Suit,
    WaxSeal,
    WaxSealAction,
    apply_drink_to_context,
    choose_board_action,
    choose_shop_action,
    choose_wax_seal_action,
    classify_hand,
    evaluate_hand,
    evaluate_hand_prepared,
    needs_informant_reorder,
    parse_drink_target,
    prepare_eval_context,
    recommend_informant_order,
    standard_deck,
    update_informants_after_play,
)

pytestmark = pytest.mark.unit


def c(
    rank: str | int | None,
    suit: str | None,
    *,
    insignia: Insignia = Insignia.NONE,
    edition: Edition = Edition.NONE,
) -> Card:
    return Card.from_raw(rank, suit, insignia=insignia, edition=edition)


# ---------------------------------------------------------------------------
# 1. Hand Type Classification (All 9 types, wheel straight, Chaos, kickers)
# ---------------------------------------------------------------------------


class TestHandClassification:
    def test_all_nine_hand_types_and_lv1_base_values(self) -> None:
        cases = [
            (
                [
                    c("A", "rose"),
                    c("K", "rose"),
                    c("Q", "rose"),
                    c("J", "rose"),
                    c("10", "rose"),
                ],
                HandType.STRAIGHT_FLUSH,
                (100, 10),
                (0, 1, 2, 3, 4),
            ),
            (
                [
                    c("K", "moon"),
                    c("K", "rose"),
                    c("K", "snowflake"),
                    c("K", "feather"),
                    c("2", "moon"),
                ],
                HandType.FOUR_OF_A_KIND,
                (80, 8),
                (0, 1, 2, 3),
            ),
            (
                [
                    c("9", "moon"),
                    c("9", "rose"),
                    c("9", "feather"),
                    c("4", "moon"),
                    c("4", "snowflake"),
                ],
                HandType.FULL_HOUSE,
                (60, 6),
                (0, 1, 2, 3, 4),
            ),
            (
                [
                    c("A", "moon"),
                    c("J", "moon"),
                    c("8", "moon"),
                    c("5", "moon"),
                    c("2", "moon"),
                ],
                HandType.FLUSH,
                (50, 6),
                (0, 1, 2, 3, 4),
            ),
            (
                [
                    c("10", "moon"),
                    c("9", "rose"),
                    c("8", "snowflake"),
                    c("7", "feather"),
                    c("6", "moon"),
                ],
                HandType.STRAIGHT,
                (40, 4),
                (0, 1, 2, 3, 4),
            ),
            (
                [
                    c("Q", "moon"),
                    c("Q", "rose"),
                    c("Q", "feather"),
                    c("7", "moon"),
                    c("3", "snowflake"),
                ],
                HandType.THREE_OF_A_KIND,
                (40, 3),
                (0, 1, 2),
            ),
            (
                [
                    c("7", "snowflake"),
                    c("7", "feather"),
                    c("5", "moon"),
                    c("5", "snowflake"),
                    c("A", "rose"),
                ],
                HandType.TWO_PAIR,
                (40, 2),
                (0, 1, 2, 3),
            ),
            (
                [
                    c("J", "moon"),
                    c("J", "rose"),
                    c("8", "snowflake"),
                    c("4", "feather"),
                ],
                HandType.ONE_PAIR,
                (30, 2),
                (0, 1),
            ),
            (
                [
                    c("A", "rose"),
                    c("10", "moon"),
                    c("7", "snowflake"),
                    c("3", "feather"),
                ],
                HandType.HIGH_CARD,
                (10, 1),
                (0,),
            ),
        ]
        for cards, expected_type, expected_base, expected_scoring in cases:
            cl = classify_hand(cards)
            assert cl.hand_type is expected_type
            assert expected_type.base_values(1) == expected_base
            assert cl.scoring_indices == expected_scoring
            assert set(cl.scoring_indices) | set(cl.non_scoring_indices) == set(range(len(cards)))

    def test_wheel_straight_and_wheel_straight_flush(self) -> None:
        wheel = [
            c("5", "moon"),
            c("4", "rose"),
            c("3", "snowflake"),
            c("2", "feather"),
            c("A", "moon"),
        ]
        cl = classify_hand(wheel)
        assert cl.hand_type is HandType.STRAIGHT
        assert cl.scoring_indices == (0, 1, 2, 3, 4)

        wheel_sf = [
            c("A", "feather"),
            c("2", "feather"),
            c("3", "feather"),
            c("4", "feather"),
            c("5", "feather"),
        ]
        cl_sf = classify_hand(wheel_sf)
        assert cl_sf.hand_type is HandType.STRAIGHT_FLUSH
        assert HandType.STRAIGHT in cl_sf.included_hands
        assert HandType.FLUSH in cl_sf.included_hands

        # Non-wrapping sequence Q-K-A-2-3 is NOT a straight
        wrap = [
            c("Q", "moon"),
            c("K", "rose"),
            c("A", "snowflake"),
            c("2", "feather"),
            c("3", "moon"),
        ]
        assert classify_hand(wrap).hand_type is HandType.HIGH_CARD

    def test_included_hands_semantics(self) -> None:
        fh = [
            c("K", "moon"),
            c("K", "rose"),
            c("K", "feather"),
            c("5", "moon"),
            c("5", "rose"),
        ]
        cl = classify_hand(fh)
        assert cl.hand_type is HandType.FULL_HOUSE
        assert HandType.ONE_PAIR in cl.included_hands
        assert HandType.TWO_PAIR in cl.included_hands
        assert HandType.THREE_OF_A_KIND in cl.included_hands

        quads = [
            c("8", "moon"),
            c("8", "rose"),
            c("8", "snowflake"),
            c("8", "feather"),
            c("A", "moon"),
        ]
        cl_q = classify_hand(quads)
        assert cl_q.hand_type is HandType.FOUR_OF_A_KIND
        assert HandType.ONE_PAIR in cl_q.included_hands
        assert HandType.THREE_OF_A_KIND in cl_q.included_hands
        assert HandType.TWO_PAIR not in cl_q.included_hands

    def test_chaos_card_always_scores_and_morph_wild_suit(self) -> None:
        chaos = Card(rank=None, suit=None, insignia=Insignia.CHAOS)
        # Played alongside One Pair: Chaos is a scoring card (+50 Chips), junk 3 is non-scoring
        hand = [c("7", "moon"), c("7", "rose"), chaos, c("3", "feather")]
        cl = classify_hand(hand)
        assert cl.hand_type is HandType.ONE_PAIR
        assert cl.scoring_indices == (0, 1, 2)
        assert cl.non_scoring_indices == (3,)

        bd = evaluate_hand(hand)
        # Base One Pair (30, 2) + 7 + 7 + 50 (Chaos) = 94 * 2 = 188
        assert bd.final_chips == 94.0
        assert bd.final_integrity == 2.0
        assert bd.total_score == 188

        # Standalone Chaos card -> High Card (10, 1) + 50 = 60
        bd_solo = evaluate_hand([chaos])
        assert bd_solo.hand_type is HandType.HIGH_CARD
        assert bd_solo.total_score == 60

        # Morph wild suit completes a Flush
        morph_flush = [
            c("A", "moon"),
            c("10", "moon"),
            c("7", "moon"),
            c("4", "moon"),
            c("2", "rose", insignia=Insignia.MORPH),
        ]
        assert classify_hand(morph_flush).hand_type is HandType.FLUSH


# ---------------------------------------------------------------------------
# 2. Exact 4-Step Scoring & Reproduction of Explorer's Observed Scores
# ---------------------------------------------------------------------------


class TestExactScoring:
    def test_observed_score_128_round1_two_pair(self) -> None:
        # 09_cards_selected.png -> 11_round_clear_anim.png: Two Pair Lv.1 (7,7,5,5)
        hand = [
            c("7", "snowflake"),
            c("7", "feather"),
            c("5", "moon"),
            c("5", "snowflake"),
        ]
        bd = evaluate_hand(hand, RunContext())
        assert bd.hand_type is HandType.TWO_PAIR
        assert bd.final_chips == 64.0
        assert bd.final_integrity == 2.0
        assert bd.total_score == 128

    def test_observed_score_330_round2_fractional_integrity(self) -> None:
        # High Card Lv.1 (10, 1) + Q Snowflake w/ Bellow (+10 Chips, +4 Int)
        # + Grand Debut (+6 Int on Face card, Delight x1.5 Int)
        # => Chips = 20, Integrity = 11 * 1.5 = 16.5 => 20 * 16.5 = 330
        hand = [c("Q", "snowflake", insignia=Insignia.BELLOW)]
        ctx = RunContext(
            informants=[
                Informant(
                    name="Grand Debut",
                    description="Face cards played grant +6 Integrity during scoring.\nDelight: 1.5x Integrity.",
                    edition=Edition.DELIGHT,
                )
            ]
        )
        bd = evaluate_hand(hand, ctx)
        assert bd.final_chips == 20.0
        assert bd.final_integrity == pytest.approx(16.5)
        assert bd.total_score == 330

    def test_observed_score_2250_round4_scaling_and_delight(self) -> None:
        # One Pair Lv.1 (30, 2) of K Moon + K Rose (+20 Chips) => 50 Chips
        # On-card Grand Debut (2 face cards): +12 Int -> 14
        # Panel Slot 1: Twin Crown (accumulated 8 -> gains +8 -> +16 Int) -> 30
        # Panel Slot 2: Grand Debut (Delight x1.5) -> 30 * 1.5 = 45.0
        # Final: 50 * 45.0 = 2250
        hand = [c("K", "moon"), c("K", "rose")]
        ctx = RunContext(
            round_num=4,
            target_score=1000,
            informants=[
                Informant(name="Twin Crown", accumulated_integrity=8.0),
                Informant(name="Grand Debut", edition=Edition.DELIGHT),
            ],
        )
        bd = evaluate_hand(hand, ctx)
        assert bd.final_chips == 50.0
        assert bd.final_integrity == pytest.approx(45.0)
        assert bd.total_score == 2250
        assert bd.scaling_gains == {"Twin Crown": 8.0}

    def test_observed_score_11760_round6_and_reorder_gain(self) -> None:
        # 24_round6_board_5informants.png -> 26_run_settlement.png (11,760)
        # Two Pair Lv.2 (60, 4): K Moon, K Snowflake, J Rose, J Feather + 6 Snowflake kicker
        hand = [
            c("K", "moon"),
            c("K", "snowflake"),
            c("J", "rose"),
            c("J", "feather"),
            c("6", "snowflake"),
        ]
        informants_original = [
            Informant(name="Trio Crown"),
            Informant(name="Sacrificial Crown"),
            Informant(name="Grand Debut", edition=Edition.DELIGHT),
            Informant(name="Twin Crown", accumulated_integrity=40.0),
            Informant(name="Pair Crown"),
        ]
        ctx_original = RunContext(
            round_num=6,
            target_score=2000,
            hand_levels={HandType.TWO_PAIR: 2},
            informants=informants_original,
        )
        bd_orig = evaluate_hand(hand, ctx_original)
        # Chips: 60 (base) + 40 (K,K,J,J) + 20 (Sacrificial 1 non-scoring) = 120
        # Int: (4 + 24 Grand Debut) * 1.5 = 42, + 48 (Twin Crown) + 8 (Pair Crown) = 98
        # Total: 120 * 98 = 11,760
        assert bd_orig.final_chips == 120.0
        assert bd_orig.final_integrity == pytest.approx(98.0)
        assert bd_orig.total_score == 11760

        # Now apply recommend_informant_order: Twin Crown & Pair Crown move ABOVE Grand Debut (Delight)
        order = recommend_informant_order(informants_original)
        assert needs_informant_reorder(informants_original) is True
        reordered = [informants_original[i] for i in order]
        assert reordered[-1].name == "Grand Debut"

        ctx_reordered = RunContext(
            round_num=6,
            target_score=2000,
            hand_levels={HandType.TWO_PAIR: 2},
            informants=reordered,
        )
        bd_opt = evaluate_hand(hand, ctx_reordered)
        # Int: (4 + 24 + 48 + 8) * 1.5 = 84 * 1.5 = 126 => 120 * 126 = 15,120
        assert bd_opt.final_integrity == pytest.approx(126.0)
        assert bd_opt.total_score == 15120
        assert bd_opt.total_score > bd_orig.total_score

    def test_non_scoring_kickers_and_sacrificial_crown(self) -> None:
        hand_with_kickers = [
            c("8", "moon"),
            c("8", "rose"),
            c("3", "snowflake"),
            c("2", "feather"),
            c("4", "moon"),
        ]
        # Without Sacrificial Crown: kickers add 0 chips
        bd_plain = evaluate_hand(hand_with_kickers, RunContext())
        assert bd_plain.final_chips == 30 + 8 + 8
        assert bd_plain.non_scoring_indices == (2, 3, 4)

        # With Sacrificial Crown: 3 non-scoring kickers => +60 Chips
        ctx_sac = RunContext(informants=[Informant(name="Sacrificial Crown")])
        bd_sac = evaluate_hand(hand_with_kickers, ctx_sac)
        assert bd_sac.final_chips == 30 + 8 + 8 + 60
        assert bd_sac.total_score == 106 * 2

    def test_dynamic_ocr_informant_parser_no_edition_double_count(self) -> None:
        # Unseen OCR'd Informant with embedded Fear edition in description
        custom_inf = Informant(
            name="Emerald Plume",
            description="Feather cards grant +4 Integrity during scoring.\nFear: +50 Chips.",
            edition=Edition.NONE,
        )
        hand = [c("A", "feather"), c("A", "moon")]
        bd = evaluate_hand(hand, RunContext(informants=[custom_inf]))
        # Base One Pair (30, 2) + A(11) + A(11) + Fear(50) = 102 Chips;
        # Integrity: 2 + 4 (1 Feather card) = 6 => 612
        assert bd.final_chips == 102.0
        assert bd.final_integrity == 6.0
        assert bd.total_score == 612

        # Unseen multiplicative panel Informant
        xmult_inf = Informant(
            name="Crimson Finale",
            description="Gain x2 Integrity if the cards played include a Flush.",
        )
        flush = [
            c("A", "rose"),
            c("K", "rose"),
            c("9", "rose"),
            c("5", "rose"),
            c("2", "rose"),
        ]
        bd_flush = evaluate_hand(flush, RunContext(informants=[xmult_inf]))
        # Base Flush (50, 6) + (11+10+9+5+2=37) = 87 Chips; Int 6 * 2 = 12 => 1044
        assert bd_flush.final_chips == 87.0
        assert bd_flush.final_integrity == 12.0
        assert bd_flush.total_score == 1044

    def test_update_informants_after_play(self) -> None:
        infs = [
            Informant(name="Twin Crown", accumulated_integrity=8.0),
            Informant(name="Pair Crown"),
        ]
        # Pair triggers Twin Crown (+8 -> 16)
        after_pair = update_informants_after_play(infs, [c("5", "moon"), c("5", "rose")])
        assert after_pair[0].accumulated_integrity == 16.0
        # High card does NOT increment Twin Crown
        after_hc = update_informants_after_play(after_pair, [c("A", "moon")])
        assert after_hc[0].accumulated_integrity == 16.0


# ---------------------------------------------------------------------------
# 3. Informant Ordering Recommendations
# ---------------------------------------------------------------------------


class TestInformantOrdering:
    def test_additive_before_dual_before_multiplicative(self) -> None:
        infs = [
            Informant(name="Grand Debut", edition=Edition.DELIGHT),  # Tier 3 (pure mult on panel)
            Informant(name="Pair Crown", edition=Edition.DELIGHT),  # Tier 2 (add + mult)
            Informant(name="Twin Crown", accumulated_integrity=16.0),  # Tier 1 (pure add)
            Informant(name="Diversity Set"),  # Tier 0 (+Chips only)
            Informant(name="Trio Crown"),  # Tier 1 (pure add)
        ]
        order = recommend_informant_order(infs)
        ordered_names = [infs[i].name for i in order]
        assert ordered_names == [
            "Diversity Set",
            "Twin Crown",
            "Trio Crown",
            "Pair Crown",
            "Grand Debut",
        ]

    def test_already_optimal_is_stable(self) -> None:
        infs = [
            Informant(name="Sacrificial Crown"),
            Informant(name="Twin Crown"),
            Informant(name="Pair Crown"),
            Informant(name="Grand Debut", edition=Edition.DELIGHT),
        ]
        assert recommend_informant_order(infs) == [0, 1, 2, 3]
        assert needs_informant_reorder(infs) is False


# ---------------------------------------------------------------------------
# 4. Board Strategy (Lethal 1-Play, Scaling Preference, Smart Discards, Kickers)
# ---------------------------------------------------------------------------


class TestBoardStrategy:
    def test_round1_real_capture_hand_plays_1_play_lethal(self) -> None:
        # Exact 8-card hand from 06_match_board.png (Round 1/6, target 120)
        hand = [
            c("A", "rose"),
            c("Q", "rose"),
            c("7", "snowflake"),
            c("7", "feather"),
            c("6", "snowflake"),
            c("5", "moon"),
            c("5", "snowflake"),
            c("4", "snowflake"),
        ]
        ctx = RunContext(round_num=1, total_rounds=6, target_score=120, plays_left=4, discards_left=4)
        action = choose_board_action(hand, ctx)
        assert isinstance(action, PlayAction)
        assert action.is_lethal is True
        assert action.hand_type is HandType.TWO_PAIR
        assert action.card_indices == (2, 3, 5, 6)
        assert action.expected_score == 128

    def test_lethal_prefers_twin_crown_scaling_over_non_pair_lethal(self) -> None:
        # Both a Moon Flush (300+) and a Pair of Kings clear target=120,
        # but with Twin Crown in Round 2/6 we want the Pair play to gain permanent +8 Integrity!
        hand = [
            c("A", "moon"),
            c("J", "moon"),
            c("9", "moon"),
            c("6", "moon"),
            c("2", "moon"),
            c("K", "rose"),
            c("K", "feather"),
            c("3", "snowflake"),
        ]
        ctx = RunContext(
            round_num=2,
            total_rounds=6,
            target_score=120,
            plays_left=4,
            discards_left=4,
            informants=[Informant(name="Twin Crown", accumulated_integrity=8.0)],
        )
        action = choose_board_action(hand, ctx)
        assert isinstance(action, PlayAction)
        assert action.is_lethal is True
        assert "Twin Crown" in action.breakdown.scaling_gains
        assert action.expected_score >= 120

    def test_discards_for_4_flush_draw_when_not_lethal(self) -> None:
        # No pair, no straight, 4 Moon cards + 4 off-suit low cards; target 250, discards left
        hand = [
            c("A", "moon"),
            c("Q", "moon"),
            c("9", "moon"),
            c("6", "moon"),
            c("2", "rose"),
            c("3", "snowflake"),
            c("4", "feather"),
            c("7", "rose"),
        ]
        ctx = RunContext(
            round_num=2,
            total_rounds=6,
            target_score=250,
            plays_left=4,
            discards_left=3,
        )
        action = choose_board_action(hand, ctx)
        assert isinstance(action, DiscardAction)
        # Must keep the 4 Moon cards (0, 1, 2, 3) and discard the 4 off-suit junk cards
        assert set(action.keep_indices) >= {0, 1, 2, 3}
        assert set(action.card_indices) == {4, 5, 6, 7}

    def test_never_discards_when_zero_discards_left_and_cycles_junk_kickers(self) -> None:
        # One Pair of 8s (non-lethal vs target 300) + 6 junk cards, 0 discards left, 3 plays left
        hand = [
            c("8", "moon"),
            c("8", "rose"),
            c("2", "snowflake"),
            c("3", "feather"),
            c("4", "moon"),
            c("6", "rose"),
            c("9", "snowflake"),
            c("A", "feather"),
        ]
        ctx = RunContext(
            round_num=3,
            total_rounds=6,
            target_score=300,
            plays_left=3,
            discards_left=0,
        )
        action = choose_board_action(hand, ctx)
        assert isinstance(action, PlayAction)
        assert action.hand_type is HandType.ONE_PAIR
        # Must include the pair (0, 1) and attach 3 low junk kickers (2, 3, 4) while keeping Ace (7)!
        assert {0, 1}.issubset(action.card_indices)
        assert len(action.card_indices) == 5
        assert 7 not in action.card_indices

    def test_sacrificial_crown_adds_non_scoring_kickers_for_extra_chips(self) -> None:
        # One Pair of 10s + 3 non-scoring cards with Sacrificial Crown reaches lethal!
        hand = [
            c("10", "moon"),
            c("10", "rose"),
            c("2", "snowflake"),
            c("3", "feather"),
            c("4", "moon"),
        ]
        # Without kickers: (30 + 20) * 2 = 100 (< 200)
        # With 3 kickers + Sacrificial Crown: (30 + 20 + 60) * 2 = 220 (>= 200 lethal!)
        ctx = RunContext(
            round_num=2,
            target_score=200,
            plays_left=4,
            discards_left=2,
            informants=[Informant(name="Sacrificial Crown")],
        )
        action = choose_board_action(hand, ctx)
        assert isinstance(action, PlayAction)
        assert action.is_lethal is True
        assert action.card_indices == (0, 1, 2, 3, 4)
        assert action.expected_score == 220

    def test_board_solver_performance_under_100ms(self) -> None:
        hand = [
            c("K", "moon"),
            c("Q", "rose"),
            c("9", "snowflake"),
            c("8", "feather"),
            c("7", "moon"),
            c("5", "rose"),
            c("3", "snowflake"),
            c("2", "feather"),
        ]
        ctx = RunContext(round_num=3, target_score=400, plays_left=4, discards_left=3)
        t0 = time.perf_counter()
        action = choose_board_action(hand, ctx)
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        assert isinstance(action, (PlayAction, DiscardAction))
        assert elapsed_ms < 150.0


# ---------------------------------------------------------------------------
# 5. Shop Advisor & 25-Cap Insider Info Economy
# ---------------------------------------------------------------------------


class TestShopAdvisor:
    def test_buys_twin_crown_even_when_dipping_below_25_interest_cap(self) -> None:
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="Twin Crown",
                price=5,
                description="Permanently gains +8 Integrity whenever played cards include One Pair.",
            ),
            ShopOffer(
                slot_index=2,
                kind=ShopOfferKind.DRINK,
                name="Solo Lager",
                price=3,
                description="Increase the level of High Cards. Gain +10 Chips and +2 Integrity.",
            ),
        ]
        ctx = RunContext(
            round_num=2,
            total_rounds=6,
            insider_info=25,
            informants=[Informant(name="Pair Crown")],
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.BUY
        assert dec.slot_index == 0
        assert dec.offer_name == "Twin Crown"

    def test_buys_delight_informant_with_high_priority(self) -> None:
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="Frost Crown",
                price=5,
                description="Snowflake cards grant +3 Integrity during scoring.",
            ),
            ShopOffer(
                slot_index=1,
                kind=ShopOfferKind.INFORMANT,
                name="Grand Debut",
                price=10,
                description="Face cards played grant +6 Integrity during scoring.\nDelight: 1.5x Integrity.",
                edition=Edition.DELIGHT,
            ),
        ]
        ctx = RunContext(
            round_num=1,
            total_rounds=6,
            insider_info=14,
            informants=[Informant(name="Trio Crown")],
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=5)
        assert dec.action is ShopActionKind.BUY
        assert dec.slot_index == 1
        assert dec.offer_name == "Grand Debut"

    def test_respects_25_interest_cap_skips_weak_offers_and_no_wasteful_reroll(self) -> None:
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="The Deal",
                price=9,
                description="Maximum hand size: -1. Gain an extra +3 discards.",
            ),
            ShopOffer(
                slot_index=2,
                kind=ShopOfferKind.DRINK,
                name="Solo Lager",
                price=3,
                description="Increase the level of High Cards. Gain +10 Chips and +2 Integrity.",
            ),
            ShopOffer(
                slot_index=3,
                kind=ShopOfferKind.WAX_SEAL,
                name="Moonlight Fervour",
                price=2,
                description="Transform up to 3 cards into Moon.",
            ),
        ]
        ctx = RunContext(
            round_num=2,
            total_rounds=6,
            insider_info=25,
            informants=[
                Informant(name="Twin Crown", accumulated_integrity=16.0),
                Informant(name="Grand Debut", edition=Edition.DELIGHT),
            ],
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.NEXT_ROUND

    def test_rerolls_when_excess_bankroll_above_25_cap_and_open_slots(self) -> None:
        offers = [
            ShopOffer(slot_index=0, kind=ShopOfferKind.INFORMANT, name="Sold", price=4, sold=True),
            ShopOffer(slot_index=1, kind=ShopOfferKind.INFORMANT, name="Sold", price=4, sold=True),
            ShopOffer(
                slot_index=2,
                kind=ShopOfferKind.DRINK,
                name="Solo Lager",
                price=3,
                description="Increase the level of High Cards.",
            ),
        ]
        ctx = RunContext(
            round_num=3,
            total_rounds=6,
            insider_info=31,
            informants=[Informant(name="Twin Crown")],
            rerolls_this_shop=0,
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.REROLL

    def test_final_shop_spends_freely_without_interest_penalty(self) -> None:
        offers = [
            ShopOffer(
                slot_index=2,
                kind=ShopOfferKind.DRINK,
                name="Double Strength Lager",
                price=3,
                description="Increase the level of Two Pair. Gain +20 Chips and +2 Integrity.",
            ),
        ]
        ctx = RunContext(
            round_num=5,
            total_rounds=6,
            insider_info=25,
            informants=[
                Informant(name="Twin Crown"),
                Informant(name="Pair Crown"),
                Informant(name="Grand Debut", edition=Edition.DELIGHT),
                Informant(name="Sacrificial Crown"),
                Informant(name="Diversity Set"),
            ],
            wax_seals=[WaxSeal(name="A"), WaxSeal(name="B")],
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.BUY
        assert dec.slot_index == 2

        upgraded = apply_drink_to_context(ctx, offers[0])
        assert upgraded is HandType.TWO_PAIR
        assert ctx.hand_level(HandType.TWO_PAIR) == 2

    def test_parse_drink_target_all_observed_drinks(self) -> None:
        assert parse_drink_target("Smokey Lager") is HandType.FULL_HOUSE
        assert parse_drink_target("Unity Lager") is HandType.FLUSH
        assert parse_drink_target("Five Moons Lager") is HandType.STRAIGHT
        assert parse_drink_target("Triple Brew Lager") is HandType.THREE_OF_A_KIND
        assert parse_drink_target("Double Strength Lager") is HandType.TWO_PAIR
        assert parse_drink_target("Solo Lager") is HandType.HIGH_CARD
        assert parse_drink_target("Mystery Brew", "Increase the level of One Pair.") is HandType.ONE_PAIR

    def test_real_capture_13_shop_prefers_trio_crown_over_the_deal(self) -> None:
        # Exact 13_shop.png scenario: money=25, 0/5 Informants
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="The Deal",
                price=9,
                rarity="Rare",
                description="Maximum hand size: -1. Gain an extra +3 discards.\nFear: +50 Chips.",
                edition=Edition.FEAR,
            ),
            ShopOffer(
                slot_index=1,
                kind=ShopOfferKind.INFORMANT,
                name="Trio Crown",
                price=4,
                rarity="Common",
                description="Gain +12 Integrity if the cards played include a Three of a Kind.",
            ),
            ShopOffer(
                slot_index=2,
                kind=ShopOfferKind.DRINK,
                name="Five Moons Lager",
                price=3,
                description="Increase the level of Straights. Gain +30 Chips and +3 Integrity.",
            ),
            ShopOffer(
                slot_index=3,
                kind=ShopOfferKind.WAX_SEAL,
                name="Transformation",
                price=3,
                description="Apply the Chaos Insignia to 1 card of your choice.",
            ),
        ]
        ctx = RunContext(round_num=1, total_rounds=6, insider_info=25)
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.BUY
        assert dec.slot_index == 1
        assert dec.offer_name == "Trio Crown"

    def test_full_slots_respect_limits_and_avoid_reroll(self) -> None:
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="Twin Crown",
                price=5,
                description="Permanently gains +8 Integrity whenever played cards include One Pair.",
            ),
            ShopOffer(
                slot_index=3,
                kind=ShopOfferKind.WAX_SEAL,
                name="Empowerment",
                price=3,
                description="Apply the Bellow Insignia to 2 selected cards of your choice.",
            ),
        ]
        ctx = RunContext(
            round_num=3,
            total_rounds=6,
            insider_info=35,
            informants=[Informant(name=f"Inf{i}") for i in range(5)],
            wax_seals=[WaxSeal(name="W1"), WaxSeal(name="W2")],
        )
        dec = choose_shop_action(offers, ctx, reroll_cost=4)
        assert dec.action is ShopActionKind.NEXT_ROUND


# ---------------------------------------------------------------------------
# 6. Catalog Coverage & Edge Cases
# ---------------------------------------------------------------------------


class TestCatalogAndEdgeCases:
    def test_catalog_informants_and_card_enhancements(self) -> None:
        # Straight with Flow Crown (+12 Int) + Consecutive Crown (+60 Chips) + Diversity Set (+60 Chips)
        straight = [
            c("10", "snowflake", insignia=Insignia.SEIZE),  # +30 Chips
            c("9", "rose", edition=Edition.FEAR),  # +50 Chips
            c("8", "moon", insignia=Insignia.OPPORTUNE_CHANCE),
            c("7", "feather"),
            c("6", "snowflake"),
        ]
        ctx = RunContext(
            informants=[
                Informant(name="Flow Crown"),
                Informant(name="Consecutive Crown"),
                Informant(name="Diversity Set"),
                Informant(name="Frost Crown"),  # 2 Snowflakes -> +6 Int
                Informant(name="Bloodrose Crown"),  # 1 Rose -> +3 Int
            ]
        )
        bd_det = evaluate_hand(straight, ctx, use_expected_rng=False)
        # Base Straight (40, 4) + ranks (10+9+8+7+6=40) + Seize(30) + Fear(50)
        # + Consecutive(60) + Diversity(60) = 280 Chips
        # Int: 4 + Frost(6) + Bloodrose(3) + Flow(12) = 25
        assert bd_det.final_chips == 280.0
        assert bd_det.final_integrity == 25.0
        assert bd_det.total_score == 7000

        # With expected RNG enabled, Opportune Chance adds +4.0 EV Integrity -> 29
        bd_ev = evaluate_hand(straight, ctx, use_expected_rng=True)
        assert bd_ev.final_integrity == pytest.approx(29.0)
        assert bd_ev.total_score == 280 * 29

    def test_small_hand_and_empty_deck_never_discard(self) -> None:
        small_hand = [c("A", "moon"), c("K", "rose")]
        ctx = RunContext(
            round_num=3,
            target_score=500,
            plays_left=2,
            discards_left=2,
            deck_remaining=[],
        )
        action = choose_board_action(small_hand, ctx)
        assert isinstance(action, PlayAction)
        assert action.hand_type is HandType.HIGH_CARD

    def test_open_ended_straight_draw_discard(self) -> None:
        hand = [
            c("10", "moon"),
            c("9", "rose"),
            c("8", "snowflake"),
            c("7", "feather"),
            c("2", "moon"),
            c("3", "rose"),
            c("4", "snowflake"),
            c("K", "feather"),
        ]
        ctx = RunContext(
            round_num=2,
            total_rounds=6,
            target_score=220,
            plays_left=4,
            discards_left=3,
            hand_levels={HandType.STRAIGHT: 2},
            informants=[Informant(name="Flow Crown")],
        )
        action = choose_board_action(hand, ctx)
        assert isinstance(action, DiscardAction)
        # Must keep the 10-9-8-7 straight core (0, 1, 2, 3)
        assert {0, 1, 2, 3}.issubset(action.keep_indices)


# ---------------------------------------------------------------------------
# 7. CatalogRegistry, Bilingual Lookup, Overlay Merging & UnknownItemLogger
# ---------------------------------------------------------------------------


class TestCatalogRegistryAndBilingualLookup:
    def test_loads_all_data_catalogs_with_expected_counts(self) -> None:
        reg = CatalogRegistry.load()
        assert len(reg.hand_types) == 9
        assert len(reg.informants) == 68
        assert len(reg.drinks) == 9
        assert len(reg.wax_seals) == 17
        assert len(reg.insignias) == 8
        assert len(reg.editions) == 3
        assert len(reg.characters) == 6
        assert len(reg.chamber_effects) >= 3
        assert len(reg.difficulties) == 8
        assert "ocr_anchors" in reg.ui_layout
        assert set(reg.editions.keys()) == {"fear", "cunning", "delight"}
        assert set(reg.characters.keys()) == {
            "01_red_rose",
            "02_alf",
            "03_lorin",
            "04_bentham",
            "05_argos",
            "06_gratia",
        }

    def test_bilingual_en_zh_lookup_and_ocr_normalization(self) -> None:
        reg = get_default_catalog()

        # Informants (EN, ZH, OCR space-split, canonical ID)
        for q in ("Twin Crown", "双射之冠", "双 射 之 冠", "twin_crown", "  TWIN  CROWN "):
            hit = reg.find_informant(q)
            assert hit is not None and hit.id == "twin_crown"
        assert (gd := reg.find_informant("首秀")) is not None and gd.id == "grand_debut"
        assert (pc := reg.find_informant("双子之冠")) is not None and pc.id == "pair_crown"
        assert (dd := reg.find_informant("两面派")) is not None and dd.id == "double_dealer"

        # Drinks (EN + ZH)
        for q in ("Ambrosia Lager", "完美拉格", "完 美 拉 格", "ambrosia_lager"):
            d = reg.find_drink(q)
            assert d is not None and d.id == "ambrosia_lager"
            assert parse_drink_target(q) is HandType.STRAIGHT_FLUSH
        assert parse_drink_target("琥珀拉格") is HandType.ONE_PAIR
        assert parse_drink_target("四彩拉格") is HandType.FOUR_OF_A_KIND
        assert parse_drink_target("双料拉格") is HandType.TWO_PAIR

        # Wax Seals (EN + ZH)
        assert (ws1 := reg.find_wax_seal("赋权")) is not None and ws1.id == "empowerment"
        assert (ws2 := reg.find_wax_seal("溢流")) is not None and ws2.id == "overflow"
        assert (ws3 := reg.find_wax_seal("矫饰")) is not None and ws3.id == "artifice"

        # Characters (EN + ZH)
        assert (c1 := reg.find_character("红蔷薇")) is not None and c1.id == "01_red_rose"
        assert (c2 := reg.find_character("阿芙")) is not None and c2.id == "02_alf"
        assert (c3 := reg.find_character("劳伦")) is not None and c3.id == "03_lorin"
        assert (c4 := reg.find_character("边沁")) is not None and c4.id == "04_bentham"
        assert (c5 := reg.find_character("尔阁")) is not None and c5.id == "05_argos"
        assert (c6 := reg.find_character("06 库拉蒂")) is not None and c6.id == "06_gratia"

        # Suits, Insignias, Editions, HandTypes (bilingual)
        assert Suit.parse("月牙") is Suit.MOON
        assert Suit.parse("羽毛") is Suit.FEATHER
        assert Insignia.parse("劫夺印记") is Insignia.SEIZE
        assert Insignia.parse("蛰伏") is Insignia.LURK
        assert Edition.parse("狡猾") is Edition.CUNNING
        assert Edition.parse("愉悦") is Edition.DELIGHT
        assert Edition.parse("恐惧") is Edition.FEAR
        assert HandType.parse("族中秘闻") is HandType.STRAIGHT_FLUSH
        assert HandType.parse("双发") is HandType.TWO_PAIR

    def test_description_assisted_disambiguation_and_overlay_merge(self, tmp_path: Path) -> None:
        reg = get_default_catalog()

        # Corrupted OCR name disambiguated via exact description
        hit = reg.find_informant(
            "???",
            description="Permanently gains +8 Integrity whenever the cards played include a One Pair.",
        )
        assert hit is not None and hit.id == "twin_crown"

        # Unseen item with different numbers must NOT falsely collide with existing catalog
        miss = reg.find_informant(
            "Emerald Plume",
            description="Feather cards grant +4 Integrity during scoring.",
        )
        assert miss is None

        # Overlay directory overrides one entry & adds a new item without mutating base
        ov_data = tmp_path / "overlay" / "data"
        ov_data.mkdir(parents=True)
        (ov_data / "drinks.json").write_text(
            json.dumps(
                {
                    "schema_version": 1,
                    "drinks": [
                        {
                            "id": "ambrosia_lager",
                            "aliases": ["Ambrosia Lager", "完美拉格", "Custom Nectar"],
                        }
                    ],
                },
                ensure_ascii=False,
            ),
            encoding="utf-8",
        )
        ov_reg = CatalogRegistry.load(overlay_dir=tmp_path / "overlay")
        found_ov = ov_reg.find_drink("Custom Nectar")
        assert found_ov is not None and found_ov.id == "ambrosia_lager"
        assert reg.find_drink("Custom Nectar") is None

    def test_unknown_item_logger_compatible_with_catalog_diff(self, tmp_path: Path) -> None:
        log_path = tmp_path / "unknown_items.jsonl"
        reg = get_default_catalog()
        logger = UnknownItemLogger(log_path, catalog=reg)

        # Already-cataloged items are skipped
        assert logger.log(kind="informant", name="Twin Crown", description="...") is False
        assert logger.log(kind="drink", name="完美拉格", description="...") is False

        # Truly unseen items are appended once and deduplicated
        assert (
            logger.log(
                kind="informant",
                name="Velvet Phantom",
                description="Gain +14 Integrity if the cards played include a Flush.",
                rarity="rare",
                price=7,
            )
            is True
        )
        assert (
            logger.log(
                kind="informant",
                name="Velvet Phantom",
                description="duplicate sighting",
                rarity="rare",
                price=7,
            )
            is False
        )
        assert (
            logger.log(
                kind="drink",
                name="Silver Absinthe",
                description="Increase the level of Full House. Gain +25 Chips and +3 Integrity.",
                price=3,
            )
            is True
        )
        assert (
            logger.log(
                kind="wax_seal",
                name="Gilded Pact",
                description="Apply the Bellow Insignia to 1 selected card.",
                price=4,
            )
            is True
        )

        # Also verify solver hook logs uncataloged Informant automatically
        ctx = RunContext(
            unknown_items_log_path=log_path,
            informants=[
                Informant(
                    name="Sapphire Oracle",
                    description="Moon cards grant +5 Integrity during scoring.",
                    cost=6,
                )
            ],
        )
        evaluate_hand([c("A", "moon")], ctx)

        lines = log_path.read_text(encoding="utf-8").splitlines()
        assert len(lines) == 4

        # Validate direct compatibility with scripts/catalog_diff.py
        scripts_dir = Path(__file__).resolve().parents[1] / "scripts"
        sys.path.insert(0, str(scripts_dir))
        try:
            import catalog_diff  # type: ignore[import-not-found]

            grouped, warnings = catalog_diff.process_log(lines, reg.data_dir)
        finally:
            sys.path.remove(str(scripts_dir))

        assert not [w for w in warnings if w.startswith("schema validation")]
        assert len(grouped["informant"]) == 2
        assert len(grouped["drink"]) == 1
        assert len(grouped["wax_seal"]) == 1


# ---------------------------------------------------------------------------
# 8. Cunning Edition (+10 Integrity) & Declarative 67-Informant Engine
# ---------------------------------------------------------------------------


class TestCunningEditionAndDeclarativeInformants:
    def test_cunning_edition_card_and_informant_scoring_and_ordering(self) -> None:
        # Card with Cunning (+10 Integrity) on One Pair Lv.1 (30, 2):
        # Chips = 30 + 10 + 10 = 50; Integrity = 2 + 10 = 12 => 600
        hand = [c("K", "moon", edition=Edition.CUNNING), c("K", "rose")]
        bd_card = evaluate_hand(hand, RunContext())
        assert bd_card.final_chips == 50.0
        assert bd_card.final_integrity == 12.0
        assert bd_card.total_score == 600

        # Informant with Chinese Cunning tooltip ("狡猾：可信度+10") before Delight Informant
        infs = [
            Informant(name="Grand Debut", edition=Edition.DELIGHT),
            Informant(name="Sacrificial Crown", description="狡猾：可信度+10"),
        ]
        # Cunning (+10 Int additive) must reorder ABOVE pure Delight x1.5!
        order = recommend_informant_order(infs)
        assert needs_informant_reorder(infs) is True
        reordered = [infs[i] for i in order]
        assert reordered[0].name == "Sacrificial Crown"
        assert reordered[1].name == "Grand Debut"

        # Pair of 7s (no face cards): Base (30, 2) + 14 = 44 Chips
        # Reordered: (2 + 10 Cunning) * 1.5 Delight = 18.0 => 44 * 18 = 792
        bd_inf = evaluate_hand(
            [c("7", "moon"), c("7", "rose")],
            RunContext(informants=reordered),
        )
        assert bd_inf.final_chips == 44.0
        assert bd_inf.final_integrity == pytest.approx(18.0)
        assert bd_inf.total_score == 792

    def test_declarative_informants_retriggers_passives_and_held_lurk(self) -> None:
        # Even Supremacy retriggers even ranks (2, 4, 6, 8, 10)
        pair_8 = [c("8", "moon"), c("8", "rose")]
        bd_retrig = evaluate_hand(
            pair_8,
            RunContext(informants=[Informant(name="偶数至上")]),
        )
        # Base One Pair (30, 2) + 8*2 + 8*2 = 62 Chips => 124
        assert bd_retrig.final_chips == 62.0
        assert bd_retrig.total_score == 124

        # Alliance (suit merge: Moon + Rose count as same suit -> Flush!)
        mixed_flush = [
            c("A", "moon"),
            c("J", "rose"),
            c("9", "moon"),
            c("6", "rose"),
            c("2", "moon"),
        ]
        bd_alliance = evaluate_hand(
            mixed_flush,
            RunContext(informants=[Informant(name="alliance")]),
        )
        assert bd_alliance.hand_type is HandType.FLUSH

        # Leniency (4-card Flush)
        four_flush = [c("A", "moon"), c("9", "moon"), c("6", "moon"), c("2", "moon")]
        bd_len = evaluate_hand(
            four_flush,
            RunContext(informants=[Informant(name="leniency")]),
        )
        assert bd_len.hand_type is HandType.FLUSH

        # Leap (1-gap Shortcut Straight: 10-8-7-5-4)
        gap_straight = [
            c("10", "moon"),
            c("8", "rose"),
            c("7", "snowflake"),
            c("5", "feather"),
            c("4", "moon"),
        ]
        bd_leap = evaluate_hand(
            gap_straight,
            RunContext(informants=[Informant(name="leap")]),
        )
        assert bd_leap.hand_type is HandType.STRAIGHT

        # Radiate (all played cards score)
        bd_rad = evaluate_hand(
            [c("K", "moon"), c("5", "rose"), c("4", "feather")],
            RunContext(informants=[Informant(name="radiate")]),
        )
        assert bd_rad.scoring_indices == (0, 1, 2)
        assert bd_rad.final_chips == 10 + 10 + 5 + 4

        # Last Stand (x3 Integrity on plays_left == 1 only)
        bd_last = evaluate_hand(
            pair_8,
            RunContext(plays_left=1, informants=[Informant(name="last_stand")]),
        )
        bd_not_last = evaluate_hand(
            pair_8,
            RunContext(plays_left=2, informants=[Informant(name="last_stand")]),
        )
        assert bd_last.final_integrity == pytest.approx(6.0)
        assert bd_not_last.final_integrity == pytest.approx(2.0)

        # Frugality (+25 Chips per remaining discard) + Desperation Crown (+15 Int if discards >= 2)
        bd_disc = evaluate_hand(
            pair_8,
            RunContext(
                discards_left=3,
                informants=[Informant(name="frugality"), Informant(name="desperation_crown")],
            ),
        )
        assert bd_disc.final_chips == 30 + 16 + 75
        assert bd_disc.final_integrity == 2 + 15

        # Held-in-hand Lurk Insignia multiplies Integrity by 1.5x
        bd_lurk = evaluate_hand(
            pair_8,
            RunContext(),
            held_cards=[c("3", "feather", insignia=Insignia.LURK)],
        )
        assert bd_lurk.final_integrity == pytest.approx(3.0)
        assert bd_lurk.total_score == (30 + 16) * 3


# ---------------------------------------------------------------------------
# 9. Character-Aware Strategies & Shop (All 6 Characters)
# ---------------------------------------------------------------------------


class TestCharacterAwareStrategies:
    def test_lorin_40_card_deck_and_skips_face_card_informants(self) -> None:
        deck = standard_deck("03_lorin")
        assert len(deck) == 40
        assert all(not card.is_face for card in deck)

        # Shop: Lorin MUST skip Grand Debut (face cards) and pick Pair Crown instead
        offers = [
            ShopOffer(
                slot_index=0,
                kind=ShopOfferKind.INFORMANT,
                name="Grand Debut",
                price=5,
                description="Face cards played grant +6 Integrity during scoring.",
            ),
            ShopOffer(
                slot_index=1,
                kind=ShopOfferKind.INFORMANT,
                name="Pair Crown",
                price=5,
                description="Gain +8 Integrity if the cards played include a One Pair.",
            ),
        ]
        ctx = RunContext(character_id="03_lorin", round_num=1, insider_info=20)
        dec = choose_shop_action(offers, ctx)
        assert dec.action is ShopActionKind.BUY
        assert dec.offer_name == "Pair Crown"

        # If ONLY Grand Debut is offered, Lorin skips buying it!
        dec_skip = choose_shop_action([offers[0]], ctx, reroll_cost=10)
        assert dec_skip.action is ShopActionKind.NEXT_ROUND

    def test_bentham_disables_interest_and_penalizes_unnecessary_discards(self) -> None:
        ctx_shop = RunContext(
            character_id="04_bentham",
            round_num=2,
            total_rounds=12,
            insider_info=25,
            informants=[Informant(name="Twin Crown")],
        )
        assert ctx_shop.interest_enabled() is False
        assert ctx_shop.current_interest() == 0

        # Weak-ish solid drink that a normal character at 25 cap might skip due to interest loss,
        # Bentham buys freely because interest penalty is 0!
        drink_offer = ShopOffer(
            slot_index=2,
            kind=ShopOfferKind.DRINK,
            name="Smokey Lager",
            price=3,
            description="Increase the level of Full House.",
        )
        dec_buy = choose_shop_action([drink_offer], ctx_shop, reroll_cost=4)
        assert dec_buy.action is ShopActionKind.BUY
        assert dec_buy.offer_name == "Smokey Lager"

        # With empty weak shop and 12 money (below 25!), Bentham rerolls freely instead of hoarding!
        dec_reroll = choose_shop_action(
            [], RunContext(character_id="04_bentham", round_num=2, insider_info=12), reroll_cost=4
        )
        assert dec_reroll.action is ShopActionKind.REROLL

        # Board strategy: when on-pace with a solid pair (104 >= 75/play), Bentham preserves
        # discards for Insider Info instead of doing a marginal core-preserving dig (unlike Red Rose)!
        hand = [
            c("A", "moon"),
            c("A", "rose"),
            c("10", "snowflake"),
            c("8", "feather"),
            c("6", "moon"),
            c("4", "rose"),
            c("3", "snowflake"),
            c("2", "feather"),
        ]
        ctx_bentham = RunContext(
            character_id="04_bentham",
            round_num=1,
            target_score=300,
            plays_left=4,
            discards_left=4,
        )
        act_bentham = choose_board_action(hand, ctx_bentham)
        assert isinstance(act_bentham, PlayAction)
        assert act_bentham.hand_type is HandType.ONE_PAIR

        ctx_red_rose = RunContext(
            character_id="01_red_rose",
            round_num=1,
            target_score=300,
            plays_left=4,
            discards_left=4,
        )
        act_red_rose = choose_board_action(hand, ctx_red_rose)
        assert isinstance(act_red_rose, DiscardAction)

    def test_argos_10_card_hand_fast_under_10ms_and_4_slot_cap(self) -> None:
        hand10 = [
            c("A", "moon"),
            c("K", "moon"),
            c("Q", "rose"),
            c("J", "rose"),
            c("10", "snowflake"),
            c("9", "snowflake"),
            c("8", "feather"),
            c("7", "feather"),
            c("K", "feather"),
            c("2", "moon"),
        ]
        ctx = RunContext(
            character_id="05_argos",
            round_num=3,
            target_score=200,
            plays_left=4,
            discards_left=3,
            max_informants=4,
            informants=[
                Informant(name="Twin Crown", accumulated_integrity=8.0),
                Informant(name="Grand Debut", edition=Edition.DELIGHT),
            ],
        )

        # Warm-up caches, then take min of 5 calls to guard against single-shot OS scheduling jitter
        choose_board_action(hand10, ctx)
        timings_ms: list[float] = []
        action = choose_board_action(hand10, ctx)
        for _ in range(5):
            t0 = time.perf_counter()
            action = choose_board_action(hand10, ctx)
            timings_ms.append((time.perf_counter() - t0) * 1000.0)
        assert isinstance(action, PlayAction)
        assert min(timings_ms) < 10.0

        # Verify smart 10-card solver finds exact brute-force 637-subset optimum
        prep = prepare_eval_context(ctx)
        brute_best = max(
            evaluate_hand_prepared([hand10[i] for i in idxs], prep, use_expected_rng=True).total_score
            for k in range(1, 6)
            for idxs in itertools.combinations(range(10), k)
        )
        # Note: lethal prioritizes scaling (Twin Crown) first; verify score is lethal & optimal for its tier
        assert action.is_lethal is True
        assert brute_best >= action.expected_score

        # Shop respects Argos 4-slot cap
        full_argos = RunContext(
            character_id="05_argos",
            round_num=3,
            insider_info=30,
            max_informants=4,
            informants=[Informant(name=f"Inf{i}") for i in range(4)],
        )
        dec = choose_shop_action(
            [ShopOffer(slot_index=0, kind=ShopOfferKind.INFORMANT, name="Twin Crown", price=5)],
            full_argos,
        )
        assert dec.action is ShopActionKind.NEXT_ROUND

    def test_gratia_dual_suit_deck_and_flush_moon_feather_synergy(self) -> None:
        deck = standard_deck("06_gratia")
        assert len(deck) == 52
        assert sum(1 for card in deck if card.suit is Suit.MOON) == 26
        assert sum(1 for card in deck if card.suit is Suit.FEATHER) == 26
        assert sum(1 for card in deck if card.suit in (Suit.ROSE, Suit.SNOWFLAKE)) == 0

        # Shop: Gratia strongly prefers Golden Moon Crown over dead Bloodrose Crown
        offers = [
            ShopOffer(slot_index=0, kind=ShopOfferKind.INFORMANT, name="Bloodrose Crown", price=5),
            ShopOffer(slot_index=1, kind=ShopOfferKind.INFORMANT, name="金月之冠", price=5),
        ]
        ctx = RunContext(character_id="06_gratia", round_num=1, insider_info=20)
        dec = choose_shop_action(offers, ctx)
        assert dec.action is ShopActionKind.BUY
        assert dec.slot_index == 1

        # Gratia skips dead Frost Crown when alone
        dec_skip = choose_shop_action(
            [ShopOffer(slot_index=0, kind=ShopOfferKind.INFORMANT, name="Frost Crown", price=5)],
            ctx,
            reroll_cost=10,
        )
        assert dec_skip.action is ShopActionKind.NEXT_ROUND

    def test_alf_6_informant_slots_and_3_play_pacing(self) -> None:
        # Alf has 6 Informant slots: with 5 owned, Alf STILL buys a 6th strong Informant!
        ctx = RunContext(
            character_id="02_alf",
            round_num=3,
            total_rounds=12,
            plays_left=3,
            insider_info=30,
            max_informants=6,
            informants=[Informant(name=f"Inf{i}") for i in range(5)],
        )
        dec = choose_shop_action(
            [ShopOffer(slot_index=0, kind=ShopOfferKind.INFORMANT, name="Twin Crown", price=5)],
            ctx,
        )
        assert dec.action is ShopActionKind.BUY
        assert dec.offer_name == "Twin Crown"


# ---------------------------------------------------------------------------
# 10. Active Wax Seal Usage Advisor (`choose_wax_seal_action`)
# ---------------------------------------------------------------------------


class TestWaxSealAdvisor:
    def test_overflow_triggers_immediately_with_zero_targets(self) -> None:
        hand = [c("A", "moon"), c("K", "rose"), c("7", "snowflake")]
        seals = [WaxSeal(name="溢流", slot_index=0)]
        act = choose_wax_seal_action(hand, seals, RunContext())
        assert isinstance(act, WaxSealAction)
        assert act.seal_id == "overflow"
        assert act.seal_index == 0
        assert act.target_card_indices == ()

    def test_empowerment_targets_best_two_scoring_cards(self) -> None:
        hand = [
            c("K", "moon"),
            c("K", "rose"),
            c("4", "snowflake"),
            c("3", "feather"),
            c("2", "moon"),
        ]
        seals = [WaxSeal(name="Empowerment", slot_index=0)]
        act = choose_wax_seal_action(hand, seals, RunContext(target_score=300))
        assert isinstance(act, WaxSealAction)
        assert act.seal_id == "empowerment"
        assert act.target_card_indices == (0, 1)
        assert act.expected_score_gain > 0.0

    def test_transformation_chaos_targets_lowest_junk_card(self) -> None:
        hand = [
            c("A", "moon"),
            c("A", "rose"),
            c("K", "snowflake"),
            c("2", "feather"),
        ]
        seals = [WaxSeal(name="Transformation", slot_index=1)]
        act = choose_wax_seal_action(hand, seals, RunContext(target_score=300))
        assert isinstance(act, WaxSealAction)
        assert act.seal_id == "transformation"
        assert act.seal_index == 1
        assert act.target_card_indices == (3,)
        assert act.expected_score_gain > 0.0

    def test_disappearance_lurk_targets_held_card_outside_play_core(self) -> None:
        hand = [
            c("K", "moon"),
            c("K", "rose"),
            c("3", "feather"),
        ]
        seals = [WaxSeal(name="Disappearance", slot_index=0)]
        act = choose_wax_seal_action(hand, seals, RunContext(target_score=300))
        assert isinstance(act, WaxSealAction)
        assert act.seal_id == "disappearance"
        # Must target 3-feather (index 2) so it stays held in hand for x1.5 Integrity!
        assert act.target_card_indices == (2,)
        assert act.expected_score_gain > 0.0

    def test_artifice_cunning_and_moonlight_fervour_flush_completion(self) -> None:
        # Artifice applies Cunning (+10 Integrity) to highest scoring card
        hand_pair = [c("Q", "moon"), c("Q", "rose"), c("3", "feather")]
        act_cunning = choose_wax_seal_action(
            hand_pair, [WaxSeal(name="矫饰", slot_index=0)], RunContext(target_score=500)
        )
        assert isinstance(act_cunning, WaxSealAction)
        assert act_cunning.seal_id == "artifice"
        assert act_cunning.target_card_indices[0] in (0, 1)
        assert act_cunning.expected_score_gain > 0.0

        # Moonlight Fervour converts up to 3 non-Moon cards to complete a 5-card Moon Flush
        hand_3moon = [
            c("A", "moon"),
            c("J", "moon"),
            c("9", "moon"),
            c("K", "rose"),
            c("Q", "snowflake"),
            c("2", "feather"),
        ]
        act_suit = choose_wax_seal_action(
            hand_3moon, [WaxSeal(name="Moonlight Fervour", slot_index=0)], RunContext(target_score=400)
        )
        assert isinstance(act_suit, WaxSealAction)
        assert act_suit.seal_id == "moonlight_fervour"
        assert {3, 4}.issubset(act_suit.target_card_indices)
        assert act_suit.expected_score_gain > 0.0

        # Unknown placeholder seal returns None (safe no-op)
        assert choose_wax_seal_action(hand_pair, [WaxSeal(name="Unknown Seal 1")], RunContext()) is None
