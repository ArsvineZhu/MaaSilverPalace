"""L3 isolated domain plugin for zero-stamina `悬赏缉录` (Bounties)."""

from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .actions import (
    BOUNTIES_SUBTREE_ANCHOR,
    BountyRunAction,
    create_bounty_actions,
    describe_module_anchors,
)
from .catalog import DEFAULT_BOUNTY_LAYOUT_PATH, BountyLayout, load_bounty_layout
from .models import BountyConfig, BountyRunResult, BountyScope, BountyState, BountyStopReason
from .runner import BountyRunner, classify_bounty_state


@dataclass(frozen=True, slots=True)
class _BountiesPlugin:
    domain_id: str = "bounties"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        _ = config
        for name, action in create_bounty_actions().items():
            if not target.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")


BOUNTIES_PLUGIN = _BountiesPlugin()

__all__ = [
    "BOUNTIES_PLUGIN",
    "BOUNTIES_SUBTREE_ANCHOR",
    "DEFAULT_BOUNTY_LAYOUT_PATH",
    "BountyConfig",
    "BountyLayout",
    "BountyRunAction",
    "BountyRunResult",
    "BountyRunner",
    "BountyScope",
    "BountyState",
    "BountyStopReason",
    "classify_bounty_state",
    "create_bounty_actions",
    "describe_module_anchors",
    "load_bounty_layout",
]
