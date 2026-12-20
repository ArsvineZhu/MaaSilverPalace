"""Core data types and catalog-backed enums for the Scarlet Gambit solver."""

from __future__ import annotations

from dataclasses import dataclass, field
from enum import IntEnum, StrEnum
from pathlib import Path
from typing import Literal

from ..catalog import (
    CatalogRegistry,
    CharacterEntry,
    EditionEntry,
    HandTypeEntry,
    InsigniaEntry,
    get_default_catalog,
)


class Suit(StrEnum):
    """The four suits in the Scarlet Vine deck (in Suit-sort left-to-right order)."""

    MOON = "moon"
    ROSE = "rose"
    SNOWFLAKE = "snowflake"
    FEATHER = "feather"

    @classmethod
    def parse(
        cls,
        value: str | Suit | None,
        *,
        catalog: CatalogRegistry | None = None,
    ) -> Suit | None:
        if value is None:
            return None
        if isinstance(value, cls):
            return value
        reg = catalog or get_default_catalog()
        found = reg.find_suit(value)
        if found is None:
            return None
        try:
            return cls(found)
        except ValueError:
            return None


class Rank(IntEnum):
    """Card rank from 2 up to Ace (14)."""

    TWO = 2
    THREE = 3
    FOUR = 4
    FIVE = 5
    SIX = 6
    SEVEN = 7
    EIGHT = 8
    NINE = 9
    TEN = 10
    JACK = 11
    QUEEN = 12
    KING = 13
    ACE = 14

    @property
    def chips(self) -> int:
        if self is Rank.ACE:
            return 11
        if self >= Rank.JACK:
            return 10
        return int(self)

    @property
    def is_face(self) -> bool:
        return self in (Rank.JACK, Rank.QUEEN, Rank.KING)

    @property
    def is_even(self) -> bool:
        return self in (Rank.TWO, Rank.FOUR, Rank.SIX, Rank.EIGHT, Rank.TEN)

    @property
    def is_odd(self) -> bool:
        return self in (Rank.ACE, Rank.NINE, Rank.SEVEN, Rank.FIVE, Rank.THREE)

    @property
    def label(self) -> str:
        labels = {
            Rank.JACK: "J",
            Rank.QUEEN: "Q",
            Rank.KING: "K",
            Rank.ACE: "A",
        }
        return labels.get(self, str(int(self)))

    @classmethod
    def parse(cls, value: str | int | Rank | None) -> Rank | None:
        if value is None:
            return None
        if isinstance(value, cls):
            return value
        if isinstance(value, int):
            if value == 1:
                return cls.ACE
            try:
                return cls(value)
            except ValueError:
                return None
        norm = value.strip().upper()
        letter_map = {
            "A": cls.ACE,
            "ACE": cls.ACE,
            "K": cls.KING,
            "KING": cls.KING,
            "Q": cls.QUEEN,
            "QUEEN": cls.QUEEN,
            "J": cls.JACK,
            "JACK": cls.JACK,
            "T": cls.TEN,
        }
        if norm in letter_map:
            return letter_map[norm]
        if norm.isdigit():
            return cls.parse(int(norm))
        return None


class Insignia(StrEnum):
    """Card Insignia enhancements (max 1 per card; specs loaded from `insignias.json`)."""

    NONE = "none"
    SEIZE = "seize"
    BELLOW = "bellow"
    CHAOS = "chaos"
    OPPORTUNE_CHANCE = "opportune_chance"
    MORPH = "morph"
    SACRIFICE = "sacrifice"
    LURK = "lurk"
    BIND = "bind"

    def entry(self, catalog: CatalogRegistry | None = None) -> InsigniaEntry | None:
        if self is Insignia.NONE:
            return None
        reg = catalog or get_default_catalog()
        return reg.get_insignia(self.value)

    @classmethod
    def parse(
        cls,
        value: str | Insignia | None,
        *,
        catalog: CatalogRegistry | None = None,
    ) -> Insignia:
        if value is None:
            return cls.NONE
        if isinstance(value, cls):
            return value
        raw = value.strip()
        if not raw or raw.lower() == "none":
            return cls.NONE
        reg = catalog or get_default_catalog()
        found = reg.find_insignia(raw)
        if found is None:
            return cls.NONE
        try:
            return cls(found.id)
        except ValueError:
            return cls.NONE


