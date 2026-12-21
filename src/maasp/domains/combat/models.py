from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any

from maasp.platform import normalize_ocr_text

Box = tuple[int, int, int, int]
Point = tuple[int, int]


class CombatCategoryId(StrEnum):
    """Canonical `历练` combat stamina category identifiers."""

    DAILY_PREP = "daily_prep"
    POTENTIAL_EXPLORE = "potential_explore"
    EQUIPMENT_PREP = "equipment_prep"
    SKILL_ACCUM = "skill_accum"
    MAJOR_CASE_REVIEW = "major_case_review"


class EntryRoute(StrEnum):
    """How a stamina stage transitions from the `历练` panel into 3D combat."""

    WORLD_MAP_FAST_TRAVEL = "world_map_fast_travel"
    DIRECT_DIFFICULTY_SELECT = "direct_difficulty_select"


class ArenaState(StrEnum):
    """Bounded-arena 3D combat state classification."""

    UNKNOWN = "unknown"
    LOADING = "loading"
    TIER_SELECT = "tier_select"
    INTERACT_START = "interact_start"
    REWARD_BEACON_INTERACT = "reward_beacon_interact"
    COMBAT_ACTIVE = "combat_active"
    CLAIM_REWARDS = "claim_rewards"
    VICTORY = "victory"
    DEFEAT = "defeat"
    REFILL_GUARD = "refill_guard"
    WORLD_IDLE = "world_idle"


class CombatStopReason(StrEnum):
    """Terminal reason why a bounded-arena stamina run loop ended."""

    COMPLETED_MAX_RUNS = "completed_max_runs"
    STAMINA_RESERVE_REACHED = "stamina_reserve_reached"
    INSUFFICIENT_STAMINA = "insufficient_stamina"
    REFILL_PROMPT_ABORTED = "refill_prompt_aborted"
    WEEKLY_LIMIT_REACHED = "weekly_limit_reached"
    OPT_IN_DISABLED = "opt_in_disabled"
    DRY_RUN_COMPLETE = "dry_run_complete"
    TIMEOUT = "timeout"
    STUCK_ABORT = "stuck_abort"
    DEFEAT_LIMIT = "defeat_limit"
    CANCELLED = "cancelled"
    EXITED_TO_WORLD = "exited_to_world"
    ERROR = "error"


@dataclass(frozen=True)
class StaminaCategoryEntry:
    """Declarative metadata for one `历练` sidebar category loaded from JSON."""

    id: str
    names: Mapping[str, str]
    subtitles: Mapping[str, str]
    aliases: tuple[str, ...]
    tab_roi: Box
    tab_click_xy: Point
    layout_mode: str
    entry_route: EntryRoute
    default_stamina_cost: int
    weekly_reward_limit: int | None = None
    scroll_required: bool = False
    verified: bool = True

    def display_name(self, locale: str = "zh_cn") -> str:
        if locale in self.names:
            return self.names[locale]
        return next(iter(self.names.values()), self.id)

    def matches_query(self, query: str) -> bool:
        norm = normalize_ocr_text(query)
        if not norm:
            return False
        if norm == normalize_ocr_text(self.id):
            return True
        if any(norm == normalize_ocr_text(name) for name in self.names.values()):
            return True
        return any(norm == normalize_ocr_text(alias) for alias in self.aliases)


@dataclass(frozen=True)
class StaminaStageEntry:
    """Declarative metadata for one `历练` combat stamina stage loaded from JSON."""

    id: str
    category_id: str
    names: Mapping[str, str]
    descriptions: Mapping[str, str]
    aliases: tuple[str, ...]
    patterns: tuple[str, ...]
    stamina_cost: int
    drop_tags: tuple[str, ...]
    entry_route: EntryRoute
    weekly_reward_limit: int | None
    card_roi: Box
    goto_click_xy: Point
    scroll_steps: int = 0
    map_location: Mapping[str, str] = field(default_factory=dict)
    verified: bool = True

    def display_name(self, locale: str = "zh_cn") -> str:
        if locale in self.names:
            return self.names[locale]
        return next(iter(self.names.values()), self.id)

    def matches_query(self, query: str) -> bool:
        norm = normalize_ocr_text(query)
        if not norm:
            return False
        if norm == normalize_ocr_text(self.id):
            return True
        if any(norm == normalize_ocr_text(name) for name in self.names.values()):
            return True
        return any(norm == normalize_ocr_text(alias) for alias in self.aliases)


def _as_bool(raw: Any, default: bool) -> bool:
    if isinstance(raw, bool):
        return raw
    if isinstance(raw, str):
        low = raw.strip().lower()
        if low in ("true", "1", "yes", "on"):
            return True
        if low in ("false", "0", "no", "off"):
            return False
    return default


def _as_int(raw: Any, default: int, *, minimum: int = 0) -> int:
    if isinstance(raw, bool):
        return default
    if isinstance(raw, int):
        return max(minimum, raw)
    if isinstance(raw, float):
        return max(minimum, int(raw))
    if isinstance(raw, str):
        try:
            return max(minimum, int(raw.strip()))
        except ValueError:
            return default
    return default


def _as_float(raw: Any, default: float, *, minimum: float = 0.0) -> float:
    if isinstance(raw, bool):
        return default
    if isinstance(raw, (int, float)):
        return max(minimum, float(raw))
    if isinstance(raw, str):
        try:
            return max(minimum, float(raw.strip()))
        except ValueError:
            return default
    return default


