from __future__ import annotations

import time

import pytest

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
    WaxSeal,
    apply_drink_to_context,
    choose_board_action,
    choose_shop_action,
    evaluate_hand,
    parse_drink_target,
)

pytestmark = pytest.mark.unit
_S = {"M": "moon", "R": "rose", "S": "snowflake", "F": "feather"}


def h(spec: str) -> list[Card]:
    return [Card.from_raw(t[:-1], _S[t[-1]]) for t in spec.split()]


def _i(name: str, ed: Edition = Edition.NONE, acc: float = 0.0) -> Informant:
    return Informant(name=name, edition=ed, accumulated_integrity=acc)


def _o(
    s: int,
    k: ShopOfferKind,
    n: str,
    p: int,
    d: str = "",
    r: str = "",
    e: Edition = Edition.NONE,
    sold: bool = False,
) -> ShopOffer:
    return ShopOffer(s, k, n, p, description=d, rarity=r, edition=e, sold=sold)


def test_board_strategy_lethal_scaling_discard_and_kickers() -> None:
    rc = RunContext
    a1 = choose_board_action(
        h("AR QR 7S 7F 6S 5M 5S 4S"),
        rc(round_num=1, total_rounds=6, target_score=120, plays_left=4, discards_left=4),
    )
    assert (
        isinstance(a1, PlayAction)
        and a1.is_lethal
        and a1.hand_type is HandType.TWO_PAIR
        and a1.card_indices == (2, 3, 5, 6)
        and a1.expected_score == 128
    )
    a2 = choose_board_action(
        h("AM JM 9M 6M 2M KR KF 3S"),
        rc(
            round_num=2,
            total_rounds=6,
            target_score=120,
            plays_left=4,
            discards_left=4,
            informants=[_i("Twin Crown", acc=8.0)],
        ),
    )
    assert isinstance(a2, PlayAction) and a2.is_lethal and "Twin Crown" in a2.breakdown.scaling_gains
    a3 = choose_board_action(
        h("AM QM 9M 6M 2R 3S 4F 7R"),
        rc(round_num=2, total_rounds=6, target_score=250, plays_left=4, discards_left=3),
    )
    assert (
        isinstance(a3, DiscardAction)
        and {0, 1, 2, 3}.issubset(a3.keep_indices)
        and set(a3.card_indices) == {4, 5, 6, 7}
    )
    a4 = choose_board_action(
        h("8M 8R 2S 3F 4M 6R 9S AF"),
        rc(round_num=3, total_rounds=6, target_score=300, plays_left=3, discards_left=0),
    )
    assert (
        isinstance(a4, PlayAction)
        and a4.hand_type is HandType.ONE_PAIR
        and {0, 1}.issubset(a4.card_indices)
        and len(a4.card_indices) == 5
        and 7 not in a4.card_indices
    )
    a5 = choose_board_action(
        h("10M 10R 2S 3F 4M"),
        rc(
            round_num=2, target_score=200, plays_left=4, discards_left=2, informants=[_i("Sacrificial Crown")]
        ),
    )
    assert (
        isinstance(a5, PlayAction)
        and a5.is_lethal
        and a5.card_indices == (0, 1, 2, 3, 4)
        and a5.expected_score == 220
    )
    a6 = choose_board_action(
        h("AM KR"), rc(round_num=3, target_score=500, plays_left=2, discards_left=2, deck_remaining=[])
    )
    assert isinstance(a6, PlayAction) and a6.hand_type is HandType.HIGH_CARD
    a7 = choose_board_action(
        h("10M 9R 8S 7F 2M 3R 4S KF"),
        rc(
            round_num=2,
            total_rounds=6,
            target_score=220,
            plays_left=4,
            discards_left=3,
            hand_levels={HandType.STRAIGHT: 2},
            informants=[_i("Flow Crown")],
        ),
    )
    assert isinstance(a7, DiscardAction) and {0, 1, 2, 3}.issubset(a7.keep_indices)
    t0 = time.perf_counter()
    assert isinstance(
        choose_board_action(
            h("KM QR 9S 8F 7M 5R 3S 2F"), rc(round_num=3, target_score=400, plays_left=4, discards_left=3)
        ),
        (PlayAction, DiscardAction),
    )
    assert (time.perf_counter() - t0) * 1000.0 < 150.0


