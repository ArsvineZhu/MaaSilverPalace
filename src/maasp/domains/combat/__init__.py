from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .actions import (
    COMBAT_SUBTREE_ANCHOR,
    StaminaCombatAction,
    create_combat_actions,
    describe_module_anchors,
)
from .arena import (
    ArenaExtensionHook,
    BoundedArenaController,
    can_afford_next_run,
    classify_active_combat_fast,
    classify_arena_state,
    compute_frame_fingerprint,
    parse_stamina_counter,
    parse_weekly_attempts,
)
from .catalog import (
    DEFAULT_STAMINA_CATALOG_PATH,
    StaminaStageCatalog,
    build_combat_pipeline_override,
    load_raw_stamina_catalog_doc,
    load_stamina_catalog,
)
from .homing import DEFAULT_REWARD_BOOK_TEMPLATE, home_to_reward_beacon
from .models import (
    ArenaState,
    CombatCategoryId,
    CombatConfig,
    CombatRunResult,
    CombatStopReason,
    EntryRoute,
    StaminaCategoryEntry,
    StaminaStageEntry,
)


@dataclass(frozen=True, slots=True)
class _CombatPlugin:
    domain_id: str = "combat"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        _ = config
        for name, action in create_combat_actions().items():
            if not target.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")


COMBAT_PLUGIN = _CombatPlugin()

__all__ = [
    "COMBAT_PLUGIN",
    "COMBAT_SUBTREE_ANCHOR",
    "DEFAULT_REWARD_BOOK_TEMPLATE",
    "DEFAULT_STAMINA_CATALOG_PATH",
    "ArenaExtensionHook",
    "ArenaState",
    "BoundedArenaController",
    "CombatCategoryId",
    "CombatConfig",
    "CombatRunResult",
    "CombatStopReason",
    "EntryRoute",
    "StaminaCategoryEntry",
    "StaminaCombatAction",
    "StaminaStageCatalog",
    "StaminaStageEntry",
    "build_combat_pipeline_override",
    "can_afford_next_run",
    "classify_active_combat_fast",
    "classify_arena_state",
    "compute_frame_fingerprint",
    "create_combat_actions",
    "describe_module_anchors",
    "home_to_reward_beacon",
    "load_raw_stamina_catalog_doc",
    "load_stamina_catalog",
    "parse_stamina_counter",
    "parse_weekly_attempts",
]
