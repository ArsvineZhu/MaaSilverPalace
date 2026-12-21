"""L3 isolated domain plugin for zero-stamina `希尔伯特旅馆` (Hilbert Hotel)."""

from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .actions import (
    HILBERT_SUBTREE_ANCHOR,
    HilbertRunAction,
    create_hilbert_actions,
    describe_module_anchors,
)
from .catalog import DEFAULT_HILBERT_LAYOUT_PATH, HilbertLayout, load_hilbert_layout
from .models import HilbertConfig, HilbertRunResult, HilbertState, HilbertStopReason
from .runner import HilbertRunner, classify_active_hilbert_fast, classify_hilbert_state


@dataclass(frozen=True, slots=True)
class _HilbertPlugin:
    domain_id: str = "hilbert"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        _ = config
        for name, action in create_hilbert_actions().items():
            if not target.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")


HILBERT_PLUGIN = _HilbertPlugin()

__all__ = [
    "DEFAULT_HILBERT_LAYOUT_PATH",
    "HILBERT_PLUGIN",
    "HILBERT_SUBTREE_ANCHOR",
    "HilbertConfig",
    "HilbertLayout",
    "HilbertRunAction",
    "HilbertRunResult",
    "HilbertRunner",
    "HilbertState",
    "HilbertStopReason",
    "classify_active_hilbert_fast",
    "classify_hilbert_state",
    "create_hilbert_actions",
    "describe_module_anchors",
    "load_hilbert_layout",
]