class Edition(StrEnum):
    """Card or Informant edition modifiers (loaded from `insignias.json` `editions[]`)."""

    NONE = "none"
    FEAR = "fear"
    CUNNING = "cunning"
    DELIGHT = "delight"

    def entry(self, catalog: CatalogRegistry | None = None) -> EditionEntry | None:
        if self is Edition.NONE:
            return None
        reg = catalog or get_default_catalog()
        return reg.get_edition(self.value)

    @classmethod
    def parse(
        cls,
        value: str | Edition | None,
        *,
        catalog: CatalogRegistry | None = None,
    ) -> Edition:
        if value is None:
            return cls.NONE
        if isinstance(value, cls):
            return value
        raw = value.strip()
        if not raw or raw.lower() == "none":
            return cls.NONE
        reg = catalog or get_default_catalog()
        found = reg.find_edition(raw) or reg.detect_edition_in_text(raw)
        if found is None:
            return cls.NONE
        try:
            return cls(found.id)
        except ValueError:
            return cls.NONE


@dataclass(frozen=True, slots=True)
class Card:
    """A playing card in hand or in the deck."""

    rank: Rank | None
    suit: Suit | None
    insignia: Insignia = Insignia.NONE
    edition: Edition = Edition.NONE
    slot_index: int | None = None

    @property
    def is_chaos(self) -> bool:
        if self.insignia is Insignia.NONE:
            return self.rank is None and self.suit is None
        ins_entry = self.insignia.entry()
        if ins_entry is not None and ins_entry.no_rank_no_suit:
            return True
        return self.rank is None and self.suit is None

    @property
    def always_scores(self) -> bool:
        if self.insignia is Insignia.NONE:
            return False
        ins_entry = self.insignia.entry()
        return bool(ins_entry is not None and ins_entry.always_scores)

    @property
    def is_wild_suit(self) -> bool:
        if self.insignia is Insignia.NONE:
            return False
        ins_entry = self.insignia.entry()
        return bool(ins_entry is not None and ins_entry.wild_suit)

    @property
    def is_face(self) -> bool:
        return not self.is_chaos and self.rank is not None and self.rank.is_face

    @property
    def base_chips(self) -> int:
        if self.is_chaos or self.rank is None:
            return 0
        return self.rank.chips

    def matches_suit(self, suit: Suit, *, suit_merge: bool = False) -> bool:
        if self.is_chaos:
            return False
        if self.is_wild_suit:
            return True
        if self.suit is suit:
            return True
        if suit_merge and self.suit is not None:
            # Alliance passive: Moon <-> Rose, Snowflake <-> Feather
            pairs = (
                frozenset({Suit.MOON, Suit.ROSE}),
                frozenset({Suit.SNOWFLAKE, Suit.FEATHER}),
            )
            return any(self.suit in grp and suit in grp for grp in pairs)
        return False

    @classmethod
    def from_raw(
        cls,
        rank: str | int | Rank | None,
        suit: str | Suit | None,
        *,
        insignia: str | Insignia | None = None,
        edition: str | Edition | None = None,
        slot_index: int | None = None,
        catalog: CatalogRegistry | None = None,
    ) -> Card:
        parsed_insignia = Insignia.parse(insignia, catalog=catalog)
        parsed_edition = Edition.parse(edition, catalog=catalog)
        ins_entry = parsed_insignia.entry(catalog)
        if ins_entry is not None and ins_entry.no_rank_no_suit:
            return cls(
                rank=None,
                suit=None,
                insignia=parsed_insignia,
                edition=parsed_edition,
                slot_index=slot_index,
            )
        return cls(
            rank=Rank.parse(rank),
            suit=Suit.parse(suit, catalog=catalog),
            insignia=parsed_insignia,
            edition=parsed_edition,
            slot_index=slot_index,
        )

    def short_label(self) -> str:
        if self.is_chaos:
            return "Chaos"
        r = self.rank.label if self.rank is not None else "?"
        s = self.suit.value if self.suit is not None else "?"
        extras: list[str] = []
        if self.insignia is not Insignia.NONE:
            extras.append(self.insignia.value)
        if self.edition is not Edition.NONE:
            extras.append(self.edition.value)
        suffix = f"[{','.join(extras)}]" if extras else ""
        return f"{r}-{s}{suffix}"


@dataclass(frozen=True)
class HandTypeSpec:
    """Base scoring and per-level Drink upgrade specification loaded from `hand_types.json`."""

    display_name: str
    strength_rank: int
    base_chips: int
    base_integrity: int
    chips_per_level: int
    integrity_per_level: int
    drink_name: str = ""
    drink_id: str | None = None


