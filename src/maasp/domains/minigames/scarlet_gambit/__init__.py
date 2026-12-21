from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .actions import create_default_actions
from .analysis import (
    analyze_image_offline,
    bench_captures_offline,
    register_scarlet_gambit_components,
)
from .catalog import CatalogRegistry, UnknownItemLogger, get_default_catalog
from .models import BoardSnapshot, CardSnapshot, GameState, ShopItemSnapshot, ShopSnapshot, StateSnapshot
from .recognizers import (
    BoardReaderRecognition,
    ShopReaderRecognition,
    StateClassifierRecognition,
    create_default_recognizers,
)
from .recognizers.layout import (
    UILayout,
    load_character_specs,
    load_difficulty_specs,
    load_edition_tokens,
    load_ui_layout,
    match_character_from_texts,
    resolve_character_spec,
)
from .session import RunSession, snapshot_card_to_solver, snapshot_shop_item_to_offer


@dataclass(frozen=True, slots=True)
class _ScarletGambitPlugin:
    domain_id: str = "scarlet_gambit"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        session = RunSession(
            resource_dir=config.resource_dir,
            locale=config.locale,
            unknown_items_log_path=config.unknown_items_log_path,
        )
        register_scarlet_gambit_components(
            target,
            session=session,
            resource_dir=config.resource_dir,
        )


SCARLET_GAMBIT_PLUGIN = _ScarletGambitPlugin()

__all__ = [
    "SCARLET_GAMBIT_PLUGIN",
    "BoardReaderRecognition",
    "BoardSnapshot",
    "CardSnapshot",
    "CatalogRegistry",
    "GameState",
    "RunSession",
    "ShopItemSnapshot",
    "ShopReaderRecognition",
    "ShopSnapshot",
    "StateClassifierRecognition",
    "StateSnapshot",
    "UILayout",
    "UnknownItemLogger",
    "analyze_image_offline",
    "bench_captures_offline",
    "create_default_actions",
    "create_default_recognizers",
    "get_default_catalog",
    "load_character_specs",
    "load_difficulty_specs",
    "load_edition_tokens",
    "load_ui_layout",
    "match_character_from_texts",
    "register_scarlet_gambit_components",
    "resolve_character_spec",
    "snapshot_card_to_solver",
    "snapshot_shop_item_to_offer",
]
