from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from maasp.platform.telemetry import RunTelemetry, StuckStateTracker

from .models import BoardSnapshot, CardSnapshot, ShopItemSnapshot, ShopSnapshot
from .recognizers.layout import (
    load_character_specs,
    load_difficulty_specs,
    resolve_character_spec,
)
from .solver import (
    Card,
    Edition,
    HandType,
    Informant,
    RunContext,
    ShopOffer,
    ShopOfferKind,
    WaxSeal,
    apply_drink_to_context,
    update_informants_after_play,
)

VALID_FINALE_MODES = frozenset({"tally", "finale", "auto"})


def snapshot_card_to_solver(card: CardSnapshot) -> Card:
    """Convert a vision CardSnapshot into a solver Card."""
    return Card.from_raw(
        card.rank,
        card.suit,
        insignia=card.insignia,
        edition=card.edition,
        slot_index=card.slot_index,
    )


def snapshot_shop_item_to_offer(item: ShopItemSnapshot) -> ShopOffer:
    """Convert a vision ShopItemSnapshot into a solver ShopOffer."""
    kind_map = {
        "informant": ShopOfferKind.INFORMANT,
        "drink": ShopOfferKind.DRINK,
        "wax_seal": ShopOfferKind.WAX_SEAL,
    }
    return ShopOffer(
        slot_index=item.slot_index,
        kind=kind_map.get(item.kind, ShopOfferKind.UNKNOWN),
        name=item.name,
        price=item.price if item.price is not None else 999,
        description=item.description,
        rarity=item.rarity,
        edition=Edition.parse(item.edition),
        sold=item.sold,
        catalog_id=item.catalog_id,
    )