def _spec_from_entry(entry: HandTypeEntry, catalog: CatalogRegistry) -> HandTypeSpec:
    drink_name = ""
    if entry.drink_id:
        drink = catalog.get_drink(entry.drink_id)
        if drink is not None:
            drink_name = drink.names.get("en_us") or next(iter(drink.names.values()), "")
    return HandTypeSpec(
        display_name=entry.display_name("en_us"),
        strength_rank=entry.strength_rank,
        base_chips=entry.base_chips,
        base_integrity=entry.base_integrity,
        chips_per_level=entry.chips_per_level,
        integrity_per_level=entry.integrity_per_level,
        drink_name=drink_name,
        drink_id=entry.drink_id,
    )


class HandType(StrEnum):
    """The 9 Scarlet Gambit hand types (values loaded from `resource/data/hand_types.json`)."""

    STRAIGHT_FLUSH = "straight_flush"
    FOUR_OF_A_KIND = "four_of_a_kind"
    FULL_HOUSE = "full_house"
    FLUSH = "flush"
    STRAIGHT = "straight"
    THREE_OF_A_KIND = "three_of_a_kind"
    TWO_PAIR = "two_pair"
    ONE_PAIR = "one_pair"
    HIGH_CARD = "high_card"

    def entry(self, catalog: CatalogRegistry | None = None) -> HandTypeEntry:
        reg = catalog or get_default_catalog()
        found = reg.get_hand_type(self.value)
        if found is None:
            raise KeyError(f"HandType {self.value!r} missing from hand_types.json")
        return found

    @property
    def spec(self) -> HandTypeSpec:
        reg = get_default_catalog()
        return _spec_from_entry(self.entry(reg), reg)

    @property
    def display_name(self) -> str:
        return self.entry().display_name("en_us")

    @property
    def strength_rank(self) -> int:
        return self.entry().strength_rank

    def base_values(
        self,
        level: int = 1,
        *,
        catalog: CatalogRegistry | None = None,
    ) -> tuple[int, int]:
        lv = max(1, int(level))
        e = self.entry(catalog)
        return (
            e.base_chips + (lv - 1) * e.chips_per_level,
            e.base_integrity + (lv - 1) * e.integrity_per_level,
        )

    @classmethod
    def parse(
        cls,
        text: str | HandType | None,
        *,
        catalog: CatalogRegistry | None = None,
    ) -> HandType | None:
        if text is None:
            return None
        if isinstance(text, cls):
            return text
        raw = text.strip()
        if not raw:
            return None
        reg = catalog or get_default_catalog()
        found = reg.find_hand_type(raw)
        if found is None:
            return None
        try:
            return cls(found.id)
        except ValueError:
            return None


def build_hand_type_specs(catalog: CatalogRegistry | None = None) -> dict[HandType, HandTypeSpec]:
    """Build `{HandType: HandTypeSpec}` dynamically from `hand_types.json`."""
    reg = catalog or get_default_catalog()
    out: dict[HandType, HandTypeSpec] = {}
    for ht in HandType:
        entry = reg.get_hand_type(ht.value)
        if entry is not None:
            out[ht] = _spec_from_entry(entry, reg)
    return out


def build_drink_to_hand_type(catalog: CatalogRegistry | None = None) -> dict[str, HandType]:
    """Build localized drink name/alias -> `HandType` mapping dynamically from `drinks.json`."""
    reg = catalog or get_default_catalog()
    out: dict[str, HandType] = {}
    for drink in reg.drinks.values():
        try:
            ht = HandType(drink.target_hand_type)
        except ValueError:
            continue
        for key in (drink.id, *drink.names.values(), *drink.aliases):
            norm = key.strip().lower()
            if norm:
                out[norm] = ht
    return out


# Dynamically populated from resource/data/{hand_types,drinks}.json (zero hardcoded tables)
HAND_TYPE_SPECS: dict[HandType, HandTypeSpec] = build_hand_type_specs()
DRINK_TO_HAND_TYPE: dict[str, HandType] = build_drink_to_hand_type()


