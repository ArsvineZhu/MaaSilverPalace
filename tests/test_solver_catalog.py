from __future__ import annotations

import importlib.util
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
    choose_board_action,
    choose_shop_action,
    choose_wax_seal_action,
    evaluate_hand,
    evaluate_hand_prepared,
    needs_informant_reorder,
    parse_drink_target,
    prepare_eval_context,
    recommend_informant_order,
    standard_deck,
)

pytestmark = pytest.mark.unit
_SUITS = {"M": "moon", "R": "rose", "S": "snowflake", "F": "feather"}


def h(spec: str) -> list[Card]:
    return [Card.from_raw(t[:-1], _SUITS[t[-1]]) for t in spec.split()]


def _inf(name: str, desc: str = "", ed: Edition = Edition.NONE, acc: float = 0.0) -> Informant:
    return Informant(name=name, description=desc, edition=ed, accumulated_integrity=acc)


def _off(slot: int, kind: ShopOfferKind, name: str, price: int, desc: str = "") -> ShopOffer:
    return ShopOffer(slot, kind, name, price, description=desc)


def test_catalog_counts_and_bilingual_lookup(tmp_path: Path) -> None:
    reg = CatalogRegistry.load()
    assert (len(reg.hand_types), len(reg.informants), len(reg.drinks), len(reg.wax_seals)) == (9, 68, 9, 17)
    assert (len(reg.insignias), len(reg.editions), len(reg.characters), len(reg.difficulties)) == (8, 3, 6, 8)
    assert len(reg.chamber_effects) >= 3 and "ocr_anchors" in reg.ui_layout
    assert set(reg.editions) == {"fear", "cunning", "delight"}
    assert set(reg.characters) == {"01_red_rose", "02_alf", "03_lorin", "04_bentham", "05_argos", "06_gratia"}

    infs = [
        ("Twin Crown", "twin_crown"),
        ("双射之冠", "twin_crown"),
        ("双 射 之 冠", "twin_crown"),
        ("twin_crown", "twin_crown"),
        ("  TWIN  CROWN ", "twin_crown"),
        ("首秀", "grand_debut"),
        ("双子之冠", "pair_crown"),
        ("两面派", "double_dealer"),
    ]
    for q, eid in infs:
        assert (hit := reg.find_informant(q)) is not None and hit.id == eid
    for q in ("Ambrosia Lager", "完美拉格", "完 美 拉 格", "ambrosia_lager"):
        assert (d := reg.find_drink(q)) is not None and d.id == "ambrosia_lager"
        assert parse_drink_target(q) is HandType.STRAIGHT_FLUSH
    assert [parse_drink_target(n) for n in ("琥珀拉格", "四彩拉格", "双料拉格")] == [
        HandType.ONE_PAIR,
        HandType.FOUR_OF_A_KIND,
        HandType.TWO_PAIR,
    ]
    for q, eid in (("赋权", "empowerment"), ("溢流", "overflow"), ("矫饰", "artifice")):
        assert (ws := reg.find_wax_seal(q)) is not None and ws.id == eid
    for q, eid in (
        ("红蔷薇", "01_red_rose"),
        ("阿芙", "02_alf"),
        ("劳伦", "03_lorin"),
        ("边沁", "04_bentham"),
        ("尔阁", "05_argos"),
        ("06 库拉蒂", "06_gratia"),
    ):
        assert (ch := reg.find_character(q)) is not None and ch.id == eid
    assert (Suit.parse("月牙"), Suit.parse("羽毛"), Insignia.parse("劫夺印记"), Insignia.parse("蛰伏")) == (
        Suit.MOON,
        Suit.FEATHER,
        Insignia.SEIZE,
        Insignia.LURK,
    )
    assert [Edition.parse(x) for x in ("狡猾", "愉悦", "恐惧")] == [
        Edition.CUNNING,
        Edition.DELIGHT,
        Edition.FEAR,
    ]
    assert (HandType.parse("族中秘闻"), HandType.parse("双发")) == (
        HandType.STRAIGHT_FLUSH,
        HandType.TWO_PAIR,
    )

    desc = "Permanently gains +8 Integrity whenever the cards played include a One Pair."
    assert (hit := reg.find_informant("???", description=desc)) is not None and hit.id == "twin_crown"
    assert (
        reg.find_informant("Emerald Plume", description="Feather cards grant +4 Integrity during scoring.")
        is None
    )
    ov = tmp_path / "overlay" / "data"
    ov.mkdir(parents=True)
    (ov / "drinks.json").write_text(
        json.dumps({"schema_version": 1, "drinks": [{"id": "ambrosia_lager", "aliases": ["Custom Nectar"]}]}),
        encoding="utf-8",
    )
    assert (
        oh := CatalogRegistry.load(overlay_dir=tmp_path / "overlay").find_drink("Custom Nectar")
    ) is not None
    assert oh.id == "ambrosia_lager" and reg.find_drink("Custom Nectar") is None


