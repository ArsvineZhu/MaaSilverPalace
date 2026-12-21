"""Strict TOML registry loader with zero silent fallbacks (Layer 0)."""

from __future__ import annotations

import tomllib
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Any

DEFAULT_REGISTRY_PATH = Path(__file__).resolve().parents[3] / "config" / "registry.toml"
DEFAULT_LOCAL_OVERRIDE_PATH = Path(__file__).resolve().parents[3] / "local.toml"


@dataclass(frozen=True, slots=True)
class ViewportSettings:
    reference_width: int
    reference_height: int
    stamina_plus_guard_right_px: int
    stamina_plus_guard_top_px: int


@dataclass(frozen=True, slots=True)
class InputSettings:
    foreground_settle_ms: int
    key_tap_hold_ms: int
    mouse_hold_ms: int
    poll_interval_ms: int


@dataclass(frozen=True, slots=True)
class CameraSettings:
    probe_dx_px: int
    calibration_pairs: int
    max_asymmetry_ratio: float
    yaw_tolerance_deg: float
    max_turn_iters: int
    servo_gain: float
    servo_deadband_px: int
    servo_max_step_dx: int
    servo_max_turn_streak: int
    marker_min_confidence: float


@dataclass(frozen=True, slots=True)
class LocomotionSettings:
    step_hold_ms: int
    vault_hold_ms: int
    strafe_hold_ms: int
    stuck_pixel_eps: int
    stuck_streak_limit: int
    max_approach_steps: int


@dataclass(frozen=True, slots=True)
class CombatMotorSettings:
    burst_clicks: int
    burst_click_hold_ms: int
    burst_click_gap_ms: int
    max_arena_duration_s: float
    combat_entry_timeout_s: float


@dataclass(frozen=True, slots=True)
class NavigationSettings:
    boot_loading_ttl_s: float
    world_loading_ttl_s: float
    cutscene_ttl_s: float
    edge_retry_limit: int
    stuck_frame_limit: int
    esc_unwind_max_steps: int
    poll_interval_ms: int
    max_route_steps: int
    blank_loading_ttl_s: float
    max_overlay_dismissals: int
    settings_tab_ring_size: int
    cost_2d_click: float
    cost_home_shortcut: float
    cost_fast_travel: float
    cost_3c_approach: float


@dataclass(frozen=True, slots=True)
class SafetySettings:
    default_min_stamina_reserve: int
    single_trial_min_stamina: int
    double_trial_min_stamina: int


@dataclass(frozen=True, slots=True)
class DiagSettings:
    max_stream_bytes: int
    backup_count: int


@dataclass(frozen=True, slots=True)
class RegistryConfig:
    viewport: ViewportSettings
    input: InputSettings
    camera: CameraSettings
    locomotion: LocomotionSettings
    combat: CombatMotorSettings
    navigation: NavigationSettings
    safety: SafetySettings
    diag: DiagSettings


def _expect_int(section: str, key: str, value: Any, *, min_value: int = 0) -> int:
    if isinstance(value, bool) or not isinstance(value, int):
        raise ValueError(f"{section}.{key} must be int, got {type(value).__name__}")
    if value < min_value:
        raise ValueError(f"{section}.{key} must be >= {min_value}, got {value}")
    return value


def _expect_float(
    section: str,
    key: str,
    value: Any,
    *,
    min_value: float = 0.0,
    max_value: float | None = None,
) -> float:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise ValueError(f"{section}.{key} must be float, got {type(value).__name__}")
    result = float(value)
    if result < min_value:
        raise ValueError(f"{section}.{key} must be >= {min_value}, got {result}")
    if max_value is not None and result > max_value:
        raise ValueError(f"{section}.{key} must be <= {max_value}, got {result}")
    return result


def _validate_keys(section: str, data: dict[str, Any], expected: set[str]) -> None:
    keys = set(data.keys())
    unknown = sorted(keys - expected)
    missing = sorted(expected - keys)
    if unknown:
        raise ValueError(f"Unknown key(s) in [{section}]: {', '.join(unknown)}")
    if missing:
        raise ValueError(f"Missing key(s) in [{section}]: {', '.join(missing)}")


def _deep_merge(base: dict[str, Any], override: dict[str, Any], prefix: str = "") -> dict[str, Any]:
    merged: dict[str, Any] = dict(base)
    for key, val in override.items():
        full = f"{prefix}.{key}" if prefix else key
        if key not in merged:
            raise ValueError(f"Unknown override key '{full}' not present in registry")
        if isinstance(merged[key], dict):
            if not isinstance(val, dict):
                raise ValueError(f"Override '{full}' must be a TOML table")
            merged[key] = _deep_merge(merged[key], val, full)
        elif isinstance(val, dict):
            raise ValueError(f"Override '{full}' cannot replace scalar with table")
        else:
            merged[key] = val
    return merged


def _build_section[T](
    section: str,
    raw: dict[str, Any],
    cls: Callable[..., T],
    validators: dict[str, Callable[[str, str, Any], Any]],
) -> T:
    _validate_keys(section, raw, set(validators.keys()))
    return cls(**{name: validator(section, name, raw[name]) for name, validator in validators.items()})


