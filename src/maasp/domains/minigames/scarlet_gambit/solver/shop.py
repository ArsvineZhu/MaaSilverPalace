"""Data-driven, character-aware Table Service shop advisor for Scarlet Gambit."""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass

from ..catalog import (
    CatalogRegistry,
    CharacterEntry,
    InformantEntry,
    WaxSealEntry,
    get_default_catalog,
)
from .evaluator import (
    InformantEffect,
    _maybe_log_unknown,
    detect_informant_edition,
    parse_drink_target,
    resolve_informant_effect,
)
from .types import (
    Edition,
    HandType,
    Informant,
    RunContext,
    ShopActionKind,
    ShopDecision,
    ShopOffer,
    ShopOfferKind,
    Suit,
)


def _normalize(text: str) -> str:
    return " ".join(text.strip().lower().split())


def _has_additive_integrity_build(ctx: RunContext, catalog: CatalogRegistry) -> bool:
    for inf in ctx.informants:
        eff = resolve_informant_effect(inf, catalog=catalog)
        ed = detect_informant_edition(inf, catalog=catalog)
        ed_entry = catalog.get_edition(ed.value) if ed is not Edition.NONE else None
        if (
            eff.has_panel_additive_integrity
            or eff.on_card_integrity > 0.0
            or inf.accumulated_integrity > 0.0
            or (ed_entry is not None and ed_entry.integrity > 0.0)
        ):
            return True
    return False


def _has_flat_chips_build(ctx: RunContext, catalog: CatalogRegistry) -> bool:
    for inf in ctx.informants:
        eff = resolve_informant_effect(inf, catalog=catalog)
        ed = detect_informant_edition(inf, catalog=catalog)
        ed_entry = catalog.get_edition(ed.value) if ed is not Edition.NONE else None
        if (
            eff.panel_chips > 0.0
            or eff.per_non_scoring_chips > 0.0
            or eff.on_card_chips > 0.0
            or (ed_entry is not None and ed_entry.chips > 0.0)
        ):
            return True
    return False


def _owned_suit_synergies(ctx: RunContext, catalog: CatalogRegistry) -> set[Suit]:
    suits: set[Suit] = set()
    for inf in ctx.informants:
        eff = resolve_informant_effect(inf, catalog=catalog)
        for s in eff.on_card_suits:
            suits.add(s)
    return suits


def _owned_informant_ids(ctx: RunContext, catalog: CatalogRegistry) -> set[str]:
    ids: set[str] = set()
    for inf in ctx.informants:
        eff = resolve_informant_effect(inf, catalog=catalog)
        if eff.catalog_id:
            ids.add(eff.catalog_id)
    return ids


def _dynamic_informant_power(eff: InformantEffect) -> float:
    """Fallback heuristic valuation for uncataloged OCR'd Informants."""
    if eff.is_utility_only:
        return 18.0
    power = 18.0
    if eff.scales_integrity > 0.0:
        power += 60.0 + eff.scales_integrity * 4.0
    if eff.scales_chips > 0.0:
        power += 35.0 + eff.scales_chips * 0.5
    if eff.scales_mult > 0.0:
        power += 55.0 + eff.scales_mult * 50.0
    if eff.panel_mult > 1.0:
        power += 45.0 * (eff.panel_mult - 1.0) * 2.0
    if eff.panel_integrity > 0.0:
        cond_factor = 1.0
        if eff.requires_included_hand in (HandType.STRAIGHT, HandType.FLUSH):
            cond_factor = 0.65
        elif eff.requires_exact_hand is not None:
            cond_factor = 0.70
        power += eff.panel_integrity * 3.8 * cond_factor
    if eff.panel_chips > 0.0:
        cond_factor = 0.65 if eff.requires_included_hand is HandType.STRAIGHT else 1.0
        power += eff.panel_chips * 0.45 * cond_factor
    if eff.on_card_integrity > 0.0:
        if eff.on_card_face or eff.on_card_any:
            power += eff.on_card_integrity * 7.5
        else:
            power += eff.on_card_integrity * 9.0
    if eff.on_card_chips > 0.0:
        power += eff.on_card_chips * 1.1
    if eff.on_card_mult > 1.0:
        power += 50.0 * (eff.on_card_mult - 1.0)
    if eff.on_card_retriggers > 0:
        power += 28.0 * eff.on_card_retriggers
    if eff.per_non_scoring_chips > 0.0:
        power += eff.per_non_scoring_chips * 1.3
    if eff.per_non_scoring_integrity > 0.0:
        power += eff.per_non_scoring_integrity * 7.0
    if eff.per_remaining_discard_chips > 0.0:
        power += eff.per_remaining_discard_chips * 1.8
    return power