def test_shop_advisor_25_cap_economy_and_drinks() -> None:
    INF, DRK, WAX, rc = ShopOfferKind.INFORMANT, ShopOfferKind.DRINK, ShopOfferKind.WAX_SEAL, RunContext
    d1 = choose_shop_action(
        [_o(0, INF, "Twin Crown", 5, "+8 Int on One Pair."), _o(2, DRK, "Solo Lager", 3, "High Card.")],
        rc(round_num=2, total_rounds=6, insider_info=25, informants=[_i("Pair Crown")]),
        reroll_cost=4,
    )
    assert (d1.action, d1.slot_index, d1.offer_name) == (ShopActionKind.BUY, 0, "Twin Crown")
    d2 = choose_shop_action(
        [
            _o(0, INF, "Frost Crown", 5, "Snowflake +3 Int."),
            _o(1, INF, "Grand Debut", 10, "Face +6 Int.\nDelight: 1.5x.", e=Edition.DELIGHT),
        ],
        rc(round_num=1, total_rounds=6, insider_info=14, informants=[_i("Trio Crown")]),
        reroll_cost=5,
    )
    assert (d2.action, d2.slot_index, d2.offer_name) == (ShopActionKind.BUY, 1, "Grand Debut")
    d3 = choose_shop_action(
        [
            _o(0, INF, "The Deal", 9, "Hand size -1."),
            _o(2, DRK, "Solo Lager", 3, "High Card."),
            _o(3, WAX, "Moonlight Fervour", 2, "Moon."),
        ],
        rc(
            round_num=2,
            total_rounds=6,
            insider_info=25,
            informants=[_i("Twin Crown", acc=16.0), _i("Grand Debut", Edition.DELIGHT)],
        ),
        reroll_cost=4,
    )
    assert d3.action is ShopActionKind.NEXT_ROUND
    d4 = choose_shop_action(
        [
            _o(0, INF, "Sold", 4, sold=True),
            _o(1, INF, "Sold", 4, sold=True),
            _o(2, DRK, "Solo Lager", 3, "High Card."),
        ],
        rc(round_num=3, total_rounds=6, insider_info=31, informants=[_i("Twin Crown")], rerolls_this_shop=0),
        reroll_cost=4,
    )
    assert d4.action is ShopActionKind.REROLL
    drink = _o(2, DRK, "Double Strength Lager", 3, "Two Pair +20 Chips +2 Int.")
    ctx5 = rc(
        round_num=5,
        total_rounds=6,
        insider_info=25,
        informants=[
            _i(n) for n in ("Twin Crown", "Pair Crown", "Grand Debut", "Sacrificial Crown", "Diversity Set")
        ],
        wax_seals=[WaxSeal(name="A"), WaxSeal(name="B")],
    )
    d5 = choose_shop_action([drink], ctx5, reroll_cost=4)
    assert (
        (d5.action, d5.slot_index) == (ShopActionKind.BUY, 2)
        and apply_drink_to_context(ctx5, drink) is HandType.TWO_PAIR
        and ctx5.hand_level(HandType.TWO_PAIR) == 2
    )
    d6 = choose_shop_action(
        [
            _o(0, INF, "The Deal", 9, "Hand size -1.\nFear: +50.", r="Rare", e=Edition.FEAR),
            _o(1, INF, "Trio Crown", 4, "Three of a Kind +12.", r="Common"),
            _o(2, DRK, "Five Moons Lager", 3, "Straights."),
            _o(3, WAX, "Transformation", 3, "Chaos."),
        ],
        rc(round_num=1, total_rounds=6, insider_info=25),
        reroll_cost=4,
    )
    assert (d6.action, d6.slot_index, d6.offer_name) == (ShopActionKind.BUY, 1, "Trio Crown")
    d7 = choose_shop_action(
        [_o(0, INF, "Twin Crown", 5), _o(3, WAX, "Empowerment", 3)],
        rc(
            round_num=3,
            total_rounds=6,
            insider_info=35,
            informants=[_i(f"I{x}") for x in range(5)],
            wax_seals=[WaxSeal(name="W1"), WaxSeal(name="W2")],
        ),
        reroll_cost=4,
    )
    assert d7.action is ShopActionKind.NEXT_ROUND
    for n, ht in (
        ("Smokey Lager", HandType.FULL_HOUSE),
        ("Unity Lager", HandType.FLUSH),
        ("Five Moons Lager", HandType.STRAIGHT),
        ("Triple Brew Lager", HandType.THREE_OF_A_KIND),
        ("Double Strength Lager", HandType.TWO_PAIR),
        ("Solo Lager", HandType.HIGH_CARD),
    ):
        assert parse_drink_target(n) is ht
    assert parse_drink_target("Mystery Brew", "Increase the level of One Pair.") is HandType.ONE_PAIR


def test_catalog_informants_and_expected_rng() -> None:
    straight = [
        Card.from_raw("10", "snowflake", insignia=Insignia.SEIZE),
        Card.from_raw("9", "rose", edition=Edition.FEAR),
        Card.from_raw("8", "moon", insignia=Insignia.OPPORTUNE_CHANCE),
        *h("7F 6S"),
    ]
    ctx = RunContext(
        informants=[
            _i(n)
            for n in ("Flow Crown", "Consecutive Crown", "Diversity Set", "Frost Crown", "Bloodrose Crown")
        ]
    )
    bd = evaluate_hand(straight, ctx, use_expected_rng=False)
    assert (bd.final_chips, bd.final_integrity, bd.total_score) == (280.0, 25.0, 7000)
    ev = evaluate_hand(straight, ctx, use_expected_rng=True)
    assert ev.final_integrity == pytest.approx(29.0) and ev.total_score == 280 * 29
