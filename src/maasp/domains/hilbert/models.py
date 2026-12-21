"""Data models and safety-validated configuration for Hilbert Hotel (`希尔伯特旅馆`, L3)."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any

Box = tuple[int, int, int, int]
Point = tuple[int, int]


class HilbertState(StrEnum):
    """Finite state classification across the Hilbert Hotel UI and enclosed rooms."""

    UNKNOWN = "unknown"
    LOADING = "loading"
    WORLD_IDLE = "world_idle"
    TODO_PANEL = "todo_panel"
    WEEKLY_REWARD_MODAL = "weekly_reward_modal"
    ZONE_LOBBY = "zone_lobby"
    TIER_SELECT = "tier_select"
    ROOM_IDLE = "room_idle"
    COMBAT_ACTIVE = "combat_active"
    CATALYST_PICK = "catalyst_pick"
    COURTESY_CARD_PICK = "courtesy_card_pick"
    ROOM_TRANSITION = "room_transition"
    SHOP_OR_EVENT = "shop_or_event"
    PAUSE_MENU = "pause_menu"
    EXIT_CONFIRM = "exit_confirm"
    SETTLEMENT = "settlement"


class HilbertStopReason(StrEnum):
    """Terminal reason why a HilbertRunner session ended."""

    COMPLETED_ROOMS = "completed_rooms"
    SETTLEMENT_COMPLETE = "settlement_complete"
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


def _as_int(raw: Any, default: int, *, minimum: int = 0, maximum: int | None = None) -> int:
    val = default
    if isinstance(raw, bool):
        val = default
    elif isinstance(raw, (int, float)):
        val = int(raw)
    elif isinstance(raw, str):
        try:
            val = int(raw.strip())
        except ValueError:
            val = default
    val = max(minimum, val)
    return min(maximum, val) if maximum is not None else val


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
class HilbertConfig:
    """Zero-stamina configuration for `希尔伯特旅馆` automation."""

    tier: int = 1
    difficulty: int = 1
    max_rooms: int = 1
    main_dps_slot: int = 0
    preferred_card_index: int = 1
    use_settings_guard: bool = True
    restore_settings_on_exit: bool = True
    combat_timeout_s: float = 120.0
    session_timeout_s: float = 600.0
    dry_run: bool = False
    locale: str = "zh_cn"

    @classmethod
    def from_params(cls, params: Mapping[str, Any]) -> HilbertConfig:
        dps_raw = _as_int(params.get("main_dps_slot"), cls.main_dps_slot, minimum=0)
        return cls(
            tier=_as_int(params.get("tier"), cls.tier, minimum=1, maximum=3),
            difficulty=_as_int(params.get("difficulty"), cls.difficulty, minimum=1, maximum=4),
            max_rooms=_as_int(params.get("max_rooms"), cls.max_rooms, minimum=1, maximum=12),
            main_dps_slot=dps_raw if 1 <= dps_raw <= 4 else 0,
            preferred_card_index=_as_int(
                params.get("preferred_card_index"), cls.preferred_card_index, minimum=0, maximum=2
            ),
            use_settings_guard=_as_bool(params.get("use_settings_guard"), cls.use_settings_guard),
            restore_settings_on_exit=_as_bool(
                params.get("restore_settings_on_exit"), cls.restore_settings_on_exit
            ),
            combat_timeout_s=_as_float(params.get("combat_timeout_s"), cls.combat_timeout_s, minimum=15.0),
            session_timeout_s=_as_float(params.get("session_timeout_s"), cls.session_timeout_s, minimum=30.0),
            dry_run=_as_bool(params.get("dry_run"), cls.dry_run),
            locale=str(params.get("locale", cls.locale)).strip() or cls.locale,
        )


@dataclass(frozen=True)
class HilbertRunResult:
    """Structured outcome summary returned by HilbertRunner."""

    succeeded: bool
    rooms_cleared: int
    tier: int
    difficulty: int
    stop_reason: HilbertStopReason
    elapsed_s: float
    logs: tuple[str, ...] = ()
    telemetry_summary: Mapping[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "succeeded": self.succeeded,
            "rooms_cleared": self.rooms_cleared,
            "tier": self.tier,
            "difficulty": self.difficulty,
            "stop_reason": self.stop_reason.value,
            "elapsed_s": round(self.elapsed_s, 3),
            "logs": list(self.logs),
            "telemetry_summary": dict(self.telemetry_summary),
        }