def _requires_face_cards(entry: InformantEntry | None, eff: InformantEffect) -> bool:
    if eff.all_cards_face:
        # Ensemble Cast makes all cards face cards; it's not blocked by Lorin
        return False
    if entry is not None and "face_cards" in entry.tags:
        return True
    if eff.on_card_face:
        return True
    return any(r in ("face", "J", "Q", "K") for r in eff.on_card_ranks)


def _score_informant_offer(
    offer: ShopOffer,
    ctx: RunContext,
    *,
    catalog: CatalogRegistry,
    char: CharacterEntry | None,
) -> tuple[float, str]:
    """Return raw power score (before price & interest) for an Informant offer."""
    probe = Informant(
        name=offer.name,
        description=offer.description,
        edition=offer.edition,
        rarity=offer.rarity,
        cost=offer.price,
        catalog_id=offer.catalog_id,
    )
    entry = (catalog.get_informant(offer.catalog_id) if offer.catalog_id else None) or catalog.find_informant(
        offer.name, description=offer.description
    )
    eff = resolve_informant_effect(
        probe,
        catalog=catalog,
        unknown_log_path=ctx.unknown_items_log_path,
    )
    edition = detect_informant_edition(probe, catalog=catalog)
    norm_name = _normalize(offer.name)
    owned_ids = _owned_informant_ids(ctx, catalog)

    if entry is not None and entry.shop_base_power is not None:
        power = entry.shop_base_power
    else:
        power = _dynamic_informant_power(eff)

    notes: list[str] = []
    if eff.scales_integrity > 0.0 or eff.scales_mult > 0.0:
        notes.append("scaling Informant")

    # Data-driven Edition bonuses from insignias.json (Fear, Cunning, Delight)
    if edition is not Edition.NONE:
        ed_entry = catalog.get_edition(edition.value)
        if ed_entry is not None:
            has_add_int = _has_additive_integrity_build(ctx, catalog)
            has_chips = _has_flat_chips_build(ctx, catalog)
            if ed_entry.x_integrity > 1.0:
                ed_bonus = ed_entry.shop_synergy_bonus_power if has_add_int else ed_entry.shop_bonus_power
            elif ed_entry.integrity > 0.0:
                ed_bonus = ed_entry.shop_synergy_bonus_power if not has_add_int else ed_entry.shop_bonus_power
            elif ed_entry.chips > 0.0:
                ed_bonus = ed_entry.shop_synergy_bonus_power if not has_chips else ed_entry.shop_bonus_power
            else:
                ed_bonus = ed_entry.shop_bonus_power
            power += ed_bonus
            notes.append(f"{ed_entry.id} edition")

    # Build synergy bonuses
    if (
        (eff.panel_chips > 0.0 or eff.per_non_scoring_chips > 0.0)
        and _has_additive_integrity_build(ctx, catalog)
        and not _has_flat_chips_build(ctx, catalog)
    ):
        power += 14.0
        notes.append("fills +Chips gap")

    # Character-specific adjustments
    if char is not None:
        # 03 Lorin (40-card no-face deck): skip dead Face-card Informants unless Ensemble Cast owned
        if char.no_face_cards and "ensemble_cast" not in owned_ids and _requires_face_cards(entry, eff):
            power -= 65.0
            notes.append("dead on Lorin (0 face cards)")

        # 06 Gratia (26 Moon + 26 Feather): boost Flush + Moon/Feather, skip dead Rose/Snowflake
        if char.is_dual_suit_moon_feather:
            tags = set(entry.tags) if entry is not None else set()
            has_alliance = "alliance" in owned_ids
            if "flush" in tags or eff.requires_included_hand is HandType.FLUSH:
                power += 22.0
                notes.append("Gratia flush synergy")
            if Suit.MOON in eff.on_card_suits or Suit.FEATHER in eff.on_card_suits:
                power += 20.0
                notes.append("Gratia Moon/Feather synergy")
            if (
                not has_alliance
                and eff.on_card_suits
                and all(s in (Suit.ROSE, Suit.SNOWFLAKE) for s in eff.on_card_suits)
            ):
                power -= 55.0
                notes.append("dead suit on Gratia")

        # 04 Bentham (remaining plays/discards -> Insider Info, no interest): value +discards
        if char.discards_grant_insider_info and eff.extra_discards > 0 and eff.max_hand_size_delta >= 0:
            power += eff.extra_discards * 8.0
            notes.append("Bentham extra discard economy")

        # 05 Argos (10-card hand, 4 Informant slots): deprioritize hand-size-only utility
        if char.starting_hand_size_delta > 0 and eff.max_hand_size_delta > 0 and eff.is_utility_only:
            power -= 14.0
            notes.append("Argos already has 10-card hand")

    # Avoid stacking negative hand-size utility informants (e.g. duplicate The Deal)
    if eff.max_hand_size_delta < 0:
        power -= 8.0
        if any(_normalize(inf.name) == norm_name for inf in ctx.informants):
            power -= 25.0

    # Slot urgency (aware of Alf 6-slot & Argos 4-slot limits)
    owned_n = len(ctx.informants)
    if owned_n == 0:
        power += 16.0
    elif owned_n == 1:
        power += 8.0
    elif owned_n >= ctx.max_informants - 1:
        power -= 10.0 if ctx.max_informants <= 4 else 8.0

    return power, ", ".join(notes) if notes else "solid Informant"


