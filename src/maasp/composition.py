from __future__ import annotations

import os
import sys
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from maa.controller import Controller
from maa.custom_action import CustomAction
from maa.custom_recognition import CustomRecognition

from maasp.domains.combat import create_combat_actions
from maasp.domains.minigames.coffeehouse import CoffeehouseSession, create_coffeehouse_actions
from maasp.domains.minigames.scarlet_gambit.actions import create_default_actions
from maasp.domains.minigames.scarlet_gambit.recognizers import (
    BoardReaderRecognition,
    ShopReaderRecognition,
    StateClassifierRecognition,
    UILayout,
    create_default_recognizers,
    load_ui_layout,
)
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.game.actions import create_game_actions
from maasp.platform.config import PROJECT_ROOT, RuntimeConfig
from maasp.platform.runtime import ComponentRegistryTarget, MaaSPRuntime


def register_components(
    target: ComponentRegistryTarget | Any,
    *,
    session: RunSession | None = None,
    layout: UILayout | None = None,
    resource_dir: Path | None = None,
    recognizers: Mapping[str, CustomRecognition] | None = None,
    actions: Mapping[str, CustomAction] | None = None,
    register_defaults: bool = True,
) -> tuple[dict[str, CustomRecognition], dict[str, CustomAction]]:
    """Register all Layer 1 game actions and Layer 2 domain recognizers/actions onto Resource or AgentServer."""
    active_session = session or RunSession()
    eff_res = resource_dir or active_session.resource_dir
    ui = layout or load_ui_layout(eff_res, preferred_locale=active_session.locale)

    all_recognizers: dict[str, CustomRecognition] = {}
    if register_defaults:
        all_recognizers.update(
            create_default_recognizers(
                layout=ui,
                resource_dir=eff_res,
                preferred_locale=active_session.locale,
                unknown_items_log_path=active_session.unknown_items_log_path,
                telemetry=active_session.telemetry,
            )
        )
    if recognizers:
        all_recognizers.update(recognizers)

    for name, recognizer in all_recognizers.items():
        if not target.register_custom_recognition(name, recognizer):
            raise RuntimeError(f"Failed to register custom recognition {name!r}.")

    state_classifier = all_recognizers.get(StateClassifierRecognition.NAME)
    board_reader = all_recognizers.get(BoardReaderRecognition.NAME)
    shop_reader = all_recognizers.get(ShopReaderRecognition.NAME)

    all_actions: dict[str, CustomAction] = {}
    if register_defaults:
        all_actions.update(create_game_actions(session=active_session))
        all_actions.update(create_combat_actions())
        all_actions.update(
            create_coffeehouse_actions(
                session=CoffeehouseSession(
                    dry_run=active_session.dry_run,
                    locale=active_session.locale or "zh_cn",
                    telemetry=active_session.telemetry,
                )
            )
        )
        all_actions.update(
            create_default_actions(
                active_session,
                board_reader=board_reader if isinstance(board_reader, BoardReaderRecognition) else None,
                shop_reader=shop_reader if isinstance(shop_reader, ShopReaderRecognition) else None,
                state_classifier=(
                    state_classifier if isinstance(state_classifier, StateClassifierRecognition) else None
                ),
                layout=ui,
                resource_dir=eff_res,
            )
        )
    if actions:
        all_actions.update(actions)

    for name, action in all_actions.items():
        if not target.register_custom_action(name, action):
            raise RuntimeError(f"Failed to register custom action {name!r}.")

    return all_recognizers, all_actions


def create_runtime(
    controller: Controller,
    config: RuntimeConfig | None = None,
    *,
    session: RunSession | None = None,
    recognizers: Mapping[str, CustomRecognition] | None = None,
    actions: Mapping[str, CustomAction] | None = None,
    register_defaults: bool = True,
) -> MaaSPRuntime:
    """Create a MaaSPRuntime wired with Layer 1 game actions and Layer 2 domain components."""
    cfg = config or RuntimeConfig()
    active_session = session or RunSession(resource_dir=cfg.resource_dir)
    if active_session.resource_dir is None:
        active_session.resource_dir = cfg.resource_dir

    def _registrar(
        target: ComponentRegistryTarget,
    ) -> tuple[dict[str, CustomRecognition], dict[str, CustomAction]]:
        return register_components(
            target,
            session=active_session,
            resource_dir=Path(cfg.resource_dir),
            recognizers=recognizers,
            actions=actions,
            register_defaults=register_defaults,
        )

    return MaaSPRuntime(
        controller,
        cfg,
        telemetry=active_session.telemetry,
        registrar=_registrar,
    )


def resolve_agent_locale(explicit_locale: str | None = None) -> str | None:
    """Resolve preferred OCR locale from explicit CLI arg or PI v2 environment variables."""
    if explicit_locale:
        return explicit_locale.strip().lower()
    pi_resource = os.environ.get("PI_RESOURCE", "").strip().lower()
    if "cn" in pi_resource or "zh" in pi_resource:
        return "zh_cn"
    if "en" in pi_resource or "global" in pi_resource:
        return "en_us"
    pi_lang = os.environ.get("PI_CLIENT_LANGUAGE", "").strip().lower()
    if pi_lang.startswith("zh"):
        return "zh_cn"
    if pi_lang.startswith("en"):
        return "en_us"
    return None


def run_agent_server(
    socket_id: str,
    *,
    user_data_dir: Path | None = None,
    locale: str | None = None,
) -> int:
    """Start the MaaFramework 6.0 PI v2 AgentServer IPC daemon on `socket_id`."""
    # Lazy import: importing AgentServer switches the MaaFW C library into AgentServer mode.
    from maa.agent.agent_server import AgentServer
    from maa.toolkit import Toolkit

    resolved_dir = user_data_dir or Path(os.environ.get("PI_USER_DATA_DIR") or PROJECT_ROOT)
    resolved_dir.mkdir(parents=True, exist_ok=True)
    Toolkit.init_option(resolved_dir)

    unknown_log_path = resolved_dir / "logs" / "unknown_items.jsonl"
    session = RunSession(
        locale=resolve_agent_locale(locale),
        unknown_items_log_path=unknown_log_path,
    )
    register_components(AgentServer, session=session)

    if not AgentServer.start_up(socket_id):
        print(f"Failed to start MaaAgentServer on socket {socket_id!r}.", file=sys.stderr)
        return 1

    try:
        AgentServer.join()
    finally:
        AgentServer.shut_down()
    return 0