@dataclass
class RunSession:
    """Mutable automation session tracking run progress, character state, telemetry, and solver RunContext."""

    difficulty: int = 1
    character: str | None = None
    character_id: str | None = None
    target_runs: int = 1
    finale_mode: str = "auto"  # "tally" | "finale" | "auto"
    claim_rewards: bool = False
    dry_run: bool = False
    enable_informant_reorder: bool = False
    locale: str | None = None
    resource_dir: Path | None = None
    unknown_items_log_path: Path | None = None
    win32_hwnd: Any = None

    completed_runs: int = 0
    in_active_run: bool = False
    run_ctx: RunContext = field(default_factory=RunContext)
    last_shop_round: int | None = None
    event_log: list[str] = field(default_factory=list)
    telemetry: RunTelemetry = field(default_factory=RunTelemetry)
    stuck_tracker: StuckStateTracker = field(default_factory=StuckStateTracker)

    def __post_init__(self) -> None:
        self.finale_mode = self._normalize_finale_mode(self.finale_mode)
        if self.character and not self.character_id:
            spec = resolve_character_spec(self.character, load_character_specs(self.resource_dir))
            if spec is not None:
                self.character_id = str(spec["id"])
        self._sync_character_id_to_ctx()

    @staticmethod
    def _normalize_finale_mode(mode: str) -> str:
        norm = str(mode).strip().lower()
        if norm not in VALID_FINALE_MODES:
            raise ValueError(
                f"Unsupported finale_mode {mode!r}; expected one of {sorted(VALID_FINALE_MODES)}."
            )
        return norm

    def _sync_character_id_to_ctx(self) -> None:
        if self.character_id:
            self.run_ctx.character_id = self.character_id
        if self.unknown_items_log_path is not None:
            self.run_ctx.unknown_items_log_path = self.unknown_items_log_path

    def set_character(self, character_id: str | None) -> None:
        """Update active character_id on both RunSession and RunContext."""
        self.character_id = character_id
        self._sync_character_id_to_ctx()

    @property
    def should_enter_scarlet_finale(self) -> bool:
        """Resolve 3-mode Scarlet Finale policy ('tally' | 'finale' | 'auto')."""
        if self.finale_mode == "finale":
            return True
        if self.finale_mode == "tally":
            return False
        return bool(self.claim_rewards)

    def configure_from_params(self, params: Mapping[str, Any]) -> None:
        """Apply task-level options from PI v2 `interface.json` (`SG_Init.attach`) and reset counters."""
        if "difficulty" in params and params["difficulty"] is not None:
            self.difficulty = max(1, min(8, int(params["difficulty"])))
        if "character" in params:
            raw_char = params["character"]
            if raw_char is None or str(raw_char).strip().lower() in ("", "auto"):
                self.character = None
            else:
                self.character = str(raw_char).strip()
                spec = resolve_character_spec(self.character, load_character_specs(self.resource_dir))
                if spec is not None:
                    self.character_id = str(spec["id"])
        if "runs" in params and params["runs"] is not None:
            self.target_runs = max(0, int(params["runs"]))
        elif "target_runs" in params and params["target_runs"] is not None:
            self.target_runs = max(0, int(params["target_runs"]))
        if "finale_mode" in params and params["finale_mode"] is not None:
            self.finale_mode = self._normalize_finale_mode(str(params["finale_mode"]))
        if "claim_rewards" in params and params["claim_rewards"] is not None:
            self.claim_rewards = bool(params["claim_rewards"])
        if "dry_run" in params and params["dry_run"] is not None:
            self.dry_run = bool(params["dry_run"])
        if "reorder_informants" in params and params["reorder_informants"] is not None:
            self.enable_informant_reorder = bool(params["reorder_informants"])
        elif "enable_informant_reorder" in params and params["enable_informant_reorder"] is not None:
            self.enable_informant_reorder = bool(params["enable_informant_reorder"])
        if params.get("locale"):
            self.locale = str(params["locale"])

        self.completed_runs = 0
        self.in_active_run = False
        self.last_shop_round = None
        self.event_log.clear()
        self.telemetry.reset()
        self.stuck_tracker.reset()
        self._sync_character_id_to_ctx()

    def reset_for_new_run(self) -> None:
        """Reset per-run state using chamber_effects.json and characters.json definitions."""
        diff_specs = load_difficulty_specs(self.resource_dir)
        diff_spec = diff_specs.get(self.difficulty, {})
        total_rounds = int(diff_spec.get("regular_rounds", 12))
        observed_targets = diff_spec.get("observed_round_targets", [])
        target_score = int(observed_targets[0]) if observed_targets else 150

        char_spec = resolve_character_spec(
            self.character_id or self.character,
            load_character_specs(self.resource_dir),
        )
        start_info = (
            5 + int(char_spec.get("starting_insider_info_bonus", 10 if char_spec is None else 0))
            if char_spec
            else 15
        )
        plays_left = max(1, 4 + int(char_spec.get("starting_plays_delta", 0))) if char_spec else 4
        discards_left = max(0, 4 + int(char_spec.get("starting_discards_delta", 0))) if char_spec else 4
        max_informants = max(1, 5 + int(char_spec.get("max_informants_delta", 0))) if char_spec else 5
        max_wax_seals = max(1, 2 + int(char_spec.get("max_wax_seals_delta", 0))) if char_spec else 2

        self.run_ctx = RunContext(
            round_num=1,
            total_rounds=total_rounds,
            target_score=target_score,
            current_score=0,
            plays_left=plays_left,
            discards_left=discards_left,
            insider_info=start_info,
            max_informants=max_informants,
            max_wax_seals=max_wax_seals,
        )
        if char_spec is not None:
            self.character_id = str(char_spec["id"])
        self._sync_character_id_to_ctx()
        self.in_active_run = True
        self.last_shop_round = None

    def mark_run_finished(self, *, victory: bool) -> None:
        self.completed_runs += 1
        self.in_active_run = False
        self.last_shop_round = None
        self.log(f"Run #{self.completed_runs}/{self.target_runs} finished (victory={victory})")

    @property
    def should_stop_at_lobby(self) -> bool:
        return self.completed_runs >= self.target_runs

    def sync_from_board(self, board: BoardSnapshot) -> RunContext:
        """Reconcile solver RunContext with live OCR readings from MATCH_BOARD."""
        self.in_active_run = True
        ctx = self.run_ctx
        self._sync_character_id_to_ctx()
        if board.round_num is not None:
            if board.round_num != ctx.round_num:
                ctx.rerolls_this_shop = 0
            ctx.round_num = board.round_num
        if board.total_rounds is not None:
            ctx.total_rounds = board.total_rounds
        if board.current_score is not None:
            ctx.current_score = board.current_score
        if board.target_score is not None:
            ctx.target_score = board.target_score
        if board.plays_left is not None:
            ctx.plays_left = board.plays_left
        if board.discards_left is not None:
            ctx.discards_left = board.discards_left
        if board.insider_info is not None:
            ctx.insider_info = board.insider_info
        ctx.max_informants = board.informants_max
        ctx.max_wax_seals = board.wax_seals_max

        if board.informants_count is not None and board.informants_count > len(ctx.informants):
            for idx in range(len(ctx.informants), board.informants_count):
                ctx.informants.append(Informant(name=f"Unknown Informant {idx + 1}", slot_index=idx))
        elif board.informants_count is not None and board.informants_count < len(ctx.informants):
            ctx.informants = ctx.informants[: board.informants_count]

        if board.wax_seals_count is not None and board.wax_seals_count > len(ctx.wax_seals):
            for idx in range(len(ctx.wax_seals), board.wax_seals_count):
                ctx.wax_seals.append(WaxSeal(name=f"Unknown Seal {idx + 1}", slot_index=idx))
        elif board.wax_seals_count is not None and board.wax_seals_count < len(ctx.wax_seals):
            ctx.wax_seals = ctx.wax_seals[: board.wax_seals_count]

        return ctx

    def sync_from_shop(self, shop: ShopSnapshot) -> RunContext:
        """Reconcile solver RunContext with live OCR readings from TABLE_SERVICE_SHOP."""
        self.in_active_run = True
        ctx = self.run_ctx
        self._sync_character_id_to_ctx()
        if self.last_shop_round != ctx.round_num:
            ctx.rerolls_this_shop = 0
            self.last_shop_round = ctx.round_num
        if shop.insider_info is not None:
            ctx.insider_info = shop.insider_info
        ctx.max_informants = shop.informants_max
        ctx.max_wax_seals = shop.wax_seals_max
        if shop.informants_count is not None and shop.informants_count > len(ctx.informants):
            for idx in range(len(ctx.informants), shop.informants_count):
                ctx.informants.append(Informant(name=f"Unknown Informant {idx + 1}", slot_index=idx))
        if shop.wax_seals_count is not None and shop.wax_seals_count > len(ctx.wax_seals):
            for idx in range(len(ctx.wax_seals), shop.wax_seals_count):
                ctx.wax_seals.append(WaxSeal(name=f"Unknown Seal {idx + 1}", slot_index=idx))
        return ctx

    def record_play(self, played_cards: list[Card], hand_type: HandType) -> None:
        """Update scaling Informants and play counts after playing a hand."""
        self.run_ctx.hand_play_counts[hand_type] = self.run_ctx.hand_play_counts.get(hand_type, 0) + 1
        self.run_ctx.informants = update_informants_after_play(self.run_ctx.informants, played_cards)

    def record_wax_seal_use(self, seal_slot_index: int) -> None:
        """Remove a consumed Wax Seal from tracked inventory and re-index remaining slots."""
        seals = self.run_ctx.wax_seals
        if 0 <= seal_slot_index < len(seals):
            seals.pop(seal_slot_index)
        elif seals:
            seals.pop(0)
        for idx, seal in enumerate(seals):
            seal.slot_index = idx
        self.run_ctx.wax_seals_used += 1

    def record_purchase(self, offer: ShopOffer) -> None:
        """Update tracked Informants, hand levels, Wax Seals, and Insider Info after a purchase."""
        ctx = self.run_ctx
        ctx.insider_info = max(0, ctx.insider_info - offer.price)
        if offer.kind is ShopOfferKind.INFORMANT:
            ctx.informants.append(
                Informant(
                    name=offer.name,
                    description=offer.description,
                    edition=offer.edition,
                    rarity=offer.rarity or "Common",
                    cost=offer.price,
                    slot_index=len(ctx.informants),
                    catalog_id=offer.catalog_id,
                )
            )
        elif offer.kind is ShopOfferKind.DRINK:
            apply_drink_to_context(ctx, offer)
        elif offer.kind is ShopOfferKind.WAX_SEAL:
            ctx.wax_seals.append(
                WaxSeal(
                    name=offer.name,
                    description=offer.description,
                    cost=offer.price,
                    slot_index=len(ctx.wax_seals),
                    catalog_id=offer.catalog_id,
                )
            )

    def record_reroll(self, cost: int) -> None:
        self.run_ctx.insider_info = max(0, self.run_ctx.insider_info - cost)
        self.run_ctx.rerolls_this_shop += 1

    def log(self, message: str) -> None:
        self.event_log.append(message)
