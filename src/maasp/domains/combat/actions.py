from __future__ import annotations

import sys
from collections.abc import Callable
from typing import Any

from maa.context import Context
from maa.custom_action import CustomAction

from maasp.ariadne import ANCHOR_CAMERA_CALIBRATED, ANCHOR_MAIN_WORLD
from maasp.platform import OcrReader, PlatformCustomAction, create_context_ocr_reader

from .arena import ArenaExtensionHook, BoundedArenaController
from .catalog import StaminaStageCatalog, load_stamina_catalog
from .models import CombatConfig, CombatRunResult

COMBAT_SUBTREE_ANCHOR = "/menu/todo/trials"


class StaminaCombatAction(PlatformCustomAction):
    """Layer 2 MaaFramework CustomAction (`SP_StaminaCombatRun`) for `历练` bounded-arena combat.

    Strictly isolated inside Layer 2 (`src/maasp/domains/combat/`):
    - Imports ONLY `maasp.platform`, `maasp.c3`, and `maasp.ariadne` (zero sibling-domain coupling).
    - Enforces MaaSP's 0-Stamina default guardrail (`enabled=False` unless explicitly opted in).
    - Delegates settings protection (`SettingsGuard`) and simplified combat (`Controls3C`)
      to `BoundedArenaController`.
    """

    NAME = "SP_StaminaCombatRun"

    def __init__(
        self,
        *,
        catalog: StaminaStageCatalog | None = None,
        default_config: CombatConfig | None = None,
        extension_hook: ArenaExtensionHook | None = None,
        ocr_fn_override: OcrReader | None = None,
        arena_factory: Callable[..., BoundedArenaController] | None = None,
    ) -> None:
        super().__init__()
        self._catalog = catalog or load_stamina_catalog()
        self._default_config = default_config
        self._extension_hook = extension_hook
        self._ocr_fn_override = ocr_fn_override
        self._arena_factory = arena_factory
        self.last_result: CombatRunResult | None = None

    @property
    def catalog(self) -> StaminaStageCatalog:
        return self._catalog

    def _build_config(self, params: dict[str, Any]) -> CombatConfig:
        if self._default_config is not None:
            base: dict[str, Any] = {
                "enabled": self._default_config.enabled,
                "category": self._default_config.category,
                "stage_id": self._default_config.stage_id,
                "max_runs": self._default_config.max_runs,
                "min_stamina_reserve": self._default_config.min_stamina_reserve,
                "use_settings_guard": self._default_config.use_settings_guard,
                "restore_settings_on_exit": self._default_config.restore_settings_on_exit,
                "simplified_combat": self._default_config.simplified_combat,
                "minimap_lock_north": self._default_config.minimap_lock_north,
                "allow_weekly_without_rewards": self._default_config.allow_weekly_without_rewards,
                "combat_timeout_s": self._default_config.combat_timeout_s,
                "state_poll_interval_s": self._default_config.state_poll_interval_s,
                "max_defeats": self._default_config.max_defeats,
                "attack_hold_ms": self._default_config.attack_hold_ms,
                "attack_bursts": self._default_config.attack_bursts,
                "include_skill": self._default_config.include_skill,
                "include_ultimate": self._default_config.include_ultimate,
                "reward_multiplier": self._default_config.reward_multiplier,
                "claim_rewards": self._default_config.claim_rewards,
                "main_dps_slot": self._default_config.main_dps_slot,
                "dry_run": self._default_config.dry_run,
                "locale": self._default_config.locale,
            }
            base.update(params)
            return CombatConfig.from_params(base)
        return CombatConfig.from_params(params)

    def run(
        self,
        context: Context | Any,
        argv: CustomAction.RunArg | Any,
    ) -> CustomAction.RunResult:
        """Entrypoint invoked by MaaFramework `SP_Stamina_CombatRun` pipeline node."""
        params = self.merged_params(context, argv)
        config = self._build_config(params)
        try:
            stage = self._catalog.resolve_stage(config.category, config.stage_id)
        except ValueError as exc:
            stage = self._catalog.get_stage(config.stage_id)
            print(
                f"[maasp] SP_StaminaCombatRun category mismatch ({exc}); "
                f"using stage {stage.id!r} ({stage.category_id!r}).",
                file=sys.stderr,
                flush=True,
            )

        ocr_fn = self._ocr_fn_override or create_context_ocr_reader(context)
        factory = self._arena_factory or BoundedArenaController
        arena = factory(
            context.tasker.controller,
            ocr_fn=ocr_fn,
            config=config,
            catalog=self._catalog,
            extension_hook=self._extension_hook,
            cancel_check=lambda: bool(context.tasker.stopping),
        )

        initial_stamina_raw = params.get("initial_stamina")
        initial_stamina = (
            int(initial_stamina_raw)
            if isinstance(initial_stamina_raw, int) and not isinstance(initial_stamina_raw, bool)
            else None
        )
        weekly_rem_raw = params.get("weekly_attempts_remaining")
        weekly_rem = (
            int(weekly_rem_raw)
            if isinstance(weekly_rem_raw, int) and not isinstance(weekly_rem_raw, bool)
            else None
        )

        try:
            result = arena.run_stage(
                stage,
                initial_stamina=initial_stamina,
                weekly_attempts_remaining=weekly_rem,
            )
        except Exception as exc:
            print(f"[maasp] SP_StaminaCombatRun error: {exc}", file=sys.stderr, flush=True)
            return CustomAction.RunResult(success=False)
        self.last_result = result
        print(
            f"[maasp] SP_StaminaCombatRun done: ok={result.succeeded} stage={result.stage_id} "
            f"runs={result.runs_completed} spent={result.stamina_spent_estimate} "
            f"reason={result.stop_reason.value}",
            file=sys.stderr,
            flush=True,
        )
        return CustomAction.RunResult(success=result.succeeded)


def create_combat_actions(
    *,
    catalog: StaminaStageCatalog | None = None,
    default_config: CombatConfig | None = None,
) -> dict[str, CustomAction]:
    """Instantiate Layer 2 combat custom actions (ready for Layer 3 composition wiring)."""
    action = StaminaCombatAction(catalog=catalog, default_config=default_config)
    return {StaminaCombatAction.NAME: action}


def describe_module_anchors() -> dict[str, Any]:
    """Expose canonical HSM mount metadata for Layer 3 registration."""
    return {
        "domain": "combat",
        "subtree_anchor": COMBAT_SUBTREE_ANCHOR,
        "world_anchor": ANCHOR_MAIN_WORLD,
        "camera_anchor": ANCHOR_CAMERA_CALIBRATED,
        "custom_action": StaminaCombatAction.NAME,
    }