def test_unknown_item_logger_compatible_with_catalog_diff(tmp_path: Path) -> None:
    log_path, reg = tmp_path / "unknown_items.jsonl", get_default_catalog()
    lg = UnknownItemLogger(log_path, catalog=reg)
    assert not lg.log(kind="informant", name="Twin Crown", description="...")
    assert not lg.log(kind="drink", name="完美拉格", description="...")
    assert lg.log(
        kind="informant", name="Velvet Phantom", description="Flush +14 Int", rarity="rare", price=7
    )
    assert not lg.log(kind="informant", name="Velvet Phantom", description="dup", rarity="rare", price=7)
    assert lg.log(kind="drink", name="Silver Absinthe", description="Full House +25 Chips", price=3)
    assert lg.log(kind="wax_seal", name="Gilded Pact", description="Apply Bellow", price=4)
    evaluate_hand(
        h("AM"),
        RunContext(unknown_items_log_path=log_path, informants=[_inf("Sapphire Oracle", "Moon +5 Int")]),
    )
    lines = log_path.read_text(encoding="utf-8").splitlines()
    assert len(lines) == 4
    spec = importlib.util.spec_from_file_location(
        "catalog_diff", Path(__file__).resolve().parents[1] / "scripts" / "catalog_diff.py"
    )
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    sys.modules["catalog_diff"] = mod
    spec.loader.exec_module(mod)
    grouped, warnings = mod.process_log(lines, reg.data_dir)
    assert not [w for w in warnings if w.startswith("schema validation")]
    assert (len(grouped["informant"]), len(grouped["drink"]), len(grouped["wax_seal"])) == (2, 1, 1)


def test_cunning_edition_and_declarative_informants() -> None:
    bd_c = evaluate_hand(
        [Card.from_raw("K", "moon", edition=Edition.CUNNING), Card.from_raw("K", "rose")], RunContext()
    )
    assert (bd_c.final_chips, bd_c.final_integrity, bd_c.total_score) == (50.0, 12.0, 600)
    infs = [_inf("Grand Debut", ed=Edition.DELIGHT), _inf("Sacrificial Crown", "狡猾：可信度+10")]
    assert needs_informant_reorder(infs) is True
    reord = [infs[i] for i in recommend_informant_order(infs)]
    assert [i.name for i in reord] == ["Sacrificial Crown", "Grand Debut"]
    bi = evaluate_hand(h("7M 7R"), RunContext(informants=reord))
    assert (bi.final_chips, bi.total_score) == (44.0, 792) and bi.final_integrity == pytest.approx(18.0)

    p8 = h("8M 8R")
    assert evaluate_hand(p8, RunContext(informants=[_inf("偶数至上")])).total_score == 124
    assert (
        evaluate_hand(h("AM JR 9M 6R 2M"), RunContext(informants=[_inf("alliance")])).hand_type
        is HandType.FLUSH
    )
    assert (
        evaluate_hand(h("AM 9M 6M 2M"), RunContext(informants=[_inf("leniency")])).hand_type is HandType.FLUSH
    )
    assert (
        evaluate_hand(h("10M 8R 7S 5F 4M"), RunContext(informants=[_inf("leap")])).hand_type
        is HandType.STRAIGHT
    )
    br = evaluate_hand(h("KM 5R 4F"), RunContext(informants=[_inf("radiate")]))
    assert br.scoring_indices == (0, 1, 2) and br.final_chips == 29
    assert evaluate_hand(
        p8, RunContext(plays_left=1, informants=[_inf("last_stand")])
    ).final_integrity == pytest.approx(6.0)
    assert evaluate_hand(
        p8, RunContext(plays_left=2, informants=[_inf("last_stand")])
    ).final_integrity == pytest.approx(2.0)
    bd = evaluate_hand(
        p8, RunContext(discards_left=3, informants=[_inf("frugality"), _inf("desperation_crown")])
    )
    assert (bd.final_chips, bd.final_integrity) == (121, 17)
    bl = evaluate_hand(p8, RunContext(), held_cards=[Card.from_raw("3", "feather", insignia=Insignia.LURK)])
    assert bl.final_integrity == pytest.approx(3.0) and bl.total_score == 138


