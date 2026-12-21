"""MaaFramework CustomAction adapter for `希尔伯特旅馆` (L3 `maasp.domains.hilbert`)."""

from __future__ import annotations

import sys
from collections.abc import Callable
from typing import Any

from maa.context import Context
from maa.custom_action import CustomAction

from maasp.ariadne import ANCHOR_CAMERA_CALIBRATED, ANCHOR_MAIN_WORLD
from maasp.platform import OcrReader, PlatformCustomAction, create_context_ocr_reader

from .catalog import HilbertLayout, load_hilbert_layout
from .models import HilbertConfig, HilbertRunResult
from .runner import HilbertRunner

HILBERT_SUBTREE_ANCHOR = "/combat/hilbert"


class HilbertRunAction(PlatformCustomAction):
    """MaaFramework CustomAction (`SP_HilbertRun`) executing zero-stamina Hilbert Hotel runs."""

    NAME = "SP_HilbertRun"

    def __init__(
        self,
        *,
        layout: HilbertLayout | None = None,
        default_config: HilbertConfig | None = None,
        ocr_fn_override: OcrReader | None = None,
        runner_factory: Callable[..., HilbertRunner] | None = None,
    ) -> None:
        super().__init__()
        self._layout = layout or load_hilbert_layout()
        self._default_config = default_config
        self._ocr_fn_override = ocr_fn_override
        self._runner_factory = runner_factory
        self.last_result: HilbertRunResult | None = None

    def _build_config(self, params: dict[str, Any]) -> HilbertConfig:
        if self._default_config is not None:
            base: dict[str, Any] = {
                "tier": self._default_config.tier,
                "difficulty": self._default_config.difficulty,
                "max_rooms": self._default_config.max_rooms,
                "main_dps_slot": self._default_config.main_dps_slot,
                "preferred_card_index": self._default_config.preferred_card_index,
                "use_settings_guard": self._default_config.use_settings_guard,
                "restore_settings_on_exit": self._default_config.restore_settings_on_exit,
                "combat_timeout_s": self._default_config.combat_timeout_s,
                "session_timeout_s": self._default_config.session_timeout_s,
                "dry_run": self._default_config.dry_run,
                "locale": self._default_config.locale,
            }
            base.update(params)
            return HilbertConfig.from_params(base)
        return HilbertConfig.from_params(params)

    def run(
        self,
        context: Context | Any,
        argv: CustomAction.RunArg | Any,
    ) -> CustomAction.RunResult:
        """Entrypoint invoked by `SP_Hilbert_Run` pipeline node."""
        params = self.merged_params(context, argv)
        config = self._build_config(params)
        ocr_fn = self._ocr_fn_override or create_context_ocr_reader(context)
        factory = self._runner_factory or HilbertRunner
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
            print(f"[maasp] SP_HilbertRun error: {exc}", file=sys.stderr, flush=True)
            return CustomAction.RunResult(success=False)
        self.last_result = result
        print(
            f"[maasp] SP_HilbertRun done: ok={result.succeeded} rooms={result.rooms_cleared} "
            f"tier={result.tier} diff={result.difficulty} reason={result.stop_reason.value}",
            file=sys.stderr,
            flush=True,
        )
        return CustomAction.RunResult(success=result.succeeded)


def create_hilbert_actions(
    *,
    layout: HilbertLayout | None = None,
    default_config: HilbertConfig | None = None,
) -> dict[str, CustomAction]:
    """Instantiate L3 Hilbert Hotel custom actions for L4 composition registration."""
    action = HilbertRunAction(layout=layout, default_config=default_config)
    return {HilbertRunAction.NAME: action}


def describe_module_anchors() -> dict[str, Any]:
    """Expose canonical HSM mount metadata for L4 inspection."""
    return {
        "domain": "hilbert",
        "subtree_anchor": HILBERT_SUBTREE_ANCHOR,
        "world_anchor": ANCHOR_MAIN_WORLD,
        "camera_anchor": ANCHOR_CAMERA_CALIBRATED,
        "custom_action": HilbertRunAction.NAME,
    }
