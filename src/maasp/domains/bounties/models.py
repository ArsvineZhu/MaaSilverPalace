"""Data models and safety-validated configuration for Bounties (`悬赏缉录`, L3)."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any

Box = tuple[int, int, int, int]
Point = tuple[int, int]


class BountyScope(StrEnum):
    """Execution scope for a daily bounty run."""

    ALL = "all"
    SMALL_ONLY = "small_only"


class BountyState(StrEnum):
    """Finite state classification across the Bounty UI and 3D world flow."""

    UNKNOWN = "unknown"
    LOADING = "loading"
    BOUNTY_RECORDS = "bounty_records"
    BOUNTY_BOARD = "bounty_board"
    BOUNTY_DETAIL = "bounty_detail"
    TARGET_PANEL = "target_panel"
    MAP_FAST_TRAVEL = "map_fast_travel"
    WORLD_APPROACH = "world_approach"
    CLUE_OBSERVE = "clue_observe"
    DIALOGUE = "dialogue"
    COMBAT_ACTIVE = "combat_active"
    CHALLENGE_SUCCESS = "challenge_success"
    BOUNTY_COMPLETE = "bounty_complete"


class BountyStopReason(StrEnum):
    """Terminal reason why a BountyRunner session ended."""

    COMPLETED_TARGET = "completed_target"
    SMALL_ONLY_DONE = "small_only_done"
    NO_BOUNTY_AVAILABLE = "no_bounty_available"
    DRY_RUN_COMPLETE = "dry_run_complete"
    TIMEOUT = "timeout"
    STUCK_ABORT = "stuck_abort"
    CANCELLED = "cancelled"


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
    if isinstance(raw, (int, float)):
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
class BountyConfig:
    """Zero-stamina configuration for `悬赏缉录` automation."""

    scope: BountyScope = BountyScope.ALL
    max_bounties: int = 1
    max_small: int = 2
    main_dps_slot: int = 0
    use_settings_guard: bool = True
    restore_settings_on_exit: bool = True
    combat_timeout_s: float = 180.0
    session_timeout_s: float = 420.0
    attack_hold_ms: int = 140
    dry_run: bool = False
    locale: str = "zh_cn"

    @classmethod
    def from_params(cls, params: Mapping[str, Any]) -> BountyConfig:
        raw_scope = str(params.get("scope", cls.scope.value)).strip().lower()
        scope = BountyScope.SMALL_ONLY if raw_scope == BountyScope.SMALL_ONLY.value else BountyScope.ALL
        dps_raw = _as_int(params.get("main_dps_slot"), cls.main_dps_slot, minimum=0)
        return cls(
            scope=scope,
            max_bounties=_as_int(params.get("max_bounties"), cls.max_bounties, minimum=1),
            max_small=_as_int(params.get("max_small"), cls.max_small, minimum=1),
            main_dps_slot=dps_raw if 1 <= dps_raw <= 4 else 0,
            use_settings_guard=_as_bool(params.get("use_settings_guard"), cls.use_settings_guard),
            restore_settings_on_exit=_as_bool(
                params.get("restore_settings_on_exit"), cls.restore_settings_on_exit
            ),
            combat_timeout_s=_as_float(params.get("combat_timeout_s"), cls.combat_timeout_s, minimum=10.0),
            session_timeout_s=_as_float(params.get("session_timeout_s"), cls.session_timeout_s, minimum=20.0),
            attack_hold_ms=_as_int(params.get("attack_hold_ms"), cls.attack_hold_ms, minimum=20),
            dry_run=_as_bool(params.get("dry_run"), cls.dry_run),
            locale=str(params.get("locale", cls.locale)).strip() or cls.locale,
        )


@dataclass(frozen=True)
class BountyRunResult:
    """Structured outcome summary returned by BountyRunner."""

    succeeded: bool
    small_completed: int
    big_completed: int
    stop_reason: BountyStopReason
    elapsed_s: float
    logs: tuple[str, ...] = ()
    telemetry_summary: Mapping[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "succeeded": self.succeeded,
            "small_completed": self.small_completed,
            "big_completed": self.big_completed,
            "stop_reason": self.stop_reason.value,
            "elapsed_s": round(self.elapsed_s, 3),
            "logs": list(self.logs),
            "telemetry_summary": dict(self.telemetry_summary),
        }
