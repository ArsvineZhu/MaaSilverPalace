from __future__ import annotations

import pytest

from maasp.domains.minigames.scarlet_gambit.solver import (
    Card,
    Edition,
    HandType,
    Informant,
    Insignia,
    RunContext,
    classify_hand,
    evaluate_hand,
    needs_informant_reorder,
    recommend_informant_order,
    update_informants_after_play,
)

pytestmark = pytest.mark.unit
_SUITS = {"M": "moon", "R": "rose", "S": "snowflake", "F": "feather"}


def c(rank: str | None, suit: str | None, ins: Insignia = Insignia.NONE, ed: Edition = Edition.NONE) -> Card:
    return Card.from_raw(rank, suit, insignia=ins, edition=ed)


def h(spec: str) -> list[Card]:
    return [c(tok[:-1], _SUITS[tok[-1]]) for tok in spec.split()]


HAND_CASES = [
    ("AR KR QR JR 10R", HandType.STRAIGHT_FLUSH, (100, 10), (0, 1, 2, 3, 4)),
    ("KM KR KS KF 2M", HandType.FOUR_OF_A_KIND, (80, 8), (0, 1, 2, 3)),
    ("9M 9R 9F 4M 4S", HandType.FULL_HOUSE, (60, 6), (0, 1, 2, 3, 4)),
    ("AM JM 8M 5M 2M", HandType.FLUSH, (50, 6), (0, 1, 2, 3, 4)),
    ("10M 9R 8S 7F 6M", HandType.STRAIGHT, (40, 4), (0, 1, 2, 3, 4)),
    ("QM QR QF 7M 3S", HandType.THREE_OF_A_KIND, (40, 3), (0, 1, 2)),
    ("7S 7F 5M 5S AR", HandType.TWO_PAIR, (40, 2), (0, 1, 2, 3)),
    ("JM JR 8S 4F", HandType.ONE_PAIR, (30, 2), (0, 1)),
    ("AR 10M 7S 3F", HandType.HIGH_CARD, (10, 1), (0,)),
]


@pytest.mark.parametrize(("spec", "exp_type", "exp_base", "exp_scoring"), HAND_CASES)
def test_all_nine_hand_types(
    spec: str, exp_type: HandType, exp_base: tuple[int, int], exp_scoring: tuple[int, ...]
) -> None:
    cards = h(spec)
    cl = classify_hand(cards)
    assert cl.hand_type is exp_type and exp_type.base_values(1) == exp_base
    assert cl.scoring_indices == exp_scoring
    assert set(cl.scoring_indices) | set(cl.non_scoring_indices) == set(range(len(cards)))


def test_wheel_included_hands_chaos_and_morph() -> None:
    assert classify_hand(h("5M 4R 3S 2F AM")).hand_type is HandType.STRAIGHT
    cl_sf = classify_hand(h("AF 2F 3F 4F 5F"))
    assert cl_sf.hand_type is HandType.STRAIGHT_FLUSH
    assert {HandType.STRAIGHT, HandType.FLUSH}.issubset(cl_sf.included_hands)
    assert classify_hand(h("QM KR AS 2F 3M")).hand_type is HandType.HIGH_CARD

    cl_fh = classify_hand(h("KM KR KF 5M 5R"))
    assert cl_fh.hand_type is HandType.FULL_HOUSE
    assert {HandType.ONE_PAIR, HandType.TWO_PAIR, HandType.THREE_OF_A_KIND}.issubset(cl_fh.included_hands)
    cl_q = classify_hand(h("8M 8R 8S 8F AM"))
    assert cl_q.hand_type is HandType.FOUR_OF_A_KIND and HandType.TWO_PAIR not in cl_q.included_hands
    assert {HandType.ONE_PAIR, HandType.THREE_OF_A_KIND}.issubset(cl_q.included_hands)

    chaos = Card(rank=None, suit=None, insignia=Insignia.CHAOS)
    chaos_hand = [*h("7M 7R"), chaos, c("3", "feather")]
    cl_ch = classify_hand(chaos_hand)
    assert cl_ch.hand_type is HandType.ONE_PAIR and cl_ch.scoring_indices == (0, 1, 2)
    bd_ch = evaluate_hand(chaos_hand)
    assert (bd_ch.final_chips, bd_ch.final_integrity, bd_ch.total_score) == (94.0, 2.0, 188)
    assert evaluate_hand([chaos]).total_score == 60
    assert classify_hand([*h("AM 10M 7M 4M"), c("2", "rose", Insignia.MORPH)]).hand_type is HandType.FLUSH