def _score_drink_offer(
    offer: ShopOffer,
    ctx: RunContext,
    *,
    catalog: CatalogRegistry,
    char: CharacterEntry | None,
) -> tuple[float, str]:
    """Return raw power score (before price & interest) for a Drink offer."""
    drink_entry = (catalog.get_drink(offer.catalog_id) if offer.catalog_id else None) or catalog.find_drink(
        offer.name, description=offer.description
    )
    target = parse_drink_target(
        offer.name,
        offer.description,
        catalog=catalog,
        unknown_log_path=ctx.unknown_items_log_path if drink_entry is None else None,
    )
    if target is None:
        return 18.0, "unknown Drink"

    if drink_entry is not None:
        power = drink_entry.shop_base_power
    else:
        ht_entry = catalog.get_hand_type(target.value)
        power = ht_entry.shop_drink_base_power if ht_entry is not None else 24.0

    notes: list[str] = [f"upgrades {target.display_name}"]

    # Character synergies
    if char is not None:
        if char.is_dual_suit_moon_feather and target in (HandType.FLUSH, HandType.STRAIGHT_FLUSH):
            power += 22.0 if target is HandType.FLUSH else 16.0
            notes.append("Gratia dual-suit flush boost")
        elif char.starting_hand_size_delta >= 2 and target in (
            HandType.FLUSH,
            HandType.FULL_HOUSE,
            HandType.STRAIGHT,
        ):
            power += 8.0
            notes.append("Argos 10-card 5-card hand boost")

    # Synergy with owned Informants
    for inf in ctx.informants:
        eff = resolve_informant_effect(inf, catalog=catalog)
        if eff.requires_included_hand is HandType.ONE_PAIR and target in (
            HandType.ONE_PAIR,
            HandType.TWO_PAIR,
            HandType.THREE_OF_A_KIND,
            HandType.FULL_HOUSE,
        ):
            power += 7.0
            notes.append(f"synergy w/ {inf.name}")
        elif eff.requires_included_hand is HandType.THREE_OF_A_KIND and target in (
            HandType.THREE_OF_A_KIND,
            HandType.FULL_HOUSE,
        ):
            power += 6.0
        elif (eff.requires_included_hand is HandType.STRAIGHT and target is HandType.STRAIGHT) or (
            eff.requires_included_hand is HandType.FLUSH
            and target in (HandType.FLUSH, HandType.STRAIGHT_FLUSH)
        ):
            power += 10.0
        elif eff.on_card_suits and target is HandType.FLUSH:
            power += 7.0
        elif eff.requires_exact_hand is target:
            power += 10.0

    if ctx.hand_play_counts:
        top_played = max(ctx.hand_play_counts, key=lambda ht: ctx.hand_play_counts[ht])
        if target is top_played and ctx.hand_play_counts[top_played] > 0:
            power += 8.0
            notes.append("most played hand")

    if len(ctx.informants) == 0 and ctx.insider_info < 12:
        power -= 10.0

    return power, ", ".join(notes)


