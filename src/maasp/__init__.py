from __future__ import annotations

from .cli import main
from .composition import create_runtime, register_components, run_agent_server
from .platform.config import RuntimeConfig, Win32ControllerConfig
from .platform.controller import (
    StaticImageController,
    create_win32_controller,
    find_game_window,
    find_game_windows,
)
from .platform.runtime import MaaSPRuntime
from .platform.telemetry import RunTelemetry, StuckStateTracker

__all__ = [
    "MaaSPRuntime",
    "RunTelemetry",
    "RuntimeConfig",
    "StaticImageController",
    "StuckStateTracker",
    "Win32ControllerConfig",
    "create_runtime",
    "create_win32_controller",
    "find_game_window",
    "find_game_windows",
    "main",
    "register_components",
    "run_agent_server",
]
