from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .actions import (
    COFFEEHOUSE_LOBBY_ANCHOR,
    CoffeehouseMatchAction,
    create_coffeehouse_actions,
    describe_module_anchors,
)
from .models import (
    CoffeehouseMode,
    CoffeehouseSession,
    CoffeehouseState,
    MatchStep,
    OrderMatchResult,
    QteSignal,
    StageInfo,
    TileActionPlan,
    TileDecisionKind,
)
from .vision import (
    DEFAULT_LAYOUT_PATH,
    CoffeehouseLayout,
    FastIngredientMatcher,
    load_coffeehouse_layout,
    plan_tile_clicks,
)


@dataclass(frozen=True, slots=True)
class _CoffeehousePlugin:
    domain_id: str = "coffeehouse"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        _ = config
        for name, action in create_coffeehouse_actions().items():
            if not target.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")


COFFEEHOUSE_PLUGIN = _CoffeehousePlugin()

__all__ = [
    "COFFEEHOUSE_LOBBY_ANCHOR",
    "COFFEEHOUSE_PLUGIN",
    "DEFAULT_LAYOUT_PATH",
    "CoffeehouseLayout",
    "CoffeehouseMatchAction",
    "CoffeehouseMode",
    "CoffeehouseSession",
    "CoffeehouseState",
    "FastIngredientMatcher",
    "MatchStep",
    "OrderMatchResult",
    "QteSignal",
    "StageInfo",
    "TileActionPlan",
    "TileDecisionKind",
    "create_coffeehouse_actions",
    "describe_module_anchors",
    "load_coffeehouse_layout",
    "plan_tile_clicks",
]
