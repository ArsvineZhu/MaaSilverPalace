"""MaaFramework CustomAction adapter for `悬赏缉录` (L3 `maasp.domains.bounties`)."""

from __future__ import annotations

import sys
from collections.abc import Callable
from typing import Any

from maa.context import Context
from maa.custom_action import CustomAction

from maasp.ariadne import ANCHOR_CAMERA_CALIBRATED, ANCHOR_MAIN_WORLD
from maasp.platform import OcrReader, PlatformCustomAction, create_context_ocr_reader

from .catalog import BountyLayout, load_bounty_layout
from .models import BountyConfig, BountyRunResult
from .runner import BountyRunner

BOUNTIES_SUBTREE_ANCHOR = "/menu/bounties"


class BountyRunAction(PlatformCustomAction):
    """MaaFramework CustomAction (`SP_BountyRun`) executing zero-stamina bounties."""

    NAME = "SP_BountyRun"

    def __init__(
        self,
        *,
        layout: BountyLayout | None = None,
        default_config: BountyConfig | None = None,
        ocr_fn_override: OcrReader | None = None,
        runner_factory: Callable[..., BountyRunner] | None = None,
    ) -> None:
        super().__init__()
        self._layout = layout or load_bounty_layout()
        self._default_config = default_config
        self._ocr_fn_override = ocr_fn_override
        self._runner_factory = runner_factory
        self.last_result: BountyRunResult | None = None

    def _build_config(self, params: dict[str, Any]) -> BountyConfig:
        if self._default_config is not None:
            base: dict[str, Any] = {
                "scope": self._default_config.scope.value,
                "max_bounties": self._default_config.max_bounties,
                "max_small": self._default_config.max_small,
                "main_dps_slot": self._default_config.main_dps_slot,
                "use_settings_guard": self._default_config.use_settings_guard,
                "restore_settings_on_exit": self._default_config.restore_settings_on_exit,
                "combat_timeout_s": self._default_config.combat_timeout_s,
                "session_timeout_s": self._default_config.session_timeout_s,
                "attack_hold_ms": self._default_config.attack_hold_ms,
                "dry_run": self._default_config.dry_run,
                "locale": self._default_config.locale,
            }
            base.update(params)
            return BountyConfig.from_params(base)
        return BountyConfig.from_params(params)

    def run(
        self,
        context: Context | Any,
        argv: CustomAction.RunArg | Any,
    ) -> CustomAction.RunResult:
        """Entrypoint invoked by `SP_Bounty_Run` pipeline node."""
        params = self.merged_params(context, argv)
        config = self._build_config(params)
        ocr_fn = self._ocr_fn_override or create_context_ocr_reader(context)
        factory = self._runner_factory or BountyRunner
        runner = factory(
            context.tasker.controller,
            ocr_fn=ocr_fn,
            config=config,
            layout=self._layout,
            cancel_check=lambda: bool(context.tasker.stopping),
        )
        try:
            result = runner.run()
        except Exception as exc:
            print(f"[maasp] SP_BountyRun error: {exc}", file=sys.stderr, flush=True)
            return CustomAction.RunResult(success=False)
        self.last_result = result
        print(
            f"[maasp] SP_BountyRun done: ok={result.succeeded} small={result.small_completed} "
            f"big={result.big_completed} reason={result.stop_reason.value}",
            file=sys.stderr,
            flush=True,
        )
        return CustomAction.RunResult(success=result.succeeded)


def create_bounty_actions(
    *,
    layout: BountyLayout | None = None,
    default_config: BountyConfig | None = None,
) -> dict[str, CustomAction]:
    """Instantiate L3 bounty custom actions for L4 composition registration."""
    action = BountyRunAction(layout=layout, default_config=default_config)
    return {BountyRunAction.NAME: action}


def describe_module_anchors() -> dict[str, Any]:
    """Expose canonical HSM mount metadata for L4 inspection."""
    return {
        "domain": "bounties",
        "subtree_anchor": BOUNTIES_SUBTREE_ANCHOR,
        "world_anchor": ANCHOR_MAIN_WORLD,
        "camera_anchor": ANCHOR_CAMERA_CALIBRATED,
        "custom_action": BountyRunAction.NAME,
    }