def _score_wax_seal_offer(
    offer: ShopOffer,
    ctx: RunContext,
    *,
    catalog: CatalogRegistry,
    char: CharacterEntry | None,
) -> tuple[float, str]:
    """Return raw power score (before price & interest) for a Wax Seal offer."""
    seal_entry: WaxSealEntry | None = (
        catalog.get_wax_seal(offer.catalog_id) if offer.catalog_id else None
    ) or catalog.find_wax_seal(offer.name, description=offer.description)

    if seal_entry is None and ctx.unknown_items_log_path is not None and offer.name.strip():
        _maybe_log_unknown(
            log_path=ctx.unknown_items_log_path,
            kind="wax_seal",
            name=offer.name,
            description=offer.description,
            price=offer.price,
        )

    if seal_entry is None:
        return 18.0, "uncataloged Wax Seal"

    power = seal_entry.shop_base_power
    notes: list[str] = [f"{seal_entry.effect_kind} ({seal_entry.id})"]
    owned_ids = _owned_informant_ids(ctx, catalog)
    owned_suits = _owned_suit_synergies(ctx, catalog)

    if seal_entry.effect_kind == "gain_insider_info":
        # Net immediate profit (e.g. Overflow costs ~3, grants +20 Info!)
        net_profit = seal_entry.insider_info_gain - offer.price
        if net_profit > 0:
            power = max(power, 45.0 + net_profit * 2.0)
            notes.append(f"+{net_profit} net Info")
    elif seal_entry.effect_kind == "change_suit" and seal_entry.target_suit:
        t_suit = Suit.parse(seal_entry.target_suit, catalog=catalog)
        if t_suit is not None:
            if char is not None and char.is_dual_suit_moon_feather:
                if t_suit in (Suit.MOON, Suit.FEATHER):
                    power = max(power, 32.0)
                    notes.append("Gratia Moon/Feather synergy")
                else:
                    power = 6.0
                    notes.append("off-suit for Gratia")
            elif t_suit in owned_suits:
                power = 34.0
                notes.append(f"matches {t_suit.value} Informant")
            elif ctx.hand_level(HandType.FLUSH) >= 2:
                power = 26.0
                notes.append("supports leveled Flush")
            else:
                power = 15.0
                notes.append("low-synergy suit change")
    elif seal_entry.effect_kind == "destroy_cards" and owned_ids.intersection({"mole", "assassin", "bandit"}):
        power += 16.0
        notes.append("destroy Informant synergy")

    if "wax_seal_collector" in owned_ids:
        power += 14.0
        notes.append("Wax Seal Collector +0.1x")

    # Deprioritize Wax Seals (except pure profit Overflow) until we have 1-2 Informants
    if seal_entry.effect_kind != "gain_insider_info":
        if len(ctx.informants) == 0:
            power -= 12.0
        elif len(ctx.informants) == 1:
            power -= 5.0

    return power, ", ".join(notes)


def _interest_penalty(
    money: int,
    price: int,
    *,
    is_final_shop: bool,
    interest_enabled: bool,
) -> float:
    """Opportunity cost of losing end-of-round Bonus Info (disabled on final shop & Bentham)."""
    if is_final_shop or not interest_enabled:
        return 0.0
    before = RunContext.interest_for(money, enabled=True)
    after = RunContext.interest_for(money - price, enabled=True)
    lost = max(0, before - after)
    cap_penalty = 3.0 if (money >= 25 and money - price < 25) else 0.0
    return lost * 6.5 + cap_penalty


@dataclass(frozen=True)
class _EvaluatedOffer:
    offer: ShopOffer
    net_score: float
    power: float
    reason: str