@dataclass(frozen=True)
class CombatConfig:
    """Configuration & safety guardrails for bounded-arena 3D combat stamina runs.

    Strictly enforces MaaSP's 0-Stamina default guardrail:
    - ``enabled`` defaults to ``False`` (explicit opt-in required to spend stamina).
    - ``min_stamina_reserve`` guarantees natural stamina will never drop below this floor.
    - Refill popups are never accepted; encountering one immediately aborts cleanly.
    """

    enabled: bool = False
    category: str = CombatCategoryId.DAILY_PREP.value
    stage_id: str = "fund_raising"
    max_runs: int = 1
    min_stamina_reserve: int = 0
    use_settings_guard: bool = True
    restore_settings_on_exit: bool = True
    simplified_combat: bool = True
    minimap_lock_north: bool = True
    allow_weekly_without_rewards: bool = False
    combat_timeout_s: float = 180.0
    state_poll_interval_s: float = 0.6
    max_defeats: int = 2
    attack_hold_ms: int = 140
    attack_bursts: int = 1
    include_skill: bool = True
    include_ultimate: bool = True
    reward_multiplier: int = 1
    claim_rewards: bool = True
    main_dps_slot: int = 0
    dry_run: bool = False
    locale: str = "zh_cn"

    @classmethod
    def from_params(cls, params: Mapping[str, Any]) -> CombatConfig:
        """Build a validated CombatConfig from MaaFramework `attach` / `custom_action_param`."""
        category = str(params.get("category", cls.category)).strip() or cls.category
        stage_id = str(params.get("stage_id", params.get("target", cls.stage_id))).strip() or cls.stage_id
        locale = str(params.get("locale", cls.locale)).strip() or cls.locale
        mult = 2 if _as_int(params.get("reward_multiplier"), cls.reward_multiplier, minimum=1) >= 2 else 1
        dps_raw = _as_int(params.get("main_dps_slot"), cls.main_dps_slot, minimum=0)
        main_dps_slot = dps_raw if 1 <= dps_raw <= 4 else 0

        return cls(
            enabled=_as_bool(params.get("enabled"), cls.enabled),
            category=category,
            stage_id=stage_id,
            max_runs=_as_int(params.get("max_runs"), cls.max_runs, minimum=0),
            min_stamina_reserve=_as_int(
                params.get("min_stamina_reserve"), cls.min_stamina_reserve, minimum=0
            ),
            use_settings_guard=_as_bool(params.get("use_settings_guard"), cls.use_settings_guard),
            restore_settings_on_exit=_as_bool(
                params.get("restore_settings_on_exit"), cls.restore_settings_on_exit
            ),
            simplified_combat=_as_bool(params.get("simplified_combat"), cls.simplified_combat),
            minimap_lock_north=_as_bool(params.get("minimap_lock_north"), cls.minimap_lock_north),
            allow_weekly_without_rewards=_as_bool(
                params.get("allow_weekly_without_rewards"), cls.allow_weekly_without_rewards
            ),
            combat_timeout_s=_as_float(params.get("combat_timeout_s"), cls.combat_timeout_s, minimum=5.0),
            state_poll_interval_s=_as_float(
                params.get("state_poll_interval_s"), cls.state_poll_interval_s, minimum=0.0
            ),
            max_defeats=_as_int(params.get("max_defeats"), cls.max_defeats, minimum=1),
            attack_hold_ms=_as_int(params.get("attack_hold_ms"), cls.attack_hold_ms, minimum=20),
            attack_bursts=_as_int(params.get("attack_bursts"), cls.attack_bursts, minimum=1),
            include_skill=_as_bool(params.get("include_skill"), cls.include_skill),
            include_ultimate=_as_bool(params.get("include_ultimate"), cls.include_ultimate),
            reward_multiplier=mult,
            claim_rewards=_as_bool(params.get("claim_rewards"), cls.claim_rewards),
            main_dps_slot=main_dps_slot,
            dry_run=_as_bool(params.get("dry_run"), cls.dry_run),
            locale=locale,
        )


@dataclass(frozen=True)
class CombatRunResult:
    """Structured outcome summary of a BoundedArenaController stamina session."""

    succeeded: bool
    stage_id: str
    category: str
    runs_completed: int
    runs_attempted: int
    defeats: int
    stamina_initial: int | None
    stamina_remaining: int | None
    stamina_spent_estimate: int
    stop_reason: CombatStopReason
    settings_guarded: bool
    settings_restored: bool
    elapsed_s: float
    logs: tuple[str, ...] = ()
    telemetry_summary: Mapping[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "succeeded": self.succeeded,
            "stage_id": self.stage_id,
            "category": self.category,
            "runs_completed": self.runs_completed,
            "runs_attempted": self.runs_attempted,
            "defeats": self.defeats,
            "stamina_initial": self.stamina_initial,
            "stamina_remaining": self.stamina_remaining,
            "stamina_spent_estimate": self.stamina_spent_estimate,
            "stop_reason": self.stop_reason.value,
            "settings_guarded": self.settings_guarded,
            "settings_restored": self.settings_restored,
            "elapsed_s": round(self.elapsed_s, 3),
            "logs": list(self.logs),
            "telemetry_summary": dict(self.telemetry_summary),
        }
