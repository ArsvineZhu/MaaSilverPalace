from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any

from maasp.platform.telemetry import RunTelemetry, StuckStateTracker


class CoffeehouseMode(StrEnum):
    """Supported Coffeehouse play modes."""

    DAILY = "daily"
    PEAK = "peak"
    FAST_FARM = "fast_farm"


class CoffeehouseState(StrEnum):
    """HSM leaf states inside `/minigames/coffeehouse/*`."""

    UNKNOWN = "unknown"
    LOBBY_DAILY = "lobby_daily"
    LOBBY_PEAK = "lobby_peak"
    RULES_MODAL = "rules_modal"
    MATCH_STEP_BEANS = "match_step_beans"
    MATCH_STEP_MIX = "match_step_mix"
    MATCH_QTE_HEAT = "match_qte_heat"
    MATCH_QTE_FOAM = "match_qte_foam"
    MATCH_PAUSED = "match_paused"
    MATCH_END_CONFIRM = "match_end_confirm"
    RATING_SUMMARY = "rating_summary"
    SETTLEMENT_REWARD = "settlement_reward"
    SETTLEMENT_RECEIVED = "settlement_received"
    SETTLEMENT_FAILED = "settlement_failed"
    REFILL_GUARD = "refill_guard"


class MatchStep(StrEnum):
    """Per-cup ingredient selection sub-steps."""

    BEANS = "beans"
    MIX = "mix"


class TileDecisionKind(StrEnum):
    """Next deterministic action in the fast in-match serving loop."""

    WAIT = "wait"
    CLICK_TILE = "click_tile"
    SERVE_NEXT = "serve_next"
    RESET_ORDER = "reset_order"


@dataclass(frozen=True)
class StageInfo:
    """Decoded status of one Daily Business stage card in the 1280x720 lobby."""

    index: int
    stage_id: str
    name_zh: str
    unlocked: bool
    stars: int
    selected: bool
    click_point: tuple[int, int]


@dataclass(frozen=True)
class OrderMatchResult:
    """Output of a single `< 5ms` OpenCV order-to-tile matching pass."""

    step: MatchStep
    required_tiles: tuple[int, ...]
    matched_slots: dict[int, int]
    slot_scores: dict[int, float]
    elapsed_ms: float
    method: str


@dataclass(frozen=True)
class TileActionPlan:
    """Deterministic click/serve/reset plan for the current frame."""

    kind: TileDecisionKind
    tile_index: int | None = None
    reason: str = ""


@dataclass(frozen=True)
class QteSignal:
    """Pure OpenCV timing signal for Heat Control or Milk Foam QTEs."""

    kind: str
    target_y: float | None
    current_y: float | None
    predicted_y: float | None
    should_trigger: bool
    elapsed_ms: float


@dataclass
class CoffeehouseSession:
    """Stateful session and safety guardrails for the Coffeehouse minigame domain.

    Default `claim_rewards=False` enforces the MaaSP 0-Stamina (0 Free Time) guardrail.
    """

    mode: CoffeehouseMode = CoffeehouseMode.DAILY
    stage_index: int = 0
    target_runs: int = 1
    fast_quit_cups: int = 5
    claim_rewards: bool = False
    allow_extra_ingredients: bool = True
    dry_run: bool = False
    locale: str = "zh_cn"

    completed_runs: int = 0
    cups_completed: int = 0
    rewards_claimed: int = 0
    consecutive_resets: int = 0
    last_state: CoffeehouseState = CoffeehouseState.UNKNOWN
    planned_tiles: dict[MatchStep, tuple[int, ...]] = field(default_factory=dict)
    logs: list[str] = field(default_factory=list)
    telemetry: RunTelemetry = field(default_factory=RunTelemetry)
    stuck_tracker: StuckStateTracker = field(default_factory=StuckStateTracker)

    def log(self, message: str) -> None:
        self.logs.append(message)

    def reset_for_new_run(self) -> None:
        """Reset per-run counters when starting a fresh Coffeehouse match."""
        self.cups_completed = 0
        self.consecutive_resets = 0
        self.planned_tiles.clear()
        self.stuck_tracker.reset()

    def reset_for_task(self) -> None:
        """Reset full task counters on every pipeline entry (AgentServer hygiene)."""
        self.completed_runs = 0
        self.rewards_claimed = 0
        self.last_state = CoffeehouseState.UNKNOWN
        self.logs.clear()
        self.reset_for_new_run()

    def configure_from_params(self, params: Mapping[str, Any]) -> None:
        """Apply declarative PI v2 `attach` / `custom_action_param` overrides safely."""
        self.reset_for_task()
        raw_mode = params.get("mode")
        if isinstance(raw_mode, str) and raw_mode.strip():
            normalized = raw_mode.strip().lower()
            for candidate in CoffeehouseMode:
                if candidate.value == normalized:
                    self.mode = candidate
                    break

        raw_stage = params.get("stage_index")
        if isinstance(raw_stage, int) and not isinstance(raw_stage, bool):
            self.stage_index = max(0, min(6, raw_stage))

        raw_runs = params.get("runs")
        if isinstance(raw_runs, int) and not isinstance(raw_runs, bool):
            self.target_runs = max(0, raw_runs)

        raw_fast_cups = params.get("fast_quit_cups")
        if isinstance(raw_fast_cups, int) and not isinstance(raw_fast_cups, bool):
            self.fast_quit_cups = max(1, raw_fast_cups)

        if "claim_rewards" in params:
            self.claim_rewards = bool(params["claim_rewards"])
        if "allow_extra_ingredients" in params:
            self.allow_extra_ingredients = bool(params["allow_extra_ingredients"])
        if "dry_run" in params:
            self.dry_run = bool(params["dry_run"])

    @property
    def should_fast_quit_now(self) -> bool:
        """True when fast-farm mode has completed enough cups to trigger early 1-star exit."""
        return self.mode is CoffeehouseMode.FAST_FARM and self.cups_completed >= self.fast_quit_cups
