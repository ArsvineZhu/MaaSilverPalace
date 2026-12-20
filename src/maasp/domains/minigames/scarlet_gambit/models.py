from __future__ import annotations

from dataclasses import asdict, dataclass, field
from enum import StrEnum
from typing import Any


class GameState(StrEnum):
    """All Scarlet Gambit UI states matching resource/data/ui_layout.json plus UNKNOWN."""

    LOBBY = "lobby"
    RULES_MODAL = "rules_modal"
    LEVEL_SELECT = "level_select"
    LOADING = "loading"
    ROUND_START = "round_start"
    MATCH_BOARD = "match_board"
    HAND_TYPES_OVERLAY = "hand_types_overlay"
    DECK_VIEW_POPUP = "deck_view_popup"
    WAX_SEAL_TARGET = "wax_seal_target"
    ROUND_SUCCESS = "round_success"
    SCARLET_FINALE_PROMPT = "scarlet_finale_prompt"
    TABLE_SERVICE_SHOP = "table_service_shop"
    PAUSED_MODAL = "paused_modal"
    TUTORIAL_MODAL = "tutorial_modal"
    CURIO_EXCHANGE_TUTORIAL = "tutorial_modal"
    VICTORY_SUMMARY = "victory_summary"
    REWARD_CLAIM = "reward_claim"
    DEFEAT_SUMMARY = "defeat_summary"
    DEFEAT_ACTIONS = "defeat_actions"
    UNKNOWN = "unknown"


@dataclass
class StateSnapshot:
    """Structured result emitted by SGStateClassifier."""

    state: GameState
    confidence: float = 0.0
    matched_anchors: list[str] = field(default_factory=list)
    ocr_texts: list[str] = field(default_factory=list)
    animating: bool = False
    frame_fingerprint: str = ""
    character_id: str | None = None
    challenge_locked: bool = False
    has_claim_rewards: bool | None = None

    def to_detail(self) -> dict[str, Any]:
        return {
            "state": str(self.state),
            "confidence": self.confidence,
            "matched_anchors": list(self.matched_anchors),
            "ocr_texts": list(self.ocr_texts),
            "animating": self.animating,
            "frame_fingerprint": self.frame_fingerprint,
            "character_id": self.character_id,
            "challenge_locked": self.challenge_locked,
            "has_claim_rewards": self.has_claim_rewards,
        }


@dataclass
class CardSnapshot:
    """Representation of a single card detected in the active hand."""

    slot_index: int
    box: tuple[int, int, int, int]
    click_point: tuple[int, int]
    rank: str | None = None
    suit: str | None = None
    selected: bool = False
    insignia: str = "none"
    edition: str = "none"
    rank_confidence: float = 0.0
    suit_rgb: tuple[float, float, float] | None = None


@dataclass
class BoardSnapshot:
    """Structured match board state emitted by SGBoardReader."""

    hand: list[CardSnapshot] = field(default_factory=list)
    hand_count: int = 0
    hand_capacity: int = 8
    deck_remaining: int | None = None
    deck_total: int | None = None
    current_score: int | None = None
    target_score: int | None = None
    round_num: int | None = None
    total_rounds: int | None = None
    is_scarlet_finale: bool = False
    plays_left: int | None = None
    discards_left: int | None = None
    insider_info: int | None = None
    informants_count: int | None = None
    informants_max: int = 5
    wax_seals_count: int | None = None
    wax_seals_max: int = 2
    preview_hand_label: str = ""
    preview_chips: int | None = None
    preview_integrity: int | None = None
    interactive: bool = True
    raw_ocr: dict[str, list[str]] = field(default_factory=dict)

    def to_detail(self) -> dict[str, Any]:
        return asdict(self)


@dataclass
class ShopItemSnapshot:
    """Representation of a single slot in the 2x2 Table Service shop."""

    slot_index: int
    kind: str  # "informant" | "drink" | "wax_seal"
    box: tuple[int, int, int, int]
    purchase_point: tuple[int, int]
    name: str = ""
    catalog_id: str | None = None
    rarity: str = ""
    description: str = ""
    price: int | None = None
    edition: str = "none"
    sold: bool = False
    affordable: bool | None = None


@dataclass
class ShopSnapshot:
    """Structured Table Service shop state emitted by SGShopReader."""

    items: list[ShopItemSnapshot] = field(default_factory=list)
    insider_info: int | None = None
    reroll_cost: int | None = None
    reroll_point: tuple[int, int] = (477, 647)
    next_round_point: tuple[int, int] = (801, 647)
    informants_count: int | None = None
    informants_max: int = 5
    wax_seals_count: int | None = None
    wax_seals_max: int = 2
    raw_ocr: dict[str, list[str]] = field(default_factory=dict)

    def to_detail(self) -> dict[str, Any]:
        return asdict(self)