@dataclass
class Informant:
    """An owned Informant (Balatro-style Joker) in the left Informants panel."""

    name: str
    description: str = ""
    edition: Edition = Edition.NONE
    rarity: str = "Common"
    cost: int = 0
    accumulated_chips: float = 0.0
    accumulated_integrity: float = 0.0
    accumulated_mult: float = 1.0
    slot_index: int | None = None
    catalog_id: str | None = None

    @property
    def sell_value(self) -> int:
        return max(0, self.cost // 2)


@dataclass
class WaxSeal:
    """An owned Wax Seal stored in the right Wax Seals panel."""

    name: str
    description: str = ""
    cost: int = 0
    slot_index: int | None = None
    catalog_id: str | None = None

    @property
    def sell_value(self) -> int:
        return max(0, self.cost // 2)


class ShopOfferKind(StrEnum):
    """Category of a Table Service shop offer."""

    INFORMANT = "informant"
    DRINK = "drink"
    WAX_SEAL = "wax_seal"
    UNKNOWN = "unknown"


@dataclass
class ShopOffer:
    """One slot in the 2x2 Table Service shop grid."""

    slot_index: int
    kind: ShopOfferKind
    name: str
    price: int
    description: str = ""
    rarity: str = ""
    edition: Edition = Edition.NONE
    sold: bool = False
    catalog_id: str | None = None


@dataclass
class RunContext:
    """Complete run & round state passed to board and shop solvers."""

    round_num: int = 1
    total_rounds: int = 6
    target_score: int = 120
    current_score: int = 0
    plays_left: int = 4
    discards_left: int = 4
    insider_info: int = 15
    hand_levels: dict[HandType, int] = field(default_factory=dict)
    informants: list[Informant] = field(default_factory=list)
    wax_seals: list[WaxSeal] = field(default_factory=list)
    max_informants: int = 5
    max_wax_seals: int = 2
    deck_remaining: list[Card] | None = None
    rerolls_this_shop: int = 0
    hand_play_counts: dict[HandType, int] = field(default_factory=dict)
    character_id: str | None = None
    unknown_items_log_path: Path | None = None
    wax_seals_used: int = 0
    destroyed_cards_count: int = 0
    added_cards_count: int = 0

    @property
    def remaining_score(self) -> int:
        return max(0, self.target_score - self.current_score)

    def hand_level(self, hand_type: HandType) -> int:
        return max(1, int(self.hand_levels.get(hand_type, 1)))

    def character_entry(self, catalog: CatalogRegistry | None = None) -> CharacterEntry | None:
        if not self.character_id:
            return None
        reg = catalog or get_default_catalog()
        return reg.get_character(self.character_id) or reg.find_character(self.character_id)

    def interest_enabled(self, catalog: CatalogRegistry | None = None) -> bool:
        char = self.character_entry(catalog)
        return not (char is not None and char.disables_interest)

    def current_interest(self, catalog: CatalogRegistry | None = None) -> int:
        return self.interest_for(self.insider_info, enabled=self.interest_enabled(catalog))

    @staticmethod
    def interest_for(insider_info: int, *, enabled: bool = True) -> int:
        if not enabled:
            return 0
        return min(5, max(0, insider_info // 5))


@dataclass(frozen=True, slots=True)
class HandClassification:
    """Exact poker hand classification for 1..5 played cards."""

    hand_type: HandType
    scoring_indices: tuple[int, ...]
    non_scoring_indices: tuple[int, ...]
    included_hands: frozenset[HandType]


@dataclass(frozen=True, slots=True)
class ScoreBreakdown:
    """Detailed 4-step scoring trace for a played 1..5 card hand."""

    hand_type: HandType
    hand_level: int
    base_chips: float
    base_integrity: float
    final_chips: float
    final_integrity: float
    raw_score: float
    total_score: int
    scoring_indices: tuple[int, ...]
    non_scoring_indices: tuple[int, ...]
    triggered_informants: tuple[str, ...] = ()
    scaling_gains: dict[str, float] = field(default_factory=dict)


@dataclass(frozen=True)
class PlayAction:
    """Decision to select and play a subset of cards from hand."""

    card_indices: tuple[int, ...]
    hand_type: HandType
    expected_score: int
    breakdown: ScoreBreakdown
    is_lethal: bool = False
    reason: str = ""
    action: Literal["play"] = "play"


@dataclass(frozen=True)
class DiscardAction:
    """Decision to select and discard 1..5 cards from hand."""

    card_indices: tuple[int, ...]
    keep_indices: tuple[int, ...] = ()
    expected_best_score_after: float = 0.0
    target_archetype: str = ""
    reason: str = ""
    action: Literal["discard"] = "discard"


@dataclass(frozen=True)
class WaxSealAction:
    """Decision to use a held Wax Seal on optimal target card(s) before playing."""

    seal_index: int
    seal_name: str
    seal_id: str | None = None
    target_card_indices: tuple[int, ...] = ()
    expected_score_gain: float = 0.0
    reason: str = ""
    action: Literal["wax_seal"] = "wax_seal"


BoardAction = PlayAction | DiscardAction


class ShopActionKind(StrEnum):
    """Action types emitted by the Table Service shop advisor."""

    BUY = "buy"
    REROLL = "reroll"
    NEXT_ROUND = "next_round"


@dataclass(frozen=True)
class ShopDecision:
    """Decision returned by choose_shop_action."""

    action: ShopActionKind
    slot_index: int | None = None
    offer_name: str = ""
    cost: int = 0
    score: float = 0.0
    reason: str = ""
