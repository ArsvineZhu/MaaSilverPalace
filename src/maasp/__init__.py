"""MaaSilverPalace (MaaSP): 5-layer MaaFramework 6.0 automation architecture."""

from __future__ import annotations

from .host import DOMAIN_PLUGINS, create_runtime, register_components
from .platform import MaaSPRuntime, RuntimeConfig, Win32ControllerConfig

__all__ = [
    "DOMAIN_PLUGINS",
    "MaaSPRuntime",
    "RuntimeConfig",
    "Win32ControllerConfig",
    "create_runtime",
    "register_components",
]