def choose_shop_action(
    offers: Sequence[ShopOffer],
    ctx: RunContext,
    reroll_cost: int = 4,
    *,
    catalog: CatalogRegistry | None = None,
) -> ShopDecision:
    """Decide whether to BUY a shop item, REROLL, or proceed to NEXT_ROUND.

    100% data-driven & character-aware:
    - Respects 25-cap interest (`Bonus Info = min(5, money // 5)`) EXCEPT on `04_bentham`
      (no interest -> spend freely without 25-cap hoarding!) and the final shop.
    - Skips dead Face-card Informants on `03_lorin` (40-card no-face deck).
    - Boosts Flush/Straight Flush & Moon/Feather items on `06_gratia` (26M + 26F).
    - Adapts slot urgency to `02_alf` (6 slots) and `05_argos` (4 slots).
    """
    reg = catalog or get_default_catalog()
    char = ctx.character_entry(reg)
    interest_enabled = ctx.interest_enabled(reg)

    money = ctx.insider_info
    is_final_shop = ctx.round_num >= max(1, ctx.total_rounds - 1)
    informant_slots_free = ctx.max_informants - len(ctx.informants)
    wax_slots_free = ctx.max_wax_seals - len(ctx.wax_seals)

    evaluated: list[_EvaluatedOffer] = []

    for offer in offers:
        if offer.sold or offer.price > money:
            continue

        if offer.kind is ShopOfferKind.INFORMANT:
            if informant_slots_free <= 0:
                continue
            power, note = _score_informant_offer(offer, ctx, catalog=reg, char=char)
            price_weight = 2.1
        elif offer.kind is ShopOfferKind.DRINK:
            power, note = _score_drink_offer(offer, ctx, catalog=reg, char=char)
            price_weight = 2.6
        elif offer.kind is ShopOfferKind.WAX_SEAL:
            if wax_slots_free <= 0:
                continue
            power, note = _score_wax_seal_offer(offer, ctx, catalog=reg, char=char)
            price_weight = 2.8
        else:
            continue

        int_pen = _interest_penalty(
            money,
            offer.price,
            is_final_shop=is_final_shop,
            interest_enabled=interest_enabled,
        )
        net = power - offer.price * price_weight - int_pen
        evaluated.append(
            _EvaluatedOffer(
                offer=offer,
                net_score=net,
                power=power,
                reason=f"{note} (power={power:.1f}, price={offer.price}, int_pen={int_pen:.1f})",
            )
        )

    buy_threshold = 14.0 if (is_final_shop or not interest_enabled) else 19.0
    if evaluated:
        evaluated.sort(key=lambda e: (e.net_score, e.power, -e.offer.price), reverse=True)
        best = evaluated[0]
        if best.net_score >= buy_threshold:
            return ShopDecision(
                action=ShopActionKind.BUY,
                slot_index=best.offer.slot_index,
                offer_name=best.offer.name,
                cost=best.offer.price,
                score=best.net_score,
                reason=f"Buy {best.offer.name}: {best.reason}",
            )

    can_afford_reroll = reroll_cost <= money
    if can_afford_reroll:
        money_after_reroll = money - reroll_cost
        # 1. Bentham (no interest): spend surplus bankroll freely when slots open!
        if (
            not interest_enabled
            and informant_slots_free > 0
            and money_after_reroll >= 5
            and reroll_cost <= 6
            and ctx.rerolls_this_shop < 2
        ):
            return ShopDecision(
                action=ShopActionKind.REROLL,
                cost=reroll_cost,
                reason=(
                    f"No-interest character reroll ({money} -> {money_after_reroll}) "
                    f"with {informant_slots_free} Informant slot(s) open"
                ),
            )
        # 2. Excess bankroll above 25 interest cap with open Informant slots
        if (
            interest_enabled
            and informant_slots_free > 0
            and money_after_reroll >= 25
            and reroll_cost <= 5
            and ctx.rerolls_this_shop < 2
        ):
            return ShopDecision(
                action=ShopActionKind.REROLL,
                cost=reroll_cost,
                reason=(
                    f"Free above-cap reroll ({money} -> {money_after_reroll} >= 25) "
                    f"with {informant_slots_free} Informant slot(s) open"
                ),
            )
        # 3. Final shop before boss: spend leftover cash looking for power
        if (
            is_final_shop
            and informant_slots_free > 0
            and money_after_reroll >= 4
            and ctx.rerolls_this_shop < 2
        ):
            return ShopDecision(
                action=ShopActionKind.REROLL,
                cost=reroll_cost,
                reason=f"Final shop reroll ({money} -> {money_after_reroll}) for boss power",
            )
        # 4. Emergency: 0 Informants in Round 2+ with enough cash to reroll and still buy
        if (
            len(ctx.informants) == 0
            and ctx.round_num >= 2
            and money_after_reroll >= 5
            and ctx.rerolls_this_shop < 1
        ):
            return ShopDecision(
                action=ShopActionKind.REROLL,
                cost=reroll_cost,
                reason=f"0 Informants by Round {ctx.round_num}; rerolling with {money_after_reroll} left",
            )

    interest_note = (
        f"interest +{RunContext.interest_for(money, enabled=True)}"
        if interest_enabled
        else "no interest on character"
    )
    return ShopDecision(
        action=ShopActionKind.NEXT_ROUND,
        reason=f"Save {money} Insider Info ({interest_note}) and advance to next round",
    )


def apply_drink_to_context(
    ctx: RunContext,
    offer: ShopOffer,
    *,
    catalog: CatalogRegistry | None = None,
) -> HandType | None:
    """Increment the matching HandType level in `ctx.hand_levels` after buying a Drink."""
    target = parse_drink_target(offer.name, offer.description, catalog=catalog)
    if target is None:
        return None
    ctx.hand_levels[target] = ctx.hand_level(target) + 1
    return target
