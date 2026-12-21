"""L4 sole composition root wiring L0 platform, L2 ariadne, and 6 isolated L3 DomainPlugins."""

from __future__ import annotations

from collections.abc import Mapping
from pathlib import Path
from typing import Any

from maa.controller import Controller
from maa.custom_action import CustomAction
from maa.custom_recognition import CustomRecognition

from maasp.ariadne import create_ariadne_actions
from maasp.domains import DomainPlugin
from maasp.domains.bounties import BOUNTIES_PLUGIN
from maasp.domains.combat import COMBAT_PLUGIN
from maasp.domains.dailies import DAILIES_PLUGIN
from maasp.domains.hilbert import HILBERT_PLUGIN
from maasp.domains.minigames.coffeehouse import COFFEEHOUSE_PLUGIN
from maasp.domains.minigames.scarlet_gambit import (
    SCARLET_GAMBIT_PLUGIN,
    RunSession,
    register_scarlet_gambit_components,
)
from maasp.platform import (
    ComponentRegistryTarget,
    MaaSPRuntime,
    RunTelemetry,
    RuntimeConfig,
    StaticImageController,
    create_lifecycle_actions,
)

DOMAIN_PLUGINS: tuple[DomainPlugin, ...] = (
    DAILIES_PLUGIN,
    COMBAT_PLUGIN,
    BOUNTIES_PLUGIN,
    HILBERT_PLUGIN,
    COFFEEHOUSE_PLUGIN,
    SCARLET_GAMBIT_PLUGIN,
)


class _RecordingTarget:
    """Forwards component registrations to ``target`` while recording a lookup dict."""

    def __init__(self, target: ComponentRegistryTarget) -> None:
        self._target = target
        self.recognizers: dict[str, CustomRecognition] = {}
        self.actions: dict[str, CustomAction] = {}

    def register_custom_recognition(self, name: str, recognition: CustomRecognition) -> bool:
        ok = bool(self._target.register_custom_recognition(name, recognition))
        if ok:
            self.recognizers[name] = recognition
        return ok

    def register_custom_action(self, name: str, action: CustomAction) -> bool:
        ok = bool(self._target.register_custom_action(name, action))
        if ok:
            self.actions[name] = action
        return ok


def register_components(
    target: ComponentRegistryTarget,
    config: RuntimeConfig | None = None,
    *,
    session: RunSession | None = None,
    plugins: tuple[DomainPlugin, ...] = DOMAIN_PLUGINS,
    extra_recognizers: Mapping[str, CustomRecognition] | None = None,
    extra_actions: Mapping[str, CustomAction] | None = None,
) -> tuple[dict[str, CustomRecognition], dict[str, CustomAction]]:
    """Register L0 lifecycle actions, L2 Ariadne actions, and L3 DomainPlugins onto target."""
    cfg = config or RuntimeConfig()
    recorder = _RecordingTarget(target)

    for name, action in create_lifecycle_actions().items():
        if not recorder.register_custom_action(name, action):
            raise RuntimeError(f"Failed to register lifecycle action {name!r}.")

    for name, action in create_ariadne_actions(locale=cfg.locale).items():
        if not recorder.register_custom_action(name, action):
            raise RuntimeError(f"Failed to register Ariadne action {name!r}.")

    for plugin in plugins:
        if plugin.domain_id == "scarlet_gambit" and session is not None:
            register_scarlet_gambit_components(
                recorder,
                session=session,
                resource_dir=cfg.resource_dir,
            )
        else:
            plugin.register(recorder, cfg)

    if extra_recognizers:
        for name, recognizer in extra_recognizers.items():
            if not recorder.register_custom_recognition(name, recognizer):
                raise RuntimeError(f"Failed to register custom recognition {name!r}.")
    if extra_actions:
        for name, action in extra_actions.items():
            if not recorder.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")

    return recorder.recognizers, recorder.actions


def create_runtime(
    controller_or_config: Controller | RuntimeConfig | None = None,
    config: RuntimeConfig | None = None,
    *,
    controller: Controller | None = None,
    session: RunSession | None = None,
    telemetry: RunTelemetry | None = None,
    plugins: tuple[DomainPlugin, ...] = DOMAIN_PLUGINS,
    extra_recognizers: Mapping[str, CustomRecognition] | None = None,
    extra_actions: Mapping[str, CustomAction] | None = None,
    dry_run: bool = False,
) -> MaaSPRuntime:
    """Create a MaaSPRuntime wired solely through the L4 composition root."""
    resolved_ctrl: Controller | None = controller
    resolved_cfg: RuntimeConfig | None = config
    if isinstance(controller_or_config, RuntimeConfig):
        resolved_cfg = controller_or_config
    elif controller_or_config is not None:
        resolved_ctrl = controller_or_config

    cfg = resolved_cfg or RuntimeConfig()
    if resolved_ctrl is None:
        if not dry_run:
            raise ValueError("create_runtime requires an explicit controller unless dry_run=True.")
        import numpy as np

        resolved_ctrl = StaticImageController(np.zeros((720, 1280, 3), dtype=np.uint8))

    def _registrar(
        target: ComponentRegistryTarget,
    ) -> tuple[dict[str, CustomRecognition], dict[str, CustomAction]]:
        return register_components(
            target,
            cfg,
            session=session,
            plugins=plugins,
            extra_recognizers=extra_recognizers,
            extra_actions=extra_actions,
        )

    return MaaSPRuntime(
        resolved_ctrl,
        cfg,
        telemetry=telemetry or RunTelemetry(),
        registrar=_registrar,
    )


def summarize_registered_surface(config: RuntimeConfig | None = None) -> dict[str, Any]:
    """Return a pure-metadata summary of wired plugins and resource dir."""
    cfg = config or RuntimeConfig()
    return {
        "resource_dir": str(Path(cfg.resource_dir)),
        "plugins": [plugin.domain_id for plugin in DOMAIN_PLUGINS],
        "inference_provider": cfg.inference_provider,
    }