def test_exact_scoring_observed_captures_and_reorder_gain() -> None:
    bd1 = evaluate_hand(h("7S 7F 5M 5S"), RunContext())
    assert (bd1.hand_type, bd1.final_chips, bd1.final_integrity, bd1.total_score) == (
        HandType.TWO_PAIR,
        64.0,
        2.0,
        128,
    )
    gd_desc = "Face cards played grant +6 Integrity during scoring.\nDelight: 1.5x Integrity."
    bd2 = evaluate_hand(
        [c("Q", "snowflake", Insignia.BELLOW)],
        RunContext(informants=[Informant(name="Grand Debut", description=gd_desc, edition=Edition.DELIGHT)]),
    )
    assert bd2.final_chips == 20.0 and bd2.final_integrity == pytest.approx(16.5) and bd2.total_score == 330

    infs4 = [
        Informant(name="Twin Crown", accumulated_integrity=8.0),
        Informant(name="Grand Debut", edition=Edition.DELIGHT),
    ]
    bd4 = evaluate_hand(h("KM KR"), RunContext(round_num=4, target_score=1000, informants=infs4))
    assert bd4.final_chips == 50.0 and bd4.final_integrity == pytest.approx(45.0)
    assert bd4.total_score == 2250 and bd4.scaling_gains == {"Twin Crown": 8.0}

    hand6 = h("KM KS JR JF 6S")
    infs6 = [
        Informant(name="Trio Crown"),
        Informant(name="Sacrificial Crown"),
        Informant(name="Grand Debut", edition=Edition.DELIGHT),
        Informant(name="Twin Crown", accumulated_integrity=40.0),
        Informant(name="Pair Crown"),
    ]
    bd6 = evaluate_hand(
        hand6,
        RunContext(round_num=6, target_score=2000, hand_levels={HandType.TWO_PAIR: 2}, informants=infs6),
    )
    assert (
        bd6.final_chips == 120.0 and bd6.final_integrity == pytest.approx(98.0) and bd6.total_score == 11760
    )
    assert needs_informant_reorder(infs6) is True
    reordered = [infs6[i] for i in recommend_informant_order(infs6)]
    assert reordered[-1].name == "Grand Debut"
    bd6_opt = evaluate_hand(
        hand6,
        RunContext(round_num=6, target_score=2000, hand_levels={HandType.TWO_PAIR: 2}, informants=reordered),
    )
    assert bd6_opt.final_integrity == pytest.approx(126.0) and bd6_opt.total_score == 15120


def test_kickers_dynamic_ocr_parser_scaling_and_ordering() -> None:
    kickers = h("8M 8R 3S 2F 4M")
    bd_plain = evaluate_hand(kickers, RunContext())
    assert bd_plain.final_chips == 46 and bd_plain.non_scoring_indices == (2, 3, 4)
    assert (
        evaluate_hand(kickers, RunContext(informants=[Informant(name="Sacrificial Crown")])).total_score
        == 212
    )

    custom = Informant(
        name="Emerald Plume", description="Feather cards grant +4 Integrity during scoring.\nFear: +50 Chips."
    )
    bd_c = evaluate_hand(h("AF AM"), RunContext(informants=[custom]))
    assert (bd_c.final_chips, bd_c.final_integrity, bd_c.total_score) == (102.0, 6.0, 612)

    xmult = Informant(
        name="Crimson Finale", description="Gain x2 Integrity if the cards played include a Flush."
    )
    bd_f = evaluate_hand(h("AR KR 9R 5R 2R"), RunContext(informants=[xmult]))
    assert (bd_f.final_chips, bd_f.final_integrity, bd_f.total_score) == (87.0, 12.0, 1044)

    infs = [Informant(name="Twin Crown", accumulated_integrity=8.0), Informant(name="Pair Crown")]
    after_pair = update_informants_after_play(infs, h("5M 5R"))
    assert after_pair[0].accumulated_integrity == 16.0
    assert update_informants_after_play(after_pair, h("AM"))[0].accumulated_integrity == 16.0

    mixed = [
        Informant(name="Grand Debut", edition=Edition.DELIGHT),
        Informant(name="Pair Crown", edition=Edition.DELIGHT),
        Informant(name="Twin Crown", accumulated_integrity=16.0),
        Informant(name="Diversity Set"),
        Informant(name="Trio Crown"),
    ]
    assert [mixed[i].name for i in recommend_informant_order(mixed)] == [
        "Diversity Set",
        "Twin Crown",
        "Trio Crown",
        "Pair Crown",
        "Grand Debut",
    ]
    stable = [
        Informant(name="Sacrificial Crown"),
        Informant(name="Twin Crown"),
        Informant(name="Pair Crown"),
        Informant(name="Grand Debut", edition=Edition.DELIGHT),
    ]
    assert recommend_informant_order(stable) == [0, 1, 2, 3] and needs_informant_reorder(stable) is False
