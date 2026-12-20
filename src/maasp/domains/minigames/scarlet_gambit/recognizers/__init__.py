from __future__ import annotations

from pathlib import Path

from maa.custom_recognition import CustomRecognition

from maasp.platform.telemetry import RunTelemetry

from .base import BaseCustomRecognition
from .board import BoardReaderRecognition
from .layout import ShopSlotSpec, UILayout, load_ui_layout
from .shop import SHOP_SLOTS, ShopReaderRecognition
from .state import DEFAULT_STATE_RULES, STATE_HIT_BOXES, StateAnchorRule, StateClassifierRecognition

__all__ = [
    "DEFAULT_STATE_RULES",
    "SHOP_SLOTS",
    "STATE_HIT_BOXES",
    "BaseCustomRecognition",
    "BoardReaderRecognition",
    "ShopReaderRecognition",
    "ShopSlotSpec",
    "StateAnchorRule",
    "StateClassifierRecognition",
    "UILayout",
    "create_default_recognizers",
    "load_ui_layout",
]


def create_default_recognizers(
    *,
    layout: UILayout | None = None,
    resource_dir: Path | None = None,
    preferred_locale: str | None = None,
    unknown_items_log_path: Path | None = None,
    telemetry: RunTelemetry | None = None,
) -> dict[str, CustomRecognition]:
    """Instantiate the default set of Scarlet Gambit MaaFramework CustomRecognitions."""
    ui = layout or load_ui_layout(resource_dir, preferred_locale=preferred_locale)
    return {
        StateClassifierRecognition.NAME: StateClassifierRecognition(
            layout=ui,
            resource_dir=resource_dir,
            preferred_locale=preferred_locale,
            telemetry=telemetry,
        ),
        BoardReaderRecognition.NAME: BoardReaderRecognition(
            layout=ui,
            resource_dir=resource_dir,
            preferred_locale=preferred_locale,
            telemetry=telemetry,
        ),
        ShopReaderRecognition.NAME: ShopReaderRecognition(
            layout=ui,
            resource_dir=resource_dir,
            preferred_locale=preferred_locale,
            unknown_items_log_path=unknown_items_log_path,
            telemetry=telemetry,
        ),
    }