def _read_toml(path: Path) -> dict[str, Any]:
    if not path.is_file():
        raise FileNotFoundError(f"Registry TOML not found: {path}")
    with path.open("rb") as fh:
        return tomllib.load(fh)


def _require_table(root: dict[str, Any], *path: str) -> dict[str, Any]:
    cur: Any = root
    for part in path:
        if not isinstance(cur, dict) or part not in cur:
            raise ValueError(f"Missing required section [{'.'.join(path)}]")
        cur = cur[part]
    if not isinstance(cur, dict):
        raise ValueError(f"Section [{'.'.join(path)}] must be a TOML table")
    return cur


def _pos_int(section: str, key: str, value: Any) -> int:
    return _expect_int(section, key, value, min_value=1)


def _nn_int(section: str, key: str, value: Any) -> int:
    return _expect_int(section, key, value, min_value=0)


def _pos_flt(section: str, key: str, value: Any) -> float:
    return _expect_float(section, key, value, min_value=0.0)


def _unit_flt(section: str, key: str, value: Any) -> float:
    return _expect_float(section, key, value, min_value=0.0, max_value=1.0)


def load_registry(
    registry_path: Path | None = None,
    local_override_path: Path | None = None,
) -> RegistryConfig:
    """Load and strictly validate ``config/registry.toml`` plus optional ``local.toml``."""
    base_path = registry_path if registry_path is not None else DEFAULT_REGISTRY_PATH
    data = _read_toml(base_path)
    eff_override = local_override_path if local_override_path is not None else DEFAULT_LOCAL_OVERRIDE_PATH
    if eff_override.is_file():
        data = _deep_merge(data, _read_toml(eff_override))

    _validate_keys("root", data, {"viewport", "input", "c3", "navigation", "safety", "diag"})
    c3 = _require_table(data, "c3")
    _validate_keys("c3", c3, {"camera", "locomotion", "combat"})

    return RegistryConfig(
        viewport=_build_section(
            "viewport",
            _require_table(data, "viewport"),
            ViewportSettings,
            {
                "reference_width": _pos_int,
                "reference_height": _pos_int,
                "stamina_plus_guard_right_px": _nn_int,
                "stamina_plus_guard_top_px": _nn_int,
            },
        ),
        input=_build_section(
            "input",
            _require_table(data, "input"),
            InputSettings,
            {
                "foreground_settle_ms": _nn_int,
                "key_tap_hold_ms": _nn_int,
                "mouse_hold_ms": _nn_int,
                "poll_interval_ms": _pos_int,
            },
        ),
        camera=_build_section(
            "c3.camera",
            _require_table(data, "c3", "camera"),
            CameraSettings,
            {
                "probe_dx_px": _pos_int,
                "calibration_pairs": _pos_int,
                "max_asymmetry_ratio": _unit_flt,
                "yaw_tolerance_deg": _pos_flt,
                "max_turn_iters": _pos_int,
                "servo_gain": _pos_flt,
                "servo_deadband_px": _nn_int,
                "servo_max_step_dx": _pos_int,
                "servo_max_turn_streak": _pos_int,
                "marker_min_confidence": _unit_flt,
            },
        ),
        locomotion=_build_section(
            "c3.locomotion",
            _require_table(data, "c3", "locomotion"),
            LocomotionSettings,
            {
                "step_hold_ms": _pos_int,
                "vault_hold_ms": _pos_int,
                "strafe_hold_ms": _pos_int,
                "stuck_pixel_eps": _nn_int,
                "stuck_streak_limit": _pos_int,
                "max_approach_steps": _pos_int,
            },
        ),
        combat=_build_section(
            "c3.combat",
            _require_table(data, "c3", "combat"),
            CombatMotorSettings,
            {
                "burst_clicks": _pos_int,
                "burst_click_hold_ms": _pos_int,
                "burst_click_gap_ms": _nn_int,
                "max_arena_duration_s": _pos_flt,
                "combat_entry_timeout_s": _pos_flt,
            },
        ),
        navigation=_build_section(
            "navigation",
            _require_table(data, "navigation"),
            NavigationSettings,
            {
                "boot_loading_ttl_s": _pos_flt,
                "world_loading_ttl_s": _pos_flt,
                "cutscene_ttl_s": _pos_flt,
                "edge_retry_limit": _pos_int,
                "stuck_frame_limit": _pos_int,
                "esc_unwind_max_steps": _pos_int,
                "poll_interval_ms": _pos_int,
                "max_route_steps": _pos_int,
                "blank_loading_ttl_s": _pos_flt,
                "max_overlay_dismissals": _pos_int,
                "settings_tab_ring_size": _pos_int,
                "cost_2d_click": _pos_flt,
                "cost_home_shortcut": _pos_flt,
                "cost_fast_travel": _pos_flt,
                "cost_3c_approach": _pos_flt,
            },
        ),
        safety=_build_section(
            "safety",
            _require_table(data, "safety"),
            SafetySettings,
            {
                "default_min_stamina_reserve": _nn_int,
                "single_trial_min_stamina": _nn_int,
                "double_trial_min_stamina": _nn_int,
            },
        ),
        diag=_build_section(
            "diag",
            _require_table(data, "diag"),
            DiagSettings,
            {
                "max_stream_bytes": _pos_int,
                "backup_count": _nn_int,
            },
        ),
    )
