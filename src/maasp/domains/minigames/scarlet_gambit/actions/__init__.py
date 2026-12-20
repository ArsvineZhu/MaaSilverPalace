from __future__ import annotations

from pathlib import Path

from maa.custom_action import CustomAction

from ..recognizers.board import BoardReaderRecognition
from ..recognizers.layout import UILayout, load_ui_layout
from ..recognizers.shop import ShopReaderRecognition
from ..recognizers.state import StateClassifierRecognition
from ..session import RunSession
from .base import BaseCustomAction
from .match import CardAction
from .navigation import NavigationAction, difficulty_button_point, parse_difficulty_text
from .shop import ShopAction

__all__ = [
    "BaseCustomAction",
    "CardAction",
    "NavigationAction",
    "ShopAction",
    "create_default_actions",
    "difficulty_button_point",
    "parse_difficulty_text",
]


def create_default_actions(
    session: RunSession | None = None,
    *,
    board_reader: BoardReaderRecognition | None = None,
    shop_reader: ShopReaderRecognition | None = None,
    state_classifier: StateClassifierRecognition | None = None,
    layout: UILayout | None = None,
    resource_dir: Path | None = None,
) -> dict[str, CustomAction]:
    """Instantiate the default set of Scarlet Gambit MaaFramework CustomActions."""
    eff_res = resource_dir or (session.resource_dir if session else None)
    pref_loc = session.locale if session else None
    ui = layout or load_ui_layout(eff_res, preferred_locale=pref_loc)
    return {
        CardAction.NAME: CardAction(
            session=session,
            board_reader=board_reader,
            state_classifier=state_classifier,
            layout=ui,
            resource_dir=eff_res,
        ),
        ShopAction.NAME: ShopAction(
            session=session,
            shop_reader=shop_reader,
            state_classifier=state_classifier,
            layout=ui,
            resource_dir=eff_res,
        ),
        NavigationAction.NAME: NavigationAction(
            session=session,
            state_classifier=state_classifier,
            layout=ui,
            resource_dir=eff_res,
        ),
    }