def test_character_aware_strategies_all_characters() -> None:
    INF, DRK = ShopOfferKind.INFORMANT, ShopOfferKind.DRINK
    assert len(ld := standard_deck("03_lorin")) == 40 and all(not c.is_face for c in ld)
    gd, pc = (
        _off(0, INF, "Grand Debut", 5, "Face cards +6 Int."),
        _off(1, INF, "Pair Crown", 5, "One Pair +8 Int."),
    )
    cl = RunContext(character_id="03_lorin", round_num=1, insider_info=20)
    assert choose_shop_action([gd, pc], cl).offer_name == "Pair Crown"
    assert choose_shop_action([gd], cl, reroll_cost=10).action is ShopActionKind.NEXT_ROUND

    cb = RunContext(
        character_id="04_bentham",
        round_num=2,
        total_rounds=12,
        insider_info=25,
        informants=[_inf("Twin Crown")],
    )
    assert not cb.interest_enabled() and cb.current_interest() == 0
    assert (
        choose_shop_action([_off(2, DRK, "Smokey Lager", 3, "Full House")], cb, reroll_cost=4).action
        is ShopActionKind.BUY
    )
    assert (
        choose_shop_action(
            [], RunContext(character_id="04_bentham", round_num=2, insider_info=12), reroll_cost=4
        ).action
        is ShopActionKind.REROLL
    )
    hb = h("AM AR 10S 8F 6M 4R 3S 2F")
    assert isinstance(
        choose_board_action(
            hb,
            RunContext(
                character_id="04_bentham", round_num=1, target_score=300, plays_left=4, discards_left=4
            ),
        ),
        PlayAction,
    )
    assert isinstance(
        choose_board_action(
            hb,
            RunContext(
                character_id="01_red_rose", round_num=1, target_score=300, plays_left=4, discards_left=4
            ),
        ),
        DiscardAction,
    )

    h10 = h("AM KM QR JR 10S 9S 8F 7F KF 2M")
    ca = RunContext(
        character_id="05_argos",
        round_num=3,
        target_score=200,
        plays_left=4,
        discards_left=3,
        max_informants=4,
        informants=[_inf("Twin Crown", acc=8.0), _inf("Grand Debut", ed=Edition.DELIGHT)],
    )
    choose_board_action(h10, ca)
    times: list[float] = []
    act10 = choose_board_action(h10, ca)
    for _ in range(5):
        t0 = time.perf_counter()
        act10 = choose_board_action(h10, ca)
        times.append((time.perf_counter() - t0) * 1000.0)
    assert isinstance(act10, PlayAction) and act10.is_lethal and min(times) < 10.0
    prep = prepare_eval_context(ca)
    brute = max(
        evaluate_hand_prepared([h10[i] for i in idx], prep, use_expected_rng=True).total_score
        for k in range(1, 6)
        for idx in itertools.combinations(range(10), k)
    )
    assert brute >= act10.expected_score
    fa = RunContext(
        character_id="05_argos",
        round_num=3,
        insider_info=30,
        max_informants=4,
        informants=[_inf(f"I{i}") for i in range(4)],
    )
    assert choose_shop_action([_off(0, INF, "Twin Crown", 5)], fa).action is ShopActionKind.NEXT_ROUND

    gd_d = standard_deck("06_gratia")
    assert (
        len(gd_d) == 52
        and sum(c.suit is Suit.MOON for c in gd_d) == sum(c.suit is Suit.FEATHER for c in gd_d) == 26
    )
    cg = RunContext(character_id="06_gratia", round_num=1, insider_info=20)
    assert (
        choose_shop_action([_off(0, INF, "Bloodrose Crown", 5), _off(1, INF, "金月之冠", 5)], cg).slot_index
        == 1
    )
    assert (
        choose_shop_action([_off(0, INF, "Frost Crown", 5)], cg, reroll_cost=10).action
        is ShopActionKind.NEXT_ROUND
    )
    calf = RunContext(
        character_id="02_alf",
        round_num=3,
        total_rounds=12,
        plays_left=3,
        insider_info=30,
        max_informants=6,
        informants=[_inf(f"I{i}") for i in range(5)],
    )
    assert choose_shop_action([_off(0, INF, "Twin Crown", 5)], calf).offer_name == "Twin Crown"


def test_wax_seal_advisor_all_seals() -> None:
    cases = [
        ("AM KR 7S", "溢流", 0, 0, "overflow", ()),
        ("KM KR 4S 3F 2M", "Empowerment", 0, 300, "empowerment", (0, 1)),
        ("AM AR KS 2F", "Transformation", 1, 300, "transformation", (3,)),
        ("KM KR 3F", "Disappearance", 0, 300, "disappearance", (2,)),
    ]
    for spec, name, slot, target, eid, eidx in cases:
        act = choose_wax_seal_action(
            h(spec), [WaxSeal(name=name, slot_index=slot)], RunContext(target_score=target)
        )
        assert isinstance(act, WaxSealAction) and (act.seal_id, act.seal_index, act.target_card_indices) == (
            eid,
            slot,
            eidx,
        )
        assert not target or act.expected_score_gain > 0
    aa = choose_wax_seal_action(
        h("QM QR 3F"), [WaxSeal(name="矫饰", slot_index=0)], RunContext(target_score=500)
    )
    assert (
        isinstance(aa, WaxSealAction)
        and aa.seal_id == "artifice"
        and aa.target_card_indices[0] in (0, 1)
        and aa.expected_score_gain > 0
    )
    am = choose_wax_seal_action(
        h("AM JM 9M KR QS 2F"),
        [WaxSeal(name="Moonlight Fervour", slot_index=0)],
        RunContext(target_score=400),
    )
    assert (
        isinstance(am, WaxSealAction)
        and am.seal_id == "moonlight_fervour"
        and {3, 4}.issubset(am.target_card_indices)
        and am.expected_score_gain > 0
    )
    assert choose_wax_seal_action(h("QM QR 3F"), [WaxSeal(name="Unknown Seal 1")], RunContext()) is None
